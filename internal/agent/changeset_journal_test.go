package agent

// Second-process journal recovery (plan §4.2, P2b-2): resume appends exactly
// one factual result for an unanswered outer use that left journal evidence,
// reports confirmed/unknown/not-started rows, never re-executes a write, lets
// a committed result win once, refuses a journal it cannot own, and is
// idempotent across repeated resumes.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// startCodemode starts a mode-on session against the scripted provider.
func startCodemode(t *testing.T, s *scriptServer) *Agent {
	t.Helper()
	a, _, _ := startWith(t, s, 10, `"codemode":{"mode":"on"}`, "")
	return a
}

func journalTargetsFor() []session.JournalTarget {
	return []session.JournalTarget{
		{Op: "create", Path: "a.txt", Absent: true, Bytes: 4, SHA256: strings.Repeat("a", 64)},
		{Op: "create", Path: "b.txt", Absent: true, Bytes: 4, SHA256: strings.Repeat("b", 64)},
		{Op: "create", Path: "c.txt", Absent: true, Bytes: 4, SHA256: strings.Repeat("c", 64)},
	}
}

// crashOnUse persists the outer tool_use and leaves the journal at the chosen
// phase, exactly as a killed process would: records on disk, no result entry,
// no terminal record. It returns the transcript path and the use entry id.
func crashOnUse(t *testing.T, a *Agent, steps func(*session.Journal)) (string, string) {
	t.Helper()
	m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.append(session.Entry{Type: session.TypeToolUse,
		ToolUse: &session.ToolUse{MessageID: m.ID, Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}})
	if err != nil {
		t.Fatal(err)
	}
	path := a.Session().Path()
	a.Session().Close()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Begin(u.ID, session.ToolUseOrdinal(entries, u.ID), journalTargetsFor()); err != nil {
		t.Fatal(err)
	}
	if steps != nil {
		steps(j)
	}
	if err := j.Close(); err != nil { // the crash: no finish, no retire
		t.Fatal(err)
	}
	return path, u.ID
}

func resumeCodemode(t *testing.T, a *Agent, s *scriptServer, path string) (*Agent, error) {
	t.Helper()
	return Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
}

func toolResultsFor(t *testing.T, path, callID string) []session.Entry {
	t.Helper()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []session.Entry
	for _, e := range entries {
		if e.Type == session.TypeToolResult && e.ToolResult != nil && e.ToolResult.CallID == callID {
			out = append(out, e)
		}
	}
	return out
}

// A crash after begin and before any write is not "untouched": every row is
// not started, one factual result is appended, nothing is re-executed, and a
// second resume appends nothing more.
func TestResumeJournalsABeginOnlyBatchAsNotStarted(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	note := filepath.Join(a.Workdir(), "note.txt")
	if err := os.WriteFile(note, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path, _ := crashOnUse(t, a, nil)

	b, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 1 {
		t.Fatalf("results = %d, want exactly one factual receipt", len(got))
	}
	rc := got[0].ToolResult.Content
	for _, want := range []string{"0 of 3 targets confirmed landed", "3 not started", "No file was re-executed"} {
		if !strings.Contains(rc, want) {
			t.Fatalf("receipt lacks %q: %s", want, rc)
		}
	}
	if !got[0].ToolResult.IsError {
		t.Fatal("a crash receipt must read as an error, never a success")
	}
	if b, err := os.ReadFile(note); err != nil || string(b) != "old\n" {
		t.Fatalf("recovery must not re-execute anything: %q / %v", b, err)
	}
	if _, err := os.Stat(session.ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the reconciled journal must be retired: %v", err)
	}
	// Repeated resume: one result, not two.
	b.Session().Close()
	c, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Session().Close()
	if got := toolResultsFor(t, path, "call_0"); len(got) != 1 {
		t.Fatalf("a second resume appended another result: %d", len(got))
	}
}

// A disk change whose record was lost is unknown, never "untouched"; the
// following targets are not started, and recovery writes nothing.
func TestResumeJournalsALostRecordAsUnknown(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	path, _ := crashOnUse(t, a, func(j *session.Journal) {
		_ = j.Intent(session.JournalTarget{Op: "create", Path: "a.txt", Absent: true})
		_ = j.Landed(journalTargetsFor()[0])
		_ = j.Intent(session.JournalTarget{Op: "create", Path: "b.txt", Absent: true})
	})
	// a.txt is on disk (its record landed); b.txt may have landed too: the
	// journal cannot prove it either way, so the row must be unknown.
	if err := os.WriteFile(filepath.Join(a.Workdir(), "a.txt"), []byte("aaaa"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 1 {
		t.Fatalf("results = %d", len(got))
	}
	rc := got[0].ToolResult.Content
	for _, want := range []string{"1 of 3 targets confirmed landed", "1 unknown", "- unknown: create b.txt", "- not started: create c.txt"} {
		if !strings.Contains(rc, want) {
			t.Fatalf("receipt lacks %q: %s\n%s", want, rc, got[0].ToolResult.Content)
		}
	}
	if _, err := os.Stat(filepath.Join(a.Workdir(), "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("recovery must not create a file for an unknown row")
	}
}

// A committed result wins once: the journal is retired without a second
// result on the same occurrence.
func TestResumeKeepsACommittedResultOnce(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	path, _ := crashOnUse(t, a, func(j *session.Journal) {
		_ = j.Intent(session.JournalTarget{Op: "create", Path: "a.txt", Absent: true})
		_ = j.Landed(journalTargetsFor()[0])
	})
	w, _, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Append(session.Entry{Type: session.TypeToolResult,
		ToolResult: &llm.ToolResult{CallID: "call_0", Content: "committed receipt"}}); err != nil {
		t.Fatal(err)
	}
	w.Close()
	b, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 1 || got[0].ToolResult.Content != "committed receipt" {
		t.Fatalf("results = %+v, want the committed one only", got)
	}
	if _, err := os.Stat(session.ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the finished journal must be retired: %v", err)
	}
}

// crashOnLiveUse is crashOnUse for a live program: a live begin (no file
// targets), the chosen effect phases, no result and no terminal record.
func crashOnLiveUse(t *testing.T, a *Agent, steps func(*session.Journal)) (string, string) {
	t.Helper()
	m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.append(session.Entry{Type: session.TypeToolUse,
		ToolUse: &session.ToolUse{MessageID: m.ID, Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}})
	if err != nil {
		t.Fatal(err)
	}
	path := a.Session().Path()
	a.Session().Close()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.BeginLive(u.ID, session.ToolUseOrdinal(entries, u.ID)); err != nil {
		t.Fatal(err)
	}
	if steps != nil {
		steps(j)
	}
	if err := j.Close(); err != nil { // the crash: no finish, no retire
		t.Fatal(err)
	}
	return path, u.ID
}

// A live command's intent with no outcome may have run: resume appends one
// factual result that says so and never re-executes it.
func TestResumeJournalsALiveEffectAsUnknown(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	path, _ := crashOnLiveUse(t, a, func(j *session.Journal) {
		_ = j.EffectIntent(session.JournalEffect{Seq: 1, Op: "shell"})
		_ = j.EffectOutcome(session.JournalEffect{Seq: 1, Op: "shell"}, "completed", "")
		_ = j.EffectIntent(session.JournalEffect{Seq: 2, Op: "shell"})
	})
	b, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 1 {
		t.Fatalf("results = %d, want exactly one factual receipt", len(got))
	}
	rc := got[0].ToolResult.Content
	for _, want := range []string{"1 completed", "1 outcome unknown", "may have run", "No command was re-executed"} {
		if !strings.Contains(rc, want) {
			t.Fatalf("receipt lacks %q: %s", want, rc)
		}
	}
	if !got[0].ToolResult.IsError {
		t.Fatal("a crash receipt must read as an error, never a success")
	}
	if _, err := os.Stat(session.ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the reconciled journal must be retired: %v", err)
	}
	// Repeated resume stays idempotent: still one receipt.
	b.Session().Close()
	c, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Session().Close()
	if got := toolResultsFor(t, path, "call_0"); len(got) != 1 {
		t.Fatalf("a second resume appended another result: %d", len(got))
	}
}

// A missing journal is clean: the ordinary Interrupted repair answers the use
// and no sidecar appears.
func TestResumeWithoutAJournalIsClean(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	// The start-time ownership probe leaves no sidecar behind.
	if _, err := os.Stat(session.ChangesetLockPath(a.Session().Path())); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a read-only on session grew a lock sidecar: %v", err)
	}
	m, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID,
		Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}}); err != nil {
		t.Fatal(err)
	}
	path := a.Session().Path()
	a.Session().Close()
	b, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 1 || got[0].ToolResult.Content != session.Interrupted {
		t.Fatalf("results = %+v, want the generic interrupted repair", got)
	}
	if _, err := os.Stat(session.ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a session without a batch must not grow a journal")
	}
}

// A journal held by another process is evidence this resume cannot own: it
// refuses before repairing, and appends nothing.
func TestResumeRefusesAHeldJournal(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	path, _ := crashOnUse(t, a, nil)
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	before, _ := session.ReadFile(path)
	_, err = resumeCodemode(t, a, s, path)
	if !errors.Is(err, session.ErrJournalHeld) {
		t.Fatalf("resume = %v, want ErrJournalHeld", err)
	}
	after, _ := session.ReadFile(path)
	if len(after) != len(before) {
		t.Fatalf("a refused resume appended entries: %d → %d", len(before), len(after))
	}
}

// Reused provider call ids pair by occurrence: the answered first turn does
// not hide the unanswered second one.
func TestResumeRepairsByOccurrence(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	m1, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m1.ID,
		Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{CallID: "call_0", Content: "first answer"}}); err != nil {
		t.Fatal(err)
	}
	m2, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m2.ID,
		Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}}); err != nil {
		t.Fatal(err)
	}
	path := a.Session().Path()
	a.Session().Close()
	b, err := resumeCodemode(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 2 {
		t.Fatalf("results = %d, want the committed one plus exactly one repair", len(got))
	}
	if got[0].ToolResult.Content != "first answer" || got[1].ToolResult.Content != session.Interrupted {
		t.Fatalf("results = %+v", got)
	}
}

// The live path uses the fsynced append: the result entry is on disk and the
// journal is retired only afterwards.
func TestOnModeResultIsSyncedThenRetired(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	m, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	u, _ := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID,
		Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}})
	path := a.Session().Path()
	entries, _ := session.ReadFile(path)
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Begin(u.ID, session.ToolUseOrdinal(entries, u.ID), journalTargetsFor()); err != nil {
		t.Fatal(err)
	}
	if err := a.resultWithJournal(llm.ToolCall{ID: "call_0", Name: "codemode"}, tools.Result{Content: "done"}, j); err != nil {
		t.Fatal(err)
	}
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 1 || got[0].ToolResult.Content != "done" {
		t.Fatalf("results = %+v", got)
	}
	if _, err := os.Stat(session.ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the journal survives a completed result: %v", err)
	}
}
