package render

import (
	"bytes"
	"io"
	"strconv"
)

type Renderer struct {
	Previous Frame
	valid    bool
	buf      bytes.Buffer
}

func (r *Renderer) Draw(out io.Writer, next *Frame) error {
	full := !r.valid || r.Previous.W != next.W || r.Previous.H != next.H
	r.buf.Reset()
	if full {
		r.buf.WriteString("\x1b[2J")
	}
	for y := 0; y < next.H; y++ {
		for x := 0; x < next.W; {
			if !full && next.Cells[y*next.W+x] == r.Previous.Cells[y*next.W+x] {
				x++
				continue
			}
			start := x
			for x < next.W && (full || next.Cells[y*next.W+x] != r.Previous.Cells[y*next.W+x]) {
				x++
			}
			// Writing the bottom-right cell can scroll some terminals.
			end := x
			if y == next.H-1 && end == next.W {
				end--
			}
			if end <= start {
				continue
			}
			r.buf.WriteString("\x1b[")
			r.buf.WriteString(strconv.Itoa(y + 1))
			r.buf.WriteByte(';')
			r.buf.WriteString(strconv.Itoa(start + 1))
			r.buf.WriteByte('H')
			var style Cell
			style.FG = 255 // force initial style
			for i := start; i < end; i++ {
				c := next.Cells[y*next.W+i]
				if c.FG != style.FG || c.BG != style.BG || c.Attr != style.Attr {
					writeStyle(&r.buf, c)
					style = c
				}
				if c.Rune == 0 {
					r.buf.WriteByte(' ')
				} else {
					r.buf.WriteRune(c.Rune)
				}
			}
		}
	}
	if r.buf.Len() == 0 {
		return nil
	}
	r.buf.WriteString("\x1b[0m")
	data := r.buf.Bytes()
	for len(data) > 0 {
		n, err := out.Write(data)
		if err != nil || n == 0 {
			r.valid = false
			if err == nil {
				err = io.ErrShortWrite
			}
			return err
		}
		data = data[n:]
	}
	r.Previous.Resize(next.W, next.H)
	copy(r.Previous.Cells, next.Cells)
	r.valid = true
	return nil
}

func writeStyle(b *bytes.Buffer, c Cell) {
	b.WriteString("\x1b[0")
	if c.Attr&1 != 0 {
		b.WriteString(";1")
	}
	if c.FG != Default {
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(colorCode(c.FG, false)))
	}
	if c.BG != Default {
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(colorCode(c.BG, true)))
	}
	b.WriteByte('m')
}

func colorCode(c Color, bg bool) int {
	n := int(c) - 1
	base := 30
	if bg {
		base = 40
	}
	if n >= 8 {
		base += 60
		n -= 8
	}
	return base + n
}
