package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

// Item is one numbered collapsible scrollback entry (tool call or thinking
// block); its Body opens in the pager.
type Item struct {
	N          int
	Kind       string // "tool" | "thinking"
	Line, Body string
	// Display is the live codemode record the row and the pager are built
	// from. It is nil for every other item and for a replayed codemode call,
	// whose receipt rides Body instead (the record is never persisted).
	Display *tools.CodemodeDisplay
	// Failed is the outer codemode call's failure status (Result.IsError),
	// carried beside Display because the record observes what the host did,
	// never how the call ended. It is meaningful only with a live record and
	// false on every other item, so no non-codemode rendering reads it.
	Failed bool
}

// Items is the live numbered scrollback list. next is the monotonic counter
// behind Item.N: it survives Reset, so a #N row left in the scrollback can
// never name a live item again (the numbering design: numbers stay unique for
// the whole process).
type Items struct {
	list []Item
	next int
}

// Reset clears the list and keeps the counter: /clear and /resume start a new
// epoch whose first item continues the numbering instead of restarting it.
func (s *Items) Reset() { s.list = nil }

// add numbers the item; mark is "▸", "✗" or "⋯". Text is never used as a
// format string (summaries may contain %).
//
// A codemode record replaces text with the record's row. The number is
// assigned first, because every item line carries the "mark #n " prefix and
// the row's cell fit must subtract exactly that prefix (V4-1). The item is
// appended with the record and returned from the list, so the caller's value
// and the stored item are the same item (V3-4).
func (s *Items) add(kind, mark, text, body string, rec *tools.CodemodeDisplay, failed bool, width int) Item {
	s.next++
	n := s.next
	if rec != nil {
		avail := 0
		if width > 0 {
			avail = max(1, width-ansi.StringWidth(fmt.Sprintf("%s #%d ", mark, n)))
		}
		if row, ok := codemodeRow(rec, avail); ok {
			text = row
		}
	}
	it := Item{N: n, Kind: kind, Line: fmt.Sprintf("%s #%d %s", mark, n, Sanitize(text)), Body: Sanitize(body), Display: rec, Failed: failed}
	s.list = append(s.list, it)
	return s.list[len(s.list)-1]
}

// AddThinking numbers a thinking block; dur is how long it streamed (zero —
// e.g. a block not accumulated from deltas — omits the duration).
func (s *Items) AddThinking(text string, dur time.Duration) Item {
	n := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
	desc := fmt.Sprintf("thinking %d %s", n, plural(n, "line"))
	if d := fmtThinkDuration(dur); d != "" {
		desc += " · " + d
	}
	return s.add("thinking", "⋯", desc, text, nil, false, 0)
}

// AddTool numbers a tool call. A codemode result that carries the display
// record (live, capture on) gets the record's own row; every other call keeps
// the summary row it always had. width is the terminal width the row is fitted
// to (0 = not known yet, never fitted).
//
// A non-nil record is not evidence that the program ran: a call rejected
// before dispatch gets an empty one (Registry.Run attaches the collector on
// every return path). On a failed call an empty record would say "computed
// locally (0 host calls)" over a program that never ran, so that shape falls
// back to the ordinary failed row — Result.Summary carries the class — and
// stores no record, which leaves newPager the ordinary body: the raw envelope
// with status/class/message (v5:100). The empty *successful* record still owns
// its row: a pure program did compute locally.
func (s *Items) AddTool(call llm.ToolCall, r tools.Result, width int) Item {
	body := r.Detail
	if body == "" {
		body = r.Content
	}
	if r.CodemodeDisplay != nil && !(r.IsError && codemodeSawNothing(r.CodemodeDisplay)) {
		mark := "▸"
		if r.IsError {
			mark = "✗"
		}
		// The record owns the row; Result.Summary is model-facing and is never
		// the preview. The pager body is built from the record when it opens,
		// and the outer failure status rides the item beside it.
		return s.add("tool", mark, "", body, r.CodemodeDisplay, r.IsError, width)
	}
	if r.IsError {
		desc := r.Summary
		if desc == "" {
			desc, _, _ = strings.Cut(r.Content, "\n")
		}
		return s.add("tool", "✗", call.Name+" "+trimToolName(call.Name, desc), body, nil, false, 0)
	}
	return s.add("tool", "▸", call.Name+" "+trimToolName(call.Name, r.Summary), body, nil, false, 0)
}

// trimToolName keeps a summary that already names its tool from printing the
// name twice ("codemode codemode: syntax"): the item line owns the name.
func trimToolName(name, desc string) string {
	return strings.TrimPrefix(desc, name+": ")
}

// Get resolves an item by its number, not by its position: the counter Reset
// preserves makes every post-reset N exceed the list's length, and a
// positional lookup would refuse exactly those items (V2-2). It is a linear
// scan over the live list — a live list is one session's scrollback, so the
// cost is a few hundred comparisons at most, paid on a keypress or a command.
func (s *Items) Get(n int) (Item, bool) {
	for _, it := range s.list {
		if it.N == n {
			return it, true
		}
	}
	return Item{}, false
}

// Last reads the list tail directly; Get(len) would only find it by accident.
func (s *Items) Last() (Item, bool) {
	if len(s.list) == 0 {
		return Item{}, false
	}
	return s.list[len(s.list)-1], true
}

// LastOfKind returns the most recent item of the given kind ("tool" or
// "thinking").
func (s *Items) LastOfKind(kind string) (Item, bool) {
	for i := len(s.list) - 1; i >= 0; i-- {
		if s.list[i].Kind == kind {
			return s.list[i], true
		}
	}
	return Item{}, false
}

// plural returns word, with an "s" unless n is exactly one.
func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
