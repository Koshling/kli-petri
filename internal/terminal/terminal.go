package terminal

import (
	"errors"
	"fmt"
	"io"
)

type Session struct {
	Keys       <-chan rune
	inputError func() error
	close      func() error
	size       func() (int, int, error)
}

func (s *Session) Size() (int, int, error) { return s.size() }

// InputError may be called after Keys is closed by the input worker.
func (s *Session) InputError() error {
	if s.inputError == nil {
		return nil
	}
	return s.inputError()
}

func (s *Session) Close() error {
	if s.close == nil {
		return nil
	}
	f := s.close
	s.close = nil
	return f()
}

func writeTerminal(out io.Writer, sequence string) error {
	n, err := io.WriteString(out, sequence)
	if err == nil && n != len(sequence) {
		return io.ErrShortWrite
	}
	return err
}

func restoreTerminal(out io.Writer, restoreModes ...func() error) error {
	var err error
	for _, step := range [...]struct{ name, sequence string }{
		{"screen", "\x1b[0m\x1b[?1049l"}, {"cursor", "\x1b[?25h"},
	} {
		if e := writeTerminal(out, step.sequence); e != nil {
			err = errors.Join(err, fmt.Errorf("restore terminal %s: %w", step.name, e))
		}
	}
	for _, restore := range restoreModes {
		err = errors.Join(err, restore())
	}
	return err
}
