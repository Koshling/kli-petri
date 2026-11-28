package pretrain

import (
	"fmt"
	"math"
	"strings"

	"github.com/Koshling/kli-petri/internal/render"
)

type sensorGrid struct {
	cols, height, shown int
}

type sharedLayout struct {
	fans, temps sensorGrid
	overflow    bool
}

type sharedKey struct {
	width, height, fans, temps, metricRows int
	wide, status                           bool
}

type sharedPanel struct {
	key     sharedKey
	x, w, h int
	layout  sharedLayout
}

func (t *TechnicalState) planShared(key sharedKey) sharedPanel {
	p := &t.shared
	if p.key == key {
		return *p
	}
	*p = sharedPanel{key: key, w: key.width}
	if key.fans+key.temps == 0 && !key.status {
		return *p
	}
	maxH := key.height / 2
	if key.wide {
		p.x = key.width * 9 / 40
		p.w -= 2 * p.x
		p.h = min(maxH, 15)
	} else {
		maxH = min(maxH, key.height-6, max(min(7, maxH), key.height-2-key.metricRows))
		p.h = min(maxH, 8)
	}
	if p.h < 3 {
		p.h = 0
		return *p
	}
	// Grow Shared only when it would reveal more readings.
	p.layout = t.sensorLayout(p.w-4, t.sensorRows(p.h))
	for h := p.h + 1; h <= maxH && p.layout.count() < key.fans+key.temps; h++ {
		next := t.sensorLayout(p.w-4, t.sensorRows(h))
		if next.count() > p.layout.count() {
			p.h, p.layout = h, next
		}
	}
	return *p
}

func (t *TechnicalState) hasStatus() bool {
	return t.Latest.Status != "" && t.Latest.Status != "SYNTHETIC"
}

func (l sharedLayout) count() int { return l.fans.shown + l.temps.shown }

func (g sensorGrid) rows() int {
	if g.shown == 0 {
		return 0
	}
	return ((g.shown + g.cols - 1) / g.cols) * g.height
}

func gridForSensors(n, w, rows, cellW, cellH int) sensorGrid {
	cols := min(n, w/cellW)
	if cols < 1 || rows < cellH {
		return sensorGrid{}
	}
	shown := min(n, cols*(rows/cellH))
	return sensorGrid{min(cols, shown), cellH, shown}
}

func (t *TechnicalState) sensorRows(h int) int {
	rows := h - 2
	if t.hasStatus() && rows > 1 {
		rows--
	}
	return rows
}

func (t *TechnicalState) sensorLayout(w, rows int) sharedLayout {
	total := len(t.fans) + len(t.temps)
	var best sharedLayout
	bestScore := -1
	// Try the existing rotors and needles first, then fit denser grids.
	for _, fanStyle := range [...][2]int{{25, 4}, {24, 2}, {25, 1}} {
		for _, tempStyle := range [...][2]int{{18, 7}, {18, 5}, {18, 2}, {23, 1}} {
			for fanRows := 0; fanRows <= rows; fanRows++ {
				fans := gridForSensors(len(t.fans), w, fanRows, fanStyle[0], fanStyle[1])
				temps := gridForSensors(len(t.temps), w, rows-fans.rows(), tempStyle[0], tempStyle[1])
				if fans.shown+temps.shown < total && rows > 1 {
					fans = gridForSensors(len(t.fans), w, min(fanRows, rows-1), fanStyle[0], fanStyle[1])
					temps = gridForSensors(len(t.temps), w, rows-1-fans.rows(), tempStyle[0], tempStyle[1])
				}
				count := fans.shown + temps.shown
				// Count first, then represent both groups and keep the larger drawings.
				score := count*1000 + fans.height*fans.shown + temps.height*temps.shown
				if fans.shown > 0 && temps.shown > 0 {
					score += 250
				}
				if score > bestScore {
					bestScore = score
					best = sharedLayout{fans, temps, count < total}
				}
			}
		}
	}
	return best
}

func (u *UI) drawShared(f *render.Frame, y int, p sharedPanel) {
	x, w, h, layout := p.x, p.w, p.h, p.layout
	t := &u.Technical
	title := "Shared"
	for _, temp := range t.temps[:layout.temps.shown] {
		if temp.ThrottleC != nil || temp.ShutdownC != nil {
			title += "  (T: throttle, S: shutdown)"
			break
		}
	}
	u.panel(f, x, y, w, h, title, render.White)
	innerW := w - 4
	t.visibleFans = layout.fans.shown
	cell := func(g sensorGrid, i int) (int, int, int) {
		col := i % g.cols
		start, end := col*innerW/g.cols, (col+1)*innerW/g.cols
		return x + 2 + start, i / g.cols * g.height, end - start - 1
	}
	row := y + 1
	for i, fan := range t.fans[:layout.fans.shown] {
		sx, offset, sw := cell(layout.fans, i)
		drawFan(f, sx, row+offset, sw, layout.fans.height, fan)
	}
	row += layout.fans.rows()
	for i, temp := range t.temps[:layout.temps.shown] {
		sx, offset, sw := cell(layout.temps, i)
		drawTemperature(f, sx, row+offset, sw, layout.temps.height, temp)
	}
	if layout.overflow && t.sensorRows(h) > 1 {
		f.Text(x+2, y+t.sensorRows(h), innerW, fmt.Sprintf("+%d fans / +%d temperatures", len(t.fans)-layout.fans.shown, len(t.temps)-layout.temps.shown), render.BrightBlack)
	}
	if status := t.Latest.Status; status != "" && status != "SYNTHETIC" && h > 3 {
		f.Text(x+2, y+h-2, innerW, "STATUS  "+status, render.BrightBlack)
	}
}

func (s Sensor) label() string {
	name := s.Name
	if name == "" {
		name = s.ID
	}
	if strings.EqualFold(s.Device, name) {
		return name
	}
	return s.Device + " " + name
}

func (f fanState) rotorFrame() int { return int(f.phase*4) % 4 }

func drawFan(f *render.Frame, x, y, w, h int, fan fanState) {
	parts := make([]string, 0, 3)
	if fan.RPM != nil {
		parts = append(parts, value(fan.RPM, " RPM"))
	}
	if fan.Percent != nil {
		parts = append(parts, value(fan.Percent, "%"))
	}
	if fan.TargetPct != nil {
		parts = append(parts, "set "+value(fan.TargetPct, "%"))
	}
	readout := "--"
	if len(parts) != 0 {
		readout = strings.Join(parts, " ")
	}
	label := fan.label()
	phase := fan.rotorFrame()
	rotor := [4]string{"|", "/", "-", "\\"}[phase]
	switch h {
	case 1:
		readout = strings.ReplaceAll(readout, " RPM", "rpm")
		readout = strings.ReplaceAll(readout, "set ", "set")
		reading := rotor + " " + readout
		f.Text(x, y, w, reading, render.White)
		offset := len(reading) + 1
		if len(label) > w-offset {
			label = fan.Device + "/" + fan.ID
		}
		f.Text(x+offset, y, w-offset, label, render.White)
	case 2:
		f.Text(x, y, w, label, render.White)
		f.Text(x, y+1, w, rotor+" "+readout, render.White)
	default:
		f.Text(x, y, w, label, render.White)
		frames := [4][3]string{{"  |  ", "--O--", "  |  "}, {"\\   /", "  O  ", "/   \\"}, {"  /  ", "--O--", "  \\  "}, {"/   \\", "  O  ", "\\   /"}}
		for i, line := range frames[phase] {
			f.Text(x, y+1+i, w, line, render.White)
		}
		f.Text(x+6, y+1, w-6, strings.Join(parts[:min(2, len(parts))], " "), render.White)
		if len(parts) == 0 {
			f.Text(x+6, y+1, w-6, readout, render.White)
		} else if len(parts) == 3 {
			f.Text(x+6, y+2, w-6, parts[2], render.White)
		}
	}
}

func (s TemperatureSample) reading(compact bool) string {
	unit, throttle, shutdown := " C", " T:", " S:"
	if compact {
		unit, throttle, shutdown = "C", " T", " S"
	}
	text := value(s.Celsius, unit)
	if s.ThrottleC != nil {
		text += throttle + value(s.ThrottleC, "")
	}
	if s.ShutdownC != nil {
		text += shutdown + value(s.ShutdownC, "")
	}
	return text
}

func (s TemperatureSample) color() render.Color {
	if s.Celsius == nil {
		return render.BrightBlack
	}
	if finiteReading(s.ThrottleC) && finiteReading(s.Celsius) && *s.Celsius >= *s.ThrottleC {
		return render.BrightYellow
	}
	return render.White
}

func drawTemperature(f *render.Frame, x, y, w, h int, s TemperatureSample) {
	reading := s.reading(h == 1)
	scaleMax := max(110, math.Ceil(number(s.ThrottleC)/10)*10)
	fraction := func(c float64) float64 { return clamp(c/scaleMax, 0, 1) }
	switch h {
	case 1:
		f.Text(x, y, w, reading, s.color())
		offset := len(reading) + 1
		label := s.label()
		if w-offset >= 8 && (s.Celsius != nil || s.ThrottleC != nil) {
			drawTemperatureScale(f, x+offset, y, 4, s, fraction)
			offset += 5
		}
		if len(label) > w-offset && s.Name != "" {
			label = s.Name
		}
		f.Text(x+offset, y, w-offset, label, render.White)
	case 2:
		f.Text(x, y, w, s.label(), render.White)
		f.Text(x, y+1, w, reading, s.color())
		offset := len(reading) + 1
		drawTemperatureScale(f, x+offset, y+1, w-offset, s, fraction)
	default:
		f.Text(x, y, w, s.label(), render.White)
		drawGauge(f, x, y+1, w, h-2, s, fraction)
		f.Text(x, y+h-1, w, reading, s.color())
	}
}

func drawTemperatureScale(f *render.Frame, x, y, w int, s TemperatureSample, fraction func(float64) float64) {
	if w < 4 {
		return
	}
	position := func(v float64) int { return x + int(math.Round(fraction(v)*float64(w-1))) }
	f.HLine(x, y, w, render.Cell{Rune: '.', FG: render.BrightBlack})
	if finiteReading(s.Celsius) {
		f.Put(position(*s.Celsius), y, render.Cell{Rune: '^', FG: s.color()})
	}
	if finiteReading(s.ThrottleC) {
		f.Put(position(*s.ThrottleC), y, render.Cell{Rune: '!', FG: render.BrightYellow})
	}
}

func drawGauge(f *render.Frame, x, y, w, h int, s TemperatureSample, fraction func(float64) float64) {
	radius := min(9, (w-1)/2)
	height := h - 1
	cx, cy := x+w/2, y+height
	// Keep both ends of the arc inside even-width cells.
	radius = min(radius, x+w-1-cx)
	point := func(p float64, rx, ry int) (int, int) {
		a := math.Pi * (1 - p)
		return int(math.Round(float64(rx) * math.Cos(a))), -int(math.Round(float64(ry) * math.Sin(a)))
	}
	for i := 0; i <= 22; i++ {
		dx, dy := point(float64(i)/22, radius, height)
		f.Put(cx+dx, cy+dy, render.Cell{Rune: '.', FG: render.BrightBlack})
	}
	if finiteReading(s.Celsius) {
		dx, dy := point(fraction(*s.Celsius), radius-1, height-1)
		steps := max(1, abs(dx), abs(dy))
		for i := 1; i <= steps; i++ {
			f.Put(cx+dx*i/steps, cy+dy*i/steps, render.Cell{Rune: '*', FG: s.color()})
		}
	}
	if finiteReading(s.ThrottleC) {
		dx, dy := point(fraction(*s.ThrottleC), radius, height)
		f.Put(cx+dx, cy+dy, render.Cell{Rune: '!', FG: render.BrightYellow})
	}
	f.Put(cx, cy, render.Cell{Rune: 'O', FG: render.White})
}
