package app

import (
	"context"
	"errors"
	"fmt"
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
	Packet     *pretrain.Packet
	Lifecycle  *pretrain.RunState
}

var ErrInputClosed = errors.New("terminal input closed")

type Input struct {
	InputError func() error
	Follow     bool
	Keys       <-chan rune
	Events     <-chan Event
	Size       func() (Size, error)
	Out        io.Writer
	Warn       func(error)
}

func Run(ctx context.Context, in Input, ui *pretrain.UI) error {
	var frame render.Frame
	var drawer render.Renderer
	var last Size
	var displayed pretrain.ClockStatus
	size := func() (Size, error) {
		s, err := in.Size()
		s.W, s.H = render.LimitSize(s.W, s.H)
		return s, err
	}
	if in.Events != nil && ui.Source != "" {
		ui.SourceState = "READ"
		if in.Follow {
			ui.SourceState = "SYNC"
		}
	}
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
			sz, err := size()
			if err != nil {
				return err
			}
			if sz != last || frame.Cells == nil {
				frame.Resize(sz.W, sz.H)
				last = sz
			} else {
				clear(frame.Cells)
			}
			now := time.Now()
			ui.DrawAt(&frame, now)
			displayed = ui.ClockStatus(now, frame.W, frame.H)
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
				if ctx.Err() != nil {
					return nil
				}
				if in.InputError != nil {
					if err := in.InputError(); err != nil {
						return fmt.Errorf("%w: %w", ErrInputClosed, err)
					}
				}
				return ErrInputClosed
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
				if ui.Source != "" {
					ui.SourceState = "EOF"
					dirty = true
				}
				continue
			}
			if e.Err != nil {
				return e.Err
			}
			if e.Historical {
				restoring = true
			}
			now := time.Now()
			if e.Restored {
				restoring = false
				if ui.Source != "" {
					ui.SourceState = "FOLLOW"
				}
			}
			warning := e.Warning != nil
			if warning {
				ui.SourceErrors++
				if in.Warn != nil {
					in.Warn(e.Warning)
				}
			}
			if e.Data && !e.Historical && e.Lifecycle == nil {
				ui.LastSourceData = now
			}
			if e.Technical != nil {
				ui.ObserveTechnicalPacket(*e.Technical, e.Packet)
				dirty = ui.Tab == 2 || ui.Tab == 4
			}
			if e.Scope != nil {
				ui.ObserveScopePacket(*e.Scope, e.Packet)
				dirty = ui.Tab == 1 || ui.Tab == 4
			}
			if e.TextWall != nil {
				dirty = ui.ObserveTextWallPacket(*e.TextWall, e.Packet) && (ui.Tab == 3 || ui.Tab == 4)
			}
			if e.Petri != nil {
				dirty = ui.ObservePetriPacketAt(*e.Petri, e.Packet, e.Historical, now) && (ui.Tab == 0 || ui.Tab == 4)
			}
			if e.Overview != nil {
				ui.ObserveOverviewPacket(*e.Overview, e.Packet)
				dirty = ui.Tab == 4
			}
			if e.Lifecycle != nil {
				ui.SetRunState(*e.Lifecycle)
				dirty = true
			}
			dirty = e.Restored || !e.Historical && (dirty || warning && ui.Source != "" || ui.ClockStatus(now, last.W, last.H) != displayed)
		case <-animC:
			dt := time.Second / 30
			if ui.Tab == 0 {
				now := time.Now()
				dt = now.Sub(lastPetriTick)
				lastPetriTick = now
			}
			dirty = ui.Tick(dt)
		case <-resize.C:
			sz, err := size()
			if err != nil {
				return err
			}
			dirty = sz != last || !restoring && ui.ClockStatus(time.Now(), sz.W, sz.H) != displayed
		}
	}
}
