package pretrain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

// probeSchedule estimates source active time from one local monotonic anchor.
// A restored schedule has no live anchor and must wait for a fresh declaration.
type probeSchedule struct {
	start, deadline, anchorTime int64
	anchor                      time.Time
	hasFocus, scheduled         bool
}

func (p *probeSchedule) activeTime(now time.Time) int64 {
	elapsed := max(0, now.Sub(p.anchor).Milliseconds())
	return p.anchorTime + min(elapsed, math.MaxInt64-p.anchorTime)
}

func (p *probeSchedule) observe(at int64, sameFocus, present bool, deadline *int64, historical bool, now time.Time) {
	if !sameFocus || !p.hasFocus {
		*p = probeSchedule{start: at, hasFocus: true}
	}
	if historical {
		return
	}
	if !p.anchor.IsZero() {
		at = max(at, p.activeTime(now))
	}
	if present && deadline == nil {
		p.scheduled = false
		p.anchor, p.anchorTime = now, at
		return
	}
	if !p.scheduled && !present {
		return
	}
	p.anchor, p.anchorTime = now, at
	if present {
		p.deadline, p.scheduled = *deadline, true
	}
}

type probeDisplay struct {
	state   uint8
	percent int
	tenths  int64
}

const (
	probeUnknown uint8 = iota
	probeCounting
	probeWaiting
)

func (p *probeSchedule) display(now time.Time, width int) probeDisplay {
	if !p.scheduled {
		return probeDisplay{}
	}
	nowAt := p.activeTime(now)
	if nowAt >= p.deadline {
		return probeDisplay{state: probeWaiting, percent: 100}
	}
	remaining := p.deadline - nowAt
	result := probeDisplay{state: probeCounting}
	result.percent = min(99, int(float64(nowAt-p.start)/float64(p.deadline-p.start)*100))
	if width >= 29 {
		// Round up so a pending probe never displays zero remaining.
		result.tenths = (remaining-1)/100 + 1
	}
	return result
}

func drawProbe(f *render.Frame, x, y, width int, v probeDisplay) {
	if width <= 0 || y < 0 || y >= f.H {
		return
	}
	label := "NEXT PROBE"
	if width < 28 {
		label = "PROBE"
	}
	if v.state == probeUnknown {
		f.Text(x, y, width, label+" WAITING", render.Green)
		return
	}
	suffix := fmt.Sprintf("%d%%", v.percent)
	if v.state == probeWaiting {
		suffix += " WAITING"
	} else if v.tenths != 0 {
		formatted := fmt.Sprintf("%s | %d.%ds", suffix, v.tenths/10, v.tenths%10)
		if len(label)+len(formatted)+2 <= width {
			suffix = formatted
		}
	}
	inner := width - len(label) - len(suffix) - 4
	if inner < 1 {
		f.Text(x, y, width, label+" "+suffix, render.Green)
		return
	}
	filled := (inner*v.percent + 50) / 100
	bar := "[" + strings.Repeat("=", filled) + strings.Repeat(".", inner-filled) + "]"
	f.Text(x, y, width, label+" "+bar+" "+suffix, render.Green)
}

func (u *UI) SetRunState(run RunState) {
	u.Run = run
	u.petri.probe = probeSchedule{}
}
