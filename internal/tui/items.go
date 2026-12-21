package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

// Item is one numbered collapsible scrollback entry (tool call or thinking
// block); its Body opens in the pager.
type Item struct {
	N          int
	Kind       string // "tool" | "thinking"
	Line, Body string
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
func (s *Items) add(kind, mark, text, body string) Item {
	s.next++
	n := s.next
	it := Item{N: n, Kind: kind, Line: fmt.Sprintf("%s #%d %s", mark, n, Sanitize(text)), Body: Sanitize(body)}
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
	return s.add("thinking", "⋯", desc, text)
}

// AddTool numbers a tool call with its summary row.
func (s *Items) AddTool(call llm.ToolCall, r tools.Result) Item {
	body := r.Detail
	if body == "" {
		body = r.Content
	}
	if r.IsError {
		desc := r.Summary
		if desc == "" {
			desc, _, _ = strings.Cut(r.Content, "\n")
		}
		return s.add("tool", "✗", strings.TrimRight(call.Name+" "+trimToolName(call.Name, desc), " "), body)
	}
	return s.add("tool", "▸", strings.TrimRight(call.Name+" "+trimToolName(call.Name, r.Summary), " "), body)
}

// trimToolName keeps a summary that already names its tool from printing the
// name twice ("read read: ..."): the item line owns the name.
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
