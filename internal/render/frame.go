package render

// Color 0 uses the terminal's default color. Other values are ANSI colors.
type Color uint8

const (
	Default Color = iota
	Black
	Red
	Green
	Yellow
	Blue
	Magenta
	Cyan
	White
	BrightBlack
	BrightRed
	BrightGreen
	BrightYellow
	BrightBlue
	BrightMagenta
	BrightCyan
	BrightWhite
)

type Cell struct {
	Rune rune
	FG   Color
	BG   Color
	Attr uint8 // bit 0: bold
}

type Frame struct {
	W, H  int
	Cells []Cell
}

// LimitSize caps one frame to 524288 cells (4 MiB with the current Cell).
func LimitSize(w, h int) (int, int) {
	if w < 0 || h < 0 {
		return 0, 0
	}
	return min(w, 1024), min(h, 512)
}

func (f *Frame) Resize(w, h int) {
	w, h = LimitSize(w, h)
	n := w * h
	if cap(f.Cells) < n {
		f.Cells = make([]Cell, n)
	} else {
		f.Cells = f.Cells[:n]
		clear(f.Cells)
	}
	f.W, f.H = w, h
}

func (f *Frame) Put(x, y int, c Cell) {
	if x < 0 || y < 0 || x >= f.W || y >= f.H {
		return
	}
	if c.Rune != 0 && !singleColumn(c.Rune) {
		c.Rune = '?'
	}
	f.Cells[y*f.W+x] = c
}

func singleColumn(r rune) bool {
	if r >= 32 && r <= 126 {
		return true
	}
	// Deliberately limited to the one-cell block glyphs used by Technical.
	return r >= '▁' && r <= '█' || r >= '⠀' && r <= '⣿'
}

func (f *Frame) Text(x, y, width int, s string, fg Color) {
	if width <= 0 {
		return
	}
	for _, r := range s {
		if width == 0 {
			break
		}
		f.Put(x, y, Cell{Rune: r, FG: fg})
		x++
		width--
	}
}

func (f *Frame) HLine(x, y, width int, c Cell) {
	for i := 0; i < width; i++ {
		f.Put(x+i, y, c)
	}
}

func (f *Frame) VLine(x, y, height int, c Cell) {
	for i := 0; i < height; i++ {
		f.Put(x, y+i, c)
	}
}

func (f *Frame) Fill(x, y, w, h int, c Cell) {
	for yy := max(0, y); yy < min(f.H, y+h); yy++ {
		for xx := max(0, x); xx < min(f.W, x+w); xx++ {
			f.Put(xx, yy, c)
		}
	}
}

func (f *Frame) Clear(x, y, w, h int) { f.Fill(x, y, w, h, Cell{}) }

func (f *Frame) Rect(x, y, w, h int, c Cell) {
	if w <= 0 || h <= 0 {
		return
	}
	f.HLine(x, y, w, c)
	f.HLine(x, y+h-1, w, c)
	f.VLine(x, y, h, c)
	f.VLine(x+w-1, y, h, c)
}
