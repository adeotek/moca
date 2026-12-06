//go:build windows

package session

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTranscriptHandleAcceptsTheWriterLock pins the pair that broke every
// session on Windows: the transcript is opened with transcriptAppend and then
// handed to LockFileEx. A handle without GENERIC_READ (what O_WRONLY|O_APPEND
// becomes on Windows) makes LockFileEx fail with ERROR_ACCESS_DENIED instead of
// the lock violation the second-writer path expects, so the failure surfaced as
// a bare "Access is denied" and a session that was created and then deleted.
//
// The test uses the production constant on purpose: changing it back must fail
// here on any Windows host, not on a user's first run.
func TestTranscriptHandleAcceptsTheWriterLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	first, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|transcriptAppend, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := lockFile(first); err != nil {
		t.Fatalf("the first writer could not lock its own transcript: %v (the handle must carry GENERIC_READ; O_APPEND alone does not)", err)
	}

	// A mandatory byte-range lock at offset 0 would make this read fail, which is
	// how the journal's header read and resume's own ReadFile broke: the lock must
	// sit past EOF, where it excludes writers without covering data.
	if _, err := os.ReadFile(path); err != nil {
		t.Fatalf("reading a live transcript: %v (the writer lock must not cover the data region)", err)
	}

	second, err := os.OpenFile(path, transcriptAppend, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := lockFile(second); err != ErrInUse {
		t.Fatalf("second writer on a live transcript: got %v, want ErrInUse", err)
	}
}
