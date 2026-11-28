package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

// ReadSource decodes provisional screen records from JSON or JSONL.
func ReadSource(ctx context.Context, path string, events chan<- Event) {
	ReadSourcePaced(ctx, path, events, 0)
}

// ReadSourcePaced optionally spaces out consecutive JSONL records for review.
func ReadSourcePaced(ctx context.Context, path string, events chan<- Event, interval time.Duration) {
	defer close(events)
	f, err := os.Open(path)
	if err != nil {
		send(ctx, events, Event{Err: err})
		return
	}
	defer f.Close()
	if strings.EqualFold(filepath.Ext(path), ".jsonl") {
		s := bufio.NewScanner(f)
		s.Buffer(make([]byte, 64*1024), 1024*1024)
		sent := false
		for line := 1; s.Scan(); line++ {
			b := bytes.TrimSpace(s.Bytes())
			if len(b) == 0 {
				continue
			}
			if !validObject(b) {
				send(ctx, events, Event{Err: fmt.Errorf("invalid JSON object at line %d", line)})
				return
			}
			e, err := decodeRecord(b)
			if err != nil {
				send(ctx, events, Event{Err: fmt.Errorf("line %d: %w", line, err)})
				return
			}
			if sent && interval > 0 {
				timer := time.NewTimer(interval)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			if !send(ctx, events, e) {
				return
			}
			sent = true
		}
		if err := s.Err(); err != nil {
			send(ctx, events, Event{Err: err})
		}
		return
	}
	dec := json.NewDecoder(io.LimitReader(f, 1024*1024+1))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		send(ctx, events, Event{Err: err})
		return
	}
	if !validObject(raw) {
		send(ctx, events, Event{Err: fmt.Errorf("expected JSON object")})
		return
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		send(ctx, events, Event{Err: fmt.Errorf("expected one JSON object")})
		return
	}
	e, err := decodeRecord(raw)
	if err != nil {
		send(ctx, events, Event{Err: err})
		return
	}
	send(ctx, events, e)
}

func decodeRecord(b []byte) (Event, error) {
	var envelope struct {
		Type      string          `json:"type"`
		Technical json.RawMessage `json:"technical"`
		Scope     json.RawMessage `json:"asciiloscope"`
		TextWall  json.RawMessage `json:"text_wall"`
		Petri     json.RawMessage `json:"petri"`
		Overview  json.RawMessage `json:"overview"`
	}
	if err := json.Unmarshal(b, &envelope); err != nil {
		return Event{}, err
	}
	e := Event{Data: true}
	if envelope.Type == "overview" {
		var passport pretrain.OverviewPassport
		if err := json.Unmarshal(envelope.Overview, &passport); err != nil {
			return Event{}, fmt.Errorf("overview record: %w", err)
		}
		if err := passport.Validate(); err != nil {
			return Event{}, err
		}
		e.Overview = &passport
		return e, nil
	}
	if envelope.Type == "petri" {
		var sample pretrain.PetriSample
		if err := json.Unmarshal(envelope.Petri, &sample); err != nil {
			return Event{}, fmt.Errorf("petri record: %w", err)
		}
		if err := sample.Validate(); err != nil {
			return Event{}, err
		}
		e.Petri = &sample
		return e, nil
	}
	if envelope.Type == "text_wall" {
		var sample pretrain.TextWallSample
		if err := json.Unmarshal(envelope.TextWall, &sample); err != nil {
			return Event{}, fmt.Errorf("text_wall record: %w", err)
		}
		if err := sample.Validate(); err != nil {
			return Event{}, err
		}
		e.TextWall = &sample
		return e, nil
	}
	if envelope.Type == "asciiloscope" {
		var sample pretrain.ScopeSample
		if err := json.Unmarshal(envelope.Scope, &sample); err != nil {
			return Event{}, fmt.Errorf("asciiloscope record: %w", err)
		}
		if sample.Step == nil || *sample.Step < 0 {
			return Event{}, fmt.Errorf("asciiloscope record requires a nonnegative step")
		}
		e.Scope = &sample
		return e, nil
	}
	if envelope.Type != "technical" {
		return e, nil
	}
	if payload := bytes.TrimSpace(envelope.Technical); len(payload) == 0 || payload[0] != '{' {
		return Event{}, fmt.Errorf("technical record requires a technical object")
	}
	var sample pretrain.TechnicalSample
	if err := json.Unmarshal(envelope.Technical, &sample); err != nil {
		return Event{}, err
	}
	if err := sample.Validate(); err != nil {
		return Event{}, err
	}
	e.Technical = &sample
	return e, nil
}

func validObject(b []byte) bool {
	b = bytes.TrimSpace(b)
	return len(b) > 0 && b[0] == '{' && json.Valid(b)
}

func send(ctx context.Context, ch chan<- Event, e Event) bool {
	select {
	case ch <- e:
		return true
	case <-ctx.Done():
		return false
	}
}
