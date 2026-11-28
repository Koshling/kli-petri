package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
	"unsafe"
)

type windowSize struct{ Rows, Cols, X, Y uint16 }

func ioctl(fd uintptr, request uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func Open() (*Session, error) {
	var old syscall.Termios
	if err := ioctl(os.Stdin.Fd(), syscall.TCGETS, unsafe.Pointer(&old)); err != nil {
		return nil, fmt.Errorf("interactive Linux terminal required: %w", err)
	}
	var ws windowSize
	if err := ioctl(os.Stdout.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return nil, err
	}
	input, err := os.OpenFile("/dev/tty", os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	fd := input.Fd()
	if err := syscall.SetNonblock(int(fd), true); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	if err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&old)); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	restoreMode := func() error {
		if err := ioctl(fd, syscall.TCSETS, unsafe.Pointer(&old)); err != nil {
			return fmt.Errorf("restore Linux terminal input mode: %w", err)
		}
		return nil
	}
	mode := old
	mode.Lflag &^= syscall.ECHO | syscall.ICANON
	mode.Cc[syscall.VMIN], mode.Cc[syscall.VTIME] = 1, 0
	if err := ioctl(fd, syscall.TCSETS, unsafe.Pointer(&mode)); err != nil {
		return nil, errors.Join(err, restoreMode(), input.Close())
	}
	if err := writeTerminal(os.Stdout, "\x1b[?1049h\x1b[?25l"); err != nil {
		return nil, errors.Join(err, restoreTerminal(os.Stdout, restoreMode), input.Close())
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	keys := make(chan rune)
	var inputErr error
	go func() {
		defer close(finished)
		defer close(keys)
		var b [1]byte
		for {
			select {
			case <-done:
				return
			default:
			}
			// Use the nonblocking descriptor directly. os.File.Read may wait
			// in the runtime poller while Close is waiting for this worker.
			n, err := syscall.Read(int(fd), b[:])
			switch {
			case n == 1:
				select {
				case keys <- rune(b[0]):
				case <-done:
					return
				}
			case errors.Is(err, syscall.EINTR):
				continue
			case errors.Is(err, syscall.EAGAIN):
				time.Sleep(20 * time.Millisecond)
			case err != nil:
				inputErr = fmt.Errorf("read Linux terminal: %w", err)
				return
			default:
				inputErr = io.EOF
				return
			}
		}
	}()
	return &Session{Keys: keys, inputError: func() error { return inputErr }, size: func() (int, int, error) {
		var w windowSize
		if err := ioctl(os.Stdout.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&w)); err != nil {
			return 0, 0, err
		}
		return int(w.Cols), int(w.Rows), nil
	}, close: func() error {
		close(done)
		<-finished
		return errors.Join(restoreTerminal(os.Stdout, restoreMode), input.Close())
	}}, nil
}
