package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PrunedEntry is one zero-turn session file `moca prune --empty-sessions`
// removed (or, on a dry run, would remove).
type PrunedEntry struct {
	Path  string
	Bytes int64
}

// PruneEmpty removes zero-turn session transcripts older than minAge from
// sessionsDir: a valid session header, no message/tool_use/tool_result/
// compaction entries, no sibling changeset journal, and an mtime at least
// minAge old. Dry-run reports without deleting. Each deletion goes through
// Delete, whose exclusive lock safely skips a session another moca process
// holds open instead of unlinking it. Unreadable or malformed files are never
// eligible. Errors from individual deletions are joined.
func PruneEmpty(sessionsDir string, minAge time.Duration, dryRun bool) ([]PrunedEntry, error) {
	ents, err := os.ReadDir(sessionsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var out []PrunedEntry
	var errs []error
	for _, de := range ents {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".jsonl") {
			continue
		}
		p := filepath.Join(sessionsDir, de.Name())
		fi, err := de.Info()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !fi.Mode().IsRegular() || (minAge > 0 && now.Sub(fi.ModTime()) < minAge) {
			continue
		}
		if hasJournalSidecar(p) {
			continue // sidecar evidence: never prune it (M-10)
		}
		ok, rerr := sessionFileZeroTurn(p)
		if rerr != nil || !ok {
			continue
		}
		if dryRun {
			// Dry-run must report what a real run would do: an open/locked
			// session is skipped, never reported as removable.
			free, lerr := sessionLockFree(p)
			if lerr != nil {
				errs = append(errs, lerr)
				continue
			}
			if !free {
				continue
			}
		} else {
			var lockedSize int64
			err := deleteChecked(p, func(f *os.File) bool {
				// Re-check eligibility while holding the transcript lock: a
				// session that gained a turn or a journal since the first read
				// must survive (narrows the read-then-delete TOCTOU window).
				if hasJournalSidecar(p) {
					return false
				}
				lfi, lerr := os.Lstat(p)
				ffi, ferr := f.Stat()
				if lerr != nil || ferr != nil || !lfi.Mode().IsRegular() || !ffi.Mode().IsRegular() || !os.SameFile(lfi, ffi) {
					return false
				}
				if minAge > 0 && now.Sub(ffi.ModTime()) < minAge {
					return false
				}
				ok, rerr := isZeroTurnStrict(f)
				if rerr != nil || !ok {
					return false
				}
				lockedSize = ffi.Size()
				return true
			})
			if err != nil {
				if errors.Is(err, ErrInUse) || errors.Is(err, errDeleteAborted) || errors.Is(err, errDeleteNotFound) {
					continue // open by another moca process, changed under the lock, or already gone
				}
				errs = append(errs, err)
				continue
			}
			out = append(out, PrunedEntry{Path: p, Bytes: lockedSize})
			continue
		}
		out = append(out, PrunedEntry{Path: p, Bytes: fi.Size()})
	}
	return out, errors.Join(errs...)
}

// sessionFileZeroTurn opens a transcript for the pre-lock eligibility scan
// and runs the streaming strict zero-turn check (L-12).
func sessionFileZeroTurn(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	return isZeroTurnStrict(f)
}

// isZeroTurnStrict streams a transcript from rs and reports whether it is a
// strictly valid session header followed only by zero-turn metadata entries
// (permission mode, model change) with a trailing newline. Any malformed,
// empty-typed or blank line makes the file ineligible, but the scan stops at
// the first non-allowlisted entry type (a real session is rejected on its
// first message line without buffering the whole file, L-12).
func isZeroTurnStrict(rs io.ReadSeeker) (bool, error) {
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	sc := bufio.NewScanner(rs)
	sc.Buffer(make([]byte, 64<<10), maxHeaderLine)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			return false, nil
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil || e.Type == "" {
			return false, nil
		}
		if lineNo == 1 {
			if e.Type != TypeSession || e.Session == nil {
				return false, nil
			}
			continue
		}
		switch e.Type {
		case TypePermissionMode, TypeModelChange:
		default:
			return false, nil
		}
	}
	if err := sc.Err(); err != nil {
		return false, err
	}
	if lineNo == 0 {
		return false, nil
	}
	// A complete transcript ends with a newline; check without loading it.
	end, err := rs.Seek(0, io.SeekEnd)
	if err != nil {
		return false, err
	}
	if end <= 0 {
		return false, nil
	}
	if _, err := rs.Seek(end-1, io.SeekStart); err != nil {
		return false, err
	}
	var last [1]byte
	if _, err := io.ReadFull(rs, last[:]); err != nil {
		return false, nil
	}
	return last[0] == '\n', nil
}

// sessionLockFree probes whether no live moca process holds the transcript's
// exclusive writer lock. It takes the same non-blocking lock Delete uses and
// releases it by closing the descriptor.
func sessionLockFree(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := lockFile(f); err != nil {
		if errors.Is(err, ErrInUse) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
