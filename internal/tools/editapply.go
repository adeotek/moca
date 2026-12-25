package tools

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

type hunk struct {
	Line     int // 1-based start line in the original
	Old, New []string
}

var bom = []byte{0xEF, 0xBB, 0xBF}

func splitLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

var lineNumPrefix = regexp.MustCompile(`(?m)^\s*\d+\|`)

// applyEdit implements the SPECS §10 edit contract on an LF-normalized, BOM-stripped view
// and restores the file's dominant line ending and BOM on output.
func applyEdit(content []byte, oldS, newS string, replaceAll bool) ([]byte, []hunk, error) {
	if oldS == "" {
		return nil, nil, errors.New("old_string is empty; to create or overwrite a whole file use write")
	}
	if oldS == newS {
		return nil, nil, errors.New("old_string and new_string are identical; nothing to change")
	}
	hasBOM := bytes.HasPrefix(content, bom)
	content = bytes.TrimPrefix(content, bom)
	if !utf8.Valid(content) {
		return nil, nil, errors.New("file is not valid UTF-8; edit refused")
	}
	crlf := bytes.Count(content, []byte("\r\n"))
	lf := bytes.Count(content, []byte("\n")) - crlf
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	oldS = strings.ReplaceAll(oldS, "\r\n", "\n")
	newS = strings.ReplaceAll(newS, "\r\n", "\n")

	var out string
	var hunks []hunk
	n := strings.Count(text, oldS)
	switch {
	case n == 1 || (n > 1 && replaceAll):
		out, hunks = replaceExact(text, oldS, newS)
	case n > 1:
		return nil, nil, fmt.Errorf("old_string has %d matches (lines %s); add surrounding context to make it unique, or set replace_all", n, joinInts(matchLines(text, oldS)))
	case replaceAll:
		msg := "old_string not found (replace_all only matches exactly); re-read the file and copy the text verbatim"
		if lineNumPrefix.MatchString(oldS) {
			msg += "; old_string looks like it includes read's `N|` line-number prefixes — drop them"
		}
		return nil, nil, errors.New(msg)
	default:
		var err error
		out, hunks, err = replaceFuzzy(text, oldS, newS)
		if err != nil {
			return nil, nil, err
		}
	}
	if crlf > lf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	res := []byte(out)
	if hasBOM {
		res = append(append([]byte{}, bom...), res...)
	}
	return res, hunks, nil
}

func lineOf(text string, byteOff int) int { return strings.Count(text[:byteOff], "\n") + 1 }

func matchLines(text, s string) []int {
	var ls []int
	for off := 0; ; {
		i := strings.Index(text[off:], s)
		if i < 0 {
			return ls
		}
		ls = append(ls, lineOf(text, off+i))
		off += i + len(s)
	}
}

func joinInts(xs []int) string {
	s := make([]string, len(xs))
	for i, x := range xs {
		s[i] = fmt.Sprint(x)
	}
	return strings.Join(s, ", ")
}

// splitEOF splits the final segment of text/out matching splitLines' trailing-
// newline convention so a hunk touching EOF never carries a phantom trailing "".
func splitEOF(seg string, atStart bool) []string {
	if atStart {
		return splitLines(seg)
	}
	if seg == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(seg, "\n"), "\n")
}

// replaceExact replaces every exact occurrence; matches whose affected line
// spans overlap (such as multiple hits on one line with replace_all) are merged
// into a single hunk so diffs, line counts, and shifts stay disjoint.
func replaceExact(text, oldS, newS string) (string, []hunk) {
	type match struct {
		start, end int
	}
	type group struct {
		ls, le  int
		matches []match
	}
	var sb strings.Builder
	var groups []group
	off := 0
	for {
		i := strings.Index(text[off:], oldS)
		if i < 0 {
			break
		}
		start, end := off+i, off+i+len(oldS)
		ls := strings.LastIndex(text[:start], "\n") + 1
		le := len(text)
		if j := strings.IndexByte(text[end:], '\n'); j >= 0 {
			le = end + j
		}
		m := match{start: start, end: end}
		if n := len(groups); n > 0 && ls <= groups[n-1].le {
			if le > groups[n-1].le {
				groups[n-1].le = le
			}
			groups[n-1].matches = append(groups[n-1].matches, m)
		} else {
			groups = append(groups, group{ls: ls, le: le, matches: []match{m}})
		}
		sb.WriteString(text[off:start])
		sb.WriteString(newS)
		off = end
	}
	sb.WriteString(text[off:])

	hunks := make([]hunk, 0, len(groups))
	for _, g := range groups {
		var seg strings.Builder
		pos := g.ls
		for _, m := range g.matches {
			seg.WriteString(text[pos:m.start])
			seg.WriteString(newS)
			pos = m.end
		}
		seg.WriteString(text[pos:g.le])
		oldSeg := text[g.ls:g.le]
		newSeg := seg.String()
		var oldLines, newLines []string
		if g.le == len(text) {
			oldLines = splitEOF(oldSeg, g.ls == 0)
			newLines = splitEOF(newSeg, g.ls == 0)
		} else {
			oldLines = strings.Split(oldSeg, "\n")
			newLines = strings.Split(newSeg, "\n")
		}
		hunks = append(hunks, hunk{
			Line: lineOf(text, g.ls),
			Old:  oldLines,
			New:  newLines,
		})
	}
	return sb.String(), hunks
}

func indentOf(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " 	"))] }

// inferSpaceIndentUnit returns the space indent unit most likely behind the
// lines' indentation: the most frequent step of at least two columns between
// distinct space-indentation widths (with 0 as the baseline), the smallest
// step on a tie, and 0 when there is no measurable step; callers fall back to
// 4 spaces. Tab-indented lines are skipped: they belong to the tab style and
// must not distort the space unit. One-column steps are ignored — alignment
// inside a block comment (`/*\n * doc\n */`, widths 4 and 5) is not an indent
// unit, and letting it win collapsed the unit to 1, multiplying tabs on every
// fuzzy edit that carried such a comment.
func inferSpaceIndentUnit(lines []string) int {
	seen := map[int]bool{}
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ind := indentOf(l)
		if ind == "" {
			// Only a line that actually sits at column 0 anchors the
			// baseline: seeding 0 unconditionally made a uniformly
			// indented slice (a few sibling lines at column 8) infer
			// its absolute column width as the unit and defeated the
			// whole-file fallback.
			seen[0] = true
			continue
		}
		if strings.Contains(ind, "	") {
			continue
		}
		seen[len(ind)] = true
	}
	widths := make([]int, 0, len(seen))
	for w := range seen {
		widths = append(widths, w)
	}
	sort.Ints(widths)
	counts := map[int]int{}
	for i := 1; i < len(widths); i++ {
		for j := 0; j < i; j++ {
			if d := widths[i] - widths[j]; d >= 2 {
				counts[d]++
			}
		}
	}
	unit, best := 0, 0
	diffs := make([]int, 0, len(counts))
	for d := range counts {
		diffs = append(diffs, d)
	}
	sort.Ints(diffs)
	for _, d := range diffs {
		if counts[d] > best {
			unit, best = d, counts[d]
		}
	}
	return unit
}

// indentRemainder is the sub-level column offset indentLevel drops — block
// comment `*` alignment and similar. Re-indenting keeps it so a translated
// comment block stays aligned.
func indentRemainder(ind string, tabs bool, unit int) int {
	if unit < 1 {
		unit = 4
	}
	spaces := 0
	for i := 0; i < len(ind); i++ {
		if ind[i] == '	' && tabs {
			continue
		}
		spaces++
	}
	return spaces % unit
}

// indentLevel measures indentation in levels of unit columns; a tab is one
// level when tabs is set, otherwise tab characters count as spaces.
func indentLevel(ind string, tabs bool, unit int) int {
	if unit < 1 {
		unit = 4
	}
	lvl, spaces := 0, 0
	for i := 0; i < len(ind); i++ {
		if ind[i] == '	' && tabs {
			lvl++
		} else {
			spaces++
		}
	}
	return lvl + spaces/unit
}

// indentShiftLevels shifts base by delta indent levels in the file's style:
// one tab per level when tabs, else unit spaces per level. A negative delta
// trims levels from the end of the base indentation.
func indentShiftLevels(base string, delta int, tabs bool, unit int) string {
	if delta == 0 {
		return base
	}
	if unit < 1 {
		unit = 4
	}
	if delta > 0 {
		if tabs {
			return base + strings.Repeat("	", delta)
		}
		return base + strings.Repeat(" ", delta*unit)
	}
	return trimIndentLevels(base, -delta, tabs, unit)
}

func trimIndentLevels(s string, levels int, tabs bool, unit int) string {
	b := []byte(s)
	for ; levels > 0 && len(b) > 0; levels-- {
		if tabs && b[len(b)-1] == '	' {
			b = b[:len(b)-1]
			continue
		}
		removed := 0
		for len(b) > 0 && removed < unit && b[len(b)-1] == ' ' {
			b = b[:len(b)-1]
			removed++
		}
		if removed == 0 && len(b) > 0 {
			b = b[:len(b)-1]
		}
	}
	return string(b)
}

// nearestLineHint suggests the closest matching line when old_string misses:
// the first non-trivial line (>= 8 non-space chars) of old_string that
// matches one to three of the file's lines yields the line numbers and a
// targeted re-read offset for old_string's own start, so the model fetches a
// small window instead of re-reading the whole file. Trying later lines
// keeps the hint when the line the model misremembered is the first one.
func nearestLineHint(fileLines, oldLines []string) string {
	for j, ol := range oldLines {
		probe := strings.TrimSpace(ol)
		if len(probe) < 8 {
			continue
		}
		var hits []int
		tooMany := false
		for i, fl := range fileLines {
			if strings.TrimSpace(fl) == probe {
				hits = append(hits, i+1)
				if len(hits) > 3 {
					tooMany = true
					break
				}
			}
		}
		if tooMany || len(hits) == 0 {
			continue
		}
		ls := make([]string, len(hits))
		for i, h := range hits {
			ls[i] = fmt.Sprint(h)
		}
		return fmt.Sprintf(" (closest line match near line(s) %s — re-read with offset=%d)", strings.Join(ls, ", "), max(1, hits[0]-j-3))
	}
	return ""
}

func replaceFuzzy(text, oldS, newS string) (string, []hunk, error) {
	oldLines := splitLines(oldS)
	if text == "" || len(oldLines) == 0 {
		msg := "old_string not found (exact or whitespace-insensitive); re-read the relevant lines and retry with the exact text"
		if lineNumPrefix.MatchString(oldS) {
			msg += "; old_string looks like it includes read's `N|` line-number prefixes — drop them"
		}
		return "", nil, errors.New(msg)
	}
	fileLines := strings.Split(text, "\n")
	norm := func(s string) string { return strings.TrimSpace(s) }
	var starts []int
	for i := 0; i+len(oldLines) <= len(fileLines); i++ {
		ok := true
		for j, ol := range oldLines {
			if norm(fileLines[i+j]) != norm(ol) {
				ok = false
				break
			}
		}
		if ok {
			starts = append(starts, i)
		}
	}
	if len(starts) == 0 {
		msg := "old_string not found (exact or whitespace-insensitive); re-read the relevant lines and retry with the exact text"
		if lineNumPrefix.MatchString(oldS) {
			msg += "; old_string looks like it includes read's `N|` line-number prefixes — drop them"
		}
		return "", nil, errors.New(msg + nearestLineHint(fileLines, oldLines))
	}
	if len(starts) > 1 {
		ls := make([]int, len(starts))
		for k, s := range starts {
			ls[k] = s + 1
		}
		return "", nil, fmt.Errorf("old_string has no exact match and %d whitespace-insensitive matches (lines %s); add more context", len(starts), joinInts(ls))
	}
	at := starts[0]
	matched := fileLines[at : at+len(oldLines)]
	// indentation delta between old_string's first non-blank line and the file line it matched
	var oldInd, fileInd string
	for j, ol := range oldLines {
		if strings.TrimSpace(ol) != "" {
			oldInd, fileInd = indentOf(ol), indentOf(fileLines[at+j])
			break
		}
	}
	newLines := splitLines(newS)
	allOld := append(append([]string{}, oldLines...), newLines...)
	oldTabs := false
	for _, l := range allOld {
		if strings.Contains(indentOf(l), "	") {
			oldTabs = true
			break
		}
	}
	oldUnit := inferSpaceIndentUnit(allOld)
	if oldUnit == 0 {
		oldUnit = 4
	}
	// The file's own indent style decides the re-indentation unit. Detect it
	// from the matched line and slice first: one tab-prefixed line elsewhere
	// (a raw string literal in a space-indented file) must not flip the whole
	// file to tabs. Fall back to a whole-file scan only when the matched slice
	// itself has no indented line.
	fileTabs := strings.Contains(fileInd, "	")
	if fileInd == "" {
		sawIndent := false
		for _, fl := range matched {
			ind := indentOf(fl)
			if ind == "" {
				continue
			}
			sawIndent = true
			fileTabs = strings.Contains(ind, "	")
			break
		}
		if !sawIndent {
			for _, fl := range fileLines {
				if strings.HasPrefix(fl, "	") {
					fileTabs = true
					break
				}
			}
		}
	}
	fileUnit := 4
	if !fileTabs {
		fileUnit = inferSpaceIndentUnit(matched)
		if fileUnit == 0 {
			fileUnit = inferSpaceIndentUnit(fileLines)
		}
		if fileUnit == 0 {
			fileUnit = 4
		}
	}
	baseLevel := indentLevel(oldInd, oldTabs, oldUnit)
	// fileInd is the whole leading whitespace of the matched line,
	// including any sub-level alignment (a block comment's ` * `). Strip
	// that remainder before shifting levels: keeping it in base and adding
	// each replacement line's own remainder counted the alignment twice,
	// and a dedent trimmed the trailing space instead of a real level.
	fileRem := indentRemainder(fileInd, fileTabs, fileUnit)
	baseFileInd := fileInd[:len(fileInd)-fileRem]
	var repl []string
	for _, nl := range newLines {
		if strings.TrimSpace(nl) == "" {
			repl = append(repl, "")
			continue
		}
		ind := indentOf(nl)
		delta := indentLevel(ind, oldTabs, oldUnit) - baseLevel
		rem := indentRemainder(ind, oldTabs, oldUnit)
		repl = append(repl, indentShiftLevels(baseFileInd, delta, fileTabs, fileUnit)+strings.Repeat(" ", rem)+strings.TrimLeft(nl, " 	"))
	}
	orig := fileLines[at : at+len(oldLines)]
	out := append(append(append([]string{}, fileLines[:at]...), repl...), fileLines[at+len(oldLines):]...)
	// A trailing blank old line may match the phantom element after the
	// file's final newline (strings.Split yields it; the diff's line model,
	// splitLines, does not): keep it out of the hunk, or the diff indexes
	// past the end of the file.
	hunkNew := repl
	if at+len(oldLines) == len(fileLines) && strings.HasSuffix(text, "\n") && len(orig) > 0 {
		orig = orig[:len(orig)-1]
		if n := len(hunkNew); n > 0 && hunkNew[n-1] == "" {
			hunkNew = hunkNew[:n-1]
		}
	}
	return strings.Join(out, "\n"), []hunk{{Line: at + 1, Old: orig, New: hunkNew}}, nil
}

// formatDiff renders unified-diff hunks with 2 lines of context, computed
// from the original and new full line slices. Common leading/trailing lines
// inside a hunk become context.
func formatDiff(path string, orig, upd []string, hunks []hunk) string {
	return formatDiffWithContext(path, orig, upd, hunks, 2, 0)
}

// formatDiffWithContext is formatDiff with the context window and a
// model-facing context-line cap: ctxLines lines surround each change; when
// maxCtxLineLen > 0, unchanged " " context lines longer than that many runes
// are clipped with an ellipsis. Changed (- / +) lines are never clipped: they
// carry the edit. The TUI Detail keeps the full 2-line render.
func formatDiffWithContext(path string, orig, upd []string, hunks []hunk, ctxLines, maxCtxLineLen int) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", path, path)
	shift := 0
	ctxLine := func(l string) string {
		if maxCtxLineLen <= 0 {
			return l
		}
		r := []rune(l)
		if len(r) <= maxCtxLineLen {
			return l
		}
		return string(r[:maxCtxLineLen]) + "…"
	}
	for _, h := range hunks {
		o, n := h.Old, h.New
		pre := 0
		for pre < len(o) && pre < len(n) && o[pre] == n[pre] {
			pre++
		}
		suf := 0
		for suf < len(o)-pre && suf < len(n)-pre && o[len(o)-1-suf] == n[len(n)-1-suf] {
			suf++
		}
		oStart := min(max(0, h.Line-1+pre), len(orig)) // 0-based first changed orig line
		oDel := o[pre : len(o)-suf]
		nAdd := n[pre : len(n)-suf]
		oEnd := min(len(orig), oStart+len(oDel))
		ctxA := max(0, oStart-ctxLines)
		ctxB := min(len(orig), oEnd+ctxLines)
		nStart := ctxA + shift
		oldCount := (oStart - ctxA) + len(oDel) + (ctxB - oEnd)
		newCount := (oStart - ctxA) + len(nAdd) + (ctxB - oEnd)
		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", ctxA+1, oldCount, nStart+1, newCount)
		for _, l := range orig[ctxA:oStart] {
			sb.WriteString(" " + ctxLine(l) + "\n")
		}
		for _, l := range oDel {
			sb.WriteString("-" + l + "\n")
		}
		for _, l := range nAdd {
			sb.WriteString("+" + l + "\n")
		}
		for _, l := range orig[oEnd:ctxB] {
			sb.WriteString(" " + ctxLine(l) + "\n")
		}
		shift += len(nAdd) - len(oDel)
	}
	return sb.String()
}
