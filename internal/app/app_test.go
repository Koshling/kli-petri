package app

import (
	"bytes"
	"context"
	"github.com/Koshling/kli-petri/internal/ui/pretrain"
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
