//go:build windows

package session

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// A real single-writer lock on Windows (P2b-2): LockFileEx with
// LOCKFILE_FAIL_IMMEDIATELY is an exclusive, non-blocking, cross-process lock
// that the kernel drops when the handle closes or the process dies. Before
// this file the whole platform was a no-op (lock_other.go), so two moca
// processes could interleave one transcript and a resume could "repair" a live
// run's in-flight calls. The journal's own ownership is verified at runtime
// (session/journal.go), so a cross-build is never taken as proof.
var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx = kernel32.NewProc("LockFileEx")
)

const (
	lockfileFailImmediately = 0x1
	lockfileExclusiveLock   = 0x2
	errorLockViolation      = syscall.Errno(33)
)

// lockSupported reports whether this platform enforces the single-writer rule.
const lockSupported = true

// lockRemoveNeedsClose is true: Windows refuses to unlink an open file, so
// Delete closes the descriptor (releasing the lock) before removing it.
const lockRemoveNeedsClose = true

// lockFile takes a non-blocking exclusive lock on f. The kernel drops it when
// the handle closes or the process dies, so a crashed moca never leaves a
// stale lock behind.
func lockFile(f *os.File) error {
	var ol syscall.Overlapped
	r, _, e := procLockFileEx.Call(f.Fd(), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
	if r != 0 {
		return nil
	}
	if errors.Is(e, errorLockViolation) {
		return ErrInUse
	}
	return e
}
