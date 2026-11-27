package pretrain

import (
	"fmt"
	"math"

	"github.com/Koshling/kli-petri/internal/render"
)

type petriHUD struct {
	scan, lock, profile, focus petriArea
}

func splitPetriHUD(view petriArea) (petriArea, petriHUD) {
	const gap = 2
	var hud petriHUD
	if view.w < 76 || view.h < 13 {
		return view, hud
	}
	side := min(28, view.w/4)
	profileH := min(12, view.h/2+2)
	hud.profile = petriArea{view.x + view.w - side, view.y + view.h - profileH, side, profileH}
	view.w -= side + gap
	if view.w >= 86 && view.h >= 21 {
		hud.scan = petriArea{view.x, view.y, side, min(12, view.h-11)}
		hud.lock = petriArea{view.x, view.y + view.h - 5, side, 5}
		hud.focus = petriArea{hud.profile.x, view.y, side, 6}
		view.x += side + gap
		view.w -= side + gap
	}
	return view, hud
}

func (u *UI) revealPetriPanel(f *render.Frame, a petriArea, title string, start, t float64) (petriArea, bool) {
	if a.w == 0 || t < start {
		return petriArea{}, false
	}
	a.h = 2 + int(math.Round(float64(a.h-2)*petriEase(start, start+.14, t)))
	u.panel(f, a.x, a.y, a.w, a.h, title, render.Green)
	for _, y := range []int{a.y, a.y + a.h - 1} {
		f.Put(a.x, y, render.Cell{Rune: '+', FG: render.Green})
		f.Put(a.x+a.w-1, y, render.Cell{Rune: '+', FG: render.Green})
	}
	return petriArea{a.x + 1, a.y + 1, a.w - 2, a.h - 2}, a.h > 2
}

func (u *UI) drawPetriHUD(f *render.Frame, hud petriHUD, layout petriLayout, from, to petriTarget, aim petriPoint, phase string, t float64) {
	if a, ok := u.revealPetriPanel(f, hud.scan, "POSITION SCAN", .08, t); ok {
		f.Text(a.x+1, a.y+a.h-1, a.w-2, "S:FROM T:TO @:AIM", render.Green)
		a.h--
		if a.h >= 3 {
			canvas := petriCameraCanvas{f, a, layout.overview(a, .55)}
			canvas.drawStructure(layout, max(from.layers, to.layers))
			sx, sy := canvas.project(layout.center(from.layer))
			tx, ty := canvas.project(layout.center(to.layer))
			ax, ay := canvas.project(aim)
			if ax != sx || ay != sy {
				canvas.put(ax, ay, '@', render.White)
			}
			canvas.put(sx, sy, 'S', render.White)
			canvas.put(tx, ty, 'T', render.BrightGreen)
		}
	}
	if a, ok := u.revealPetriPanel(f, hud.focus, "SUBSYSTEM", .04, t); ok {
		f.Text(a.x+1, a.y, a.w-2, petriTargetLabel(to), render.BrightGreen)
		if a.h >= 2 {
			f.Text(a.x+1, a.y+1, a.w-2, to.model, render.White)
		}
		if a.h >= 3 {
			f.Text(a.x+1, a.y+2, a.w-2, fmt.Sprintf("Step %d", *u.petri.target.Step), render.White)
		}
	}
	if a, ok := u.revealPetriPanel(f, hud.lock, "ACQUISITION", .28, t); ok {
		f.Text(a.x+1, a.y, a.w-2, phase, render.BrightGreen)
		if a.h >= 2 {
			f.Text(a.x+1, a.y+1, a.w-2, progress(t, 1, a.w-2), render.Green)
		}
	}
	if a, ok := u.revealPetriPanel(f, hud.profile, "TARGET PROFILE", .12, t); ok {
		f.Text(a.x+1, a.y+a.h-1, a.w-2, "SCHEMATIC", render.Green)
		if a.h >= 4 {
			drawPetriProfile(f, petriArea{a.x + 1, a.y, a.w - 2, a.h - 1}, t)
		}
	}
}

// The profile rotates eight vertices, then rasterizes twelve edges at Braille
// dot resolution. It is an illustration with no model data or persistent state.
func drawPetriProfile(f *render.Frame, a petriArea, t float64) {
	sin, cos := math.Sincos(2*math.Pi*t + .45)
	pitchSin, pitchCos := math.Sincos(.43)
	type dot struct{ x, y int }
	var points [8]dot
	w, h := a.w*2, a.h*4
	scale := min(float64(w-2)/4, float64(h-2)/3.8)
	for i := range points {
		x, y, z := -1.20, -.65, -.85
		if i&1 != 0 {
			x = -x
		}
		if i&2 != 0 {
			y = -y
		}
		if i&4 != 0 {
			z = -z
		}
		x, z = x*cos+z*sin, z*cos-x*sin
		y, z = y*pitchCos-z*pitchSin, y*pitchSin+z*pitchCos
		perspective := 4 / (4 + z)
		points[i] = dot{w/2 + int(math.Round(x*scale*perspective)), h/2 + int(math.Round(y*scale*perspective))}
	}
	bits := [4][2]byte{{1, 8}, {2, 16}, {4, 32}, {64, 128}}
	// The HUD layout bounds the drawing to a 28 by 12 cell panel.
	var masks [28 * 12]byte
	for i, start := range points {
		for _, axis := range [...]int{1, 2, 4} {
			if i&axis != 0 {
				continue
			}
			end := points[i|axis]
			n := max(1, abs(end.x-start.x), abs(end.y-start.y))
			for j := 0; j <= n; j++ {
				k := float64(j) / float64(n)
				x := int(math.Round(mixPetri(float64(start.x), float64(end.x), k)))
				y := int(math.Round(mixPetri(float64(start.y), float64(end.y), k)))
				if x >= 0 && x < w && y >= 0 && y < h {
					masks[y/4*a.w+x/2] |= bits[y%4][x%2]
				}
			}
		}
	}
	for i, mask := range masks[:a.w*a.h] {
		if mask != 0 {
			f.Put(a.x+i%a.w, a.y+i/a.w, render.Cell{Rune: '\u2800' + rune(mask), FG: render.BrightGreen})
		}
	}
}
