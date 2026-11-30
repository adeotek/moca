package session

import (
	"errors"
	"fmt"
	"os"
)

// Delete removes a stored session file and the changeset journal sidecar that
// belongs to it. The single-writer lock decides: a session another moca
// process holds open — the current process's own open session included; flock
// conflicts between separate descriptors even within one process — returns
// ErrInUse and nothing is removed. Deleting the file out from under a live
// writer is never what the user wants. Where the platform lock is a real
// non-blocking lock (lock_unix.go, lock_windows.go) that rule holds; on a
// platform without one only the OS refusing the unlink itself enforces it.
//
// The journal is removed under its own verified ownership (ErrInUse when a
// batch holds it), by rename-to-tombstone then unlink: a delete interrupted
// between the two leaves a marker the next delete finishes, and deleting an
// already-deleted session is a no-op instead of an error.
func Delete(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		// Already gone (a repeated delete, or a crash between the unlink and
		// the sidecar cleanup): finish the sidecars, then succeed.
		return deleteSidecars(path)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if err := lockFile(f); err != nil {
		if errors.Is(err, ErrInUse) {
			return ErrInUse
		}
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := deleteSidecars(path); err != nil {
		return err
	}
	if lockRemoveNeedsClose {
		// Windows refuses to unlink a file this very process still holds open
		// (no FILE_SHARE_DELETE): close it first, releasing the lock.
		f.Close()
	}
	return os.Remove(path)
}

// deleteSidecars removes only this session's journal and lock. A journal a
// live batch owns is refused as ErrInUse: the session's evidence outlives a
// concurrent delete attempt.
func deleteSidecars(path string) error {
	if err := DeleteChangesetJournal(path); err != nil {
		if errors.Is(err, ErrJournalHeld) {
			return ErrInUse
		}
		return err
	}
	return nil
}
