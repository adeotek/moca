package session

import (
	"errors"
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
		entries, err := ReadFile(p)
		if err != nil || len(entries) == 0 || entries[0].Type != TypeSession || entries[0].Session == nil {
			continue
		}
		if !zeroTurn(entries[1:]) {
			continue
		}
		if !dryRun {
			if err := Delete(p); err != nil {
				if errors.Is(err, ErrInUse) {
					continue // another moca process holds it open
				}
				errs = append(errs, err)
				continue
			}
		}
		out = append(out, PrunedEntry{Path: p, Bytes: fi.Size()})
	}
	return out, errors.Join(errs...)
}

// zeroTurn reports whether the entries after the session header carry no
// conversation or turn state (messages, tool uses/results, compactions).
func zeroTurn(entries []Entry) bool {
	for _, e := range entries {
		switch e.Type {
		case TypeMessage, TypeToolUse, TypeToolResult, TypeCompaction:
			return false
		}
	}
	return true
}
