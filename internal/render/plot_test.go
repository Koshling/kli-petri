package render

import "testing"

func TestPlotPreservesSpikeWithinColumn(t *testing.T) {
	var f Frame
	f.Resize(32, 14)
	DrawPlot(&f, 0, 0, f.W, f.H, 0, 1000,
		PlotTrace{Points: []PlotPoint{{0, 1}, {1, 10}, {2, 1}, {1000, 1}}, Marker: '*', Stroke: ':', Color: BrightBlue},
		PlotTrace{Points: []PlotPoint{{500, 3}}, Marker: 'v', Color: BrightWhite},
	)
	if got := f.Cells[10]; got.Rune != '*' || got.FG != BrightBlue {
		t.Fatalf("peak at top of first plot column: got %+v", got)
	}
	count := 0
	for i, c := range f.Cells {
		if c.Rune == 'v' {
			count++
			if i%f.W != 21 {
				t.Fatalf("validation step projected at column %d", i%f.W)
			}
		}
	}
	if count != 1 {
		t.Fatalf("sparse validation produced %d markers", count)
	}
}

func TestPlotConstantValue(t *testing.T) {
	var f Frame
	f.Resize(32, 14)
	DrawPlot(&f, 0, 0, f.W, f.H, 21, 21,
		PlotTrace{Points: []PlotPoint{{21, 0}}, Marker: '*', Color: BrightBlue})
	if c := f.Cells[6*f.W+20]; c.Rune != '*' {
		t.Fatalf("constant zero should be visible near the center: %+v", c)
	}
}
