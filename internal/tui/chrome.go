package tui

// chrome.go draws the TUI's rounded-corner frames: the composer card around
// the input box and the modal cards for panels above it (dropdown, picker,
// approval, login). Every rendered line is clamped/padded to the terminal
// width so inline Bubble Tea never wraps a frame row.

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// composerInnerWidth is the usable text width inside the rounded composer card:
// 2 cells for "│ ", 2 cells for the "❯ " prompt (or continuation indent), and
// 2 cells for " │".
func composerInnerWidth(width int) int {
	return max(10, max(20, width)-6)
}

// cardInnerWidth is the usable text width inside a rounded panel card:
// 2 cells for "│ " on the left and 2 cells for " │" on the right.
func cardInnerWidth(width int) int {
	return max(10, max(20, width)-4)
}

// renderComposer wraps the textarea's rendered lines in a full-width rounded
// box with an accent "❯ " prompt on the first row and a matching 2-cell
// hanging indent on continuation rows.
func renderComposer(taView string, width int, border, prompt lipgloss.Style) string {
	w := max(20, width)
	inner := w - 6
	top := border.Render("╭" + strings.Repeat("─", w-2) + "╮")
	bot := border.Render("╰" + strings.Repeat("─", w-2) + "╯")
	side := border.Render("│")
	lead := prompt.Render("❯ ")

	lines := strings.Split(taView, "\n")
	if len(lines) == 0 {
		lines = []string{""}
	}
	var b strings.Builder
	b.WriteString(top)
	b.WriteByte('\n')
	for i, l := range lines {
		if ansi.StringWidth(l) > inner {
			l = ansi.Truncate(l, inner, "")
		}
		pad := max(0, inner-ansi.StringWidth(l))
		prefix := "  "
		if i == 0 {
			prefix = lead
		}
		b.WriteString(side)
		b.WriteByte(' ')
		b.WriteString(prefix)
		b.WriteString(l)
		if pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteByte(' ')
		b.WriteString(side)
		b.WriteByte('\n')
	}
	b.WriteString(bot)
	b.WriteByte('\n')
	return b.String()
}

// renderCard frames a panel body inside a full-width rounded border with an
// optional title embedded in the top rule. Every row is strictly width cells
// wide (never wraps). Untrusted title text is sanitized; body lines are
// assumed already sanitized and styled by the caller.
func renderCard(title, body string, width int, border, titleSt lipgloss.Style) string {
	w := max(20, width)
	inner := w - 4
	var top string
	if title == "" {
		top = border.Render("╭" + strings.Repeat("─", w-2) + "╮")
	} else {
		t := clampCells(Sanitize(title), max(1, w-6))
		tw := ansi.StringWidth(t)
		fill := max(0, w-5-tw) // ╭─ (2) + title + " " (1) + fill + ╮ (1) = w - 1? Let's be exact:
		// "╭─ " (3) + tw + " " (1) + fill + "╮" (1) = 5 + tw + fill == w => fill = w - 5 - tw
		top = border.Render("╭─ ") + titleSt.Render(t) + border.Render(" "+strings.Repeat("─", fill)+"╮")
	}
	bot := border.Render("╰" + strings.Repeat("─", w-2) + "╯")
	side := border.Render("│")

	var b strings.Builder
	b.WriteString(top)
	b.WriteByte('\n')
	for _, l := range strings.Split(body, "\n") {
		if ansi.StringWidth(l) > inner {
			l = ansi.Truncate(l, inner, "…")
		}
		pad := max(0, inner-ansi.StringWidth(l))
		b.WriteString(side)
		b.WriteByte(' ')
		b.WriteString(l)
		if pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteByte(' ')
		b.WriteString(side)
		b.WriteByte('\n')
	}
	b.WriteString(bot)
	return b.String()
}
