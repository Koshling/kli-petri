package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

const v1Start = `{"type":"start","version":1,"run_id":"test","started_at":"2026-11-28T00:46:00Z","mode":"pretrain","t":0}`

func mustDecodeV1(t testing.TB, d *journalDecoder, raw string) Event {
	t.Helper()
	e, err := d.decode([]byte(raw))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return e
}

func TestV1LifecycleUsesAcceptedMaxima(t *testing.T) {
	var d journalDecoder
	start := mustDecodeV1(t, &d, v1Start)
	if start.Lifecycle == nil || start.Lifecycle.RunID != "test" || start.Lifecycle.StartedAt.Location() != time.UTC {
		t.Fatalf("start: %+v", start.Lifecycle)
	}
	mustDecodeV1(t, &d, `{"type":"asciiloscope","t":5200,"step":1002,"data":{"training_loss":2.32}}`)
	mustDecodeV1(t, &d, `{"type":"asciiloscope","t":5000,"step":1000,"data":{"gradient_norm":0.83}}`)
	for _, bad := range []string{
		`{"type":"resume","t":5199,"step":1002}`,
		`{"type":"resume","t":5300,"step":1001}`,
		`{"type":"end","t":5300,"step":1002,"status":"finished"}`,
		`{"type":"technical","t":9999,"step":9999,"data":{"gpu_compute_pct":"invalid"}}`,
	} {
		if _, err := d.decode([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	resume := mustDecodeV1(t, &d, `{"type":"resume","t":5200,"step":1002}`)
	if resume.Lifecycle.Kind != "resume" || resume.Lifecycle.RunID != start.Lifecycle.RunID || resume.Lifecycle.Status != "" {
		t.Fatal("interrupted run failed to resume with same identity")
	}
	stopped := mustDecodeV1(t, &d, `{"type":"end","t":5300,"step":1003,"status":"stopped"}`)
	if stopped.Lifecycle.Status != "stopped" {
		t.Fatal("end status missing")
	}
	mustDecodeV1(t, &d, `{"type":"technical","t":5290,"data":{"cpu_pct":12}}`)
	if _, err := d.decode([]byte(`{"type":"technical","t":5400,"data":{"cpu_pct":14}}`)); err == nil {
		t.Fatal("accepted a reading measured beyond a stop without resume")
	}
	mustDecodeV1(t, &d, `{"type":"resume","t":5300,"step":1003}`)
	if got := mustDecodeV1(t, &d, `{"type":"end","t":5400,"step":1003,"status":"failed"}`); got.Lifecycle.Status != "failed" {
		t.Fatal("failed outcome missing")
	}
}

func TestV1ValidationAndExtensions(t *testing.T) {
	var d journalDecoder
	if _, err := d.decode([]byte(`{"type":"technical","t":0,"data":{"gpu_compute_pct":89}}`)); err == nil {
		t.Fatal("accepted data with no start")
	}
	mustDecodeV1(t, &d, v1Start)
	for _, bad := range []string{
		`{"type":"technical","t":1,"step":null,"data":{}}`,
		`{"type":"technical","t":-1,"data":{}}`,
		`{"type":"technical","t":1,"data":null}`,
		`{"type":"asciiloscope","t":1,"data":{"step":1}}`,
		`{"type":"asciiloscope","t":1,"step":1,"data":{"token_accuracy":1.01}}`,
		`{"type":"asciiloscope","t":1,"step":1,"data":{"gradient_norm":-1}}`,
		`{"type":"text_wall","t":1,"step":1,"data":{"kind":"fixed","continuation":"missing prompt"}}`,
		`{"type":"petri","t":1,"step":1,"data":{"model":"m","layers":1,"focus":{"layer":0,"module":"attention"},"top_k":[{"token":"x","probability":null}]}}`,
	} {
		if _, err := d.decode([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if e := mustDecodeV1(t, &d, `{"type":"future","t":{"format":"may change"},"data":[]}`); e.Data {
		t.Fatal("unknown type should not generate data event")
	}
	e := mustDecodeV1(t, &d, `{"type":"asciiloscope","t":5,"step":1,"status":{"future":"extension"},"data":{"step":"ignored","gradient_norm":0,"extra":{"x":3}}}`)
	if *e.Scope.Step != 1 || e.Scope.GradientNorm == nil || *e.Scope.GradientNorm != 0 || e.Packet.Time != 5 {
		t.Fatal("unknown fields or duplicated payload step changed recognized data")
	}
}

func TestV1ReadersSkipMalformedAndOversized(t *testing.T) {
	file := filepath.Join(t.TempDir(), "damaged.jsonl")
	body := v1Start + "\n{broken}\n" + strings.Repeat(" ", maxJournalLine) + "{}\n" +
		`{"type":"asciiloscope","t":2,"step":1,"data":{"training_loss":1.5}}` + "\n"
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, follow := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		ch := make(chan Event)
		if follow {
			go FollowSource(ctx, file, ch)
		} else {
			go ReadSource(ctx, file, ch)
		}
		var warnings, start, samples int
		for e := range ch {
			if e.Err != nil {
				t.Fatal(e.Err)
			}
			if e.Warning != nil {
				warnings++
			}
			if e.Lifecycle != nil {
				start++
			}
			if e.Scope != nil {
				samples++
			}
			if e.Restored {
				cancel()
			}
		}
		cancel()
		if warnings != 2 || start != 1 || samples != 1 {
			t.Fatalf("follow=%v start=%d warnings=%d samples=%d", follow, start, warnings, samples)
		}
	}
}

func TestV1FollowWaitsForTailAndKeepsRunActiveAtEOF(t *testing.T) {
	file := filepath.Join(t.TempDir(), "active.jsonl")
	appendJournal(t, file, v1Start+"\n"+`{"type":"technical","t":1000,"data":`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch := make(chan Event)
	go FollowSource(ctx, file, ch)
	if e := nextJournalEvent(t, ctx, ch); e.Lifecycle == nil || e.Lifecycle.Kind != "start" || !e.Historical {
		t.Fatal("did not restore start")
	}
	if e := nextJournalEvent(t, ctx, ch); !e.Restored || e.Lifecycle != nil {
		t.Fatal("temporary EOF became lifecycle transition")
	}
	select {
	case unexpected := <-ch:
		t.Fatalf("pending record was decoded early: %+v", unexpected)
	case <-time.After(followInterval):
	}
	appendJournal(t, file, `{"gpu_temp_c":75}}`+"\n")
	if e := nextJournalEvent(t, ctx, ch); e.Technical == nil || e.Historical || *e.Technical.GPUTempC != 75 {
		t.Fatalf("appended record: %+v", e)
	}
}

func TestUnsupportedVersionStopsBeforeMeasurements(t *testing.T) {
	file := filepath.Join(t.TempDir(), "future.jsonl")
	appendJournal(t, file, strings.Replace(v1Start, `"version":1`, `"version":2`, 1)+"\n"+
		`{"type":"technical","t":1,"data":{"power_w":100}}`+"\n")
	for _, follow := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		ch := make(chan Event)
		if follow {
			go FollowSource(ctx, file, ch)
		} else {
			go ReadSource(ctx, file, ch)
		}
		var seen bool
		for e := range ch {
			if seen || !errors.Is(e.Err, errIncompatibleProtocol) || e.Technical != nil {
				t.Fatalf("follow=%v: %+v", follow, e)
			}
			seen = true
		}
		cancel()
		if !seen {
			t.Fatal("unsupported version ignored")
		}
	}
}

func TestV1LifecycleFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw := make(chan Event)
	go ReadSource(ctx, filepath.Join("..", "..", "examples", "pretrain-v1-lifecycle-synthetic.jsonl"), raw)
	events := make(chan Event)
	done := make(chan error, 1)
	ui := pretrain.UI{Tab: 4}
	go func() {
		done <- Run(ctx, Input{Events: events, Out: io.Discard, Size: func() (Size, error) { return Size{160, 50}, nil }}, &ui)
	}()
	for e := range raw {
		if e.Err != nil || e.Warning != nil {
			t.Fatalf("fixture: %+v", e)
		}
		select {
		case events <- e:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if ui.Run.RunID != "synthetic-v1-lifecycle" || ui.Run.Status != "completed" {
		t.Fatalf("fixture lifecycle %q / %q", ui.Run.RunID, ui.Run.Status)
	}
}

func BenchmarkDecodeV1ApplyTechnical(b *testing.B) {
	var d journalDecoder
	mustDecodeV1(b, &d, v1Start)
	line := []byte(`{"type":"technical","t":1000,"data":{"gpu_compute_pct":95,"gpu_temp_c":70,"gpu_energy_wh":0.04}}`)
	var ui pretrain.UI
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		e, err := d.decode(line)
		if err != nil {
			b.Fatal(err)
		}
		ui.ObserveTechnicalPacket(*e.Technical, e.Packet)
	}
}
