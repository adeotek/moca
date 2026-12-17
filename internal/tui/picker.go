package tui

// A small modal list picker (↑/↓ · type to filter · enter · esc) rendered
// inside a rounded card above the composer. /model without an argument,
// /resume, /sessions and /mode use it; the choice runs a callback so the
// picker knows nothing of any command. With onDelete set (the sessions
// picker), ctrl+d asks for a y/N confirmation and runs onDelete for the
// selected row — the callback owns the outcome (refusal notes, reopening the
// list).

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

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
	query    string // live type-to-filter query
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

// visibleIndices returns the indices into p.items matching p.query (all items
// when p.query is empty). Multi-token queries require every whitespace-separated
// token to match case-insensitively in either the label or key.
func (p *pickState) visibleIndices() []int {
	if p.query == "" {
		idx := make([]int, len(p.items))
		for i := range p.items {
			idx[i] = i
		}
		return idx
	}
	tokens := strings.Fields(strings.ToLower(p.query))
	if len(tokens) == 0 {
		idx := make([]int, len(p.items))
		for i := range p.items {
			idx[i] = i
		}
		return idx
	}
	var out []int
	for i, it := range p.items {
		hay := strings.ToLower(it.label + " " + it.key)
		matched := true
		for _, tok := range tokens {
			if !strings.Contains(hay, tok) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, i)
		}
	}
	return out
}

// selectedItem returns the currently highlighted item and true, or zero/false
// when no visible row is selected.
func (p *pickState) selectedItem(vis []int) (pickItem, bool) {
	if p.cursor < 0 || p.cursor >= len(vis) {
		return pickItem{}, false
	}
	return p.items[vis[p.cursor]], true
}

// paste appends pasted text to the live filter query as one sanitized line.
func (p *pickState) paste(s string) {
	if p.confirm {
		return
	}
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(s)
	s = strings.TrimSpace(Sanitize(s))
	if s == "" {
		return
	}
	p.query += s
	p.cursor = 0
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
	vis := p.visibleIndices()
	if p.confirm {
		// Deleting is y/Y only: the panel says `[y] delete · [n] back`, and a
		// bare enter — the reflex "confirm" — must never destroy a session a
		// user only meant to look at. Everything else backs out.
		switch k.String() {
		case "y", "Y":
			p.confirm = false
			it, ok := p.selectedItem(vis)
			if !ok {
				return nil
			}
			return p.onDelete(it.key)
		case "n", "N", "enter", "esc", "ctrl+c":
			p.confirm = false
		}
		return nil
	}
	switch k.String() {
	case "up":
		p.cursor = max(0, p.cursor-1)
	case "down":
		if len(vis) > 0 {
			p.cursor = min(len(vis)-1, p.cursor+1)
		}
	case "pgup":
		p.cursor = max(0, p.cursor-pickRows)
	case "pgdown":
		if len(vis) > 0 {
			p.cursor = min(len(vis)-1, p.cursor+pickRows)
		}
	case "home":
		p.cursor = 0
	case "end":
		p.cursor = max(0, len(vis)-1)
	case "backspace":
		if len(p.query) > 0 {
			_, sz := utf8.DecodeLastRuneInString(p.query)
			p.query = p.query[:len(p.query)-sz]
			p.cursor = 0
		}
	case "ctrl+u":
		if p.query != "" {
			p.query = ""
			p.cursor = 0
		}
	case "ctrl+d":
		if p.onDelete != nil && len(vis) > 0 {
			p.confirm = true
		}
	case "esc":
		if p.query != "" {
			p.query = ""
			p.cursor = 0
			return nil
		}
		m.pick = nil
		if p.cancelNote != "" {
			return m.printlnMuted(p.cancelNote)
		}
	case "ctrl+c":
		m.pick = nil
		if p.cancelNote != "" {
			return m.printlnMuted(p.cancelNote)
		}
	case "enter":
		it, ok := p.selectedItem(vis)
		if !ok {
			return nil
		}
		m.pick = nil
		return p.onChoose(it.key)
	default:
		if k.Text != "" && !strings.ContainsAny(k.Text, "\r\n\t") {
			p.query += Sanitize(k.Text)
			p.cursor = 0
		}
	}
	return nil
}

// pickRows caps the rendered list.
const pickRows = 10

// listLimit is how many rows a modal list may draw: cap at most, and never
// more than the screen leaves above the composer. The picker, the login
// wizard's lists and the composer dropdown share it, so every list shrinks
// the same way (Task 5 row 10).
func (m *model) listLimit(cap int) int {
	limit := cap
	if m.height > 0 {
		limit = min(limit, max(1, m.height-10))
	}
	return limit
}

// pickerPanel renders the question (or the delete confirmation), the live
// filter bar, the visible window of rows and the legend inside a rounded card.
func (m *model) pickerPanel() string {
	p := m.pick
	width := max(20, m.width)
	inner := cardInnerWidth(width)
	muted := m.th.mutedStyle(m.darkBG)
	accent := m.th.accentStyle(m.darkBG)
	vis := p.visibleIndices()
	limit := m.listLimit(pickRows)
	if p.cursor >= len(vis) {
		p.cursor = max(0, len(vis)-1)
	}
	start, end := windowRange(p.cursor, len(vis), limit)

	var b strings.Builder
	border := m.th.separatorStyle(m.darkBG)
	titleSt := muted
	cardTitle := p.title
	if p.confirm {
		border = m.th.warningStyle(m.darkBG)
		titleSt = border
		cardTitle = "Confirm"
		q := "delete this entry?"
		if p.confirmPrompt != nil {
			if it, ok := p.selectedItem(vis); ok {
				q = p.confirmPrompt(it.key)
			}
		}
		b.WriteString(m.th.promptMark(m.darkBG) + bold.Render(clampCells(Sanitize(q), max(1, inner-2))) + "\n")
	} else {
		// Filter input row.
		if p.query != "" {
			count := fmt.Sprintf("  (%d/%d)", len(vis), len(p.items))
			qRoom := max(4, inner-4-len(count)-1)
			b.WriteString(accent.Render("  / ") + clampCells(Sanitize(p.query), qRoom) + accent.Render("▏") + muted.Render(count) + "\n")
		} else {
			b.WriteString(muted.Render(clampCells("  / type to filter…", max(1, inner))) + "\n")
		}
	}

	if len(vis) == 0 {
		b.WriteString("  " + muted.Render("no matches") + "\n")
	} else {
		for i := start; i < end; i++ {
			b.WriteString(m.styledChoiceRow(i == p.cursor, p.items[vis[i]].label, inner) + "\n")
		}
	}

	enter := p.enterLabel
	if enter == "" {
		enter = "choose"
	}
	escHint := "esc cancel"
	if p.query != "" {
		escHint = "esc clear"
	}
	legend := "↑/↓ select · enter " + enter + " · " + escHint
	if p.onDelete != nil {
		legend = "↑/↓ select · enter " + enter + " · ctrl+d delete · " + escHint
	}
	if p.confirm {
		legend = "[y] delete · [n] back"
	}
	if len(vis) > limit {
		legend = strconv.Itoa(p.cursor+1) + "/" + strconv.Itoa(len(vis)) + " · " + legend
	}
	b.WriteString(muted.Render(clampCells("  "+legend, max(1, inner))))
	return renderCard(cardTitle, b.String(), width, border, titleSt)
}
