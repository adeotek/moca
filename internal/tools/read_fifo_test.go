//go:build !windows

package tools

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestReadRefusesNonRegularFile(t *testing.T) {
	env, root := testEnv(t)
	fifo := filepath.Join(root, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo unavailable:", err)
	}
	r := run(t, readTool{}, env, map[string]any{"path": "pipe"})
	if !r.IsError || !strings.Contains(r.Content, "not a regular file") {
		t.Fatalf("%q", r.Content)
	}
}

// Regression test for H-16: write, edit, and ReadTracker.Check must refuse a
// FIFO immediately rather than blocking on open.
func TestWriteEditAndStampRefuseFIFO(t *testing.T) {
	env, root := testEnv(t)
	fifo := filepath.Join(root, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo unavailable:", err)
	}
	if r := run(t, writeTool{}, env, map[string]any{"path": "pipe", "content": "x"}); !r.IsError || !strings.Contains(r.Content, "not a regular file") {
		t.Fatalf("write on FIFO: %+v", r)
	}
	if r := run(t, editTool{}, env, map[string]any{"path": "pipe", "old_string": "a", "new_string": "b"}); !r.IsError || !strings.Contains(r.Content, "not a regular file") {
		t.Fatalf("edit on FIFO: %+v", r)
	}
	if err := env.Reads.Check(fifo); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("ReadTracker.Check on FIFO: %v", err)
	}
}
