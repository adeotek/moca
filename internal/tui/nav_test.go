package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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
		// The codemode activity row names the program's lane and size; the
		// default lane is stage, and a trailing newline is not a line.
		{"codemode", `{"program":"a\nb\n","lane":"live"}`, "program (live lane, 2 lines)"},
		{"codemode", `{"program":"return 1"}`, "program (stage lane, 1 line)"},
		{"codemode", `{"lane":"live"}`, "program (live lane)"},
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

// ↑/↓ walk the whole history, commands included: a recalled command entry
// (/model, /effort high) must not open the autocomplete dropdown, which would
// swallow both arrows and freeze the browse; the dropdown returns on the
// first edit.
func TestHistoryWalksCommandsWithoutDropdown(t *testing.T) {
	m := newAgentModel(t)
	m.input.LoadHistory([]string{"first prompt", "/effort high", "/model", "last thing"})
	m.syncTextarea()
	step := func(k, want string) {
		t.Helper()
		m.Update(key(k))
		if got := m.input.Buffer(); got != want {
			t.Fatalf("%s: buffer %q, want %q", k, got, want)
		}
		if got := m.ta.Value(); got != want {
			t.Fatalf("%s: textarea %q, want %q", k, got, want)
		}
		if d := m.dropdown(); d != nil {
			t.Fatalf("%s: a recalled entry must not open the dropdown: %+v", k, d)
		}
	}
	step("up", "last thing")
	step("up", "/model")
	step("up", "/effort high")
	step("up", "first prompt")
	step("up", "first prompt") // the oldest entry: nothing older to recall
	step("down", "/effort high")
	step("down", "/model")
	step("down", "last thing")
	step("down", "")
	// The first edit clears the recall: the autocomplete is back on the
	// command word (the argument list opens on the space).
	m.Update(key("up"))
	m.Update(key("up"))
	if m.input.Buffer() != "/model" {
		t.Fatalf("re-recall: %q", m.input.Buffer())
	}
	typeText(m, " ")
	if m.input.FromHistory() {
		t.Fatal("typing must clear the recall mark")
	}
	if d := m.dropdown(); d == nil || d.cmd != "model" {
		t.Fatalf("the dropdown must return after an edit: %+v", d)
	}
}

// ctrl+r with nothing remembered still answers: the panel says so and esc
// cancels the search. (The plan's row 13 expected the empty row to be
// unreachable; at this tree the history branch returns its state before the
// empty-list guard, so this pins the behaviour rather than fixing it. The
// "esc must not interrupt" half is ctrl+r's own busy refusal: a search never
// opens over a run, so esc always reaches the run only when no search is up.)
func TestCtrlRWithEmptyHistory(t *testing.T) {
	m := newTestModel()
	m.Update(key("ctrl+r"))
	if d := m.dropdown(); d == nil || !d.hist || len(d.items) != 0 {
		t.Fatalf("the empty search state must be up: %+v", d)
	}
	if v := m.View().Content; !strings.Contains(v, "no history matches") {
		t.Fatalf("the panel must say the history is empty:\n%s", v)
	}
	m.Update(key("esc"))
	if m.histSearch {
		t.Fatal("esc must cancel the search")
	}
	// With a run in flight ctrl+r is refused, so no search sits between the
	// user and the interrupt.
	cancelled := false
	m.running, m.cancel = true, func() { cancelled = true }
	m.Update(key("ctrl+r"))
	if m.histSearch || m.dropdown() != nil {
		t.Fatal("no history search may open over a run")
	}
	m.Update(key("esc"))
	if !cancelled {
		t.Fatal("esc with no search up interrupts the run")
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

// G lands on the match its own offset names, with the header counting the same
// one: the viewport's GotoBottom re-derives its selection (findNearestMatch,
// the rule matchAt mirrors), so G must not drop that agreement — the next n/N
// step the bold selection and the `cur/hits` counter together (V3-5). N steps
// back from there to the first match.
func TestPagerGotoBottomResyncsTheSelection(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 40; i++ {
		body.WriteString("filler line\n")
	}
	body.WriteString("needle one\n")
	for i := 0; i < 40; i++ {
		body.WriteString("filler line\n")
	}
	body.WriteString("needle two\n")
	m := newTestModel()
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: body.String()})
	m.Update(key("/"))
	typeText(m, "needle")
	m.Update(key("enter"))
	first := m.pager.vp.View() // the first match, selected
	m.Update(key("n"))
	second := m.pager.vp.View() // the second match, selected
	if second == first {
		t.Fatal("setup: n does not move the rendered selection")
	}
	m.Update(key("g"))
	m.Update(key("G"))
	if m.pager.cur != 1 {
		t.Fatalf("G names the last match its offset reaches: cur=%d, want 1", m.pager.cur)
	}
	if got := m.pager.vp.View(); got != second {
		t.Fatalf("G must select the match its offset names (the bold selection):\n got %q\nwant %q",
			ansi.Strip(strings.Join(strings.Split(got, "\n")[:2], "|")),
			ansi.Strip(strings.Join(strings.Split(second, "\n")[:2], "|")))
	}
	m.Update(key("N"))
	if m.pager.cur != 0 {
		t.Fatalf("N steps back from the re-derived selection: cur=%d, want 0", m.pager.cur)
	}
	if got := m.pager.vp.View(); got != first {
		t.Fatalf("N after G renders the first match selected:\n got %q\nwant %q",
			ansi.Strip(strings.Join(strings.Split(got, "\n")[:2], "|")),
			ansi.Strip(strings.Join(strings.Split(first, "\n")[:2], "|")))
	}
}

// wrappedProse is n lines of exactly cells ASCII cells. At a pager width that
// does not divide cells, every one of them is more than one visual row — the
// only fixture shape that tells the viewport's row offset apart from a
// content line number.
func wrappedProse(n, cells int) string {
	return strings.Repeat(strings.Repeat("l", cells)+"\n", n)
}

// A soft-wrapped body scrolls in rows, not lines: the viewport's offset counts
// visual rows, so search must land on the matched line's row or the header
// names a hit the screen does not show. A 150-cell body line at width 60 is
// three rows, so a match 80 lines down sits 240 rows down.
func TestPagerSearchRevealsTheMatchOnAWrappedBody(t *testing.T) {
	body := wrappedProse(80, 150) + "the WRAPPEDNEEDLE lands here\n" + wrappedProse(10, 150)
	p := newPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: body}, 60, 24, "#00ff00")
	p.query = "wrappedneedle"
	p.search()
	if p.hits != 1 || p.cur != 0 {
		t.Fatalf("one hit, selected: hits=%d cur=%d", p.hits, p.cur)
	}
	view := ansi.Strip(p.view(false))
	if !strings.Contains(view, "WRAPPEDNEEDLE") {
		t.Fatalf("the match must be on screen (yoff=%d, the line number):\n%s", p.vp.YOffset(), view)
	}
	if head := strings.Split(view, "\n")[0]; !strings.Contains(head, "/wrappedneedle 1/1") {
		t.Fatalf("counter: %q", head)
	}
}

// G means the end of the body, and with a query applied it names the last
// match — never 0/N with the last match in view — and n steps on from there to
// the first, scrolled into view. A wrapped body is where the counter and the
// viewport's own selection part company.
func TestPagerGotoBottomNamesTheLastMatchOnAWrappedBody(t *testing.T) {
	body := "needle one\n" + wrappedProse(40, 150) + "needle two\n" +
		wrappedProse(40, 150) + "needle three\n" + wrappedProse(20, 150)
	p := newPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: body}, 60, 24, "#00ff00")
	p.query = "needle"
	p.search()
	if p.hits != 3 || p.cur != 0 {
		t.Fatalf("apply: hits=%d cur=%d", p.hits, p.cur)
	}
	p.update(key("G"))
	if p.cur != 2 {
		t.Fatalf("G names the last match: cur=%d, want 2", p.cur)
	}
	if head := strings.Split(ansi.Strip(p.view(false)), "\n")[0]; !strings.Contains(head, "/needle 3/3") {
		t.Fatalf("counter after G: %q", head)
	}
	p.update(key("n"))
	if p.cur != 0 {
		t.Fatalf("n wraps to the first match: cur=%d", p.cur)
	}
	if view := ansi.Strip(p.view(false)); !strings.Contains(view, "needle one") {
		t.Fatalf("n scrolls the first match into view:\n%s", view)
	}
}

// A step is computed from the pager's own counter, never from the viewport's
// selection index: that index is re-derived from the offset on every scroll —
// and lost (-1) once the offset passes the last match — so stepping beside it
// used to highlight a different match than the header named, leaving the bold
// hit off screen while the counter said 2/3. The plain highlight is reverse
// only and the selected one carries the accent, so the rendered row is what
// tells the two apart.
func TestPagerStepAfterScrollSelectsTheCountedMatch(t *testing.T) {
	body := "needle ALPHA\n" + wrappedProse(30, 150) + "needle BRAVO\n" +
		wrappedProse(30, 150) + "needle CHARLIE\n" + wrappedProse(30, 150)
	p := newPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: body}, 60, 12, "#00ff00")
	sel := p.vp.SelectedHighlightStyle.Render("needle")
	if sel == "needle" {
		t.Fatal("the fixture renders no selected-match styling to look for")
	}
	selected := func() string {
		for _, row := range strings.Split(p.view(false), "\n") {
			if strings.Contains(row, sel) {
				return ansi.Strip(row)
			}
		}
		return ""
	}
	counter := func() string { return ansi.Strip(strings.Split(p.view(false), "\n")[0]) }
	p.query = "needle"
	p.search()
	if got := selected(); !strings.Contains(got, "ALPHA") {
		t.Fatalf("the search must select the first match: %q", got)
	}
	// Scroll past every match; the viewport's own index is none after this.
	for i := 0; i < 10; i++ {
		p.update(key("pgdown"))
	}
	p.update(key("n"))
	if p.cur != 1 || !strings.Contains(counter(), "/needle 2/3") {
		t.Fatalf("counter: cur=%d head=%q", p.cur, counter())
	}
	if got := selected(); !strings.Contains(got, "BRAVO") {
		t.Fatalf("the selected match must be the one the counter names (2/3, BRAVO): %q", got)
	}
	p.update(key("N"))
	if got := selected(); !strings.Contains(got, "ALPHA") {
		t.Fatalf("N must step back to the counted match (1/3, ALPHA): %q", got)
	}
	// G names the last match even from a scrolled window; n then wraps.
	p.update(key("G"))
	if !strings.Contains(counter(), "/needle 3/3") {
		t.Fatalf("after G: %q", counter())
	}
	p.update(key("n"))
	if got := selected(); !strings.Contains(got, "ALPHA") {
		t.Fatalf("n after G must wrap to the first match, selected: %q", got)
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
	// Outside the field — the query applied, nothing being typed — a paste
	// is dropped entirely: the pager owns the keyboard and there is no
	// field to type into, so it must land in neither the query nor the
	// draft behind the alt screen.
	m.Update(tea.PasteMsg{Content: "nowhere"})
	if m.pager.query != "hello" || m.ta.Value() != "" {
		t.Fatalf("a paste outside the query field must be dropped: query %q draft %q", m.pager.query, m.ta.Value())
	}
	// The key list over the pager is the same shape: a paste while its
	// query is not being typed is dropped, not routed to the draft the
	// overlay hides.
	m.Update(key("ctrl+/"))
	if m.help == nil {
		t.Fatal("ctrl+/ must open the key list over the pager")
	}
	m.Update(tea.PasteMsg{Content: "nowhere"})
	if m.help.query != "" || m.ta.Value() != "" {
		t.Fatalf("a paste outside the overlay's query field must be dropped: query %q draft %q", m.help.query, m.ta.Value())
	}
	m.Update(key("ctrl+/"))
	if m.help != nil {
		t.Fatal("ctrl+/ must close the key list")
	}
	m.pager = nil
	m.Update(tea.PasteMsg{Content: "to the draft"})
	if m.ta.Value() != "to the draft" {
		t.Fatalf("with no pager a paste lands in the composer: %q", m.ta.Value())
	}
}

// A pasted query never breaks the header row it is rendered in — at every
// width: the suffix gives way richest-first, so at a narrow width the state
// segments (including the query itself) are dropped before the title's
// minimum budget, and the header stays exactly one row that still names
// the item.
func TestPagerSearchPasteStaysOnOneRow(t *testing.T) {
	for _, w := range []int{120, 50, 30} {
		m := newTestModel()
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: "hello one\nhello two\n"})
		m.Update(key("/"))
		m.Update(tea.PasteMsg{Content: "hello\nworld"})
		head := strings.Split(ansi.Strip(m.pager.view(false)), "\n")[0]
		if got := lipgloss.Width(head); got > w {
			t.Fatalf("width %d: the header row is %d cells: %q", w, got, head)
		}
		if !strings.HasPrefix(head, "#1") {
			t.Fatalf("width %d: the header must keep naming the item: %q", w, head)
		}
		if w >= 120 && !strings.Contains(head, "/hello world▏") {
			t.Fatalf("width %d: the typed query is on the header row: %q", w, head)
		}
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

// The suffix's segment order is part of the spec (SPECS §3.5: richest first —
// the close hint, then the search state, then item navigation), and a width
// check cannot see a reordering: the row still fits at every width.
func TestPagerHeaderSegmentOrder(t *testing.T) {
	body := strings.Repeat("needle line\n", 40)
	p := newPager(Item{N: 3, Kind: "tool", Line: "▸ #3 edit a.go", Body: body}, 80, 24, "#00ff00")
	head := ansi.Strip(strings.Split(p.view(false), "\n")[0])
	// The idle state: the close hint, then the scroll position and the way
	// into search, then the item keys.
	at := -1
	for _, seg := range []string{"q close", "% · / search", keyItemPrev + "/" + keyItemNext + " prev/next"} {
		i := strings.Index(head, seg)
		if i < 0 {
			t.Fatalf("the header lacks %q: %q", seg, head)
		}
		if i < at {
			t.Fatalf("%q is out of order in %q", seg, head)
		}
		at = i
	}
	// An applied query takes the same slot: the counter between the close
	// hint and the navigation keys.
	p.query = "needle"
	p.search()
	head = ansi.Strip(strings.Split(p.view(false), "\n")[0])
	q, c, n := strings.Index(head, "q close"), strings.Index(head, "/needle 1/40"), strings.Index(head, "prev/next")
	if q < 0 || c < 0 || n < 0 || !(q < c && c < n) {
		t.Fatalf("query segments out of order: %q", head)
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
	m.items.AddTool(codemodeCall(), tools.Result{CodemodeDisplay: codemodePagerRecord(), Content: envelopeJSON(`"value":null,"text":["done"],"log":["l1"],"calls":2,"ms":28}`)}, m.width)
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

// A model refresh that lands while the pager owns the screen must not open a
// picker behind it: the list would be invisible while owning the keys, and a
// bare enter would choose a model the user never saw (Task 5 row 2). The
// request waits for the close and is discarded when a layer supersedes it.
func TestLateModelRefreshWaitsForThePager(t *testing.T) {
	m := newAgentModel(t)
	openPager(m)
	m.Update(modelsRefreshedMsg{})
	if m.pick != nil {
		t.Fatal("the picker must not open behind the pager")
	}
	// Enter reaches the pager, not an unseen list: no choice is made.
	m.Update(key("enter"))
	if m.pick != nil {
		t.Fatalf("enter chose from an unseen picker: %+v", m.pick)
	}
	m.Update(key("q"))
	if m.pager != nil {
		t.Fatal("q must close the pager")
	}
	if m.pick == nil {
		t.Fatal("closing the pager opens the deferred picker, visibly")
	}
	// Superseded: a layer the user entered while the pager was up wins, and
	// the stale request is dropped instead of popping over it.
	m.pick = nil
	openPager(m)
	m.Update(modelsRefreshedMsg{})
	m.login = &loginState{}
	m.Update(key("q"))
	if m.pick != nil {
		t.Fatal("a superseded refresh must not open its picker over the login")
	}
	if m.pendingModels != nil {
		t.Fatal("the superseded request is dropped, not replayed later")
	}
	// An approval the run asked while the pager was up supersedes it the
	// same way: the question owns the keys from the moment it appears, and
	// a picker over it would offer an enter that chooses an unseen model
	// mid-question.
	m.login = nil
	openPager(m)
	m.Update(modelsRefreshedMsg{})
	m.approval = &approvalState{approvalMsg: approvalMsg{
		q:     tools.Question{Kind: "shell", Subject: "true", Detail: "true"},
		reply: make(chan tools.Answer, 1),
	}}
	m.Update(key("q"))
	if m.pick != nil {
		t.Fatal("a superseded refresh must not open its picker over a pending approval")
	}
	if m.pendingModels != nil {
		t.Fatal("the superseded request is dropped, not replayed over the approval")
	}
	// A deferred refresh that failed still opens its picker on the close, but
	// its warning is scrollback output: it must leave with the release tick,
	// never into the alt buffer the renderer has not left yet.
	m.approval = nil
	openPager(m)
	m.Update(modelsRefreshedMsg{err: fmt.Errorf("listing failed")})
	_, closeCmd := m.Update(key("q"))
	if m.pager != nil || m.pick == nil {
		t.Fatalf("closing the pager releases the deferred refresh: pager=%v pick=%v", m.pager != nil, m.pick != nil)
	}
	if got := printed(closeCmd); strings.Contains(got, "listing failed") {
		t.Fatalf("the deferred warning printed before the alt-screen release: %q", got)
	}
	if len(m.held) == 0 {
		t.Fatal("the deferred warning must be held until the release tick")
	}
	if _, rel := m.Update(releaseMsg{}); !strings.Contains(printed(rel), "listing failed") {
		t.Fatalf("the held warning did not leave on release: %q", printed(rel))
	}
}

// A refresh deferred by the Ctrl+/ overlay is consumed by that view's close
// just like the pager's: the picker opens on the way back, and no later close
// resurrects a request. /clear drops a held one — it starts a new transcript,
// so its picker would land over the wrong session (Task 5 row 2).
func TestLateModelRefreshReleasedByTheHelpClose(t *testing.T) {
	m := newAgentModel(t)
	m.Update(key("ctrl+/"))
	if m.help == nil {
		t.Fatal("ctrl+/ must open the key list")
	}
	m.Update(modelsRefreshedMsg{})
	if m.pick != nil || m.pendingModels == nil {
		t.Fatalf("the picker must wait for the overlay: pick=%v pending=%v", m.pick != nil, m.pendingModels != nil)
	}
	m.Update(key("ctrl+/")) // the documented toggle is the overlay's own close path
	if m.help != nil {
		t.Fatal("the second ctrl+/ must close the key list")
	}
	if m.pendingModels != nil {
		t.Error("the deferred refresh leaked past the close")
	}
	if m.pick == nil {
		t.Error("the deferred picker did not open on close")
	}
	// A request held when the session is replaced is dropped, not replayed:
	// the next pager close in the new session must stay quiet.
	m.pick = nil
	late := modelsRefreshedMsg{}
	m.pendingModels = &late
	simulate(m, m.restartSession())
	if m.pendingModels != nil {
		t.Error("/clear must drop the held refresh")
	}
	openPager(m)
	m.Update(key("q"))
	if m.pick != nil || m.pendingModels != nil {
		t.Fatalf("a cleared refresh popped over a later pager close: pick=%v pending=%v", m.pick != nil, m.pendingModels != nil)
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
	envelope := envelopeJSON(`"value":{"n":1},"text":["done"],"calls":2,"ms":28,`) +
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
		{"malformed", []llm.ToolResult{{CallID: "cm1", Content: `{"version":1,`}}},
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

// An envelope whose effect ledger carries an outcome_unknown replays as the
// ambiguity it is: the status is never a bare ok, the content-free ledger row
// names the op and the cause with the "may have run" sentence, and the
// one-line tail carries it too (a collapsed item shows only that row).
func TestReplayCodemodeReceiptUnknownEffect(t *testing.T) {
	envelope := envelopeJSON(`"value":null,"text":[],"calls":1,"ms":42,`) +
		`"effects":[{"seq":1,"op":"shell","outcome":"outcome_unknown","cause":"timeout"}]}`
	calls := []llm.ToolCall{{ID: "cm1", Name: "codemode", Input: []byte(`{"program":"x","lane":"live"}`)}}
	m := newTestModel()
	mlsgs := replayMessages(calls, []llm.ToolResult{{CallID: "cm1", Content: envelope}})
	out, _ := simulate(m, m.replay(mlsgs, 3, nil))
	it, ok := m.items.Get(1)
	if !ok {
		t.Fatal("no replayed item")
	}
	for _, want := range []string{
		"status: ok (1 effect outcome unknown)",
		"effects:",
		"effect 1: shell outcome unknown (cause timeout)",
		"it may have run",
	} {
		if !strings.Contains(it.Body, want) {
			t.Errorf("receipt body lacks %q:\n%s", want, it.Body)
		}
	}
	if strings.Contains(it.Body, "status: ok\n") {
		t.Errorf("the status line is a bare ok over an unknown effect:\n%s", it.Body)
	}
	if !strings.Contains(ansi.Strip(out), "1 effect unknown") {
		t.Errorf("the replayed row must carry the ambiguity: %q", ansi.Strip(out))
	}
}

// A crash-recovered call's stored content is the journal's plain-text receipt,
// not an envelope. It is the only durable fact about that call and it carries
// the safety sentence, so the replay pages it — a versioned-but-unreadable
// payload stays "details unavailable", prose does not.
func TestReplayCodemodeRecoveredReceipt(t *testing.T) {
	const receipt = "moca restarted before this call's result was recorded. Its command left a journal: " +
		"0 completed, 0 refused, 0 not started, 1 outcome unknown.\n" +
		"- outcome unknown: shell (effect 1, cause timeout) — it may have run; check its effects before continuing\n" +
		"No command was re-executed or retried: an unknown outcome is not evidence that a command did not run."
	calls := []llm.ToolCall{{ID: "cm1", Name: "codemode", Input: []byte(`{"program":"x","lane":"live"}`)}}
	m := newTestModel()
	mlsgs := replayMessages(calls, []llm.ToolResult{{CallID: "cm1", Content: receipt}})
	out, _ := simulate(m, m.replay(mlsgs, 3, nil))
	it, ok := m.items.Get(1)
	if !ok {
		t.Fatal("no replayed item")
	}
	if !strings.HasPrefix(it.Body, "recovered receipt:") || !strings.Contains(it.Body, "it may have run") {
		t.Fatalf("the recovered receipt must keep its warning:\n%s", it.Body)
	}
	if strings.Contains(it.Body, "details unavailable") {
		t.Fatalf("a plain receipt is not unreadable:\n%s", it.Body)
	}
	if !strings.Contains(ansi.Strip(out), "codemode · receipt only (recovered)") {
		t.Fatalf("row: %q", ansi.Strip(out))
	}
}

// Plain prose is not a crash receipt. A call refused before the guest ran (an
// invalid argument list) answers with a plain error string, and a recovered
// panic answers with one too: neither may be paged as `recovered receipt:`,
// which claims moca restarted and left a journal. They keep the unavailable
// wording; only the recovery path's own opening sentence is paged as written.
func TestReplayCodemodePlainErrorIsNotARecoveredReceipt(t *testing.T) {
	for _, content := range []string{
		`invalid arguments for codemode: json: cannot unmarshal string into Go value of type codemode.Input`,
		`internal error in codemode: runtime error: index out of range — this is a moca bug, not your input`,
		`{"version":1,"status":"failed"`,
	} {
		if isPlainReceipt(content) {
			t.Fatalf("isPlainReceipt(%q) = true", content)
		}
		if got := codemodeReceiptBody(content); got != "details unavailable" {
			t.Fatalf("codemodeReceiptBody(%q) = %q, want the unavailable wording", content, got)
		}
		if got := codemodeReceiptRow(content); got != "· receipt only (details unavailable)" {
			t.Fatalf("codemodeReceiptRow(%q) = %q", content, got)
		}
	}
}

// ---- the key catalog's behavioural parity (Task 4 Step 5) ----

// TestKeyCatalogEveryRowActs drives every catalog row's keys through Update in
// the row's own context and asserts the documented action. Presence in the
// list is not parity (V4-8) — the numbered pager's keys are a switch in
// pagerModel.update, not a keymap the catalog could be derived from — so every
// row is exercised where it lives, `[`/`]`, n/N and Ctrl+/ itself included.
func TestKeyCatalogEveryRowActs(t *testing.T) {
	cat := keyCatalog(defaultKeyMaps())
	if n := keyRowCount(cat); n < 60 {
		t.Fatalf("the catalog holds %d rows: the parity legs would pass vacuously", n)
	}
	for _, ctx := range cat {
		for _, row := range ctx.rows {
			for _, k := range row.keys {
				t.Run(ctx.name+"/"+row.id+"/"+k, func(t *testing.T) { probeKeyRow(t, ctx.name, row.id, k) })
			}
			if row.typed != "" {
				t.Run(ctx.name+"/"+row.id+"/typed-"+row.typed, func(t *testing.T) { probeTypedRow(t, ctx.name, row.id, row.typed) })
			}
		}
	}
}

func probeKeyRow(t *testing.T, ctx, id, k string) {
	t.Helper()
	switch ctx {
	case "composer":
		probeComposerRow(t, id, k)
	case "run & quit":
		probeRunRow(t, id, k)
	case "command & file completion":
		probeDropdownRow(t, id, k)
	case "pickers":
		probePickerRow(t, id, k)
	case "approvals":
		probeApprovalRow(t, id, k)
	case "login & setup":
		probeLoginRow(t, id, k)
	case "numbered pager":
		probePagerRow(t, id, k)
	case "help overlay":
		probeHelpRow(t, id, k)
	default:
		t.Fatalf("no probe for context %q", ctx)
	}
}

func probeTypedRow(t *testing.T, ctx, id, typed string) {
	t.Helper()
	switch ctx + "/" + id {
	case "command & file completion/slash":
		m := newTestModel()
		m.Update(keyMsg(typed))
		d := m.dropdown()
		if d == nil || d.hist || d.mention || len(d.items) == 0 {
			t.Fatalf("typing %q must open the command dropdown: %+v", typed, d)
		}
	case "command & file completion/mention":
		m := newTestModel()
		m.files = []string{"cmd/moca/main.go", "docs/readme.md"}
		m.Update(keyMsg("@"))
		d := m.dropdown()
		if d == nil || !d.mention || len(d.items) == 0 {
			t.Fatalf("typing %q must open the file completion: %+v", typed, d)
		}
	default:
		t.Fatalf("no typed probe for %s/%s", ctx, id)
	}
}

// drafter builds a composer model with a draft, the textarea synced and the
// cursor at a known end.
func drafter(draft string, atEnd bool) *model {
	m := newTestModel()
	m.input.SetBuffer(draft)
	m.syncTextarea()
	if atEnd {
		m.ta.MoveToEnd()
	} else {
		m.ta.MoveToBegin()
	}
	return m
}

func probeComposerRow(t *testing.T, id, k string) {
	t.Helper()
	if field, ok := strings.CutPrefix(id, "composer."); ok {
		probeComposerWidget(t, field, k)
		return
	}
	m := drafter("", false)
	switch id {
	case "send":
		// The documented action is the send itself: a configured composer
		// starts a run and echoes the draft as the user line. The
		// buffer-clear half alone would also pass on a refusal (Task 5 row 7),
		// so it is asserted beside the run, not instead of it.
		m = newAgentModel(t)
		m.input.SetBuffer("hello")
		m.syncTextarea()
		m.ta.MoveToEnd()
		m.Update(keyFrom(t, k))
		if !m.running || m.runDone == nil {
			t.Fatalf("%s must start a run (running=%v)", k, m.running)
		}
		if m.lastKind != kindUser {
			t.Fatalf("%s must echo the sent draft as the user line", k)
		}
		if got := m.input.Buffer(); got != "" {
			t.Fatalf("%s must clear the draft it sent (buffer %q)", k, got)
		}
	case "newline":
		m = drafter("a", true)
		m.Update(keyFrom(t, k))
		if got := m.input.Buffer(); got != "a\n" {
			t.Fatalf("%s must insert a newline, buffer %q", k, got)
		}
	case "paste":
		// The row's action is the app's clipboard read: the fake reader stands
		// in for atotto/clipboard, and the returned message takes the same
		// Prepare/paste-chip path a bracketed paste does.
		old := readClipboard
		t.Cleanup(func() { readClipboard = old })
		readClipboard = func() (string, error) { return "clip", nil }
		m.input.SetBuffer("ab")
		m.syncTextarea()
		m.ta.MoveToBegin()
		_, cmd := m.Update(keyFrom(t, k))
		if cmd == nil {
			t.Fatalf("%s must start a clipboard read", k)
		}
		m.Update(cmd())
		if got := m.input.Buffer(); got != "clipab" {
			t.Fatalf("%s must insert the clipboard at the cursor, buffer %q", k, got)
		}
	case "help":
		m.Update(keyFrom(t, k))
		if m.help == nil {
			t.Fatalf("%s must open the key list", k)
		}
	case "pagerLast":
		m.items.AddThinking("one", 0)
		m.items.AddThinking("two", 0)
		m.Update(keyFrom(t, k))
		if m.pager == nil || m.pager.n != 2 {
			t.Fatalf("%s must open the latest item", k)
		}
	case "pagerThinking":
		m.items.AddThinking("one", 0)
		m.items.AddTool(llm.ToolCall{Name: "read"}, tools.Result{Summary: "x"}, m.width)
		m.Update(keyFrom(t, k))
		if m.pager == nil || m.pager.n != 1 {
			t.Fatalf("%s must open the latest thinking block", k)
		}
	case "cycleMode":
		m = newAgentModel(t)
		before := m.agent.Mode()
		m.Update(keyFrom(t, k))
		if got := m.agent.Mode(); got == before {
			t.Fatalf("%s must cycle the permission mode (still %s)", k, got)
		}
	case "cycleEffort":
		m = newThinkingAgentModel(t)
		before := m.agent.Status().Effort
		m.Update(keyFrom(t, k))
		if got := m.agent.Status().Effort; got == before {
			t.Fatalf("%s must cycle the effort level (still %q)", k, got)
		}
	case "histSearch":
		// The row's action is the search, not the flag: the draft becomes the
		// query and the dropdown becomes history matches (dropdown()).
		seedHistory(m, "older prompt", "newer prompt")
		m.input.SetBuffer("new")
		m.syncTextarea()
		m.Update(keyFrom(t, k))
		if !m.histSearch {
			t.Fatalf("%s must start the history search", k)
		}
		d := m.dropdown()
		if d == nil || !d.hist || len(d.items) != 1 || d.items[0].full != "newer prompt" {
			t.Fatalf("%s must search the history with the draft as the query: %+v", k, d)
		}
	case "chips":
		m.input.Paste(strings.Repeat("line\n", chipThreshold+5))
		m.syncTextarea()
		if !strings.Contains(m.input.Buffer(), "[paste ") {
			t.Fatal("the paste must chip first")
		}
		m.Update(keyFrom(t, k))
		if strings.Contains(m.input.Buffer(), "[paste ") {
			t.Fatalf("%s must expand the paste chips", k)
		}
	default:
		t.Fatalf("no composer probe for %q", id)
	}
}

func probeComposerWidget(t *testing.T, field, k string) {
	t.Helper()
	key := keyFrom(t, k)
	// cursorOf / valueOf read the widget's own state.
	run := func(m *model) { m.Update(key) }
	switch field {
	case "CharacterForward":
		m := drafter("abcdef", false)
		before := m.ta.Column()
		run(m)
		if m.ta.Column() <= before {
			t.Fatalf("%s: column %d → %d, want forward", k, before, m.ta.Column())
		}
	case "CharacterBackward":
		m := drafter("abcdef", true)
		before := m.ta.Column()
		run(m)
		if m.ta.Column() >= before {
			t.Fatalf("%s: column %d → %d, want backward", k, before, m.ta.Column())
		}
	case "WordForward":
		m := drafter("foo bar baz", false)
		before := m.ta.Column()
		run(m)
		if m.ta.Column() <= before {
			t.Fatalf("%s: column %d → %d, want a word forward", k, before, m.ta.Column())
		}
	case "WordBackward":
		m := drafter("foo bar baz", true)
		before := m.ta.Column()
		run(m)
		if m.ta.Column() >= before {
			t.Fatalf("%s: column %d → %d, want a word backward", k, before, m.ta.Column())
		}
	case "LineNext":
		m := drafter("abc\ndef", false)
		run(m)
		if m.ta.Line() != 1 {
			t.Fatalf("%s must move to the next line, on line %d", k, m.ta.Line())
		}
		if k == "down" {
			// The row's condition: on a single-line draft the same key walks
			// prompt history instead (app.go's down branch), which the
			// two-line case above never reaches.
			m := drafter("", true)
			seedHistory(m, "one", "two")
			m.input.SetBuffer("draft")
			m.syncTextarea()
			m.ta.MoveToEnd()
			m.Update(keyFrom(t, "up"))
			if got := m.input.Buffer(); got != "two" {
				t.Fatalf("up must recall the previous prompt first, buffer %q", got)
			}
			m.Update(keyFrom(t, k))
			if got := m.input.Buffer(); got != "draft" {
				t.Fatalf("%s on a single-line draft must return to the draft, buffer %q", k, got)
			}
		}
	case "LinePrevious":
		m := drafter("abc\ndef", true)
		run(m)
		if m.ta.Line() != 0 {
			t.Fatalf("%s must move to the previous line, on line %d", k, m.ta.Line())
		}
		if k == "up" {
			// The row's condition: a single-line draft sends the key to prompt
			// history (app.go's up branch), and the recalled prompt must reach
			// the textarea too.
			m := drafter("", true)
			seedHistory(m, "one", "two")
			m.input.SetBuffer("draft")
			m.syncTextarea()
			m.ta.MoveToEnd()
			m.Update(keyFrom(t, k))
			if got := m.input.Buffer(); got != "two" {
				t.Fatalf("%s on a single-line draft must recall the previous prompt, buffer %q", k, got)
			}
			if got := m.ta.Value(); got != "two" {
				t.Fatalf("%s must show the recalled prompt in the textarea, value %q", k, got)
			}
		}
	case "DeleteWordBackward":
		m := drafter("foo bar", true)
		run(m)
		if got := m.ta.Value(); got != "foo " {
			t.Fatalf("%s must delete the word before the cursor, value %q", k, got)
		}
	case "DeleteWordForward":
		m := drafter("foo bar", false)
		run(m)
		if got := m.ta.Value(); got != " bar" {
			t.Fatalf("%s must delete the word after the cursor, value %q", k, got)
		}
	case "DeleteAfterCursor":
		m := drafter("abc", false)
		run(m)
		if got := m.ta.Value(); got != "" {
			t.Fatalf("%s must delete to the end, value %q", k, got)
		}
	case "DeleteBeforeCursor":
		m := drafter("abc", true)
		run(m)
		if got := m.ta.Value(); got != "" {
			t.Fatalf("%s must delete to the start, value %q", k, got)
		}
	case "DeleteCharacterBackward":
		m := drafter("abc", true)
		run(m)
		if got := m.ta.Value(); got != "ab" {
			t.Fatalf("%s must delete backward, value %q", k, got)
		}
	case "DeleteCharacterForward":
		m := drafter("abc", false)
		run(m)
		if got := m.ta.Value(); got != "bc" {
			t.Fatalf("%s must delete forward, value %q", k, got)
		}
	case "LineStart":
		m := drafter("abc", true)
		run(m)
		if m.ta.Column() != 0 {
			t.Fatalf("%s must reach the line start, column %d", k, m.ta.Column())
		}
	case "LineEnd":
		m := drafter("abc", false)
		run(m)
		if m.ta.Column() == 0 {
			t.Fatalf("%s must reach the line end", k)
		}
	case "PageDown":
		m := drafter(strings.Repeat("line\n", 60), false)
		run(m)
		if m.ta.Line() == 0 {
			t.Fatalf("%s must page down", k)
		}
	case "PageUp":
		m := drafter(strings.Repeat("line\n", 60), true)
		before := m.ta.Line()
		run(m)
		if m.ta.Line() >= before {
			t.Fatalf("%s must page up (line %d → %d)", k, before, m.ta.Line())
		}
	case "InputBegin":
		m := drafter("abc\ndef", true)
		run(m)
		if m.ta.Line() != 0 || m.ta.Column() != 0 {
			t.Fatalf("%s must reach the draft start, %d:%d", k, m.ta.Line(), m.ta.Column())
		}
	case "InputEnd":
		m := drafter("abc\ndef", false)
		run(m)
		if m.ta.Line() != 1 {
			t.Fatalf("%s must reach the draft end, line %d", k, m.ta.Line())
		}
	case "CapitalizeWordForward":
		m := drafter("foo bar", false)
		run(m)
		if got := m.ta.Value(); got != "Foo bar" {
			t.Fatalf("%s must capitalize the next word, value %q", k, got)
		}
	case "LowercaseWordForward":
		m := drafter("FOO bar", false)
		run(m)
		if got := m.ta.Value(); got != "foo bar" {
			t.Fatalf("%s must lowercase the next word, value %q", k, got)
		}
	case "UppercaseWordForward":
		m := drafter("foo bar", false)
		run(m)
		if got := m.ta.Value(); got != "FOO bar" {
			t.Fatalf("%s must uppercase the next word, value %q", k, got)
		}
	case "SelectCharacterForward", "SelectCharacterBackward", "SelectWordForward", "SelectWordBackward", "SelectLineUp", "SelectLineDown":
		// A selection grows away from the cursor: forward keys start at the
		// draft's start (or the first line), backward keys at its end.
		atEnd := strings.HasSuffix(field, "Backward") || field == "SelectLineUp"
		m := drafter("foo bar\nbaz qux", atEnd)
		run(m)
		if !m.ta.HasSelection() || m.ta.SelectedText() == "" {
			t.Fatalf("%s must extend the selection", k)
		}
	case "SelectAll":
		m := drafter("foo bar", false)
		run(m)
		if got := m.ta.SelectedText(); got != "foo bar" {
			t.Fatalf("%s must select the whole draft, got %q", k, got)
		}
	case "CopySelection":
		m := drafter("foo bar", false)
		m.ta.SelectAll()
		_, cmd := m.Update(key)
		if !m.ta.HasSelection() || m.ta.SelectedText() != "foo bar" {
			t.Fatalf("%s must keep the selection it copies", k)
		}
		if cmd == nil {
			t.Fatalf("%s must reach the widget's copy path", k)
		}
	default:
		t.Fatalf("no probe for the textarea field %q", field)
	}
}

// seedHistory puts prompts in the composer's history, oldest first, through
// the same Submit path a sent draft takes.
func seedHistory(m *model, prompts ...string) {
	for _, p := range prompts {
		m.input.SetBuffer(p)
		m.input.Submit()
	}
}

func probeRunRow(t *testing.T, id, k string) {
	t.Helper()
	switch id {
	case "interrupt":
		m := newTestModel()
		m.running = true
		cancelled := false
		m.cancel = func() { cancelled = true }
		m.Update(keyFrom(t, k))
		if !cancelled {
			t.Fatalf("%s must interrupt the run", k)
		}
	case "quit":
		// The row promises two things in order: the first press clears a
		// draft, and on the now-empty draft a second press arms the quit, a
		// third within the second quits. Asserting only the clear would pass
		// on a ctrl+c that can never quit.
		m := drafter("draft", true)
		m.Update(keyFrom(t, k))
		if got := m.input.Buffer(); got != "" {
			t.Fatalf("%s must clear the draft, buffer %q", k, got)
		}
		if m.input.QuitArmed(m.now()) {
			t.Fatal("the first ctrl+c must not arm the quit after clearing")
		}
		m.Update(keyFrom(t, k))
		if !m.input.QuitArmed(m.now()) {
			t.Fatalf("%s on an empty draft must arm the quit", k)
		}
		if m.quitting {
			t.Fatalf("arming the quit must not quit yet")
		}
		m.Update(keyFrom(t, k))
		if !m.quitting {
			t.Fatalf("%s once armed must quit", k)
		}
	default:
		t.Fatalf("no run probe for %q", id)
	}
}

func probeDropdownRow(t *testing.T, id, k string) {
	t.Helper()
	m := drafter("/mod", true)
	if d := m.dropdown(); d == nil {
		t.Fatal("the dropdown must be open to drive it")
	}
	switch id {
	case "move":
		// A query matching several commands, seeded opposite the expected
		// value: a no-op or broken move key must fail here — seeding the
		// boundary made up/down pass vacuously.
		mm := drafter("/", true)
		d := mm.dropdown()
		if d == nil || len(d.items) < 2 {
			t.Fatalf("fixture: the move probe needs a multi-row dropdown: %+v", d)
		}
		if k == "up" {
			d.cursor = 1
		}
		mm.Update(keyFrom(t, k))
		want := 1
		if k == "up" {
			want = 0
		}
		if d.cursor != want {
			t.Fatalf("%s: cursor %d, want %d", k, d.cursor, want)
		}
	case "complete":
		m.Update(keyFrom(t, k))
		if got := m.input.Buffer(); got != "/model " {
			t.Fatalf("%s must complete into the draft, buffer %q", k, got)
		}
	case "enter":
		m.Update(keyFrom(t, k))
		if got := m.input.Buffer(); got != "/model " {
			t.Fatalf("%s must complete a partial word, buffer %q", k, got)
		}
	case "dismiss":
		m.Update(keyFrom(t, k))
		if d := m.dropdown(); d != nil {
			t.Fatalf("%s must dismiss the list", k)
		}
	default:
		t.Fatalf("no dropdown probe for %q", id)
	}
}

// pickProbe builds a picker over three rows and records the callbacks.
func pickProbe() (*model, *[]string) {
	var calls []string
	m := newTestModel()
	m.pick = &pickState{
		title:         "pick one",
		items:         []pickItem{{"a", "row a"}, {"b", "row b"}, {"c", "row c"}},
		onChoose:      func(key string) tea.Cmd { calls = append(calls, "choose:"+key); return nil },
		onDelete:      func(key string) tea.Cmd { calls = append(calls, "delete:"+key); return nil },
		confirmPrompt: func(key string) string { return "delete " + key + "?" },
	}
	return m, &calls
}

func probePickerRow(t *testing.T, id, k string) {
	t.Helper()
	m, calls := pickProbe()
	if id == "choose" {
	} // the picker is already up
	switch id {
	case "move":
		// Seeded opposite the expected value: from the boundary either key
		// would be a no-op and the probe would pass with the handler removed.
		if k == "up" {
			m.pick.cursor = 2
		}
		m.Update(keyFrom(t, k))
		if m.pick.cursor != 1 {
			t.Fatalf("%s: cursor %d, want 1", k, m.pick.cursor)
		}
	case "page":
		if k == "pgdown" {
			m.pick.cursor = 0
		} else {
			m.pick.cursor = 2
		}
		m.Update(keyFrom(t, k))
		want := 2
		if k == "pgup" {
			want = 0
		}
		if m.pick.cursor != want {
			t.Fatalf("%s: cursor %d, want %d", k, m.pick.cursor, want)
		}
	case "firstLast":
		if k == "home" {
			m.pick.cursor = 2
		}
		want := 0
		if k == "end" {
			want = 2
		}
		m.Update(keyFrom(t, k))
		if m.pick.cursor != want {
			t.Fatalf("%s: cursor %d, want %d", k, m.pick.cursor, want)
		}
	case "choose":
		m.Update(keyFrom(t, k))
		if m.pick != nil || len(*calls) != 1 || (*calls)[0] != "choose:a" {
			t.Fatalf("%s must choose the highlighted row: %v pick=%v", k, *calls, m.pick)
		}
	case "cancel":
		m.Update(keyFrom(t, k))
		if m.pick != nil {
			t.Fatalf("%s must cancel the picker", k)
		}
	case "deleteAsk":
		m.Update(keyFrom(t, k))
		if !m.pick.confirm {
			t.Fatalf("%s must ask first", k)
		}
	case "delete":
		m.pick.confirm = true
		m.Update(keyFrom(t, k))
		if len(*calls) != 1 || (*calls)[0] != "delete:a" || m.pick.confirm {
			t.Fatalf("%s must delete the session: %v", k, *calls)
		}
	case "deleteBack":
		m.pick.confirm = true
		m.Update(keyFrom(t, k))
		if len(*calls) != 0 || m.pick.confirm {
			t.Fatalf("%s must keep the session: %v", k, *calls)
		}
	default:
		t.Fatalf("no picker probe for %q", id)
	}
}

func approvalProbe() (*model, chan tools.Answer) {
	reply := make(chan tools.Answer, 4)
	m := newTestModel()
	m.approval = &approvalState{approvalMsg: approvalMsg{
		q:     tools.Question{Kind: "shell", Subject: "python3", Detail: "python3 -c 1", CanAlways: true},
		reply: reply,
	}}
	return m, reply
}

func probeApprovalRow(t *testing.T, id, k string) {
	t.Helper()
	m, reply := approvalProbe()
	switch id {
	case "allowOnce", "allowSession", "allowAlways", "deny", "denyEsc", "confirm":
		m.Update(keyFrom(t, k))
		want := map[string]tools.Answer{
			"allowOnce": tools.AllowOnce, "allowSession": tools.AllowSession,
			"allowAlways": tools.AllowAlways, "deny": tools.Deny,
			"denyEsc": tools.Deny, "confirm": tools.AllowOnce,
		}[id]
		select {
		case got := <-reply:
			if got != want {
				t.Fatalf("%s answered %v, want %v", k, got, want)
			}
		default:
			t.Fatalf("%s did not answer", k)
		}
	case "move":
		before := m.approval.sel
		m.Update(keyFrom(t, k))
		if m.approval.sel == before {
			t.Fatalf("%s must move the selection", k)
		}
		select {
		case <-reply:
			t.Fatalf("%s answered the prompt", k)
		default:
		}
	default:
		t.Fatalf("no approval probe for %q", id)
	}
}

func loginProbe(t *testing.T, step loginStep) *model {
	t.Helper()
	m := newTestModel()
	m.login = &loginState{
		step:          step,
		back:          loginPickProvider,
		provider:      "openai",
		items:         []loginChoice{{key: "api_key", label: "API key"}, {key: "oauth", label: "Subscription"}},
		providerItems: []loginChoice{{key: "openai", label: "openai"}},
		cursor:        0,
	}
	// A real file on disk: the confirmation's y writes providers.<name>.auth
	// through it, and the n must leave it byte-for-byte alone, so both legs
	// have something to read (TestLoginOAuthFlowAndAuthFlip's shape).
	path := filepath.Join(t.TempDir(), "config.jsonc")
	if err := os.WriteFile(path, []byte("{\n  \"model\": \"openai/gpt-6-astra\"\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.ConfigPath = path
	return m
}

func probeLoginRow(t *testing.T, id, k string) {
	t.Helper()
	switch id {
	case "move":
		m := loginProbe(t, loginPickMethod)
		// Seed opposite the expected value: up from 0 is a no-op and would pass.
		if k == "up" {
			m.login.cursor = 1
		}
		m.Update(keyFrom(t, k))
		want := 1
		if k == "up" {
			want = 0
		}
		if m.login.cursor != want {
			t.Fatalf("%s: cursor %d, want %d", k, m.login.cursor, want)
		}
	case "enter":
		m := loginProbe(t, loginPickMethod)
		m.Update(keyFrom(t, k))
		if m.login == nil || m.login.step != loginEnterKey {
			t.Fatalf("%s must choose the row and start key entry: %+v", k, m.login)
		}
	case "back":
		m := loginProbe(t, loginPickProvider)
		m.Update(keyFrom(t, k))
		if m.login != nil {
			t.Fatalf("%s must cancel at the first level", k)
		}
	case "backspace":
		m := loginProbe(t, loginEnterKey)
		m.login.key = []rune("abc")
		m.Update(keyFrom(t, k))
		if got := string(m.login.key); got != "ab" {
			t.Fatalf("%s must delete the last character, key %q", k, got)
		}
	case "switchAuth":
		// y is the flip: the config the flow writes must carry the new auth
		// mode. Asserting only that the prompt closed cannot tell this row
		// from keepAuth (the two documented effects are opposites).
		m := loginProbe(t, loginConfirmOAuth)
		path := m.opts.ConfigPath
		m.Update(keyFrom(t, k))
		if m.login != nil {
			t.Fatalf("%s must close the confirmation", k)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s must rewrite the config: %v", k, err)
		}
		if !strings.Contains(string(raw), `"auth": "oauth"`) {
			t.Fatalf("%s must set providers.openai.auth to \"oauth\":\n%s", k, raw)
		}
	case "keepAuth":
		// n is the refusal: the config file must be byte-unchanged.
		m := loginProbe(t, loginConfirmOAuth)
		path := m.opts.ConfigPath
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: config unreadable before the key: %v", k, err)
		}
		m.Update(keyFrom(t, k))
		if m.login != nil {
			t.Fatalf("%s must close the confirmation", k)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: config unreadable after the key: %v", k, err)
		}
		if string(before) != string(after) {
			t.Fatalf("%s must leave the config unchanged:\nbefore %q\nafter  %q", k, before, after)
		}
	default:
		t.Fatalf("no login probe for %q", id)
	}
}

// pagerProbe opens a numbered item over a body long enough to scroll.
func pagerProbe() *model {
	m := newTestModel()
	m.items.AddThinking(strings.Repeat("needle line\n", 120), 0)
	m.items.AddThinking(strings.Repeat("other line\n", 120), 0)
	m.Update(key("alt+t"))
	return m
}

func probePagerRow(t *testing.T, id, k string) {
	t.Helper()
	m := pagerProbe()
	if m.pager == nil {
		t.Fatal("the pager must be open to drive it")
	}
	switch id {
	case "item":
		want := 1
		if k == keyItemNext {
			// pagerProbe opens on the last item (#2): walk back first so `]`
			// has somewhere to go — a no-op `]` at the boundary would pass.
			m.Update(key(keyItemPrev))
			if m.pager == nil || m.pager.n != 1 {
				t.Fatalf("setup: `%s` did not walk back to item 1 (on %+v)", keyItemPrev, m.pager)
			}
			want = 2
		}
		m.Update(keyFrom(t, k))
		if m.pager == nil || m.pager.n != want {
			t.Fatalf("%s must walk to item %d, on %d", k, want, m.pager.n)
		}
	case "search":
		m.Update(keyFrom(t, k))
		if !m.pager.typing {
			t.Fatalf("%s must start the search field", k)
		}
	case "match":
		m.Update(key("/"))
		typeText(m, "line")
		m.Update(key("enter"))
		if m.pager.hits == 0 {
			t.Fatal("the search must find its matches")
		}
		before := m.pager.cur
		m.Update(keyFrom(t, k))
		want := (before + 1) % m.pager.hits
		if k == "N" {
			want = (before - 1 + m.pager.hits) % m.pager.hits
		}
		if m.pager.cur != want {
			t.Fatalf("%s: match %d, want %d", k, m.pager.cur, want)
		}
	case "topBottom":
		if k == "G" {
			m.Update(keyFrom(t, k))
			if m.pager.vp.YOffset() == 0 {
				t.Fatal("G must go to the bottom")
			}
		} else {
			m.pager.vp.GotoBottom()
			m.Update(keyFrom(t, k))
			if m.pager.vp.YOffset() != 0 {
				t.Fatalf("%s must go to the top, offset %d", k, m.pager.vp.YOffset())
			}
		}
	case "close":
		m.Update(keyFrom(t, k))
		if m.pager != nil {
			t.Fatalf("%s must close the pager", k)
		}
	case "closeHard":
		m.input.SetBuffer("draft")
		m.syncTextarea()
		m.Update(keyFrom(t, k))
		if m.pager != nil {
			t.Fatalf("%s must close the pager", k)
		}
		if got := m.input.Buffer(); got != "draft" || m.input.QuitArmed(m.now()) {
			t.Fatalf("%s must leave the draft and the quit alone: %q", k, got)
		}
	default:
		probeScrollRow(t, m, id, k, func() int { return m.pager.vp.YOffset() }, func() { m.pager.vp.GotoBottom() })
	}
}

// probeScrollRow drives a viewport binding on an open body view: forward keys
// must move the offset down from the top, backward keys up from the bottom.
func probeScrollRow(t *testing.T, m *model, id, k string, offset func() int, bottom func()) {
	t.Helper()
	if strings.HasSuffix(id, "PageUp") || strings.HasSuffix(id, "HalfPageUp") || strings.HasSuffix(id, "Up") {
		bottom()
	}
	before := offset()
	m.Update(keyFrom(t, k))
	after := offset()
	if strings.HasSuffix(id, "PageUp") || strings.HasSuffix(id, "HalfPageUp") || strings.HasSuffix(id, "Up") {
		if after >= before {
			t.Fatalf("%s (%s) must scroll up: offset %d → %d", k, id, before, after)
		}
		return
	}
	if after <= before {
		t.Fatalf("%s (%s) must scroll down: offset %d → %d", k, id, before, after)
	}
}

func probeHelpRow(t *testing.T, id, k string) {
	t.Helper()
	m := newTestModel()
	m.Update(key("ctrl+/"))
	if m.help == nil {
		t.Fatal("the key list must be open to drive it")
	}
	switch id {
	case "toggle":
		m.Update(keyFrom(t, k))
		if m.help != nil {
			t.Fatalf("%s must close the list", k)
		}
	case "search":
		m.Update(keyFrom(t, k))
		if !m.help.typing {
			t.Fatalf("%s must start the search field", k)
		}
	case "match":
		m.Update(key("/"))
		typeText(m, "ctrl")
		m.Update(key("enter"))
		if m.help.hits == 0 {
			t.Fatal("the search must find its matches")
		}
		before := m.help.cur
		m.Update(keyFrom(t, k))
		want := (before + 1) % m.help.hits
		if k == "N" {
			want = (before - 1 + m.help.hits) % m.help.hits
		}
		if m.help.cur != want {
			t.Fatalf("%s: match %d, want %d", k, m.help.cur, want)
		}
	case "topBottom":
		if k == "G" {
			m.Update(keyFrom(t, k))
			if m.help.vp.YOffset() == 0 {
				t.Fatal("G must go to the bottom")
			}
		} else {
			m.help.vp.GotoBottom()
			m.Update(keyFrom(t, k))
			if m.help.vp.YOffset() != 0 {
				t.Fatalf("%s must go to the top, offset %d", k, m.help.vp.YOffset())
			}
		}
	case "close":
		m.Update(keyFrom(t, k))
		if m.help != nil {
			t.Fatalf("%s must close the list", k)
		}
	case "closeHard":
		m.input.SetBuffer("draft")
		m.syncTextarea()
		m.Update(keyFrom(t, k))
		if m.help != nil {
			t.Fatalf("%s must close the list", k)
		}
		if got := m.input.Buffer(); got != "draft" || m.input.QuitArmed(m.now()) {
			t.Fatalf("%s must leave the draft and the quit alone: %q", k, got)
		}
	default:
		probeScrollRow(t, m, id, k, func() int { return m.help.vp.YOffset() }, func() { m.help.vp.GotoBottom() })
	}
}

// ---- the Ctrl+/ overlay's safety (Task 4 Step 4) ----

// The overlay is static binding data over whatever is behind it: a draft, a
// picker selection and a pending approval are neither shown nor changed, esc
// cancels the query before it closes anything, ctrl+c closes like q without
// reaching the composer's clear/quit, and a resize re-fits the list.
func TestHelpOverlayKeepsItsOrigin(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("a draft that stays")
	m.syncTextarea()
	m.ta.MoveToBegin()
	reply := make(chan tools.Answer, 1)
	m.Update(approvalMsg{q: tools.Question{Kind: "shell", Subject: "SECRET-APPROVAL", Detail: "run SECRET-APPROVAL"}, reply: reply})
	m.pick = &pickState{title: "pick", items: []pickItem{{"a", "a"}, {"b", "b"}}, cursor: 1,
		onChoose: func(string) tea.Cmd { return nil }}
	m.login = &loginState{step: loginEnterKey, provider: "openai", key: []rune("SECRET-KEY")}
	cursor := m.pick.cursor
	caret := m.ta.Column()

	m.Update(key("ctrl+/"))
	if m.help == nil {
		t.Fatal("ctrl+/ must open the key list")
	}
	body := m.help.vp.GetContent()
	for _, secret := range []string{"a draft that stays", "SECRET-APPROVAL"} {
		if strings.Contains(body, secret) {
			t.Fatalf("the overlay shows %q:\n%s", secret, body)
		}
	}
	if m.pick.cursor != cursor || m.approval == nil || m.login == nil || m.ta.Column() != caret {
		t.Fatal("opening the list must not touch the picker, the approval, the login or the caret")
	}
	select {
	case a := <-reply:
		t.Fatalf("the overlay answered the approval: %v", a)
	default:
	}

	// resize is handled
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if m.help.vp.Width() != 90 {
		t.Fatalf("resize: viewport width %d, want 90", m.help.vp.Width())
	}
	if got := lipgloss.Width(strings.Split(m.View().Content, "\n")[0]); got > 90 {
		t.Fatalf("the resized header is %d cells wide", got)
	}

	// esc cancels the query first, then closes.
	m.Update(key("/"))
	typeText(m, "pgdown")
	if !m.help.typing || m.help.query != "pgdown" {
		t.Fatalf("the query must be typed: %q", m.help.query)
	}
	m.Update(key("esc"))
	if m.help == nil || m.help.typing || m.help.query != "" {
		t.Fatal("esc must cancel the query and keep the list open")
	}
	m.Update(key("esc"))
	if m.help != nil {
		t.Fatal("the second esc must close the list")
	}
	// ctrl+c closes like q and never clears or quits the draft behind.
	m.Update(key("ctrl+/"))
	m.Update(key("ctrl+c"))
	if m.help != nil {
		t.Fatal("ctrl+c must close the list")
	}
	if got := m.input.Buffer(); got != "a draft that stays" {
		t.Fatalf("ctrl+c in the overlay changed the draft: %q", got)
	}
	if m.input.QuitArmed(m.now()) {
		t.Fatal("ctrl+c in the overlay must not arm the quit")
	}
	if m.pick == nil || m.pick.cursor != cursor || m.approval == nil || m.login == nil || m.ta.Column() != caret {
		t.Fatal("closing the list must restore the picker, the approval, the login and the caret")
	}
}

// A key list opened over a pager search returns to exactly that search: the
// offset, query and selected match survive, and the held scrollback keeps
// holding until the last alt-screen view leaves.
func TestHelpOverlayOverAPagerRestoresIt(t *testing.T) {
	m := newTestModel()
	m.running = true
	m.items.AddThinking(strings.Repeat("needle line\n", 120), 0)
	m.Update(key("alt+t"))
	m.Update(key("/"))
	typeText(m, "needle")
	m.Update(key("enter"))
	m.Update(key("G"))
	if m.pager.hits == 0 || m.pager.vp.YOffset() == 0 {
		t.Fatalf("the pager leg needs a search on a scrolled body: hits=%d off=%d", m.pager.hits, m.pager.vp.YOffset())
	}
	want := struct {
		query  string
		hits   int
		cur    int
		offset int
	}{m.pager.query, m.pager.hits, m.pager.cur, m.pager.vp.YOffset()}

	m.Update(key("ctrl+/"))
	if m.help == nil || m.pager == nil {
		t.Fatal("the list opens over the pager without closing it")
	}
	// Held output while both are up: the event must not print.
	if _, cmd := m.Update(agentEventMsg{agent.TextDelta{Text: "behind\nboth"}}); cmd != nil {
		t.Fatal("a print must be held while an alt-screen view is open")
	}
	m.Update(key("/"))
	typeText(m, "ctrl")
	m.Update(key("enter"))
	if m.help.hits == 0 {
		t.Fatal("the overlay's own search must work")
	}
	m.Update(key("/"))
	typeText(m, "zzz")   // a query being typed, not applied
	m.Update(key("esc")) // cancels the query, keeps the list
	if m.help == nil || m.help.typing || m.help.query != "" {
		t.Fatal("esc must cancel the query before closing")
	}
	m.Update(key("esc")) // close the list
	if m.help != nil || m.pager == nil {
		t.Fatal("closing the list must return to the pager")
	}
	if got := struct {
		query  string
		hits   int
		cur    int
		offset int
	}{m.pager.query, m.pager.hits, m.pager.cur, m.pager.vp.YOffset()}; got != want {
		t.Fatalf("the pager's search state changed: %+v, want %+v", got, want)
	}
	// The pager is still up: the settle tick must not release the prints yet.
	if _, cmd := m.Update(releaseMsg{}); cmd != nil {
		t.Fatal("the held output was released while the pager was still open")
	}
	// Closing the pager releases everything, in order.
	m.Update(key("q"))
	if m.pager != nil || m.help != nil {
		t.Fatal("q must close the pager")
	}
	if _, cmd := m.Update(releaseMsg{}); cmd == nil {
		t.Fatal("the last alt-screen exit must release the held output")
	}
}

// An approval that arrives behind the list shows the overlay's own hint,
// answers nothing, and leaves the question intact for the close.
func TestHelpOverlayPendingApproval(t *testing.T) {
	m := newTestModel()
	m.Update(key("ctrl+/"))
	if strings.Contains(ansi.Strip(m.View().Content), "approval pending") {
		t.Fatal("no hint without a question")
	}
	reply := make(chan tools.Answer, 1)
	m.Update(approvalMsg{q: tools.Question{Kind: "shell", Subject: "python3", Detail: "python3 -c 1"}, reply: reply})
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "approval pending — ctrl+/ or q returns") {
		t.Fatalf("the overlay must say how to get back:\n%s", view)
	}
	select {
	case a := <-reply:
		t.Fatalf("the overlay answered the approval: %v", a)
	default:
	}
	m.Update(key("q"))
	if m.help != nil {
		t.Fatal("q must close the list")
	}
	if m.approval == nil {
		t.Fatal("the approval must still be pending after the close")
	}
}

// The list is longer than one screen and searchable: every group is reachable
// by scrolling, and a query finds bindings with n/N stepping the matches.
func TestHelpOverlayIsLongerThanOneScreen(t *testing.T) {
	m := newTestModel()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(key("ctrl+/"))
	if m.help.vp.TotalLineCount() <= m.help.vp.VisibleLineCount() {
		t.Fatalf("the list must exceed one screen: %d lines in %d rows",
			m.help.vp.TotalLineCount(), m.help.vp.VisibleLineCount())
	}
	last := keyCatalog(m.keyMaps())[len(keyCatalog(m.keyMaps()))-1].name
	m.Update(key("G"))
	if !strings.Contains(m.help.vp.View(), last) {
		t.Fatalf("G must reach the last group (%q):\n%s", last, m.help.vp.View())
	}
	m.Update(key("g"))
	m.Update(key("/"))
	typeText(m, "pgdown")
	m.Update(key("enter"))
	if m.help.hits == 0 {
		t.Fatal("the query must find bindings")
	}
	head := strings.Split(ansi.Strip(m.help.view(false)), "\n")[0]
	if !strings.Contains(head, "/pgdown") || !strings.Contains(head, strconv.Itoa(m.help.hits)) {
		t.Fatalf("the header must count the matches: %q", head)
	}
	before := m.help.cur
	m.Update(key("n"))
	if m.help.cur == before && m.help.hits > 1 {
		t.Fatalf("n must step the match counter: %d", m.help.cur)
	}
}

// The pager and the key list are one body view built twice: newBodyView gives
// both the soft wrap and the match styling (reverse video, the selected match
// in the accent colour), so a change to one cannot leave the other behind.
func TestAltScreenViewsShareOneBodyView(t *testing.T) {
	pager := newTestModel()
	pager.items.AddThinking("needle\nneedle\n", 0)
	pager.Update(key("alt+t"))
	if pager.pager == nil {
		t.Fatal("the pager must be open")
	}
	help := newTestModel()
	help.Update(key("ctrl+/"))
	if help.help == nil {
		t.Fatal("the key list must be open")
	}
	p, h := pager.pager.vp, help.help.vp
	if !p.SoftWrap || !h.SoftWrap {
		t.Fatalf("both body views soft-wrap: pager=%v help=%v", p.SoftWrap, h.SoftWrap)
	}
	if got, want := h.HighlightStyle.Render("match"), p.HighlightStyle.Render("match"); got != want {
		t.Fatalf("the two body views must share their match styling: %q vs %q", got, want)
	}
	if got, want := h.SelectedHighlightStyle.Render("match"), p.SelectedHighlightStyle.Render("match"); got != want {
		t.Fatalf("the two body views must share their selected-match styling: %q vs %q", got, want)
	}
	if h.HighlightStyle.Render("match") == "match" || h.SelectedHighlightStyle.Render("match") == "match" {
		t.Fatal("the shared body view must actually style its matches")
	}
}

// The pager header's item hint and the overlay's missing one follow the
// catalog: the hint is worded from the catalog's key constants, a numbered
// pager shows it, and the unnumbered views (the approval pager, the key list)
// do not pretend to have neighbours.
func TestPagerNavHintFollowsTheCatalog(t *testing.T) {
	m := pagerProbe()
	if head := ansi.Strip(strings.Split(m.pager.view(false), "\n")[0]); !strings.Contains(head, "[/] prev/next") {
		t.Fatalf("the numbered pager names its item keys: %q", head)
	}
	appr := newTestModel()
	appr.approval = &approvalState{approvalMsg: approvalMsg{q: tools.Question{Kind: "shell", Subject: "x"}, reply: make(chan tools.Answer, 1)}}
	appr.Update(key("ctrl+o"))
	if head := ansi.Strip(strings.Split(appr.pager.view(false), "\n")[0]); strings.Contains(head, "prev/next") {
		t.Fatalf("the unnumbered approval pager has no neighbours: %q", head)
	}
	help := newTestModel()
	help.Update(key("ctrl+/"))
	if help.help.n != 0 {
		t.Fatalf("the key list is unnumbered: n=%d", help.help.n)
	}
	if head := ansi.Strip(strings.Split(help.help.view(false), "\n")[0]); strings.Contains(head, "prev/next") {
		t.Fatalf("the key list has no item hint: %q", head)
	}
	// `[`/`]` are no-ops there rather than a jump into the pager's list.
	help.Update(key("["))
	help.Update(key("]"))
	if help.help == nil || help.pager != nil {
		t.Fatal("brackets must not navigate the key list")
	}
}
