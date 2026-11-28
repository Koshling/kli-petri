package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

type envelopeV1 struct {
	Type       string
	Time, Step *int64
	Data       json.RawMessage
}

type wireEnvelope struct {
	Type      string          `json:"type"`
	Time      json.RawMessage `json:"t"`
	Step      json.RawMessage `json:"step"`
	Data      json.RawMessage `json:"data"`
	Version   json.RawMessage `json:"version"`
	RunID     json.RawMessage `json:"run_id"`
	StartedAt json.RawMessage `json:"started_at"`
	Mode      json.RawMessage `json:"mode"`
	Status    json.RawMessage `json:"status"`
}

func readEnvelopeField(raw json.RawMessage, dst any, name string) error {
	if raw == nil {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

var errIncompatibleProtocol = errors.New("incompatible telemetry protocol")

type journalDecoder struct {
	legacy, started, ended bool
	maxTime, maxStep       int64
	run                    pretrain.RunState
	fixedPrompt            pretrain.FixedPromptKey
}

func (d *journalDecoder) decode(line []byte) (Event, error) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return Event{}, fmt.Errorf("expected a JSON object")
	}
	var wire wireEnvelope
	if err := json.Unmarshal(line, &wire); err != nil {
		return Event{}, err
	}
	if d.started && wire.Type == "" {
		return Event{}, fmt.Errorf("v1 requires a nonempty type")
	}
	switch wire.Type {
	case "overview", "asciiloscope", "technical", "petri", "text_wall", "start", "resume", "end":
	default:
		return Event{}, nil
	}
	var version *int64
	if wire.Type == "start" {
		if err := readEnvelopeField(wire.Version, &version, "version"); err != nil {
			return Event{}, err
		}
		if version != nil && *version != 1 {
			return Event{}, fmt.Errorf("%w: version %d (supported: 1)", errIncompatibleProtocol, *version)
		}
	}
	legacyRecord := wire.Type != "start" && wire.Type != "resume" && wire.Type != "end" && wire.Data == nil && wire.Time == nil
	if !d.started && legacyRecord {
		e, err := decodeRecord(line)
		if err == nil {
			d.legacy = true
		}
		return e, err
	}
	if d.legacy {
		return Event{}, fmt.Errorf("legacy and v1 records cannot share a journal")
	}
	env := envelopeV1{Type: wire.Type, Data: wire.Data}
	if err := readEnvelopeField(wire.Time, &env.Time, "t"); err != nil {
		return Event{}, err
	}
	if env.Type != "start" {
		if err := readEnvelopeField(wire.Step, &env.Step, "step"); err != nil {
			return Event{}, err
		}
	}
	if env.Time == nil || *env.Time < 0 || env.Type != "start" && wire.Step != nil && (env.Step == nil || *env.Step < 0) {
		return Event{}, fmt.Errorf("%s requires nonnegative t and, if supplied, step", env.Type)
	}
	t := *env.Time
	switch env.Type {
	case "start":
		var id, started, mode string
		for _, field := range [...]struct {
			raw  json.RawMessage
			dst  *string
			name string
		}{
			{wire.RunID, &id, "run_id"}, {wire.StartedAt, &started, "started_at"}, {wire.Mode, &mode, "mode"},
		} {
			if err := readEnvelopeField(field.raw, field.dst, field.name); err != nil {
				return Event{}, err
			}
		}
		if d.started || version == nil || t != 0 || strings.TrimSpace(id) == "" || len(id) > 256 {
			return Event{}, fmt.Errorf("start requires version, run_id (up to 256 bytes), t=0 and one start per journal")
		}
		if mode != "pretrain" {
			return Event{}, fmt.Errorf("%w: unsupported mode %q", errIncompatibleProtocol, mode)
		}
		startedAt, err := time.Parse(time.RFC3339Nano, started)
		if err != nil {
			return Event{}, fmt.Errorf("start requires RFC3339 started_at in UTC")
		}
		if _, offset := startedAt.Zone(); offset != 0 {
			return Event{}, fmt.Errorf("started_at must be in UTC")
		}
		d.started = true
		d.run = pretrain.RunState{Kind: "start", RunID: id, Mode: mode, Version: *version, StartedAt: startedAt.UTC()}
		return Event{Data: true, Lifecycle: lifecycleCopy(d.run)}, nil
	case "resume", "end":
		if !d.started || env.Step == nil || t < d.maxTime || *env.Step < d.maxStep {
			return Event{}, fmt.Errorf("%s requires a started run and t/step at or beyond accepted maxima", env.Type)
		}
		var status string
		if env.Type == "end" {
			if err := readEnvelopeField(wire.Status, &status, "status"); err != nil {
				return Event{}, err
			}
		}
		if env.Type == "end" && (d.ended || status != "completed" && status != "stopped" && status != "failed") {
			return Event{}, fmt.Errorf("end requires an active run and status completed, stopped or failed")
		}
		d.maxTime, d.maxStep = t, *env.Step
		d.ended = env.Type == "end"
		d.run.Kind, d.run.Time, d.run.Step, d.run.Status = env.Type, t, env.Step, status
		return Event{Data: true, Lifecycle: lifecycleCopy(d.run)}, nil
	}
	if !d.started {
		return Event{}, fmt.Errorf("%s v1 record requires a preceding start", env.Type)
	}
	if d.ended && (t > d.run.Time || env.Step != nil && *env.Step > *d.run.Step) {
		return Event{}, fmt.Errorf("%s measured beyond end; resume required", env.Type)
	}
	e, err := decodeV1(env)
	if err != nil {
		return Event{}, err
	}
	if e.TextWall != nil {
		prompt, err := e.TextWall.FixedPrompt(d.fixedPrompt, e.Packet)
		if err != nil {
			return Event{}, err
		}
		d.fixedPrompt = prompt
	}
	d.maxTime = max(d.maxTime, t)
	if env.Step != nil {
		d.maxStep = max(d.maxStep, *env.Step)
	}
	return e, nil
}

func lifecycleCopy(v pretrain.RunState) *pretrain.RunState { return &v }

func decodeV1(env envelopeV1) (Event, error) {
	data := bytes.TrimSpace(env.Data)
	if len(data) == 0 || data[0] != '{' {
		return Event{}, fmt.Errorf("%s requires a data object", env.Type)
	}
	if (env.Type == "asciiloscope" || env.Type == "text_wall" || env.Type == "petri") && env.Step == nil {
		return Event{}, fmt.Errorf("%s requires step in the envelope", env.Type)
	}
	e := Event{Data: true}
	var sample any
	switch env.Type {
	case "technical":
		e.Technical = new(pretrain.TechnicalSample)
		sample = e.Technical
	case "asciiloscope":
		e.Scope = new(pretrain.ScopeSample)
		sample = e.Scope
	case "overview":
		e.Overview = new(pretrain.OverviewPassport)
		sample = e.Overview
	case "text_wall":
		e.TextWall = new(pretrain.TextWallSample)
		sample = e.TextWall
	case "petri":
		e.Petri = new(pretrain.PetriSample)
		sample = e.Petri
	}
	packet, err := pretrain.DecodePacket(data, sample, *env.Time)
	if err != nil {
		return Event{}, fmt.Errorf("%s data: %w", env.Type, err)
	}
	e.Packet = &packet
	switch {
	case e.Technical != nil:
		err = e.Technical.ValidatePacket()
	case e.Scope != nil:
		e.Scope.Step = env.Step
		err = e.Scope.ValidatePacket()
	case e.Overview != nil:
		err = e.Overview.ValidatePacket(packet)
	case e.TextWall != nil:
		e.TextWall.Step = env.Step
		err = e.TextWall.Validate()
	case e.Petri != nil:
		e.Petri.Step = env.Step
		err = e.Petri.Validate()
	}
	if err != nil {
		return Event{}, err
	}
	return e, nil
}

func journalEvent(dec *journalDecoder, line []byte, oversized bool, number int64) Event {
	var e Event
	var err error
	switch {
	case oversized:
		err = fmt.Errorf("record exceeds %d bytes", maxJournalLine)
	default:
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			return e
		}
		e, err = dec.decode(line)
	}
	if err != nil {
		err = fmt.Errorf("journal line %d: %w", number, err)
		if errors.Is(err, errIncompatibleProtocol) {
			e.Err = err
		} else {
			e.Warning = err
		}
	}
	return e
}
