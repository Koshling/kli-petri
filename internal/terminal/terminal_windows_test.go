package terminal

import (
	"errors"
	"syscall"
	"testing"
)

func TestConsoleWaitResults(t *testing.T) {
	if ready, err := consoleReady(0, syscall.Errno(0)); !ready || err != nil {
		t.Fatalf("ready=%v: %v", ready, err)
	}
	if ready, err := consoleReady(258, syscall.Errno(6)); ready || err != nil {
		t.Fatalf("timeout=%v: %v", ready, err)
	}
	if ready, err := consoleReady(0xffffffff, syscall.Errno(6)); ready || !errors.Is(err, syscall.Errno(6)) {
		t.Fatalf("WAIT_FAILED lost system error: ready=%v err=%v", ready, err)
	}
	for _, result := range []uintptr{0xffffffff, 128} {
		if ready, err := consoleReady(result, nil); ready || err == nil {
			t.Fatalf("unusable wait result: %v %v", ready, err)
		}
	}
}
