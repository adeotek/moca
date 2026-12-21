package tools

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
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

// indentTabCols is the column width of a tab for the fuzzy re-indent
// conversion: only used to translate a relative indent delta from one style
// to the other (spaces in old_string vs tabs in the file, or vice versa).
const indentTabCols = 4

// indentCols measures an indent string's width in columns (tab = 4).
func indentCols(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '	' {
			n += indentTabCols
		} else {
			n++
		}
	}
	return n
}

// indentShift applies a column delta relative to base in the file's own
// style: tabs (one level = indentTabCols columns, remainder as spaces) when
// the file indents with tabs, spaces otherwise. A negative delta trims
// columns off the base indent.
func indentShift(base string, delta int, tabs bool) string {
	if delta < 0 {
		return trimIndentCols(base, -delta)
	}
	if delta == 0 {
		return base
	}
	if !tabs {
		return base + strings.Repeat(" ", delta)
	}
	var sb strings.Builder
	sb.WriteString(base)
	for delta >= indentTabCols {
		sb.WriteByte('	')
		delta -= indentTabCols
	}
	sb.WriteString(strings.Repeat(" ", delta))
	return sb.String()
}

// trimIndentCols removes up to cols columns of trailing indent from s.
func trimIndentCols(s string, cols int) string {
	i := len(s)
	for i > 0 && cols > 0 {
		if s[i-1] == '	' {
			cols -= indentTabCols
		} else {
			cols--
		}
		i--
	}
	return s[:i]
}

// nearestLineHint suggests the closest matching line when old_string misses:
// the first non-trivial line (>= 8 non-space chars) of old_string is matched
// (trimmed) against the file's lines; one to three hits yield the line
// numbers and a targeted re-read offset, so the model fetches a small window
// instead of re-reading the whole file.
func nearestLineHint(fileLines, oldLines []string) string {
	var probe string
	for _, ol := range oldLines {
		if t := strings.TrimSpace(ol); len(t) >= 8 {
			probe = t
			break
		}
	}
	if probe == "" {
		return ""
	}
	var hits []int
	for i, fl := range fileLines {
		if strings.TrimSpace(fl) == probe {
			hits = append(hits, i+1)
			if len(hits) > 3 {
				return ""
			}
		}
	}
	if len(hits) == 0 {
		return ""
	}
	ls := make([]string, len(hits))
	for i, h := range hits {
		ls[i] = fmt.Sprint(h)
	}
	return fmt.Sprintf(" (closest line match near line(s) %s — re-read with offset=%d)", strings.Join(ls, ", "), max(1, hits[0]-3))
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
	// indentation delta between old_string's first non-blank line and the file line it matched
	var oldInd, fileInd string
	for j, ol := range oldLines {
		if strings.TrimSpace(ol) != "" {
			oldInd, fileInd = indentOf(ol), indentOf(fileLines[at+j])
			break
		}
	}
	// The file's own indent style decides the re-indentation unit: a
	// tab-indented file must get tabs back even when old_string used spaces
	// (the old prefix match could emit "	    " and corrupt the indentation).
	fileTabs := false
	for _, fl := range fileLines {
		if strings.HasPrefix(fl, "	") {
			fileTabs = true
			break
		}
	}
	oldCols := indentCols(oldInd)
	var repl []string
	for _, nl := range splitLines(newS) {
		if strings.TrimSpace(nl) == "" {
			repl = append(repl, "")
			continue
		}
		delta := indentCols(indentOf(nl)) - oldCols
		repl = append(repl, indentShift(fileInd, delta, fileTabs)+strings.TrimLeft(nl, " 	"))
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
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", path, path)
	shift := 0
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
		ctxA := max(0, oStart-2)
		ctxB := min(len(orig), oEnd+2)
		nStart := ctxA + shift
		oldCount := (oStart - ctxA) + len(oDel) + (ctxB - oEnd)
		newCount := (oStart - ctxA) + len(nAdd) + (ctxB - oEnd)
		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", ctxA+1, oldCount, nStart+1, newCount)
		for _, l := range orig[ctxA:oStart] {
			sb.WriteString(" " + l + "\n")
		}
		for _, l := range oDel {
			sb.WriteString("-" + l + "\n")
		}
		for _, l := range nAdd {
			sb.WriteString("+" + l + "\n")
		}
		for _, l := range orig[oEnd:ctxB] {
			sb.WriteString(" " + l + "\n")
		}
		shift += len(nAdd) - len(oDel)
	}
	return sb.String()
}
