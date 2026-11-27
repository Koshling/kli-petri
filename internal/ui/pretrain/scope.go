package pretrain

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/Koshling/kli-petri/internal/render"
)

// ScopeSample is a provisional JSONL record. Nil measurements are absent.
type ScopeSample struct {
	Step            *int64   `json:"step"`
	TrainingLoss    *float64 `json:"training_loss"`
	Perplexity      *float64 `json:"perplexity"`
	ValidationLoss  *float64 `json:"validation_loss"`
	GradientNorm    *float64 `json:"gradient_norm"` // Before clipping.
	ClippingLimit   *float64 `json:"gradient_clip_threshold"`
	UpdateRatio     *float64 `json:"update_weight_ratio"`
	Entropy         *float64 `json:"prediction_entropy"`
	Accuracy        *float64 `json:"token_accuracy"` // Fraction in [0,1].
	LearningRate    *float64 `json:"learning_rate"`
	TokensPerSecond *float64 `json:"tokens_per_second"`
	StepTimeMS      *float64 `json:"step_time_ms"`
	TotalSteps      *int64   `json:"total_steps"`
	Tokens          *int64   `json:"processed_tokens"`
	TargetTokens    *int64   `json:"target_tokens"`
	Synthetic       bool     `json:"synthetic"`
}

const scopeHistoryLimit = 256

type scopeState struct {
	samples   []ScopeSample
	selected  int
	synthetic bool
	bestLoss  *float64
}

func (u *UI) ObserveScope(sample ScopeSample) {
	if sample.Step == nil || *sample.Step < 0 {
		return
	}
	s := &u.scope
	s.synthetic = s.synthetic || sample.Synthetic
	if v := sample.TrainingLoss; v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) && (s.bestLoss == nil || *v < *s.bestLoss) {
		best := *v
		s.bestLoss = &best
	}
	at := sort.Search(len(s.samples), func(i int) bool { return *s.samples[i].Step > *sample.Step })
	if len(s.samples) == scopeHistoryLimit {
		if at == 0 {
			return
		}
		copy(s.samples[:at-1], s.samples[1:at])
		s.samples[at-1] = sample
		return
	}
	if s.samples == nil {
		s.samples = make([]ScopeSample, 0, scopeHistoryLimit)
	}
	s.samples = slices.Insert(s.samples, at, sample)
}

const (
	scopeTrain = iota
	scopeValidation
	scopeGrad
	scopeUpdate
	scopeEntropy
	scopeAccuracy
	scopeLR
	scopeClip
	scopeThroughput
	scopeStepTime
	scopeMetricCount
)

var scopeSignals = [...]struct {
	title  string
	metric int
}{
	{"GRADIENT NORM", scopeGrad},
	{"UPDATE / WEIGHT RATIO", scopeUpdate},
	{"PREDICTION ENTROPY", scopeEntropy},
	{"TOKEN ACCURACY (%)", scopeAccuracy},
	{"LEARNING RATE", scopeLR},
}

func (s *scopeState) traces() [scopeMetricCount][]render.PlotPoint {
	var traces [scopeMetricCount][]render.PlotPoint
	for _, sample := range s.samples {
		values := [...]*float64{sample.TrainingLoss, sample.ValidationLoss, sample.GradientNorm, sample.UpdateRatio, sample.Entropy, sample.Accuracy, sample.LearningRate, sample.ClippingLimit, sample.TokensPerSecond, sample.StepTimeMS}
		for i, v := range values {
			if v == nil {
				continue
			}
			n := *v
			if i == scopeAccuracy {
				n *= 100
			}
			if !math.IsNaN(n) && !math.IsInf(n, 0) {
				traces[i] = append(traces[i], render.PlotPoint{Step: *sample.Step, Value: n})
			}
		}
	}
	return traces
}

func (u *UI) drawScope(f *render.Frame) {
	const top = 4
	available := f.H - top
	if available < 1 {
		return
	}
	s := &u.scope
	first, last := int64(-1), int64(-1)
	if len(s.samples) > 0 {
		first = *s.samples[0].Step
		last = *s.samples[len(s.samples)-1].Step
	}
	traces := s.traces()
	selected := scopeSignals[s.selected]
	loss := []render.PlotTrace{
		{Points: traces[scopeTrain], Color: render.BrightBlue, Marker: '*', Stroke: ':'},
		{Points: traces[scopeValidation], Color: render.BrightWhite, Marker: 'v'},
	}
	signal := []render.PlotTrace{{Points: traces[selected.metric], Color: render.BrightBlue, Marker: '*', Stroke: ':'}}
	signalLegend := fmt.Sprintf("* %s", scopeReading(traces[selected.metric]))
	if selected.metric == scopeGrad && len(traces[scopeClip]) > 0 {
		signal = append([]render.PlotTrace{{Points: traces[scopeClip], Color: render.Yellow, Marker: '+', Stroke: '-'}}, signal...)
		signalLegend += "   + Clip " + scopeReading(traces[scopeClip])
	}
	lossLegend := "* Training " + scopeReading(traces[scopeTrain]) + "   v Validation " + scopeReading(traces[scopeValidation])
	if val := traces[scopeValidation]; len(val) > 0 {
		lossLegend += fmt.Sprintf(" @%d", val[len(val)-1].Step)
	}

	graphH := min(available, max(8, available/2))
	if f.W >= 60 {
		split := f.W / 2
		u.scopePlot(f, 0, top, split, graphH, "LOSS", lossLegend, first, last, loss)
		u.scopePlot(f, split, top, f.W-split, graphH, "[S] "+selected.title, signalLegend, first, last, signal)
	} else {
		graphH = min(available, max(16, available*2/3))
		split := graphH / 2
		u.scopePlot(f, 0, top, f.W, split, "LOSS", lossLegend, first, last, loss)
		u.scopePlot(f, 0, top+split, f.W, graphH-split, "[S] "+selected.title, signalLegend, first, last, signal)
	}
	u.scopeDetails(f, top+graphH, available-graphH, last, traces)
}

func (u *UI) scopePlot(f *render.Frame, x, y, w, h int, title, legend string, first, last int64, traces []render.PlotTrace) {
	u.panel(f, x, y, w, h, title, render.BrightBlue)
	if h < 3 {
		return
	}
	f.Text(x+2, y+1, w-4, legend, render.White)
	render.DrawPlot(f, x+2, y+2, w-4, h-3, first, last, traces...)
}

func scopeReading(points []render.PlotPoint) string {
	if len(points) == 0 {
		return "--"
	}
	return fmt.Sprintf("%.4g", points[len(points)-1].Value)
}

func scopeHistory(points []render.PlotPoint, width int) string {
	if width <= 0 {
		return ""
	}
	points = points[max(0, len(points)-24):]
	var values [24]float64
	for i, p := range points {
		values[i] = p.Value
	}
	return spark(values[:len(points)], width)
}

func (u *UI) scopeDetails(f *render.Frame, y, h int, step int64, traces [scopeMetricCount][]render.PlotPoint) {
	if h <= 0 {
		return
	}
	column := func(i int, title string) func(string, string, int) {
		x := f.W * i / 3
		w := f.W*(i+1)/3 - x
		u.panel(f, x, y, w, h, title, render.BrightBlue)
		if len(title)+4 > w {
			f.Text(x+1, y, w-2, title, render.BrightBlue)
		}
		row := y + 2
		if h < 8 {
			row = y + 1
		}
		return func(label, reading string, metric int) {
			if row >= y+h-1 {
				return
			}
			line := label + " " + reading
			f.Text(x+2, row, w-4, line, render.White)
			if metric >= 0 {
				offset := len(line) + 2
				f.Text(x+2+offset, row, min(24, w-4-offset), scopeHistory(traces[metric], min(24, w-4-offset)), render.BrightBlue)
			}
			row++
		}
	}
	convergence := column(0, "CONVERGENCE")
	convergence("Train loss", scopeReading(traces[scopeTrain]), scopeTrain)
	convergence("Val loss", scopeReading(traces[scopeValidation]), -1)
	if train := traces[scopeTrain]; len(train) > 0 {
		best := train[0].Value
		for _, p := range train[1:] {
			best = min(best, p.Value)
		}
		convergence("Window best", fmt.Sprintf("%.4g", best), -1)
	}
	convergence("Accuracy %", scopeReading(traces[scopeAccuracy]), -1)
	convergence("Entropy", scopeReading(traces[scopeEntropy]), -1)

	optimization := column(1, "OPTIMIZATION")
	optimization("Learn rate", scopeReading(traces[scopeLR]), scopeLR)
	optimization("Grad norm", scopeReading(traces[scopeGrad]), scopeGrad)
	optimization("Clip limit", scopeReading(traces[scopeClip]), -1)
	optimization("Update/weight", scopeReading(traces[scopeUpdate]), -1)

	training := column(2, "TRAINING")
	training("Tok/s", scopeReading(traces[scopeThroughput]), scopeThroughput)
	training("Step ms", scopeReading(traces[scopeStepTime]), -1)
	var total, tokens, target *int64
	for _, sample := range u.scope.samples {
		if sample.TotalSteps != nil {
			total = sample.TotalSteps
		}
		if sample.Tokens != nil {
			tokens = sample.Tokens
		}
		if sample.TargetTokens != nil {
			target = sample.TargetTokens
		}
	}
	if len(u.scope.samples) > 0 {
		training("Steps", scopeCount(&step)+" / "+scopeCount(total), -1)
	} else {
		training("Steps", "--", -1)
	}
	if total != nil && *total > 0 {
		training("", progress(float64(step), float64(*total), min(24, f.W-f.W*2/3-5)), -1)
	}
	if tokens != nil || target != nil {
		training("Tokens", scopeCount(tokens)+" / "+scopeCount(target), -1)
	}
}

func scopeCount(n *int64) string {
	if n == nil {
		return "--"
	}
	return fmt.Sprint(*n)
}
