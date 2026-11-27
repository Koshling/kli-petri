package pretrain

import (
	"fmt"
	"math"

	"github.com/Koshling/kli-petri/internal/render"
)

const (
	petriLayerPitch = 24
	petriRowPitch   = 25
	petriCellAspect = .55
)

type petriPoint struct{ x, y float64 }
type petriCamera struct {
	aim   petriPoint
	scale float64
}

type petriNode struct {
	module, label string
	at            petriPoint
}

var petriNodes = [...]petriNode{
	{"norm", "LN", petriPoint{-6, -5}},
	{"attention", "ATTN", petriPoint{2, -5}},
	{"residual", "RES", petriPoint{0, 0}},
	{"mlp", "MLP", petriPoint{-2, 5}},
	{"output", "OUT", petriPoint{7, 5}},
}

// Layers alternate direction on each row and turn down at the row ends.
type petriLayout struct{ columns, rows int }

func newPetriLayout(layers int) petriLayout {
	columns := int(math.Ceil(math.Sqrt(float64(layers))))
	return petriLayout{columns, (layers + columns - 1) / columns}
}

func (l petriLayout) column(row, offset int) int {
	if row%2 == 1 {
		return l.columns - 1 - offset
	}
	return offset
}

func (l petriLayout) center(layer int) petriPoint {
	row := layer / l.columns
	return petriPoint{float64(l.column(row, layer%l.columns) * petriLayerPitch), float64(row * petriRowPitch)}
}

func (l petriLayout) focus(target petriTarget) petriPoint {
	center := l.center(target.layer)
	for _, node := range petriNodes {
		if node.module == target.module {
			return petriPoint{center.x + node.at.x, center.y + node.at.y}
		}
	}
	return center
}

func (l petriLayout) route(from, to petriTarget, t float64) petriPoint {
	start, end := l.focus(from), l.focus(to)
	if from.layer == to.layer {
		return mixPetriPoint(start, end, t)
	}
	index := mixPetri(float64(from.layer), float64(to.layer), t)
	i := int(index)
	p := mixPetriPoint(l.center(i), l.center(min(i+1, max(from.layer, to.layer))), index-float64(i))
	first, last := l.center(from.layer), l.center(to.layer)
	in, out := 1-petriEase(0, .20, t), petriEase(.80, 1, t)
	return petriPoint{
		p.x + in*(start.x-first.x) + out*(end.x-last.x),
		p.y + in*(start.y-first.y) + out*(end.y-last.y),
	}
}

func (l petriLayout) overview(view petriArea, maxScale float64) petriCamera {
	width := float64((l.columns-1)*petriLayerPitch + 22)
	height := float64((l.rows-1)*petriRowPitch + 18)
	return petriCamera{
		petriPoint{float64((l.columns-1)*petriLayerPitch) / 2, float64((l.rows-1)*petriRowPitch) / 2},
		min(maxScale, float64(max(1, view.w-3))/width, float64(max(1, view.h-3))/(height*petriCellAspect)),
	}
}

func mixPetri(a, b, t float64) float64 { return a + (b-a)*t }

func mixPetriPoint(a, b petriPoint, t float64) petriPoint {
	return petriPoint{mixPetri(a.x, b.x, t), mixPetri(a.y, b.y, t)}
}

func petriEase(from, to, t float64) float64 {
	k := clamp((t-from)/(to-from), 0, 1)
	return k * k * (3 - 2*k)
}

func mixPetriCamera(a, b petriCamera, t float64) petriCamera {
	return petriCamera{mixPetriPoint(a.aim, b.aim, t), mixPetri(a.scale, b.scale, t)}
}

func petriCameraAt(view petriArea, layout petriLayout, from, to petriTarget, t float64) (petriCamera, petriPoint, string) {
	closeScale := min(4.5, float64(view.w)/22, float64(view.h)/9)
	overview := layout.overview(view, closeScale*.48)
	start, finish := layout.focus(from), layout.focus(to)
	source := petriCamera{start, closeScale}
	trackStart := petriCamera{start, overview.scale}
	approach := petriCamera{finish, max(overview.scale, closeScale*.40)}
	target := petriCamera{finish, closeScale}

	switch {
	case t < .10:
		return source, start, "SOURCE LOCK"
	case t < .31:
		return mixPetriCamera(source, overview, petriEase(.10, .31, t)), start, "PULL BACK"
	case t < .39:
		return mixPetriCamera(overview, trackStart, petriEase(.31, .39, t)), start, "ROUTE"
	case t < .66:
		k := petriEase(.39, .66, t)
		aim := layout.route(from, to, k)
		return petriCamera{aim, mixPetri(overview.scale, approach.scale, k)}, aim, "TRACK"
	case t < .87:
		return mixPetriCamera(approach, target, petriEase(.66, .87, t)), finish, "ACQUIRE"
	default:
		return target, finish, "TARGET LOCK"
	}
}

func (u *UI) drawPetriTransition(f *render.Frame, a petriArea) {
	u.panel(f, a.x, a.y, a.w, a.h, "TRANSITION / STRUCTURE", render.BrightGreen)
	if a.w < 12 || a.h < 7 {
		return
	}
	state := &u.petri
	from, to := state.from, targetOf(state.target)
	t := state.progress()
	view := petriArea{a.x + 1, a.y + 3, a.w - 2, a.h - 5}
	view, hud := splitPetriHUD(view)
	layout := newPetriLayout(max(from.layers, to.layers))
	camera, aim, phase := petriCameraAt(view, layout, from, to, t)
	f.Text(a.x+2, a.y+1, a.w-4, petriTargetLabel(from)+" > "+petriTargetLabel(to), render.White)
	f.Text(a.x+2, a.y+2, a.w-4, fmt.Sprintf("%s  |  %d layers", phase, to.layers), render.BrightGreen)
	f.Text(a.x+2, a.y+a.h-2, a.w-4, fmt.Sprintf("ZOOM %.2fx   %s", camera.scale, progress(t, 1, min(24, max(0, a.w-20)))), render.Green)
	canvas := petriCameraCanvas{f, view, camera}
	layers := to.layers
	if t < .39 {
		layers = from.layers
	}
	canvas.drawStructure(layout, layers)
	canvas.reticle(aim, t)
	u.drawPetriHUD(f, hud, layout, from, to, aim, phase, t)
}

func petriTargetLabel(p petriTarget) string { return fmt.Sprintf("L%02d %s", p.layer, p.module) }

type petriCameraCanvas struct {
	frame  *render.Frame
	view   petriArea
	camera petriCamera
}

func (c petriCameraCanvas) project(p petriPoint) (int, int) {
	return c.view.x + c.view.w/2 + int(math.Round((p.x-c.camera.aim.x)*c.camera.scale)),
		c.view.y + c.view.h/2 + int(math.Round((p.y-c.camera.aim.y)*c.camera.scale*petriCellAspect))
}

func (c petriCameraCanvas) put(x, y int, r rune, color render.Color) {
	if x >= c.view.x && x < c.view.x+c.view.w && y >= c.view.y && y < c.view.y+c.view.h {
		c.frame.Put(x, y, render.Cell{Rune: r, FG: color})
	}
}

func (c petriCameraCanvas) hline(x1, x2, y int, r rune, color render.Color) {
	if y < c.view.y || y >= c.view.y+c.view.h {
		return
	}
	lo, hi := max(x1, c.view.x), min(x2, c.view.x+c.view.w-1)
	c.frame.HLine(lo, y, hi-lo+1, render.Cell{Rune: r, FG: color})
}

func (c petriCameraCanvas) vline(x, y1, y2 int, color render.Color) {
	if x < c.view.x || x >= c.view.x+c.view.w {
		return
	}
	lo, hi := max(y1, c.view.y), min(y2, c.view.y+c.view.h-1)
	c.frame.VLine(x, lo, hi-lo+1, render.Cell{Rune: '|', FG: color})
}

func (c petriCameraCanvas) label(x, y int, text string, color render.Color) {
	for i, r := range text {
		c.put(x+i, y, r, color)
	}
}

func (c petriCameraCanvas) drawStructure(layout petriLayout, layers int) {
	xSpan := float64(c.view.w)/(2*c.camera.scale) + 11
	ySpan := float64(c.view.h)/(2*c.camera.scale*petriCellAspect) + petriRowPitch
	firstRow := max(0, int(math.Ceil((c.camera.aim.y-ySpan)/petriRowPitch)))
	lastRow := min((layers-1)/layout.columns, int(math.Floor((c.camera.aim.y+ySpan)/petriRowPitch)))
	firstCol := max(0, int(math.Ceil((c.camera.aim.x-xSpan)/petriLayerPitch)))
	lastCol := min(layout.columns-1, int(math.Floor((c.camera.aim.x+xSpan)/petriLayerPitch)))
	for row := firstRow; row <= lastRow; row++ {
		first := row * layout.columns
		last := min(layers-1, first+layout.columns-1)
		x0, y := c.project(layout.center(first))
		x1, _ := c.project(layout.center(last))
		c.hline(min(x0, x1), max(x0, x1), y, '=', render.Green)
		if last+1 < layers {
			_, nextY := c.project(layout.center(last + 1))
			c.vline(x1, y, nextY, render.Green)
			if nextY-y >= 3 {
				c.put(x1, (y+nextY)/2, 'v', render.BrightGreen)
			}
		}
		for col := firstCol; col <= lastCol; col++ {
			layer := first + layout.column(row, col)
			if layer > last {
				continue
			}
			c.drawLayer(layout.center(layer), layer)
			if layer < last && c.camera.scale >= .34 {
				nextX, _ := c.project(layout.center(layer + 1))
				x, _ := c.project(layout.center(layer))
				arrow := '>'
				if nextX < x {
					arrow = '<'
				}
				c.put((x+nextX)/2, y, arrow, render.BrightGreen)
			}
		}
	}
}

func (c petriCameraCanvas) drawLayer(center petriPoint, layer int) {
	x, axisY := c.project(center)
	if c.camera.scale < .24 {
		c.put(x, axisY, '+', render.BrightGreen)
		return
	}
	left, top := c.project(petriPoint{center.x - 9, center.y - 7})
	right, bottom := c.project(petriPoint{center.x + 9, center.y + 7})
	c.hline(left, right, top, '-', render.Green)
	c.hline(left, right, bottom, '-', render.Green)
	c.vline(left, top, bottom, render.Green)
	c.vline(right, top, bottom, render.Green)
	for _, edgeX := range []int{left, right} {
		c.put(edgeX, top, '+', render.Green)
		c.put(edgeX, bottom, '+', render.Green)
	}
	label := fmt.Sprintf("L%02d", layer)
	if right-left > len(label) {
		c.label(left+1, top, label, render.BrightGreen)
	}
	if c.camera.scale >= .8 {
		for _, node := range petriNodes {
			nx, ny := c.project(petriPoint{center.x + node.at.x, center.y + node.at.y})
			c.vline(nx, min(axisY, ny), max(axisY, ny), render.Green)
			c.put(nx, axisY, '+', render.Green)
			c.label(nx-len(node.label)/2, ny, node.label, render.BrightGreen)
		}
	}
}

func (c petriCameraCanvas) reticle(aim petriPoint, t float64) {
	x, y := c.project(aim)
	hw := max(2, min(c.view.w/3, int(math.Round(4*c.camera.scale))+2))
	hh := max(1, min(c.view.h/3, int(math.Round(2*c.camera.scale))+1))
	left, right := x-hw, x+hw
	top, bottom := y-hh, y+hh
	color := render.BrightGreen
	// A short scan confined to the destination bracket.
	if t >= .87 && t < .96 {
		scanY := top + int(math.Round(petriEase(.87, .96, t)*float64(bottom-top)))
		c.hline(left+1, right-1, scanY, ':', render.Green)
	}
	for _, row := range []int{top, bottom} {
		c.put(left, row, '+', color)
		c.put(right, row, '+', color)
		c.hline(left+1, left+min(3, hw-1), row, '-', color)
		c.hline(right-min(3, hw-1), right-1, row, '-', color)
	}
	for _, edge := range []int{left, right} {
		c.put(edge, top+1, '|', color)
		c.put(edge, bottom-1, '|', color)
	}
}
