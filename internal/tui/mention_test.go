package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMentionQuery(t *testing.T) {
	cases := []struct {
		buf   string
		caret int // -1 = end of buffer
		q     string
		start int
		ok    bool
	}{
		{"@", -1, "", 0, true},
		{"look at @int", -1, "int", 8, true},
		{"line one\n@src/a", -1, "src/a", 9, true},
		{"mail me@example.com", -1, "", 0, false}, // the @ must start the word
		{"done @a.go ", -1, "", 0, false},         // the word is finished
		{"plain", -1, "", 0, false},
		{"", -1, "", 0, false},
		// The caret is the gate (Task 5 row 11): a trailing mention does not
		// open a list while the caret is elsewhere, and a mention typed
		// mid-sentence stays completable.
		{"see @a done", 6, "a", 4, true},
		{"see @a done", -1, "", 0, false},
		{"see @a done", 2, "", 0, false},
		{"see @a done", 4, "", 0, false}, // caret before the @
		{"x @ab", 3, "", 2, true},        // caret just after the @
	}
	for _, c := range cases {
		caret := c.caret
		if caret < 0 {
			caret = len(c.buf)
		}
		if q, start, ok := mentionQuery(c.buf, caret); q != c.q || start != c.start || ok != c.ok {
			t.Errorf("mentionQuery(%q,%d) = %q,%d,%v want %q,%d,%v", c.buf, caret, q, start, ok, c.q, c.start, c.ok)
		}
	}
}

// The `@` list follows the caret, not the draft's last word (Task 5 row 11):
// a mention that merely ends the draft opens nothing while the caret edits
// earlier text, and a mention typed mid-sentence opens while the caret is in
// it — completing there leaves the rest of the sentence alone.
func TestMentionGatesOnTheCaret(t *testing.T) {
	m := newTestModel()
	m.files = []string{"pkg/util.go"}
	m.input.SetBuffer("see @pkg/util.go and more")
	m.syncTextarea()
	// The caret at the end of the draft: the last word is not a mention.
	if d := m.dropdown(); d != nil {
		t.Fatalf("a trailing mention must not open a list from another caret: %+v", d)
	}
	// The caret inside the mention: the list opens for that fragment.
	m.ta.SetCursorColumn(len("see @pkg"))
	if d := m.dropdown(); d == nil || !d.mention || d.word != "pkg" || d.start != 4 {
		t.Fatalf("a mention under the caret must open: %+v", d)
	}
	m.Update(key("tab"))
	if got := m.input.Buffer(); got != "see @pkg/util.go and more" {
		t.Fatalf("completing mid-sentence must keep the rest: %q", got)
	}
	// An email address is still never a mention, wherever the caret is.
	m2 := newTestModel()
	m2.files = []string{"example.com"}
	m2.input.SetBuffer("mail bob@example.com")
	m2.syncTextarea()
	m2.ta.SetCursorColumn(len("mail bob@exam"))
	if d := m2.dropdown(); d != nil {
		t.Fatalf("an email address must not open the list: %+v", d)
	}
}

func TestMentionRanking(t *testing.T) {
	files := []string{"internal/tui/app.go", "app.go", "docs/app.md", "internal/tui/dropdown.go", "cmd/moca/main.go", "internal/application/x.go"}
	names := func(q string) []string {
		var out []string
		for _, it := range mentionMatches(files, q) {
			out = append(out, it.name)
		}
		return out
	}
	// basename prefix beats path substring; shallower first among equals.
	got := names("app")
	if got[0] != "app.go" || got[1] != "docs/app.md" || got[2] != "internal/tui/app.go" || got[3] != "internal/application/x.go" {
		t.Fatalf("ranking: %v", got)
	}
	if got := names("tui/dr"); len(got) != 1 || got[0] != "internal/tui/dropdown.go" {
		t.Fatalf("path fragment: %v", got)
	}
	if got := names("zzz"); len(got) != 0 {
		t.Fatalf("no match: %v", got)
	}
	if got := names(""); len(got) != len(files) || got[0] != "app.go" {
		t.Fatalf("bare @ lists shallow files first: %v", got)
	}
}

func TestMentionCompletionFlow(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"main.go", "pkg/util.go", "pkg/util_test.go", ".git/config"} {
		p := filepath.Join(dir, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o644)
	}
	m := newTestModel()
	m.opts.Start.Workdir = dir
	// The first @ starts the index walk (the runtime would run the returned
	// command; the test runs it by hand and delivers the result).
	typeText(m, "see @ut")
	if !m.filesLoading {
		t.Fatal("typing @ starts the index walk")
	}
	if m.dropdown() != nil {
		t.Fatal("no dropdown until the index is loaded")
	}
	m.filesLoading = false
	load := m.maybeLoadFiles()
	if load == nil {
		t.Fatal("a load command")
	}
	m.Update(load())
	d := m.dropdown()
	if d == nil || !d.mention || len(d.items) != 2 || d.items[0].name != "pkg/util.go" {
		t.Fatalf("mention items: %+v", d)
	}
	for _, it := range d.items {
		if strings.HasPrefix(it.name, ".git") {
			t.Fatal("dot-directories are not offered")
		}
	}
	// enter inserts the path (never sends) and ends the word.
	_, c := m.Update(key("enter"))
	if m.running || c != nil && printed(c) != "" {
		t.Fatalf("enter must not send while a mention list is open: %q", printed(c))
	}
	if got := m.input.Buffer(); got != "see @pkg/util.go " {
		t.Fatalf("buffer: %q", got)
	}
	if m.dropdown() != nil {
		t.Fatal("list closes once the word is finished")
	}
	// A second enter now sends (no list).
	_, c = m.Update(key("enter"))
	if m.input.Buffer() != "" {
		t.Fatalf("second enter sends: %q", m.input.Buffer())
	}
}

func TestMentionEscDismissesAndEmailDoesNot(t *testing.T) {
	m := newTestModel()
	m.files = []string{"a.go", "b.go"}
	m.input.SetBuffer("x @")
	m.syncTextarea()
	if d := m.dropdown(); d == nil || len(d.items) != 2 {
		t.Fatalf("bare @ lists files: %+v", d)
	}
	m.Update(key("esc"))
	if m.dropdown() != nil {
		t.Fatal("esc dismisses")
	}
	m.input.SetBuffer("mail me@a")
	m.syncTextarea()
	if m.dropdown() != nil {
		t.Fatal("an email address is not a mention")
	}
	// A prompt template's argument can be a mention.
	m.input.SetBuffer("/review @b")
	m.syncTextarea()
	if d := m.dropdown(); d == nil || !d.mention || d.items[0].name != "b.go" {
		t.Fatalf("mention inside a command line: %+v", d)
	}
}

// A walk that was in flight when the index went stale (a finished turn, a
// `!` command) must not resurrect old files: its result is discarded, and
// only a walk started after the invalidation is accepted.
func TestStaleFileWalkIsDiscarded(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stale.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m := newTestModel()
	m.opts.Start.Workdir = dir
	typeText(m, "see @st")
	if !m.filesLoading {
		t.Fatal("typing @ starts the index walk")
	}
	m.filesLoading = false
	load := m.maybeLoadFiles()
	if load == nil {
		t.Fatal("a load command")
	}
	// The index goes stale while the walk is in flight; its result arrives
	// after the invalidation.
	m.invalidateFiles()
	m.Update(load())
	if m.files != nil {
		t.Fatalf("stale walk accepted: %v", m.files)
	}
	// A walk started after the invalidation is accepted.
	if load = m.maybeLoadFiles(); load == nil {
		t.Fatal("a fresh load command")
	}
	m.Update(load())
	if len(m.files) != 1 || m.files[0] != "stale.go" {
		t.Fatalf("fresh walk: %v", m.files)
	}
}
