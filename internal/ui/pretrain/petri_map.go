package pretrain

import (
	"fmt"
	"math"

	"github.com/Koshling/kli-petri/internal/render"
)

func (u *UI) drawPetriMap(f *render.Frame, a petriArea, s *PetriSample) {
	title := "STRUCTURE / FOCUS MAP"
	if a.w < 26 {
		title = "FOCUS MAP"
	}
	u.panel(f, a.x, a.y, a.w, a.h, title, render.BrightGreen)
	w := a.w - 4
	if a.h < 3 || w < 1 {
		return
	}
	x, y := a.x+2, a.y+1
	if s == nil {
		f.Text(x, y, w, "AWAITING SNAPSHOT", render.White)
		return
	}
	target := targetOf(s)
	status := "LOCK"
	if u.petri.target != nil {
		status = "TRACK"
	}
	f.Text(x, y, w, fmt.Sprintf("%s L%02d  %s", status, target.layer, target.module), render.BrightGreen)
	if a.h < 6 || w < 10 {
		return
	}
	railY := y + 2
	railH := a.h - 4
	full := a.h >= 15 && w >= 20
	if full {
		railH -= 9
	} else {
		railH--
	}
	cursor := float64(target.layer)
	if u.petri.target != nil {
		cursor = mixPetri(float64(u.petri.from.layer), cursor, u.petri.progress())
	}
	drawPetriRail(f, x, railY, w, railH, target, cursor)
	schemaY := railY + railH
	if full {
		drawPetriModule(f, x, schemaY, w, target.module)
	} else {
		f.Text(x, schemaY, w, "[LN]>[A/M]>[+R]>OUT", render.White)
	}
}

func drawPetriRail(f *render.Frame, x, y, w, h int, target petriTarget, cursor float64) {
	railX := x + min(4, w/4)
	f.VLine(railX, y, h, render.Cell{Rune: '|', FG: render.Green})
	rowAt := func(layer float64) int {
		if target.layers == 1 {
			return y + (h-1)/2
		}
		return y + int(math.Round(layer*float64(h-1)/float64(target.layers-1)))
	}
	if target.layers <= h {
		for layer := 0; layer < target.layers; layer++ {
			f.Text(railX, rowAt(float64(layer)), x+w-railX, fmt.Sprintf("+-- L%02d", layer), render.BrightBlack)
		}
	} else {
		for row := 0; row < h; row++ {
			f.Put(railX, y+row, render.Cell{Rune: '+', FG: render.Green})
		}
		f.Text(railX+1, y, x+w-railX-1, " L00", render.BrightBlack)
		if h > 1 {
			f.Text(railX+1, y+h-1, x+w-railX-1, fmt.Sprintf(" L%02d", target.layers-1), render.BrightBlack)
		}
	}
	row := rowAt(cursor)
	f.Text(railX-1, row, x+w-railX+1, "[+]", render.BrightGreen)
	f.Text(railX+3, row, x+w-railX-3, fmt.Sprintf(" L%02d <", int(math.Round(cursor))), render.BrightGreen)
}

// This is a schematic of a transformer layer, with the telemetry focus overlaid.
func drawPetriModule(f *render.Frame, x, y, w int, module string) {
	f.Text(x, y, w, "LAYER SCHEMATIC", render.BrightBlack)
	columns := [...]int{x + 1, x + w/3, x + 2*w/3}
	type node struct {
		col, row      int
		label, module string
	}
	nodes := [...]node{
		{0, 2, " LN ", "norm"}, {1, 2, " ATTN ", "attention"}, {2, 2, " +RES ", "residual"},
		{0, 5, " LN ", "norm"}, {1, 5, " MLP ", "mlp"}, {2, 5, " +RES ", "residual"},
		{1, 7, " OUT ", "output"},
	}
	wire := render.Cell{Rune: '-', FG: render.Green}
	for _, offset := range []int{2, 5} {
		f.HLine(x+1, y+offset, w-2, wire)
		f.HLine(columns[0], y+offset+1, columns[2]-columns[0]+1, wire)
		f.Put(columns[0], y+offset+1, render.Cell{Rune: '+', FG: render.Green})
		f.Put(columns[2], y+offset+1, render.Cell{Rune: '+', FG: render.Green})
	}
	f.Put(columns[1]+1, y+4, render.Cell{Rune: 'v', FG: render.Green})
	selected := nodes[0]
	for _, n := range nodes {
		color := render.White
		if n.module == module {
			selected = n
			color = render.BrightGreen
		}
		f.Text(columns[n.col], y+n.row, min(w/3-1, x+w-columns[n.col]), n.label, color)
	}
	left := columns[selected.col] - 1
	right := columns[selected.col] + min(w/3-1, len(selected.label))
	f.Put(left, y+selected.row, render.Cell{Rune: '[', FG: render.BrightGreen})
	f.Put(right, y+selected.row, render.Cell{Rune: ']', FG: render.BrightGreen})
}
