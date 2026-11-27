package terminal

import (
	"errors"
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
		return nil, errors.New("interactive Linux terminal required: " + err.Error())
	}
	var ws windowSize
	if err := ioctl(os.Stdout.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return nil, err
	}
	input, err := os.OpenFile("/dev/tty", os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	mode := old
	mode.Lflag &^= syscall.ECHO | syscall.ICANON
	mode.Cc[syscall.VMIN], mode.Cc[syscall.VTIME] = 1, 0
	if err := ioctl(os.Stdin.Fd(), syscall.TCSETS, unsafe.Pointer(&mode)); err != nil {
		input.Close()
		return nil, err
	}
	if _, err := os.Stdout.WriteString("\x1b[?1049h\x1b[?25l"); err != nil {
		ioctl(os.Stdin.Fd(), syscall.TCSETS, unsafe.Pointer(&old))
		input.Close()
		return nil, err
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	keys := make(chan rune)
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
			n, err := input.Read(b[:])
			if n == 1 {
				select {
				case keys <- rune(b[0]):
				case <-done:
					return
				}
				continue
			}
			if err != nil && !errors.Is(err, syscall.EAGAIN) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	return &Session{Keys: keys, size: func() (int, int, error) {
		var w windowSize
		if err := ioctl(os.Stdout.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&w)); err != nil {
			return 0, 0, err
		}
		return int(w.Cols), int(w.Rows), nil
	}, close: func() error {
		close(done)
		<-finished
		input.Close()
		_, err := os.Stdout.WriteString("\x1b[0m\x1b[?25h\x1b[?1049l")
		if e := ioctl(os.Stdin.Fd(), syscall.TCSETS, unsafe.Pointer(&old)); err == nil {
			err = e
		}
		return err
	}}, nil
}
