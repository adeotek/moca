package agent

// Second-process journal recovery (plan §4.2, P2b-2): resume appends exactly
// one factual result for an unanswered outer use that left journal evidence,
// reports confirmed/unknown/not-started rows, never re-executes a write, lets
// a committed result win once, refuses a journal it cannot own, and is
// idempotent across repeated resumes.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	if err := j.Begin(u.ID, session.ToolUseOrdinal(entries, u.ID), journalTargetsFor(), "codemode"); err != nil {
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
	for _, want := range []string{"Its file batch left a journal:", "0 of 3 targets confirmed landed", "3 not started", "No file was re-executed"} {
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
	if err := j.BeginLive(u.ID, session.ToolUseOrdinal(entries, u.ID), "codemode"); err != nil {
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
	for _, want := range []string{"Its live program left a journal:", "1 completed", "1 outcome unknown", "may have run", "No command was re-executed"} {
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
	if err := j.Begin(u.ID, session.ToolUseOrdinal(entries, u.ID), journalTargetsFor(), "codemode"); err != nil {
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

// P6b: the journal covers every mutating direct tool in every mode. These
// tests drive the off surface — write, edit, shell and mcp — through the same
// second-process resume the mode-on tests use, with the crash windows a killed
// process can leave: after begin (not started), after the effect (unknown),
// and after the record (confirmed). A torn final line is tolerated in each.

// startOff starts a mode-off session against the scripted provider.
func startOff(t *testing.T, s *scriptServer) *Agent {
	t.Helper()
	a, _, _ := startWith(t, s, 10, "", "")
	return a
}

func resumeOff(t *testing.T, a *Agent, s *scriptServer, path string) (*Agent, error) {
	t.Helper()
	return Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
}

func hexDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// crashOnDirectUse persists the outer tool_use for a direct tool and leaves
// the journal at the chosen phase, exactly as a killed process would: records
// on disk, no result entry, no terminal record. torn appends a partial final
// line, the crash window a write interrupted mid-record leaves.
func crashOnDirectUse(t *testing.T, a *Agent, name string, live bool, target session.JournalTarget, steps func(*session.Journal), torn bool) (string, string) {
	t.Helper()
	m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.append(session.Entry{Type: session.TypeToolUse,
		ToolUse: &session.ToolUse{MessageID: m.ID, Call: llm.ToolCall{ID: "call_0", Name: name}}})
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
	if live {
		err = j.BeginLive(u.ID, session.ToolUseOrdinal(entries, u.ID), name)
	} else {
		err = j.Begin(u.ID, session.ToolUseOrdinal(entries, u.ID), []session.JournalTarget{target}, name)
	}
	if err != nil {
		t.Fatal(err)
	}
	if steps != nil {
		steps(j)
	}
	if err := j.Close(); err != nil { // the crash: no finish, no retire
		t.Fatal(err)
	}
	if torn {
		f, err := os.OpenFile(session.ChangesetJournalPath(path), os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(`{"type":"rec`); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return path, u.ID
}

// resumeDirectCrash resumes, asserts exactly one factual receipt with the
// given phrases, that the evidence was retired, and that a repeated resume
// appends nothing more.
func resumeDirectCrash(t *testing.T, a *Agent, s *scriptServer, path, callID string, wants ...string) {
	t.Helper()
	if before := toolResultsFor(t, path, callID); len(before) != 0 {
		t.Fatalf("a crashed use already has %d results", len(before))
	}
	b, err := resumeOff(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	got := toolResultsFor(t, path, callID)
	if len(got) != 1 {
		t.Fatalf("results = %d, want exactly one factual receipt", len(got))
	}
	rc := got[0].ToolResult.Content
	for _, want := range wants {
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
	b.Session().Close()
	c, err := resumeOff(t, a, s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Session().Close()
	if got := toolResultsFor(t, path, callID); len(got) != 1 {
		t.Fatalf("a second resume appended another result: %d", len(got))
	}
}

func TestResumeJournalsAWriteCrashWindow(t *testing.T) {
	target := session.JournalTarget{Op: "create", Path: "a.txt", Absent: true, Bytes: 4, SHA256: hexDigest("new\n")}
	t.Run("begin only is not_started", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		note := filepath.Join(a.Workdir(), "a.txt")
		path, _ := crashOnDirectUse(t, a, "write", false, target, nil, false)
		resumeDirectCrash(t, a, s, path, "call_0", "Its write left a journal:", "0 of 1 targets confirmed landed", "1 not started", "No file was re-executed")
		if _, err := os.Stat(note); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("recovery re-executed the write")
		}
	})
	t.Run("intent without record is unknown and tolerates a torn tail", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		note := filepath.Join(a.Workdir(), "a.txt")
		path, _ := crashOnDirectUse(t, a, "write", false, target, func(j *session.Journal) {
			_ = j.Intent(session.JournalTarget{Op: "create", Path: "a.txt", Absent: true})
		}, true)
		// The effect may have landed: a sentinel stands in for its image and
		// recovery must not rewrite it.
		if err := os.WriteFile(note, []byte("landed-unrecorded\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		resumeDirectCrash(t, a, s, path, "call_0", "1 unknown", "- unknown: create a.txt", "No file was re-executed")
		if b, _ := os.ReadFile(note); string(b) != "landed-unrecorded\n" {
			t.Fatalf("recovery touched an unknown target: %q", b)
		}
	})
	t.Run("record is confirmed", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		note := filepath.Join(a.Workdir(), "a.txt")
		path, _ := crashOnDirectUse(t, a, "write", false, target, func(j *session.Journal) {
			_ = j.Intent(session.JournalTarget{Op: "create", Path: "a.txt", Absent: true})
			_ = j.Landed(target)
		}, false)
		if err := os.WriteFile(note, []byte("sentinel\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		resumeDirectCrash(t, a, s, path, "call_0", "1 of 1 targets confirmed landed", "- confirmed: create a.txt")
		if b, _ := os.ReadFile(note); string(b) != "sentinel\n" {
			t.Fatalf("recovery re-executed a confirmed write: %q", b)
		}
	})
}

func TestResumeJournalsAnEditCrashWindow(t *testing.T) {
	target := session.JournalTarget{Op: "edit", Path: "a.txt", Bytes: 4, SHA256: hexDigest("new\n"), Pre: hexDigest("old\n")}
	seed := func(t *testing.T, a *Agent, body string) string {
		t.Helper()
		p := filepath.Join(a.Workdir(), "a.txt")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Run("begin only is not_started", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		p := seed(t, a, "old\n")
		path, _ := crashOnDirectUse(t, a, "edit", false, target, nil, false)
		resumeDirectCrash(t, a, s, path, "call_0", "Its edit left a journal:", "0 of 1 targets confirmed landed", "1 not started")
		if b, _ := os.ReadFile(p); string(b) != "old\n" {
			t.Fatalf("recovery re-executed the edit: %q", b)
		}
	})
	t.Run("intent without record is unknown and tolerates a torn tail", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		p := seed(t, a, "old\n")
		path, _ := crashOnDirectUse(t, a, "edit", false, target, func(j *session.Journal) {
			_ = j.Intent(session.JournalTarget{Op: "edit", Path: "a.txt"})
		}, true)
		if err := os.WriteFile(p, []byte("maybe-new\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		resumeDirectCrash(t, a, s, path, "call_0", "1 unknown", "- unknown: edit a.txt")
		if b, _ := os.ReadFile(p); string(b) != "maybe-new\n" {
			t.Fatalf("recovery touched an unknown target: %q", b)
		}
	})
	t.Run("record is confirmed", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		p := seed(t, a, "old\n")
		path, _ := crashOnDirectUse(t, a, "edit", false, target, func(j *session.Journal) {
			_ = j.Intent(session.JournalTarget{Op: "edit", Path: "a.txt"})
			_ = j.Landed(target)
		}, false)
		resumeDirectCrash(t, a, s, path, "call_0", "1 of 1 targets confirmed landed", "- confirmed: edit a.txt")
		if b, _ := os.ReadFile(p); string(b) != "old\n" {
			t.Fatalf("recovery re-executed a confirmed edit: %q", b)
		}
	})
}

func TestResumeJournalsAShellCrashWindow(t *testing.T) {
	victim := func(t *testing.T, a *Agent) string { return filepath.Join(a.Workdir(), "victim.txt") }
	t.Run("begin only proves nothing was dispatched", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		path, _ := crashOnDirectUse(t, a, "shell", true, session.JournalTarget{}, nil, false)
		resumeDirectCrash(t, a, s, path, "call_0", "Its shell call left a journal with no effect intent", "no command was dispatched", "no effect intent", "nothing ran", "No command was re-executed")
		if _, err := os.Stat(victim(t, a)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("recovery ran the command")
		}
	})
	t.Run("intent without outcome is unknown and tolerates a torn tail", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		path, _ := crashOnDirectUse(t, a, "shell", true, session.JournalTarget{}, func(j *session.Journal) {
			_ = j.EffectIntent(session.JournalEffect{Seq: 1, Op: "shell"})
		}, true)
		resumeDirectCrash(t, a, s, path, "call_0", "Its shell call left a journal:", "1 outcome unknown", "may have run", "No command was re-executed")
		if _, err := os.Stat(victim(t, a)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("recovery ran the command")
		}
	})
	t.Run("completed outcome is confirmed", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		path, _ := crashOnDirectUse(t, a, "shell", true, session.JournalTarget{}, func(j *session.Journal) {
			_ = j.EffectIntent(session.JournalEffect{Seq: 1, Op: "shell"})
			_ = j.EffectOutcome(session.JournalEffect{Seq: 1, Op: "shell"}, "completed", "")
		}, false)
		resumeDirectCrash(t, a, s, path, "call_0", "1 completed", "- completed: shell (effect 1)")
		if _, err := os.Stat(victim(t, a)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("recovery re-executed a completed command")
		}
	})
}

func TestResumeJournalsAnMCPCrashWindow(t *testing.T) {
	t.Run("begin only proves nothing was dispatched", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		path, _ := crashOnDirectUse(t, a, "mcp", true, session.JournalTarget{}, nil, false)
		resumeDirectCrash(t, a, s, path, "call_0", "Its MCP call left a journal with no effect intent", "no MCP call was dispatched", "no effect intent", "nothing ran")
	})
	t.Run("intent without outcome is unknown and tolerates a torn tail", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		path, _ := crashOnDirectUse(t, a, "mcp", true, session.JournalTarget{}, func(j *session.Journal) {
			_ = j.EffectIntent(session.JournalEffect{Seq: 1, Op: "mcp"})
		}, true)
		resumeDirectCrash(t, a, s, path, "call_0", "Its MCP call left a journal:", "1 outcome unknown", "may have run", "No command was re-executed")
	})
	t.Run("completed outcome is confirmed", func(t *testing.T) {
		s := newScript(t)
		a := startOff(t, s)
		path, _ := crashOnDirectUse(t, a, "mcp", true, session.JournalTarget{}, func(j *session.Journal) {
			_ = j.EffectIntent(session.JournalEffect{Seq: 1, Op: "mcp"})
			_ = j.EffectOutcome(session.JournalEffect{Seq: 1, Op: "mcp"}, "completed", "")
		}, false)
		resumeDirectCrash(t, a, s, path, "call_0", "1 completed", "- completed: mcp (effect 1)")
	})
}

// The human notice names the interrupted call exactly as the receipt does: a
// direct shell call is reported as a shell call, never as a live program.
func TestRecoveredBatchWarningNamesTheInterruptedCall(t *testing.T) {
	cases := []struct {
		name string
		use  session.JournalUse
		want string
	}{
		{"shell", session.JournalUse{Tool: "shell", Live: true},
			"recovered an interrupted shell call: 0 commands completed, 0 refused, 0 not started, 0 outcome unknown — no command was retried"},
		{"mcp", session.JournalUse{Tool: "mcp", Live: true},
			"recovered an interrupted MCP call: 0 commands completed, 0 refused, 0 not started, 0 outcome unknown — no command was retried"},
		{"write", session.JournalUse{Tool: "write"},
			"recovered an interrupted write: 0 confirmed landed, 0 unknown, 0 not started — no write was retried"},
		{"edit", session.JournalUse{Tool: "edit"},
			"recovered an interrupted edit: 0 confirmed landed, 0 unknown, 0 not started — no write was retried"},
		{"codemode", session.JournalUse{Tool: "codemode", Live: true},
			"recovered an interrupted live program: 0 commands completed, 0 refused, 0 not started, 0 outcome unknown — no command was retried"},
		{"legacy-live", session.JournalUse{Live: true},
			"recovered an interrupted live program: 0 commands completed, 0 refused, 0 not started, 0 outcome unknown — no command was retried"},
		{"legacy-batch", session.JournalUse{},
			"recovered an interrupted file batch: 0 confirmed landed, 0 unknown, 0 not started — no write was retried"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := recoveredBatchWarning(tc.use); got != tc.want {
				t.Fatalf("warning = %q, want %q", got, tc.want)
			}
		})
	}
}

// The begin record's tool comes from the outer call name Agent.runTool was
// given, never from the ops: a direct write and a direct shell each name
// themselves, so a crash of either cannot be reported as a codemode construct.
func TestRunToolJournalNamesTheOuterCall(t *testing.T) {
	cases := []struct{ name, args string }{
		{"write", `{"path":"b.txt","content":"beta\n"}`},
		{"shell", `{"command":"ls"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newScript(t)
			a, _, _ := startTest(t, s, 10)
			defer a.Session().Close()
			m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
			if err != nil {
				t.Fatal(err)
			}
			call := llm.ToolCall{ID: "call_0", Name: tc.name, Input: json.RawMessage(tc.args)}
			use, err := a.append(session.Entry{Type: session.TypeToolUse,
				ToolUse: &session.ToolUse{MessageID: m.ID, Call: call}})
			if err != nil {
				t.Fatal(err)
			}
			r, j := a.runTool(context.Background(), call, use)
			if r.IsError {
				t.Fatalf("the %s call failed: %s", tc.name, r.Content)
			}
			if j == nil {
				t.Fatal("the mutating call opened no journal")
			}
			if recs := j.Records(); len(recs) == 0 || recs[0].Type != "begin" || recs[0].Tool != tc.name {
				t.Fatalf("begin record = %+v, want tool %q", recs, tc.name)
			}
			if err := a.resultWithJournal(call, r, j); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A resume of a crashed direct shell call emits the named notice, not the
// codemode-era "live program" line.
func TestResumeWarnsWithTheDirectCallName(t *testing.T) {
	s := newScript(t)
	a := startOff(t, s)
	path, _ := crashOnDirectUse(t, a, "shell", true, session.JournalTarget{}, func(j *session.Journal) {
		_ = j.EffectIntent(session.JournalEffect{Seq: 1, Op: "shell"})
	}, false)
	var got []string
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client(),
		Emit: func(e Event) {
			if w, ok := e.(Warning); ok && strings.HasPrefix(w.Text, "recovered an interrupted") {
				got = append(got, w.Text)
			}
		}}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	want := "recovered an interrupted shell call: 0 commands completed, 0 refused, 0 not started, 1 outcome unknown — no command was retried"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("warnings = %q, want exactly [%q]", got, want)
	}
}

// A read-only session — or one that was never prompted — opens no journal and
// takes no lock: laziness is what keeps the off surface's side-effect-free
// sessions looking exactly as they did.
func TestOffReadOnlySessionOpensNoJournal(t *testing.T) {
	s := newScript(t, toolTurn([2]string{"read", `{"path":"a.txt"}`}, [2]string{"ls", `{}`}), textTurn("done"))
	a, work, _ := startTest(t, s, 40)
	defer a.Session().Close()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "look"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{session.ChangesetJournalPath(a.Session().Path()), session.ChangesetLockPath(a.Session().Path())} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a read-only session grew %s: %v", p, err)
		}
	}
	// Never prompted: no run, no mutating call, no sidecar either.
	b := startOff(t, newScript(t))
	defer b.Session().Close()
	for _, p := range []string{session.ChangesetJournalPath(b.Session().Path()), session.ChangesetLockPath(b.Session().Path())} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("an unprompted session grew %s: %v", p, err)
		}
	}
}

// The first mutating direct call opens the sidecar before its effect and the
// fsynced result retires it: the journal is present while the command runs,
// gone once the result is durable.
func TestOffMutatingCallOpensTheJournalAtTheEffectAndRetiresIt(t *testing.T) {
	s := newScript(t)
	a, work, _ := startTest(t, s, 10)
	defer a.Session().Close()
	m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	// A read opens nothing.
	if _, j := a.runTool(context.Background(), llm.ToolCall{ID: "call_r", Name: "read",
		Input: json.RawMessage(`{"path":"a.txt"}`)}, session.Entry{}); j != nil {
		t.Fatal("a read call returned a journal handle")
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	journalPath := session.ChangesetJournalPath(a.Session().Path())
	call := llm.ToolCall{ID: "call_0", Name: "shell",
		Input: json.RawMessage(fmt.Sprintf(`{"command":"ls '%s' > seen.txt"}`, journalPath))}
	use, err := a.append(session.Entry{Type: session.TypeToolUse,
		ToolUse: &session.ToolUse{MessageID: m.ID, Call: call}})
	if err != nil {
		t.Fatal(err)
	}
	r, j := a.runTool(context.Background(), call, use)
	if j == nil || !j.Started() {
		t.Fatalf("the mutating call was not journaled: %+v", r)
	}
	if recs := j.Records(); len(recs) == 0 || recs[0].Type != "begin" || recs[0].Tool != "shell" {
		t.Fatalf("the begin record does not name the outer call: %+v", recs)
	}
	if _, err := os.Stat(journalPath); err != nil {
		t.Fatalf("the journal was not present during the effect: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "seen.txt")); !strings.Contains(string(b), ".changeset.journal") {
		t.Fatalf("the command did not see the journal sidecar: %q", b)
	}
	if err := a.resultWithJournal(call, r, j); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{journalPath, session.ChangesetLockPath(a.Session().Path())} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a durable result must retire %s: %v", p, err)
		}
	}
}

// A second owner of the journal is refused before the effect, and nothing is
// written: an unjournaled mutating call is never a fallback.
func TestOffMutatingCallRefusesAHeldJournal(t *testing.T) {
	s := newScript(t)
	a, work, _ := startTest(t, s, 10)
	defer a.Session().Close()
	m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	call := llm.ToolCall{ID: "call_0", Name: "write", Input: json.RawMessage(`{"path":"a.txt","content":"new\n"}`)}
	use, err := a.append(session.Entry{Type: session.TypeToolUse,
		ToolUse: &session.ToolUse{MessageID: m.ID, Call: call}})
	if err != nil {
		t.Fatal(err)
	}
	path := a.Session().Path()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	held, err := session.OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := held.Begin(use.ID, session.ToolUseOrdinal(entries, use.ID),
		[]session.JournalTarget{{Op: "create", Path: "held.txt", Absent: true, Bytes: 1, SHA256: hexDigest("x")}}, "write"); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(session.ChangesetJournalPath(path))
	if err != nil {
		t.Fatal(err)
	}
	r, j := a.runTool(context.Background(), call, use)
	if j != nil {
		t.Fatal("a held journal must not yield a handle")
	}
	for _, want := range []string{".changeset.lock", "another moca process", "not dispatched", "nothing was written"} {
		if !strings.Contains(r.Content, want) {
			t.Fatalf("refusal lacks %q: %s", want, r.Content)
		}
	}
	if _, err := os.Stat(filepath.Join(work, "a.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the refused write landed")
	}
	after, err := os.Stat(session.ChangesetJournalPath(path))
	if err != nil {
		t.Fatal(err)
	}
	if before.Size() != after.Size() {
		t.Fatalf("a refused mutating call wrote journal bytes: %d → %d", before.Size(), after.Size())
	}
}

// Delete removes a direct tool's sidecar and lock, idempotently.
func TestDeleteRemovesAnOffDirectJournalIdempotently(t *testing.T) {
	s := newScript(t)
	a := startOff(t, s)
	target := session.JournalTarget{Op: "create", Path: "a.txt", Absent: true, Bytes: 4, SHA256: hexDigest("new\n")}
	path, _ := crashOnDirectUse(t, a, "write", false, target, nil, false)
	if err := session.Delete(path); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, session.ChangesetJournalPath(path), session.ChangesetLockPath(path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("delete left %s: %v", p, err)
		}
	}
	if err := session.Delete(path); err != nil {
		t.Fatalf("a repeated delete must be a no-op: %v", err)
	}
}

// The off path's journaled result is persisted through AppendWithJournal: the
// entry is on disk before the evidence is retired, so a crash in that window
// cannot lose the receipt.
func TestOffResultWithJournalRetiresAfterTheDurableEntry(t *testing.T) {
	s := newScript(t)
	a := startOff(t, s)
	defer a.Session().Close()
	m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	call := llm.ToolCall{ID: "call_0", Name: "write"}
	use, err := a.append(session.Entry{Type: session.TypeToolUse,
		ToolUse: &session.ToolUse{MessageID: m.ID, Call: call}})
	if err != nil {
		t.Fatal(err)
	}
	path := a.Session().Path()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	target := session.JournalTarget{Op: "create", Path: "a.txt", Absent: true, Bytes: 4, SHA256: hexDigest("new\n")}
	if err := j.Begin(use.ID, session.ToolUseOrdinal(entries, use.ID), []session.JournalTarget{target}, "write"); err != nil {
		t.Fatal(err)
	}
	if err := j.Intent(session.JournalTarget{Op: "create", Path: "a.txt", Absent: true}); err != nil {
		t.Fatal(err)
	}
	if err := j.Landed(target); err != nil {
		t.Fatal(err)
	}
	if err := a.resultWithJournal(call, tools.Result{Content: "created a.txt"}, j); err != nil {
		t.Fatal(err)
	}
	got := toolResultsFor(t, path, "call_0")
	if len(got) != 1 || got[0].ToolResult.Content != "created a.txt" {
		t.Fatalf("results = %+v", got)
	}
	for _, p := range []string{session.ChangesetJournalPath(path), session.ChangesetLockPath(path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the durable result must retire %s: %v", p, err)
		}
	}
}

// The mcp tool's index reads change nothing, so they must not open a journal:
// a session that only searched the index leaves no sidecar, exactly like a read.
func TestMCPIndexReadsAreNotJournaled(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{`{"action":"search","query":"issue"}`, true},
		{`{"action":"describe","server":"s","tool":"t"}`, true},
		{`{"action":"call","server":"s","tool":"t"}`, false},
		{`{"server":"s","tool":"t"}`, false},
		{`not json`, false},
	}
	for _, tc := range cases {
		call := llm.ToolCall{Name: "mcp", Input: json.RawMessage(tc.in)}
		if got := mcpIndexRead(call); got != tc.want {
			t.Fatalf("%s: mcpIndexRead = %v, want %v", tc.in, got, tc.want)
		}
	}
	if mcpIndexRead(llm.ToolCall{Name: "read", Input: json.RawMessage(`{"action":"search"}`)}) {
		t.Fatal("a non-mcp tool was read as an index read")
	}
}

// L-11 (2): in codemode, a direct read-only `web` call must take the fast path
// without opening a changeset journal or creating lock/journal sidecars.
func TestCodemodeDirectWebCallSkipsJournal(t *testing.T) {
	s := newScript(t)
	a := startCodemode(t, s)
	defer a.Session().Close()
	m, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	call := llm.ToolCall{ID: "call_0", Name: "web", Input: json.RawMessage(`{"action":"fetch","url":"not-a-valid-url"}`)}
	use, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID, Call: call}})
	if err != nil {
		t.Fatal(err)
	}
	_, j := a.runTool(context.Background(), call, use)
	if j != nil {
		_ = j.Close()
		t.Fatal("direct web call in codemode must not open a changeset journal")
	}
	path := a.Session().Path()
	for _, p := range []string{session.ChangesetJournalPath(path), session.ChangesetLockPath(path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("direct web call in codemode created sidecar %s: %v", p, err)
		}
	}
}
