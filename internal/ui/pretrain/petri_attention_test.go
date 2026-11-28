package pretrain

import (
	"strings"
	"testing"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

func sampleAttention() *PetriAttention {
	head, batch := 2, 0
	return &PetriAttention{
		Head: &head, BatchIndex: &batch, QueryPositions: []int{1, 3}, KeyPositions: []int{0, 1, 3},
		Weights: [][]float64{{.2, .6, 0}, {.1, .2, .7}},
	}
}

func TestPetriAlignedSlicesAndAttentionMetadata(t *testing.T) {
	s := PetriSample{Model: "SYNTHETIC", Layers: 8, Synthetic: true}
	layer, step := 1, int64(0)
	s.Focus, s.Step = PetriFocus{Layer: &layer, Module: "attention"}, &step
	s.Attention = sampleAttention()
	s.Activations, s.Gradients = make([][]float64, 32), make([][]float64, 32)
	for i := range s.Activations {
		s.Activations[i], s.Gradients[i] = make([]float64, 64), make([]float64, 64)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*PetriSample){
		func(s *PetriSample) { s.Gradients = [][]float64{{1}} },
		func(s *PetriSample) { s.Focus.Module = "mlp" },
		func(s *PetriSample) { s.Attention.Head = nil },
		func(s *PetriSample) { s.Attention.BatchIndex = nil },
		func(s *PetriSample) { s.Attention.KeyPositions = []int{0, 3, 3} },
		func(s *PetriSample) { s.Attention.QueryPositions = []int{0} },
		func(s *PetriSample) { s.Attention.Weights[0][0] = 1.1 },
	} {
		copy := s
		copy.Attention = sampleAttention()
		change(&copy)
		if copy.Validate() == nil {
			t.Fatal("accepted inconsistent Petri sample")
		}
	}
	s.Attention = nil
	s.Gradients = nil
	if err := s.Validate(); err != nil {
		t.Fatalf("legacy optional signals: %v", err)
	}
}

func TestPetriAttentionClockAndLocalEffect(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {80, 24}, {160, 50}, {240, 70}} {
		layer, step := 1, int64(10)
		s := PetriSample{Model: "SYNTHETIC", Layers: 8, Step: &step, Focus: PetriFocus{&layer, "attention", nil},
			Activations: [][]float64{{-1, 0}, {.2, 5}}, Gradients: [][]float64{{.1, 0}, {.3, .4}},
			Attention: sampleAttention(), Synthetic: true}
		u := &UI{}
		u.ObservePetri(s)
		draw := func() render.Frame {
			var f render.Frame
			f.Resize(size[0], size[1])
			u.Draw(&f)
			return f
		}
		first := draw()
		if !strings.Contains(scopeFrameText(&first), "ACTIVATIONS") || !strings.Contains(scopeFrameText(&first), "peak 5") {
			t.Fatalf("%v: missing activation view", size)
		}
		if !u.Animating() || u.Tick(petriSignalPeriod/2) {
			t.Fatalf("%v: stable frame should not be redrawn", size)
		}
		// Same focus records do not restart the clock.
		for range 7 {
			u.ObservePetri(s)
		}
		if !u.Tick(petriSignalPeriod/2 + petriSignalFrame) {
			t.Fatal("missing transition at the fixed visual deadline")
		}
		noisy := draw()
		if !strings.Contains(scopeFrameText(&noisy), "ATTENTION MATRIX") || !strings.Contains(scopeFrameText(&noisy), "H2 B0") {
			t.Fatalf("%v: missing attention view or metadata", size)
		}
		right := size[0] - size[0]*38/100
		bottom := petriPanelTop + (size[1]-petriPanelTop+1)/2
		for i, c := range first.Cells {
			if (i%size[0] < right || i/size[0] < petriPanelTop || i/size[0] >= bottom) && c != noisy.Cells[i] {
				t.Fatalf("%v: effect changed another panel at index %d", size, i)
			}
		}
		u.Tick(petriSignalEffect)
		clean := draw()
		if scopeFrameText(&clean) == scopeFrameText(&noisy) {
			t.Fatalf("%v: no local interference during capture", size)
		}
		// The clock keeps running through a long gap with no telemetry.
		u.Tick(101 * petriSignalPeriod)
		back := draw()
		if !strings.Contains(scopeFrameText(&back), "ACTIVATIONS") {
			t.Fatalf("%v: did not alternate during an idle stream", size)
		}
		if !u.Key('2') || u.Animating() || u.Tick(time.Minute) {
			t.Fatal("hidden Petri should not animate")
		}
	}
}

func TestPetriAttentionClearsOnFocusChange(t *testing.T) {
	layer, step := 1, int64(100)
	s := PetriSample{Model: "SYNTHETIC", Layers: 8, Step: &step, Focus: PetriFocus{&layer, "attention", nil},
		Activations: [][]float64{{.2}}, Attention: sampleAttention(), Synthetic: true}
	u := &UI{}
	u.ObservePetri(s)
	var f render.Frame
	draw := func() string {
		f.Resize(160, 50)
		u.Draw(&f)
		return scopeFrameText(&f)
	}
	draw()
	u.Tick(petriSignalPeriod)
	if !strings.Contains(draw(), "ATTENTION MATRIX") {
		t.Fatal("attention should be switching")
	}
	// A neighboring attention component with no matrix must not inherit it.
	next := 2
	s.Focus.Layer, s.Attention = &next, nil
	u.ObservePetri(s)
	if screen := draw(); strings.Contains(screen, "ATTENTION MATRIX") || !strings.Contains(screen, "ACTIVATIONS") {
		t.Fatal("the current component retained the previous attention matrix")
	}
	u.Tick(petriLocalMove)
	draw()
	if u.Animating() {
		t.Fatal("a component with no attention matrix kept a timer")
	}
	s.Attention = sampleAttention()
	u.ObservePetri(s)
	f.Resize(4, 4)
	u.Draw(&f)
	if u.Animating() {
		t.Fatal("a panel with no room kept a timer")
	}
}
