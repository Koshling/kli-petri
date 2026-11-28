package pretrain

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Koshling/kli-petri/internal/render"
)

// TextWallSample is an atomic result from an external generation source.
type TextWallSample struct {
	Step         *int64              `json:"step"`
	Kind         string              `json:"kind"`
	Prompt       string              `json:"prompt"`
	Continuation *string             `json:"continuation"`
	Source       string              `json:"source"`
	Synthetic    bool                `json:"synthetic"`
	Generation   *GenerationMetadata `json:"generation"`
}

type GenerationMetadata struct {
	Seed        *int64   `json:"seed"`
	Temperature *float64 `json:"temperature"`
	TopP        *float64 `json:"top_p"`
	TopK        *int     `json:"top_k"`
	DoSample    *bool    `json:"do_sample"`
}

func (s TextWallSample) Validate() error {
	if s.Step == nil || *s.Step < 0 || s.Continuation == nil {
		return fmt.Errorf("text_wall requires a nonnegative step and a continuation")
	}
	if s.Kind != "fixed" && s.Kind != "variable" {
		return fmt.Errorf("text_wall kind must be fixed or variable")
	}
	if s.Kind == "variable" && strings.TrimSpace(s.Prompt) == "" {
		return fmt.Errorf("text_wall variable record requires a prompt")
	}
	if g := s.Generation; g != nil {
		if t := g.Temperature; t != nil && finite(*t) && *t < 0 {
			return fmt.Errorf("text_wall generation temperature must be nonnegative when finite")
		}
		if p := g.TopP; p != nil && finite(*p) && (*p < 0 || *p > 1) {
			return fmt.Errorf("text_wall generation top_p must be in [0,1]")
		}
		if k := g.TopK; k != nil && *k < 0 {
			return fmt.Errorf("text_wall generation top_k must be nonnegative")
		}
	}
	return nil
}

// FixedPromptKey keeps identity separate from the truncated display text.
type FixedPromptKey struct {
	digest [sha256.Size]byte
	set    bool
}

func (s TextWallSample) FixedPrompt(previous FixedPromptKey, packet *Packet) (FixedPromptKey, error) {
	if s.Kind != "fixed" {
		return previous, nil
	}
	present := s.Prompt != "" || packet != nil && packet.Fields.Has("prompt") && !packet.Fields.Null("prompt")
	if !present && previous.set {
		return previous, nil
	}
	if strings.TrimSpace(s.Prompt) == "" && !previous.set {
		return previous, fmt.Errorf("first fixed generation requires a prompt")
	}
	next := FixedPromptKey{digest: sha256.Sum256([]byte(s.Prompt)), set: true}
	if previous.set && next != previous {
		return previous, fmt.Errorf("fixed generation changed the pinned prompt")
	}
	return next, nil
}

const wallHistoryLimit = 48

type wallEntry struct {
	step, at             int64
	prompt, text, source string
	generation           *GenerationMetadata
}

type textWallState struct {
	fixedPrompt     string
	fixedKey        FixedPromptKey
	fixed, variable []wallEntry
	timeline        wallTimeline
	synthetic       bool
}

func (u *UI) ObserveTextWall(s TextWallSample) bool { return u.ObserveTextWallPacket(s, nil) }

func (u *UI) ObserveTextWallPacket(s TextWallSample, packet *Packet) bool {
	if s.Validate() != nil {
		return false
	}
	w := &u.textWall
	history := &w.variable
	var prompt string
	if s.Kind == "fixed" {
		history = &w.fixed
		fixed, err := s.FixedPrompt(w.fixedKey, packet)
		if err != nil {
			return false
		}
		if !w.fixedKey.set {
			w.fixedPrompt = wallText(s.Prompt, 2048)
		}
		w.fixedKey = fixed
	} else {
		prompt = wallText(s.Prompt, 2048)
	}
	w.synthetic = w.synthetic || s.Synthetic
	entry := wallEntry{step: *s.Step, prompt: prompt, text: wallText(*s.Continuation, 8192),
		source: wallText(s.Source, 128), generation: s.Generation}
	if packet != nil {
		entry.at = packet.Time
	}
	if s.Kind == "fixed" {
		w.timeline.observe(entry)
	}
	at := sort.Search(len(*history), func(i int) bool {
		p := (*history)[i]
		return p.step > entry.step || p.step == entry.step && p.at > entry.at
	})
	if len(*history) == wallHistoryLimit {
		if at > 0 {
			copy((*history)[:at-1], (*history)[1:at])
			(*history)[at-1] = entry
		}
		return true
	}
	*history = slices.Insert(*history, at, entry)
	return true
}

// Keep the first generation in each step interval and pin the latest step.
// Doubling the interval merges neighboring checkpoints over long runs.
type wallTimeline struct {
	stride      int64
	checkpoints []wallEntry
	latest      wallEntry
}

func (t *wallTimeline) observe(entry wallEntry) {
	const limit = 32
	if t.stride == 0 {
		t.stride = 1
		t.latest = entry
	}
	if entry.step > t.latest.step || entry.step == t.latest.step && entry.at >= t.latest.at {
		t.latest = entry
	}
	first := entry.step
	if len(t.checkpoints) != 0 {
		first = min(first, t.checkpoints[0].step)
	}
	oldStride := t.stride
	for t.latest.step/t.stride-first/t.stride >= limit {
		t.stride *= 2
	}
	if t.stride != oldStride {
		// Retain the earliest existing sample in each enlarged interval.
		merged := t.checkpoints[:0]
		for _, saved := range t.checkpoints {
			if len(merged) == 0 || merged[len(merged)-1].step/t.stride != saved.step/t.stride {
				merged = append(merged, saved)
			}
		}
		clear(t.checkpoints[len(merged):])
		t.checkpoints = merged
	}
	bucket := entry.step / t.stride
	at := sort.Search(len(t.checkpoints), func(i int) bool { return t.checkpoints[i].step/t.stride >= bucket })
	if at == len(t.checkpoints) || t.checkpoints[at].step/t.stride != bucket {
		t.checkpoints = slices.Insert(t.checkpoints, at, entry)
	} else if saved := t.checkpoints[at]; entry.step < saved.step || entry.step == saved.step && entry.at < saved.at {
		t.checkpoints[at] = entry
	}
}

func (t *wallTimeline) samples() []wallEntry {
	if len(t.checkpoints) == 0 {
		return nil
	}
	end := len(t.checkpoints)
	if t.checkpoints[end-1].step == t.latest.step {
		end--
	}
	return append(slices.Clone(t.checkpoints[:end]), t.latest)
}

// Keep external content within the renderer's single-column ASCII policy.
func wallText(raw string, limit int) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	var b strings.Builder
	for _, r := range raw {
		if b.Len() == limit {
			return b.String() + "..."
		}
		switch {
		case r == '\n' || r >= ' ' && r <= '~':
			b.WriteRune(r)
		case r == '\t':
			b.WriteByte(' ')
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func (u *UI) drawTextWall(f *render.Frame) {
	const top = 4
	if f.H <= top {
		return
	}
	split := f.W / 2
	u.panel(f, 0, top, split, f.H-top, "Fixed Prompt", render.White)
	u.panel(f, split, top, f.W-split, f.H-top, "Variable Prompt", render.White)
	first, bottom := top+1, f.H-1
	leftWidth := split - 4
	if leftWidth > 0 && first < bottom {
		prompt := u.textWall.fixedPrompt
		if prompt == "" {
			prompt = "Awaiting fixed prompt."
		}
		maxLines := max(1, min(5, (bottom-first)/3))
		lines := wallWrap(prompt, leftWidth)
		for i, line := range lines[:min(len(lines), maxLines)] {
			if i == maxLines-1 && len(lines) > maxLines && leftWidth >= 3 {
				line = line[:min(len(line), leftWidth-3)] + "..."
			}
			f.Text(2, first+i, leftWidth, line, render.BrightBlack)
		}
		first += min(len(lines), maxLines)
		if first < bottom {
			f.HLine(2, first, leftWidth, render.Cell{Rune: '-', FG: render.BrightBlack})
			first++
		}
	}
	drawWallHistory(f, 2, first, leftWidth, bottom, u.textWall.fixed, false)
	drawWallHistory(f, split+2, top+1, f.W-split-4, bottom, u.textWall.variable, true)
}

func drawWallHistory(f *render.Frame, x, first, width, bottom int, entries []wallEntry, variable bool) {
	if width < 1 || first >= bottom {
		return
	}
	if len(entries) == 0 {
		f.Text(x, first, width, "Awaiting generations.", render.BrightBlack)
		return
	}
	for i := len(entries) - 1; i >= 0 && bottom > first; i-- {
		entry := entries[i]
		header := fmt.Sprintf("Step %d", entry.step)
		if variable && entry.source != "" {
			header += "  |  " + strings.Join(strings.Fields(entry.source), " ")
		}
		if g := entry.generation; g != nil && g.Seed != nil {
			header += fmt.Sprintf("  |  Seed %d", *g.Seed)
		}
		var prompt []string
		if variable {
			prompt = wallWrap("> "+entry.prompt, width)
		}
		body := wallWrap(entry.text, width)
		if entry.text == "" {
			body = []string{"(empty continuation)"}
		}
		height := 1 + len(prompt) + len(body)
		available := bottom - first
		if height > available {
			if i != len(entries)-1 {
				break
			}
			// Keep the newest step and reserve a row for its continuation.
			prompt = prompt[:min(len(prompt), max(0, available-2))]
			bodyRows := max(0, available-1-len(prompt))
			if len(body) > bodyRows {
				body = body[len(body)-bodyRows:]
				if bodyRows > 1 {
					body[0] = "..."
				}
			}
			height = 1 + len(prompt) + len(body)
		}
		row := bottom - height
		f.Text(x, row, width, header, render.BrightBlack)
		for j, line := range prompt {
			f.Text(x, row+1+j, width, line, render.BrightBlack)
		}
		color := render.White
		if i == len(entries)-1 {
			color = render.BrightWhite
		}
		for j, line := range body {
			f.Text(x, row+1+len(prompt)+j, width, line, color)
		}
		bottom = row - 1
	}
}

// Wrap ASCII text on words, preserving explicit line breaks.
func wallWrap(text string, width int) []string {
	if width < 1 {
		return nil
	}
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		var line string
		for _, word := range strings.Fields(paragraph) {
			if line != "" && len(line)+1+len(word) > width {
				lines = append(lines, line)
				line = ""
			}
			for len(word) > width {
				lines = append(lines, word[:width])
				word = word[width:]
			}
			if line != "" {
				line += " "
			}
			line += word
		}
		lines = append(lines, line)
	}
	return lines
}
