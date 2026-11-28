package terminal

import (
	"errors"
	"fmt"
	"os"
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

func consoleReady(result uintptr, callErr error) (bool, error) {
	switch uint32(result) {
	case 0:
		return true, nil // WAIT_OBJECT_0
	case 258:
		return false, nil // WAIT_TIMEOUT
	case 0xffffffff: // WAIT_FAILED
		if callErr == nil || callErr == syscall.Errno(0) {
			callErr = errors.New("no system error reported")
		}
		return false, fmt.Errorf("WaitForSingleObject: %w", callErr)
	default:
		return false, fmt.Errorf("WaitForSingleObject: unexpected result %#x", result)
	}
}

func Open() (*Session, error) {
	in, out := os.Stdin.Fd(), os.Stdout.Fd()
	var im, om uint32
	if err := callOK(getMode, in, uintptr(unsafe.Pointer(&im))); err != nil {
		return nil, fmt.Errorf("interactive Windows console required: %w", err)
	}
	if err := callOK(getMode, out, uintptr(unsafe.Pointer(&om))); err != nil {
		return nil, fmt.Errorf("interactive Windows console required: %w", err)
	}
	restoreInput := func() error {
		if err := callOK(setMode, in, uintptr(im)); err != nil {
			return fmt.Errorf("restore Windows console input mode: %w", err)
		}
		return nil
	}
	restoreOutput := func() error {
		if err := callOK(setMode, out, uintptr(om)); err != nil {
			return fmt.Errorf("restore Windows console output mode: %w", err)
		}
		return nil
	}
	if err := callOK(setMode, out, uintptr(om|4)); err != nil {
		return nil, errors.Join(fmt.Errorf("set Windows console output mode: %w", err), restoreOutput())
	}
	if err := callOK(setMode, in, uintptr(im&^(2|4))); err != nil {
		return nil, errors.Join(fmt.Errorf("set Windows console input mode: %w", err), restoreInput(), restoreOutput())
	}
	if err := writeTerminal(os.Stdout, "\x1b[?1049h\x1b[?25l"); err != nil {
		return nil, errors.Join(err, restoreTerminal(os.Stdout, restoreInput, restoreOutput))
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	keys := make(chan rune)
	var inputErr error
	go func() {
		defer close(finished)
		defer close(keys)
		for {
			select {
			case <-done:
				return
			default:
			}
			r, _, callErr := waitInput.Call(in, 100)
			ready, err := consoleReady(r, callErr)
			if err != nil {
				inputErr = err
				return
			}
			if !ready {
				continue
			}
			var rec inputRecord
			var count uint32
			if err := callOK(readInput, in, uintptr(unsafe.Pointer(&rec)), 1, uintptr(unsafe.Pointer(&count))); err != nil {
				inputErr = fmt.Errorf("ReadConsoleInputW: %w", err)
				return
			}
			if count == 0 || rec.Type != 1 || *(*uint32)(unsafe.Pointer(&rec.Data[0])) == 0 {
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
	return &Session{Keys: keys, inputError: func() error { return inputErr }, size: func() (int, int, error) {
		var info screenInfo
		if err := callOK(getInfo, out, uintptr(unsafe.Pointer(&info))); err != nil {
			return 0, 0, err
		}
		return int(info.Window.Right) - int(info.Window.Left) + 1, int(info.Window.Bottom) - int(info.Window.Top) + 1, nil
	}, close: func() error {
		close(done)
		<-finished
		return restoreTerminal(os.Stdout, restoreInput, restoreOutput)
	}}, nil
}
