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

// lockOffset is the 64-bit byte offset the writer lock sits at: 1<<62, far past
// any byte a transcript will ever hold. Windows byte-range locks are MANDATORY,
// unlike the advisory flock this mirrors, so a lock at offset 0 makes every read
// of the file fail with ERROR_LOCK_VIOLATION - including the journal's header
// read and session.Open's own ReadFile on resume. That surfaced as a refused
// write on a session nobody else had open. A byte beyond EOF excludes other
// writers exactly the same and blocks no data.
var lockOffset = [2]uint32{0, 1 << 30} // low, high: 1<<62

// lockFile takes a non-blocking exclusive lock on f. The kernel drops it when
// the handle closes or the process dies, so a crashed moca never leaves a
// stale lock behind.
func lockFile(f *os.File) error {
	ol := syscall.Overlapped{Offset: lockOffset[0], OffsetHigh: lockOffset[1]}
	r, _, e := procLockFileEx.Call(f.Fd(), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
	if r != 0 {
		return nil
	}
	if errors.Is(e, errorLockViolation) {
		return ErrInUse
	}
	return e
}
