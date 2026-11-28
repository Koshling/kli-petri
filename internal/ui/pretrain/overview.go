package pretrain

import (
	"fmt"
	"math"
	"strings"

	"github.com/Koshling/kli-petri/internal/render"
)

type OverviewPassport struct {
	Name             string `json:"name"`
	Parameters       *int64 `json:"parameters"`
	Architecture     string `json:"architecture"`
	Layers           *int64 `json:"layers"`
	Dataset          string `json:"dataset"`
	Hardware         string `json:"hardware"`
	WeightFormat     string `json:"weight_format"`
	ComputePrecision string `json:"compute_precision"`
	Quantization     string `json:"quantization"`
	Optimizer        string `json:"optimizer"`
	Stage            string `json:"stage"`
	Synthetic        bool   `json:"synthetic"`
}

func (p OverviewPassport) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("overview record requires a project name")
	}
	for _, n := range []*int64{p.Parameters, p.Layers} {
		if n != nil && *n < 1 {
			return fmt.Errorf("overview parameter and layer counts must be positive")
		}
	}
	for _, field := range []string{p.Name, p.Architecture, p.Dataset, p.Hardware, p.WeightFormat, p.ComputePrecision, p.Quantization, p.Optimizer, p.Stage} {
		if len(field) > 256 {
			return fmt.Errorf("overview passport fields are limited to 256 bytes")
		}
	}
	return nil
}

func (u *UI) ObserveOverview(p OverviewPassport) { u.passport = p }

func (u *UI) drawOverview(f *render.Frame) {
	const top = 4
	h := f.H - top
	if h <= 0 {
		return
	}
	header := min(h, max(3, h/4))
	if h >= 14 {
		header = max(8, header)
	}
	left := f.W * 3 / 5
	u.drawOverviewPassport(f, petriArea{0, top, left, header}, petriArea{left, top, f.W - left, header})
	modules := [...]func(*render.Frame, petriArea){u.overviewPetri, u.overviewScope, u.overviewTechnical, u.overviewText}
	for i, draw := range modules {
		x := f.W * i / 4
		draw(f, petriArea{x, top + header, f.W*(i+1)/4 - x, h - header})
	}
}

func (u *UI) overviewTokens() (done, target *int64) {
	for i := len(u.scope.samples) - 1; i >= 0 && (done == nil || target == nil); i-- {
		s := u.scope.samples[i]
		if done == nil && s.Tokens != nil && *s.Tokens >= 0 {
			done = s.Tokens
		}
		if target == nil && s.TargetTokens != nil && *s.TargetTokens > 0 {
			target = s.TargetTokens
		}
	}
	return
}

func (u *UI) drawOverviewPassport(f *render.Frame, a, art petriArea) {
	u.panel(f, a.x, a.y, a.w, a.h, "PROJECT PASSPORT", render.White)
	p := u.passport
	if p.Name == "" && u.petri.current != nil {
		p.Name = u.petri.current.Model
	}
	if p.Layers == nil && u.petri.current != nil {
		n := int64(u.petri.current.Layers)
		p.Layers = &n
	}
	done, target := u.overviewTokens()
	u.drawOverviewArt(f, art, done, target)
	write := func(row int, text string, color render.Color) {
		if row < a.h-1 {
			f.Text(a.x+2, a.y+row, a.w-4, text, color)
		}
	}
	if p.Name == "" {
		p.Name = "AWAITING PROJECT DATA"
	}
	write(1, p.Name, render.BrightWhite)
	if p.Parameters != nil {
		write(2, groupedCount(*p.Parameters)+" PARAMETERS", render.White)
	}
	items := func(parts ...string) string {
		var present []string
		for i := 0; i < len(parts); i += 2 {
			if parts[i+1] != "" {
				present = append(present, parts[i]+" "+parts[i+1])
			}
		}
		return strings.Join(present, "  /  ")
	}
	layers := ""
	if p.Layers != nil {
		layers = fmt.Sprint(*p.Layers)
	}
	rows := []string{
		items("Arch", p.Architecture, "Layers", layers, "Data", p.Dataset),
		items("Hardware", p.Hardware, "Opt", p.Optimizer),
		items("Weights", p.WeightFormat, "Compute", p.ComputePrecision, "Quant", p.Quantization),
		items("Stage", p.Stage),
	}
	if done != nil || target != nil {
		count := func(n *int64) string {
			if n == nil {
				return "--"
			}
			return groupedCount(*n)
		}
		rows = append(rows, "Tokens "+count(done)+" / "+count(target))
	}
	row := 3
	if a.h < 9 && len(rows) > 4 {
		write(row, rows[4], render.White)
		row++
		rows = rows[:4]
	}
	for _, line := range rows {
		if line != "" {
			write(row, line, render.White)
			row++
		}
	}
}

func groupedCount(n int64) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (u *UI) overviewPetri(f *render.Frame, a petriArea) {
	u.panel(f, a.x, a.y, a.w, a.h, "PETRI", render.BrightGreen)
	s := u.petri.current
	if s == nil {
		overviewLines(f, a, a.y+1, render.BrightBlack, "No focus samples")
		return
	}
	w := a.w - 4
	mapH := min(12, max(0, a.h/2-2))
	if mapH >= 2 && w >= 10 {
		drawPetriRail(f, a.x+2, a.y+1, w, mapH, targetOf(s), float64(*s.Focus.Layer))
	}
	row := a.y + mapH + 2
	if w >= 20 && a.h >= 26 {
		drawPetriModule(f, a.x+2, row, w, s.Focus.Module)
		row += 9
	}
	lines := []string{fmt.Sprintf("Layer L%02d / %d", *s.Focus.Layer, s.Layers), "Module " + s.Focus.Module}
	for i, m := range [][][]float64{s.Activations, s.Gradients} {
		if len(m) == 0 {
			continue
		}
		peak := 0.0
		for _, values := range m {
			for _, v := range values {
				peak = max(peak, math.Abs(v))
			}
		}
		lines = append(lines, fmt.Sprintf("%s %dx%d  peak %.3g", []string{"Act", "Grad"}[i], len(m), len(m[0]), peak))
	}
	if len(s.TopK) > 0 {
		lines = append(lines, fmt.Sprintf("Top-1 %.1f%%", s.TopK[0].Probability*100))
	}
	overviewLines(f, a, row, render.White, lines...)
}

func (u *UI) overviewScope(f *render.Frame, a petriArea) {
	title := "ASCIILOSCOPE"
	if a.w < 16 {
		title = "SCOPE"
	}
	u.panel(f, a.x, a.y, a.w, a.h, title, render.BrightBlue)
	first, last := int64(-1), int64(-1)
	if samples := u.scope.samples; len(samples) > 0 {
		first, last = *samples[0].Step, *samples[len(samples)-1].Step
	}
	traces := u.scope.traces()
	plotH := max(0, a.h/2-2)
	if a.w >= 18 && plotH >= 5 {
		overviewLines(f, a, a.y+1, render.BrightBlack, "* Train   v Validation")
		render.DrawPlot(f, a.x+2, a.y+2, a.w-4, plotH, first, last,
			render.PlotTrace{Points: traces[scopeTrain], Color: render.BrightBlue, Marker: '*', Stroke: ':'},
			render.PlotTrace{Points: traces[scopeValidation], Color: render.BrightWhite, Marker: 'v'})
	} else {
		plotH = 0
	}
	best := "--"
	if u.scope.bestLoss != nil {
		best = fmt.Sprintf("%.4g", *u.scope.bestLoss)
	}
	lines := []string{"Train loss " + scopeReading(traces[scopeTrain]), "Val loss " + scopeReading(traces[scopeValidation]),
		"Best loss " + best, "LR " + scopeReading(traces[scopeLR]), "Grad norm " + scopeReading(traces[scopeGrad])}
	for i := len(u.scope.samples) - 1; i >= 0; i-- {
		if p := u.scope.samples[i].Perplexity; p != nil && *p >= 1 {
			lines = append(lines, fmt.Sprintf("Perplexity %.4g", *p))
			break
		}
	}
	overviewLines(f, a, a.y+2+plotH, render.White, lines...)
}

func (u *UI) overviewTechnical(f *render.Frame, a petriArea) {
	u.panel(f, a.x, a.y, a.w, a.h, "TECHNICAL", render.White)
	if !u.Technical.Seen {
		overviewLines(f, a, a.y+1, render.BrightBlack, "No hardware samples")
		return
	}
	t := &u.Technical
	s := t.Latest
	row := a.y + 1
	metrics := s.metrics()
	for _, field := range [...][2]int{{gpuGroup, 0}, {otherGroup, 0}, {gpuGroup, 2}, {otherGroup, 1}} {
		group, i := field[0], field[1]
		if t.known[group]&(1<<i) == 0 {
			continue
		}
		m := metrics[group][i]
		label := m.short
		if label == "" {
			label = m.label
		}
		overviewLines(f, a, row, render.White, label+"  "+m.reading())
		row++
		if a.h >= 17 && m.current != nil && m.total() > 0 && row < a.y+a.h-1 {
			m.drawBar(f, a.x+2, row, a.w-4)
			row++
		}
	}
	for _, energy := range [...]struct {
		label, unit string
		current     *float64
	}{
		{"GPU power", " W", s.PowerW},
		{"GPU energy", " Wh", s.GPUEnergyWh},
		{"System energy", " Wh", s.SystemEnergyWh},
	} {
		if energy.current != nil {
			overviewLines(f, a, row, render.White, energy.label+" "+value(energy.current, energy.unit))
			row++
		}
	}
	for _, temp := range t.temps {
		if row >= a.y+a.h-1 {
			break
		}
		overviewLines(f, a, row, temp.color(), temp.label()+" "+value(temp.Celsius, " C"))
		row++
	}
	for i, stat := range t.stats {
		if stat.count == 0 {
			continue
		}
		tag, unit := []string{"GPU", "CPU", "GPU power"}[i], []string{"%", "%", "W"}[i]
		overviewLines(f, a, row, render.White, fmt.Sprintf("%s avg / peak", tag), fmt.Sprintf(" %.1f / %.1f %s", stat.mean, stat.peak, unit))
		row += 2
	}
}

func (u *UI) overviewText(f *render.Frame, a petriArea) {
	u.panel(f, a.x, a.y, a.w, a.h, "TEXT WALL", render.White)
	w := a.w - 4
	if w < 1 || a.h < 3 {
		return
	}
	if u.textWall.fixedPrompt == "" {
		overviewLines(f, a, a.y+1, render.BrightBlack, "No fixed prompt")
		return
	}
	prompt := wallWrap("> "+u.textWall.fixedPrompt, w)
	prompt = prompt[:min(len(prompt), max(1, min(4, a.h/5)))]
	overviewLines(f, a, a.y+1, render.BrightBlack, prompt...)
	start := a.y + len(prompt) + 2
	available := a.y + a.h - 1 - start
	count := min(4, max(0, available/2))
	entries := u.textWall.timeline.samples()
	if count == 0 || len(entries) == 0 {
		return
	}
	count = min(count, len(entries))
	height := available / count
	previous := -1
	for i := 0; i < count; i++ {
		index := len(entries) - 1
		if count > 1 && i < count-1 {
			first, last := entries[0].step, entries[len(entries)-1].step
			want := float64(last-first) * float64(i) / float64(count-1)
			index = previous + 1
			for next := index + 1; next <= len(entries)-count+i; next++ {
				distance := func(j int) float64 { return math.Abs(float64(entries[j].step-first) - want) }
				if distance(next) >= distance(index) {
					break
				}
				index = next
			}
		}
		previous = index
		entry := entries[index]
		row := start + i*height
		overviewLines(f, a, row, render.BrightBlack, fmt.Sprintf("+ Step %d", entry.step))
		lines := wallWrap(entry.text, w)
		overviewLines(f, a, row+1, render.White, lines[:min(len(lines), max(1, height-2))]...)
	}
}

func overviewLines(f *render.Frame, a petriArea, row int, color render.Color, lines ...string) {
	for _, line := range lines {
		if row >= a.y+a.h-1 {
			return
		}
		f.Text(a.x+2, row, a.w-4, line, color)
		row++
	}
}
