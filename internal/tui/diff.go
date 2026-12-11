package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

// diffPreviewRows caps the changed lines shown under an edit item; the whole
// diff (with context) opens in the pager.
const diffPreviewRows = 8

// diffPreview renders the changed lines of a unified diff (the edit tool's
// Detail) under its item line: `+` green, `-` red, headers and context
// dropped, each row indented and clamped to the width, at most rows lines
// with the rest counted. It returns "" for a diff with no changes. The text
// is untrusted file content and goes through Sanitize before styling; the
// colors come from the theme (§3.5).
//
// The two-sided reservation below needs two changed slots plus the count row,
// i.e. rows ≥ 3: with one slot only one side can be shown, so callers keep
// rows at 3 or more (diffPreviewRows is 8).
func diffPreview(t Theme, dark bool, detail string, width, rows int) string {
	var changed []string
	inHunk := false
	for _, l := range strings.Split(Sanitize(detail), "\n") {
		if strings.HasPrefix(l, "@@") {
			inHunk = true
			continue
		}
		if !inHunk {
			continue // the ---/+++ file headers (a removed "-- x" line is content)
		}
		if strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-") {
			changed = append(changed, strings.ReplaceAll(l, "\t", strings.Repeat(" ", tabWidth)))
		}
	}
	if len(changed) == 0 {
		return ""
	}
	shown := changed
	if len(changed) > rows {
		n := max(1, rows-1)
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		has := func(sign byte) bool {
			for _, i := range idx {
				if changed[i][0] == sign {
					return true
				}
			}
			return false
		}
		// Reserve the first addition and the first deletion: a preview of a
		// big hunk that shows only one side misrepresents the change
		// (Task 5 row 17).
		for _, sign := range []byte{'+', '-'} {
			if has(sign) {
				continue
			}
			for j, l := range changed {
				if l[0] == sign {
					idx[len(idx)-1] = j
					slices.Sort(idx)
					break
				}
			}
		}
		shown = make([]string, len(idx))
		for i, j := range idx {
			shown[i] = changed[j]
		}
	}
	var out []string
	for _, l := range shown {
		if width > 8 && lipgloss.Width(l) > width-4 {
			l = clampCells(l, width-4)
		}
		if l[0] == '+' {
			out = append(out, "    "+t.diffAddStyle(dark).Render(l))
		} else {
			out = append(out, "    "+t.diffDelStyle(dark).Render(l))
		}
	}
	if rest := len(changed) - len(shown); rest > 0 {
		out = append(out, "    "+t.mutedStyle(dark).Render(fmt.Sprintf("… %d more changed %s · ctrl+o for the full diff", rest, plural(rest, "line"))))
	}
	return strings.Join(out, "\n")
}
