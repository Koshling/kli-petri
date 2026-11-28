package pretrain

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

func petriTestSample(layer int, module string, step int64) PetriSample {
	return PetriSample{
		Model: "demo", Layers: 12, Step: &step, Focus: PetriFocus{Layer: &layer, Module: module},
		Activations: [][]float64{{-.8, 0}, {.2, .4}},
		Gradients:   [][]float64{{0, .01}, {.02, .12}},
		TopK:        []PetriPrediction{{"later", .12}, {"first", .54}},
		Synthetic:   true,
	}
}

func TestPetriLayout(t *testing.T) {
	var u UI
	u.ObservePetri(petriTestSample(2, "attention", 100))
	for _, size := range [][2]int{{160, 50}, {80, 24}, {48, 22}, {8, 8}, {0, 0}} {
		var f render.Frame
		f.Resize(size[0], size[1])
		u.Draw(&f)
		if size[0] < 48 {
			continue
		}
		screen := scopeFrameText(&f)
		prediction := "PREDICTION DISTRIBUTION"
		if size[0] == 48 {
			prediction = "PREDICTIONS"
		}
		for _, want := range []string{"FOCUS MAP", "ACTIVATIONS", "GRADIENTS", prediction, "LOCK L02", "Step 100", "54.0%", "[SYNTHETIC DATA]"} {
			if !strings.Contains(screen, want) {
				t.Errorf("size %v missing %q", size, want)
			}
		}
		rows := strings.Split(screen, "\n")
		side := size[0] * 38 / 100
		upper, lower := rows[petriPanelTop], rows[petriPanelTop+(size[1]-petriPanelTop+1)/2]
		focus := strings.Index(upper[side:size[0]-side], "FOCUS")
		if !strings.Contains(upper[:side], "FOCUS MAP") ||
			!strings.Contains(upper[size[0]-side:], "ACTIVATIONS") ||
			!strings.Contains(lower[:side], "GRADIENTS") ||
			!strings.Contains(lower[size[0]-side:], prediction) ||
			focus < 0 || !strings.Contains(rows[petriPanelTop+3][side:size[0]-side], "Step 100") {
			t.Errorf("panels or focus values cross columns at %v", size)
		}
		if strings.Index(screen, `"first"`) > strings.Index(screen, `"later"`) {
			t.Errorf("size %v ranked candidates out of order", size)
		}
	}
}

func TestPetriFocusTransition(t *testing.T) {
	var u UI
	u.ObservePetri(petriTestSample(1, "attention", 100))
	if u.Animating() {
		t.Fatal("initial snapshot started a transition")
	}
	u.ObservePetri(petriTestSample(1, "attention", 110))
	if u.Animating() {
		t.Fatal("new snapshot in the same focus started a transition")
	}
	u.ObservePetri(petriTestSample(5, "mlp", 200))
	if !u.Animating() {
		t.Fatal("focus change did not start acquisition")
	}
	u.Tick(200 * time.Millisecond)
	u.ObservePetri(petriTestSample(7, "norm", 210))
	u.Tick(DefaultPetriTransitionDuration - 200*time.Millisecond)
	if !u.Animating() || *u.petri.current.Step != 200 || *u.petri.target.Step != 210 {
		t.Fatal("input during a transition should keep the current route and retain the next focus")
	}
	u.Tick(DefaultPetriTransitionDuration)
	if u.Animating() || *u.petri.current.Step != 210 {
		t.Fatal("next focus should lock and release the timer")
	}
	u.ObservePetri(petriTestSample(9, "output", 220))
	u.Key('2')
	u.ObservePetri(petriTestSample(11, "output", 230))
	u.Key('1')
	if u.Animating() || *u.petri.current.Step != 230 {
		t.Fatal("returning to Petri should show the latest snapshot without a stale transition")
	}
}

func TestPetriTransitionReplacesWorkArea(t *testing.T) {
	var u UI
	if u.Key('F') {
		t.Fatal("camera replay needs a snapshot")
	}
	u.ObservePetri(petriTestSample(1, "attention", 100))
	u.ObservePetri(petriTestSample(8, "mlp", 200))
	var f render.Frame
	f.Resize(160, 50)
	u.Draw(&f)
	start := slices.Clone(f.Cells[7*f.W : 48*f.W])
	u.Tick(350 * time.Millisecond)
	clear(f.Cells)
	u.Draw(&f)
	if slices.Equal(start, f.Cells[7*f.W:48*f.W]) {
		t.Fatal("the projected structure did not move")
	}
	for _, size := range [][2]int{{160, 50}, {80, 24}, {12, 9}, {8, 7}, {0, 0}} {
		f.Resize(size[0], size[1])
		u.Draw(&f)
		if size[0] < 80 {
			continue
		}
		content := scopeFrameText(&f)
		if !strings.Contains(content, "KLI-Petri") || !strings.Contains(content, "[1] Petri") ||
			!strings.Contains(content, "TRANSITION / STRUCTURE") ||
			strings.Contains(content, "ACTIVATIONS") || strings.Contains(content, "CURRENT FOCUS") {
			t.Fatalf("transition did not replace just the work area at %v", size)
		}
	}
	u.Tick(DefaultPetriTransitionDuration)
	if !u.Key('F') || u.petri.duration != DefaultPetriTransitionDuration || u.petri.from.layer != 1 {
		t.Fatal("manual replay did not restore the last camera route")
	}
	u.Tick(DefaultPetriTransitionDuration)
	u.ObservePetri(petriTestSample(9, "mlp", 210))
	f.Resize(80, 24)
	u.Draw(&f)
	if u.petri.duration != petriLocalMove || !strings.Contains(scopeFrameText(&f), "ACTIVATIONS") {
		t.Fatal("neighboring layer should keep the observation panels")
	}
}

func TestPetriCameraPullBackAndAcquire(t *testing.T) {
	sampleA, sampleB := petriTestSample(2, "attention", 100), petriTestSample(11, "mlp", 200)
	from, to := targetOf(&sampleA), targetOf(&sampleB)
	view := petriArea{1, 7, 158, 40}
	layout := newPetriLayout(from.layers)
	source, _, _ := petriCameraAt(view, layout, from, to, 0)
	overview, _, _ := petriCameraAt(view, layout, from, to, .31)
	tracking, reticle, _ := petriCameraAt(view, layout, from, to, .52)
	locked, _, _ := petriCameraAt(view, layout, from, to, 1)
	if overview.scale >= source.scale || locked.scale <= tracking.scale ||
		reticle != tracking.aim || tracking.aim.y <= source.aim.y ||
		tracking.aim.y >= locked.aim.y || locked.aim != layout.focus(to) {
		t.Fatal("camera should pull back, track between both axes and zoom onto the target")
	}
}

func TestPetriRectangularRoute(t *testing.T) {
	for _, count := range []int{1, 2, 7, 12, 4096} {
		layout := newPetriLayout(count)
		for i := 1; i < count; i++ {
			a, b := layout.center(i-1), layout.center(i)
			if i%layout.columns == 0 {
				if a.x != b.x || b.y-a.y != petriRowPitch {
					t.Fatalf("%d layers: route broke on the turn into layer %d", count, i)
				}
			} else if a.y != b.y || abs(int(a.x-b.x)) != petriLayerPitch {
				t.Fatalf("%d layers: layer %d skipped its neighbor", count, i)
			}
		}
	}
	layout := newPetriLayout(12)
	start, end := petriTarget{layer: 1}, petriTarget{layer: 6}
	for _, route := range [][2]petriTarget{{start, end}, {end, start}} {
		from, to := route[0], route[1]
		// Halfway lies on the vertical connection between layers 3 and 4.
		turn := layout.route(from, to, .5)
		if left := layout.center(3); turn != (petriPoint{left.x, left.y + petriRowPitch/2.0}) {
			t.Fatalf("camera skipped the turn: %v", turn)
		}
	}
}

func TestPetriHUDAndCustomDuration(t *testing.T) {
	var u UI
	u.SetPetriTransitionDuration(1250 * time.Millisecond)
	u.ObservePetri(petriTestSample(1, "attention", 50))
	u.ObservePetri(petriTestSample(7, "mlp", 800))
	u.Tick(DefaultPetriTransitionDuration)
	if !u.Animating() {
		t.Fatal("custom duration was ignored")
	}
	for _, size := range [][2]int{{160, 50}, {80, 24}, {48, 22}} {
		var f render.Frame
		f.Resize(size[0], size[1])
		u.Draw(&f)
		content := scopeFrameText(&f)
		if got := strings.Contains(content, "TARGET PROFILE"); got != (size[0] >= 80) {
			t.Errorf("unexpected target profile visibility at %v", size)
		}
		for _, label := range []string{"POSITION SCAN", "ACQUISITION", "SUBSYSTEM", "Step 800"} {
			if got := strings.Contains(content, label); got != (size[0] == 160) {
				t.Errorf("unexpected %q visibility at %v", label, size)
			}
		}
	}
	u.Tick(350 * time.Millisecond)
	if u.Animating() || !u.Key('F') || u.petri.duration != 1250*time.Millisecond {
		t.Fatal("transition did not stop or replay did not respect the custom duration")
	}
}

func TestPetriProfileProjection(t *testing.T) {
	var first, same, rotated render.Frame
	area := petriArea{1, 1, 24, 9}
	for _, frame := range []*render.Frame{&first, &same, &rotated} {
		frame.Resize(26, 11)
	}
	drawPetriProfile(&first, area, .25)
	drawPetriProfile(&same, area, .25)
	drawPetriProfile(&rotated, area, .40)
	if !slices.Equal(first.Cells, same.Cells) || slices.Equal(first.Cells, rotated.Cells) {
		t.Fatal("projection should be deterministic at a given angle and change with time")
	}
	for i, cell := range first.Cells {
		x, y := i%first.W, i/first.W
		if cell.Rune != 0 && (x < area.x || x >= area.x+area.w || y < area.y || y >= area.y+area.h) {
			t.Fatal("projection escaped its panel")
		}
	}
}

func TestPetriHeatmapPreservesPeak(t *testing.T) {
	var f render.Frame
	f.Resize(2, 1)
	data := [][]float64{{1, 2, 3, 4}, {-30, 2, 4, 1}}
	drawPetriField(&f, petriArea{0, 0, 2, 1}, data, 30, false)
	if got := f.Cells[0]; got.Rune != '@' || got.FG != render.White {
		t.Fatalf("signed peak lost in reduced heatmap: %+v", got)
	}
	drawPetriField(&f, petriArea{0, 0, 2, 1}, data, 30, true)
	if got := f.Cells[0]; got.Rune != '█' || got.FG != render.BrightGreen {
		t.Fatalf("gradient magnitude peak lost: %+v", got)
	}
}
