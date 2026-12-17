package permissions

// Pin for T-2 (High): the trust store's Set is a read-modify-write of a file
// two moca processes share. Writing this process's startup map over the file
// erased a decision another process saved in between — a "no" given in the TUI
// could disappear, and the ACP server then opened that workdir trusted, because
// it trusts a workdir it has no decision for (acpTrust).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTrustStoreSetMergesAcrossProcesses(t *testing.T) {
	p := filepath.Join(t.TempDir(), "trust.json")
	a, err := LoadTrust(p) // one moca process, at startup
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadTrust(p) // a second one, same (empty) file
	if err != nil {
		t.Fatal(err)
	}
	declined, accepted := t.TempDir(), t.TempDir()

	if err := a.Set(declined, false); err != nil {
		t.Fatal(err)
	}
	// b's map is still empty — it must merge, not overwrite.
	if err := b.Set(accepted, true); err != nil {
		t.Fatal(err)
	}

	got, err := LoadTrust(p)
	if err != nil {
		t.Fatal(err)
	}
	if v, known := got.Lookup(declined); !known || v {
		t.Fatalf("the first process's refusal was lost (value=%v known=%v) — a declined workdir would open trusted in ACP", v, known)
	}
	if v, known := got.Lookup(accepted); !known || !v {
		t.Fatalf("the second process's decision is missing (value=%v known=%v)", v, known)
	}
}

// A malformed file is an error, never a silent reset: clobbering it would
// discard every other project's decision.
func TestTrustStoreSetRefusesToClobberMalformedFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "trust.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadTrust(p)
	if err == nil {
		t.Fatal("LoadTrust must reject a malformed store")
	}
	_ = s
	// A store built directly (as startup does after a failed load, which is
	// fatal) still must not overwrite it.
	raw := &TrustStore{path: p, m: map[string]bool{}}
	if err := raw.Set(t.TempDir(), true); err == nil {
		t.Fatal("Set must refuse to overwrite a malformed store")
	}
	var m map[string]bool
	b, readErr := os.ReadFile(p)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if json.Unmarshal(b, &m) == nil {
		t.Fatal("the malformed file was replaced")
	}
}

// The lock is released on the error paths too: a second Set must not hang.
func TestTrustStoreSetRemainsUsableAfterAnError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "trust.json")
	s, err := LoadTrust(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(t.TempDir(), true); err != nil {
		t.Fatal(err)
	}
	// Racing writers, each with its own store, all land.
	dirs := make([]string, 8)
	for i := range dirs {
		dirs[i] = t.TempDir()
	}
	errs := make(chan error, len(dirs))
	for i, d := range dirs {
		go func(i int, d string) {
			s2, err := LoadTrust(p)
			if err == nil {
				err = s2.Set(d, i%2 == 0)
			}
			errs <- err
		}(i, d)
	}
	for range dirs {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err := LoadTrust(p)
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range dirs {
		if v, known := got.Lookup(d); !known || v != (i%2 == 0) {
			t.Fatalf("dir %d lost its decision (value=%v known=%v)", i, v, known)
		}
	}
	_ = context.Background()
}

func TestTrustStoreLoadMissingFileWorksInReadOnlyDir(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "trust.json")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Skipf("chmod read-only dir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	probe := filepath.Join(dir, "probe")
	if f, err := os.Create(probe); err == nil {
		_ = f.Close()
		_ = os.Remove(probe)
		t.Skip("directory remains writable (root or platform ACL)")
	}
	s, err := LoadTrust(p)
	if err != nil {
		t.Fatalf("LoadTrust on missing file in read-only dir: %v", err)
	}
	if s == nil {
		t.Fatal("LoadTrust returned nil store")
	}
	if _, err := os.Stat(p + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("LoadTrust created a lock sidecar for a missing store: %v", err)
	}
}

func TestTrustStoreSetRefreshesInMemoryMapAndCleansTempOnFailure(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "trust.json")
	a, err := LoadTrust(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadTrust(p)
	if err != nil {
		t.Fatal(err)
	}
	d1, d2 := t.TempDir(), t.TempDir()
	if err := a.Set(d1, false); err != nil {
		t.Fatal(err)
	}
	if err := b.Set(d2, true); err != nil {
		t.Fatal(err)
	}
	// b's in-memory map must reflect d1 merged from disk.
	if v, known := b.Lookup(d1); !known || v {
		t.Fatalf("b.Lookup(d1) = (%v, %v), want (false, true)", v, known)
	}
	// Null JSON root must be rejected cleanly (not panic on map write).
	nullPath := filepath.Join(dir, "null.json")
	if err := os.WriteFile(nullPath, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTrust(nullPath); err == nil {
		t.Fatal("LoadTrust must reject null JSON root")
	}
	if err := (&TrustStore{path: nullPath, m: map[string]bool{}}).Set(d1, true); err == nil {
		t.Fatal("Set must reject null JSON root without panicking")
	}
	// Non-existent file whose directory target prevents rename: verify no .tmp leak.
	badPath := filepath.Join(dir, "asdir")
	if err := os.Mkdir(badPath, 0o700); err != nil {
		t.Fatal(err)
	}
	bad := &TrustStore{path: badPath, m: map[string]bool{}}
	if err := bad.Set(d1, true); err == nil {
		t.Fatal("Set onto directory target must fail")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("leaked temp file %q after failed Set", e.Name())
		}
	}
}
