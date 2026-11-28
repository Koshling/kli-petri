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

func TestFrameClearResetsRunesAndStyle(t *testing.T) {
	var f Frame
	f.Resize(5, 3)
	styled := Cell{Rune: 'x', FG: Green, BG: Blue, Attr: 1}
	f.Fill(0, 0, 5, 3, styled)
	f.Clear(1, 0, 3, 2)
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			want := styled
			if 1 <= x && x < 4 && y < 2 {
				want = Cell{}
			}
			if got := f.Cells[y*f.W+x]; got != want {
				t.Fatalf("cell (%d,%d)=%+v, want %+v", x, y, got, want)
			}
		}
	}
	f.Put(0, 0, Cell{Rune: '\u0080'})
	if f.Cells[0].Rune != '?' {
		t.Fatal("unsupported nonempty runes must still be replaced")
	}
}

func TestFrameExcessiveDimensionsAreCapped(t *testing.T) {
	var f Frame
	huge := int(^uint(0) >> 1)
	f.Resize(huge, huge)
	if f.W != 1024 || f.H != 512 || len(f.Cells) != 1024*512 {
		t.Fatalf("cap failed: %dx%d (%d cells)", f.W, f.H, len(f.Cells))
	}
	f.Resize(400, 120)
	if f.W != 400 || f.H != 120 {
		t.Fatal("large normal terminal was cropped")
	}
	f.Resize(-1, huge)
	if len(f.Cells) != 0 || f.W != 0 || f.H != 0 {
		t.Fatal("negative geometry should be empty")
	}
}
