package pretrain

import (
	"fmt"
	"math"

	"github.com/Koshling/kli-petri/internal/render"
)

const petriLayerPitch = 24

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

func petriFocusPoint(target petriTarget) petriPoint {
	for _, node := range petriNodes {
		if node.module == target.module {
			return petriPoint{float64(target.layer*petriLayerPitch) + node.at.x, node.at.y}
		}
	}
	return petriPoint{float64(target.layer * petriLayerPitch), 0}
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

func petriCameraAt(view petriArea, from, to petriTarget, t float64) (petriCamera, petriPoint, string) {
	closeScale := min(4.5, float64(view.w)/22, float64(view.h)/9)
	layers := max(from.layers, to.layers)
	extent := float64(layers * petriLayerPitch)
	overviewScale := min(closeScale*.48, float64(view.w-2)/extent)
	start, finish := petriFocusPoint(from), petriFocusPoint(to)
	source := petriCamera{start, closeScale}
	overview := petriCamera{petriPoint{float64((layers-1)*petriLayerPitch) / 2, 0}, overviewScale}
	trackStart := petriCamera{start, overviewScale}
	approach := petriCamera{finish, max(overviewScale, closeScale*.40)}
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
		return mixPetriCamera(trackStart, approach, k), mixPetriPoint(start, finish, k), "TRACK"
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
	camera, aim, phase := petriCameraAt(view, from, to, t)
	format := func(p petriTarget) string { return fmt.Sprintf("L%02d %s", p.layer, p.module) }
	f.Text(a.x+2, a.y+1, a.w-4, format(from)+" > "+format(to), render.White)
	f.Text(a.x+2, a.y+2, a.w-4, fmt.Sprintf("%s  |  %d layers", phase, to.layers), render.BrightGreen)
	f.Text(a.x+2, a.y+a.h-2, a.w-4, fmt.Sprintf("ZOOM %.2fx   %s", camera.scale, progress(t, 1, min(24, max(0, a.w-20)))), render.Green)
	canvas := petriCameraCanvas{f, view, camera}
	layers := to.layers
	if t < .39 {
		layers = from.layers
	}
	canvas.drawStructure(layers)
	canvas.reticle(aim, t)
}

type petriCameraCanvas struct {
	frame  *render.Frame
	view   petriArea
	camera petriCamera
}

func (c petriCameraCanvas) project(p petriPoint) (int, int) {
	return c.view.x + c.view.w/2 + int(math.Round((p.x-c.camera.aim.x)*c.camera.scale)),
		c.view.y + c.view.h/2 + int(math.Round((p.y-c.camera.aim.y)*c.camera.scale*.55))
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

func (c petriCameraCanvas) drawStructure(layers int) {
	cellSpan := float64(c.view.w) / c.camera.scale / 2
	first := max(0, int(math.Floor((c.camera.aim.x-cellSpan)/petriLayerPitch)))
	last := min(layers-1, int(math.Ceil((c.camera.aim.x+cellSpan)/petriLayerPitch)))
	startX, axisY := c.project(petriPoint{-12, 0})
	endX, _ := c.project(petriPoint{float64((layers-1)*petriLayerPitch) + 12, 0})
	c.hline(startX, endX, axisY, '=', render.Green)
	c.put(startX, axisY, '>', render.BrightGreen)
	c.put(endX, axisY, '>', render.BrightGreen)
	stride := max(1, int(math.Ceil(1.0/(petriLayerPitch*c.camera.scale))))
	for layer := first; layer <= last; layer += stride {
		worldX := float64(layer * petriLayerPitch)
		x, _ := c.project(petriPoint{worldX, 0})
		if c.camera.scale < .24 {
			c.put(x, axisY, '+', render.BrightGreen)
			continue
		}
		left, top := c.project(petriPoint{worldX - 9, -7})
		right, bottom := c.project(petriPoint{worldX + 9, 7})
		c.hline(left, right, top, '-', render.Green)
		c.hline(left, right, bottom, '-', render.Green)
		c.vline(left, top, bottom, render.Green)
		c.vline(right, top, bottom, render.Green)
		for _, edgeX := range []int{left, right} {
			c.put(edgeX, top, '+', render.Green)
			c.put(edgeX, bottom, '+', render.Green)
		}
		if right-left >= 5 {
			c.label(left+1, top, fmt.Sprintf("L%02d", layer), render.BrightGreen)
		}
		if c.camera.scale >= .8 {
			for _, node := range petriNodes {
				nx, ny := c.project(petriPoint{worldX + node.at.x, node.at.y})
				c.vline(nx, min(axisY, ny), max(axisY, ny), render.Green)
				c.put(nx, axisY, '+', render.Green)
				c.label(nx-len(node.label)/2, ny, node.label, render.BrightGreen)
			}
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
