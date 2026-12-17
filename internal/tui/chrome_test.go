package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestPickerTypeToFilter(t *testing.T) {
	m := newTestModel()
	var chosen string
	m.openPicker(&pickState{
		title: "switch to which model?",
		items: []pickItem{
			{key: "anthropic/claude-sonnet-5-5", label: "anthropic/claude-sonnet-5-5"},
			{key: "openai/gpt-6-luna", label: "openai/gpt-6-luna"},
			{key: "anthropic/claude-opus-5", label: "anthropic/claude-opus-5"},
		},
		onChoose: func(k string) tea.Cmd { chosen = k; return nil },
	})

	// Type a multi-token query that narrows to one model.
	for _, r := range "anth opus" {
		m.Update(key(string(r)))
	}
	if m.pick == nil || m.pick.query != "anth opus" {
		t.Fatalf("query = %q, want %q", m.pick.query, "anth opus")
	}
	vis := m.pick.visibleIndices()
	if len(vis) != 1 || m.pick.items[vis[0]].key != "anthropic/claude-opus-5" {
		t.Fatalf("visible = %v, want only anthropic/claude-opus-5", vis)
	}
	plain := ansi.Strip(m.pickerPanel())
	if !strings.Contains(plain, "/ anth opus") || !strings.Contains(plain, "(1/3)") || !strings.Contains(plain, "esc clear") {
		t.Fatalf("filter bar missing expected state:\n%s", plain)
	}

	// Enter chooses the filtered item.
	m.Update(key("enter"))
	if m.pick != nil {
		t.Fatal("picker must close on enter")
	}
	if chosen != "anthropic/claude-opus-5" {
		t.Fatalf("chosen = %q, want anthropic/claude-opus-5", chosen)
	}
}

func TestPickerEscClearsFilterBeforeCancel(t *testing.T) {
	m := newTestModel()
	m.openPicker(&pickState{
		title:      "pick",
		items:      []pickItem{{key: "a", label: "alpha"}, {key: "b", label: "beta"}},
		cancelNote: "cancelled",
		onChoose:   func(string) tea.Cmd { return nil },
	})
	m.Update(key("b"))
	if m.pick.query != "b" {
		t.Fatalf("query = %q", m.pick.query)
	}
	// First esc clears the query and keeps the picker open.
	m.Update(key("esc"))
	if m.pick == nil || m.pick.query != "" {
		t.Fatalf("first esc must clear query without closing: pick=%v", m.pick)
	}
	// Second esc cancels the picker.
	_, cmd := m.Update(key("esc"))
	if m.pick != nil {
		t.Fatal("second esc must close the picker")
	}
	if !strings.Contains(ansi.Strip(printed(cmd)), "cancelled") {
		t.Fatalf("expected cancel note")
	}
}

func TestPickerBackspaceCtrlUAndPaste(t *testing.T) {
	m := newTestModel()
	m.openPicker(&pickState{
		title:    "pick",
		items:    []pickItem{{key: "a", label: "alpha"}, {key: "b", label: "beta"}},
		onChoose: func(string) tea.Cmd { return nil },
	})
	m.Update(tea.PasteMsg{Content: "al\n\x1b[2J"})
	if m.pick.query != "al ^[[2J" {
		t.Fatalf("pasted query must be sanitized and single-line: %q", m.pick.query)
	}
	m.Update(key("ctrl+u"))
	if m.pick.query != "" {
		t.Fatalf("ctrl+u must clear query: %q", m.pick.query)
	}
	m.Update(key("z"))
	m.Update(key("z"))
	if !strings.Contains(ansi.Strip(m.pickerPanel()), "no matches") {
		t.Fatalf("unmatched query must show no matches:\n%s", ansi.Strip(m.pickerPanel()))
	}
	m.Update(key("backspace"))
	if m.pick.query != "z" {
		t.Fatalf("backspace must remove last rune: %q", m.pick.query)
	}
}

func TestComposerAndCardWidthDiscipline(t *testing.T) {
	th := DefaultTheme()
	for _, w := range []int{20, 40, 80, 120} {
		comp := renderComposer("hello world\nsecond line", w, th.ruleStyle(true), th.accentStyle(true))
		compLines := strings.Split(strings.TrimRight(comp, "\n"), "\n")
		if got := ansi.StringWidth(compLines[0]); got != w {
			t.Errorf("width %d composer top rule is %d cells", w, got)
		}
		if got := ansi.StringWidth(compLines[len(compLines)-1]); got != w {
			t.Errorf("width %d composer bottom rule is %d cells", w, got)
		}
		for _, l := range compLines[1 : len(compLines)-1] {
			if got := ansi.StringWidth(l); got > w {
				t.Errorf("width %d composer row exceeds width (%d cells): %q", w, got, ansi.Strip(l))
			}
		}
		card := renderCard("Title \x1b[2J with long text that must clamp cleanly", "line one\n"+strings.Repeat("x", w+20), w, th.separatorStyle(true), th.mutedStyle(true))
		if strings.Contains(card, "\x1b[2J") {
			t.Errorf("width %d card title must be sanitized", w)
		}
		for _, l := range strings.Split(card, "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Errorf("width %d card row is %d cells: %q", w, got, ansi.Strip(l))
			}
		}
	}
}

func TestMarkdownHorizontalRule(t *testing.T) {
	th := DefaultTheme()
	var st mdState
	got := renderMarkdown(th, &st, "before\n---\nafter", 40, true)
	plain := ansi.Strip(got)
	lines := strings.Split(plain, "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %q", len(lines), plain)
	}
	if !strings.Contains(lines[1], "────────") {
		t.Fatalf("horizontal rule not rendered: %q", lines[1])
	}
	// The rule never outgrows a narrow width (width ≤ 0 means no wrap and no
	// fill, the only case that keeps the fixed 24 cells).
	for _, w := range []int{4, 6, 20} {
		var st mdState
		rule := ansi.Strip(renderMarkdown(th, &st, "---", w, true))
		if got := ansi.StringWidth(rule); got > w {
			t.Errorf("width %d: rule spans %d cells: %q", w, got, rule)
		}
	}
}

func TestExitLabelAndQuitAliasesInDropdownAndHelp(t *testing.T) {
	// /help displays `/exit (quit)`.
	if h := HelpText(nil, nil); !strings.Contains(h, "/exit (quit)") {
		t.Fatalf("HelpText missing /exit (quit):\n%s", h)
	}
	// Typing /q, /qu, or /quit shows `exit (quit)` in the command picker.
	for _, typed := range []string{"/q", "/qu", "/quit"} {
		m := newTestModel()
		for _, r := range typed {
			m.Update(key(string(r)))
		}
		d := m.dropdown()
		if d == nil || len(d.items) == 0 || d.items[0].name != "exit" {
			t.Fatalf("%s: expected exit item in dropdown, got %+v", typed, d)
		}
		if plain := ansi.Strip(m.dropdownPanel(d)); !strings.Contains(plain, "exit (quit)") {
			t.Fatalf("%s: dropdown missing 'exit (quit)':\n%s", typed, plain)
		}
		// Exact aliases (/q, /quit) submit directly on enter; partial (/qu) completes.
		wantExact := typed == "/q" || typed == "/quit"
		if got := m.dropExact(d); got != wantExact {
			t.Fatalf("%s: dropExact=%v, want %v", typed, got, wantExact)
		}
	}
}
