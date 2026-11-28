package pretrain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

const (
	gpuGroup = iota
	otherGroup
)

const logicalCoresKnown = uint32(1) << 31

type technicalMetric struct {
	label, short, unit      string
	current, limit, process *float64
	capacity                float64
	comparable              bool
	history                 int // 1-based index; zero means no history
}

func (s TechnicalSample) metrics() [2][]technicalMetric {
	return [2][]technicalMetric{
		{
			{label: "GPU COMPUTE", short: "GPU", unit: "%", current: s.GPUComputePct, capacity: 100},
			{label: "MEM CONTROLLER", short: "Mem ctrl", unit: "%", current: s.MemoryControllerPct, capacity: 100},
			{label: "VRAM", unit: "GB", current: s.VRAMUsedGB, limit: s.VRAMTotalGB, process: s.TrainingVRAMGB, comparable: s.VRAMComparable},
			{label: "GPU POWER", short: "GPU power", unit: "W", current: s.PowerW, limit: s.PowerLimitW},
			{label: "CORE CLOCK", short: "Core clock", unit: "MHz", current: s.CoreClockMHz, history: 3},
			{label: "MEM CLOCK", short: "Mem clock", unit: "MHz", current: s.MemoryClockMHz, history: 4},
			{label: "POWER HISTORY", short: "Power hist", unit: "W", current: s.PowerW, history: 5},
			{label: "PCIE RX", short: "PCIe RX", unit: "MB/s", current: s.PCIeRXMBps},
			{label: "PCIE TX", short: "PCIe TX", unit: "MB/s", current: s.PCIeTXMBps},
			{label: "SHARED GPU MEMORY", short: "Shared GPU", unit: "GB", current: s.SharedGPUUsedGB, limit: s.SharedGPUTotalGB},
			{label: "GPU ENERGY", short: "GPU energy", unit: "Wh", current: s.GPUEnergyWh},
		},
		{
			{label: "CPU TOTAL", short: "CPU", unit: "%", current: s.CPUPercent, capacity: 100, process: s.TrainingCPUPct, comparable: s.CPUComparable},
			{label: "RAM", unit: "GB", current: s.RAMUsedGB, limit: s.RAMTotalGB, process: s.TrainingRAMGB, comparable: s.RAMComparable},
			{label: "CPU HISTORY", short: "CPU hist", unit: "%", current: s.CPUPercent, history: 6},
			{label: "RAM HISTORY", short: "RAM hist", unit: "GB", current: s.RAMUsedGB, history: 7},
			{label: "CPU CLOCK", short: "CPU clock", unit: "MHz", current: s.CPUClockMHz},
			{label: "CPU POWER", short: "CPU power", unit: "W", current: s.CPUPowerW},
			{label: "SYSTEM ENERGY", short: "System energy", unit: "Wh", current: s.SystemEnergyWh},
			{label: "LEGACY ENERGY", short: "Energy (legacy)", unit: "Wh", current: s.EnergyWh},
		},
	}
}

func (m technicalMetric) total() float64 {
	if m.capacity > 0 {
		return m.capacity
	}
	return number(m.limit)
}

func (m technicalMetric) split() bool {
	return m.comparable && finiteReading(m.process) && finiteReading(m.current) &&
		*m.process >= 0 && *m.process <= *m.current && *m.current <= m.total() && m.total() > 0
}

func (m technicalMetric) reading() string {
	reading := m.amount(m.current)
	switch {
	case m.limit != nil && m.unit == "GB":
		reading = pairGB(m.current, m.limit)
	case m.limit != nil:
		reading += "/" + m.amount(m.limit)
	}
	if m.process != nil {
		reading += " T:" + m.amount(m.process)
	}
	return reading
}

func (m technicalMetric) amount(v *float64) string {
	if m.unit == "GB" && v != nil {
		return fmt.Sprintf("%.1f GB", *v)
	}
	if m.unit == "%" {
		return value(v, "%")
	}
	return value(v, " "+m.unit)
}

func (m technicalMetric) drawBar(f *render.Frame, x, y, w int) {
	total := m.total()
	if w < 3 || !finiteReading(m.current) || total <= 0 {
		return
	}
	if !m.split() {
		f.Text(x, y, w, progress(*m.current, total, w), render.White)
		return
	}
	inside := w - 2
	training := int(math.Round(*m.process / total * float64(inside)))
	used := int(math.Round(*m.current / total * float64(inside)))
	f.Text(x, y, 1, "[", render.White)
	f.HLine(x+1, y, training, render.Cell{Rune: '#', FG: render.BrightWhite})
	f.HLine(x+1+training, y, used-training, render.Cell{Rune: '=', FG: render.White})
	f.HLine(x+1+used, y, inside-used, render.Cell{Rune: '.', FG: render.BrightBlack})
	f.Text(x+w-1, y, 1, "]", render.White)
}

func (u *UI) Animating() bool {
	if u.Tab == 0 {
		return u.petri.target != nil || u.petri.signalVisible
	}
	if u.Tab == 2 {
		t := &u.Technical
		for _, fan := range t.fans[:min(t.visibleFans, len(t.fans))] {
			if fan.speed() > 0 {
				return true
			}
		}
	}
	return false
}

func (u *UI) Tick(dt time.Duration) bool {
	if u.Tab == 0 {
		return u.petri.tick(dt)
	}
	changed := false
	if u.Tab == 2 {
		t := &u.Technical
		for i := range t.fans[:min(t.visibleFans, len(t.fans))] {
			fan := &t.fans[i]
			before := fan.rotorFrame()
			fan.phase = math.Mod(fan.phase+fan.speed()*dt.Seconds(), 1)
			changed = changed || before != fan.rotorFrame()
		}
	}
	return changed
}

func (f fanState) speed() float64 {
	// Scale visual revolutions down to keep the rotor legible.
	if f.RPM != nil {
		return clamp(number(f.RPM)/600, 0, 2)
	}
	return clamp(number(f.Percent)/50, 0, 2)
}

func value(v *float64, unit string) string {
	if v == nil {
		return "--"
	}
	return fmt.Sprintf("%.0f%s", *v, unit)
}
func pairGB(a, b *float64) string {
	format := func(v *float64) string {
		if v == nil {
			return "--"
		}
		return fmt.Sprintf("%.1f", *v)
	}
	return format(a) + " / " + format(b) + " GB"
}

func (u *UI) drawTechnical(f *render.Frame) {
	const top = 4
	avail := f.H - top
	t := &u.Technical
	t.visibleFans = 0
	if avail < 3 || f.W < 12 {
		return
	}
	var groups [2][]technicalMetric
	var upper [2]int
	split := false
	for group, metrics := range t.Latest.metrics() {
		for i, m := range metrics {
			if t.known[group]&(1<<i) != 0 {
				groups[group] = append(groups[group], m)
				if i < 4 {
					upper[group]++
				}
				split = split || m.split()
			}
		}
	}
	if split {
		f.Text(2, 3, f.W-4, "# Training  = Other usage  . Free   T: training reading", render.White)
	} else if t.Latest.TrainingCPUPct != nil || t.Latest.TrainingRAMGB != nil || t.Latest.TrainingVRAMGB != nil {
		f.Text(2, 3, f.W-4, "T: training reading", render.White)
	}

	wide := f.W >= 120 && avail >= 30
	metricRows := len(groups[otherGroup])
	if t.known[otherGroup]&logicalCoresKnown != 0 {
		metricRows += 2
	}
	shared := t.planShared(sharedKey{f.W, avail, len(t.fans), len(t.temps),
		max(len(groups[gpuGroup]), metricRows), wide, t.hasStatus()})
	sharedX, sharedW, sharedH := shared.x, shared.w, shared.h
	sharedY := f.H - sharedH
	mid := f.W / 2
	u.panel(f, 0, top, mid+1, sharedY-top, "GPU", render.White)
	u.panel(f, mid, top, f.W-mid, sharedY-top, "Other", render.White)
	showCores := t.known[otherGroup]&logicalCoresKnown != 0
	for side, metrics := range groups {
		x, w := 2, mid-3
		if side == otherGroup {
			x, w = mid+2, f.W-mid-3
		}
		if wide {
			mainCount := upper[side]
			sideX, sideW := 2, sharedX-3
			if side == otherGroup {
				sideX = sharedX + sharedW + 1
				sideW = f.W - sideX - 2
			}
			sideY := sharedY + 1
			bottom := f.H - 1
			if sharedH == 0 || len(metrics[mainCount:]) > bottom-sideY-2 {
				sideX, sideW = x, w
				sideY, bottom = top+min(14, (sharedY-top)/2), sharedY-1
				u.drawMetricGrid(f, x, top+2, w, sideY-top-2, metrics[:mainCount], 2)
			} else {
				u.drawMetricGrid(f, x, top+2, w, sharedY-top-3, metrics[:mainCount], 2)
				borderX := 0
				if side == otherGroup {
					borderX = f.W - 1
				}
				f.VLine(borderX, sharedY, sharedH-1, render.Cell{Rune: '|', FG: render.BrightBlack})
				f.HLine(sideX-1, bottom, sideW+2, render.Cell{Rune: '-', FG: render.BrightBlack})
			}
			u.drawMetricSide(f, sideX, sideY, sideW, bottom, metrics[mainCount:], side == otherGroup && showCores)
		} else {
			cores := side == otherGroup && showCores
			bottom := sharedY - 1
			metricBottom := bottom
			if cores {
				metricBottom -= 2
			}
			u.drawMetricGrid(f, x, top+1, w, metricBottom-top-1, metrics, 1)
			if cores && metricBottom > top {
				coreY := min(metricBottom, top+1+len(metrics)*3)
				drawLogicalCores(f, x, coreY, w, bottom, t.Latest.CPUCoresPct)
			}
		}
	}
	if sharedH != 0 {
		u.drawShared(f, sharedY, shared)
	}
}

func (u *UI) drawMetricGrid(f *render.Frame, x, y, w, h int, metrics []technicalMetric, cols int) {
	if len(metrics) == 0 || h <= 0 || w < 1 {
		return
	}
	cols = min(len(metrics), cols)
	rows := (len(metrics) + cols - 1) / cols
	stride := min(6, max(1, h/rows))
	height := min(3, stride)
	count := min(len(metrics), (h/stride)*cols)
	if count < len(metrics) && h > 1 {
		count = min(count, (h-1)*cols)
	}
	for i, m := range metrics[:count] {
		start := i % cols * w / cols
		end := (i%cols + 1) * w / cols
		u.drawMetric(f, x+start, y+i/cols*stride, end-start-1, height, m)
	}
	if count < len(metrics) && h > 1 {
		f.Text(x, y+h-1, w, fmt.Sprintf("+%d readings", len(metrics)-count), render.BrightBlack)
	}
}

func (u *UI) drawMetricSide(f *render.Frame, x, y, w, bottom int, metrics []technicalMetric, cores bool) {
	room := max(0, bottom-y)
	if cores {
		room = max(0, room-2)
	}
	if len(metrics) > room {
		u.drawMetricGrid(f, x, y, w, room, metrics, 1)
		y += room
	} else if len(metrics) > 0 {
		stride := min(3, room/len(metrics))
		for _, m := range metrics {
			u.drawMetric(f, x, y, w, min(stride, 2), m)
			y += stride
		}
	}
	if cores && y < bottom {
		drawLogicalCores(f, x, y, w, bottom, u.Technical.Latest.CPUCoresPct)
	}
}

func (u *UI) drawMetric(f *render.Frame, x, y, w, h int, m technicalMetric) {
	if w < 1 {
		return
	}
	reading := m.reading()
	label := m.label
	if h == 1 {
		if m.short != "" {
			label = m.short
		}
		line := label + " " + reading
		f.Text(x, y, w, line, render.White)
		offset := len(line) + 1
		if m.history > 0 {
			f.Text(x+offset, y, w-offset, technicalSpark(u.Technical.History[m.history-1], w-offset), render.White)
		} else {
			m.drawBar(f, x+offset, y, w-offset)
		}
		return
	}
	f.Text(x, y, w, label, render.BrightBlack)
	if m.history > 0 {
		offset := len(label) + 1
		f.Text(x+offset, y, w-offset, technicalSpark(u.Technical.History[m.history-1], w-offset), render.White)
	}
	if h == 3 && m.total() > 0 && m.history == 0 {
		m.drawBar(f, x, y+1, w)
		f.Text(x, y+2, w, reading, render.White)
	} else {
		f.Text(x, y+1, w, reading, render.White)
		if m.history == 0 {
			offset := len(reading) + 1
			m.drawBar(f, x+offset, y+1, w-offset)
		}
	}
}

func drawLogicalCores(f *render.Frame, x, y, w, bottom int, samples []float64) {
	if y >= bottom {
		return
	}
	f.Text(x, y, w, "LOGICAL CORES", render.BrightBlack)
	if len(samples) == 0 {
		if y+1 < bottom {
			f.Text(x, y+1, w, "--", render.White)
		}
		return
	}
	cols := max(1, w/14)
	cellW := w / cols
	for i, pct := range samples {
		row := y + 1 + i/cols
		if row >= bottom {
			break
		}
		reading := fmt.Sprintf("%02d %3.0f%% ", i, pct)
		f.Text(x+(i%cols)*cellW, row, cellW, reading+progress(pct, 100, cellW-len(reading)-1), render.White)
	}
}

func (u *UI) panel(f *render.Frame, x, y, w, h int, title string, color render.Color) {
	if w < 1 || h < 1 {
		return
	}
	f.HLine(x, y, w, render.Cell{Rune: '-', FG: render.BrightBlack})
	f.Text(x+2, y, max(0, w-3), " "+title+" ", color)
	if h > 1 {
		f.HLine(x, y+h-1, w, render.Cell{Rune: '-', FG: render.BrightBlack})
	}
	if h > 2 {
		f.VLine(x, y+1, h-2, render.Cell{Rune: '|', FG: render.BrightBlack})
		f.VLine(x+w-1, y+1, h-2, render.Cell{Rune: '|', FG: render.BrightBlack})
	}
}

func number(v *float64) float64 {
	if !finiteReading(v) {
		return 0
	}
	return *v
}
func progress(current, total float64, width int) string {
	if width < 2 || !finite(current) || !finite(total) || total <= 0 {
		return ""
	}
	inside := width - 2
	filled := int(math.Round(clamp(current/total, 0, 1) * float64(inside)))
	return "[" + strings.Repeat("=", filled) + strings.Repeat(".", inside-filled) + "]"
}

func spark(history []float64, width int) string {
	if width <= 0 {
		return ""
	}
	levels := []rune(" ▁▂▃▄▅▆▇█")
	var b strings.Builder
	start := max(0, len(history)-width)
	if len(history) == 0 {
		return ""
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, n := range history {
		if !finite(n) {
			continue
		}
		lo = math.Min(lo, n)
		hi = math.Max(hi, n)
	}
	scale := 1.0
	if hi > lo && math.IsInf(hi-lo, 0) {
		scale = max(math.Abs(lo), math.Abs(hi))
	}
	for _, v := range history[start:] {
		if !finite(v) {
			b.WriteByte('?')
			continue
		}
		// Clock history uses its own observed range; no fixed frequency ceiling.
		level := 0.5
		if hi > lo {
			level = (v/scale - lo/scale) / (hi/scale - lo/scale)
		}
		idx := int(math.Round(clamp(level, 0, 1) * float64(len(levels)-1)))
		b.WriteRune(levels[idx])
	}
	return b.String()
}
func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
