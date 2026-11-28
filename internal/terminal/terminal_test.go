package terminal

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type restoreWriter struct {
	bytes.Buffer
	calls  int
	broken error
}

func (w *restoreWriter) WriteString(s string) (int, error) {
	w.calls++
	if w.calls == 1 {
		return 0, w.broken
	}
	return w.Buffer.WriteString(s)
}

func TestTerminalRestoreAttemptsAllStepsAndJoinsErrors(t *testing.T) {
	screen := errors.New("screen failed")
	mode := errors.New("input mode failed")
	out := &restoreWriter{broken: screen}
	var calls int
	err := restoreTerminal(out, func() error { calls++; return mode }, func() error { calls++; return nil })
	if !errors.Is(err, screen) || !errors.Is(err, mode) || calls != 2 || out.calls != 2 || !strings.Contains(out.String(), "\x1b[?25h") {
		t.Fatalf("incomplete recovery: error=%v writes=%d modes=%d", err, out.calls, calls)
	}
}

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 1, nil }

func TestTerminalShortWriteIsReported(t *testing.T) {
	if err := writeTerminal(shortWriter{}, "begin"); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write: %v", err)
	}
}
