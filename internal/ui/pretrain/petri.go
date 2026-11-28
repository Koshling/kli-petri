package pretrain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

// PetriSample is a provisional snapshot of externally measured signals.
type PetriSample struct {
	Model       string            `json:"model"`
	Layers      int               `json:"layers"`
	Step        *int64            `json:"step"`
	NextFocusT  *int64            `json:"next_focus_t"`
	Focus       PetriFocus        `json:"focus"`
	Activations petriMatrix       `json:"activations"` // Outputs of the focused component.
	Gradients   petriMatrix       `json:"gradients"`   // Loss derivatives for the same output cells.
	Attention   *PetriAttention   `json:"attention"`
	TopK        []PetriPrediction `json:"top_k"` // Predictions at the entire model's output.
	Entropy     *float64          `json:"entropy"`
	Synthetic   bool              `json:"synthetic"`
}

type petriMatrix [][]float64

func (m *petriMatrix) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if !bytes.Equal(data, []byte("null")) && bytes.Contains(data, []byte("null")) {
		return fmt.Errorf("petri matrix cells and rows cannot be null")
	}
	// The standard decoder would silently turn null cells into zeroes.
	return json.Unmarshal(data, (*[][]float64)(m))
}

type PetriFocus struct {
	Layer      *int   `json:"layer"` // Zero-based.
	Module     string `json:"module"`
	Parameters *int64 `json:"parameters,omitempty"`
}

type PetriPrediction struct {
	Token       string  `json:"token"`
	Probability float64 `json:"probability"`
}

func (s PetriSample) Validate() error {
	if s.Model == "" || len(s.Model) > 80 || s.Step == nil || *s.Step < 0 {
		return fmt.Errorf("petri requires a model name of up to 80 bytes and a nonnegative step")
	}
	if s.Layers < 1 || s.Layers > 4096 || s.Focus.Layer == nil || *s.Focus.Layer < 0 || *s.Focus.Layer >= s.Layers {
		return fmt.Errorf("petri focus layer must be within the declared model")
	}
	if s.NextFocusT != nil && *s.NextFocusT < 0 {
		return fmt.Errorf("petri next_focus_t must be nonnegative")
	}
	switch s.Focus.Module {
	case "attention", "mlp", "norm", "residual", "output":
	default:
		return fmt.Errorf("unknown petri focus module %q", s.Focus.Module)
	}
	if s.Focus.Parameters != nil && *s.Focus.Parameters < 0 {
		return fmt.Errorf("petri focus parameter count must be nonnegative")
	}
	for _, matrix := range [][][]float64{s.Activations, s.Gradients} {
		if len(matrix) == 0 {
			continue
		}
		width := len(matrix[0])
		if len(matrix) > 64 || width < 1 || width > 128 {
			return fmt.Errorf("petri slice must fit within 64 rows by 128 columns")
		}
		for _, row := range matrix {
			if len(row) != width {
				return fmt.Errorf("petri slice must be rectangular")
			}

		}
	}
	if len(s.Activations) != 0 && len(s.Gradients) != 0 &&
		(len(s.Activations) != len(s.Gradients) || len(s.Activations[0]) != len(s.Gradients[0])) {
		return fmt.Errorf("petri gradients must match the activation slice shape")
	}
	if s.Attention != nil {
		if s.Focus.Module != "attention" {
			return fmt.Errorf("petri attention matrix requires an attention focus")
		}
		if err := s.Attention.validate(); err != nil {
			return err
		}
	}
	if len(s.TopK) > 32 {
		return fmt.Errorf("petri top_k accepts up to 32 candidates")
	}
	mass := 0.0
	for _, candidate := range s.TopK {
		p := candidate.Probability
		if len(candidate.Token) > 80 || finite(p) && (p < 0 || p > 1) {
			return fmt.Errorf("petri candidates require tokens of up to 80 bytes and probabilities from 0 to 1")
		}
		if finite(p) {
			mass += p
		}
	}
	if mass > 1.000001 {
		return fmt.Errorf("petri top_k probabilities exceed total mass of 1")
	}
	if s.Entropy != nil && finite(*s.Entropy) && *s.Entropy < 0 {
		return fmt.Errorf("finite petri entropy must be nonnegative")
	}
	return nil
}

const (
	DefaultPetriTransitionDuration = 900 * time.Millisecond
	petriLocalMove                 = 190 * time.Millisecond
)

type petriTarget struct {
	model, module string
	layer, layers int
}

func targetOf(s *PetriSample) petriTarget {
	return petriTarget{s.Model, s.Focus.Module, *s.Focus.Layer, s.Layers}
}

type petriState struct {
	current, target, queued *PetriSample
	latest                  *PetriSample // Measurement state; aliases one of the camera snapshots.
	lastPacketTime          int64
	probe                   probeSchedule
	from, lastRouteStart    petriTarget
	elapsed, duration       time.Duration
	transitionDuration      time.Duration
	full                    bool
	synthetic               bool
	signalElapsed           time.Duration
	signalVisible           bool
}

func (u *UI) SetPetriTransitionDuration(duration time.Duration) {
	u.petri.transitionDuration = duration
}

func (u *UI) ObservePetriPacket(sample PetriSample, packet *Packet, historical bool) bool {
	return u.ObservePetriPacketAt(sample, packet, historical, time.Now())
}

func (u *UI) ObservePetriPacketAt(sample PetriSample, packet *Packet, historical bool, now time.Time) bool {
	s := &u.petri
	if packet != nil {
		if packet.Time < s.lastPacketTime {
			return false
		}
		s.lastPacketTime = packet.Time
		if u.Run.Kind != "end" && packet.Time >= u.Run.Time {
			sameFocus := s.latest != nil && targetOf(s.latest) == targetOf(&sample)
			s.probe.observe(packet.Time, sameFocus, packet.Fields.Has("next_focus_t"), sample.NextFocusT, historical, now)
		}
	}
	u.observePetri(sample, !historical && u.Tab == 0)
	return true
}

func (u *UI) ObservePetri(sample PetriSample) {
	u.observePetri(sample, u.Tab == 0)
}

func (u *UI) RestorePetri(sample PetriSample) {
	u.observePetri(sample, false)
}

func (u *UI) observePetri(sample PetriSample, animate bool) {
	s := &u.petri
	s.synthetic = s.synthetic || sample.Synthetic
	sample.TopK = slices.Clone(sample.TopK)
	sort.SliceStable(sample.TopK, func(i, j int) bool {
		a, b := sample.TopK[i].Probability, sample.TopK[j].Probability
		if finite(a) != finite(b) {
			return finite(a)
		}
		return finite(a) && a > b
	})
	s.latest = &sample
	if !animate {
		s.finishTransition()
		s.signalElapsed = 0
		s.current = &sample
	} else {
		s.observe(&sample)
	}
}

func (s *petriState) observe(sample *PetriSample) {
	if s.current == nil {
		s.current = sample
		return
	}
	destination := targetOf(sample)
	if s.target != nil {
		// Keep the camera path stable while accepting updates. The newest
		// different focus starts after this acquisition, with no unbounded queue.
		if destination == targetOf(s.target) {
			s.target, s.queued = sample, nil
		} else {
			s.queued = sample
		}
		return
	}
	current := targetOf(s.current)
	if current == destination {
		if (s.current.Attention == nil) != (sample.Attention == nil) {
			s.signalElapsed = 0
		}
		s.current = sample
		return
	}
	local := current.model == destination.model && current.layers == destination.layers &&
		current.module == destination.module && abs(current.layer-destination.layer) == 1
	s.start(current, sample, !local)
	if !local {
		s.lastRouteStart = current
	}
}

func (s *petriState) start(from petriTarget, target *PetriSample, full bool) {
	s.signalElapsed = 0
	duration := petriLocalMove
	if full {
		duration = s.transitionDuration
		if duration <= 0 {
			duration = DefaultPetriTransitionDuration
		}
	}
	s.from, s.target, s.elapsed, s.duration = from, target, 0, duration
	s.full = full
}

func (s *petriState) replay() bool {
	if s.current == nil || s.target != nil {
		return false
	}
	from := s.lastRouteStart
	if from.layers == 0 {
		from = targetOf(s.current)
	}
	s.start(from, s.current, true)
	return true
}

func (s *petriState) advance(dt time.Duration) {
	if s.target == nil {
		return
	}
	s.elapsed += dt
	if s.elapsed >= s.duration {
		queued := s.queued
		s.queued = nil
		s.finishTransition()
		if queued != nil {
			s.observe(queued)
		}
	}
}

func (s *petriState) finishTransition() {
	if s.target != nil {
		s.current = s.target
	}
	if s.queued != nil {
		s.current = s.queued
	}
	s.target, s.queued, s.elapsed, s.duration = nil, nil, 0, 0
	s.full = false
}

func (s *petriState) progress() float64 {
	return float64(s.elapsed) / float64(s.duration)
}

type petriArea struct{ x, y, w, h int }

const petriPanelTop = 5

func (u *UI) drawPetri(f *render.Frame) {
	const top = petriPanelTop
	s := &u.petri
	s.signalVisible = false
	h := f.H - top
	if h < 1 || f.W < 3 {
		return
	}
	if s.target != nil && s.full {
		u.drawPetriTransition(f, petriArea{0, top, f.W, h})
		return
	}

	side := max(1, f.W*38/100)
	middle := f.W - 2*side
	right := side + middle
	upper := (h + 1) / 2
	observed := s.current
	if s.target != nil {
		observed = s.target
	}
	u.drawPetriMap(f, petriArea{0, top, side, upper}, observed)
	u.petriHeat(f, petriArea{0, top + upper, side, h - upper}, observed, true)
	u.drawPetriFocus(f, petriArea{side, top, middle, h}, observed)
	u.drawPetriSignal(f, petriArea{right, top, side, upper}, observed)
	u.petriPrediction(f, petriArea{right, top + upper, side, h - upper}, observed)
}

func (u *UI) drawPetriFocus(f *render.Frame, a petriArea, s *PetriSample) {
	title := "CURRENT FOCUS"
	if a.w < 17 {
		title = "FOCUS"
	}
	u.panel(f, a.x, a.y, a.w, a.h, title, render.BrightGreen)
	w := a.w - 4
	if w < 1 || a.h < 3 {
		return
	}
	row := a.y + 1
	write := func(label string, color render.Color) {
		if row < a.y+a.h-1 {
			f.Text(a.x+2, row, w, label, color)
		}
		row++
	}
	if s == nil {
		write("AWAITING SNAPSHOT", render.White)
		return
	}
	write(fmt.Sprintf("Layer L%02d / %d", *s.Focus.Layer, s.Layers), render.BrightGreen)
	write("Module "+s.Focus.Module, render.White)
	write(fmt.Sprintf("Step %d", *s.Step), render.White)
	write(s.Model, render.BrightBlack)
	if s.Focus.Parameters != nil {
		write(fmt.Sprintf("Params %d", *s.Focus.Parameters), render.White)
	}
	row++
	if len(s.Activations) > 0 {
		write(fmt.Sprintf("Act  %dx%d", len(s.Activations), len(s.Activations[0])), render.White)
	}
	if len(s.Gradients) > 0 {
		write(fmt.Sprintf("Grad %dx%d", len(s.Gradients), len(s.Gradients[0])), render.White)
	}
	if len(s.TopK) > 0 {
		write(fmt.Sprintf("Top-1 %.1f%%", s.TopK[0].Probability*100), render.White)
	}
	if s.Entropy != nil {
		write(fmt.Sprintf("Entropy %.3g nats", *s.Entropy), render.White)
	}
	if a.h >= 13 {
		f.Text(a.x+2, a.y+a.h-2, w, "[F] Camera replay", render.BrightBlack)
	}
}

func (u *UI) petriHeat(f *render.Frame, a petriArea, s *PetriSample, gradient bool) {
	title := "ACTIVATIONS"
	if gradient {
		title = "GRADIENTS"
	}
	u.panel(f, a.x, a.y, a.w, a.h, title, render.BrightGreen)
	w, h := a.w-4, a.h-3
	if w < 1 || h < 1 {
		return
	}
	var matrix [][]float64
	if s != nil {
		matrix = s.Activations
		if gradient {
			matrix = s.Gradients
		}
	}
	if len(matrix) == 0 {
		f.Text(a.x+2, a.y+1, w, "NO SAMPLES", render.BrightBlack)
		return
	}
	peak, hasFinite, hasSpecial := matrixPeak(matrix)
	reading := "--"
	if hasFinite {
		reading = fmt.Sprintf("%.3g", peak)
	}
	legend := "+green -gray  peak " + reading
	if gradient {
		legend = "magnitude   peak " + reading
	}
	if hasSpecial {
		legend = "peak " + reading + "  ? nonfinite"
	} else if len(legend) > w {
		legend = "peak " + reading
	}
	f.Text(a.x+2, a.y+1, w, legend, render.BrightBlack)
	drawPetriField(f, petriArea{a.x + 2, a.y + 2, w, h}, matrix, peak, gradient)
}

func matrixPeak(matrix [][]float64) (peak float64, hasFinite, hasSpecial bool) {
	for _, row := range matrix {
		for _, v := range row {
			if finite(v) {
				hasFinite = true
				peak = max(peak, math.Abs(v))
			} else {
				hasSpecial = true
			}
		}
	}
	return
}

// Each screen cell shows the largest absolute sample in its rectangular bin.
func drawPetriField(f *render.Frame, a petriArea, matrix [][]float64, peak float64, gradient bool) {
	levels := []rune(".:-=+*#%@")
	if gradient {
		levels = []rune(".▁▂▃▄▅▆▇█")
	}
	rows, cols := len(matrix), len(matrix[0])
	for y := 0; y < a.h; y++ {
		y0, y1 := y*rows/a.h, (y+1)*rows/a.h
		for x := 0; x < a.w; x++ {
			x0, x1 := x*cols/a.w, (x+1)*cols/a.w
			v := 0.0
			special := false
			for _, row := range matrix[y0:max(y0+1, y1)] {
				for _, v1 := range row[x0:max(x0+1, x1)] {
					if !finite(v1) {
						special = true
						continue
					}
					if math.Abs(v1) > math.Abs(v) {
						v = v1
					}
				}
			}
			if special {
				f.Put(a.x+x, a.y+y, render.Cell{Rune: '?', FG: render.BrightYellow})
				continue
			}
			level := 0
			if peak > 0 {
				level = int(math.Round(math.Abs(v) / peak * float64(len(levels)-1)))
			}
			color := render.BrightBlack
			if level > 0 {
				color = render.Green
				if level >= 5 {
					color = render.BrightGreen
				}
				if !gradient && v < 0 {
					color = render.White
				}
			}
			f.Put(a.x+x, a.y+y, render.Cell{Rune: levels[level], FG: color})
		}
	}
}

func (u *UI) petriPrediction(f *render.Frame, a petriArea, s *PetriSample) {
	title := "PREDICTION DISTRIBUTION"
	if a.w < 26 {
		title = "PREDICTIONS"
	}
	u.panel(f, a.x, a.y, a.w, a.h, title, render.BrightGreen)
	w := a.w - 4
	if w < 1 || a.h < 3 {
		return
	}
	x, y := a.x+2, a.y+1
	if s == nil || len(s.TopK) == 0 {
		f.Text(x, y, w, "NO TOP-K SAMPLES", render.BrightBlack)
		return
	}
	mass := 0.0
	for _, candidate := range s.TopK {
		if finite(candidate.Probability) {
			mass += candidate.Probability
		}
	}
	if a.h >= 5 {
		legend := fmt.Sprintf("Top-%d mass %.1f%%", len(s.TopK), mass*100)
		if s.Entropy != nil {
			legend += fmt.Sprintf("  |  H %.3g nats", *s.Entropy)
		}
		if len(legend)+15 <= w {
			legend += " | Model output"
		}
		f.Text(x, y, w, legend, render.BrightBlack)
		y++
	}
	visible := min(len(s.TopK), a.y+a.h-1-y)
	for i, candidate := range s.TopK[:visible] {
		reading := fmt.Sprintf("%6.1f%%", 100*candidate.Probability)
		if !finite(candidate.Probability) {
			reading = fmt.Sprintf("%7g", candidate.Probability)
		}
		labelW := max(0, w-len(reading))
		if w >= 23 {
			labelW = min(20, labelW-9)
		}
		label := fmt.Sprintf("%2d %q", i+1, candidate.Token)
		f.Text(x, y+i, labelW, label, render.White)
		f.Text(x+labelW, y+i, w-labelW, reading, render.White)
		barX := labelW + len(reading) + 1
		f.Text(x+barX, y+i, w-barX, progress(candidate.Probability, 1, w-barX), render.Green)
	}
}
