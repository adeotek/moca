package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newSnap(t *testing.T) (*Snapshots, string) {
	t.Helper()
	base := t.TempDir()
	w, _ := Create(filepath.Join(base, "s"), Header{}, "t")
	t.Cleanup(func() { w.Close() })
	return NewSnapshots(w, filepath.Join(base, "blobs"), nil), base
}

func TestSnapshotUndoEditAndCreate(t *testing.T) {
	s, base := newSnap(t)
	f := filepath.Join(base, "f.txt")
	os.WriteFile(f, []byte("v1"), 0o640)
	s.Guard(f, func() error { return os.WriteFile(f, []byte("v2"), 0o644) })
	os.Chmod(f, 0o644) // undo must restore 0640 regardless of the current mode
	n := filepath.Join(base, "new.txt")
	s.Guard(n, func() error { return os.WriteFile(n, []byte("x"), 0o644) })

	if msg, err := s.Undo(); err != nil || !strings.Contains(msg, "new.txt") {
		t.Fatal(msg, err)
	}
	if _, err := os.Stat(n); !os.IsNotExist(err) {
		t.Fatal("undo of a create deletes the file")
	}
	if _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "v1" {
		t.Fatal(string(b))
	}
	if fi, _ := os.Stat(f); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode not restored: %v", fi.Mode())
	}
	if _, err := s.Undo(); err == nil {
		t.Fatal("empty stack")
	}
}

func TestUndoRefusesIfChangedSince(t *testing.T) {
	s, base := newSnap(t)
	f := filepath.Join(base, "f.txt")
	os.WriteFile(f, []byte("v1"), 0o644)
	s.Guard(f, func() error { return os.WriteFile(f, []byte("v2"), 0o644) })
	os.WriteFile(f, []byte("user edit"), 0o644)
	if _, err := s.Undo(); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatal(err)
	}
}

func TestGitCleanSkipsSnapshot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	s, base := newSnap(t)
	repo := filepath.Join(base, "repo")
	os.Mkdir(repo, 0o755)
	gitc := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	gitc("init", "-q")
	f := filepath.Join(repo, "a.go")
	os.WriteFile(f, []byte("x"), 0o644)
	gitc("add", ".")
	gitc("commit", "-qm", "i")
	s.Guard(f, func() error { return os.WriteFile(f, []byte("y"), 0o644) })
	msg, err := s.Undo()
	if err != nil || !strings.Contains(msg, "git restore -- ") {
		t.Fatal(msg, err)
	}
	if ents, _ := os.ReadDir(filepath.Join(base, "blobs")); len(ents) != 0 {
		t.Fatal("no blob for git-clean files")
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old")
	os.WriteFile(old, nil, 0o600)
	os.Chtimes(old, time.Now().AddDate(0, 0, -40), time.Now().AddDate(0, 0, -40))
	os.WriteFile(filepath.Join(dir, "new"), nil, 0o600)
	Prune(dir, 30)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old blob pruned")
	}
	if _, err := os.Stat(filepath.Join(dir, "new")); err != nil {
		t.Fatal("fresh blob kept")
	}
}

// A created file and an existing empty file are different preimages: undo of
// the first removes it, undo of the second restores a zero-byte file. The
// explicit absent marker is what tells them apart.
func TestUndoCreatedFileVersusEmptyPreimage(t *testing.T) {
	s, base := newSnap(t)
	created := filepath.Join(base, "created.txt")
	if err := s.Guard(created, func() error { return os.WriteFile(created, []byte("x"), 0o644) }); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(base, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Guard(empty, func() error { return os.WriteFile(empty, []byte("filled"), 0o600) }); err != nil {
		t.Fatal(err)
	}
	if msg, err := s.Undo(); err != nil || !strings.Contains(msg, "restored") {
		t.Fatalf("undo of an empty preimage = %q / %v", msg, err)
	}
	if fi, err := os.Stat(empty); err != nil || fi.Size() != 0 {
		t.Fatalf("an empty file must come back empty: %v / %v", fi, err)
	}
	if msg, err := s.Undo(); err != nil || !strings.Contains(msg, "created") {
		t.Fatalf("undo of a create = %q / %v", msg, err)
	}
	if _, err := os.Stat(created); !os.IsNotExist(err) {
		t.Fatalf("undo of a created file must remove it: %v", err)
	}
}

// M-26: external deletion of a 0-byte file must be treated as an external
// change rather than matching rec.After == sha256("").
func TestUndoRefusesDeletedZeroByteFile(t *testing.T) {
	s, base := newSnap(t)
	f := filepath.Join(base, "zero.txt")
	if err := os.WriteFile(f, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Guard(f, func() error { return os.WriteFile(f, nil, 0o600) }); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo(); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatalf("undo of externally deleted 0-byte file must be refused: %v", err)
	}
}

// M-26: Undo must refuse when the target was externally replaced with a symlink
// (never writing through a symlink).
func TestUndoRefusesSymlinkReplacement(t *testing.T) {
	s, base := newSnap(t)
	f := filepath.Join(base, "f.txt")
	outside := filepath.Join(base, "outside.txt")
	if err := os.WriteFile(f, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Guard(f, func() error { return os.WriteFile(f, []byte("v2"), 0o600) }); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, f); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if _, err := s.Undo(); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatalf("undo over symlink must be refused: %v", err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "v2" {
		t.Fatalf("symlink target was overwritten: %q", b)
	}
}

// M-26: Guard must not push onto s.stack when s.w.Append fails, and Undo must
// propagate s.w.Append errors instead of silently ignoring them.
func TestSnapshotStackSynchronizedWithWriterAppend(t *testing.T) {
	base := t.TempDir()
	w, err := Create(filepath.Join(base, "s"), Header{}, "t")
	if err != nil {
		t.Fatal(err)
	}
	s := NewSnapshots(w, filepath.Join(base, "blobs"), nil)
	f := filepath.Join(base, "f.txt")
	if err := os.WriteFile(f, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Guard(f, func() error { return os.WriteFile(f, []byte("v2"), 0o600) }); err != nil {
		t.Fatal(err)
	}
	// Close the writer so subsequent appends fail.
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	// Guard with a failing writer must fail and must not push onto s.stack.
	g := filepath.Join(base, "g.txt")
	if err := s.Guard(g, func() error { return os.WriteFile(g, []byte("x"), 0o600) }); err == nil {
		t.Fatal("Guard must fail when writer append fails")
	}
	if len(s.stack) != 1 {
		t.Fatalf("stack mutated despite failed Guard append: len=%d", len(s.stack))
	}
	// Undo with a failing writer must propagate the append error, keep stack intact,
	// and leave the file at its post-moca image so a retry is possible.
	if _, err := s.Undo(); err == nil {
		t.Fatal("Undo must propagate writer append error")
	}
	if len(s.stack) != 1 {
		t.Fatalf("stack popped despite failed Undo append: len=%d", len(s.stack))
	}
	if got, _ := os.ReadFile(f); string(got) != "v2" {
		t.Fatalf("failed Undo append modified the file: %q, want post-moca image v2", got)
	}

	// Reusing an existing content-addressed blob must refresh its mtime so
	// Prune does not delete a freshly-snapshotted preimage.
	base2 := t.TempDir()
	blobs2 := filepath.Join(base2, "blobs")
	w2, err := Create(filepath.Join(base2, "s"), Header{}, "t")
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Close()
	s2 := NewSnapshots(w2, blobs2, nil)
	f2 := filepath.Join(base2, "empty.txt")
	if err := os.WriteFile(f2, []byte("same-preimage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s2.Guard(f2, func() error { return os.WriteFile(f2, []byte("changed1"), 0o600) }); err != nil {
		t.Fatal(err)
	}
	// Age the stored blob beyond retentionDays=1.
	blobPath := filepath.Join(blobs2, sum([]byte("same-preimage")))
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(blobPath, old, old); err != nil {
		t.Fatal(err)
	}
	// Snapshot a second file with identical content, then run Prune(1 day).
	f3 := filepath.Join(base2, "empty2.txt")
	if err := os.WriteFile(f3, []byte("same-preimage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s2.Guard(f3, func() error { return os.WriteFile(f3, []byte("changed2"), 0o600) }); err != nil {
		t.Fatal(err)
	}
	_ = Prune(blobs2, 1)
	if _, err := s2.Undo(); err != nil {
		t.Fatalf("Undo failed after Prune — writeBlob did not refresh blob mtime: %v", err)
	}
}
