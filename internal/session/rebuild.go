package session

import (
	"unicode/utf8"

	"github.com/adeotek/moca/internal/llm"
)

// LatestCompaction returns the newest compaction entry and its index, or
// (nil, -1). Request rebuilds and further compactions start from its
// FirstKeptEntryID.
func LatestCompaction(entries []Entry) (*Compaction, int) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Type == TypeCompaction {
			return entries[i].Compaction, i
		}
	}
	return nil, -1
}

// ElidedStub replaces a superseded tool result's content in requests.
const ElidedStub = "[superseded: this call ran again later (or the file was rewritten) — the newer result is below]"

// ElidedIDs collects the tool_result ids named by every elision entry.
func ElidedIDs(entries []Entry) map[string]bool {
	ids := map[string]bool{}
	for _, e := range entries {
		if e.Type == TypeElision && e.Elision != nil {
			for _, id := range e.Elision.IDs {
				ids[id] = true
			}
		}
	}
	return ids
}

// ElidedStubs collects the per-ID replacement text recorded by elision
// entries; IDs without an entry use ElidedStub.
func ElidedStubs(entries []Entry) map[string]string {
	stubs := map[string]string{}
	for _, e := range entries {
		if e.Type == TypeElision && e.Elision != nil {
			for id, stub := range e.Elision.Stubs {
				stubs[id] = stub
			}
		}
	}
	return stubs
}

// SummaryPrefix opens the user message that carries a compaction summary;
// front ends recognize it when replaying history.
const SummaryPrefix = "[Summary of earlier conversation]"

// StripThinkingBefore returns the transcript index bounding persisted
// mid-history thinking strips: assistant entries strictly before it drop
// their thinking blocks in the request view. It resolves every
// StripThinkingBeforeID marker and takes the monotonic maximum, so an
// unresolvable or older ID never shadows an earlier valid boundary (L-6);
// StripThinkingUpToSelf anchors at the marker entry itself. -1 when no marker
// applies.
func StripThinkingBefore(entries []Entry) int {
	idxOf := make(map[string]int, len(entries))
	for i, e := range entries {
		if e.ID != "" {
			if _, seen := idxOf[e.ID]; !seen {
				idxOf[e.ID] = i
			}
		}
	}
	stripBeforeIdx := -1
	for i, e := range entries {
		if e.Type != TypeElision || e.Elision == nil {
			continue
		}
		if id := e.Elision.StripThinkingBeforeID; id != "" {
			if at, ok := idxOf[id]; ok && at > stripBeforeIdx {
				stripBeforeIdx = at
			}
		}
		if e.Elision.StripThinkingUpToSelf && i > stripBeforeIdx {
			stripBeforeIdx = i
		}
	}
	return stripBeforeIdx
}

// StrippedThinkingIDs returns the assistant entry ids whose stored thinking
// blocks the request view hides: the persisted StripThinkingBefore boundary,
// plus — when the route does not keep the kept tail's thinking — the
// compaction's implicit strip of every assistant before the compaction
// boundary except the preserved open tool turn (mirroring messages()).
// Elision accounting uses it so hidden thinking is not priced as wire bytes.
func StrippedThinkingIDs(entries []Entry, keepTailThinking bool) map[string]bool {
	start, compactionIdx := 0, -1
	if c, idx := LatestCompaction(entries); c != nil {
		compactionIdx = idx
		found := false
		if c.FirstKeptEntryID == "" {
			start, found = idx+1, true
		} else {
			for i, e := range entries {
				if e.ID == c.FirstKeptEntryID {
					start, found = i, true
					break
				}
			}
		}
		if !found {
			start = idx
		}
	}
	keepIdx := -1
	if !keepTailThinking && compactionIdx >= 0 {
		keepIdx = openToolTurn(entries, start, compactionIdx)
	}
	boundary := StripThinkingBefore(entries)
	ids := map[string]bool{}
	for i, e := range entries {
		if e.Type != TypeMessage || e.Message == nil || e.Message.Role != llm.RoleAssistant || e.ID == "" {
			continue
		}
		if (!keepTailThinking && compactionIdx >= 0 && i >= start && i < compactionIdx && i != keepIdx) ||
			(boundary >= 0 && i < boundary) {
			ids[e.ID] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return ids
}

// Trims collects request-only trim windows by entry id; the latest record
// wins. The audit renderer ignores them.
func Trims(entries []Entry) map[string]Trim {
	trims := map[string]Trim{}
	for _, e := range entries {
		if e.Type != TypeTrim || e.Trim == nil {
			continue
		}
		for _, id := range e.Trim.IDs {
			trims[id] = *e.Trim
		}
	}
	return trims
}

// ApplyTrim replaces s with the head and tail named by t plus its notice.
// Byte cuts are snapped to rune boundaries. The transcript keeps the original.
func ApplyTrim(s string, t Trim) string {
	headBytes := max(0, t.HeadBytes)
	tailBytes := max(0, t.TailBytes)
	if headBytes >= len(s) || tailBytes >= len(s) || len(s)-headBytes <= tailBytes {
		return s
	}
	head := trimPrefix(s, headBytes)
	tail := trimSuffix(s, tailBytes)
	notice := t.Notice
	if notice == "" {
		notice = "[trimmed to fit the context]"
	}
	return head + "\n" + notice + "\n" + tail
}

func trimPrefix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func trimSuffix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(s) {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// Messages rebuilds the audit view: the latest compaction summary (if any),
// then entries from its firstKeptEntryId onward (§8). Trim records are shown
// as annotations by front ends but do not shorten this view.
func Messages(entries []Entry) []llm.Message { return messages(entries, nil, false, false) }

// MessagesWith rebuilds request messages with the two render-time hooks the
// agent needs:
//
//   - extra: run for every user message entry; the blocks it returns are
//     appended immediately after that entry's own blocks (before any later
//     entry merges in). The plan envelope rides this hook per entry — the flag
//     lives on the entry, so an earlier message renders identically in every
//     later request and a /plan toggle never rewrites history (§14). Per-entry
//     placement is deliberate: one envelope anchored at the end of the merged
//     message would move as soon as a second flagged entry merged in.
//   - keepTailThinking: the route must get the kept tail's thinking back, so
//     the tail — assistant entries positioned before the latest compaction —
//     replays verbatim, thinking blocks included. Two callers answer yes: a
//     preserved-thinking route, which binds the history to the exact prefix it
//     produced, and a route that requires its reasoning echoed (provider.Model
//     .KeepsTailThinking). Everywhere else the kept tail's thinking is
//     stripped: the summary already stands in for that stretch, and replaying
//     its thinking buys no reasoning. The one exception is the tail's last
//     assistant turn when it made tool calls (openToolTurn). Post-compaction
//     turns keep theirs either way (the strip is scoped to entries before the
//     compaction boundary).
func MessagesWith(entries []Entry, extra func(Entry) []llm.ContentBlock, keepTailThinking bool) []llm.Message {
	return messages(entries, extra, keepTailThinking, false)
}

// MessagesRequest rebuilds the model-facing request view: the audit view with
// persisted trim windows applied. Only the agent request builder uses it.
func MessagesRequest(entries []Entry, extra func(Entry) []llm.ContentBlock, keepTailThinking bool) []llm.Message {
	return messages(entries, extra, keepTailThinking, true)
}

func messages(entries []Entry, extra func(Entry) []llm.ContentBlock, keepTailThinking, request bool) []llm.Message {
	var out []llm.Message
	start, compactionIdx := 0, -1
	var trims map[string]Trim
	if request {
		trims = Trims(entries)
	}
	if c, idx := LatestCompaction(entries); c != nil {
		compactionIdx = idx
		found := false
		if c.FirstKeptEntryID == "" {
			// An --all compaction keeps nothing: the window starts after the
			// compaction entry itself (§14.2).
			start, found = idx+1, true
		} else {
			for i, e := range entries {
				if e.ID == c.FirstKeptEntryID {
					start, found = i, true
					break
				}
			}
		}
		if !found {
			// The kept boundary is gone (trimmed file?): keep from the
			// compaction entry itself rather than replaying summarized
			// history as if the summary did not exist.
			start = idx
		}
		appendUser(&out, llm.ContentBlock{Type: llm.BlockText, Text: SummaryPrefix + "\n" + c.Summary})
	}
	stripThinking := !keepTailThinking && compactionIdx >= 0
	keepIdx := -1
	if stripThinking {
		keepIdx = openToolTurn(entries, start, compactionIdx)
	}
	// A persisted StripThinkingBeforeID boundary (cold-cache fold, mid-loop
	// strip or compaction on a ReplayReasoning route) strips thinking from
	// completed turns strictly before it; the request view only, so the audit
	// view keeps the full history.
	stripBeforeIdx := -1
	if request {
		stripBeforeIdx = StripThinkingBefore(entries)
	}
	assistantIdx := map[string]int{}
	elided := ElidedIDs(entries)
	stubs := ElidedStubs(entries)
	for i := start; i < len(entries); i++ {
		e := entries[i]
		switch e.Type {
		case TypeMessage:
			if e.Message == nil { // T-6: a payload-less entry is skipped, not a panic
				continue
			}
			if e.Message.Role == llm.RoleAssistant {
				content := e.Message.Content
				if (stripThinking && i < compactionIdx && i != keepIdx) || (stripBeforeIdx >= 0 && i < stripBeforeIdx) {
					content = withoutThinking(content)
				}
				out = append(out, llm.Message{Role: llm.RoleAssistant, Content: append([]llm.ContentBlock{}, content...)})
				assistantIdx[e.ID] = len(out) - 1
				continue
			}
			content := e.Message.Content
			if request {
				if t, ok := trims[e.ID]; ok {
					content = trimBlocks(content, t)
				}
			}
			if extra != nil {
				if ex := extra(e); len(ex) > 0 {
					content = append(append([]llm.ContentBlock{}, content...), ex...)
				}
			}
			appendUser(&out, content...)
		case TypeToolUse:
			if e.ToolUse == nil {
				continue
			}
			if i, ok := assistantIdx[e.ToolUse.MessageID]; ok {
				call := e.ToolUse.Call
				out[i].Content = append(out[i].Content, llm.ContentBlock{Type: llm.BlockToolUse, ToolCall: &call})
			}
		case TypeToolResult:
			if e.ToolResult == nil {
				continue
			}
			r := *e.ToolResult
			if stub, ok := stubs[e.ID]; ok {
				r.Content = stub
				r.Images = nil
			} else if elided[e.ID] {
				r.Content = ElidedStub
				r.Images = nil
			} else if t, ok := trims[e.ID]; ok {
				r.Content = ApplyTrim(r.Content, t)
			}
			appendUser(&out, llm.ContentBlock{Type: llm.BlockToolResult, ToolResult: &r})
		}
	}
	return out
}

// openToolTurn returns the index of the last assistant message before the
// compaction boundary when it made tool calls, else -1. A compaction that runs
// mid-run (after a tool batch, or on overflow) leaves that message as the one
// the next request's tool results answer, and a thinking-enabled anthropic
// route rejects a final assistant message that does not start with its
// thinking block — so it keeps its thinking. The index is fixed once the
// compaction exists, so every later request renders it identically.
func openToolTurn(entries []Entry, start, compactionIdx int) int {
	for j := compactionIdx - 1; j >= start; j-- {
		e := entries[j]
		if e.Type != TypeMessage || e.Message == nil || e.Message.Role != llm.RoleAssistant {
			continue
		}
		for k := j + 1; k < compactionIdx; k++ {
			if entries[k].Type == TypeToolUse && entries[k].ToolUse != nil && entries[k].ToolUse.MessageID == e.ID {
				return j
			}
		}
		return -1
	}
	return -1
}

// withoutThinking copies the blocks minus thinking: the kept tail's reasoning
// is already replaced by the compaction summary.
func withoutThinking(blocks []llm.ContentBlock) []llm.ContentBlock {
	out := make([]llm.ContentBlock, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == llm.BlockThinking {
			continue
		}
		out = append(out, b)
	}
	return out
}

func appendUser(out *[]llm.Message, blocks ...llm.ContentBlock) {
	if n := len(*out); n > 0 && (*out)[n-1].Role == llm.RoleUser {
		(*out)[n-1].Content = append((*out)[n-1].Content, blocks...)
		return
	}
	*out = append(*out, llm.Message{Role: llm.RoleUser, Content: append([]llm.ContentBlock{}, blocks...)})
}

func trimBlocks(blocks []llm.ContentBlock, t Trim) []llm.ContentBlock {
	out := make([]llm.ContentBlock, 0, len(blocks))
	for _, c := range blocks {
		if c.Type == llm.BlockText {
			c.Text = ApplyTrim(c.Text, t)
		}
		out = append(out, c)
	}
	return out
}

// Repair returns synthetic error results for every tool_use without a
// tool_result, in call order. The caller appends them before the next
// request (abort: AbortedByUser; resume after crash: Interrupted).
func Repair(entries []Entry, reason string) []Entry {
	answered := map[string]bool{}
	for _, e := range entries {
		if e.Type == TypeToolResult {
			if e.ToolResult == nil {
				continue
			}
			answered[e.ToolResult.CallID] = true
		}
	}
	var fix []Entry
	for _, e := range entries {
		if e.Type == TypeToolUse && e.ToolUse != nil && !answered[e.ToolUse.Call.ID] {
			fix = append(fix, Entry{Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: e.ToolUse.Call.ID, Content: reason, IsError: true}})
		}
	}
	return fix
}

// RepairPair is one unanswered tool_use and the synthetic result that answers
// that exact occurrence.
type RepairPair struct {
	Use    Entry
	Result Entry
}

// pairUses matches tool_result entries to tool_use entries by occurrence: a
// result answers the earliest still-unanswered use with its provider call id.
// A bare membership set is not enough — a provider may reuse a call id on two
// turns, and then the second use is a different occurrence that still owes a
// result. Returns every tool_use index and which ones are answered.
func pairUses(entries []Entry) (uses []int, answered map[int]bool) {
	queue := map[string][]int{}
	answered = map[int]bool{}
	for i, e := range entries {
		switch {
		case e.Type == TypeToolUse && e.ToolUse != nil:
			queue[e.ToolUse.Call.ID] = append(queue[e.ToolUse.Call.ID], i)
			uses = append(uses, i)
		case e.Type == TypeToolResult && e.ToolResult != nil && e.ToolResult.CallID != "":
			q := queue[e.ToolResult.CallID]
			if len(q) == 0 {
				continue // a result with no use of its own answers nothing
			}
			answered[q[0]] = true
			queue[e.ToolResult.CallID] = q[1:]
		}
	}
	return uses, answered
}

// Unanswered returns the tool_use entries no result answers, in transcript
// order, pairing by occurrence.
func Unanswered(entries []Entry) []Entry {
	uses, answered := pairUses(entries)
	out := make([]Entry, 0, len(uses))
	for _, i := range uses {
		if !answered[i] {
			out = append(out, entries[i])
		}
	}
	return out
}

// AnsweredUses returns the entry ids of tool_use occurrences a tool_result
// answers. On-mode journal reconciliation uses it to let an existing committed
// result win once, instead of appending a second receipt for the same use.
func AnsweredUses(entries []Entry) map[string]bool {
	uses, answered := pairUses(entries)
	out := map[string]bool{}
	for _, i := range uses {
		if answered[i] {
			out[entries[i].ID] = true
		}
	}
	return out
}

// RepairPairs emits one synthetic result per genuinely unanswered occurrence,
// paired with the use it answers so the caller reports the right call even
// when provider call ids repeat across turns.
func RepairPairs(entries []Entry, reason string) []RepairPair {
	var out []RepairPair
	for _, u := range Unanswered(entries) {
		out = append(out, RepairPair{Use: u, Result: Entry{Type: TypeToolResult,
			ToolResult: &llm.ToolResult{CallID: u.ToolUse.Call.ID, Content: reason, IsError: true}}})
	}
	return out
}

// ToolUseOrdinal is the position of the tool_use entry with id among the
// transcript's tool_use entries (0-based), -1 when it is not there. It is the
// ordinal a journal record carries beside the entry id.
func ToolUseOrdinal(entries []Entry, id string) int {
	n := 0
	for _, e := range entries {
		if e.Type != TypeToolUse || e.ToolUse == nil {
			continue
		}
		if e.ID == id {
			return n
		}
		n++
	}
	return -1
}

// EntryByID returns the entry with the given id.
func EntryByID(entries []Entry, id string) (Entry, bool) {
	for _, e := range entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}
