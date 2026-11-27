package render

import (
	"fmt"
	"math"
	"strconv"
)

type PlotPoint struct {
	Step  int64
	Value float64
}

type PlotTrace struct {
	Points []PlotPoint
	Color  Color
	Marker rune
	Stroke rune // Zero draws measured points only.
}

// DrawPlot draws traces on a shared step domain and an auto-scaled value axis.
// Every in-range sample is projected, including extrema sharing a column.
func DrawPlot(f *Frame, x, y, w, h int, first, last int64, traces ...PlotTrace) {
	if w < 14 || h < 5 || first > last {
		return
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	visible := func(p PlotPoint) bool {
		return p.Step >= first && p.Step <= last && !math.IsNaN(p.Value) && !math.IsInf(p.Value, 0)
	}
	for _, trace := range traces {
		for _, p := range trace.Points {
			if visible(p) {
				lo, hi = min(lo, p.Value), max(hi, p.Value)
			}
		}
	}
	hasData := lo <= hi
	scale := 1.0
	if hasData {
		scale = max(math.Abs(lo), math.Abs(hi))
		if scale == 0 {
			scale = 1
		}
		lo, hi = lo/scale, hi/scale
		if lo == hi {
			lo, hi = lo-.1, hi+.1
		}
	}

	axisW := min(10, w/2)
	left, right := x+axisW, x+w-1
	bottom := y + h - 2
	grid := Cell{Rune: '.', FG: BrightBlack}
	for i := 0; i <= 4; i++ {
		f.VLine(left+(right-left)*i/4, y, bottom-y, grid)
		row := y + (bottom-y)*i/4
		f.HLine(left, row, right-left+1, grid)
		if hasData && (i == 0 || i == 4 || (i == 2 && h >= 7)) {
			v := (hi - (hi-lo)*float64(row-y)/float64(bottom-y)) * scale
			v = max(-math.MaxFloat64, min(math.MaxFloat64, v))
			f.Text(x, row, axisW-1, fmt.Sprintf("%.3g", v), BrightBlack)
		}
	}
	f.VLine(left, y, bottom-y, Cell{Rune: '|', FG: BrightBlack})
	f.HLine(left, bottom, right-left+1, Cell{Rune: '-', FG: BrightBlack})
	f.Put(left, bottom, Cell{Rune: '+', FG: BrightBlack})
	startLabel, endLabel := strconv.FormatInt(first, 10), strconv.FormatInt(last, 10)
	plotW := right - left + 1
	if first >= 0 && first != last && len(startLabel)+len(endLabel)+1 <= plotW {
		f.Text(left, bottom+1, len(startLabel), startLabel, BrightBlack)
	}
	if last >= 0 {
		f.Text(max(left, right-len(endLabel)+1), bottom+1, plotW, endLabel, BrightBlack)
	}
	f.Text(x, bottom+1, axisW-1, "STEP", BrightBlack)
	if !hasData {
		f.Text(left+1, y+(bottom-y)/2, right-left, "NO SAMPLES", White)
		return
	}

	position := func(p PlotPoint) (int, int) {
		px := left + (right-left)/2
		if first != last {
			px = left + int(math.Round(float64(p.Step-first)/float64(last-first)*float64(right-left)))
		}
		py := y + int(math.Round((hi-p.Value/scale)/(hi-lo)*float64(bottom-y)))
		return px, min(bottom, max(y, py))
	}
	for _, trace := range traces {
		if trace.Stroke == 0 {
			continue
		}
		var prevX, prevY int
		started := false
		for _, p := range trace.Points {
			if !visible(p) {
				started = false
				continue
			}
			px, py := position(p)
			if started {
				plotLine(f, prevX, prevY, px, py, Cell{Rune: trace.Stroke, FG: trace.Color})
			}
			prevX, prevY, started = px, py, true
		}
	}
	for _, trace := range traces {
		for _, p := range trace.Points {
			if visible(p) {
				px, py := position(p)
				f.Put(px, py, Cell{Rune: trace.Marker, FG: trace.Color})
			}
		}
	}
}

func plotLine(f *Frame, x, y, endX, endY int, c Cell) {
	dx, dy := max(endX-x, x-endX), -max(endY-y, y-endY)
	sx, sy := 1, 1
	if x > endX {
		sx = -1
	}
	if y > endY {
		sy = -1
	}
	err := dx + dy
	for {
		f.Put(x, y, c)
		if x == endX && y == endY {
			return
		}
		e := 2 * err
		if e >= dy {
			err += dy
			x += sx
		}
		if e <= dx {
			err += dx
			y += sy
		}
	}
}
