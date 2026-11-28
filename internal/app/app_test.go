package app

import (
	"bytes"
	"context"
	"errors"
	"github.com/Koshling/kli-petri/internal/ui/pretrain"
	"io"
	"strings"
	"testing"
	"time"
)

func TestRunEventsResizeAndQuit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	keys := make(chan rune, 3)
	events := make(chan Event, 1)
	events <- Event{Data: true}
	keys <- '2'
	keys <- 'q'
	sz := Size{80, 24}
	var out bytes.Buffer
	if err := Run(ctx, Input{Keys: keys, Events: events, Out: &out, Size: func() (Size, error) { return sz, nil }}, &pretrain.UI{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "KLI-Petri") {
		t.Fatal("missing initial frame")
	}
}

func TestRunResize(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	start := time.Now()
	err := Run(ctx, Input{Out: &out, Size: func() (Size, error) {
		if time.Since(start) < 100*time.Millisecond {
			return Size{80, 24}, nil
		}
		return Size{160, 50}, nil
	}}, &pretrain.UI{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "\x1b[2J") != 2 {
		t.Fatal("resize did not redraw")
	}
}

func TestRunExitsWhenKeyboardIsLost(t *testing.T) {
	keys := make(chan rune)
	close(keys)
	want := errors.New("console read failed")
	for _, cause := range []error{nil, want} {
		err := Run(context.Background(), Input{Keys: keys, InputError: func() error { return cause }, Out: io.Discard, Size: func() (Size, error) { return Size{80, 24}, nil }}, &pretrain.UI{})
		if !errors.Is(err, ErrInputClosed) || cause != nil && !errors.Is(err, cause) {
			t.Fatalf("input failure lost: %v", err)
		}
	}
}

func TestRunCtrlCAndCancellationAreOrderly(t *testing.T) {
	keys := make(chan rune, 1)
	keys <- 3
	var out bytes.Buffer
	makeInput := func() Input {
		return Input{Keys: keys, Out: &out, Size: func() (Size, error) { return Size{80, 24}, nil }}
	}
	if err := Run(context.Background(), makeInput(), &pretrain.UI{}); err != nil {
		t.Fatal(err)
	}
	close(keys)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, makeInput(), &pretrain.UI{}); err != nil {
		t.Fatal(err)
	}
}

func TestRunSourceEOFIsSeparateFromLifecycle(t *testing.T) {
	keys := make(chan rune, 1)
	ch := make(chan Event, 3)
	ch <- Event{Data: true, Lifecycle: &pretrain.RunState{Kind: "start", RunID: "test"}}
	ch <- Event{Warning: errors.New("invalid line")}
	ch <- Event{Data: true, Technical: &pretrain.TechnicalSample{}}
	close(ch)
	ui := &pretrain.UI{Source: "source.jsonl"}
	var warnings int
	err := Run(context.Background(), Input{Keys: keys, Events: ch, Out: io.Discard, Warn: func(error) { warnings++ }, Size: func() (Size, error) {
		if ui.SourceState == "EOF" {
			select {
			case keys <- 'q':
			default:
			}
		}
		return Size{80, 24}, nil
	}}, ui)
	if err != nil || ui.SourceState != "EOF" || ui.Run.Kind != "start" || ui.Run.Status != "" || ui.LastSourceData.IsZero() ||
		ui.SourceErrors != 1 || warnings != 1 {
		t.Fatalf("unexpected source/lifecycle status: error=%v source=%s run=%+v warnings=%d", err, ui.SourceState, ui.Run, warnings)
	}
}

type brokenOutput struct{ cause error }

func (w brokenOutput) Write([]byte) (int, error) { return 0, w.cause }

func TestRunPropagatesTerminalFailures(t *testing.T) {
	cause := errors.New("terminal operation failed")
	for _, in := range []Input{
		{Out: io.Discard, Size: func() (Size, error) { return Size{}, cause }},
		{Out: brokenOutput{cause}, Size: func() (Size, error) { return Size{80, 24}, nil }},
	} {
		if err := Run(context.Background(), in, &pretrain.UI{}); !errors.Is(err, cause) {
			t.Fatalf("terminal failure was lost: %v", err)
		}
	}
}
