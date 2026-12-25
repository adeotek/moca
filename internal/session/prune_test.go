package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/llm"
)

func testMessage(text string) *llm.Message {
	return &llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: text}}}
}

func testCall(name string) llm.ToolCall { return llm.ToolCall{ID: "c1", Name: name} }

func testResult(content string) *llm.ToolResult {
	return &llm.ToolResult{CallID: "c1", Content: content}
}

func writeSessionFile(t *testing.T, dir, name string, mtime time.Time, entries ...Entry) string {
	t.Helper()
	var sb strings.Builder
	for _, e := range entries {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if !mtime.IsZero() {
		old = mtime
	}
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	return p
}

func sessionHeaderEntry() Entry {
	return Entry{ID: "h", Type: TypeSession, Time: time.Now(),
		Session: &Header{Workdir: "/w", Provider: "p", Model: "m", StartedAt: time.Now()}}
}

func TestPruneEmptySessions(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)

	zero := writeSessionFile(t, dir, "zero.jsonl", old, sessionHeaderEntry())
	zeroWithMeta := writeSessionFile(t, dir, "meta.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "m", Type: TypeModelChange, ModelChange: &ModelChange{Model: "p/m", Effort: "low"}})
	withMsg := writeSessionFile(t, dir, "msg.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "1", Type: TypeMessage, Message: testMessage("hi")})
	withTool := writeSessionFile(t, dir, "tool.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "2", Type: TypeToolUse, ToolUse: &ToolUse{Call: testCall("shell")}})
	withResult := writeSessionFile(t, dir, "result.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "3", Type: TypeToolResult, ToolResult: testResult("ok")})
	withCompaction := writeSessionFile(t, dir, "compact.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "4", Type: TypeCompaction, Compaction: &Compaction{Summary: "s"}})
	withGoal := writeSessionFile(t, dir, "goal.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "5", Type: TypeGoal, Goal: &Goal{ID: "g1", Objective: "ship", Status: GoalActive}})
	withError := writeSessionFile(t, dir, "err.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "6", Type: TypeError, Error: &ErrorInfo{Message: "boom"}})
	withElision := writeSessionFile(t, dir, "elision.jsonl", old, sessionHeaderEntry(),
		Entry{ID: "7", Type: TypeElision, Elision: &Elision{Tokens: 100}})
	recent := writeSessionFile(t, dir, "recent.jsonl", time.Now(), sessionHeaderEntry())
	empty := writeSessionFile(t, dir, "empty.jsonl", old) // no header: never eligible
	journaled := writeSessionFile(t, dir, "journal.jsonl", old, sessionHeaderEntry())
	journal := ChangesetJournalPath(journaled)
	if err := os.WriteFile(journal, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := PruneEmpty(dir, 24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("dry run eligible = %+v, want zero + meta", out)
	}
	for _, p := range []string{zero, zeroWithMeta, withMsg, withTool, withResult, withCompaction, withGoal, withError, withElision, recent, empty, journaled} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("dry run removed %s", p)
		}
	}

	out, err = PruneEmpty(dir, 24*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("real run removed %+v, want zero + meta", out)
	}
	for _, p := range []string{zero, zeroWithMeta} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s survived prune: %v", p, err)
		}
	}
	for _, p := range []string{withMsg, withTool, withResult, withCompaction, withGoal, withError, withElision, recent, empty, journaled} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("non-eligible %s was removed", p)
		}
	}
}

// M-10: any journal sidecar — including a dangling lock symlink — makes the
// session ineligible in both dry-run and real runs.
func TestPruneEmptySkipsLockOnlySidecar(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	locked := writeSessionFile(t, dir, "locked.jsonl", old, sessionHeaderEntry())
	if err := os.Symlink(filepath.Join(dir, "gone"), ChangesetLockPath(locked)); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	plain := writeSessionFile(t, dir, "plain.jsonl", old, sessionHeaderEntry())
	out, err := PruneEmpty(dir, 24*time.Hour, true)
	if err != nil || len(out) != 1 || out[0].Path != plain {
		t.Fatalf("dry run = %+v err=%v, want plain only", out, err)
	}
	out, err = PruneEmpty(dir, 24*time.Hour, false)
	if err != nil || len(out) != 1 || out[0].Path != plain {
		t.Fatalf("real run = %+v err=%v, want plain only", out, err)
	}
	if _, err := os.Lstat(locked); err != nil {
		t.Fatalf("sidecar-bearing session removed: %v", err)
	}
}

// L-12: the strict zero-turn scan rejects a real session on its first message
// line instead of buffering a huge trailing line, and requires a trailing
// newline.
func TestIsZeroTurnStrictStreamsAndRejectsTrailingGarbage(t *testing.T) {
	dir := t.TempDir()
	msg := writeSessionFile(t, dir, "msg.jsonl", time.Time{}, sessionHeaderEntry(),
		Entry{ID: "1", Type: TypeMessage, Message: testMessage("hi")})
	f, err := os.OpenFile(msg, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(strings.Repeat("x", 2<<20)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	rf, err := os.Open(msg)
	if err != nil {
		t.Fatal(err)
	}
	defer rf.Close()
	if ok, err := isZeroTurnStrict(rf); err != nil || ok {
		t.Fatalf("real session + huge trailing line = %v, %v; want false, nil", ok, err)
	}

	zeroPath := writeSessionFile(t, dir, "zero.jsonl", time.Time{}, sessionHeaderEntry(),
		Entry{ID: "m", Type: TypeModelChange, ModelChange: &ModelChange{Model: "p/m"}})
	zf, err := os.Open(zeroPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zf.Close()
	if ok, err := isZeroTurnStrict(zf); err != nil || !ok {
		t.Fatalf("valid zero-turn transcript = %v, %v; want true, nil", ok, err)
	}
	if err := os.WriteFile(zeroPath, []byte(strings.TrimRight(mustRead(t, zeroPath), "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	zf2, err := os.Open(zeroPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zf2.Close()
	if ok, err := isZeroTurnStrict(zf2); err != nil || ok {
		t.Fatalf("transcript without trailing newline = %v, %v; want false, nil", ok, err)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPruneEmptySessionsSkipsAnOpenSession(t *testing.T) {
	dir := t.TempDir()
	p := writeSessionFile(t, dir, "held.jsonl", time.Now().Add(-48*time.Hour), sessionHeaderEntry())
	w, _, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if outDry, derr := PruneEmpty(dir, 24*time.Hour, true); derr != nil || len(outDry) != 0 {
		t.Fatalf("dry run must skip an open session: out=%+v err=%v", outDry, derr)
	}
	out, err := PruneEmpty(dir, 24*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Fatalf("an open session must be skipped, removed %+v", out)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("held session file was removed: %v", err)
	}
	w.Close()
	if outDry, derr := PruneEmpty(dir, 24*time.Hour, true); derr != nil || len(outDry) != 1 {
		t.Fatalf("dry run after close must report the session: out=%+v err=%v", outDry, derr)
	}
	out, err = PruneEmpty(dir, 24*time.Hour, false)
	if err != nil || len(out) != 1 {
		t.Fatalf("after close: out=%+v err=%v", out, err)
	}
}

// A damaged transcript must never be pruned: ReadFile stops at the first
// corrupt line and returns only the valid prefix, which would make a session
// with real turns after the damage look like a zero-turn file.
func TestPruneEmptySkipsMalformedTranscripts(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	hdr, _ := json.Marshal(sessionHeaderEntry())
	msg, _ := json.Marshal(Entry{ID: "1", Type: TypeMessage, Message: testMessage("hi")})

	corrupt := filepath.Join(dir, "corrupt.jsonl")
	body := string(hdr) + "\n{\"broken\n" + string(msg) + "\n"
	if err := os.WriteFile(corrupt, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	truncated := filepath.Join(dir, "truncated.jsonl")
	if err := os.WriteFile(truncated, []byte(string(hdr)+"\n"+string(msg)), 0o600); err != nil { // no trailing newline
		t.Fatal(err)
	}
	blank := filepath.Join(dir, "blank.jsonl")
	if err := os.WriteFile(blank, []byte(string(hdr)+"\n\n"+string(msg)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{corrupt, truncated, blank} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	got, err := PruneEmpty(dir, 24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("dry-run reported malformed sessions as prunable: %+v", got)
	}
	got, err = PruneEmpty(dir, 24*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("malformed sessions were pruned: %+v", got)
	}
	for _, p := range []string{corrupt, truncated, blank} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("malformed transcript %s was removed: %v", p, err)
		}
	}
}

func TestPruneEmptyMissingDir(t *testing.T) {
	out, err := PruneEmpty(filepath.Join(t.TempDir(), "nope"), 24*time.Hour, false)
	if err != nil || len(out) != 0 {
		t.Fatalf("missing dir: out=%+v err=%v", out, err)
	}
}
