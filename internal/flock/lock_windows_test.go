//go:build windows

package flock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var (
	advapi32                                 = syscall.NewLazyDLL("advapi32.dll")
	procConvertStringSecurityDescriptorToSDW = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procGetSecurityDescriptorDacl            = advapi32.NewProc("GetSecurityDescriptorDacl")
	procSetNamedSecurityInfoW                = advapi32.NewProc("SetNamedSecurityInfoW")

	procSetFileInformationByHandle = kernel32.NewProc("SetFileInformationByHandle")
	procLocalFree                  = kernel32.NewProc("LocalFree")
)

const (
	testSeFileObject                = 1
	testDaclSecurityInformation     = 0x00000004
	testProtectedDaclSecurityInfo   = 0x80000000
	testUnprotectedDaclSecurityInfo = 0x20000000
	testSDDLRevision1               = 1

	testDeleteAccess        = 0x00010000
	testFileDispositionInfo = 4
)

type testFileDispositionInfoStruct struct {
	DeleteFile byte
}

func setDACL(t *testing.T, path, sddl string, protected bool) error {
	t.Helper()
	sp, err := syscall.UTF16PtrFromString(sddl)
	if err != nil {
		return err
	}
	var sd uintptr
	r, _, e := procConvertStringSecurityDescriptorToSDW.Call(
		uintptr(unsafe.Pointer(sp)),
		testSDDLRevision1,
		uintptr(unsafe.Pointer(&sd)),
		0,
	)
	if r == 0 {
		return e
	}
	defer procLocalFree.Call(sd)

	var present, defaulted int32
	var dacl uintptr
	r, _, e = procGetSecurityDescriptorDacl.Call(
		sd,
		uintptr(unsafe.Pointer(&present)),
		uintptr(unsafe.Pointer(&dacl)),
		uintptr(unsafe.Pointer(&defaulted)),
	)
	if r == 0 {
		return e
	}

	pp, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	info := uintptr(testDaclSecurityInformation)
	if protected {
		info |= testProtectedDaclSecurityInfo
	} else {
		info |= testUnprotectedDaclSecurityInfo
	}
	ret, _, _ := procSetNamedSecurityInfoW.Call(
		uintptr(unsafe.Pointer(pp)),
		testSeFileObject,
		info,
		0, 0, dacl, 0,
	)
	if ret != 0 {
		return syscall.Errno(ret)
	}
	return nil
}

// applyDenyDACL sets a protected DACL on path and registers a cleanup that
// restores inherited permissions before t.TempDir() runs its removal.
func applyDenyDACL(t *testing.T, path, sddl string) {
	t.Helper()
	if err := setDACL(t, path, sddl, true); err != nil {
		t.Skipf("cannot set test DACL on %s: %v", path, err)
	}
	t.Cleanup(func() {
		_ = setDACL(t, path, "D:(A;;FA;;;WD)", false)
	})
}

// requireCreateDenied verifies that the deny ACL actually took effect on
// target (e.g. a restricted sandbox may silently ignore WRITE_DAC writes).
func requireCreateDenied(t *testing.T, target string) {
	t.Helper()
	f, err := openLockFile(target)
	if err == nil {
		f.Close()
		t.Skipf("ACL denial on %s was not enforced by this environment", target)
	}
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Fatalf("probe openLockFile(%s) = %v, want ERROR_ACCESS_DENIED", target, err)
	}
}

// markDeletePending opens path with FILE_SHARE_DELETE and marks it
// delete-pending via SetFileInformationByHandle(FileDispositionInfo) while
// keeping the handle open. Unlike os.Remove (which uses POSIX delete semantics
// on Windows 11 24H2+ NTFS and unlinks the directory entry immediately),
// FileDispositionInfo reliably enters the STATUS_DELETE_PENDING window on all
// Windows versions until the returned close func releases the handle.
func markDeletePending(t *testing.T, path string) func() {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE|testDeleteAccess,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|fileShareDelete,
		nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("CreateFile(%s): %v", path, err)
	}
	closed := false
	closeHandle := func() {
		if !closed {
			closed = true
			_ = syscall.CloseHandle(h)
		}
	}
	t.Cleanup(closeHandle)

	info := testFileDispositionInfoStruct{DeleteFile: 1}
	r, _, e := procSetFileInformationByHandle.Call(
		uintptr(h),
		testFileDispositionInfo,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r == 0 {
		t.Fatalf("SetFileInformationByHandle(FileDispositionInfo): %v", e)
	}
	return closeHandle
}

func assertPermanentAccessDenied(t *testing.T, path string) {
	t.Helper()

	if u, err := TryLock(path); err == nil {
		u()
		t.Errorf("TryLock(%s) succeeded, want ERROR_ACCESS_DENIED", path)
	} else if errors.Is(err, ErrHeld) {
		t.Errorf("TryLock(%s) returned ErrHeld for permanent permission denial", path)
	} else if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Errorf("TryLock(%s) = %v, want ERROR_ACCESS_DENIED", path, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if u, err := Lock(ctx, path); err == nil {
		u()
		t.Errorf("Lock(%s) succeeded, want ERROR_ACCESS_DENIED", path)
	} else if errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Lock(%s) spun until context deadline (%v) instead of failing with ERROR_ACCESS_DENIED", path, time.Since(start))
	} else if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Errorf("Lock(%s) = %v, want ERROR_ACCESS_DENIED", path, err)
	}
}

// TestAccessDeniedNotTreatedAsHeld verifies that permanent ACL or parent
// directory denials return ERROR_ACCESS_DENIED promptly from both TryLock and
// Lock, and are never misclassified as the FILE_SHARE_DELETE delete-pending
// window (ErrHeld / infinite spin).
func TestAccessDeniedNotTreatedAsHeld(t *testing.T) {
	t.Run("inaccessible_parent_existing_file", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "denied-parent")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "x.lock")
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		applyDenyDACL(t, dir, "D:P(D;;FA;;;WD)")
		requireCreateDenied(t, p)
		// Confirm the exact shape that tricked the old os.Stat heuristic.
		if _, err := os.Stat(p); !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			t.Skipf("os.Stat(%s) = %v, expected ERROR_ACCESS_DENIED for parent denial", p, err)
		}
		assertPermanentAccessDenied(t, p)
	})

	t.Run("file_acl_denied_parent_no_list", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nolist-parent")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "x.lock")
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// Register file cleanup first, then dir cleanup, so LIFO restores
		// directory access before restoring the file's ACL and removing temp.
		applyDenyDACL(t, p, "D:P(D;;FA;;;WD)")
		// Deny FILE_LIST_DIRECTORY (0x1), allow FILE_TRAVERSE (0x20).
		applyDenyDACL(t, dir, "D:P(D;;0x1;;;WD)(A;;0x20;;;WD)")
		requireCreateDenied(t, p)
		if _, err := os.Stat(p); !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			t.Skipf("os.Stat(%s) = %v, expected ERROR_ACCESS_DENIED", p, err)
		}
		assertPermanentAccessDenied(t, p)
	})

	t.Run("file_acl_denied", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "denied.lock")
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		applyDenyDACL(t, p, "D:P(D;;FA;;;WD)")
		requireCreateDenied(t, p)
		assertPermanentAccessDenied(t, p)
	})

	t.Run("inaccessible_parent_absent_file", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "denied-absent")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "x.lock")
		applyDenyDACL(t, dir, "D:P(D;;FA;;;WD)")
		requireCreateDenied(t, p)
		assertPermanentAccessDenied(t, p)
	})

	t.Run("readable_parent_absent_file_create_denied", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "readable-create-denied")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "x.lock")
		// Read/traverse/attributes are allowed; creating a file is not. The
		// absent lock file makes NtQueryAttributesFile report
		// STATUS_OBJECT_NAME_NOT_FOUND, which must not be mistaken for the
		// delete-pending window.
		applyDenyDACL(t, dir, "D:P(A;;FA;;;WD)(D;;0x2;;;WD)(D;;0x4;;;WD)")
		requireCreateDenied(t, p)
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Skipf("os.Stat(%s) = %v, expected ErrNotExist with read/traverse allowed", p, err)
		}
		assertPermanentAccessDenied(t, p)
	})

	t.Run("readonly_file", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "ro.lock")
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		up, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.SetFileAttributes(up, syscall.FILE_ATTRIBUTE_READONLY); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = syscall.SetFileAttributes(up, syscall.FILE_ATTRIBUTE_NORMAL)
		})
		assertPermanentAccessDenied(t, p)
	})
}

// TestDeletePendingWindow verifies that while a file is genuinely in Windows'
// FILE_SHARE_DELETE delete-pending window (STATUS_DELETE_PENDING), TryLock
// reports ErrHeld and Lock waits until the holder closes its handle.
func TestDeletePendingWindow(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dp.lock")
	release := markDeletePending(t, p)

	if u, err := TryLock(p); err == nil {
		u()
		t.Fatal("TryLock during delete-pending succeeded, want ErrHeld")
	} else if !errors.Is(err, ErrHeld) {
		t.Fatalf("TryLock during delete-pending = %v, want ErrHeld", err)
	}

	done := make(chan error, 1)
	go func() {
		u, err := Lock(t.Context(), p)
		if err == nil {
			u()
		}
		done <- err
	}()

	time.Sleep(40 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("Lock returned while delete-pending handle was still open: %v", err)
	default:
	}

	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Lock across delete-pending window failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Lock never recovered after delete-pending handle closed")
	}
}

// TestNTStructSizes pins the NT struct layouts passed to ntdll against the
// Windows WDK ABI (UNICODE_STRING, OBJECT_ATTRIBUTES, FILE_BASIC_INFORMATION).
func TestNTStructSizes(t *testing.T) {
	ptrSize := unsafe.Sizeof(uintptr(0))
	if got, want := unsafe.Sizeof(ntUnicodeString{}), 2*ptrSize; got != want {
		t.Fatalf("ntUnicodeString size = %d, want %d", got, want)
	}
	if got, want := unsafe.Sizeof(ntObjectAttributes{}), 6*ptrSize; got != want {
		t.Fatalf("ntObjectAttributes size = %d, want %d", got, want)
	}
	if got, want := unsafe.Sizeof(ntFileBasicInfo{}), uintptr(40); got != want {
		t.Fatalf("ntFileBasicInfo size = %d, want %d", got, want)
	}
}
