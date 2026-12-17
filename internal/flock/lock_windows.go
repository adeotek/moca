//go:build windows

package flock

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx = kernel32.NewProc("LockFileEx")
	procUnlockFile = kernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x1
	lockfileExclusiveLock   = 0x2
	errorLockViolation      = syscall.Errno(33)
	fileShareDelete         = 0x4 // FILE_SHARE_DELETE
)

// openLockFile opens (creating if needed) a lock file shared for delete.
//
// os.OpenFile passes FILE_SHARE_READ|FILE_SHARE_WRITE only, so a held lock
// cannot be unlinked on Windows: os.Remove fails with a sharing violation.
// Callers remove a lock path while they still own it — that is how a journal
// retires its evidence without leaving an orphaned inode a peer could take —
// so the handle must permit deletion, exactly as the Unix builds do.
func openLockFile(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|fileShareDelete,
		nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// tryOpenLock opens path, reporting pending=true when path is in Windows'
// FILE_SHARE_DELETE delete-pending window (a lock holder unlinked the path
// while still holding the handle open, which makes CreateFile fail with
// ERROR_ACCESS_DENIED until the last handle closes).
func tryOpenLock(path string) (f *os.File, pending bool, err error) {
	f, err = openLockFile(path)
	if err == nil || !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return f, false, err
	}
	_, serr := os.Stat(path)
	if errors.Is(serr, syscall.ERROR_ACCESS_DENIED) {
		return nil, true, nil
	}
	if errors.Is(serr, os.ErrNotExist) {
		// The delete-pending entry may have finished unlinking between
		// CreateFile and Stat; retry once before treating it as permanent.
		f, err = openLockFile(path)
		if err == nil {
			return f, false, nil
		}
		if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			if _, serr2 := os.Stat(path); errors.Is(serr2, syscall.ERROR_ACCESS_DENIED) {
				return nil, true, nil
			}
		}
	}
	return nil, false, err
}

// ErrHeld reports that an exclusive lock is already held by another process
// (or another open handle): TryLock never waits for it.
var ErrHeld = errors.New("lock is held by another process")

// Lock takes an exclusive lock (LockFileEx), waiting until it is
// available or ctx is done (it polls with LOCKFILE_FAIL_IMMEDIATELY so the
// wait can be cancelled). The returned func releases it. The OS releases the
// lock when the handle closes, so a crashed moca never wedges the store.
func Lock(ctx context.Context, path string) (func(), error) {
	var f *os.File
	var ol syscall.Overlapped
	for wait := time.Millisecond; ; wait = min(wait*2, 50*time.Millisecond) {
		var pending bool
		var err error
		f, pending, err = tryOpenLock(path)
		if err != nil {
			return nil, err
		}
		if !pending {
			r, _, e := procLockFileEx.Call(f.Fd(), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
			if r != 0 {
				break
			}
			f.Close()
			if e != errorLockViolation {
				return nil, e
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	return func() {
		procUnlockFile.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
		f.Close()
	}, nil
}

// TryLock takes the same exclusive lock without waiting: it returns ErrHeld
// when another handle holds it. The returned func releases it.
func TryLock(path string) (func(), error) {
	f, pending, err := tryOpenLock(path)
	if pending {
		return nil, ErrHeld
	}
	if err != nil {
		return nil, err
	}
	var ol syscall.Overlapped
	r, _, e := procLockFileEx.Call(f.Fd(), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
	if r == 0 {
		f.Close()
		if e == errorLockViolation {
			return nil, ErrHeld
		}
		return nil, e
	}
	return func() {
		procUnlockFile.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
		f.Close()
	}, nil
}
