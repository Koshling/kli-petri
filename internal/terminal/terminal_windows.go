package terminal

import (
	"errors"
	"os"
	"sync"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var getMode = kernel.NewProc("GetConsoleMode")
var setMode = kernel.NewProc("SetConsoleMode")
var getInfo = kernel.NewProc("GetConsoleScreenBufferInfo")
var waitInput = kernel.NewProc("WaitForSingleObject")
var readInput = kernel.NewProc("ReadConsoleInputW")

type coord struct{ X, Y int16 }
type rect struct{ Left, Top, Right, Bottom int16 }
type screenInfo struct {
	Size       coord
	Cursor     coord
	Attributes uint16
	Window     rect
	Maximum    coord
}
type inputRecord struct {
	Type uint16
	Pad  uint16
	Data [16]byte
}

func callOK(p *syscall.LazyProc, args ...uintptr) error {
	r, _, e := p.Call(args...)
	if r != 0 {
		return nil
	}
	if e != syscall.Errno(0) {
		return e
	}
	return errors.New("console API call failed")
}

func Open() (*Session, error) {
	in, out := os.Stdin.Fd(), os.Stdout.Fd()
	var im, om uint32
	if err := callOK(getMode, in, uintptr(unsafe.Pointer(&im))); err != nil {
		return nil, errors.New("interactive Windows console required: " + err.Error())
	}
	if err := callOK(getMode, out, uintptr(unsafe.Pointer(&om))); err != nil {
		return nil, errors.New("interactive Windows console required: " + err.Error())
	}
	if err := callOK(setMode, out, uintptr(om|4)); err != nil {
		return nil, err
	}
	if err := callOK(setMode, in, uintptr(im&^(2|4))); err != nil {
		callOK(setMode, out, uintptr(om))
		return nil, err
	}
	if _, err := os.Stdout.WriteString("\x1b[?1049h\x1b[?25l"); err != nil {
		callOK(setMode, in, uintptr(im))
		callOK(setMode, out, uintptr(om))
		return nil, err
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	keys := make(chan rune)
	go func() {
		defer close(finished)
		defer close(keys)
		for {
			select {
			case <-done:
				return
			default:
			}
			r, _, _ := waitInput.Call(in, 100)
			if r != 0 {
				continue
			}
			var rec inputRecord
			var count uint32
			if callOK(readInput, in, uintptr(unsafe.Pointer(&rec)), 1, uintptr(unsafe.Pointer(&count))) != nil {
				return
			}
			if rec.Type != 1 || *(*uint32)(unsafe.Pointer(&rec.Data[0])) == 0 {
				continue
			}
			key := rune(*(*uint16)(unsafe.Pointer(&rec.Data[10])))
			if key != 0 {
				select {
				case keys <- key:
				case <-done:
					return
				}
			}
		}
	}()
	var once sync.Once
	return &Session{Keys: keys, size: func() (int, int, error) {
		var info screenInfo
		if err := callOK(getInfo, out, uintptr(unsafe.Pointer(&info))); err != nil {
			return 0, 0, err
		}
		return int(info.Window.Right - info.Window.Left + 1), int(info.Window.Bottom - info.Window.Top + 1), nil
	}, close: func() error {
		once.Do(func() { close(done); <-finished })
		_, err := os.Stdout.WriteString("\x1b[0m\x1b[?25h\x1b[?1049l")
		callOK(setMode, in, uintptr(im))
		callOK(setMode, out, uintptr(om))
		return err
	}}, nil
}
