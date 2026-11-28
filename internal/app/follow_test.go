package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFollowPartialAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.jsonl")
	appendJournal(t, path, "{\"type\":\"technical\",\"technical\":{\"power_w\":10}}\r\n{\"type\":\"technical\",")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan Event)
	go FollowSource(ctx, path, events)
	if e := nextJournalEvent(t, ctx, events); e.Technical == nil || !e.Historical {
		t.Fatalf("expected restored history: %+v", e)
	}
	if e := nextJournalEvent(t, ctx, events); !e.Restored {
		t.Fatalf("expected history boundary: %+v", e)
	}
	select {
	case e := <-events:
		t.Fatalf("partial line was emitted: %+v", e)
	case <-time.After(2 * followInterval):
	}
	appendJournal(t, path, "\"technical\":{\"power_w\":20}}")
	select {
	case e := <-events:
		t.Fatalf("line without newline was emitted: %+v", e)
	case <-time.After(2 * followInterval):
	}
	appendJournal(t, path, "\n{broken}\n{\"type\":\"technical\",\"technical\":{\"power_w\":30}}\n")
	if e := nextJournalEvent(t, ctx, events); e.Technical == nil || e.Historical || *e.Technical.PowerW != 20 {
		t.Fatalf("expected completed line: %+v", e)
	}
	if e := nextJournalEvent(t, ctx, events); e.Warning == nil || e.Err != nil {
		t.Fatalf("expected recoverable warning: %+v", e)
	}
	if e := nextJournalEvent(t, ctx, events); e.Technical == nil || *e.Technical.PowerW != 30 {
		t.Fatalf("expected next record: %+v", e)
	}
	for power := 31; power <= 34; power++ {
		appendJournal(t, path, fmt.Sprintf("{\"type\":\"technical\",\"technical\":{\"power_w\":%d}}\n", power))
		if e := nextJournalEvent(t, ctx, events); e.Technical == nil || *e.Technical.PowerW != float64(power) {
			t.Fatalf("continued append: %+v", e)
		}
	}
	cancel()
	for range events {
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	reopened := make(chan Event)
	go FollowSource(ctx2, path, reopened)
	var powers []float64
	for {
		e := nextJournalEvent(t, ctx2, reopened)
		if e.Restored {
			break
		}
		if e.Err != nil || !e.Historical {
			t.Fatalf("unexpected replay event %+v", e)
		}
		if e.Technical != nil {
			powers = append(powers, *e.Technical.PowerW)
		}
	}
	if fmt.Sprint(powers) != "[10 20 30 31 32 33 34]" {
		t.Fatalf("reopened history: %v", powers)
	}
}

func TestFollowLargeJournalAndOversizedRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.jsonl")
	const records = 30000
	block := strings.Repeat("{\"type\":\"technical\",\"technical\":{\"power_w\":123}}\n", 1000)
	for i := 0; i < records/1000; i++ {
		appendJournal(t, path, block)
	}
	chunk := strings.Repeat("x", 64*1024)
	for range 192 {
		appendJournal(t, path, chunk)
	} // 12 MiB on disk, with a 64 KiB generator.
	appendJournal(t, path, "\n{\"type\":\"technical\",\"technical\":{\"power_w\":124}}\n")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	events := make(chan Event)
	go FollowSource(ctx, path, events)
	got, warnings := 0, 0
	for {
		e := nextJournalEvent(t, ctx, events)
		if e.Restored {
			break
		}
		if e.Err != nil {
			t.Fatal(e.Err)
		}
		if e.Data {
			got++
		}
		if e.Warning != nil {
			warnings++
		}
	}
	if got != records+1 || warnings != 1 {
		t.Fatalf("records=%d warnings=%d", got, warnings)
	}
}

func appendJournal(t *testing.T, path, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString(data)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if writeErr != nil {
		t.Fatal(writeErr)
	}
}

func nextJournalEvent(t *testing.T, ctx context.Context, events <-chan Event) Event {
	t.Helper()
	select {
	case e, ok := <-events:
		if !ok {
			t.Fatal("reader closed unexpectedly")
		}
		return e
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return Event{}
}
