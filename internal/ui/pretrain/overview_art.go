package pretrain

import (
	"math"

	"github.com/Koshling/kli-petri/internal/render"
)

type overviewPoint struct{ x, y float64 }

const overviewParticles = 144

func (u *UI) drawOverviewArt(f *render.Frame, a petriArea, done, target *int64) {
	title := "DEVELOPMENT / INTERPRETATION"
	if a.w < 33 {
		title = "INTERPRETATION"
	}
	u.panel(f, a.x, a.y, a.w, a.h, title, render.White)
	if a.w < 5 || a.h < 4 {
		return
	}
	if done == nil || target == nil {
		overviewLines(f, a, a.y+1, render.BrightBlack, "Awaiting token progress")
		return
	}
	p := clamp(float64(*done)/float64(*target), 0, 1)
	points := overviewProjection(p)
	drawOverviewPoints(f, petriArea{a.x + 2, a.y + 1, a.w - 4, a.h - 2}, points[:])
}

// Coordinates can later be sourced from a real projection. This function
// assigns one trajectory per particle and does not measure model internals.
func overviewProjection(progress float64) [overviewParticles]overviewPoint {
	seed := uint32(0x701e1)
	random := func() float64 {
		seed = 1664525*seed + 1013904223
		return float64(seed>>8) / (1 << 24)
	}
	type group struct{ x, y, rx, ry, angle float64 }
	groups := [...]group{
		{.19, .34, .18, .16, -.48}, {.36, .71, .15, .16, .62}, {.58, .30, .18, .22, -.64},
		{.76, .65, .19, .17, .51}, {.86, .27, .09, .12, -.45},
	}
	var points [overviewParticles]overviewPoint
	for i := range points {
		x, y := .02+.96*random(), .04+.92*random()
		g := groups[i%len(groups)]
		r := math.Pow(random(), .75)
		theta := 2 * math.Pi * random()
		dx, dy := g.rx*r*math.Cos(theta), g.ry*r*math.Sin(theta)
		sin, cos := math.Sincos(g.angle)
		tx, ty := g.x+dx*cos-dy*sin, g.y+dx*sin+dy*cos
		// A bend in each path makes the intermediate cloud less uniform.
		bend := math.Sin(math.Pi * progress)
		points[i] = overviewPoint{
			x + (tx-x)*progress + .055*bend*(ty-y),
			y + (ty-y)*progress + .14*bend*(x-tx),
		}
	}
	return points
}

func drawOverviewPoints(f *render.Frame, a petriArea, points []overviewPoint) {
	if a.w < 1 || a.h < 1 {
		return
	}
	w, h := a.w*2, a.h*4
	masks := make([]rune, a.w*a.h)
	bits := [4][2]rune{{1, 8}, {2, 16}, {4, 32}, {64, 128}}
	plot := func(x, y int) bool {
		if x < 0 || x >= w || y < 0 || y >= h {
			return false
		}
		index, bit := (y/4)*a.w+x/2, bits[y%4][x%2]
		if masks[index]&bit != 0 {
			return false
		}
		masks[index] |= bit
		return true
	}
	for _, p := range points[:min(len(points), w*h)] {
		x, y := int(clamp(p.x, 0, 1)*float64(w-1)), int(clamp(p.y, 0, 1)*float64(h-1))
		added := plot(x, y)
		// Keep the plotted count constant even when particles share a dot.
		for r := 1; !added; r++ {
			for dx := -r; dx <= r && !added; dx++ {
				added = plot(x+dx, y-r) || plot(x-dx, y+r)
			}
			for dy := -r + 1; dy < r && !added; dy++ {
				added = plot(x-r, y+dy) || plot(x+r, y-dy)
			}
		}
	}
	for i, mask := range masks {
		if mask == 0 {
			continue
		}
		color := render.White
		if mask&(mask-1) == 0 {
			color = render.BrightBlack
		}
		f.Put(a.x+i%a.w, a.y+i/a.w, render.Cell{Rune: '⠀' + mask, FG: color})
	}
}
