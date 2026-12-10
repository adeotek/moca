package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

func typeText(m *model, s string) {
	for _, r := range s {
		m.Update(keyMsg(string(r)))
	}
}

func TestParseSlash(t *testing.T) {
	cases := []struct {
		buf, cmd, arg string
		inArg, ok     bool
	}{
		{"/mod", "mod", "", false, true},
		{"/model ", "model", "", true, true},
		{"/model glm", "model", "glm", true, true},
		{"/model a b", "", "", false, false},
		{"/clear x", "", "", false, false}, // not an argument command
		{"//x", "", "", false, false},
		{"/model\tx", "", "", false, false},
	}
	for _, c := range cases {
		cmd, arg, inArg, ok := parseSlash(c.buf)
		if cmd != c.cmd || arg != c.arg || inArg != c.inArg || ok != c.ok {
			t.Errorf("parseSlash(%q) = %q %q %v %v", c.buf, cmd, arg, inArg, ok)
		}
	}
}

func TestModelArgCompletion(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("/model fake/")
	m.syncTextarea()
	d := m.dropdown()
	if d == nil || len(d.items) != 2 {
		t.Fatalf("both fake models listed: %+v", d)
	}
	for _, it := range d.items {
		if it.name == "fake/m" && it.hint != "current" {
			t.Fatalf("current model marked: %+v", it)
		}
	}
	// An inactive provider contributes no rows at all (Review Focus 7): the
	// list only offers models that can actually run.
	m.input.SetBuffer("/model anthropic/")
	m.syncTextarea()
	if d = m.dropdown(); d != nil && len(d.items) != 0 {
		t.Fatalf("inactive providers must not be offered: %+v", d)
	}
	m.input.SetBuffer("/model m2") // substring, not prefix
	m.syncTextarea()
	if d = m.dropdown(); d == nil || len(d.items) != 1 || d.items[0].name != "fake/m2" {
		t.Fatalf("substring match: %+v", d)
	}
	m.Update(key("tab"))
	if m.input.Buffer() != "/model fake/m2" {
		t.Fatalf("tab completes the argument: %q", m.input.Buffer())
	}
	// Enter on an exact argument runs the command.
	_, cmd := m.Update(key("enter"))
	out, _ := simulate(m, cmd)
	if !strings.Contains(out, "switched to fake/m2") {
		t.Fatalf("switch: %q", out)
	}
}

func TestShowCompletionNewestFirst(t *testing.T) {
	m := newTestModel()
	m.items.AddThinking("a", 0)
	m.items.AddThinking("b", 0)
	m.items.AddThinking("c", 0)
	m.input.SetBuffer("/show ")
	m.syncTextarea()
	d := m.dropdown()
	if d == nil || dropNames(d)[0] != "3" || len(d.items) != 3 {
		t.Fatalf("items newest first: %+v", d)
	}
	m.input.SetBuffer("/show 2")
	m.syncTextarea()
	if d = m.dropdown(); d == nil || len(d.items) != 1 {
		t.Fatalf("prefix filter: %+v", d)
	}
}

func TestModelPicker(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("/model")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	simulate(m, cmd)
	if m.pick == nil || !strings.Contains(m.pick.items[m.pick.cursor].label, "fake/m  — current") {
		t.Fatalf("picker open on the current model: %+v", m.pick)
	}
	if !strings.Contains(m.View().Content, "switch to which model?") {
		t.Fatal("picker panel rendered")
	}
	m.Update(key("down"))
	_, cmd = m.Update(key("enter"))
	out, _ := simulate(m, cmd)
	if m.pick != nil || !strings.Contains(out, "switched to fake/m2") {
		t.Fatalf("choice: pick=%v out=%q", m.pick, out)
	}
	// esc cancels with a note.
	m.input.SetBuffer("/model")
	m.syncTextarea()
	_, cmd = m.Update(key("enter"))
	simulate(m, cmd)
	_, cmd = m.Update(key("esc"))
	if out, _ := simulate(m, cmd); m.pick != nil || !strings.Contains(out, "model unchanged") {
		t.Fatalf("cancel: %q", out)
	}
}

func TestWindowRange(t *testing.T) {
	for _, c := range []struct{ cur, n, limit, s, e int }{
		{0, 5, 8, 0, 5}, {0, 20, 8, 0, 8}, {7, 20, 8, 0, 8}, {8, 20, 8, 1, 9}, {19, 20, 8, 12, 20},
	} {
		if s, e := windowRange(c.cur, c.n, c.limit); s != c.s || e != c.e {
			t.Errorf("windowRange%v = %d,%d", c, s, e)
		}
	}
}

func TestToolArgSummary(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"shell", `{"command":"go test ./...\nexit 1"}`, "go test ./..."},
		{"read", `{"path":"a/b.go","offset":3}`, "a/b.go"},
		{"ls", `{}`, "."},
		{"search", `{"pattern":"TODO","path":"src"}`, "TODO in src"},
		{"mcp", `{"action":"call","server":"gh","tool":"issues"}`, "gh/issues"},
		{"edit", `not json`, ""},
	}
	for _, c := range cases {
		if got := toolArgSummary(llm.ToolCall{Name: c.name, Input: []byte(c.in)}); got != c.want {
			t.Errorf("%s: %q want %q", c.name, got, c.want)
		}
	}
}

func TestHistoryPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "history.jsonl")
	appendHistory(path, "/a", "one")
	appendHistory(path, "/a", "one") // consecutive duplicate
	appendHistory(path, "/b", "other project")
	appendHistory(path, "/a", "two\nlines")
	appendHistory(path, "/a", "bad\x1b[2J") // control bytes are never persisted
	appendHistory(path, "/a", strings.Repeat("x", historyMaxLine+1))
	got := loadHistory(path, "/a")
	if len(got) != 2 || got[0] != "one" || got[1] != "two\nlines" {
		t.Fatalf("history: %q", got)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("history file must be 0600: %v %v", fi, err)
	}
	if loadHistory("", "/a") != nil || loadHistory(filepath.Join(t.TempDir(), "none"), "/a") != nil {
		t.Fatal("missing file → no history")
	}
	for i := 0; i < historyTrimAt+10; i++ {
		appendHistory(path, "/c", "m"+string(rune('a'+i%26)))
	}
	loadHistory(path, "/c")
	b, _ := os.ReadFile(path)
	if n := strings.Count(string(b), "\n"); n > historyTrimTo {
		t.Fatalf("oversized history not trimmed: %d lines", n)
	}
}

func TestHistoryRecallAcrossLaunches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	m := newTestModel()
	m.opts.HistoryPath, m.opts.Start.Workdir = path, "/w"
	m.input.SetBuffer("remember me")
	m.syncTextarea()
	m.submit()
	m2 := newModel(AppOptions{HistoryPath: path, Home: "/home/u", Start: agent.StartOptions{Workdir: "/w"}}, nil)
	if !m2.input.HistoryPrev() || m2.input.Buffer() != "remember me" {
		t.Fatalf("a new launch recalls %q", m2.input.Buffer())
	}
}

func TestCtrlRHistorySearch(t *testing.T) {
	m := newTestModel()
	m.input.LoadHistory([]string{"alpha", "beta one\nsecond line", "gamma", "beta two"})
	m.Update(key("ctrl+r"))
	d := m.dropdown()
	if d == nil || !d.hist || len(d.items) != 4 || d.items[0].name != "beta two" {
		t.Fatalf("all entries, newest first: %+v", d)
	}
	typeText(m, "beta")
	d = m.dropdown()
	if d == nil || len(d.items) != 2 || !strings.HasSuffix(d.items[1].name, "⏎…") {
		t.Fatalf("filtered by the draft: %+v", d)
	}
	m.Update(key("down"))
	m.Update(key("enter"))
	if m.histSearch || m.input.Buffer() != "beta one\nsecond line" {
		t.Fatalf("enter puts the match in the draft (not sent): search=%v buf=%q", m.histSearch, m.input.Buffer())
	}
	if m.running {
		t.Fatal("history search must not send")
	}
	// esc leaves the draft alone.
	m.input.SetBuffer("")
	m.syncTextarea()
	m.Update(key("ctrl+r"))
	typeText(m, "zzz")
	if d = m.dropdown(); d == nil || len(d.items) != 0 || !strings.Contains(ansi.Strip(m.dropdownPanel(d)), "no history matches") {
		t.Fatalf("no match is said so: %+v", d)
	}
	m.Update(key("enter")) // swallowed: nothing to send mid-search
	if !m.histSearch {
		t.Fatal("enter with no match keeps searching")
	}
	m.Update(key("esc"))
	if m.histSearch || m.input.Buffer() != "zzz" {
		t.Fatalf("esc cancels, draft kept: search=%v buf=%q", m.histSearch, m.input.Buffer())
	}
}

func TestResumeFlowAndReplay(t *testing.T) {
	m := newAgentModel(t)
	if _, err := m.agent.Run(context.Background(), "first question"); err != nil {
		t.Fatal(err)
	}
	old := m.agent.Session().ID8()
	simulate(m, m.restartSession())
	if m.agent.Session().ID8() == old {
		t.Fatal("restart made a new session")
	}
	cmd := m.runResume("")
	simulate(m, cmd)
	if m.pick == nil || len(m.pick.items) != 1 || !strings.Contains(m.pick.items[0].label, "first question") {
		t.Fatalf("picker lists the earlier session: %+v", m.pick)
	}
	_, cmd = m.Update(key("enter"))
	simulate(m, cmd)
	if m.agent.Session().ID8() != old {
		t.Fatalf("resumed %s, want %s", m.agent.Session().ID8(), old)
	}
	out, _ := simulate(m, m.handleAgent(agent.Resumed{ID8: old, Messages: 2}))
	out = ansi.Strip(out)
	if !strings.Contains(out, "resumed "+old) || !strings.Contains(out, "› first question") || !strings.Contains(out, "ok") {
		t.Fatalf("replay: %q", out)
	}
	// The open session is not offered (the abandoned one has no messages);
	// an unknown id is an error line.
	if len(m.otherSessions()) != 0 {
		t.Fatalf("other sessions: %+v", m.otherSessions())
	}
	out, _ = simulate(m, m.runResume("deadbeef"))
	if !strings.Contains(out, "no session deadbeef") {
		t.Fatalf("unknown id: %q", out)
	}
}

func TestReplayLimitsTurnsAndShowsItems(t *testing.T) {
	m := newTestModel()
	user := func(s string) llm.Message {
		return llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: s}}}
	}
	call := llm.ToolCall{ID: "c1", Name: "read", Input: []byte(`{"path":"x.go"}`)}
	msgs := []llm.Message{
		user("turn one"), {Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "a1"}}},
		user("turn two"), {Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "a2"}}},
		user("turn three"),
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "hmm"},
			{Type: llm.BlockToolUse, ToolCall: &call},
		}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: &llm.ToolResult{CallID: "c1", Content: "file body"}}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "a3"}}},
		user("turn four"),
	}
	out, _ := simulate(m, m.replay(msgs, 2, nil))
	out = ansi.Strip(out)
	for _, want := range []string{"2 earlier turns not shown", "› turn three", "⋯ #1 thinking 1 line", "▸ #2 read x.go", " a3", "› turn four"} {
		if !strings.Contains(out, want) {
			t.Errorf("replay lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "turn one") || strings.Contains(out, "turn two") {
		t.Fatalf("older turns must not be replayed:\n%s", out)
	}
	if it, ok := m.items.Get(2); !ok || it.Body != "file body" {
		t.Fatalf("replayed items open in the pager: %+v", it)
	}
}

func TestMatchRanges(t *testing.T) {
	got := matchRanges("Foo foo FOO bar", "foo")
	if len(got) != 3 || got[0][0] != 0 || got[1][0] != 4 || got[2][0] != 8 || got[2][1] != 11 {
		t.Fatalf("case-insensitive ranges: %v", got)
	}
	if matchRanges("abc", "") != nil || matchRanges("abc", "zzz") != nil {
		t.Fatal("no query / no match")
	}
}

func TestPagerSearch(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 60; i++ {
		body.WriteString("filler line\n")
	}
	body.WriteString("the NEEDLE is here\n")
	for i := 0; i < 20; i++ {
		body.WriteString("more filler\n")
	}
	body.WriteString("second needle\n")
	m := newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: body.String()})
	m.Update(key("/"))
	if !m.pager.typing {
		t.Fatal("/ starts typing the query")
	}
	typeText(m, "needle")
	if !strings.Contains(ansi.Strip(m.pager.view(false)), "/needle▏") {
		t.Fatalf("query shown while typing: %q", ansi.Strip(m.pager.view(false)))
	}
	m.Update(key("enter"))
	if m.pager.typing || m.pager.hits != 2 || m.pager.cur != 0 {
		t.Fatalf("applied: typing=%v hits=%d cur=%d", m.pager.typing, m.pager.hits, m.pager.cur)
	}
	v := ansi.Strip(m.pager.view(false))
	if !strings.Contains(v, "the NEEDLE is here") || !strings.Contains(v, "1/2") {
		t.Fatalf("scrolled to the first match: %q", v)
	}
	m.Update(key("n"))
	if m.pager.cur != 1 || !strings.Contains(ansi.Strip(m.pager.view(false)), "second needle") {
		t.Fatalf("n steps to the next match: cur=%d", m.pager.cur)
	}
	m.Update(key("N"))
	if m.pager.cur != 0 {
		t.Fatal("N steps back")
	}
	// A typed 'q' inside the query does not close the pager; esc cancels typing first.
	m.Update(key("/"))
	typeText(m, "q")
	if m.pager == nil || m.pager.query != "q" {
		t.Fatal("keys go to the query while typing")
	}
	m.Update(key("esc"))
	if m.pager == nil || m.pager.typing {
		t.Fatal("esc cancels the query, not the pager")
	}
	m.Update(key("q"))
	if m.pager != nil {
		t.Fatal("q closes")
	}
}

// A new query starts at the first match from the top whatever the scroll
// position: YOffset(0) then SetHighlights selects match 0 and EnsureVisible
// scrolls it into view, and the pager's own counter indexes the match list.
func TestPagerSearchStartsAtTheTop(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 40; i++ {
		body.WriteString("filler line\n")
	}
	body.WriteString("first needle\n")
	for i := 0; i < 40; i++ {
		body.WriteString("filler line\n")
	}
	body.WriteString("second needle\n")
	m := newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: body.String()})
	m.Update(key("G"))
	if m.pager.vp.YOffset() == 0 {
		t.Fatal("the body must be scrolled away from the top first")
	}
	m.Update(key("/"))
	typeText(m, "needle")
	m.Update(key("enter"))
	if m.pager.hits != 2 || m.pager.cur != 0 {
		t.Fatalf("a new query starts at match 0: hits=%d cur=%d", m.pager.hits, m.pager.cur)
	}
	if view := ansi.Strip(m.pager.view(false)); !strings.Contains(view, "first needle") || !strings.Contains(view, "1/2") {
		t.Fatalf("match 0 is scrolled into view and counted: %q", view)
	}
}

// Case folding is rune-wise with an offset table back to the original bytes,
// never a case-sensitive fallback: Go's unicode.ToLower is the simple case
// mapping, so İ (U+0130, two bytes) lowercases to i (one byte) — a fold that
// changed the byte length made the old whole-string ToLower bail out and miss
// HELLO entirely.
func TestMatchRangesFoldsRunesWithoutFallingBack(t *testing.T) {
	body := "İSTANBUL HELLO hello K"
	got := matchRanges(body, "hello")
	if len(got) != 2 {
		t.Fatalf("both case-only matches: %v", got)
	}
	if body[got[0][0]:got[0][1]] != "HELLO" || body[got[1][0]:got[1][1]] != "hello" {
		t.Fatalf("ranges map back to the original bytes: %q / %q",
			body[got[0][0]:got[0][1]], body[got[1][0]:got[1][1]])
	}
	// The length-changing fold is asserted by range, not by count: İ (two
	// bytes) folds to i (one byte), so a half-rune end would pass a count-only
	// check and slice the rune in half in the highlighter.
	for _, c := range []struct {
		body, query string
		want        []int
	}{
		{"K", "k", []int{0, 1}},
		{"İ", "i", []int{0, len("İ")}},
	} {
		got := matchRanges(c.body, c.query)
		if len(got) != 1 || got[0][0] != c.want[0] || got[0][1] != c.want[1] {
			t.Fatalf("a folded rune matches its whole source rune: %q/%q → %v, want [%d,%d]",
				c.body, c.query, got, c.want[0], c.want[1])
		}
	}
	if got := matchRanges("ABCabc", "abc"); len(got) != 2 || got[0][0] != 0 || got[1][0] != 3 {
		t.Fatalf("every match is reported: %v", got)
	}
}

// n/N move the viewport's selection and the pager's counter in the same step:
// a match that is already on screen does not scroll, so a counter derived from
// the scroll offset would snap back to the first visible match (V3-5).
func TestPagerSearchCounterFollowsTheSelection(t *testing.T) {
	m := newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: "K\nHELLO\nhello\nK\n"})
	m.Update(key("/"))
	typeText(m, "hello")
	m.Update(key("enter"))
	if m.pager.hits != 2 || m.pager.cur != 0 || m.pager.vp.YOffset() != 0 {
		t.Fatalf("apply: hits=%d cur=%d off=%d", m.pager.hits, m.pager.cur, m.pager.vp.YOffset())
	}
	m.Update(key("n"))
	if m.pager.cur != 1 || m.pager.vp.YOffset() != 0 || !strings.Contains(ansi.Strip(m.pager.view(false)), "2/2") {
		t.Fatalf("n selects the second match without scrolling: cur=%d off=%d", m.pager.cur, m.pager.vp.YOffset())
	}
	m.Update(key("N"))
	if m.pager.cur != 0 || !strings.Contains(ansi.Strip(m.pager.view(false)), "1/2") {
		t.Fatalf("N steps back: cur=%d", m.pager.cur)
	}
}

// g/G move YOffset, so the counter is recomputed as the first match at or
// below the new offset — the viewport's own rule — and n keeps stepping from
// there in the same step (V4-7).
func TestPagerGotoKeepsTheCounterAligned(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 40; i++ {
		body.WriteString("filler line\n")
	}
	body.WriteString("first needle\n")
	for i := 0; i < 40; i++ {
		body.WriteString("filler line\n")
	}
	body.WriteString("second needle\n")
	m := newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: body.String()})
	m.Update(key("/"))
	typeText(m, "needle")
	m.Update(key("enter"))
	m.Update(key("G"))
	if m.pager.cur != 1 || m.pager.vp.YOffset() < 41 {
		t.Fatalf("G selects the first match at or below the bottom offset: cur=%d off=%d", m.pager.cur, m.pager.vp.YOffset())
	}
	m.Update(key("n"))
	if m.pager.cur != 0 || m.pager.vp.YOffset() >= 41 {
		t.Fatalf("n steps on from the recomputed counter and scrolls to it: cur=%d off=%d", m.pager.cur, m.pager.vp.YOffset())
	}
	m.Update(key("g"))
	if m.pager.cur != 0 || m.pager.vp.YOffset() != 0 {
		t.Fatalf("g returns to the top match: cur=%d off=%d", m.pager.cur, m.pager.vp.YOffset())
	}

	// A short body never scrolls, so the viewport is already AtTop when g
	// arrives — GotoTop early-returns without re-deriving the selection. The
	// counter, the rendered bold selection and the next n must still agree,
	// or the header names match 0 while match 1 stays selected (V3-5).
	m = newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: "needle one\nneedle two\n"})
	m.Update(key("/"))
	typeText(m, "needle")
	m.Update(key("enter"))
	first := m.pager.vp.View()
	m.Update(key("n"))
	second := m.pager.vp.View()
	if second == first {
		t.Fatal("n moves the rendered selection: the two views are identical")
	}
	m.Update(key("g"))
	if m.pager.cur != 0 || m.pager.vp.YOffset() != 0 {
		t.Fatalf("g at the top names the top match: cur=%d off=%d", m.pager.cur, m.pager.vp.YOffset())
	}
	if got := ansi.Strip(m.pager.view(false)); !strings.Contains(got, "1/2") {
		t.Fatalf("the counter reads 1/2 after g: %q", got)
	}
	if got := m.pager.vp.View(); got != first {
		t.Fatalf("g re-derives the viewport's selection: the bold match did not return to match 0: %q",
			strings.Split(got, "\n")[:2])
	}
	m.Update(key("n"))
	if m.pager.cur != 1 || m.pager.vp.YOffset() != 0 {
		t.Fatalf("n steps on from the re-derived selection: cur=%d off=%d", m.pager.cur, m.pager.vp.YOffset())
	}
	if got := ansi.Strip(m.pager.view(false)); !strings.Contains(got, "2/2") {
		t.Fatalf("the counter follows the selection after g+n: %q", got)
	}
	if got := m.pager.vp.View(); got != second {
		t.Fatalf("n after g renders the second match:\n%q", ansi.Strip(strings.Split(got, "\n")[1]))
	}
}

// A paste while the query is being typed appends the sanitized one-line query;
// outside the field it is dropped.
func TestPagerSearchPaste(t *testing.T) {
	m := newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: "hello one\nhello two\n"})
	m.Update(key("/"))
	m.Update(tea.PasteMsg{Content: "hello\nworld"})
	if m.pager.query != "hello world" {
		t.Fatalf("a multi-line paste becomes one line: %q", m.pager.query)
	}
	m.pager.query = ""
	m.Update(tea.PasteMsg{Content: "\x1b[31mhello"})
	if want := "^[[31mhello"; m.pager.query != want {
		t.Fatalf("the pasted text is sanitized: %q", m.pager.query)
	}
	m.pager.query = ""
	m.Update(tea.PasteMsg{Content: "hello"})
	m.Update(key("enter"))
	if m.pager.hits != 2 || m.pager.cur != 0 {
		t.Fatalf("the pasted query searches: hits=%d", m.pager.hits)
	}
	m.pager = nil
	m.Update(tea.PasteMsg{Content: "to the draft"})
	if m.ta.Value() != "to the draft" {
		t.Fatalf("with no pager a paste lands in the composer: %q", m.ta.Value())
	}
}

// A pasted query never breaks the header row it is rendered in.
func TestPagerSearchPasteStaysOnOneRow(t *testing.T) {
	m := newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: "hello one\nhello two\n"})
	m.Update(key("/"))
	m.Update(tea.PasteMsg{Content: "hello\nworld"})
	head := strings.Split(ansi.Strip(m.pager.view(false)), "\n")[0]
	if !strings.Contains(head, "/hello world▏") {
		t.Fatalf("the pasted query is on the header row: %q", head)
	}
}

// The header draws #N once — the item line's "mark #N " prefix is stripped and
// the number redrawn — and stays on one row at every width, with and without
// a query, because the state suffix is built richest-first under a minimum
// title budget.
func TestPagerHeaderBudget(t *testing.T) {
	body := strings.Repeat("needle line\n", 40)
	for _, w := range []int{12, 20, 30, 40} {
		for _, q := range []string{"", "needle"} {
			p := newPager(Item{N: 3, Kind: "tool", Line: "▸ #3 edit a.go [+2 −2]", Body: body}, w, 24, "#00ff00")
			if q != "" {
				p.query = q
				p.search()
			}
			view := p.view(false)
			head := strings.Split(view, "\n")[0]
			if got := ansi.Strip(head); strings.Count(got, "#3") != 1 {
				t.Fatalf("w=%d q=%q: #N once, got %q", w, q, got)
			}
			if got := lipgloss.Width(head); got > w {
				t.Fatalf("w=%d q=%q: the header is one row of at most %d cells, got %d (%q)", w, q, w, got, ansi.Strip(head))
			}
			if !strings.HasPrefix(ansi.Strip(head), "#3 · ") {
				t.Fatalf("w=%d q=%q: the number leads: %q", w, q, ansi.Strip(head))
			}
			if got := ansi.Strip(head); !strings.Contains(got, "edit") {
				t.Fatalf("w=%d q=%q: the minimum title budget keeps the item's name: %q", w, q, got)
			}
		}
	}
	// The pending-approval marker is the richest segment: it survives while
	// the title keeps its minimum, and the row still never exceeds the width.
	p := newPager(Item{N: 3, Line: "▸ #3 x", Body: "b"}, 40, 24, "#00ff00")
	if head := strings.Split(p.view(true), "\n")[0]; !strings.Contains(ansi.Strip(head), "approval pending") || lipgloss.Width(head) > 40 {
		t.Fatalf("pending: %q", ansi.Strip(head))
	}
}

func TestPagerShowsPendingApproval(t *testing.T) {
	m := newTestModel()
	m.openPager(Item{N: 1, Line: "▸ #1 x", Body: "b"})
	if strings.Contains(ansi.Strip(m.pager.view(false)), "approval pending") {
		t.Fatal("no marker without a question")
	}
	if !strings.Contains(ansi.Strip(m.pager.view(true)), "approval pending") {
		t.Fatal("marker with a question waiting")
	}
}

// pagerNavModel holds the three real item shapes `[`/`]` must cross: a live
// codemode receipt (#1), a thinking block (#2) and a direct edit diff (#3).
func pagerNavModel() *model {
	m := newTestModel()
	m.items.AddTool(codemodeCall(), tools.Result{CodemodeDisplay: codemodePagerRecord(), Content: `{"version":1,"value":null,"text":["done"],"log":["l1"],"calls":2,"ms":28}`}, m.width)
	m.items.AddThinking("the reasoning", 0)
	m.items.AddTool(llm.ToolCall{Name: "edit"}, tools.Result{Summary: "a.go [+2 −2]", Detail: "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new\n"}, m.width)
	return m
}

const (
	navCodemodeTitle = "#1 · codemode · live · partial · 28ms"
	navThinkingTitle = "#2 · thinking 1 line"
	navEditTitle     = "#3 · edit a.go [+2 −2]"
)

// pagerTitle is the pager's header title, safe on a closed pager.
func pagerTitle(m *model) string {
	if m.pager == nil {
		return ""
	}
	return m.pager.title
}

// In the pager, `[` is the older item and `]` the newer one: the neighbours are
// resolved through the numbered Items at keypress time, so /show, ctrl+o and
// alt+t all land on a list they can walk — including back onto the codemode
// receipt's Task-2 receipt body. A boundary, a single item, an unnumbered
// approval pager and an active search are no-ops with the view intact.
func TestPagerAdjacentItems(t *testing.T) {
	m := pagerNavModel()
	m.input.SetBuffer("/show 2")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	simulate(m, cmd)
	if m.pager == nil || m.pager.title != navThinkingTitle {
		t.Fatalf("/show 2 opens the thinking item: %q", pagerTitle(m))
	}
	m.Update(key("["))
	if got := pagerTitle(m); got != navCodemodeTitle {
		t.Fatalf("[ walks back to the codemode item: %q", got)
	}
	if body := m.pager.vp.GetContent(); !strings.Contains(body, "command: go test ./... 2>&1 | tail -5") ||
		!strings.Contains(body, "program return:") {
		t.Fatalf("the codemode receipt body is the Task-2 one:\n%s", body)
	}
	m.Update(key("]"))
	if got := pagerTitle(m); got != navThinkingTitle {
		t.Fatalf("] walks forward to the thinking item: %q", got)
	}
	m.Update(key("]"))
	if got := pagerTitle(m); got != navEditTitle {
		t.Fatalf("] walks on to the edit diff: %q", got)
	}
	if body := m.pager.vp.GetContent(); !strings.Contains(body, "+new") {
		t.Fatalf("the edit item pages its diff: %q", body)
	}
	m.Update(key("]"))
	if got := pagerTitle(m); got != navEditTitle {
		t.Fatalf("] on the last item is a no-op: %q", got)
	}

	// ctrl+o opens the last item; alt+t the last thinking block.
	m.pager = nil
	m.Update(key("ctrl+o"))
	if got := pagerTitle(m); got != navEditTitle {
		t.Fatalf("ctrl+o opens the last item: %q", got)
	}
	m.Update(key("["))
	if got := pagerTitle(m); got != navThinkingTitle {
		t.Fatalf("ctrl+o then [ reaches the thinking item: %q", got)
	}
	m.pager = nil
	m.Update(key("alt+t"))
	if got := pagerTitle(m); got != navThinkingTitle {
		t.Fatalf("alt+t opens the thinking item: %q", got)
	}
	m.Update(key("["))
	if got := pagerTitle(m); got != navCodemodeTitle {
		t.Fatalf("alt+t then [ reaches the codemode item: %q", got)
	}
	m.Update(key("["))
	if got := pagerTitle(m); got != navCodemodeTitle {
		t.Fatalf("[ on the first item is a no-op: %q", got)
	}

	// An item appended while the pager is open becomes reachable.
	m.items.AddTool(llm.ToolCall{Name: "read"}, tools.Result{Summary: "b.go", Detail: "package b\n"}, m.width)
	m.Update(key("]"))
	m.Update(key("]"))
	m.Update(key("]"))
	if m.pager == nil || m.pager.n != 4 || !strings.Contains(m.pager.vp.GetContent(), "package b") {
		t.Fatalf("] reaches the item appended while open: %q", pagerTitle(m))
	}

	// A switch is a fresh pager (Step 2): top, no query, no selection. An
	// in-place title/body swap on the open viewport would carry the old
	// search and scroll state over.
	sw := newTestModel()
	sw.items.AddThinking(strings.Repeat("line\n", 80), 0)
	sw.items.AddThinking(strings.Repeat("line\n", 80), 0)
	sw.Update(key("alt+t"))
	sw.Update(key("/"))
	typeText(sw, "line")
	sw.Update(key("enter"))
	sw.Update(key("G"))
	if sw.pager.n != 2 || sw.pager.hits == 0 || sw.pager.vp.YOffset() == 0 {
		t.Fatalf("the switch leg needs a live search on a scrolled body: n=%d hits=%d off=%d",
			sw.pager.n, sw.pager.hits, sw.pager.vp.YOffset())
	}
	sw.Update(key("["))
	if sw.pager == nil || sw.pager.n != 1 || pagerTitle(sw) != "#1 · thinking 80 lines" {
		t.Fatalf("[ switches to the older item: %q", pagerTitle(sw))
	}
	if sw.pager.query != "" || sw.pager.hits != 0 || sw.pager.cur != 0 || sw.pager.vp.YOffset() != 0 {
		t.Fatalf("a switch starts at the top with no query and no selection: q=%q hits=%d cur=%d off=%d",
			sw.pager.query, sw.pager.hits, sw.pager.cur, sw.pager.vp.YOffset())
	}

	// A single item has no neighbours at all, and a boundary no-op leaves the
	// scroll and search state exactly as it was.
	one := newTestModel()
	one.items.AddThinking(strings.Repeat("line\n", 80), 0)
	one.Update(key("alt+t"))
	one.Update(key("/"))
	typeText(one, "line")
	one.Update(key("enter"))
	hits := one.pager.hits
	one.Update(key("G"))
	off := one.pager.vp.YOffset()
	if off == 0 {
		t.Fatal("the single item's body must be scrolled first")
	}
	one.Update(key("["))
	one.Update(key("]"))
	if one.pager == nil || one.pager.n != 1 || one.pager.title != "#1 · thinking 80 lines" {
		t.Fatalf("a single item stays put: %q", pagerTitle(one))
	}
	if one.pager.vp.YOffset() != off || one.pager.hits != hits || one.pager.query != "line" {
		t.Fatalf("a boundary no-op keeps the scroll and search state: off=%d hits=%d q=%q",
			one.pager.vp.YOffset(), one.pager.hits, one.pager.query)
	}

	// The approval pager is unnumbered: navigation is a no-op, not a jump.
	appr := newTestModel()
	appr.running = true
	appr.approval = &approvalState{approvalMsg: approvalMsg{q: tools.Question{Kind: "shell", Subject: "python3", Detail: "python3 - <<'EOF'\nEOF"}, reply: make(chan tools.Answer, 1)}}
	appr.Update(key("ctrl+o"))
	appr.items.AddThinking("behind", 0)
	appr.Update(key("]"))
	if appr.pager == nil || appr.pager.n != 0 || !strings.Contains(appr.pager.vp.GetContent(), "python3") {
		t.Fatalf("the approval pager has no neighbours: %q", pagerTitle(appr))
	}

	// While the query is being typed the brackets are literal characters.
	m.pager = nil
	m.Update(key("alt+t"))
	m.Update(key("/"))
	typeText(m, "a[b")
	if m.pager == nil || m.pager.query != "a[b" || m.pager.n != 2 {
		t.Fatalf("brackets go into the query while typing: %q n=%d", m.pager.query, m.pager.n)
	}
	m.Update(key("]"))
	if m.pager.query != "a[b]" || m.pager.n != 2 {
		t.Fatalf("] is a literal too: %q n=%d", m.pager.query, m.pager.n)
	}
}

// With an ollama server configured, /model re-reads its models before the
// picker opens, so a model pulled meanwhile is there.
func TestModelPickerRefreshesOllama(t *testing.T) {
	models := []string{"llama3.1:8b"}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		for i, n := range models {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"name":%q}`, n)
		}
		fmt.Fprintf(w, `{"models":[%s]}`, b.String())
	})
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"capabilities":["completion","tools"],"parameters":"num_ctx 32768"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := config.Parse([]byte(`{"model":"ollama/llama3.1:8b","providers":{"ollama":{"baseUrl":"` + srv.URL + `"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	so := agent.StartOptions{Config: cfg, Workdir: t.TempDir(), Slug: "t"}
	a, err := agent.Start(so)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	m := newModel(AppOptions{Start: so, Home: "/home/u"}, a)
	m.start = so
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	models = append(models, "qwen3:8b") // pulled after moca started
	cmd := m.runCommand(Parsed{Kind: KindCommand, Name: "model"})
	if m.pick != nil || m.status.Transient != "reading models…" || cmd == nil {
		t.Fatalf("the picker opens after the refresh, not before: pick=%v %q", m.pick, m.status.Transient)
	}
	// The runtime runs the command off the loop and delivers its message.
	msg, ok := cmd().(modelsRefreshedMsg)
	if !ok || msg.err != nil {
		t.Fatalf("refresh: %#v", msg)
	}
	_, cmd = m.Update(msg)
	simulate(m, cmd)
	if m.pick == nil || m.status.Transient != "" {
		t.Fatalf("picker open, transient cleared: pick=%v %q", m.pick, m.status.Transient)
	}
	var labels []string
	for _, it := range m.pick.items {
		labels = append(labels, it.key)
	}
	if !contains(labels, "ollama/qwen3:8b") || !strings.Contains(m.pick.items[m.pick.cursor].label, "ollama/llama3.1:8b  — current") {
		t.Fatalf("picker lacks the new model or the current marker: %v", labels)
	}
	for _, it := range m.pick.items {
		if strings.HasPrefix(it.key, "ollama/") && strings.Contains(it.label, "no key") {
			t.Fatalf("a local model is never 'no key': %q", it.label)
		}
	}
	// An unreachable server is a warning, and the picker still opens.
	m.pick = nil
	_, cmd = m.Update(modelsRefreshedMsg{err: fmt.Errorf("cannot reach ollama at http://x")})
	if out, _ := simulate(m, cmd); !strings.Contains(out, "cannot reach ollama") || m.pick == nil {
		t.Fatalf("warning + picker: %q pick=%v", out, m.pick)
	}
}

func TestLoginRowForOllama(t *testing.T) {
	if r := providerRow("ollama"); !strings.Contains(r, "local server") {
		t.Fatal(r)
	}
}

// `/resume last` is this directory's newest other session — the open one
// (usually the newest) is skipped — and says so when there is none.
func TestResumeLastIsNewestOtherHere(t *testing.T) {
	m := newAgentModel(t)
	if _, err := m.agent.Run(context.Background(), "first question"); err != nil {
		t.Fatal(err)
	}
	old := m.agent.Session().ID8()
	simulate(m, m.restartSession())
	simulate(m, m.runResume("last"))
	if m.agent.Session().ID8() != old {
		t.Fatalf("/resume last resumed %s, want %s", m.agent.Session().ID8(), old)
	}
	out, _ := simulate(m, m.runResume("last"))
	if !strings.Contains(out, "no other sessions for this directory") || m.agent.Session().ID8() != old {
		t.Fatalf("nothing else to resume: %q (session %s)", out, m.agent.Session().ID8())
	}
}

// P3.8: a nudge is moca's own text, so a resumed session does not show it as
// something the user typed.
func TestReplayMarksANudge(t *testing.T) {
	m := newTestModel()
	user := func(s string) llm.Message {
		return llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: s}}}
	}
	nudge := "Record it now as a project skill."
	msgs := []llm.Message{
		user("fix the failing test"),
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "done"}}},
		user(nudge),
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "all green"}}},
	}
	out, _ := simulate(m, m.replay(msgs, 3, map[string]string{nudge: "record"}))
	out = ansi.Strip(out)
	if strings.Contains(out, "› "+nudge) {
		t.Fatalf("the nudge was replayed as a user turn:\n%s", out)
	}
	if !strings.Contains(out, "moca's record nudge") {
		t.Fatalf("the nudge must be shown as moca's own:\n%s", out)
	}
	if !strings.Contains(out, "› fix the failing test") {
		t.Fatalf("the real user turn must stay a user turn:\n%s", out)
	}
}

// replayMessages builds one assistant tool_use and its result pair in
// transcript order.
func replayMessages(calls []llm.ToolCall, results []llm.ToolResult) []llm.Message {
	var msgs []llm.Message
	for i := range calls {
		c := calls[i]
		msgs = append(msgs,
			llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "go"}}},
			llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockToolUse, ToolCall: &c}}},
		)
		if i < len(results) {
			r := results[i]
			msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: &r}}})
		}
	}
	return msgs
}

// A reused provider call ID pairs each use with its own occurrence in
// transcript order: the second result must not overwrite the first (V2/F4).
func TestReplayPairsReusedCallIDsInOrder(t *testing.T) {
	calls := []llm.ToolCall{
		{ID: "dup", Name: "read", Input: []byte(`{"path":"a.go"}`)},
		{ID: "dup", Name: "read", Input: []byte(`{"path":"b.go"}`)},
	}
	msgs := replayMessages(calls, []llm.ToolResult{
		{CallID: "dup", Content: "first"},
		{CallID: "dup", Content: "second"},
	})
	m := newTestModel()
	simulate(m, m.replay(msgs, 3, nil))
	first, _ := m.items.Get(1)
	second, _ := m.items.Get(2)
	if first.Body != "first" || second.Body != "second" {
		t.Fatalf("each use pairs with its own result: %q / %q", first.Body, second.Body)
	}
	if !strings.Contains(first.Line, "read a.go") || !strings.Contains(second.Line, "read b.go") {
		t.Fatalf("rows keep their own arguments: %q / %q", first.Line, second.Line)
	}
	// One use and no result: the item never borrows a later turn's result.
	m2 := newTestModel()
	simulate(m2, m2.replay(replayMessages(calls[:1], nil), 3, nil))
	if it, _ := m2.items.Get(1); it.Body != "" {
		t.Fatalf("a missing result stays missing: %q", it.Body)
	}
}

// A use whose result never arrived is repaired by resume with a synthetic stub
// appended at the transcript tail, after the next turn's real result. The join
// is protocol adjacency, not a per-ID queue: the dangling use takes nothing
// (it never borrows the later occurrence's result) and the later use keeps its
// own — including its success mark.
func TestReplayRepairedCrashKeepsEachUseOnItsOwnResult(t *testing.T) {
	dangling := llm.ToolCall{ID: "dup", Name: "read", Input: []byte(`{"path":"a.go"}`)}
	reused := llm.ToolCall{ID: "dup", Name: "read", Input: []byte(`{"path":"b.go"}`)}
	own := llm.ToolResult{CallID: "dup", Content: "LATER-TURN"}
	stub := llm.ToolResult{CallID: "dup", Content: "[interrupted]", IsError: true}
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "go"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockToolUse, ToolCall: &dangling}}},
		// The crash/interrupt left this use unanswered; the next turn starts.
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "go"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockToolUse, ToolCall: &reused}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: &own}}},
		// RepairPairs appends the synthetic stub at the transcript tail.
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: &stub}}},
	}
	m := newTestModel()
	simulate(m, m.replay(msgs, 3, nil))
	first, _ := m.items.Get(1)
	second, _ := m.items.Get(2)
	if first.Body != "" {
		t.Fatalf("the repaired use must not borrow the next occurrence's result: %q", first.Body)
	}
	if second.Body != "LATER-TURN" {
		t.Fatalf("the second use keeps its own result: %q", second.Body)
	}
	if !strings.HasPrefix(first.Line, "▸ #1 read a.go") {
		t.Fatalf("the repaired use keeps its own row and mark: %q", first.Line)
	}
	if !strings.HasPrefix(second.Line, "▸ #2 read b.go") {
		t.Fatalf("the second use keeps its own row and success mark: %q", second.Line)
	}
}

// A replayed codemode item shows the stored receipt's facts plus the not-saved
// notice, and its row says the same thing (V3-12, V4-2).
func TestReplayCodemodeReceipt(t *testing.T) {
	const envelope = `{"version":1,"value":{"n":1},"text":["done"],"calls":2,"ms":28,` +
		`"applied":[{"path":"config.go","bytes":120,"sha256":"ab","created":false}]}`
	calls := []llm.ToolCall{{ID: "cm1", Name: "codemode", Input: []byte(`{"program":"return 1","lane":"stage"}`)}}
	msgs := replayMessages(calls, []llm.ToolResult{{CallID: "cm1", Content: envelope}})
	m := newTestModel()
	out, _ := simulate(m, m.replay(msgs, 3, nil))
	out = ansi.Strip(out)
	if !strings.Contains(out, "▸ #1 codemode · receipt only (2 calls, 28ms)") {
		t.Fatalf("replay row: %q", out)
	}
	it, ok := m.items.Get(1)
	if !ok || it.Display != nil || it.Failed {
		t.Fatalf("a replayed call has no live record or outer status: %+v", it)
	}
	for _, want := range []string{"status: ok", "calls: 2", "elapsed: 28ms", "applied: config.go", "Full command details were not saved."} {
		if !strings.Contains(it.Body, want) {
			t.Errorf("receipt body lacks %q:\n%s", want, it.Body)
		}
	}
	// The pager pages the receipt, not the raw envelope JSON.
	m.openPager(it)
	if got := m.pager.vp.GetContent(); got != it.Body {
		t.Fatalf("pager body = receipt body:\n%s", got)
	}
}

// A missing, malformed or older receipt says so instead of inventing facts.
func TestReplayCodemodeReceiptUnavailable(t *testing.T) {
	calls := []llm.ToolCall{{ID: "cm1", Name: "codemode", Input: []byte(`{"program":"x","lane":"live"}`)}}
	for _, c := range []struct {
		name    string
		results []llm.ToolResult
	}{
		{"missing", nil},
		{"malformed", []llm.ToolResult{{CallID: "cm1", Content: "{not json"}}},
		{"older", []llm.ToolResult{{CallID: "cm1", Content: `{"status":"error","message":"boom"}`}}},
		{"older version", []llm.ToolResult{{CallID: "cm1", Content: fmt.Sprintf(`{"version":%d,"status":"failed","message":"boom"}`, tools.CodemodeEnvelopeVersion-1)}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTestModel()
			out, _ := simulate(m, m.replay(replayMessages(calls, c.results), 3, nil))
			if !strings.Contains(ansi.Strip(out), "codemode · receipt only (details unavailable)") {
				t.Fatalf("row: %q", ansi.Strip(out))
			}
			if it, _ := m.items.Get(1); it.Body != "details unavailable" {
				t.Fatalf("body: %q", it.Body)
			}
		})
	}
}
