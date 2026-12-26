package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/session"
)

func firstReadStamp(t *testing.T, path string) *session.ReadStamp {
	t.Helper()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Type == session.TypeToolResult && e.ReadStamp != nil {
			return e.ReadStamp
		}
	}
	return nil
}

// A resumed session restores ReadTracker freshness from the persisted
// readStamp metadata: an unchanged file edits on turn 1 without a re-read,
// while a file changed on disk while moca was closed is refused.
func TestResumeRestoresReadTrackerDigests(t *testing.T) {
	s := newScript(t, toolTurn([2]string{"read", `{"path":"f.txt"}`}), textTurn("read done"))
	a, work, _ := startTestWith(t, s, "", "")
	f := filepath.Join(work, "f.txt")
	if err := os.WriteFile(f, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "read f.txt"); err != nil {
		t.Fatal(err)
	}
	path := a.Session().Path()
	rs := firstReadStamp(t, path)
	if rs == nil {
		t.Fatal("read tool_result entry carried no readStamp")
	}
	if rs.Path != "f.txt" || rs.Size != 4 || len(rs.SHA256) != 64 {
		t.Fatalf("readStamp = %+v", rs)
	}
	a.Session().Close()

	s.turns = append(s.turns,
		toolTurn([2]string{"edit", `{"path":"f.txt","old_string":"old","new_string":"new"}`}),
		textTurn("edited"))
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	if _, err := b.Run(context.Background(), "edit f.txt"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(f); string(got) != "new\n" {
		entries, _ := session.ReadFile(path)
		for _, e := range entries {
			if e.ToolResult != nil && e.ToolResult.IsError {
				t.Logf("tool error: %q", e.ToolResult.Content)
			}
		}
		t.Fatalf("file after resumed edit = %q, want new\\n (read-refusal leaves old)", got)
	}

	// Changed on disk while closed: the replayed digest must refuse the edit.
	s2 := newScript(t, toolTurn([2]string{"read", `{"path":"g.txt"}`}), textTurn("read done"))
	a2, work2, _ := startTestWith(t, s2, "", "")
	g := filepath.Join(work2, "g.txt")
	if err := os.WriteFile(g, []byte("alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a2.Run(context.Background(), "read g.txt"); err != nil {
		t.Fatal(err)
	}
	path2 := a2.Session().Path()
	a2.Session().Close()
	if err := os.WriteFile(g, []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2.turns = append(s2.turns,
		toolTurn([2]string{"edit", `{"path":"g.txt","old_string":"alpha","new_string":"beta"}`}),
		textTurn("done"))
	b2, err := Resume(StartOptions{Config: a2.opts.Config, Workdir: session.WorkdirOf(path2), HTTP: s2.srv.Client()}, path2)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Session().Close()
	if _, err := b2.Run(context.Background(), "edit g.txt"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(g); string(got) != "changed\n" {
		t.Fatalf("a file changed on disk must not be edited on resume: %q", got)
	}
	entries, _ := session.ReadFile(path2)
	var refused bool
	for _, e := range entries {
		if e.ToolResult != nil && strings.Contains(e.ToolResult.Content, "changed on disk since you read it") {
			refused = true
		}
	}
	if !refused {
		t.Fatal("resumed edit of a changed file must be refused with the changed-on-disk error")
	}
}
