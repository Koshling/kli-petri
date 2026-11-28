package pretrain

import (
	"fmt"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

var Tabs = [...]string{"Petri", "ASCIIloscope", "Technical", "Text Wall", "Overview"}
var colors = [...]render.Color{render.Green, render.Blue, render.White, render.White, render.White}

// RunState is the most recent lifecycle metadata for the current journal.
type RunState struct {
	Kind, RunID, Mode, Status string
	Version                   int64
	StartedAt                 time.Time
	Time                      int64
	Step                      *int64
}

type UI struct {
	Tab           int
	Source        string
	Technical     TechnicalState
	scope         scopeState
	textWall      textWallState
	petri         petriState
	passport      OverviewPassport
	passportTimes [16]int64
	Run           RunState
}

func (u *UI) Key(key rune) bool {
	if u.Tab == 0 && (key == 'f' || key == 'F') {
		return u.petri.replay()
	}
	if u.Tab == 1 && (key == 's' || key == 'S') {
		u.scope.selected = (u.scope.selected + 1) % len(scopeSignals)
		return true
	}
	if key < '1' || key > '5' {
		return false
	}
	n := int(key - '1')
	if n == u.Tab {
		return false
	}
	if u.Tab == 0 {
		u.petri.finishTransition()
		u.petri.signalElapsed = 0
		u.petri.signalVisible = false
	}
	u.Tab = n
	return true
}

func (u *UI) Draw(f *render.Frame) {
	fg := colors[u.Tab]
	status := "NO DATA SOURCE"
	if u.Source != "" {
		status = "SOURCE: " + u.Source
	}
	if u.Run.RunID != "" {
		run := u.Run.Status
		if run == "" {
			run = "active"
		}
		status += "  |  " + run
	}
	f.Text(0, 0, f.W, "KLI-Petri  |  Pretrain  |  "+status, render.White)
	menu := ""
	for i, name := range Tabs {
		if i > 0 {
			menu += "  "
		}
		menu += fmt.Sprintf("[%d] %s", i+1, name)
	}
	f.Text(0, 1, f.W, menu, render.BrightBlack)
	title := Tabs[u.Tab]
	if u.Tab == 4 && (u.passport.Synthetic || u.petri.synthetic || u.scope.synthetic || u.textWall.synthetic || u.Technical.Latest.Status == "SYNTHETIC") {
		title += " [SYNTHETIC DATA]"
	}
	if u.Tab == 0 && u.petri.synthetic {
		title += " [SYNTHETIC DATA]"
	}
	if u.Tab == 1 && u.scope.synthetic {
		title += " [SYNTHETIC DATA]"
	}
	if u.Tab == 3 && u.textWall.synthetic {
		title += " [SYNTHETIC DATA]"
	}
	if u.Tab == 2 && u.Technical.Seen && u.Technical.Latest.Status == "SYNTHETIC" {
		title += " [SYNTHETIC DATA]"
	}
	f.Text(0, 2, f.W, title, fg)
	if u.Tab == 4 {
		u.drawOverview(f)
		return
	}
	if u.Tab == 0 {
		u.drawPetri(f)
		return
	}
	if u.Tab == 1 {
		u.drawScope(f)
		return
	}
	if u.Tab == 3 {
		u.drawTextWall(f)
		return
	}
	if u.Tab == 2 && u.Technical.Seen {
		u.drawTechnical(f)
		return
	}
	f.Text(0, 4, f.W, "Awaiting data. Start training to begin observation.", fg)
}
