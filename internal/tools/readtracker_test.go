package tools

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RecordDigest restores a persisted content identity with no mtime evidence:
// Check accepts the unchanged file by size+digest (never trusting the path
// blindly) and still refuses any byte change.
func TestReadTrackerRecordDigest(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(p, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt := NewReadTracker()
	rt.RecordDigest(p, 6, sha256.Sum256([]byte("hello\n")))
	if !rt.Has(p) {
		t.Fatal("RecordDigest must make Has true")
	}
	if err := rt.Check(p); err != nil {
		t.Fatalf("unchanged file with a replayed digest must pass: %v", err)
	}
	if err := rt.CheckBytes(p, []byte("hello\n")); err != nil {
		t.Fatalf("CheckBytes with a replayed digest must pass: %v", err)
	}
	if err := rt.CheckBytes(p, []byte("other\n")); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("different bytes must be refused: %v", err)
	}
	// A disk change after the replay is refused by Check too.
	if err := os.WriteFile(p, []byte("jello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rt.Check(p); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("a changed file must be refused even with a replayed digest: %v", err)
	}
	// A wrong size is refused regardless of digest equality.
	rt.RecordDigest(p, 99, sha256.Sum256([]byte("jello\n")))
	if err := rt.Check(p); err == nil {
		t.Fatal("size mismatch must be refused")
	}
}
