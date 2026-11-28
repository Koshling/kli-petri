package app

import (
	"context"
	"io"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

type Size struct{ W, H int }
type Event struct {
	Data       bool
	Historical bool
	Restored   bool
	Warning    error
	Err        error
	Technical  *pretrain.TechnicalSample
	Scope      *pretrain.ScopeSample
	TextWall   *pretrain.TextWallSample
	Petri      *pretrain.PetriSample
	Overview   *pretrain.OverviewPassport
}

type Input struct {
	Keys   <-chan rune
	Events <-chan Event
	Size   func() (Size, error)
	Out    io.Writer
	Warn   func(error)
}

func Run(ctx context.Context, in Input, ui *pretrain.UI) error {
	var frame render.Frame
	var drawer render.Renderer
	var last Size
	resize := time.NewTicker(250 * time.Millisecond)
	defer resize.Stop()
	var anim *time.Ticker
	var animC <-chan time.Time
	var lastPetriTick time.Time
	defer func() {
		if anim != nil {
			anim.Stop()
		}
	}()
	dirty := true
	restoring := false
	for {
		if dirty {
			sz, err := in.Size()
			if err != nil {
				return err
			}
			if sz != last || frame.Cells == nil {
				frame.Resize(sz.W, sz.H)
				last = sz
			} else {
				clear(frame.Cells)
			}
			ui.Draw(&frame)
			if err := drawer.Draw(in.Out, &frame); err != nil {
				return err
			}
			dirty = false
		}
		active := !restoring && ui.Animating()
		if active && anim == nil {
			anim = time.NewTicker(time.Second / 30)
			animC = anim.C
			lastPetriTick = time.Now()
		}
		if !active && anim != nil {
			anim.Stop()
			anim = nil
			animC = nil
		}
		select {
		case <-ctx.Done():
			return nil
		case key, ok := <-in.Keys:
			if !ok {
				in.Keys = nil
				continue
			}
			if key == 'q' || key == 'Q' || key == 3 {
				return nil
			}
			oldTab := ui.Tab
			dirty = ui.Key(key)
			if ui.Tab == 0 && oldTab != ui.Tab {
				lastPetriTick = time.Now()
			}
		case e, ok := <-in.Events:
			if !ok {
				in.Events = nil
				continue
			}
			if e.Err != nil {
				return e.Err
			}
			if e.Historical {
				restoring = true
			}
			if e.Restored {
				restoring = false
			}
			if e.Warning != nil && in.Warn != nil {
				in.Warn(e.Warning)
			}
			if e.Technical != nil {
				ui.Observe(*e.Technical)
				dirty = ui.Tab == 2 || ui.Tab == 4
			}
			if e.Scope != nil {
				ui.ObserveScope(*e.Scope)
				dirty = ui.Tab == 1 || ui.Tab == 4
			}
			if e.TextWall != nil {
				dirty = ui.ObserveTextWall(*e.TextWall) && (ui.Tab == 3 || ui.Tab == 4)
			}
			if e.Petri != nil {
				if e.Historical {
					ui.RestorePetri(*e.Petri)
				} else {
					ui.ObservePetri(*e.Petri)
				}
				dirty = ui.Tab == 0 || ui.Tab == 4
			}
			if e.Overview != nil {
				ui.ObserveOverview(*e.Overview)
				dirty = ui.Tab == 4
			}
			dirty = e.Restored || (dirty && !e.Historical)
		case <-animC:
			dt := time.Second / 30
			if ui.Tab == 0 {
				now := time.Now()
				dt = now.Sub(lastPetriTick)
				lastPetriTick = now
			}
			dirty = ui.Tick(dt)
		case <-resize.C:
			sz, err := in.Size()
			if err != nil {
				return err
			}
			dirty = sz != last
		}
	}
}
