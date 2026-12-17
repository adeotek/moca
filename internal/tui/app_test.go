package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
	"github.com/charmbracelet/x/ansi"
)

// newTestModel builds a model without an agent (agent-dependent commands are
// tested in agent's own tests).
func newTestModel() *model {
	m := newModel(AppOptions{Home: "/home/u"}, nil)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m
}

// keyMsg builds the message a terminal would deliver for a keystroke string,
// so tests can drive Update with a key("...") helper.
func keyMsg(s string) tea.KeyPressMsg {
	k := tea.Key{}
	body := s
	switch {
	case strings.HasPrefix(s, "shift+"):
		k.Mod, body = tea.ModShift, s[len("shift+"):]
	case strings.HasPrefix(s, "alt+"):
		k.Mod, body = tea.ModAlt, s[len("alt+"):]
	case strings.HasPrefix(s, "ctrl+"):
		k.Mod, body = tea.ModCtrl, s[len("ctrl+"):]
	}
	switch body {
	case "enter":
		k.Code = tea.KeyEnter
	case "esc":
		k.Code = tea.KeyEscape
	case "up":
		k.Code = tea.KeyUp
	case "down":
		k.Code = tea.KeyDown
	case "tab":
		k.Code = tea.KeyTab
	default:
		r := []rune(body)
		k.Code = r[len(r)-1]
		if k.Mod == 0 {
			k.Text = body // printable keys carry their text
		}
	}
	return tea.KeyPressMsg(k)
}

func key(s string) tea.Msg { return keyMsg(s) }

func TestStreamingCommitsCompletedLines(t *testing.T) {
	m := newTestModel()
	m.running = true
	_, cmd := m.Update(agentEventMsg{agent.TextDelta{Text: "line one\nline t"}})
	if cmd == nil || !strings.Contains(m.live.String(), "line t") || strings.Contains(m.live.String(), "line one") {
		t.Fatalf("completed line printed, partial kept live: %q", m.live.String())
	}
}

func TestApprovalPreservesDraft(t *testing.T) {
	m := newTestModel()
	m.input.Insert("half-typed")
	m.syncTextarea()
	reply := make(chan tools.Answer, 1)
	m.Update(approvalMsg{q: tools.Question{Kind: "shell", Subject: "python", CanAlways: true}, reply: reply})
	m.Update(key("o"))
	if got := <-reply; got != tools.AllowOnce {
		t.Fatal(got)
	}
	if m.input.Text() != "half-typed" {
		t.Fatal("draft untouched by approval keys")
	}
	m.Update(approvalMsg{q: tools.Question{Kind: "shell", Subject: "rm"}, reply: reply})
	m.Update(key("a"))
	select {
	case <-reply:
		t.Fatal("`a` is not offered for ask-every-time commands")
	default:
	}
	if m.input.Text() != "half-typed" {
		t.Fatalf("a swallowed `a` must not be typed into the draft: %q", m.input.Text())
	}
	m.Update(key("esc"))
	if got := <-reply; got != tools.Deny {
		t.Fatal("esc on prompt = deny")
	}
}

func TestThinkingCollapsedOnTurnEnd(t *testing.T) {
	m := newTestModel()
	m.Update(agentEventMsg{agent.ThinkingDelta{Text: "secret\nreasoning"}})
	if strings.Contains(m.View().Content, "secret") {
		t.Fatal("thinking never shown expanded outside the pager")
	}
	m.Update(agentEventMsg{agent.TurnEnd{Message: llm.Message{}}})
	it, ok := m.items.Last()
	// The block streamed from deltas, so its line carries the duration.
	if !ok || it.Kind != "thinking" || it.Line != "⋯ #1 thinking 2 lines · <1s" {
		t.Fatal(it)
	}
}

func TestPasteDoesNotSend(t *testing.T) {
	m := newTestModel()
	m.Update(tea.PasteMsg{Content: strings.Repeat("x\n", 80)})
	if m.running || m.input.Display() != "[paste 80 lines #1]" {
		t.Fatal(m.input.Display())
	}
}

// A run that dies mid-retry must not leave the retry transient in the bar.
func TestRunDoneClearsTransient(t *testing.T) {
	m := newTestModel()
	m.status.Transient = "retry 5/5 · 16s"
	m.handleRunDone(runDoneMsg{err: context.Canceled})
	if m.status.Transient != "" {
		t.Fatal("transient stuck after a failed run")
	}
}

// The approval panel is model-supplied text: it must be sanitized like every
// other untrusted surface. The command is shown in full up to the row cap
// (an approved interpreter runs the heredoc below its first line), and the
// overflow is counted.
func TestApprovalPromptSanitized(t *testing.T) {
	got := approvalPanel(&approvalState{approvalMsg: approvalMsg{q: tools.Question{Subject: "seq", Detail: "seq 'x\x1b[2Jy'\nsecond line"}}}, 80, 6, DefaultTheme(), true)
	if strings.Contains(got, "\x1b[2J") {
		t.Fatalf("unescaped control byte in prompt: %q", got)
	}
	if !strings.Contains(got, "^[[2J") || !strings.Contains(got, "second line") {
		t.Fatalf("every detail line is shown, sanitized: %q", got)
	}
	long := approvalPanel(&approvalState{approvalMsg: approvalMsg{q: tools.Question{Subject: "python3", Detail: "python3 - <<'EOF'\na\nb\nc\nd\ne\nf\nEOF"}}}, 80, 4, DefaultTheme(), true)
	if !strings.Contains(long, "a") || strings.Contains(long, "│ d") || !strings.Contains(long, "+5 lines") {
		t.Fatalf("overflow must be capped and counted: %q", long)
	}
}

// The scrollback opens with the title + version and the greeting.
func TestWelcomeLines(t *testing.T) {
	w := (&model{th: DefaultTheme(), darkBG: true}).welcomeText()
	for _, want := range []string{"moca", config.Version, "How can I help you today?"} {
		if !strings.Contains(w, want) {
			t.Fatalf("welcome %q missing %q", w, want)
		}
	}
}

// /exit and its /q, /quit aliases quit (same path as ctrl+c twice). The
// submission is an echo-print-then-quit sequence, so drive it.
func TestExitCommandQuits(t *testing.T) {
	m := newAgentModel(t)
	for _, in := range []string{"/exit", "/q", "/quit"} {
		m.input.Insert(in)
		m.syncTextarea()
		cmd := m.submit()
		if cmd == nil {
			t.Fatalf("%s: no command", in)
		}
		if _, quit := simulate(m, cmd); !quit {
			t.Fatalf("%s: the submission must quit", in)
		}
	}
}

// The input area renders between two full-width horizontal rules (no vertical
// side borders) with an accent ❯ prompt on the first line.
func TestInputRulesAndNoPrefix(t *testing.T) {
	m := newTestModel()
	v := m.View().Content
	plain := ansi.Strip(v)
	if m.ta.Prompt != "" {
		t.Fatalf("input prompt %q", m.ta.Prompt)
	}
	if strings.Contains(plain, "›") {
		t.Fatalf("scrollback user marker leaked into the view:\n%s", plain)
	}
	if rule := strings.Repeat("─", 120); strings.Count(plain, rule) != 2 {
		t.Fatalf("want two full-width horizontal rules:\n%s", plain)
	}
	if !strings.Contains(plain, "\n❯ ") {
		t.Fatalf("want flush-left composer prompt glyph:\n%s", plain)
	}
}

// fullWidthRules returns the view's full-width horizontal rule lines (the test
// width is 120). Comparison drops the SGR so styled rules still match.
func fullWidthRules(v string) []string {
	rule := strings.Repeat("─", 120)
	var out []string
	for _, l := range strings.Split(v, "\n") {
		if ansi.Strip(l) == rule {
			out = append(out, l)
		}
	}
	return out
}

// cardBorders returns the view's full-width rounded top/bottom border lines
// (the test width is 120). Comparison drops the SGR so styled borders match.
func cardBorders(v string) []string {
	var out []string
	for _, l := range strings.Split(v, "\n") {
		p := ansi.Strip(l)
		if ansi.StringWidth(p) == 120 &&
			((strings.HasPrefix(p, "╭") && strings.HasSuffix(p, "╮")) ||
				(strings.HasPrefix(p, "╰") && strings.HasSuffix(p, "╯"))) {
			out = append(out, l)
		}
	}
	return out
}

// The two rules framing the input area take the welcome badge's accent orange
// (§3.5) — #d97706, one SGR on the `moca` word and on both rules.
func TestInputRulesUseAccentOrange(t *testing.T) {
	m := newTestModel()
	const orange = "38;2;217;119;6" // #d97706
	if !strings.Contains(m.welcomeText(), orange) {
		t.Fatalf("the welcome badge must carry the accent orange: %q", m.welcomeText())
	}
	v := m.View().Content
	rules := fullWidthRules(v)
	if len(rules) != 2 {
		t.Fatalf("want the two input rules, got %d:\n%s", len(rules), v)
	}
	for _, l := range rules {
		if !strings.Contains(l, orange) {
			t.Fatalf("input rule not in the accent orange: %q", l)
		}
	}
}

// The picker renders inside a rounded card in the theme's separator grey
// (§3.5), visible exactly while the picker is (the input rules below stay
// accent orange).
func TestPickerSeparatorRule(t *testing.T) {
	for _, tc := range []struct {
		dark bool
		grey string
	}{{true, "38;2;91;99;107"}, // #5b636b
		{false, "38;2;158;167;176"}} { // #9ea7b0
		m := newTestModel()
		m.darkBG = tc.dark
		if got := cardBorders(m.View().Content); len(got) != 0 {
			t.Fatalf("dark=%v: %d card borders without a picker, want 0", tc.dark, len(got))
		}
		m.openPicker(&pickState{title: "pick one", items: []pickItem{{key: "a", label: "first"}}})
		v := m.View().Content
		borders := cardBorders(v)
		if len(borders) != 2 {
			t.Fatalf("dark=%v: want picker card (2 borders), got %d:\n%s", tc.dark, len(borders), v)
		}
		if !strings.Contains(borders[0], tc.grey) || !strings.Contains(ansi.Strip(borders[0]), "pick one") {
			t.Fatalf("dark=%v: picker top border must be separator grey with title: %q", tc.dark, borders[0])
		}
		if !strings.Contains(borders[1], tc.grey) {
			t.Fatalf("dark=%v: picker bottom border must be separator grey: %q", tc.dark, borders[1])
		}
		for _, l := range fullWidthRules(v) {
			if !strings.Contains(l, "38;2;217;119;6") {
				t.Fatalf("dark=%v: input rule lost the accent: %q", tc.dark, l)
			}
		}
		m.pick = nil
		if got := cardBorders(m.View().Content); len(got) != 0 {
			t.Fatalf("dark=%v: %d borders after the picker closed, want 0", tc.dark, len(got))
		}
	}
}

// Every panel above the composer renders inside a rounded card (§3.5) — the
// `/`-dropdown, the approval prompt (warning border) and the picker alike (the
// login wizard has its own pin) — with the accent input rules below it.
// The activity row is not a panel.
func TestEveryPanelOpensWithTheSeparatorRule(t *testing.T) {
	const grey = "38;2;91;99;107"   // #5b636b separator
	const warn = "\x1b[33m"         // ANSI 3 warning
	const accent = "38;2;217;119;6" // #d97706 input rules
	cases := []struct {
		name   string
		open   func(m *model)
		border string
		title  string
		first  string // inside the card, right under the top border
	}{
		{"dropdown", func(m *model) {
			m.input.Insert("/")
			m.syncTextarea()
		}, grey, "Commands", "❯"},
		{"approval", func(m *model) {
			m.approval = &approvalState{approvalMsg: approvalMsg{
				q:     tools.Question{Kind: "shell", Subject: "python3", CanAlways: true},
				reply: make(chan tools.Answer, 1),
			}}
		}, warn, "Approval", "? allow `python3`?"},
		{"picker", func(m *model) {
			m.openPicker(&pickState{title: "pick one", items: []pickItem{{key: "a", label: "first"}}})
		}, grey, "pick one", "/ type to filter"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel()
			tc.open(m)
			v := m.View().Content
			borders := cardBorders(v)
			if len(borders) != 2 {
				t.Fatalf("want panel card (2 borders), got %d:\n%s", len(borders), v)
			}
			if !strings.Contains(borders[0], tc.border) || !strings.Contains(ansi.Strip(borders[0]), tc.title) {
				t.Fatalf("panel top border mismatch: %q", borders[0])
			}
			rules := fullWidthRules(v)
			if len(rules) != 2 {
				t.Fatalf("want two accent input rules, got %d:\n%s", len(rules), v)
			}
			for _, l := range rules {
				if !strings.Contains(l, accent) {
					t.Fatalf("input rule lost the accent: %q", l)
				}
			}
			lines := strings.Split(v, "\n")
			idx := -1
			for i, l := range lines {
				if l == borders[0] {
					idx = i
					break
				}
			}
			if idx < 0 || !strings.Contains(ansi.Strip(lines[idx+1]), tc.first) {
				t.Fatalf("card top border must sit directly above %q:\n%s", tc.first, v)
			}
		})
	}
	// The activity row is a status line, not a panel: it opens no card.
	m := newTestModel()
	m.running = true
	if got := cardBorders(m.View().Content); len(got) != 0 {
		t.Fatalf("%d card borders with the activity row up, want 0", len(got))
	}
}

// A skill invoked by name starts a run whose message points the agent at
// the skill's path — the scrollback echoes it, exactly like a prompt
// template's expansion.
func TestSkillSubmissionStartsARun(t *testing.T) {
	m := newAgentModel(t)
	writeSkill(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "moca", "skills"), "deploy", "ship it")
	m.agent.ReloadSkills()
	out, _ := simulate(m, tuiCmd(t, m, "/deploy prod"))
	// The echo is styled (and wrapped/padded to the terminal width by
	// printlnUser): strip the SGR sequences before matching.
	norm := strings.Join(strings.Fields(ansi.Strip(out)), " ")
	for _, want := range []string{"Load and follow the deploy skill", "skills/deploy/SKILL.md", "for this request: prod"} {
		if !strings.Contains(norm, want) {
			t.Fatalf("skill submission echo missing %q:\n%s", want, norm)
		}
	}
	if m.running {
		t.Fatal("the run must complete")
	}
}
