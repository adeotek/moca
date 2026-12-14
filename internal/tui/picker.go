package tui

// A small modal list picker (↑/↓ · enter · esc) rendered above the input
// rule, like the login wizard's pickers. /model without an argument,
// /resume and /sessions use it; the choice runs a callback so the picker
// knows nothing of any command. With onDelete set (the sessions picker),
// ctrl+d asks for a y/N confirmation and runs onDelete for the selected
// row — the callback owns the outcome (refusal notes, reopening the list).

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type pickItem struct {
	key   string // handed to onChoose/onDelete
	label string
}

type pickState struct {
	title    string
	items    []pickItem
	cursor   int
	onChoose func(key string) tea.Cmd
	// onDelete, when set, enables ctrl+d: a confirmation step runs it for
	// the selected row's key.
	onDelete func(key string) tea.Cmd
	// enterLabel names the enter action in the legend ("switch" for
	// /sessions; "choose" when empty).
	enterLabel string
	// confirmPrompt words the delete confirmation for a row's key.
	confirmPrompt func(key string) string
	// confirm is true while the delete confirmation is showing; pickKey
	// routes every key to it then.
	confirm bool
	// cancelNote is printed (muted) when the picker is dismissed.
	cancelNote string
}

// windowRange is the slice of an n-row list to show in limit rows so that the
// cursor stays visible (the window follows it).
func windowRange(cursor, n, limit int) (start, end int) {
	if n > limit {
		start = min(max(0, cursor-limit+1), n-limit)
	}
	return start, min(n, start+limit)
}

// openPicker makes the picker modal; the caller has already refused it while
// busy.
func (m *model) openPicker(p *pickState) { m.pick = p }

// pickKey handles every key while the picker is up.
func (m *model) pickKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.pick
	if p.confirm {
		// Deleting is y/Y only: the panel says `[y] delete · [n] back`, and a
		// bare enter — the reflex "confirm" — must never destroy a session a
		// user only meant to look at. Everything else backs out.
		switch k.String() {
		case "y", "Y":
			p.confirm = false
			if p.cursor < 0 || p.cursor >= len(p.items) {
				return nil
			}
			return p.onDelete(p.items[p.cursor].key)
		case "n", "N", "enter", "esc", "ctrl+c":
			p.confirm = false
		}
		return nil
	}
	switch k.String() {
	case "up":
		p.cursor = max(0, p.cursor-1)
	case "down":
		p.cursor = min(len(p.items)-1, p.cursor+1)
	case "pgup":
		p.cursor = max(0, p.cursor-pickRows)
	case "pgdown":
		p.cursor = min(len(p.items)-1, p.cursor+pickRows)
	case "home":
		p.cursor = 0
	case "end":
		p.cursor = len(p.items) - 1
	case "ctrl+d":
		if p.onDelete != nil && len(p.items) > 0 {
			p.confirm = true
		}
	case "esc", "ctrl+c":
		m.pick = nil
		if p.cancelNote != "" {
			return m.printlnMuted(p.cancelNote)
		}
	case "enter":
		if p.cursor < 0 || p.cursor >= len(p.items) {
			return nil
		}
		m.pick = nil
		return p.onChoose(p.items[p.cursor].key)
	}
	return nil
}

// pickRows caps the rendered list.
const pickRows = 10

// listLimit is how many rows a modal list may draw: cap at most, and never
// more than the screen leaves above the input. The picker, the login
// wizard's lists and the composer dropdown share it, so every list shrinks
// the same way (Task 5 row 10).
func (m *model) listLimit(cap int) int {
	limit := cap
	if m.height > 0 {
		limit = min(limit, max(3, m.height-11))
	}
	return limit
}

// pickerPanel renders the question (or the delete confirmation) and the
// visible window of rows. The View opens it with the panel separator, so
// every panel above the input starts the same way.
func (m *model) pickerPanel() string {
	p := m.pick
	limit := m.listLimit(pickRows)
	start, end := windowRange(p.cursor, len(p.items), limit)
	var b strings.Builder
	if p.confirm {
		q := "delete this entry?"
		if p.confirmPrompt != nil && p.cursor >= 0 && p.cursor < len(p.items) {
			q = p.confirmPrompt(p.items[p.cursor].key)
		}
		b.WriteString(m.th.promptMark(m.darkBG) + Sanitize(q) + "\n")
	} else {
		b.WriteString(m.th.promptMark(m.darkBG) + Sanitize(p.title) + "\n")
	}
	for i := start; i < end; i++ {
		b.WriteString(choiceRow(i == p.cursor, p.items[i].label) + "\n")
	}
	enter := p.enterLabel
	if enter == "" {
		enter = "choose"
	}
	legend := "↑/↓ select · enter " + enter + " · esc cancel"
	if p.onDelete != nil {
		legend = "↑/↓ select · enter " + enter + " · ctrl+d delete · esc cancel"
	}
	if p.confirm {
		legend = "[y] delete · [n] back"
	}
	if len(p.items) > limit {
		legend = strconv.Itoa(p.cursor+1) + "/" + strconv.Itoa(len(p.items)) + " · " + legend
	}
	b.WriteString(m.th.mutedStyle(m.darkBG).Render(clampCells("  "+legend, max(1, m.width))))
	return b.String()
}
