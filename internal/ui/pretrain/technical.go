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

const (
	historyGPUCompute = iota
	historyMemoryController
	historyCoreClock
	historyMemoryClock
	historyGPUPower
	historyCPU
	historyRAM
	historyCPUClock
	technicalHistoryCount
)

const technicalHistoryLimit = 24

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
			{label: "CORE CLOCK", short: "Core clock", unit: "MHz", current: s.CoreClockMHz, history: historyCoreClock + 1},
			{label: "MEM CLOCK", short: "Mem clock", unit: "MHz", current: s.MemoryClockMHz, history: historyMemoryClock + 1},
			{label: "POWER HISTORY", short: "Power hist", unit: "W", current: s.PowerW, history: historyGPUPower + 1},
			{label: "PCIE RX", short: "PCIe RX", unit: "MB/s", current: s.PCIeRXMBps},
			{label: "PCIE TX", short: "PCIe TX", unit: "MB/s", current: s.PCIeTXMBps},
			{label: "SHARED GPU MEMORY", short: "Shared GPU", unit: "GB", current: s.SharedGPUUsedGB, limit: s.SharedGPUTotalGB},
			{label: "GPU ENERGY", short: "GPU energy", unit: "Wh", current: s.GPUEnergyWh},
		},
		{
			{label: "CPU TOTAL", short: "CPU", unit: "%", current: s.CPUPercent, capacity: 100, process: s.TrainingCPUPct, comparable: s.CPUComparable},
			{label: "RAM", unit: "GB", current: s.RAMUsedGB, limit: s.RAMTotalGB, process: s.TrainingRAMGB, comparable: s.RAMComparable},
			{label: "CPU HISTORY", short: "CPU hist", unit: "%", current: s.CPUPercent, history: historyCPU + 1},
			{label: "RAM HISTORY", short: "RAM hist", unit: "GB", current: s.RAMUsedGB, history: historyRAM + 1},
			{label: "CPU CLOCK", short: "CPU clock", unit: "MHz", current: s.CPUClockMHz, history: historyCPUClock + 1},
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
			if group == gpuGroup && i == 4 && t.known[gpuGroup]&1 != 0 {
				groups[group] = append(groups[group], technicalMetric{
					label: "GPU COMPUTE HISTORY", short: "GPU hist", unit: "%",
					current: t.Latest.GPUComputePct, history: historyGPUCompute + 1,
				})
			}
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
	showCores := t.known[otherGroup]&logicalCoresKnown != 0
	metricRows := max(len(groups[gpuGroup]), len(groups[otherGroup]))
	if showCores {
		metricRows = max(metricRows, len(groups[otherGroup])+2)
	}
	upperRow := top + 2
	rowStride := min(8, max(5, f.H/8))
	// Two three-line rows, with one blank row before the Shared header.
	sharedHeight := 0
	upperEnd := upperRow + rowStride + 3
	if wide {
		sharedHeight = f.H - (upperEnd + 1)
	}
	shared := t.planShared(sharedKey{
		width: f.W, height: avail, fans: len(t.fans), temps: len(t.temps),
		metricRows: metricRows, wideHeight: sharedHeight, status: t.hasStatus(),
	})
	sharedY := f.H - shared.h
	mid := f.W / 2
	if wide {
		drawTechnicalOutline(f, top, mid, upperEnd)
		for side, metrics := range groups {
			x, w := 2, mid-3
			sideX, sideW := 2, shared.x-3
			if side == otherGroup {
				x, w = mid+2, f.W-mid-3
				sideX = shared.x + shared.w + 1
				sideW = f.W - sideX - 2
			}
			for i, m := range metrics[:upper[side]] {
				start, end := i%2*w/2, (i%2+1)*w/2
				u.drawMetric(f, x+start, upperRow+(i/2)*rowStride, end-start-1, 3, m)
			}
			u.drawMetricSide(f, sideX, sharedY+1, sideW, f.H-1, metrics[upper[side]:], side == otherGroup && showCores)
		}
	} else {
		u.panel(f, 0, top, mid+1, sharedY-top, "GPU", render.White)
		u.panel(f, mid, top, f.W-mid, sharedY-top, "Extra", render.White)
		for side, metrics := range groups {
			x, w := 2, mid-3
			if side == otherGroup {
				x, w = mid+2, f.W-mid-3
			}
			u.drawMetricSide(f, x, top+1, w, sharedY-1, metrics, side == otherGroup && showCores)
		}
	}
	if shared.h != 0 {
		u.drawShared(f, sharedY, shared)
	}
}

func drawTechnicalOutline(f *render.Frame, y, mid, upperEnd int) {
	edge := render.Cell{Rune: '-', FG: render.BrightBlack}
	wall := render.Cell{Rune: '|', FG: render.BrightBlack}
	f.HLine(0, y, f.W, edge)
	f.HLine(0, f.H-1, f.W, edge)
	f.VLine(0, y+1, f.H-y-2, wall)
	f.VLine(f.W-1, y+1, f.H-y-2, wall)
	// This edge separates GPU from Extra above Shared. Their wings have
	// no horizontal border between the upper and lower readings.
	f.VLine(mid, y+1, upperEnd-y-1, wall)
	f.Text(2, y, mid-3, " GPU ", render.White)
	f.Text(mid+2, y, f.W-mid-3, " Extra ", render.White)
}

func (u *UI) drawMetricSide(f *render.Frame, x, y, w, bottom int, metrics []technicalMetric, cores bool) {
	room := max(0, bottom-y)
	if cores {
		room = max(0, room-2)
	}
	if len(metrics) > room {
		shown := room
		if room > 1 {
			shown--
			f.Text(x, y+shown, w, fmt.Sprintf("+%d readings", len(metrics)-shown), render.BrightBlack)
		}
		for i, m := range metrics[:shown] {
			u.drawMetric(f, x, y+i, w, 1, m)
		}
		y += room
	} else if len(metrics) > 0 {
		stride := min(4, room/len(metrics))
		for _, m := range metrics {
			u.drawMetric(f, x, y, w, min(stride, 3), m)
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
		if h >= 3 {
			f.Text(x, y+1, w, technicalSpark(u.Technical.History[m.history-1], w), render.White)
			f.Text(x, y+2, w, reading, render.White)
			return
		}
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
