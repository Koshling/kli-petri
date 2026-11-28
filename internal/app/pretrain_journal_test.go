package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

func TestLegacyScopeRatioIgnored(t *testing.T) {
	e, err := decodeRecord([]byte(`{"type":"asciiloscope","asciiloscope":{"step":7,"training_loss":1.5,"update_weight_ratio":0.002}}`))
	if err != nil || e.Scope == nil || e.Scope.TrainingLoss == nil || *e.Scope.TrainingLoss != 1.5 {
		t.Fatalf("legacy ASCIIloscope record: %+v, %v", e, err)
	}
}

func TestPetriAttentionFixture(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan Event)
	go ReadSource(ctx, filepath.Join("..", "..", "examples", "petri-attention-synthetic.jsonl"), events)
	if start := nextJournalEvent(t, ctx, events); start.Lifecycle == nil || start.Lifecycle.Kind != "start" {
		t.Fatal("missing v1 start")
	}
	wantAttention := []bool{true, false, true}
	for _, want := range wantAttention {
		e := nextJournalEvent(t, ctx, events)
		if e.Err != nil || e.Petri == nil || !e.Petri.Synthetic || (e.Petri.Attention != nil) != want {
			t.Fatalf("invalid synthetic snapshot: attention expected %v, decode error %v", want, e.Err)
		}
		if len(e.Petri.Activations) != 32 || len(e.Petri.Activations[0]) != 64 {
			t.Fatal("expected a representative 32x64 slice")
		}
	}
	if _, ok := <-events; ok {
		t.Fatal("unexpected additional snapshot")
	}
	invalid := []byte(`{"type":"petri","petri":{"model":"m","layers":1,"step":0,"focus":{"layer":0,"module":"attention"},"attention":{"head":0,"batch_index":0,"query_positions":[0],"key_positions":[0],"weights":[[null]]}}}`)
	if _, err := decodeRecord(invalid); err == nil {
		t.Fatal("missing attention weight became a zero")
	}
}

func TestPretrainJournalRestoreAndLiveGroups(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "pretrain-journal-synthetic.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "pretrain.jsonl")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	journal := make(chan Event)
	events := make(chan Event)
	go FollowSource(ctx, path, journal)
	ui := &pretrain.UI{Tab: 4}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Input{Events: events, Out: io.Discard, Size: func() (Size, error) {
			return Size{160, 50}, nil
		}}, ui)
	}()
	forward := func(e Event) {
		t.Helper()
		if e.Err != nil || e.Warning != nil {
			t.Fatalf("unexpected journal diagnostics: %+v", e)
		}
		select {
		case events <- e:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	writes := 0
	for {
		e := nextJournalEvent(t, ctx, journal)
		forward(e)
		if e.Restored {
			break
		}
		if !e.Historical {
			t.Fatal("expected historical event before recovery marker")
		}
		if e.TextWall != nil {
			writes++
		}
	}
	if writes <= 48 {
		t.Fatal("fixture did not overflow Text Wall history")
	}
	select {
	case e := <-journal:
		t.Fatalf("unexpected data during idle gap: %+v", e)
	case <-time.After(2 * followInterval):
	}
	appendJournal(t, path, `{"type":"asciiloscope","t":8100,"step":7100,"data":{"training_loss":1.3,"synthetic":true}}
{"type":"text_wall","t":8200,"step":7200,"data":{"kind":"fixed","continuation":"Synthetic live result.","generation":{"seed":0,"top_p":0.95},"synthetic":true}}
`)
	for _, expected := range []string{"scope", "wall"} {
		e := nextJournalEvent(t, ctx, journal)
		if e.Historical || (expected == "scope" && e.Scope == nil) || (expected == "wall" && e.TextWall == nil) {
			t.Fatalf("unexpected live record: %+v", e)
		}
		if e.TextWall != nil && (e.TextWall.Generation == nil || e.TextWall.Generation.Seed == nil || *e.TextWall.Generation.Seed != 0) {
			t.Fatal("live metadata did not preserve an explicit zero seed")
		}
		forward(e)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	screen := func(tab int, w, h int) string {
		ui.Tab = tab
		var f render.Frame
		f.Resize(w, h)
		ui.Draw(&f)
		var b strings.Builder
		for _, c := range f.Cells {
			b.WriteRune(c.Rune)
		}
		return b.String()
	}
	view := screen(4, 160, 50)
	for _, want := range []string{"SYNTHETIC PRETRAIN JOURNAL", "Layer L05", "Train loss 1.3", "Val loss 2.7", "+ Step 0", "+ Step 7200", "Synthetic live result."} {
		if !strings.Contains(view, want) {
			t.Errorf("restored Overview missing %q", want)
		}
	}
	if got := screen(3, 80, 24); !strings.Contains(got, "Seed 0") || !strings.Contains(got, "Synthetic live result.") {
		t.Fatal("live Text Wall did not update at 80x24")
	}
	if got := screen(0, 160, 50); !strings.Contains(got, "ACTIVATIONS") || !strings.Contains(got, "Step 6500") {
		t.Fatal("recovery did not land on the last Petri snapshot")
	}
}
