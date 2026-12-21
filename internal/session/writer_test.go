package session

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/llm"
)

func TestCreateAppendRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	w, err := Create(dir, Header{Workdir: "/w", Model: "a/b", SystemPrompt: "SYS"}, Slug("Fix the failing TestFoo in pkg/x, please!"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`/\d{4}-\d{2}-\d{2}-fix-the-failing-testfoo-in-[0-9a-f]{8}\.jsonl$`).MatchString(w.Path()) {
		t.Fatal(w.Path())
	}
	e1, _ := w.Append(Entry{Type: TypeMessage, Message: &llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "hi"}}}})
	e2, _ := w.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "x"}})
	w.Close()
	if e2.ParentID != e1.ID || e1.ParentID == "" || e1.Time.IsZero() {
		t.Fatal("chain")
	}
	got, err := ReadFile(w.Path())
	if err != nil || len(got) != 3 || got[0].Type != TypeSession || got[0].Session.SystemPrompt != "SYS" {
		t.Fatalf("%+v %v", got, err)
	}
	fi, _ := os.Stat(w.Path())
	di, _ := os.Stat(dir)
	if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
		t.Fatal("modes")
	}
	w2, entries, err := Open(w.Path())
	if err != nil || len(entries) != 3 {
		t.Fatal(err)
	}
	e3, _ := w2.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "y"}})
	if e3.ParentID != e2.ID {
		t.Fatal("Open continues the chain")
	}
	_ = time.Now
}

// TestCreateLazyLeavesNoFile: a deferred session that never gets a prompt is
// an id and a path, nothing more (§8) — no file, no lock, and no sessions dir
// on a machine that never ran a prompt.
func TestCreateLazyLeavesNoFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	w, err := CreateLazy(dir, Header{Workdir: "/w", Model: "a/b"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	if w.Created() {
		t.Fatal("CreateLazy must not create the file")
	}
	if _, err := os.Stat(w.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the file must not exist: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the sessions dir must not exist yet: %v", err)
	}
	if !regexp.MustCompile(`/\d{4}-\d{2}-\d{2}-s-[0-9a-f]{8}\.jsonl$`).MatchString(w.Path()) {
		t.Fatalf("path: %q", w.Path())
	}
	if err := w.Close(); err != nil {
		t.Fatalf("closing a session that never wrote must be a no-op: %v", err)
	}
	if _, err := os.Stat(w.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Close must not create the file")
	}
}

// TestLazyWriterMaterializesOnTheFirstTurn: a model or mode switch before the
// first prompt is buffered, not written; the first message creates the file
// with the header, the buffered entry and itself, in order and chained, so the
// transcript reads the same as a prompt-first start.
func TestLazyWriterMaterializesOnTheFirstTurn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	w, err := CreateLazy(dir, Header{Workdir: "/w", Model: "a/b", SystemPrompt: "SYS"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	mc, err := w.Append(Entry{Type: TypeModelChange, ModelChange: &ModelChange{Model: "a/b", Effort: "high"}})
	if err != nil {
		t.Fatal(err)
	}
	if w.Created() {
		t.Fatal("a pre-conversation entry must not create the session")
	}
	msg, err := w.Append(Entry{Type: TypeMessage, Message: &llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "hi"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !w.Created() {
		t.Fatal("the first message must create the session")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFile(w.Path())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Type != TypeSession || got[1].Type != TypeModelChange || got[2].Type != TypeMessage {
		t.Fatalf("entries: %+v", got)
	}
	if got[0].Session.SystemPrompt != "SYS" || got[1].ID != mc.ID || got[2].ID != msg.ID {
		t.Fatalf("ids/header: %+v", got)
	}
	if got[1].ParentID != got[0].ID || got[2].ParentID != got[1].ID {
		t.Fatalf("chain: %q → %q → %q", got[0].ID, got[1].ParentID, got[2].ParentID)
	}
	// The file the lazy writer created is a session the rest of the package
	// reads: Find locates it by its id8 and the header's workdir.
	if _, err := Find(dir, w.ID8(), "/w"); err != nil {
		t.Fatalf("Find: %v", err)
	}
}

func TestSlug(t *testing.T) {
	if Slug("") != "session" || Slug("!!!") != "session" || Slug("Héllo Wörld") != "h-llo-w-rld" {
		t.Fatal(Slug("Héllo Wörld"))
	}
}

func TestOpenTrimsCrashTruncatedLastLine(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	w, err := Create(dir, Header{Workdir: "/w", Model: "a/b"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	w.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "one"}})
	path := w.Path()
	w.Close()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"id":"partial","type":"error","err`) // crash mid-write
	f.Close()

	w2, entries, err := Open(path)
	if err != nil || len(entries) != 2 {
		t.Fatalf("open after a truncated line: %v, %d entries", err, len(entries))
	}
	if _, err := w2.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "two"}}); err != nil {
		t.Fatal(err)
	}
	w2.Close()
	got, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2].Error == nil || got[2].Error.Message != "two" {
		t.Fatalf("the entry appended after repair is lost: %d entries", len(got))
	}
}

func TestOpenKeepsCompleteLineWithoutNewline(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	w, err := Create(dir, Header{Workdir: "/w", Model: "a/b"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	w.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "one"}})
	path := w.Path()
	w.Close()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, fi.Size()-1); err != nil { // drop the final newline only
		t.Fatal(err)
	}
	w2, entries, err := Open(path)
	if err != nil || len(entries) != 2 {
		t.Fatalf("open: %v, %d entries", err, len(entries))
	}
	if _, err := w2.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "two"}}); err != nil {
		t.Fatal(err)
	}
	w2.Close()
	got, err := ReadFile(path)
	if err != nil || len(got) != 3 || got[2].Error.Message != "two" {
		t.Fatalf("complete last line must survive: %v, %d entries", err, len(got))
	}
}

// Two writers on one file would interleave histories, and a resume would
// repair the other process's in-flight tool calls: Open must refuse while the
// file is held, and work again once the holder closes.
func TestOpenRefusesWhileAnotherWriterHoldsTheFile(t *testing.T) {
	if !lockSupported {
		t.Skip("no advisory file locks on this platform")
	}
	w, err := Create(t.TempDir(), Header{Workdir: "/w"}, "lock")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(w.Path())
	if _, _, err := Open(w.Path()); !errors.Is(err, ErrInUse) {
		t.Fatalf("second writer must be refused: %v", err)
	}
	if after, _ := os.ReadFile(w.Path()); string(after) != string(before) {
		t.Fatal("a refused Open must not touch the file")
	}
	w.Close()
	w2, _, err := Open(w.Path())
	if err != nil {
		t.Fatalf("lock must be released by Close: %v", err)
	}
	w2.Close()
}

// Sync is the transcript's durability seam: the journal's begin record names a
// persisted tool_use entry, so that entry must reach disk before the record
// exists. A writer with no file yet has nothing to sync.
func TestWriterSyncUsesTheDurabilitySeam(t *testing.T) {
	old := writerSync
	calls := 0
	writerSync = func(f *os.File) error { calls++; return nil }
	defer func() { writerSync = old }()

	w, err := Create(t.TempDir(), Header{Workdir: "/w"}, "sync")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Sync(); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if calls != 1 {
		t.Fatalf("Sync called the durability seam %d times, want 1", calls)
	}
	lazy, err := CreateLazy(t.TempDir(), Header{Workdir: "/w"}, "lazy")
	if err != nil {
		t.Fatal(err)
	}
	if err := lazy.Sync(); err != nil || calls != 1 {
		t.Fatalf("a deferred writer has nothing to sync: err=%v calls=%d", err, calls)
	}
}

// M-25: trimPartialLine must require a valid Entry object with a non-empty Type
// rather than bare json.Valid, so non-object JSON tails ("123", "true", "\"x\"",
// "{}") are truncated instead of poisoning ReadFile for all future appends.
func TestTrimPartialLineTruncatesNonEntryJSONTails(t *testing.T) {
	for _, tail := range []string{"123", "true", `"x"`, "{}", `{"id":"1"}`} {
		t.Run(tail, func(t *testing.T) {
			dir := t.TempDir()
			w, err := Create(dir, Header{Workdir: "/w", Model: "a/b"}, "trim")
			if err != nil {
				t.Fatal(err)
			}
			path := w.Path()
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString(tail); err != nil {
				f.Close()
				t.Fatal(err)
			}
			f.Close()

			w2, entries, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Type != TypeSession {
				w2.Close()
				t.Fatalf("before append: entries=%+v", entries)
			}
			if _, err := w2.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "after"}}); err != nil {
				w2.Close()
				t.Fatal(err)
			}
			w2.Close()

			got, err := ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 || got[1].Type != TypeError || got[1].Error.Message != "after" {
				t.Fatalf("tail %q hid subsequent entries: %+v", tail, got)
			}
		})
	}
}

// preConversation metadata: a codemode toggle before the first prompt is
// buffered like a model/mode switch — it does not materialize a deferred
// session — and LatestCodemodeToggle reads the newest entry in order.
func TestCodemodeToggleEntryIsPreConversationMetadata(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	w, err := CreateLazy(dir, Header{Workdir: "/w", Model: "a/b"}, "tog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Append(Entry{Type: TypeCodemodeToggle, CodemodeToggle: &CodemodeToggle{On: true}}); err != nil {
		t.Fatal(err)
	}
	if w.Created() {
		t.Fatal("a codemode_toggle entry must not materialize a deferred session")
	}
	msg, err := w.Append(Entry{Type: TypeMessage, Message: &llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "hi"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !w.Created() {
		t.Fatal("the first message must create the session")
	}
	if _, err := w.Append(Entry{Type: TypeCodemodeToggle, CodemodeToggle: &CodemodeToggle{On: false}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFile(w.Path())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Type != TypeSession || got[1].Type != TypeCodemodeToggle || got[2].ID != msg.ID || got[3].Type != TypeCodemodeToggle {
		t.Fatalf("entries: %+v", got)
	}
	if on, ok := LatestCodemodeToggle(got); !ok || on {
		t.Fatalf("LatestCodemodeToggle = %v/%v, want the latest (off) toggle", on, ok)
	}
	if on, ok := LatestCodemodeToggle(got[:2]); !ok || !on {
		t.Fatalf("LatestCodemodeToggle over the prefix = %v/%v, want on", on, ok)
	}
	if _, ok := LatestCodemodeToggle(nil); ok {
		t.Fatal("no entries must report ok=false")
	}
}

// L-18: Writer.Close must clear w.f so double Close is a safe no-op and
// subsequent Append calls fail with ErrClosed instead of re-materializing.
func TestWriterCloseIsIdempotentAndRejectsAppend(t *testing.T) {
	w, err := Create(t.TempDir(), Header{Workdir: "/w", Model: "a/b"}, "close")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("second Close must be a no-op: %v", err)
	}
	if !w.Created() {
		t.Fatal("Created() must stay true after closing a materialized session")
	}
	if _, err := w.Append(Entry{Type: TypeError, Error: &ErrorInfo{Message: "late"}}); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Append after Close = %v, want ErrClosed", err)
	}
}
