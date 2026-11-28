package pretrain

import (
	"fmt"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

// PetriAttention is a slice of post-softmax attention for one batch item and head.
// Rows index query tokens and columns index key tokens, both in input order.
type PetriAttention struct {
	Head           *int        `json:"head"`
	BatchIndex     *int        `json:"batch_index"`
	QueryPositions []int       `json:"query_positions"`
	KeyPositions   []int       `json:"key_positions"`
	Weights        petriMatrix `json:"weights"`
}

func (a PetriAttention) validate() error {
	rows, cols := len(a.QueryPositions), len(a.KeyPositions)
	if a.Head == nil || *a.Head < 0 || a.BatchIndex == nil || *a.BatchIndex < 0 {
		return fmt.Errorf("petri attention requires nonnegative head and batch_index")
	}
	if rows == 0 || rows > 64 || cols == 0 || cols > 128 || len(a.Weights) != rows {
		return fmt.Errorf("petri attention weights must match query and key positions within 64 by 128")
	}
	for _, positions := range [][]int{a.QueryPositions, a.KeyPositions} {
		for i, pos := range positions {
			if pos < 0 || i > 0 && pos <= positions[i-1] {
				return fmt.Errorf("petri attention token positions must be nonnegative and strictly increasing")
			}
		}
	}
	for _, row := range a.Weights {
		if len(row) != cols {
			return fmt.Errorf("petri attention weights must match the number of key positions")
		}
		for _, value := range row {
			if finite(value) && (value < 0 || value > 1) {
				return fmt.Errorf("petri attention weights must be in [0,1]")
			}
		}
	}
	return nil
}

const (
	petriSignalPeriod = 3 * time.Second
	petriSignalEffect = 240 * time.Millisecond
	petriSignalFrame  = 40 * time.Millisecond
)

type petriSignal struct {
	attention bool
	noise     int
}

func signalAt(elapsed time.Duration) petriSignal {
	view := petriSignal{attention: elapsed/petriSignalPeriod%2 == 1}
	offset := elapsed % petriSignalPeriod
	if elapsed >= petriSignalPeriod && offset < petriSignalEffect {
		view.noise = 1 + int(offset/petriSignalFrame)
	}
	return view
}

func (s *petriState) tick(dt time.Duration) bool {
	if s.target != nil {
		s.advance(dt)
		return true
	}
	if !s.signalVisible || s.current == nil || s.current.Attention == nil {
		return false
	}
	before := signalAt(s.signalElapsed)
	// Keep the initial acquisition quiet and preserve the phase thereafter.
	next := s.signalElapsed + dt
	if next >= 3*petriSignalPeriod {
		next = petriSignalPeriod + (next-petriSignalPeriod)%(2*petriSignalPeriod)
	}
	s.signalElapsed = next
	return before != signalAt(s.signalElapsed)
}

func (u *UI) drawPetriSignal(f *render.Frame, a petriArea, sample *PetriSample) {
	s := &u.petri
	s.signalVisible = s.target == nil && sample != nil && sample.Attention != nil && a.w >= 16 && a.h >= 4
	view := petriSignal{}
	if s.signalVisible {
		view = signalAt(s.signalElapsed)
	}
	if !view.attention {
		u.petriHeat(f, a, sample, false)
	} else {
		m := sample.Attention
		title := "ATTENTION MATRIX"
		if a.w < 21 {
			title = "ATTENTION"
		}
		u.panel(f, a.x, a.y, a.w, a.h, title, render.BrightGreen)
		q, k := m.QueryPositions, m.KeyPositions
		label := fmt.Sprintf("H%d B%d  %dx%d", *m.Head, *m.BatchIndex, len(q), len(k))
		tokens := fmt.Sprintf("  Q%d..%d K%d..%d", q[0], q[len(q)-1], k[0], k[len(k)-1])
		if _, _, special := matrixPeak(m.Weights); special {
			label += " ? nonfinite"
		}
		if len(label)+len(tokens) <= a.w-4 {
			label += tokens
		}
		f.Text(a.x+2, a.y+1, a.w-4, label, render.BrightBlack)
		drawPetriField(f, petriArea{a.x + 2, a.y + 2, a.w - 4, a.h - 3}, m.Weights, 1, false)
	}
	if view.noise != 0 && (view.attention || len(sample.Activations) != 0) {
		drawPetriSignalNoise(f, petriArea{a.x + 2, a.y + 2, a.w - 4, a.h - 3}, view.noise)
	}
}

// A decaying interference sweep stays inside the selected heat map.
func drawPetriSignalNoise(f *render.Frame, a petriArea, phase int) {
	const interference = ".:/-+*#"
	frames := int(petriSignalEffect / petriSignalFrame)
	scan := (phase - 1) * a.h / frames
	for y := 0; y < a.h; y++ {
		for x := 0; x < a.w; x++ {
			n := (x*13 + y*17 + phase*19 + x*y*3) % 31
			if n >= frames-phase && y != scan {
				continue
			}
			color := render.Green
			if (y == scan || phase <= 2) && n%3 == 0 {
				color = render.BrightWhite
			}
			f.Put(a.x+x, a.y+y, render.Cell{Rune: rune(interference[n%len(interference)]), FG: color})
		}
	}
}
