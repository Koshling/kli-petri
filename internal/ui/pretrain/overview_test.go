package pretrain

import (
	"math/bits"
	"slices"
	"strings"
	"testing"

	"github.com/Koshling/kli-petri/internal/render"
)

func TestOverviewFourColumns(t *testing.T) {
	u := UI{Tab: 4}
	u.ObserveOverview(OverviewPassport{Name: "DEMO", Synthetic: true})
	for _, size := range [][2]int{{160, 50}, {80, 24}, {8, 8}, {0, 0}} {
		var f render.Frame
		f.Resize(size[0], size[1])
		u.Draw(&f)
		if size[0] < 80 {
			continue
		}
		rows := strings.Split(scopeFrameText(&f), "\n")
		header := max(8, (size[1]-4)/4)
		row := rows[4+header]
		for i, title := range []string{"PETRI", "ASCIILOSCOPE", "TECHNICAL", "TEXT WALL"} {
			if !strings.Contains(row[size[0]*i/4:size[0]*(i+1)/4], title) {
				t.Errorf("%v missing %s in its column", size, title)
			}
		}
		if !strings.Contains(rows[5], "DEMO") || !strings.Contains(rows[5], "Awaiting token progress") || u.Animating() {
			t.Fatalf("unexpected passport or animation at %v", size)
		}
	}
}

func TestOverviewBrailleCountAndDeterminism(t *testing.T) {
	for _, size := range [][2]int{{40, 8}, {8, 3}, {1, 1}} {
		var f render.Frame
		f.Resize(size[0], size[1])
		a := petriArea{0, 0, f.W, f.H}
		for _, p := range []float64{0, .5, 1} {
			clear(f.Cells)
			points := overviewProjection(p)
			drawOverviewPoints(&f, a, points[:])
			count := 0
			for _, c := range f.Cells {
				if c.Rune >= '⠀' && c.Rune <= '⣿' {
					count += bits.OnesCount32(uint32(c.Rune - '⠀'))
				}
			}
			if count != min(overviewParticles, f.W*f.H*8) {
				t.Fatalf("count %d at progress %.1f size %v", count, p, size)
			}
			frame := slices.Clone(f.Cells)
			clear(f.Cells)
			again := overviewProjection(p)
			drawOverviewPoints(&f, a, again[:])
			if !slices.Equal(frame, f.Cells) {
				t.Fatal("projection changed for the same progress")
			}
		}
	}
	if overviewProjection(0) == overviewProjection(1) {
		t.Fatal("progress did not move any particles")
	}
}
