package session

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Snapshots struct {
	mu          sync.Mutex
	w           *Writer
	dir         string
	stack       []SnapshotRec
	refuseUnder string // see RefuseUnder
}

// under reports whether p is dir itself or lies beneath it (session has no
// jail: paths here are moca's own absolute ones).
func under(dir, p string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func NewSnapshots(w *Writer, blobDir string, prior []Entry) *Snapshots {
	s := &Snapshots{w: w, dir: blobDir}
	for _, e := range prior {
		if e.Type != TypeSnapshot || e.Snapshot == nil {
			continue
		}
		if e.Snapshot.Blob == "undo" {
			if n := len(s.stack); n > 0 {
				s.stack = s.stack[:n-1]
			}
			continue
		}
		s.stack = append(s.stack, *e.Snapshot)
	}
	return s
}

// writeAtomicFile writes data to path via a sibling temp file + rename so
// readers never see a half-written file and an existing symlink at path is
// replaced rather than followed.
func writeAtomicFile(path string, data []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".moca-snap-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() {
		f.Close()
		os.Remove(tmp)
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// writeBlob stores a content-addressed blob atomically if not already present,
// so concurrent writers never truncate a blob another reader is reading. When
// an identical blob already exists, its timestamps are refreshed so Prune's
// retention window does not evict a preimage a new session just snapshotted.
func writeBlob(path string, data []byte) error {
	if _, err := os.Stat(path); err == nil {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := writeAtomicFile(path, data, 0o600); err != nil {
		if _, serr := os.Stat(path); serr == nil {
			now := time.Now()
			_ = os.Chtimes(path, now, now)
			return nil // another writer landed the identical content-addressed blob
		}
		return err
	}
	return nil
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func gitClean(abs string) bool {
	dir, file := filepath.Dir(abs), filepath.Base(abs)
	if exec.Command("git", "-C", dir, "ls-files", "--error-unmatch", "--", file).Run() != nil {
		return false
	}
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--", file).Output()
	return err == nil && len(strings.TrimSpace(string(out))) == 0
}

func (s *Snapshots) Guard(abs string, write func() error) error {
	rec := SnapshotRec{Path: abs}
	prev, err := os.ReadFile(abs)
	switch {
	case err == nil && gitClean(abs):
		rec.Git = true
	case err == nil:
		rec.Blob = sum(prev)
		if fi, err := os.Stat(abs); err == nil {
			rec.Mode = uint32(fi.Mode().Perm())
		}
		if err := os.MkdirAll(s.dir, 0o700); err != nil {
			return err
		}
		if err := writeBlob(filepath.Join(s.dir, rec.Blob), prev); err != nil {
			return err
		}
	case errors.Is(err, fs.ErrNotExist):
		rec.Absent = true // explicit: a created file is not an empty preimage
	default:
		return err
	}
	if err := write(); err != nil {
		return err
	}
	if now, err := os.ReadFile(abs); err == nil {
		rec.After = sum(now)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w != nil {
		if _, err := s.w.Append(Entry{Type: TypeSnapshot, Snapshot: &rec}); err != nil {
			return err
		}
	}
	s.stack = append(s.stack, rec)
	return nil
}

// RefuseUnder bounds Undo: a snapshot of a file under this directory is not
// rolled back by the user. The skill write guard owns those paths (§12) — an
// undo that restores or deletes them is the same edit the guard exists to
// check, taken around it (N-18 / D7). Empty (the default) refuses nothing.
func (s *Snapshots) RefuseUnder(dir string) { s.refuseUnder = dir }

func (s *Snapshots) Undo() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.stack) == 0 {
		return "", errors.New("nothing to undo in this session (changes made via shell are never covered)")
	}
	rec := s.stack[len(s.stack)-1]
	if under(s.refuseUnder, rec.Path) {
		return "", fmt.Errorf("%s is a project skill file — undo does not roll skills back; edit it or ask moca to", rec.Path)
	}
	pop := func() error {
		if s.w != nil {
			if _, err := s.w.Append(Entry{Type: TypeSnapshot, Snapshot: &SnapshotRec{Path: rec.Path, Blob: "undo"}}); err != nil {
				return err
			}
		}
		s.stack = s.stack[:len(s.stack)-1]
		return nil
	}
	if rec.Git {
		if err := pop(); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s was clean in git — restore it with: git restore -- %s", rec.Path, rec.Path), nil
	}
	fi, err := os.Lstat(rec.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s changed since moca wrote it; undo refused", rec.Path)
	}
	if err != nil {
		return "", err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%s changed since moca wrote it; undo refused", rec.Path)
	}
	cur, err := os.ReadFile(rec.Path)
	if err != nil {
		return "", err
	}
	if sum(cur) != rec.After {
		return "", fmt.Errorf("%s changed since moca wrote it; undo refused", rec.Path)
	}
	if rec.Absent || rec.Blob == "" {
		if err := os.Remove(rec.Path); err != nil {
			return "", err
		}
		if err := pop(); err != nil {
			// The writer refused the undo record: put the file back so the
			// error is truthful and a retry still sees the post-moca image.
			_ = writeAtomicFile(rec.Path, cur, fi.Mode().Perm())
			return "", err
		}
		return fmt.Sprintf("removed %s (moca created it)", rec.Path), nil
	}
	b, err := os.ReadFile(filepath.Join(s.dir, rec.Blob))
	if err != nil {
		return "", fmt.Errorf("snapshot blob missing (pruned?): %w", err)
	}
	mode := fs.FileMode(0o644)
	if rec.Mode != 0 {
		mode = fs.FileMode(rec.Mode)
	}
	if err := writeAtomicFile(rec.Path, b, mode); err != nil {
		return "", err
	}
	if err := pop(); err != nil {
		// Record the failure truthfully: restore the post-moca image so a
		// retry sees the same After hash instead of refusing forever.
		_ = writeAtomicFile(rec.Path, cur, fi.Mode().Perm())
		return "", err
	}
	return fmt.Sprintf("restored %s", rec.Path), nil
}

func Prune(blobDir string, days int) error {
	if days <= 0 {
		return nil
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	ents, err := os.ReadDir(blobDir)
	if err != nil {
		return nil
	}
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(cutoff) {
			os.Remove(filepath.Join(blobDir, e.Name()))
		}
	}
	return nil
}
