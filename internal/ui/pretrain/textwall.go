package pretrain

import (
	"fmt"
	"strings"

	"github.com/Koshling/kli-petri/internal/render"
)

// TextWallSample is a provisional record from an external generation source.
type TextWallSample struct {
	Step         *int64  `json:"step"`
	Kind         string  `json:"kind"`
	Prompt       string  `json:"prompt"`
	Continuation *string `json:"continuation"`
	Source       string  `json:"source"`
	Synthetic    bool    `json:"synthetic"`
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
	return nil
}

const wallHistoryLimit = 48

type wallEntry struct {
	step                 int64
	prompt, text, source string
}

type textWallState struct {
	fixedPrompt     string
	fixed, variable []wallEntry
	synthetic       bool
}

func (u *UI) ObserveTextWall(s TextWallSample) bool {
	if s.Validate() != nil {
		return false
	}
	w := &u.textWall
	history := &w.variable
	prompt := wallText(s.Prompt, 2048)
	if s.Kind == "fixed" {
		history = &w.fixed
		if w.fixedPrompt == "" {
			if strings.TrimSpace(prompt) == "" {
				return false
			}
			w.fixedPrompt = prompt
		} else if prompt != "" && prompt != w.fixedPrompt {
			return false
		}
		prompt = ""
	}
	w.synthetic = w.synthetic || s.Synthetic
	if len(*history) == wallHistoryLimit {
		copy(*history, (*history)[1:])
		*history = (*history)[:wallHistoryLimit-1]
	}
	*history = append(*history, wallEntry{step: *s.Step, prompt: prompt,
		text: wallText(*s.Continuation, 8192), source: wallText(s.Source, 128)})
	return true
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
