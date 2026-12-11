package tui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// pagerModel is the alt-screen view of one item's body (ctrl+o / /show n).
// `/` searches the body (case-insensitive), `n`/`N` step through the matches,
// and `[`/`]` move to the neighbouring numbered item.
type pagerModel struct {
	vp    viewport.Model
	n     int // the item's number; 0 = unnumbered (the approval pager)
	title string
	body  string

	// pendingHint is the header segment shown while an approval waits behind
	// this view: the pager points at `q`, the help overlay at its own chord.
	// Empty uses the pager's default.
	pendingHint string

	typing bool    // the search query is being typed
	query  string  // the query being typed / last applied
	ranges [][]int // byte ranges of the applied query in body, in order
	hits   int     // matches of the applied query
	cur    int     // 0-based index into ranges of the selected match (-1 = none)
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
		if facts := codemodeFailureFacts(it.Body); facts != "" {
			if body != "" {
				facts += "\n\n" + body
			}
			body = facts
		}
		if ret := codemodeProgramReturn(it.Body); ret != "" {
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

// clear drops the applied query and its selection.
func (p *pagerModel) clear() {
	p.vp.ClearHighlights()
	p.ranges, p.hits, p.cur = nil, 0, 0
}

// search applies the typed query from the top: YOffset(0) then SetHighlights
// makes match 0 the viewport's selection, and showing it calls EnsureVisible,
// so the first match scrolls into view however far the body was scrolled. cur
// indexes the match list and is the only thing the header counts (V3-5).
func (p *pagerModel) search() {
	p.clear()
	p.ranges = matchRanges(p.body, p.query)
	p.hits = len(p.ranges)
	if p.hits == 0 {
		return
	}
	p.vp.SetYOffset(0)
	p.vp.SetHighlights(p.ranges)
}

// lineOf is the content line a byte offset falls on.
func (p *pagerModel) lineOf(off int) int { return strings.Count(p.body[:off], "\n") }

// matchAt is the viewport's own selection rule (findNearestMatch): the first
// match starting at or below the offset, or -1 when the offset is past every
// match. g/G move the offset, so the counter is recomputed with this (V4-7);
// n/N move the selection without scrolling, so they step cur in the same
// statement instead (V3-5).
func (p *pagerModel) matchAt(offset int) int {
	for i, r := range p.ranges {
		if p.lineOf(r[0]) >= offset {
			return i
		}
	}
	return -1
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
				// The viewport moves its selection without scrolling a match
				// that is already on screen, so the counter steps beside it.
				p.vp.HighlightNext()
				p.cur = (p.cur + 1) % p.hits
			}
			return true, nil
		case "N":
			if p.hits > 0 {
				p.vp.HighlightPrevious()
				p.cur = (p.cur - 1 + p.hits) % p.hits
			}
			return true, nil
		case "g":
			p.vp.GotoTop()
			if p.hits > 0 {
				// GotoTop early-returns when the viewport is already at the
				// top, leaving its selection on the old match. Re-derive it
				// at the new offset (SetHighlights runs the viewport's
				// findNearestMatch); it may follow a match below the fold,
				// so the offset goes back to the top — g still means the top
				// of the body, and the counter and the bold selection agree
				// with the next n/N (V4-7, V3-5).
				p.vp.SetHighlights(p.ranges)
				p.vp.SetYOffset(0)
			}
			p.cur = p.matchAt(p.vp.YOffset())
			return true, nil
		case "G":
			p.vp.GotoBottom()
			p.cur = p.matchAt(p.vp.YOffset())
			return true, nil
		}
	}
	var cmd tea.Cmd
	p.vp, cmd = p.vp.Update(msg)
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
// (V3-5); -1 means the offset is past every match, so the count reads 0/N.
func (p *pagerModel) searchState() string {
	switch {
	case p.typing:
		return "/" + Sanitize(p.query) + "▏ enter · esc cancel"
	case p.query != "" && p.hits == 0:
		return "/" + Sanitize(p.query) + ": no match"
	case p.query != "":
		return fmt.Sprintf("/%s %d/%d · n/N", Sanitize(p.query), max(0, p.cur+1), p.hits)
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
