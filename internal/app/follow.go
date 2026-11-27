package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

const (
	maxJournalLine = 1024 * 1024
	followInterval = 100 * time.Millisecond
)

// FollowSource rebuilds state from the journal, then follows the open descriptor.
func FollowSource(ctx context.Context, path string, events chan<- Event) {
	defer close(events)
	if err := followSource(ctx, path, events); err != nil {
		send(ctx, events, Event{Err: err})
	}
}

func followSource(ctx context.Context, path string, events chan<- Event) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("follow requires a regular JSONL file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	initial, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, initial) {
		return fmt.Errorf("journal changed while opening")
	}

	reader := bufio.NewReaderSize(f, 64*1024)
	var line []byte
	var offset, lineNo int64
	oversized, restoring := false, true
	recovered := func() bool {
		if !restoring {
			return true
		}
		restoring = false
		return send(ctx, events, Event{Restored: true})
	}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for ctx.Err() == nil {
		part, err := reader.ReadSlice('\n')
		offset += int64(len(part))
		part = bytes.TrimSuffix(part, []byte{'\n'})
		if !oversized {
			if len(part) > maxJournalLine-len(line) {
				oversized = true
			} else {
				line = append(line, part...)
			}
		}
		switch {
		case err == nil:
			lineNo++
			if offset > initial.Size() && !recovered() {
				return nil
			}
			var event Event
			var decodeErr error
			switch {
			case oversized:
				decodeErr = fmt.Errorf("record exceeds %d bytes", maxJournalLine)
			default:
				record := bytes.TrimSpace(line)
				if len(record) != 0 {
					if !validObject(record) {
						decodeErr = fmt.Errorf("expected a JSON object")
					} else {
						event, decodeErr = decodeRecord(record)
					}
				}
			}
			if decodeErr != nil {
				event.Warning = fmt.Errorf("journal line %d: %w", lineNo, decodeErr)
			}
			if event.Data || event.Warning != nil {
				event.Historical = restoring
				if !send(ctx, events, event) {
					return nil
				}
			}
			line, oversized = line[:0], false
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			if !recovered() {
				return nil
			}
			timer.Reset(followInterval)
			select {
			case <-ctx.Done():
				return nil
			case <-timer.C:
			}
			current, err := os.Stat(path)
			if err != nil {
				return err
			}
			if !os.SameFile(initial, current) || current.Size() < offset {
				return fmt.Errorf("append-only journal was replaced or truncated")
			}
		default:
			return err
		}
	}
	return nil
}
