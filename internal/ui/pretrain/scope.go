package pretrain

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/Koshling/kli-petri/internal/render"
)

// ScopeSample is an ASCIIloscope payload. Packet distinguishes omission from null.
type ScopeSample struct {
	Step            *int64   `json:"step"`
	TrainingLoss    *float64 `json:"training_loss"`
	Perplexity      *float64 `json:"perplexity"`
	ValidationLoss  *float64 `json:"validation_loss"`
	GradientNorm    *float64 `json:"gradient_norm"` // Global parameter-gradient L2 norm after unscale and before clipping.
	ClippingLimit   *float64 `json:"gradient_clip_threshold"`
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

func (s ScopeSample) ValidatePacket() error {
	for _, v := range []*int64{s.TotalSteps, s.Tokens, s.TargetTokens} {
		if v != nil && *v < 0 {
			return fmt.Errorf("asciiloscope counts must be nonnegative")
		}
	}
	bounded := [...]struct {
		name   string
		value  *float64
		lo, hi float64
	}{
		{"token_accuracy", s.Accuracy, 0, 1}, {"perplexity", s.Perplexity, 1, math.Inf(1)},
		{"gradient_norm", s.GradientNorm, 0, math.Inf(1)}, {"gradient_clip_threshold", s.ClippingLimit, 0, math.Inf(1)},
		{"prediction_entropy", s.Entropy, 0, math.Inf(1)}, {"tokens_per_second", s.TokensPerSecond, 0, math.Inf(1)},
		{"step_time_ms", s.StepTimeMS, 0, math.Inf(1)},
	}
	for _, field := range bounded {
		if finiteReading(field.value) && (*field.value < field.lo || *field.value > field.hi) {
			return fmt.Errorf("asciiloscope %s out of range", field.name)
		}
	}
	return nil
}

const scopeHistoryLimit = 256

type timedPoint struct {
	time, step int64
	value      float64
}

func insertPoint(points []timedPoint, p timedPoint, limit int) []timedPoint {
	at := sort.Search(len(points), func(i int) bool { return points[i].time > p.time })
	if len(points) == limit {
		if at > 0 {
			copy(points[:at-1], points[1:at])
			points[at-1] = p
		}
		return points
	}
	return slices.Insert(points, at, p)
}

type scopeSeries struct {
	at, step int64
	current  *float64
	points   []timedPoint
}

type scopeCounter struct {
	at      int64
	current *int64
	special float64
}

func (c scopeCounter) reading() string {
	if !finite(c.special) {
		return fmt.Sprint(c.special)
	}
	return scopeCount(c.current)
}

type scopeState struct {
	series    [scopeMetricCount + 1]scopeSeries
	counters  [3]scopeCounter
	seen      bool
	step      int64
	selected  int
	synthetic bool
	bestLoss  *float64
}

func (u *UI) ObserveScope(sample ScopeSample) { u.ObserveScopePacket(sample, nil) }

func (u *UI) ObserveScopePacket(sample ScopeSample, packet *Packet) {
	if sample.Step == nil || *sample.Step < 0 {
		return
	}
	s := &u.scope
	at, step := *sample.Step, *sample.Step
	if packet != nil {
		at = packet.Time
	}
	s.seen = true
	s.step = max(step, s.step)
	s.synthetic = s.synthetic || sample.Synthetic
	values := [...]struct {
		name  string
		value *float64
	}{
		{"training_loss", sample.TrainingLoss}, {"validation_loss", sample.ValidationLoss},
		{"gradient_norm", sample.GradientNorm}, {"prediction_entropy", sample.Entropy},
		{"token_accuracy", sample.Accuracy}, {"learning_rate", sample.LearningRate},
		{"gradient_clip_threshold", sample.ClippingLimit}, {"tokens_per_second", sample.TokensPerSecond},
		{"step_time_ms", sample.StepTimeMS}, {"perplexity", sample.Perplexity},
	}
	for i, v := range values {
		if packet == nil && v.value == nil || packet != nil && !packet.Fields.Has(v.name) {
			continue
		}
		series := &s.series[i]
		if at >= series.at {
			series.at, series.step, series.current = at, step, v.value
		}
		if v.value == nil {
			continue
		}
		if i < scopeMetricCount {
			series.points = insertPoint(series.points, timedPoint{at, step, *v.value}, scopeHistoryLimit)
		}
		if i == scopeTrain && finite(*v.value) && (s.bestLoss == nil || *v.value < *s.bestLoss) {
			s.bestLoss = v.value
		}
	}
	for i, v := range [...]struct {
		name  string
		value *int64
	}{
		{"total_steps", sample.TotalSteps}, {"processed_tokens", sample.Tokens}, {"target_tokens", sample.TargetTokens},
	} {
		if packet == nil && v.value == nil || packet != nil && !packet.Fields.Has(v.name) || at < s.counters[i].at {
			continue
		}
		c := scopeCounter{at: at, current: v.value}
		if packet != nil {
			c.special = packet.SpecialCounts[v.name]
		}
		s.counters[i] = c
	}
}

func (s *scopeState) reading(i int) string {
	p := s.series[i].current
	if p == nil {
		return "--"
	}
	v := *p
	if i == scopeAccuracy && finite(v) {
		v *= 100
	}
	return fmt.Sprintf("%.4g", v)
}

func (s *scopeState) domain(traces [scopeMetricCount][]render.PlotPoint) (int64, int64) {
	if !s.seen {
		return -1, -1
	}
	first := s.step
	for _, trace := range traces {
		if len(trace) != 0 {
			first = min(first, trace[0].Step)
		}
	}
	return first, s.step
}

const (
	scopeTrain = iota
	scopeValidation
	scopeGrad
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
	{"PREDICTION ENTROPY", scopeEntropy},
	{"TOKEN ACCURACY (%)", scopeAccuracy},
	{"LEARNING RATE", scopeLR},
}

func (s *scopeState) traces() [scopeMetricCount][]render.PlotPoint {
	var traces [scopeMetricCount][]render.PlotPoint
	for i := range traces {
		series := s.series[i].points
		if len(series) == 0 {
			continue
		}
		points := make([]render.PlotPoint, 0, len(series))
		for _, p := range series {
			n := p.value
			if i == scopeAccuracy && finite(n) {
				n *= 100
			}
			points = append(points, render.PlotPoint{Step: p.step, Value: n})
		}
		// The visual axis stays in training steps; freshness and eviction use time.
		sort.SliceStable(points, func(a, b int) bool { return points[a].Step < points[b].Step })
		traces[i] = points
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
	traces := s.traces()
	first, last := s.domain(traces)
	selected := scopeSignals[s.selected]
	loss := []render.PlotTrace{
		{Points: traces[scopeTrain], Color: render.BrightBlue, Marker: '*', Stroke: ':'},
		{Points: traces[scopeValidation], Color: render.BrightWhite, Marker: 'v'},
	}
	signal := []render.PlotTrace{{Points: traces[selected.metric], Color: render.BrightBlue, Marker: '*', Stroke: ':'}}
	signalLegend := fmt.Sprintf("* %s", s.reading(selected.metric))
	if selected.metric == scopeGrad && len(traces[scopeClip]) > 0 {
		signal = append([]render.PlotTrace{{Points: traces[scopeClip], Color: render.Yellow, Marker: '+', Stroke: '-'}}, signal...)
		signalLegend += "   + Clip " + s.reading(scopeClip)
	}
	lossLegend := "* Training " + s.reading(scopeTrain) + "   v Validation " + s.reading(scopeValidation)
	if val := s.series[scopeValidation]; val.current != nil {
		lossLegend += fmt.Sprintf(" @%d", val.step)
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

func scopeHistory(points []render.PlotPoint, width int) string {
	if width <= 0 {
		return ""
	}
	points = points[max(0, len(points)-24):]
	var values [24]float64
	for i, point := range points {
		values[i] = point.Value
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
	convergence("Train loss", u.scope.reading(scopeTrain), scopeTrain)
	convergence("Val loss", u.scope.reading(scopeValidation), -1)
	best := math.Inf(1)
	for _, p := range traces[scopeTrain] {
		if finite(p.Value) {
			best = min(best, p.Value)
		}
	}
	if finite(best) {
		convergence("Window best", fmt.Sprintf("%.4g", best), -1)
	}
	convergence("Accuracy %", u.scope.reading(scopeAccuracy), -1)
	convergence("Entropy", u.scope.reading(scopeEntropy), -1)

	optimization := column(1, "OPTIMIZATION")
	optimization("Learn rate", u.scope.reading(scopeLR), scopeLR)
	optimization("Grad norm", u.scope.reading(scopeGrad), scopeGrad)
	optimization("Clip limit", u.scope.reading(scopeClip), -1)

	training := column(2, "TRAINING")
	training("Tok/s", u.scope.reading(scopeThroughput), scopeThroughput)
	training("Step ms", u.scope.reading(scopeStepTime), -1)
	total, tokens, target := u.scope.counters[0], u.scope.counters[1], u.scope.counters[2]
	if u.scope.seen {
		training("Steps", scopeCount(&step)+" / "+total.reading(), -1)
	} else {
		training("Steps", "--", -1)
	}
	if total.current != nil && *total.current > 0 {
		training("", progress(float64(step), float64(*total.current), min(24, f.W-f.W*2/3-5)), -1)
	}
	if tokens.current != nil || target.current != nil || !finite(tokens.special) || !finite(target.special) {
		training("Tokens", tokens.reading()+" / "+target.reading(), -1)
	}
}

func scopeCount(n *int64) string {
	if n == nil {
		return "--"
	}
	return fmt.Sprint(*n)
}
