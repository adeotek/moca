package tui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/adeotek/moca/internal/tools"
)

// pagerModel is the alt-screen view of one item's body (ctrl+o / /show n).
// `/` searches the body (case-insensitive), `n`/`N` step through the matches,
// and `[`/`]` move to the neighbouring numbered item.
type pagerModel struct {
	vp    viewport.Model
	n     int // the item's number; 0 = unnumbered (the approval pager)
	title string
	body  string
	// styledContent, when set, is the viewport content while no match
	// highlight is drawn — the /help overlay's helpCmd-colored listing.
	// body stays plain: matchRanges addresses its bytes and the viewport's
	// own highlighter assumes escape-free content (parseMatches walks the
	// ANSI-stripped graphemes while indexing the raw content), so search()
	// swaps the plain body in and clear() swaps the styled listing back.
	styledContent string

	// pendingHint is the header segment shown while an approval waits behind
	// this view: the pager points at `q`, the help overlay at its own chord.
	// Empty uses the pager's default.
	pendingHint string

	typing bool    // the search query is being typed
	query  string  // the query being typed / last applied
	ranges [][]int // byte ranges of the applied query in body, in order
	hits   int     // matches of the applied query
	cur    int     // 0-based index into ranges of the selected match
	// synced reports that the viewport's own selection (hiIdx) still names
	// cur. Any forwarded scroll re-derives it from the offset — and loses it
	// past the last match — so it is cleared there and re-established by
	// selectMatch, which never trusts an offset it did not set.
	synced bool
}

// newPager opens one item's body. A live codemode item resolves its record
// here and now — the body is built only when the pager opens, never at capture
// time — so /show and ctrl+o open the identical body from the identical item.
// Every body is sanitized once before it reaches the viewport (V4-10).
//
// The header carries the item number exactly once: an ordinary item line
// already reads "mark #N text" (items.go), so the prefix is stripped here and
// the number redrawn in the header's own form (V4-9); a codemode title is
// composed with its number by codemodeHeader.
func newPager(it Item, w, h int, accent string) *pagerModel {
	title, body := itemTitle(it), it.Body
	if it.Display != nil {
		title = codemodeHeader(it.N, it.Display, it.Failed)
		body = codemodeBody(it.Display)
		// A call that dispatched operations and then failed carries its
		// reason only in the envelope, so the receipt leads with it.
		if facts := tools.CodemodeFailureFacts(it.Body); facts != "" {
			if body != "" {
				facts += "\n\n" + body
			}
			body = facts
		}
		if ret := tools.CodemodeProgramReturn(it.Body); ret != "" {
			if body != "" {
				body += "\n"
			}
			body += ret
		}
	}
	body = Sanitize(body)
	// Reasoning and tool output are long prose lines: the shared body viewport
	// wraps them instead of cutting them off at the right edge (and carries the
	// match styling both alt-screen views share).
	vp := newBodyView(w, h, accent)
	vp.SetContent(body)
	return &pagerModel{vp: vp, n: it.N, title: title, body: body, pendingHint: pendingMark}
}

// itemTitle is the pager title of an ordinary item: the number once, then the
// line without its "mark #N " prefix. An unnumbered item (the approval pager)
// keeps its line as it is.
func itemTitle(it Item) string {
	if it.N == 0 {
		return it.Line
	}
	return fmt.Sprintf("#%d · %s", it.N, itemText(it.Line, it.N))
}

// itemText strips the leading "mark #n " prefix every numbered item line
// carries. The mark is one rune, so the prefix is the run before the first
// " #n " — anything else would eat text that merely contains the number.
func itemText(line string, n int) string {
	cand := fmt.Sprintf(" #%d ", n)
	i := strings.Index(line, cand)
	if i < 0 || utf8.RuneCountInString(line[:i]) != 1 {
		return line
	}
	return line[i+len(cand):]
}

func (p *pagerModel) resize(w, h int) {
	p.vp.SetWidth(w)
	p.vp.SetHeight(max(3, h-1))
	// A resize re-wraps the body, so both the offset and the selection the
	// viewport derived from it are stale.
	p.synced = false
}

// matchRanges returns the byte ranges of query in body, case-insensitively.
//
// The fold is rune-wise and carries an offset table back to the original
// bytes: unicode.ToLower is the *simple* case mapping, so one rune can change
// byte length (İ U+0130, two bytes, lowers to i, one byte), and a whole-string
// ToLower was rejected whenever the length changed — that fallback then
// searched case-*sensitively*, silently wrong for exactly the text that
// needed folding (F6). Matches never overlap: each search resumes at the end
// of the previous match.
func matchRanges(body, query string) [][]int {
	if query == "" {
		return nil
	}
	hay, offs := foldRunes(body)
	needle, _ := foldRunes(query)
	if needle == "" {
		return nil
	}
	var out [][]int
	for off := 0; ; {
		i := strings.Index(hay[off:], needle)
		if i < 0 {
			break
		}
		start := off + i
		out = append(out, []int{offs[start], offs[start+len(needle)]})
		off = start + len(needle)
	}
	return out
}

// foldRunes lowercases s one rune at a time and returns the folded string plus
// a table mapping every byte of it back to the byte offset of the rune it came
// from in s (the table carries the end sentinel too, so a match's end offset
// maps to the end of the last rune it covers).
func foldRunes(s string) (string, []int) {
	var b strings.Builder
	b.Grow(len(s))
	offs := make([]int, 0, len(s)+1)
	for i, r := range s {
		lr := unicode.ToLower(r)
		n := max(1, utf8.RuneLen(lr))
		for range n {
			offs = append(offs, i)
		}
		b.WriteRune(lr)
	}
	offs = append(offs, len(s))
	return b.String(), offs
}

// paste appends pasted text to the query being typed as one sanitized line: a
// newline would end the field and a control byte would reach the header.
func (p *pagerModel) paste(s string) {
	if !p.typing {
		return
	}
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(s)
	s = strings.TrimSpace(Sanitize(s))
	if s == "" {
		return
	}
	p.query += s
}

// clear drops the applied query and its selection, restoring the styled
// content (when the view has one) the search swapped out.
func (p *pagerModel) clear() {
	p.vp.ClearHighlights()
	p.ranges, p.hits, p.cur, p.synced = nil, 0, 0, false
	if p.styledContent != "" {
		p.vp.SetContent(p.styledContent)
	}
}

// showPlain gives the viewport the escape-free body, the only content the
// match highlighter renders correctly (clear restores the styled one).
func (p *pagerModel) showPlain() {
	if p.styledContent != "" {
		p.vp.SetContent(p.body)
	}
}

// search applies the typed query from the top: YOffset(0) then SetHighlights
// makes match 0 the viewport's selection, and showing it calls EnsureVisible,
// so the first match scrolls into view however far the body was scrolled. cur
// indexes the match list and is the only thing the header counts (V3-5).
//
// The offset SetHighlights leaves behind is not the one to keep: EnsureVisible
// is handed the matched content line, and with SoftWrap on the viewport reads
// that number as a visual row. The scroll is therefore restated through rowOf
// in the viewport's own unit, which is the row the match is actually drawn on.
func (p *pagerModel) search() {
	p.clear()
	p.ranges = matchRanges(p.body, p.query)
	p.hits = len(p.ranges)
	if p.hits == 0 {
		return
	}
	p.showPlain() // the highlighter addresses escape-free content
	p.selectMatch(0)
	p.vp.SetYOffset(p.rowOf(p.lineOf(p.ranges[0][0])))
}

// selectMatch puts the viewport's own selection on match i, so the bold match
// on screen and the header's counter always name the same hit.
//
// Its selection cannot be set directly: the viewport derives it from the
// offset with findNearestMatch — which compares a match's content LINE to the
// offset, a visual ROW once SoftWrap is on — and a forwarded scroll re-derives
// it, to -1 past the last match. So the index is never assumed: it is
// re-anchored at offset 0 whenever it is stale or stepping back is shorter
// (there the rule is unambiguous, match 0), and the walk from the anchor is
// deterministic. Stepping from a live selection costs one call; a re-anchor
// costs at most the shorter half of the match list.
func (p *pagerModel) selectMatch(i int) {
	if p.hits == 0 || i < 0 || i >= p.hits {
		return
	}
	forward := (i - p.cur + p.hits) % p.hits
	backward := (p.cur - i + p.hits) % p.hits
	if !p.synced || backward < forward {
		p.vp.SetYOffset(0)
		p.vp.SetHighlights(p.ranges) // at offset 0 the rule picks match 0
		p.cur = 0
		forward, backward = i, p.hits-i
	}
	if forward <= backward {
		for k := 0; k < forward; k++ {
			p.vp.HighlightNext()
		}
	} else {
		for k := 0; k < backward; k++ {
			p.vp.HighlightPrevious() // from 0 the first step wraps to the last
		}
	}
	p.cur, p.synced = i, true
}

// lineOf is the content line a byte offset falls on.
func (p *pagerModel) lineOf(off int) int { return strings.Count(p.body[:off], "\n") }

// rowOf is the visual row a content line starts on: every preceding line's
// wrapped height, the same max(1, ceil(cells/width)) the viewport's own
// calculateLine sums. YOffset counts rows once SoftWrap is on, so a scroll
// computed from a line number has to cross back through here.
func (p *pagerModel) rowOf(line int) int {
	w := p.vp.Width()
	if line <= 0 || w <= 0 {
		return 0
	}
	rows := 0
	for i, l := range strings.Split(p.body, "\n") {
		if i >= line {
			break
		}
		rows += max(1, (lipgloss.Width(l)+w-1)/w)
	}
	return rows
}

// reveal keeps the selected match on screen in the viewport's own units: a
// window that already showed it does not move, and one that did not scrolls
// the match to the top (SetYOffset clamps it near the end of the body).
func (p *pagerModel) reveal(before int) {
	target := p.rowOf(p.lineOf(p.ranges[p.cur][0]))
	if target < before || target >= before+p.vp.Height() {
		p.vp.SetYOffset(target)
		return
	}
	p.vp.SetYOffset(before)
}

// update returns false when the pager should close.
func (p *pagerModel) update(msg tea.Msg) (bool, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if k.String() == "ctrl+c" {
			// ctrl+c closes the pager like q/esc — in the query field too. It
			// must never reach the composer behind the alt screen, where it
			// would clear or quit a draft the user cannot see (F6).
			return false, nil
		}
		if p.typing {
			switch k.String() {
			case "esc":
				p.typing, p.query = false, ""
				p.clear()
			case "enter":
				p.typing = false
				p.search()
			case "backspace":
				if r := []rune(p.query); len(r) > 0 {
					p.query = string(r[:len(r)-1])
				}
			default:
				if k.Text != "" {
					p.query += k.Text
				}
			}
			return true, nil
		}
		switch k.String() {
		case "q", "esc":
			return false, nil
		case "/":
			p.typing, p.query = true, ""
			return true, nil
		case "n":
			if p.hits > 0 {
				// The step is computed from the counter, never from the
				// viewport's own index: a scroll since the last step moved
				// that index, so selectMatch re-establishes it first and the
				// window is then put back in row units (reveal).
				before := p.vp.YOffset()
				p.selectMatch((p.cur + 1) % p.hits)
				p.reveal(before)
			}
			return true, nil
		case "N":
			if p.hits > 0 {
				before := p.vp.YOffset()
				p.selectMatch((p.cur - 1 + p.hits) % p.hits)
				p.reveal(before)
			}
			return true, nil
		case "g":
			// g is the top of the body, and the top is where the viewport's
			// own selection rule is unambiguous: at YOffset 0 the first match
			// is the selection. selectMatch re-anchors there and the offset is
			// restated last, because the walk's EnsureVisible scrolls by
			// content line.
			if p.hits > 0 {
				p.selectMatch(0)
			}
			p.vp.SetYOffset(0)
			return true, nil
		case "G":
			// G is the end of the body and the end of the matches: the last
			// match is selected, and the bottom offset is put back afterwards
			// — GotoBottom re-derives the viewport's index (to none, since
			// every match sits above it), so the selection is re-established
			// from the anchor first. The counter therefore reads N/N, never
			// 0/N with the last match in view, and the next n steps to the
			// first.
			p.vp.GotoBottom()
			if p.hits > 0 {
				bottom := p.vp.YOffset()
				p.synced = false
				p.selectMatch(p.hits - 1)
				p.vp.SetYOffset(bottom)
			}
			return true, nil
		}
	}
	var cmd tea.Cmd
	p.vp, cmd = p.vp.Update(msg)
	// A forwarded scroll re-derives the viewport's selection from the offset
	// (and drops it past the last match), so the pager's index is no longer
	// known to name it.
	p.synced = false
	return true, cmd
}

// minPagerTitle is the title budget the state suffix may never eat into: below
// it the header gives up suffix segments, never the item it names.
const minPagerTitle = 8

// pendingMark is the header's richest state: an approval is waiting behind the
// pager and only a close can answer it.
const pendingMark = "⚠ approval pending — q to answer"

// searchState is the dim search segment: the query being typed, the applied
// query's match counter, or the idle scroll position and the way in. cur is the
// pager's own index into the match list and the only number rendered as n/N
// (V3-5); it always names a match once the query has hits, so the counter can
// never read 0/N over a body that shows one.
func (p *pagerModel) searchState() string {
	switch {
	case p.typing:
		return "/" + Sanitize(p.query) + "▏ enter · esc cancel"
	case p.query != "" && p.hits == 0:
		return "/" + Sanitize(p.query) + ": no match"
	case p.query != "":
		return fmt.Sprintf("/%s %d/%d · n/N", Sanitize(p.query), p.cur+1, p.hits)
	default:
		return fmt.Sprintf("%d%% · / search", int(p.vp.ScrollPercent()*100))
	}
}

// suffix builds the header's dim state text right of the title. Segments are
// considered richest first — a pending approval, then the close hint, then the
// search state, then the item-navigation hint — and a segment that would eat
// into the title's minimum budget ends the build, so the header is exactly one
// row at every width (F6). The pending mark is the one segment truncated
// rather than dropped: it says why the screen is not answering.
//
// The item-navigation hint exists only where there are items to walk: the
// unnumbered help overlay and the approval pager show none. Its spelling comes
// from the catalog's own constants (keybindings.go), so the header and the key
// list name the same keys.
func (p *pagerModel) suffix(pending bool, width int) string {
	budget := width - minPagerTitle
	segs := make([]string, 0, 4)
	if pending {
		hint := p.pendingHint
		if hint == "" {
			hint = pendingMark
		}
		segs = append(segs, hint)
	}
	segs = append(segs, "q close", p.searchState())
	if p.n != 0 {
		segs = append(segs, keyItemPrev+"/"+keyItemNext+" prev/next")
	}
	var kept []string
	used := 2 // the two spaces between the title and the suffix
	for _, s := range segs {
		w := lipgloss.Width(s)
		if len(kept) > 0 {
			w += 3 // " · "
		}
		if used+w > budget {
			if len(kept) == 0 && pending && budget > 4 {
				kept = append(kept, truncEllipsis(s, budget-2))
			}
			break
		}
		kept = append(kept, s)
		used += w
	}
	if len(kept) == 0 {
		return ""
	}
	return "  " + strings.Join(kept, " · ")
}

// view is the title row — the item number once, its line, and the state on its
// right — then the body. Both parts are fitted to the pager's width so the
// header never wraps and the body keeps its height; pending marks an approval
// waiting behind the pager.
func (p *pagerModel) view(pending bool) string {
	width := p.vp.Width()
	suffix := p.suffix(pending, width)
	title := truncEllipsis(p.title, max(1, width-lipgloss.Width(suffix)))
	return title + dim.Render(suffix) + "\n" + p.vp.View()
}
