package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// A first ctrl+c on an empty draft says how to quit, and the hint expires
// with the quit window.
func TestCtrlCQuitHint(t *testing.T) {
	m := newTestModel()
	now := time.Now()
	m.now = func() time.Time { return now }
	_, cmd := m.Update(key("ctrl+c"))
	if cmd == nil {
		t.Fatal("arming quit schedules the hint's expiry")
	}
	if !strings.Contains(m.View().Content, "press ctrl+c again to quit") {
		t.Fatal("armed quit shows the hint")
	}
	now = now.Add(1100 * time.Millisecond)
	m.Update(quitHintMsg{})
	if strings.Contains(m.View().Content, "press ctrl+c again") {
		t.Fatal("the hint outlived the quit window")
	}
}

// ctrl+c inside the pager closes the pager like q/esc. It must never reach
// the composer's clear/quit (F6): View draws the pager alone, so the draft it
// would destroy is invisible. The composer keeps its own ctrl+c meaning.
func TestPagerCtrlCClosesThePager(t *testing.T) {
	m := newTestModel()
	for _, r := range "draft" {
		m.Update(keyMsg(string(r)))
	}
	openPager(m)
	_, cmd := m.Update(key("ctrl+c"))
	if m.pager != nil {
		t.Fatal("ctrl+c must close the pager")
	}
	if cmd == nil {
		t.Fatal("closing schedules the scrollback release")
	}
	if m.ta.Value() != "draft" || m.input.Buffer() != "draft" {
		t.Fatalf("the draft must survive ctrl+c in the pager: ta=%q buf=%q", m.ta.Value(), m.input.Buffer())
	}
	if m.quitting || m.input.QuitArmed(m.now()) {
		t.Fatal("ctrl+c in the pager must neither quit nor arm quit")
	}
	// Composer ctrl+c is unchanged: clear a draft, then arm quit on an empty one.
	m.Update(key("ctrl+c"))
	if m.ta.Value() != "" || m.input.Buffer() != "" {
		t.Fatalf("composer ctrl+c clears the draft: ta=%q buf=%q", m.ta.Value(), m.input.Buffer())
	}
	_, cmd = m.Update(key("ctrl+c"))
	if cmd == nil || !m.input.QuitArmed(m.now()) {
		t.Fatalf("composer ctrl+c on an empty draft arms quit: cmd=%v armed=%v",
			cmd != nil, m.input.QuitArmed(m.now()))
	}
}

// The pager is the topmost input layer: View draws it alone over the alt
// screen, so keys must reach it even while a modal state exists behind it
// (Task 5 row 2's minimal form). The state behind survives the close.
func TestPagerOwnsTheKeyboardOverAPicker(t *testing.T) {
	m := newTestModel()
	m.pick = &pickState{title: "pick", items: []pickItem{{key: "a", label: "a"}}, onChoose: func(string) tea.Cmd { return nil }}
	openPager(m)
	m.Update(key("q"))
	if m.pager != nil {
		t.Fatal("q must close the visible pager, not feed the picker")
	}
	if m.pick == nil || m.pick.title != "pick" {
		t.Fatal("closing the pager must not dismiss the picker behind it")
	}
	openPager(m)
	m.Update(key("ctrl+c"))
	if m.pager != nil {
		t.Fatal("ctrl+c follows the same precedence")
	}
	if m.pick == nil {
		t.Fatal("ctrl+c in the pager must not reach the picker")
	}
	openPager(m)
	m.items.AddThinking("first", 0)
	m.items.AddThinking("second", 0)
	m.openPager(Item{N: 2, Kind: "thinking", Line: "⋯ #2 thinking 1 line", Body: "second"})
	m.Update(key("["))
	if m.pager == nil || m.pager.n != 1 {
		t.Fatal("item navigation is the pager's, not the picker's")
	}
}

// ctrl+o on a pending approval opens the whole command.
func TestCtrlOOpensApprovalCommand(t *testing.T) {
	m := newTestModel()
	m.running = true
	m.approval = &approvalState{approvalMsg: approvalMsg{q: tools.Question{Kind: "shell", Subject: "python3", Detail: "python3 - <<'EOF'\nimport os\nEOF"}, reply: make(chan tools.Answer, 1)}}
	m.Update(key("ctrl+o"))
	if m.pager == nil || !strings.Contains(m.pager.vp.GetContent(), "import os") {
		t.Fatal("ctrl+o must page the pending command")
	}
}

// A failed tool's mark is red; its text stays muted.
func TestToolErrorMarkRed(t *testing.T) {
	m := newTestModel()
	out := printed(m.handleAgent(agent.ToolEnd{Call: llm.ToolCall{Name: "read"}, Result: tools.Result{IsError: true, Content: "no such file"}}))
	if !strings.Contains(out, "✗") || !strings.Contains(out, "read no such file") {
		t.Fatalf("error item line: %q", out)
	}
}

// A tab-bearing item line is measured after the tab is expanded: a width
// function counts a tab as zero cells while the terminal draws it, so the row
// used to measure short and overflow once the terminal expanded it
// (Task 5 row 12).
func TestItemLineWithTabsFits(t *testing.T) {
	m := newTestModel() // 120 cells
	line := "▸ #1 edit src/a.go\t" + strings.Repeat("x", 100)
	out := printed(m.printItem(line, false))
	if strings.Contains(out, "	") {
		t.Fatalf("the row must not carry a raw tab: %q", out)
	}
	// printed() hands back the renderer's message (body in braces); measure
	// the body itself.
	row := strings.Trim(out, "{}")
	if w := ansi.StringWidth(row); w > m.width {
		t.Fatalf("the row is %d cells wide on a %d-cell screen: %q", w, m.width, row)
	}
	if !strings.Contains(row, "…") {
		t.Fatalf("the row must be clamped at the width: %q", row)
	}
}

// Task 5 row 17, reproduced before the fix: one surface for a compaction, no
// zeroes before the first request, and human numbers in the notices.
func TestCompactingHasOneSurface(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("/compact")
	m.syncTextarea()
	m.Update(key("enter"))
	if !m.compacting {
		t.Fatal("setup: compaction in flight")
	}
	v := ansi.Strip(m.View().Content)
	if n := strings.Count(v, "compacting…"); n != 1 {
		t.Fatalf("compacting… appears %d times in the frame:\n%s", n, v)
	}
	m.Update(compactDoneMsg{err: context.Canceled})
}

// Before the first request the bar says there is nothing yet instead of
// showing a zero usage and a zero cost as if they were measured.
func TestStatusBeforeTheFirstRequest(t *testing.T) {
	m := newAgentModel(t)
	// The status bar's second line is the frame's last row (padding aside).
	lastLine := func() string {
		lines := strings.Split(strings.TrimRight(ansi.Strip(m.View().Content), "\n"), "\n")
		return lines[len(lines)-1]
	}
	l2 := lastLine()
	if strings.Contains(l2, "0/0") || strings.Contains(l2, "$0.0000") {
		t.Fatalf("no request yet, but the bar reports zeroes: %q", l2)
	}
	if !strings.Contains(l2, "—") {
		t.Fatalf("the bar must say the usage is not measured yet: %q", l2)
	}
	// Once a request has run, the numbers are real and shown.
	m.running = true
	m.Update(agentEventMsg{agent.TurnEnd{Message: llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "ok"}}}}})
	m.refreshStatus()
	m.status.In, m.status.Out, m.status.Cost = 12000, 340, 0.0123
	l2 = lastLine()
	if !strings.Contains(l2, "12k/340") || !strings.Contains(l2, "$0.0123") {
		t.Fatalf("a measured bar keeps its numbers: %q", l2)
	}
}

// Pressure and compaction notices print the same abbreviated numbers as the
// status bar, never raw integers.
func TestNoticesUseFmtTokens(t *testing.T) {
	m := newTestModel()
	out := drained(m, m.handleAgent(agent.ContextPressure{Input: 48000, Ceiling: 64000, Threshold: 57600}))
	if strings.Contains(out, "48000") || !strings.Contains(out, "48k/64k") || !strings.Contains(out, "trigger 57k") {
		t.Fatalf("pressure notice: %q", out)
	}
	out = drained(m, m.handleAgent(agent.Compacted{TokensBefore: 12000, TokensAfter: 3000}))
	if strings.Contains(out, "12000") || !strings.Contains(out, "12k → 3k") {
		t.Fatalf("compaction notice: %q", out)
	}
}

// A preview that shows only one side of a change misrepresents it: when a
// hunk has both additions and deletions, both reach the preview.
func TestDiffPreviewKeepsBothSides(t *testing.T) {
	var lines []string
	lines = append(lines, "@@ -1,20 +1,20 @@")
	for i := 0; i < 20; i++ {
		lines = append(lines, fmt.Sprintf("-old %d", i))
	}
	lines = append(lines, "+new")
	prev := ansi.Strip(diffPreview(DefaultTheme(), true, strings.Join(lines, "\n"), 120, diffPreviewRows))
	if !strings.Contains(prev, "+new") {
		t.Fatalf("the preview dropped its only addition:\n%s", prev)
	}
	if !strings.Contains(prev, "-old 0") {
		t.Fatalf("the preview dropped the deletions:\n%s", prev)
	}
	if !strings.Contains(prev, "more changed") {
		t.Fatalf("the preview must count the rest:\n%s", prev)
	}
	// The reservation's floor: three rows have the two changed slots both
	// sides need (and the count row). Two rows have one slot — one side only,
	// which the caller's diffPreviewRows = 8 never asks for.
	three := ansi.Strip(diffPreview(DefaultTheme(), true, strings.Join(lines, "\n"), 120, 3))
	if !strings.Contains(three, "+new") || !strings.Contains(three, "-old 0") {
		t.Errorf("three rows must still show both sides:\n%s", three)
	}
	two := ansi.Strip(diffPreview(DefaultTheme(), true, strings.Join(lines, "\n"), 120, 2))
	if strings.Contains(two, "+new") {
		t.Errorf("two rows have a single changed slot — no room for both sides:\n%s", two)
	}
}

// ctrl+o and alt+t never look dead (Task 5 row 20): an empty list answers with
// a muted one-liner, once per session — a held key must not flood the
// scrollback, and the note never replaces the approval panel or the mode badge.
func TestEmptyPagerKeysSaySoOnce(t *testing.T) {
	m := newTestModel()
	out := drained(m, m.handleKey(keyMsg("ctrl+o")))
	if !strings.Contains(out, "No tool output yet") || m.pager != nil {
		t.Fatalf("an empty ctrl+o must say so: %q", out)
	}
	if out := drained(m, m.handleKey(keyMsg("ctrl+o"))); out != "" {
		t.Fatalf("a repeated ctrl+o must not repeat the note: %q", out)
	}
	out = drained(m, m.handleKey(keyMsg("alt+t")))
	if !strings.Contains(out, "No thinking block in this session") || m.pager != nil {
		t.Fatalf("an empty alt+t must say so: %q", out)
	}
	if out := drained(m, m.handleKey(keyMsg("alt+t"))); out != "" {
		t.Fatalf("a repeated alt+t must not repeat the note: %q", out)
	}
	// A tool item now opens, with no note.
	m.items.AddTool(llm.ToolCall{Name: "read"}, tools.Result{Summary: "a.go"}, 0)
	if out := drained(m, m.handleKey(keyMsg("ctrl+o"))); out != "" || m.pager == nil {
		t.Fatalf("a non-empty list opens the pager silently: %q", out)
	}
}

// One frame budget (Task 5 row 10): a tall draft plus a panel must still fit
// the screen — the draft scrolls inside its box, the panel keeps its rows,
// and the live region gives way before either. The approval fixture is the
// widest one: four options (CanAlways, the ordinary shell/mcp question with a
// learnable name) and a long detail, with and without a streaming delta.
func TestFrameNeverExceedsTheScreen(t *testing.T) {
	for _, h := range []int{12, 24, 40} {
		for _, live := range []bool{false, true} {
			for _, panel := range []string{"picker", "login", "approval", "activity", "dropdown"} {
				m := newTestModel()
				m.Update(tea.WindowSizeMsg{Width: 80, Height: h})
				for i := 0; i < 30; i++ {
					m.Update(key("alt+enter"))
				}
				switch panel {
				case "picker":
					var items []pickItem
					for i := 0; i < 30; i++ {
						items = append(items, pickItem{key: fmt.Sprint(i), label: fmt.Sprintf("row %d", i)})
					}
					m.pick = &pickState{title: "pick", items: items, onChoose: func(string) tea.Cmd { return nil }}
				case "login":
					var items []loginChoice
					for i := 0; i < 30; i++ {
						items = append(items, loginChoice{key: fmt.Sprint(i), label: fmt.Sprintf("provider %d", i)})
					}
					m.login = &loginState{step: loginPickProvider, items: items}
				case "approval":
					m.approval = &approvalState{approvalMsg: approvalMsg{
						q:     tools.Question{Kind: "shell", Subject: "python3", CanAlways: true, Detail: strings.Repeat("line of the command\n", 40)},
						reply: make(chan tools.Answer, 1)}}
				case "activity":
					m.running = true
				case "dropdown":
					// A slash query refuses a multiline draft (parseSlash), so
					// the tall draft + dropdown pairing is the mention list: the
					// composer keeps its 30 lines and the `@f` fragment in the
					// caret's word opens the file completion. (Replacing the
					// draft with "/" tested a one-line composer instead.)
					m.files = []string{"file.txt"}
					typeText(m, "@f")
				}
				if live {
					m.Update(agentEventMsg{agent.TextDelta{Text: "streaming partial line"}})
				}
				if got := strings.Count(m.View().Content, "\n") + 1; got > h {
					t.Fatalf("80x%d live=%v %s: the frame is %d rows", h, live, panel, got)
				}
			}
		}
	}
}

// The quit-armed hint is a frame row too: a long live region with the hint up
// must still fit the screen (row 9/10's one budget). Before the hint was
// counted, an armed 80x12 frame was 13 rows.
func TestArmedQuitHintFitsTheFrame(t *testing.T) {
	for _, h := range []int{12, 24, 40} {
		m := newTestModel()
		m.Update(tea.WindowSizeMsg{Width: 80, Height: h})
		m.running = true
		m.Update(agentEventMsg{agent.TextDelta{Text: strings.Repeat("abcdef ", 1000)}})
		m.running = false
		m.input.CtrlC(m.now()) // arms quit on an empty draft
		if !m.input.QuitArmed(m.now()) {
			t.Fatal("setup: quit not armed")
		}
		if got := strings.Count(m.View().Content, "\n") + 1; got > h {
			t.Fatalf("80x%d armed: the frame is %d rows", h, got)
		}
	}
}

// Task 5 row 18, rendered at two widths: every panel row fits the screen, the
// approval keys sit in one column, and the chrome is the theme's muted role —
// not the terminal's faint attribute, which every theme ignores.
func TestPanelChromeSnapshots(t *testing.T) {
	th := DefaultTheme()
	muted, faint := strings.TrimSuffix(th.mutedStyle(true).Render("x"), "x\x1b[m"), "\x1b[2m"
	for _, w := range []int{40, 100} {
		q := tools.Question{Kind: "shell", Subject: "python3", CanAlways: true,
			Detail: "python3 - <<'EOF'\nprint(1)\nEOF"}
		appr := approvalPanel(&approvalState{approvalMsg: approvalMsg{q: q}}, w, 6, th, true)
		if strings.Contains(appr, faint) || !strings.Contains(appr, muted) {
			t.Errorf("%d: approval chrome must use the muted role: %q", w, appr)
		}
		// The keys lead every row in one column inside the rounded card:
		// `│   <key padded to "d · esc">  <label>`, so every label starts at
		// the same cell (Task 5 row 18).
		rows := map[string]string{"Allow once": "o", "Allow for this session": "s", "Allow always": "a", "Deny": "d · esc"}
		const col = 2 + 2 + 7 + 2
		for label, key := range rows {
			for _, line := range strings.Split(ansi.Strip(appr), "\n") {
				i := strings.Index(line, label)
				if i < 0 {
					continue
				}
				if got := ansi.StringWidth(line[:i]); got != col || !strings.Contains(line[:i], key) {
					t.Errorf("%d: %q row starts at cell %d (want %d, key %q): %q", w, label, got, col, key, line)
				}
				break
			}
		}

		m := newTestModel()
		m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		m.pick = &pickState{title: "switch to which model?", items: []pickItem{
			{key: "a", label: "provider/one"}, {key: "b", label: "provider/two"}}}
		for name, panel := range map[string]string{"picker": m.pickerPanel()} {
			if strings.Contains(panel, faint) || !strings.Contains(panel, muted) {
				t.Errorf("%d %s: chrome must use the muted role: %q", w, name, panel)
			}
			for _, line := range strings.Split(panel, "\n") {
				if got := ansi.StringWidth(line); got > w {
					t.Errorf("%d %s: row is %d cells: %q", w, name, got, line)
				}
			}
		}
		m.pick = nil
		m.input.SetBuffer("/mod")
		m.syncTextarea()
		d := m.dropdown()
		if d == nil {
			t.Fatalf("%d: /mod did not open the dropdown — its chrome and width checks would pass vacuously", w)
		}
		panel := m.dropdownPanel(d)
		if strings.Contains(panel, faint) || !strings.Contains(panel, muted) {
			t.Errorf("%d dropdown: chrome must use the muted role: %q", w, panel)
		}
		for _, line := range strings.Split(panel, "\n") {
			if got := ansi.StringWidth(line); got > w {
				t.Errorf("%d dropdown: row is %d cells: %q", w, got, line)
			}
		}
	}
}

// Task 5 row 21: one wording table. Every modal legend names its arrows
// "↑/↓ select" and its way out "esc cancel" (never "dismiss"/"cancels"/"pick"),
// and the mode's word agrees across the badge, the notice and the picker rows.
func TestOneWordingTable(t *testing.T) {
	m := newTestModel()
	m.pick = &pickState{title: "pick", items: []pickItem{{key: "a", label: "a"}}, onChoose: func(string) tea.Cmd { return nil }}
	legends := map[string]string{"picker": m.pickerPanel()}
	m.pick = nil
	m.input.SetBuffer("/mod")
	m.syncTextarea()
	d := m.dropdown()
	if d == nil {
		t.Fatal("/mod did not open the dropdown: its legend would pass vacuously")
	}
	legends["dropdown"] = m.dropdownPanel(d)
	m.input.SetBuffer("")
	m.syncTextarea()
	m.histSearch, m.drop = true, nil
	d = m.dropdown()
	if d == nil {
		t.Fatal("the history search did not open its list: its legend would pass vacuously")
	}
	legends["history"] = m.dropdownPanel(d)
	m.histSearch, m.drop = false, nil
	m.login = &loginState{step: loginPickProvider, items: []loginChoice{{key: "a", label: "a"}}}
	legends["login"] = m.loginPanel()
	for name, panel := range legends {
		plain := ansi.Strip(panel)
		if !strings.Contains(plain, "esc cancel") {
			t.Errorf("%s legend must say esc cancel: %q", name, plain)
		}
		for _, drift := range []string{"esc dismiss", "esc cancels", "↑/↓ pick"} {
			if strings.Contains(plain, drift) {
				t.Errorf("%s legend drifts (%q): %q", name, drift, plain)
			}
		}
	}
	// The mode surfaces: the badge's word is the notice's word is the picker
	// row's word.
	for _, c := range []struct {
		mode agent.PermMode
		plan bool
		word string
	}{
		{agent.ModeAsk, false, "Ask"}, {agent.ModeAuto, false, "Auto"},
		{agent.ModeYolo, false, "Yolo"}, {agent.ModeAsk, true, "Plan"},
	} {
		badge := badgeText(c.mode, c.plan)
		if badge != c.word {
			t.Errorf("badge for %v/%v = %q, want %q", c.mode, c.plan, badge, c.word)
		}
		if notice, _ := modeNotice(c.mode, c.plan); !strings.Contains(strings.ToLower(notice), "mode: "+strings.ToLower(c.word)) {
			t.Errorf("notice for %v/%v = %q, want it to name %q", c.mode, c.plan, notice, c.word)
		}
		items, _ := modePickItems(c.mode, c.plan)
		if !strings.HasPrefix(items[modeRowOf(c.mode, c.plan)].label, strings.ToLower(c.word)+" ") {
			t.Errorf("picker row for %v/%v = %q, want it to start %q", c.mode, c.plan, items[modeRowOf(c.mode, c.plan)].label, strings.ToLower(c.word))
		}
	}
}

// modeRowOf is the picker row a state selects (ask/auto/yolo/plan order).
func modeRowOf(mode agent.PermMode, plan bool) int {
	switch {
	case plan:
		return 3
	case mode == agent.ModeAuto:
		return 1
	case mode == agent.ModeYolo:
		return 2
	}
	return 0
}

// A final turn without text keeps the previous answer for /copy.
func TestCopyKeepsLastText(t *testing.T) {
	m := newTestModel()
	m.handleAgent(agent.TurnEnd{Message: llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "answer"}}}})
	m.handleAgent(agent.TurnEnd{Message: llm.Message{Role: llm.RoleAssistant}})
	if m.lastAssistant != "answer" {
		t.Fatalf("lastAssistant = %q", m.lastAssistant)
	}
}

// seedTurns stores a session for workdir with one user turn and one assistant
// message per answer; an empty answer stores a tool-use-only assistant
// message (no text), the shape a turn with no prose leaves behind.
func seedTurns(t *testing.T, workdir string, answers []string) string {
	t.Helper()
	time.Sleep(20 * time.Millisecond) // distinct mtimes, like TestFind
	canon, err := filepath.EvalSymlinks(workdir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := session.Create(sessionsDir(), session.Header{Workdir: canon, Provider: "fake", Model: "fake/m",
		Effort: "medium", SystemPrompt: "you are a test"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	for i, ans := range answers {
		u := llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: fmt.Sprintf("q%d", i)}}}
		if _, err := w.Append(session.Entry{Type: session.TypeMessage, Message: &u}); err != nil {
			t.Fatal(err)
		}
		a := llm.Message{Role: llm.RoleAssistant}
		if ans != "" {
			a.Content = []llm.ContentBlock{{Type: llm.BlockText, Text: ans}}
		} else {
			a.Content = []llm.ContentBlock{{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c" + fmt.Sprint(i), Name: "read"}}}
		}
		if _, err := w.Append(session.Entry{Type: session.TypeMessage, Message: &a}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return w.Path()
}

// /copy is the open session's clipboard, never the previous session's
// (Task 5 row 3): /clear resets it, a resume seeds it from the last non-empty
// answer anywhere in the history (not just the replayed window), a failed
// switch leaves it alone, and "chars" counts runes.
func TestCopyFollowsTheSession(t *testing.T) {
	m := newAgentModel(t)
	m.handleAgent(agent.TurnEnd{Message: llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "héllo"}}}})
	copyCmd := func() string {
		return drained(m, m.runCommand(Parsed{Kind: KindCommand, Name: "copy"}))
	}
	if out := copyCmd(); !strings.Contains(out, "copied 5 chars") {
		t.Fatalf("the copy counts runes, not bytes: %q", out)
	}
	// /clear opens an empty session: nothing of the old one may be copied.
	simulate(m, m.restartSession())
	if m.lastAssistant != "" {
		t.Fatalf("a new session starts with no answer to copy: %q", m.lastAssistant)
	}
	if out := copyCmd(); !strings.Contains(out, "nothing to copy yet") {
		t.Fatalf("an empty session copies nothing: %q", out)
	}
	// A failed switch preserves the old value.
	m.lastAssistant = "keep me"
	out := drained(m, m.runResume("zzzzzzzz"))
	if !strings.Contains(out, "error") || m.lastAssistant != "keep me" {
		t.Fatalf("a failed resume must not touch the clipboard: %q / %q", out, m.lastAssistant)
	}
	// A resume seeds the last non-empty answer even when it is older than the
	// replayed window (the display cutoff is three turns).
	old := seedTurns(t, m.opts.Start.Workdir, []string{"the old answer", "", "", "", "", ""})
	simulate(m, m.runResume(sessionIDOf(old)))
	if m.lastAssistant != "the old answer" {
		t.Fatalf("resume seeds the last non-empty answer: %q", m.lastAssistant)
	}
	if out := copyCmd(); !strings.Contains(out, "copied 14 chars") {
		t.Fatalf("copy after resume: %q", out)
	}
	// The Resumed event seeds the same value through the pipe: the startup
	// --resume path runs no resumeSession of its own, only the event.
	m.lastAssistant = ""
	simulate(m, m.handleAgent(agent.Resumed{ID8: sessionIDOf(old), Messages: 6}))
	if m.lastAssistant != "the old answer" {
		t.Fatalf("the Resumed event must seed /copy from the history: %q", m.lastAssistant)
	}
	// The resume resets the session-scoped guards exactly like /clear does:
	// a clipboard read still in flight from the replaced session, a held
	// model refresh and the one-time empty-list notes all die with it.
	oldClipboard := readClipboard
	t.Cleanup(func() { readClipboard = oldClipboard })
	readClipboard = func() (string, error) { return "stale", nil }
	_, pasteCmd := m.Update(keyMsg("ctrl+v"))
	m.pendingModels = &modelsRefreshedMsg{}
	m.emptyHints = map[string]bool{"tools": true}
	third := seedTurns(t, m.opts.Start.Workdir, []string{"third answer", "", ""})
	simulate(m, m.runResume(sessionIDOf(third)))
	m.Update(pasteCmd())
	if got := m.input.Buffer(); got != "" {
		t.Fatalf("a paste from the replaced session must be dropped: %q", got)
	}
	if m.pendingModels != nil {
		t.Fatal("a held model refresh dies with the session it was asked in")
	}
	if m.emptyHints != nil {
		t.Fatal("the empty-list notes do not carry into the resumed session")
	}
}

// esc kills a running `!` command and the output says so.
func TestEscCancelsShell(t *testing.T) {
	m := newTestModel()
	cmd := m.submitShell(Parsed{Kind: KindShell, Text: "sleep 10"})
	if !m.shellBusy || !strings.Contains(m.activityLine(), "$ sleep 10") {
		t.Fatal("a `!` command shows in the activity row")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatalf("submit returned %T", cmd())
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- batch[0]() }()
	time.Sleep(200 * time.Millisecond)
	m.Update(key("esc"))
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("esc did not kill the command")
	}
	_, out := m.Update(msg)
	if got := printed(out); !strings.Contains(got, "[interrupted") {
		t.Fatalf("output: %q", got)
	}
	if m.shellBusy || m.busy() {
		t.Fatal("still busy after the command ended")
	}
}

// The exit line names a used session only.
func TestExitLine(t *testing.T) {
	m := newAgentModel(t)
	if m.exitLine() != "" {
		t.Fatal("an untouched session needs no resume hint")
	}
	m.sessionUsed = true
	if l := m.exitLine(); !strings.Contains(l, "moca --resume "+m.agent.Session().ID8()) {
		t.Fatalf("exit line %q", l)
	}
	// A deferred session that never got a prompt has an id but no transcript
	// (§8): printing its id would offer a resume that cannot work.
	d := newAgentModelDeferred(t, true)
	d.sessionUsed = true
	if l := d.exitLine(); l != "" {
		t.Fatalf("a session with no file must print no resume hint: %q", l)
	}
}

// The exit frame keeps the status bar and drops the input box, so the exit
// line prints below the final numbers instead of over a stale draft.
func TestQuittingFrame(t *testing.T) {
	m := newTestModel()
	m.status.Model = "fake/m" // a session exists: the bar shows its model
	m.ta.SetValue("draft")
	m.pullTextarea()
	m.quit()
	v := m.View().Content
	// No request ran, so the cost field is the not-measured dash, not $0.0000
	// (Task 5 row 17); the model row still proves the bar survived.
	if strings.Contains(v, "draft") || !strings.Contains(v, "fake/m") || strings.Contains(v, "$0.0000") {
		t.Fatalf("exit frame: %q", v)
	}
}

// A response after tool/thinking items is set off by a blank row; the live
// partial line carries the same gap so committing it does not shift it.
func TestResponseGapAfterItems(t *testing.T) {
	m := newTestModel()
	m.printlnUser("❯ hi")
	if got := printed(m.printlnResponse("first")); strings.HasPrefix(got, "{\n") {
		t.Fatalf("no gap after a user message: %q", got)
	}
	settle(m)
	m.printItem("▸ #1 read x", false)
	settle(m)
	if !strings.HasPrefix(m.liveResponse("par"), "\n") {
		t.Fatal("live line must carry the gap")
	}
	if got := printed(m.printlnResponse("second")); !strings.HasPrefix(got, "{\n") {
		t.Fatalf("response after an item needs the gap: %q", got)
	}
	if m.responseGap() != "" {
		t.Fatal("only the first response row after items has the gap")
	}
}

// Wrapped and multi-line user text hangs under the text, not the `❯`.
func TestUserHangingIndent(t *testing.T) {
	m := newTestModel()
	m.width = 24
	got := ansi.Strip(printed(m.printlnUser("❯ aaaa bbbb cccc dddd eeee ffff\nsecond")))
	rows := strings.Split(strings.Trim(got, "{}\n"), "\n")
	if len(rows) < 4 || rows[0] != strings.Repeat("─", 24) || !strings.HasPrefix(rows[1], " ❯ aaaa") || !strings.HasPrefix(rows[2], "   ") || !strings.HasPrefix(rows[len(rows)-1], "   second") {
		t.Fatalf("rows: %q", rows)
	}
	for _, r := range rows {
		if lipgloss.Width(r) != 24 {
			t.Fatalf("row %q is %d cells, want 24", r, lipgloss.Width(r))
		}
	}
}

// Item lines stay on one row.
func TestItemLineClamped(t *testing.T) {
	m := newTestModel()
	m.width = 30
	got := ansi.Strip(printed(m.printItem("✗ #4 shell refused: "+strings.Repeat("long ", 20), true)))
	body := strings.Trim(got, "{}\n")
	if strings.Contains(body, "\n") || lipgloss.Width(body) > 30 || !strings.HasSuffix(body, "…") {
		t.Fatalf("item line: %q", body)
	}
}

// A codemode row is fitted once, inside Items.add; printItem's clamp is a
// no-op for it, so the scrollback row is byte-identical to the stored line at
// every width (one clamp, not two).
func TestPrintItemLeavesFittedCodemodeLineUntouched(t *testing.T) {
	m := newTestModel()
	for _, w := range []int{20, 40, 80, 120} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		var s Items
		it := s.AddTool(codemodeCall(), tools.Result{CodemodeDisplay: codemodePagerRecord()}, w)
		got := strings.Trim(ansi.Strip(printed(m.printItem(it.Line, false))), "{}\n")
		if got != it.Line {
			t.Fatalf("width %d: printItem changed the fitted row:\n got %q\nwant %q", w, got, it.Line)
		}
		settle(m)
	}
}

// A codemode item arriving through agent.ToolEnd prints the record's row — the
// path the TUI actually takes, width included — and its pager opens the
// record's body.
func TestCodemodeToolEndRowThroughTheApp(t *testing.T) {
	m := newTestModel()
	rec := codemodePagerRecord()
	out := ansi.Strip(printed(m.handleAgent(agent.ToolEnd{Call: codemodeCall(),
		Result: tools.Result{CodemodeDisplay: rec, Summary: "codemode: program ok (2 calls, 28ms)"}})))
	if !strings.Contains(out, "▸ #1 codemode partial · applied 1 file · ran 1 command (config.go) (28ms)") {
		t.Fatalf("tool end row: %q", out)
	}
	it, ok := m.items.Last()
	if !ok || it.Display != rec {
		t.Fatalf("the stored item carries the record: %+v", it)
	}
	m.Update(key("ctrl+o"))
	if m.pager == nil || !strings.Contains(m.pager.vp.GetContent(), "command: go test ./...") {
		t.Fatal("ctrl+o pages the record's body")
	}
}

// The shift+enter hint shows once per machine; the placeholder keeps naming
// the fallback key.
func TestShiftEnterHintOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hints.json")
	m := newTestModel()
	m.opts.HintsPath = path
	_, cmd := m.Update(hintCheckMsg{})
	if !strings.Contains(printed(cmd), "ctrl+j") || !strings.Contains(m.ta.Placeholder, "ctrl+j") {
		t.Fatal("first launch shows the hint and the placeholder")
	}
	m2 := newTestModel()
	m2.opts.HintsPath = path
	_, cmd = m2.Update(hintCheckMsg{})
	if cmd != nil || !strings.Contains(m2.ta.Placeholder, "ctrl+j") {
		t.Fatalf("second launch: no scrollback hint, placeholder stays (%v)", cmd)
	}
}

// The activity row names the operand, the streamed-token estimate and the
// queued steering count.
func TestActivityRowDetails(t *testing.T) {
	m := newAgentModel(t)
	m.running = true
	m.runStart = m.now()
	m.handleAgent(agent.ToolStart{Call: llm.ToolCall{Name: "shell", Input: []byte(`{"command":"go test ./...\nsecond"}`)}})
	m.handleAgent(agent.TextDelta{Text: strings.Repeat("x", 4800)})
	m.agent.Steer("also this", "")
	got := ansi.Strip(m.activityLine())
	for _, want := range []string{"shell go test ./...… ", "↓1.2k tok", "1 queued", "esc to interrupt"} {
		if !strings.Contains(got, want) {
			t.Fatalf("activity row lacks %q: %q", want, got)
		}
	}
	m.handleAgent(agent.ToolEnd{Call: llm.ToolCall{Name: "shell"}, Result: tools.Result{Summary: "x"}})
	if strings.Contains(ansi.Strip(m.activityLine()), "go test") {
		t.Fatal("operand clears when the tool ends")
	}
}

func rawOf(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	if r, ok := cmd().(tea.RawMsg); ok {
		return fmt.Sprint(r.Msg)
	}
	return ""
}

// Notifications fire only while the terminal is unfocused, only for a long
// run or a waiting approval, and honor tui.notify.
func TestNotifyWhenBlurred(t *testing.T) {
	m := newAgentModel(t)
	m.start.Config.TUI.Notify = "osc9"
	if m.notify("x") != nil {
		t.Fatal("a focused terminal needs no notification")
	}
	m.Update(tea.BlurMsg{})
	if got := rawOf(m.notify("moca: hi\x1b[2J")); got != "\x1b]9;moca: hi[2J\a" {
		t.Fatalf("osc9: %q", got)
	}
	m.start.Config.TUI.Notify = "bell"
	if got := rawOf(m.notify("x")); got != "\a" {
		t.Fatalf("bell: %q", got)
	}
	m.start.Config.TUI.Notify = "off"
	if m.notify("x") != nil {
		t.Fatal("off is off")
	}
	m.start.Config.TUI.Notify = "osc9"
	m.Update(tea.FocusMsg{})
	if m.notify("x") != nil {
		t.Fatal("focus returns: silent again")
	}
}

func TestNotifyOnApprovalAndLongRun(t *testing.T) {
	m := newAgentModel(t)
	m.start.Config.TUI.Notify = "osc9"
	m.Update(tea.BlurMsg{})
	_, cmd := m.Update(approvalMsg{q: tools.Question{Subject: "go"}, reply: make(chan tools.Answer, 1)})
	if !strings.Contains(rawOf(cmd), "approval needed") {
		t.Fatalf("approval waiting while blurred notifies: %q", rawOf(cmd))
	}
	now := time.Now()
	m.now = func() time.Time { return now }
	hasRaw := func(cmd tea.Cmd) bool {
		b, ok := cmd().(tea.BatchMsg)
		if !ok {
			return false
		}
		for _, c := range b {
			if c != nil {
				if r, ok := c().(tea.RawMsg); ok && strings.Contains(fmt.Sprint(r.Msg), "run finished") {
					return true
				}
			}
		}
		return false
	}
	m.runStart = now.Add(-10 * time.Second)
	if _, cmd = m.Update(runDoneMsg{}); cmd != nil && hasRaw(cmd) {
		t.Fatal("a short run does not notify")
	}
	m.runStart = now.Add(-45 * time.Second)
	if _, cmd = m.Update(runDoneMsg{}); cmd == nil || !hasRaw(cmd) {
		t.Fatal("a long run finishing while blurred notifies")
	}
}

// shift+tab walks the model's effort levels and wraps; a model without
// levels says so.
func TestShiftTabCyclesEffort(t *testing.T) {
	m := newAgentModel(t)
	out, _ := simulate(m, m.cycleEffort())
	if !strings.Contains(out, "no effort levels") {
		t.Fatalf("custom model without levels: %q", out)
	}
	t.Setenv("OPENCODE_API_KEY", "k")
	if err := m.agent.SetModel("opencode-go/glm-5.3", ""); err != nil {
		t.Fatal(err)
	}
	m.refreshStatus()
	start := m.agent.Status().Effort
	seen := []llm.Effort{start}
	for i := 0; i < 8; i++ {
		simulate(m, m.cycleEffort())
		e := m.agent.Status().Effort
		if e == start {
			break
		}
		seen = append(seen, e)
	}
	if len(seen) < 2 {
		t.Fatalf("effort never moved from %s", start)
	}
	if m.status.Effort != m.agent.Status().Effort {
		t.Fatal("the bar follows")
	}
	m.running = true
	if out, _ := simulate(m, m.cycleEffort()); !strings.Contains(out, "interrupt the run first") {
		t.Fatalf("refused mid-run: %q", out)
	}
}

// Scrollback text is downsampled to the terminal's color profile: NO_COLOR
// (ASCII) drops colors but keeps attributes, 256-color terminals get no
// truecolor sequences.
func TestScrollbackHonorsColorProfile(t *testing.T) {
	m := newTestModel()
	full := printed(m.printlnUser("❯ hi"))
	if !strings.Contains(full, "48;2;") {
		t.Fatalf("truecolor is passed through: %q", full)
	}
	settle(m)
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	got := printed(m.printlnUser("❯ hi"))
	if strings.Contains(got, "38;2;") || strings.Contains(got, "48;2;") || !strings.Contains(got, "❯ hi") {
		t.Fatalf("NO_COLOR keeps no colors: %q", got)
	}
	settle(m)
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
	got = printed(m.printlnUser("❯ hi"))
	if strings.Contains(got, "38;2;") || strings.Contains(got, "48;2;") || !strings.Contains(got, "48;5;") {
		t.Fatalf("256-color terminals get 256-color codes: %q", got)
	}
}
