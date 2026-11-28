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

func TestWallTimelineOutlivesRecentHistory(t *testing.T) {
	u := UI{Tab: 4}
	prompt, text := "Pinned prompt", "synthetic continuation"
	seed := int64(0)
	observe := func(step int64) {
		if !u.ObserveTextWall(TextWallSample{Step: &step, Kind: "fixed", Prompt: prompt, Continuation: &text,
			Generation: &GenerationMetadata{Seed: &seed}, Synthetic: true}) {
			t.Fatalf("rejected step %d", step)
		}
	}
	for i := 1; i <= 1000; i++ {
		observe(int64(i))
	}
	observe(0)
	observe(990)
	recent := u.textWall.fixed
	if len(recent) != wallHistoryLimit || recent[len(recent)-1].step != 1000 {
		t.Fatal("late entries should not displace the latest steps")
	}
	checkpoints := u.textWall.timeline.samples()
	if len(checkpoints) > 33 || checkpoints[0].step != 0 || checkpoints[len(checkpoints)-1].step != 1000 {
		t.Fatal("lost early or latest checkpoint or exceeded timeline bound")
	}
	var f render.Frame
	f.Resize(160, 50)
	u.Draw(&f)
	for _, want := range []string{"+ Step 0", "+ Step 320", "+ Step 672", "+ Step 1000"} {
		if !strings.Contains(scopeFrameText(&f), want) {
			t.Errorf("missing Overview checkpoint %q", want)
		}
	}
	u.Key('4')
	clear(f.Cells)
	u.Draw(&f)
	if !strings.Contains(scopeFrameText(&f), "Seed 0") {
		t.Fatal("explicit zero seed was lost")
	}
}
