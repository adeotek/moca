package flock

// The lock is released and re-acquirable once the holder lets go.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestLockWaitsThenAcquires(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := Lock(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() {
		u, err := Lock(context.Background(), p)
		if err == nil {
			u()
		}
		got <- err
	}()
	time.Sleep(60 * time.Millisecond)
	select {
	case <-got:
		t.Fatal("second locker must wait while the lock is held")
	default:
	}
	unlock()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second locker never acquired the released lock")
	}
}

// A cancelled waiter returns the context's error instead of blocking.
func TestLockHonoursContext(t *testing.T) {
	p := filepath.Join(t.TempDir(), "y.lock")
	unlock, err := Lock(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, err := Lock(ctx, p); err == nil {
		t.Fatal("a cancelled wait must fail")
	}
}

// L-18: on Windows, while a lock holder has unlinked the lock file
// (FILE_SHARE_DELETE delete-pending window) before closing its handle, TryLock
// must report ErrHeld and Lock must retry until the holder releases instead of
// failing with ERROR_ACCESS_DENIED.
func TestDeletePendingWindow(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows FILE_SHARE_DELETE delete-pending window")
	}
	p := filepath.Join(t.TempDir(), "dp.lock")
	unlock, err := TryLock(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		unlock()
		t.Fatal(err)
	}
	if _, err := TryLock(p); !errors.Is(err, ErrHeld) {
		unlock()
		t.Fatalf("TryLock during delete-pending = %v, want ErrHeld", err)
	}
	done := make(chan error, 1)
	go func() {
		u, err := Lock(context.Background(), p)
		if err == nil {
			u()
		}
		done <- err
	}()
	time.Sleep(40 * time.Millisecond)
	unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Lock across delete-pending window failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Lock never recovered after delete-pending handle closed")
	}
}
