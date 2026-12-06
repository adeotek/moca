//go:build unix

package codemode

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO in the workspace must not stall a program: the nonblocking open turns
// the wait into a descriptor check, and the descriptor says `not_regular`.
func TestLocalReadRefusesAFIFOWithoutBlocking(t *testing.T) {
	loc, dir := newLocal(t)
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	type answer struct {
		cerr *CallError
	}
	done := make(chan answer, 1)
	go func() {
		_, cerr := call(t, loc, "read", `{"path":"pipe"}`)
		done <- answer{cerr}
	}()
	select {
	case got := <-done:
		if got.cerr == nil || got.cerr.Class != "not_regular" {
			t.Fatalf("a FIFO = %v, want not_regular", got.cerr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("reading a FIFO blocked inside the host call")
	}
}
