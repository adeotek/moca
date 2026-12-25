package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
		if _, err := os.Stat(ChangesetJournalPath(p)); err == nil {
			continue // a journaled session is still evidence: never prune it
		}
		entries, err := readFileStrict(p)
		if err != nil || len(entries) == 0 || entries[0].Type != TypeSession || entries[0].Session == nil {
			continue
		}
		if !zeroTurn(entries[1:]) {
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
			err := deleteChecked(p, func() bool {
				// Re-check eligibility while holding the transcript lock: a
				// session that gained a turn or a journal since the first read
				// must survive (narrows the read-then-delete TOCTOU window).
				if _, jerr := os.Stat(ChangesetJournalPath(p)); jerr == nil {
					return false
				}
				ents, rerr := readFileStrict(p)
				if rerr != nil || len(ents) == 0 || ents[0].Type != TypeSession || ents[0].Session == nil || !zeroTurn(ents[1:]) {
					return false
				}
				return true
			})
			if err != nil {
				if errors.Is(err, ErrInUse) || errors.Is(err, errDeleteAborted) {
					continue // open by another moca process, or changed under the lock
				}
				errs = append(errs, err)
				continue
			}
		}
		out = append(out, PrunedEntry{Path: p, Bytes: fi.Size()})
	}
	return out, errors.Join(errs...)
}

// readFileStrict parses a transcript for prune eligibility. Unlike ReadFile —
// which tolerates a truncated or corrupt tail for resume — any malformed,
// empty-typed or blank line, a missing trailing newline, or a read error makes
// the whole file ineligible: a damaged session with real turns after the bad
// line must never look like a zero-turn file.
func readFileStrict(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), maxHeaderLine)
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			return nil, fmt.Errorf("%s: blank line", path)
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if e.Type == "" {
			return nil, fmt.Errorf("%s: entry without type", path)
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || fi.Size() == 0 {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s: empty file", path)
	}
	if _, err := f.Seek(-1, io.SeekEnd); err != nil {
		return nil, err
	}
	var last [1]byte
	if _, err := f.Read(last[:]); err != nil || last[0] != '\n' {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s: missing trailing newline", path)
	}
	return out, nil
}

// zeroTurn reports whether the entries after the session header carry no
// conversation or turn state: a fail-closed allowlist, only the two metadata
// records a freshly opened session can hold (permission mode, model change).
// Any other entry type (goal, goal review, snapshot, error, elision, trim, …)
// preserves the file.
func zeroTurn(entries []Entry) bool {
	for _, e := range entries {
		switch e.Type {
		case TypePermissionMode, TypeModelChange:
		default:
			return false
		}
	}
	return true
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
