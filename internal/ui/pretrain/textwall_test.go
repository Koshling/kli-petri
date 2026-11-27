package pretrain

import (
	"strings"
	"testing"

	"github.com/Koshling/kli-petri/internal/render"
)

func TestWallKeepsPromptAndShowsLatestAtBottom(t *testing.T) {
	u := UI{Tab: 3}
	for i := range wallHistoryLimit + 2 {
		step := int64(i)
		text := "older text"
		if i == wallHistoryLimit+1 {
			text = "latest text"
		}
		u.ObserveTextWall(TextWallSample{Step: &step, Kind: "fixed", Prompt: "Pinned prompt", Continuation: &text})
	}
	step, text := int64(80), "variable result"
	u.ObserveTextWall(TextWallSample{Step: &step, Kind: "variable", Prompt: "Different prompt", Continuation: &text, Source: "validation", Synthetic: true})
	if got := u.textWall.fixed; len(got) != wallHistoryLimit || got[0].step != 2 {
		t.Fatal("fixed history did not evict oldest entries")
	}
	for _, size := range [][2]int{{160, 50}, {80, 24}, {1, 6}} {
		var f render.Frame
		f.Resize(size[0], size[1])
		u.Draw(&f)
		if size[0] == 1 {
			continue
		}
		rows := strings.Split(scopeFrameText(&f), "\n")
		if !strings.Contains(rows[5], "Pinned prompt") ||
			!strings.Contains(rows[size[1]-2], "latest text") ||
			!strings.Contains(rows[size[1]-2], "variable result") ||
			!strings.Contains(rows[size[1]-4], "Step 80  |  validation") {
			t.Fatalf("missing pinned prompt or bottom entries at %v", size)
		}
	}
}

func TestWallWrapAndExternalControls(t *testing.T) {
	got := wallWrap(wallText("abc defgh\r\n\x1b!", 40), 4)
	if strings.Join(got, "/") != "abc/defg/h/?!" {
		t.Fatalf("wrapped lines: %q", got)
	}
}
