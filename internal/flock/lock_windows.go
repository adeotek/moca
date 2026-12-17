//go:build windows

package flock

import (
	"context"
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx = kernel32.NewProc("LockFileEx")
	procUnlockFile = kernel32.NewProc("UnlockFileEx")

	ntdll                                   = syscall.NewLazyDLL("ntdll.dll")
	procRtlDosPathNameToNtPathNameUWithStat = ntdll.NewProc("RtlDosPathNameToNtPathName_U_WithStatus")
	procRtlFreeUnicodeString                = ntdll.NewProc("RtlFreeUnicodeString")
	procNtQueryAttributesFile               = ntdll.NewProc("NtQueryAttributesFile")
)

const (
	lockfileFailImmediately = 0x1
	lockfileExclusiveLock   = 0x2
	errorLockViolation      = syscall.Errno(33)
	fileShareDelete         = 0x4 // FILE_SHARE_DELETE

	objCaseInsensitive       = 0x00000040
	statusSuccess            = 0x00000000
	statusObjectNameNotFound = 0xC0000034
	statusDeletePending      = 0xC0000056
)

type ntUnicodeString struct {
	length        uint16
	maximumLength uint16
	buffer        *uint16
}

type ntObjectAttributes struct {
	length                   uint32
	rootDirectory            syscall.Handle
	objectName               *ntUnicodeString
	attributes               uint32
	securityDescriptor       uintptr
	securityQualityOfService uintptr
}

type ntFileBasicInfo struct {
	creationTime   int64
	lastAccessTime int64
	lastWriteTime  int64
	changeTime     int64
	fileAttributes uint32
	_              uint32
}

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

// queryPathNTStatus queries the filesystem's raw NTSTATUS for path via
// NtQueryAttributesFile. Win32 CreateFile and GetFileAttributesEx collapse
// both STATUS_DELETE_PENDING (0xC0000056) and STATUS_ACCESS_DENIED
// (0xC0000022) into ERROR_ACCESS_DENIED; querying the NT status directly
// distinguishes the transient FILE_SHARE_DELETE delete-pending window from a
// permanent ACL or parent-directory denial.
func queryPathNTStatus(path string) (uint32, bool) {
	if procRtlDosPathNameToNtPathNameUWithStat.Find() != nil ||
		procRtlFreeUnicodeString.Find() != nil ||
		procNtQueryAttributesFile.Find() != nil {
		return 0, false
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	var ntPath ntUnicodeString
	st, _, _ := procRtlDosPathNameToNtPathNameUWithStat.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&ntPath)),
		0, 0,
	)
	runtime.KeepAlive(p)
	if uint32(st) != statusSuccess {
		return 0, false
	}
	defer procRtlFreeUnicodeString.Call(uintptr(unsafe.Pointer(&ntPath)))

	oa := ntObjectAttributes{
		length:     uint32(unsafe.Sizeof(ntObjectAttributes{})),
		objectName: &ntPath,
		attributes: objCaseInsensitive,
	}
	var fbi ntFileBasicInfo
	qst, _, _ := procNtQueryAttributesFile.Call(
		uintptr(unsafe.Pointer(&oa)),
		uintptr(unsafe.Pointer(&fbi)),
	)
	runtime.KeepAlive(&ntPath)
	runtime.KeepAlive(&oa)
	return uint32(qst), true
}

// tryOpenLock opens path, reporting pending=true only when path is genuinely
// in Windows' FILE_SHARE_DELETE delete-pending window (STATUS_DELETE_PENDING,
// where a lock holder marked the path for deletion while still holding its
// handle open, causing CreateFile to fail with ERROR_ACCESS_DENIED until the
// last handle closes). Permanent ACL or parent-directory denials return the
// underlying ERROR_ACCESS_DENIED error immediately.
func tryOpenLock(path string) (f *os.File, pending bool, err error) {
	f, err = openLockFile(path)
	if err == nil || !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return f, false, err
	}
	st, ok := queryPathNTStatus(path)
	if !ok {
		return nil, false, err
	}
	switch st {
	case statusDeletePending:
		return nil, true, nil
	case statusObjectNameNotFound, statusSuccess:
		// The delete-pending entry may have finished unlinking (and possibly
		// been recreated by a peer) between CreateFile and NtQueryAttributesFile;
		// retry once before treating it as a permanent access error.
		f, err = openLockFile(path)
		if err == nil {
			return f, false, nil
		}
		if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			// A still-deleted pending entry is the only positive evidence that
			// makes ACCESS_DENIED transient. Object-name-not-found can also mean
			// the file never existed and this directory simply denies creation
			// (read/traverse allowed, add-file denied): treating that as pending
			// would turn a permanent denial back into ErrHeld / an infinite
			// Lock poll. Return the real error unless the second query still
			// sees delete-pending.
			if st2, ok2 := queryPathNTStatus(path); ok2 && st2 == statusDeletePending {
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
