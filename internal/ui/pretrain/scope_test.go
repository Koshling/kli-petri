package pretrain

import (
	"strings"
	"testing"

	"github.com/Koshling/kli-petri/internal/render"
)

func TestScopeLayoutAndEmptyHistory(t *testing.T) {
	u := UI{Tab: 1}
	for _, size := range [][2]int{{160, 50}, {80, 24}, {42, 30}, {1, 5}, {0, 0}} {
		var f render.Frame
		f.Resize(size[0], size[1])
		u.Draw(&f)
		if size[0] < 42 {
			continue
		}
		screen := scopeFrameText(&f)
		for _, want := range []string{"LOSS", "[S] GRADIENT NORM", "NO SAMPLES", "CONVERGENCE", "OPTIMIZATION", "TRAINING"} {
			if !strings.Contains(screen, want) {
				t.Errorf("size %v missing %q", size, want)
			}
		}
	}
}

func TestScopeSwitchKeepsSparseSignals(t *testing.T) {
	u := UI{Tab: 1}
	step1, step2 := int64(10), int64(25)
	loss, validation, rate := 1.3, 1.5, .0003
	u.ObserveScope(ScopeSample{Step: &step2, ValidationLoss: &validation, Synthetic: true})
	u.ObserveScope(ScopeSample{Step: &step1, TrainingLoss: &loss, LearningRate: &rate})
	var frame render.Frame
	frame.Resize(160, 50)
	u.Draw(&frame)
	if screen := scopeFrameText(&frame); !strings.Contains(screen, "v Validation 1.5 @25") || !strings.Contains(screen, "[SYNTHETIC DATA]") {
		t.Fatal("first sparse validation sample and source label should be visible")
	}
	for range 3 {
		if !u.Key('s') {
			t.Fatal("scope did not handle signal key")
		}
	}
	clear(frame.Cells)
	u.Draw(&frame)
	if screen := scopeFrameText(&frame); !strings.Contains(screen, "[S] LEARNING RATE") || !strings.Contains(screen, "* 0.0003") {
		t.Fatal("learning rate history should survive switching")
	}
	traces := u.scope.traces()
	if len(traces[scopeTrain]) != 1 || len(traces[scopeValidation]) != 1 ||
		traces[scopeValidation][0].Step != 25 || len(traces[scopeGrad]) != 0 {
		t.Fatal("sparse metrics should retain their measured steps and omit absent values")
	}
	u.Key('s')
	if u.scope.selected != 0 || !u.Key('3') || u.Key('s') {
		t.Fatal("signal key should wrap and only apply on ASCIIloscope")
	}
}

func TestScopeHistoryLimit(t *testing.T) {
	var u UI
	value := 1.0
	for i := range scopeHistoryLimit + 10 {
		step := int64(i)
		u.ObserveScope(ScopeSample{Step: &step, TrainingLoss: &value})
	}
	late := int64(0)
	u.ObserveScope(ScopeSample{Step: &late, TrainingLoss: &value})
	if got := u.scope.series[scopeTrain].points; len(got) != scopeHistoryLimit || got[0].step != 10 || got[len(got)-1].step != scopeHistoryLimit+9 {
		t.Fatal("scope should retain the newest steps in a bounded window")
	}
}

func scopeFrameText(f *render.Frame) string {
	var b strings.Builder
	for i, c := range f.Cells {
		if c.Rune == 0 {
			c.Rune = ' '
		}
		b.WriteRune(c.Rune)
		if (i+1)%f.W == 0 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
