package pretrain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

// TechnicalSample is a provisional JSONL display record, not a telemetry contract.
// Missing values remain unknown. Units are part of the field names.
type TechnicalSample struct {
	GPUComputePct       *float64  `json:"gpu_compute_pct"`
	MemoryControllerPct *float64  `json:"memory_controller_pct"`
	VRAMUsedGB          *float64  `json:"vram_used_gb"`
	VRAMTotalGB         *float64  `json:"vram_total_gb"`
	CoreClockMHz        *float64  `json:"core_clock_mhz"`
	MemoryClockMHz      *float64  `json:"memory_clock_mhz"`
	PowerW              *float64  `json:"power_w"`
	PowerLimitW         *float64  `json:"power_limit_w"`
	CPUPercent          *float64  `json:"cpu_pct"`
	CPUCoresPct         []float64 `json:"cpu_cores_pct"`
	RAMUsedGB           *float64  `json:"ram_used_gb"`
	RAMTotalGB          *float64  `json:"ram_total_gb"`
	EnergyWh            *float64  `json:"energy_wh"`
	GPUEnergyWh         *float64  `json:"gpu_energy_wh"`
	GPUTempC            *float64  `json:"gpu_temp_c"`
	FanRPM              *float64  `json:"fan_rpm"`
	FanPct              *float64  `json:"fan_pct"`
	Fan2RPM             *float64  `json:"fan2_rpm"`
	Fan2Pct             *float64  `json:"fan2_pct"`
	HotspotC            *float64  `json:"hotspot_c"`
	VRAMTempC           *float64  `json:"vram_temp_c"`
	Status              string    `json:"status"`
}

type TechnicalState struct {
	Seen      bool
	Latest    TechnicalSample
	History   [7][]float64
	FanPhase  float64
	Fan2Phase float64
	stats     [3]resourceStats
	gpuEnergy *float64
}

type resourceStats struct {
	count      uint64
	mean, peak float64
}

func (s *resourceStats) observe(v *float64) {
	if v == nil || *v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return
	}
	s.count++
	s.mean += (*v - s.mean) / float64(s.count)
	s.peak = max(s.peak, *v)
}

func (u *UI) Observe(s TechnicalSample) {
	t := &u.Technical
	t.Seen = true
	t.Latest = s
	if s.GPUEnergyWh != nil && *s.GPUEnergyWh >= 0 && !math.IsInf(*s.GPUEnergyWh, 0) {
		t.gpuEnergy = s.GPUEnergyWh
	}
	for i, v := range []*float64{s.GPUComputePct, s.CPUPercent, s.PowerW} {
		t.stats[i].observe(v)
	}
	for i, v := range []*float64{s.GPUComputePct, s.MemoryControllerPct, s.CoreClockMHz, s.MemoryClockMHz, s.PowerW, s.CPUPercent, s.RAMUsedGB} {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
			continue
		}
		if len(t.History[i]) == 24 {
			copy(t.History[i], t.History[i][1:])
			t.History[i] = t.History[i][:23]
		}
		t.History[i] = append(t.History[i], *v)
	}
}

func (u *UI) Animating() bool {
	if u.Tab == 0 {
		return u.petri.target != nil
	}
	s := u.Technical.Latest
	return u.Tab == 2 && u.Technical.Seen && (number(s.FanRPM) > 0 || number(s.Fan2RPM) > 0)
}
func (u *UI) Tick(dt time.Duration) {
	if u.Tab == 0 {
		u.petri.advance(dt)
		return
	}
	if !u.Animating() {
		return
	}
	// Visual revolutions are scaled down to remain legible at 30 FPS.
	t := &u.Technical
	advance := func(phase float64, rpm *float64) float64 {
		return math.Mod(phase+clamp(number(rpm)/600, 0, 2)*dt.Seconds(), 1)
	}
	t.FanPhase = advance(t.FanPhase, t.Latest.FanRPM)
	t.Fan2Phase = advance(t.Fan2Phase, t.Latest.Fan2RPM)
}

func value(v *float64, unit string) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return "--"
	}
	return fmt.Sprintf("%.0f%s", *v, unit)
}
func pair(a, b *float64, unit string) string { return value(a, unit) + " / " + value(b, unit) }
func pairGB(a, b *float64) string {
	format := func(v *float64) string {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
			return "--"
		}
		return fmt.Sprintf("%.1f", *v)
	}
	return format(a) + " / " + format(b) + " GB"
}

func (u *UI) drawTechnical(f *render.Frame) {
	const top = 4
	avail := f.H - top
	if avail < 1 {
		return
	}
	sharedH := min(15, max(11, avail/3))
	if avail < 17 {
		sharedH = avail / 2
	}
	sharedY := f.H - sharedH
	leftW := f.W / 2
	sharedW := f.W - 2*(f.W*9/40)
	sharedX := (f.W - sharedW) / 2
	s := u.Technical.Latest

	if f.W < 64 || avail < 17 {
		u.panel(f, 0, top, leftW, sharedY-top, "GPU", render.White)
		u.panel(f, leftW, top, f.W-leftW, sharedY-top, "Other", render.White)
		gpu := []string{"Compute " + value(s.GPUComputePct, "%"), "Mem ctrl " + value(s.MemoryControllerPct, "%"), "VRAM " + pairGB(s.VRAMUsedGB, s.VRAMTotalGB), "Power " + pair(s.PowerW, s.PowerLimitW, " W"), "Core " + value(s.CoreClockMHz, " MHz"), "Memory " + value(s.MemoryClockMHz, " MHz")}
		other := []string{"CPU " + value(s.CPUPercent, "%"), "RAM " + pairGB(s.RAMUsedGB, s.RAMTotalGB), "Energy " + value(s.EnergyWh, " Wh"), "Cores " + cores(s.CPUCoresPct)}
		for i, line := range gpu {
			if top+1+i >= sharedY-1 {
				break
			}
			f.Text(2, top+1+i, leftW-4, line, render.White)
		}
		for i, line := range other {
			if top+1+i >= sharedY-1 {
				break
			}
			f.Text(leftW+2, top+1+i, f.W-leftW-4, line, render.White)
		}
		u.drawShared(f, 0, sharedY, f.W, sharedH)
		return
	}

	horizontal := render.Cell{Rune: '-', FG: render.BrightBlack}
	vertical := render.Cell{Rune: '|', FG: render.BrightBlack}
	f.HLine(0, top, f.W, horizontal)
	f.HLine(0, f.H-1, f.W, horizontal)
	f.VLine(0, top+1, avail-2, vertical)
	f.VLine(f.W-1, top+1, avail-2, vertical)
	f.VLine(leftW, top+1, sharedY-top-1, vertical)
	f.Text(2, top, leftW-3, " GPU ", render.White)
	f.Text(leftW+2, top, f.W-leftW-3, " Other ", render.White)

	cardH := 3
	row := top + 2
	if sharedY-top < 8 {
		cardH = 2
		row = top + 1
	}
	gpuMid, otherMid := leftW/2, leftW+(f.W-leftW)/2
	u.card(f, 2, row, gpuMid-3, cardH, "GPU COMPUTE", s.GPUComputePct, 100, value(s.GPUComputePct, "%"), -1)
	u.card(f, gpuMid+1, row, leftW-gpuMid-2, cardH, "MEM CONTROLLER", s.MemoryControllerPct, 100, value(s.MemoryControllerPct, "%"), -1)
	u.card(f, leftW+2, row, otherMid-leftW-3, cardH, "CPU TOTAL", s.CPUPercent, 100, value(s.CPUPercent, "%"), -1)
	u.card(f, otherMid+1, row, f.W-otherMid-3, cardH, "RAM", s.RAMUsedGB, number(s.RAMTotalGB), pairGB(s.RAMUsedGB, s.RAMTotalGB), -1)
	secondRow := row + cardH
	if cardH == 3 {
		secondRow = max(secondRow, top+(sharedY-top)/2)
	}
	u.card(f, 2, secondRow, gpuMid-3, cardH, "VRAM", s.VRAMUsedGB, number(s.VRAMTotalGB), pairGB(s.VRAMUsedGB, s.VRAMTotalGB), -1)
	u.card(f, gpuMid+1, secondRow, leftW-gpuMid-2, cardH, "POWER", s.PowerW, number(s.PowerLimitW), pair(s.PowerW, s.PowerLimitW, " W"), -1)
	u.card(f, leftW+2, secondRow, otherMid-leftW-3, cardH, "CPU HISTORY", nil, 0, value(s.CPUPercent, "%"), 5)
	u.card(f, otherMid+1, secondRow, f.W-otherMid-3, cardH, "RAM HISTORY", nil, 0, value(s.RAMUsedGB, " GB"), 6)

	u.drawShared(f, sharedX, sharedY, sharedW, sharedH)
	sideX := sharedX + sharedW + 2
	leftSideW, rightSideW := sharedX-3, f.W-sideX-1
	lowerTop := sharedY + 1
	u.card(f, 2, lowerTop, leftSideW, 2, "CORE CLOCK", nil, 0, value(s.CoreClockMHz, " MHz"), 2)
	u.card(f, 2, lowerTop+3, leftSideW, 2, "MEM CLOCK", nil, 0, value(s.MemoryClockMHz, " MHz"), 3)
	u.card(f, 2, lowerTop+6, leftSideW, 2, "POWER HISTORY", nil, 0, value(s.PowerW, " W"), 4)
	u.card(f, sideX, lowerTop, rightSideW, 2, "ENERGY SPENT", nil, 0, value(s.EnergyWh, " Wh"), -1)
	drawLogicalCores(f, sideX, lowerTop+3, rightSideW, f.H-1, s.CPUCoresPct)
}

func drawLogicalCores(f *render.Frame, x, y, w, bottom int, samples []float64) {
	f.Text(x, y, w, "LOGICAL CORES", render.BrightBlack)
	if len(samples) == 0 {
		f.Text(x, y+1, w, "--", render.White)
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
	if v == nil {
		return 0
	}
	return *v
}
func cores(v []float64) string {
	if len(v) == 0 {
		return "--"
	}
	var b strings.Builder
	for i, n := range v {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(fmt.Sprintf("%d:%s", i, bar(n)))
	}
	return b.String()
}

func (u *UI) card(f *render.Frame, x, y, w, h int, label string, current *float64, total float64, reading string, hist int) {
	if w <= 0 || h <= 0 {
		return
	}
	f.Text(x, y, w, label, render.BrightBlack)
	if hist >= 0 {
		offset := len(label) + 1
		f.Text(x+offset, y, w-offset, spark(u.Technical.History[hist], w-offset), render.White)
		if h > 1 {
			f.Text(x, y+1, w, reading, render.White)
		}
		return
	}
	if h == 2 {
		if current != nil && total > 0 && w-len(reading) >= 5 {
			f.Text(x, y+1, w, progress(*current, total, w-len(reading)-1)+" "+reading, render.White)
		} else {
			f.Text(x, y+1, w, reading, render.White)
		}
		return
	}
	if h > 1 {
		if current != nil && total > 0 {
			f.Text(x, y+1, w, progress(*current, total, w), render.White)
		}
	}
	if h > 2 {
		f.Text(x, y+2, w, reading, render.White)
	}
}

func progress(current, total float64, width int) string {
	if width < 2 || total <= 0 {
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
	lo, hi := history[0], history[0]
	for _, n := range history {
		lo = math.Min(lo, n)
		hi = math.Max(hi, n)
	}
	for _, v := range history[start:] {
		// Clock history uses its own observed range; no fixed frequency ceiling.
		level := 0.5
		if hi > lo {
			level = (v - lo) / (hi - lo)
		}
		idx := int(math.Round(clamp(level, 0, 1) * float64(len(levels)-1)))
		b.WriteRune(levels[idx])
	}
	return b.String()
}
func bar(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "?"
	}
	const levels = " .:-=+*#%@"
	return string(levels[int(math.Round(clamp(v/100, 0, 1)*float64(len(levels)-1)))])
}

func (u *UI) drawShared(f *render.Frame, x, y, w, h int) {
	u.panel(f, x, y, w, h, "Shared", render.White)
	if h < 3 {
		return
	}
	s := u.Technical.Latest
	innerX, innerW := x+2, max(0, w-4)
	half := innerW / 2
	fanH := 2
	if h >= 13 {
		fanH = 4
	} else if h < 6 {
		fanH = 1
	}
	u.fanSlot(f, innerX, y+1, half, fanH, "FAN 1", s.FanRPM, s.FanPct, u.Technical.FanPhase)
	u.fanSlot(f, innerX+half, y+1, innerW-half, fanH, "FAN 2", s.Fan2RPM, s.Fan2Pct, u.Technical.Fan2Phase)

	sensorY := y + 1 + fanH
	if sensorY >= y+h-1 {
		return
	}
	gaugeH := min(5, y+h-3-sensorY)
	for i, sensor := range []struct {
		label string
		temp  *float64
	}{{"GPU", s.GPUTempC}, {"HOTSPOT", s.HotspotC}, {"VRAM", s.VRAMTempC}} {
		start := innerW * i / 3
		width := innerW*(i+1)/3 - start
		sensorX := innerX + start
		if gaugeH >= 3 && width >= 9 {
			f.Text(sensorX, sensorY, width, sensor.label, render.White)
			drawGauge(f, sensorX, sensorY+1, width, gaugeH, sensor.temp)
			f.Text(sensorX, sensorY+1+gaugeH, width, value(sensor.temp, " C"), temperatureColor(sensor.temp))
		} else {
			f.Text(sensorX, sensorY, width, sensor.label+" "+value(sensor.temp, " C"), temperatureColor(sensor.temp))
		}
	}
	if h >= 14 && s.Status != "" {
		f.Text(innerX, y+h-2, innerW, "STATUS  "+s.Status, render.BrightBlack)
	}
}

func (u *UI) fanSlot(f *render.Frame, x, y, w, h int, label string, rpm, pct *float64, phase float64) {
	if h <= 0 || w <= 0 {
		return
	}
	readout := value(rpm, " RPM")
	if pct != nil {
		readout += "  " + value(pct, "%")
	}
	if h == 1 || w < 12 {
		f.Text(x, y, w, label+" "+readout, render.White)
		return
	}
	f.Text(x, y, w, label, render.White)
	if h < 4 {
		rotor := [4]string{"|", "/", "-", "\\"}
		f.Text(x, y+1, w, rotor[int(phase*4)%4]+" "+readout, render.White)
		return
	}
	frames := [4][3]string{{"  |  ", "--O--", "  |  "}, {"\\   /", "  O  ", "/   \\"}, {"  /  ", "--O--", "  \\  "}, {"/   \\", "  O  ", "\\   /"}}
	for i, line := range frames[int(phase*4)%4] {
		f.Text(x, y+1+i, w, line, render.White)
	}
	f.Text(x+6, y+2, w-6, readout, render.White)
}

func temperatureColor(temp *float64) render.Color {
	switch {
	case temp == nil:
		return render.BrightBlack
	case *temp >= 85:
		return render.BrightRed
	case *temp >= 65:
		return render.BrightYellow
	default:
		return render.BrightGreen
	}
}

func drawGauge(f *render.Frame, x, y, w, h int, temp *float64) {
	radius := min(9, (w-2)/2)
	height := h - 1
	cx, cy := x+radius, y+height
	for i := 0; i <= 22; i++ {
		a := math.Pi - float64(i)*math.Pi/22
		px := cx + int(math.Round(float64(radius)*math.Cos(a)))
		py := cy - int(math.Round(float64(height)*math.Sin(a)))
		mark := float64(i) * 5
		f.Put(px, py, render.Cell{Rune: '.', FG: temperatureColor(&mark)})
	}
	if temp != nil {
		a := math.Pi - clamp(*temp/110, 0, 1)*math.Pi
		dx := int(math.Round(float64(radius-1) * math.Cos(a)))
		dy := -int(math.Round(float64(height-1) * math.Sin(a)))
		steps := max(1, abs(dx), abs(dy))
		for i := 1; i <= steps; i++ {
			f.Put(cx+dx*i/steps, cy+dy*i/steps, render.Cell{Rune: '*', FG: temperatureColor(temp)})
		}
	}
	f.Put(cx, cy, render.Cell{Rune: 'O', FG: render.White})
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
