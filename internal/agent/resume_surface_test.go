package agent

// Phase 3B resume policy for legacy codemode transcripts: the ordinary 8-tool
// surface ("" — pre-upgrade sessions, including Branch 3C transcripts carrying
// ignored codemode_toggle entries) resumes; the retired surfaces, unknown
// revisions and raw donor-keyed headers are refused before the file or its
// journal is touched.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
)

// rewriteHeaderLine injects raw JSON into the session header's first line.
func rewriteHeaderLine(t *testing.T, path, inject string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(b), "\n", 2)
	if !strings.Contains(lines[0], `"workdir":`) {
		t.Fatalf("no header workdir in the first line: %.200s", lines[0])
	}
	lines[0] = strings.Replace(lines[0], `"workdir":`, inject+`,"workdir":`, 1)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// journaledLegacySession writes a session with one unanswered write tool_use
// and a crash journal holding evidence for it. A refused resume must leave
// both files byte-identical: no repair entry, no journal reconciliation.
func journaledLegacySession(t *testing.T, hdr session.Header) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	hdr.Workdir = dir
	w, err := session.Create(dir, hdr, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.Append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := w.Append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: m.ID,
		Call:      llm.ToolCall{ID: "call_0", Name: "write", Input: json.RawMessage(`{"path":"a.txt","content":"x"}`)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path = w.Path()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	target := session.JournalTarget{Op: "create", Path: "a.txt", Absent: true, Bytes: 1, SHA256: strings.Repeat("a", 64)}
	if err := j.Begin(u.ID, session.ToolUseOrdinal(entries, u.ID), []session.JournalTarget{target}, "write"); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

// assertRefusedUntouched checks the refusal error, the error text and that
// neither the transcript nor its journal changed.
func assertRefusedUntouched(t *testing.T, dir, path string, wants ...string) error {
	t.Helper()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := session.ChangesetJournalPath(path)
	jBefore, jerr := os.ReadFile(journalPath)
	if jerr != nil {
		t.Fatalf("journal evidence missing: %v", jerr)
	}
	_, err = Resume(StartOptions{Workdir: dir}, path)
	if err == nil {
		t.Fatal("a legacy codemode session must be refused")
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("resume error lacks %q: %v", want, err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused resume must not change the session file")
	}
	jAfter, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("a refused resume removed the journal: %v", err)
	}
	if string(jBefore) != string(jAfter) {
		t.Fatal("a refused resume reconciled the journal")
	}
	return err
}

func TestResumeRefusesRetiredCodemodeSurfaces(t *testing.T) {
	for _, surface := range []string{"exclusive-surface/1", "mixed-stage-surface/1"} {
		t.Run(surface, func(t *testing.T) {
			dir, path := journaledLegacySession(t, session.Header{CodemodeSurface: surface})
			assertRefusedUntouched(t, dir, path, `froze the retired codemode surface "`+surface+`"`, "codemode has been removed")
		})
	}
}

func TestResumeRefusesUnknownCodemodeSurface(t *testing.T) {
	dir, path := journaledLegacySession(t, session.Header{CodemodeSurface: "exclusive-surface/2"})
	assertRefusedUntouched(t, dir, path, `froze codemode surface "exclusive-surface/2"`, "codemode has been removed")
}

func TestResumeRefusesDonorCodemodeHeaderKeys(t *testing.T) {
	for _, inject := range []string{`"codemode":{}`, `"codemodeNetwork":false`, `"codemodeExposure":"transport"`, `"codemodeEdits":true`} {
		t.Run(inject, func(t *testing.T) {
			dir, path := journaledLegacySession(t, session.Header{})
			rewriteHeaderLine(t, path, inject)
			assertRefusedUntouched(t, dir, path, "donor-marked codemode session", "build that wrote it")
		})
	}
}

// The ordinary surface resumes: a session that carries ignored legacy
// codemode_toggle entries (Branch 3C transcripts without a frozen surface) is
// a pre-upgrade 8-tool session and resumes with the eight frozen tools.
func TestResumeAcceptsLegacyToggleTranscript(t *testing.T) {
	s := newScript(t, textTurn("ok"), textTurn("second"))
	a, work, _ := startWith(t, s, 10, "", "")
	path, cfg := a.Session().Path(), a.opts.Config
	stored := a.opts.System
	if err := a.Session().Close(); err != nil {
		t.Fatal(err)
	}
	w, _, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		if _, err := w.Append(session.Entry{Type: session.TypeCodemodeToggle,
			CodemodeToggle: &session.CodemodeToggle{On: on}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := Resume(StartOptions{Config: cfg, Workdir: work, HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatalf("a legacy toggle transcript must resume: %v", err)
	}
	defer b.Session().Close()
	specs := b.opts.Tools.Specs()
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp"}
	if len(specs) != len(want) {
		t.Fatalf("resumed run declared %d tools, want %d: %v", len(specs), len(want), specs)
	}
	for i, n := range want {
		if specs[i].Name != n {
			t.Fatalf("declared[%d] = %q, want %q", i, specs[i].Name, n)
		}
	}
	if b.opts.System != stored {
		t.Fatal("a same-surface resume must reuse the stored prompt verbatim")
	}
	if _, err := os.Stat(filepath.Join(work, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("resume must not execute anything: %v", err)
	}
}
