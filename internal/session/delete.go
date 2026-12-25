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
func Delete(path string) error { return deleteChecked(path, nil) }

// errDeleteAborted reports a delete whose verify hook rejected the file after
// the exclusive lock was acquired (the transcript changed between the caller's
// eligibility read and the lock). Nothing was removed.
var errDeleteAborted = errors.New("delete aborted: transcript changed under lock")

// errDeleteNotFound reports a checked delete whose transcript was already gone
// before the lock could be acquired: a caller that relied on removing exactly
// that file must not report a phantom removal (M-11).
var errDeleteNotFound = errors.New("delete skipped: transcript not found")

// deleteChecked is Delete with an optional verify hook run while holding the
// transcript's exclusive lock, before the first side effect. The hook receives
// the locked descriptor so it can re-verify the file it is about to remove
// without a pathname re-read (M-11). A false result releases the lock and
// returns errDeleteAborted.
func deleteChecked(path string, verify func(f *os.File) bool) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		if verify != nil {
			return errDeleteNotFound
		}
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
	if verify != nil && !verify(f) {
		_ = f.Close()
		return errDeleteAborted
	}
	// Both ownership checks come before the first unlink. The transcript lock
	// alone is not the whole decision: a batch (or a resume) can hold the
	// journal while the transcript is free, and unlinking the transcript first
	// would then answer ErrInUse with the session's result already gone.
	j, err := claimJournalDeletion(path)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, ErrJournalHeld) {
			return ErrInUse
		}
		return err
	}
	// The transcript goes first, after both locks: a failed unlink (a
	// permission error, a handle the platform will not let go) must leave the
	// evidence that explains the session in place. Sidecars first would
	// silently orphan a row whose journal no longer exists.
	if lockRemoveNeedsClose {
		// Windows refuses to unlink a file this very process still holds open
		// (no FILE_SHARE_DELETE): close it first, releasing the lock. The
		// journal's ownership is still held, so a concurrent batch cannot slip
		// in between the two removals.
		f.Close()
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		if j != nil {
			_ = j.Close()
		}
		return err
	}
	if j == nil {
		return nil
	}
	return j.finishDeletion()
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
