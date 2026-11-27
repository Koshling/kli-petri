package render

import (
	"bytes"
	"testing"
)

func TestFrameAndDiff(t *testing.T) {
	for _, size := range [][2]int{{1, 1}, {2, 2}, {80, 24}, {160, 50}, {240, 70}} {
		var f Frame
		f.Resize(size[0], size[1])
		f.Put(-1, 0, Cell{Rune: 'X'})
		f.Text(size[0]-1, 0, 10, "AB", White)
		if f.Cells[size[0]-1].Rune != 'A' {
			t.Fatalf("clipping %v", size)
		}
		if f.Cells[0].Rune != 'A' && f.Cells[0].Rune != '\x00' {
			t.Fatalf("out of bounds %v", size)
		}
		var out bytes.Buffer
		var r Renderer
		if err := r.Draw(&out, &f); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := r.Draw(&out, &f); err != nil || out.Len() != 0 {
			t.Fatalf("unchanged frame %v: %v, %d bytes", size, err, out.Len())
		}
		if size != [2]int{1, 1} { // bottom-right is intentionally never written
			f.Put(0, 0, Cell{Rune: 'Z'})
			if err := r.Draw(&out, &f); err != nil || out.Len() == 0 {
				t.Fatalf("changed frame %v: %v", size, err)
			}
		}
		f.Resize(size[0]+1, size[1]+1)
		if err := r.Draw(&out, &f); err != nil {
			t.Fatal(err)
		}
	}
}

func BenchmarkDiff160x50(b *testing.B) {
	var f Frame
	f.Resize(160, 50)
	var r Renderer
	var out bytes.Buffer
	_ = r.Draw(&out, &f)
	for b.Loop() {
		out.Reset()
		_ = r.Draw(&out, &f)
	}
}
