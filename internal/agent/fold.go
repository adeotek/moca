package agent

import (
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// ErrFoldHistoryBound is returned by FoldCompletedTurns on a HistoryBound
// route: in-place rewriting behind adaptive-thinking blocks breaks prefix
// binding, so only a compaction boundary may rewrite history there (§14.2).
var ErrFoldHistoryBound = errors.New("adaptive-thinking routes require /compact — history cannot be folded in place")

// Turn Folding (§14.2): a completed user turn's intermediate tool results are
// dead weight once the turn is over — the user prompt and the final assistant
// reply stay verbatim, the tool scaffolding collapses to spill-pointer stubs.
// Folded results persist as one session.TypeElision entry, so resume rebuilds
// byte-identical requests.

// foldTurn is one user turn in the live window: entries [start, end).
type foldTurn struct {
	start, end int
	complete   bool
}

// liveWindowStart is the transcript index where the live window starts: at
// the latest compaction's kept boundary, after the compaction entry when the
// boundary is empty (an --all compaction), or at the compaction entry itself
// when the recorded boundary is gone.
func liveWindowStart(entries []session.Entry) int {
	c, idx := session.LatestCompaction(entries)
	if c == nil {
		return 0
	}
	if c.FirstKeptEntryID == "" {
		return idx + 1
	}
	for i, e := range entries {
		if e.ID == c.FirstKeptEntryID {
			return i
		}
	}
	return idx
}

// foldTurnsOf splits the live window into user turns and marks which are
// completed. Any turn before a later user message is completed (a newer prompt
// exists); the final turn is completed only once an assistant message with no
// open tool call after it ends the turn — a run in progress keeps its turn
// active and foldable never.
func foldTurnsOf(entries []session.Entry, start int) []foldTurn {
	var turns []foldTurn
	cur := -1
	for i := start; i < len(entries); i++ {
		e := entries[i]
		if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == llm.RoleUser {
			if cur >= 0 {
				turns = append(turns, foldTurn{start: cur, end: i})
			}
			cur = i
		}
	}
	if cur >= 0 {
		turns = append(turns, foldTurn{start: cur, end: len(entries)})
	}
	for i := range turns {
		last := i == len(turns)-1
		turns[i].complete = turnComplete(entries, turns[i].start, turns[i].end, last)
	}
	return turns
}

func turnComplete(entries []session.Entry, start, end int, last bool) bool {
	lastAssistant := -1
	for i := start; i < end; i++ {
		e := entries[i]
		if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == llm.RoleAssistant {
			lastAssistant = i
		}
	}
	if lastAssistant < 0 {
		return false
	}
	if !last {
		return true // a later user message starts the next turn
	}
	for i := lastAssistant + 1; i < end; i++ {
		if entries[i].Type == session.TypeToolUse {
			return false // a tool call is still open: the turn is in progress
		}
	}
	return true
}

// FoldCompletedTurns is the manual /fold path: fold every completed turn's
// intermediate tool results except the newest keepLastN completed turns
// (default 0). It returns the number of results folded and the estimated
// tokens saved; ErrFoldHistoryBound refuses on an adaptive-thinking route.
func (a *Agent) FoldCompletedTurns(minSavings int, keepLastN ...int) (int, int, error) {
	keep := 0
	if len(keepLastN) > 0 {
		keep = keepLastN[0]
	}
	return a.foldTurns(minSavings, keep, true, true)
}

// autoFold folds completed turns at an automatic boundary (cold cache, /goal
// round boundary): a no-op on HistoryBound routes and under the manual-only
// full profile (§14.2).
func (a *Agent) autoFold(minSavings int) (int, int) {
	if a.model.HistoryBound() || a.Policy().FoldOldTurnsMode == compact.FoldManual {
		return 0, 0
	}
	n, saved, err := a.foldTurns(minSavings, 0, false, true)
	if err != nil {
		return 0, 0
	}
	return n, saved
}

// foldTurns is the engine: manual=false keeps the newest edit diff per path
// (the latest mutation diff is live context, not scaffolding). stripBoundary
// gates the ReplayReasoning thinking-strip marker: only a cold-cache fold,
// compaction, manual /fold, goal round boundary or SoftTarget escalation may
// rewrite thinking — a warm compact-profile Turn N-2 fold keeps the cache
// append-only and never strips reasoning while the cache is warm.
func (a *Agent) foldTurns(minSavings, keepLastN int, manual, stripBoundary bool) (int, int, error) {
	if a.model.HistoryBound() {
		return 0, 0, ErrFoldHistoryBound
	}
	if a.opts.Env == nil {
		return 0, 0, nil
	}
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	a.mu.Unlock()
	start := liveWindowStart(entries)
	if start >= len(entries) {
		return 0, 0, nil
	}
	turns := foldTurnsOf(entries, start)
	var completed []foldTurn
	for _, t := range turns {
		if t.complete {
			completed = append(completed, t)
		}
	}
	if len(completed) <= keepLastN {
		return 0, 0, nil
	}
	selected := completed[:len(completed)-keepLastN]
	selStart, selEnd := selected[0].start, selected[len(selected)-1].end

	elided := session.ElidedIDs(entries)
	stubs := session.ElidedStubs(entries)
	// The newest edit diff per path stays live on automatic folds: it is the
	// concrete record of the last mutation the next turn may need.
	keepEdits := map[string]bool{}
	if !manual {
		type editAt struct {
			id string
			at int
		}
		latest := map[string]editAt{}
		calls := map[string]struct {
			name string
			path string
		}{}
		for i := start; i < len(entries); i++ {
			e := entries[i]
			switch e.Type {
			case session.TypeToolUse:
				if e.ToolUse == nil {
					continue
				}
				var in struct {
					Path string `json:"path"`
				}
				p := ""
				if json.Unmarshal(e.ToolUse.Call.Input, &in) == nil && in.Path != "" {
					p = filepath.Clean(in.Path)
				}
				calls[e.ToolUse.Call.ID] = struct {
					name string
					path string
				}{e.ToolUse.Call.Name, p}
			case session.TypeToolResult:
				if e.ToolResult == nil || e.ToolResult.IsError {
					continue
				}
				cm := calls[e.ToolResult.CallID]
				if cm.name != "edit" || cm.path == "" {
					continue
				}
				if prev, ok := latest[cm.path]; !ok || i >= prev.at {
					latest[cm.path] = editAt{e.ID, i}
				}
			}
		}
		for _, v := range latest {
			keepEdits[v.id] = true
		}
	}

	type cand struct {
		id, content, name string
		input             json.RawMessage
		tokens            int
	}
	callNames := map[string]struct {
		name  string
		input json.RawMessage
	}{}
	var cands []cand
	est := 0
	for i := start; i < selEnd; i++ {
		e := entries[i]
		switch e.Type {
		case session.TypeToolUse:
			if e.ToolUse == nil {
				continue
			}
			callNames[e.ToolUse.Call.ID] = struct {
				name  string
				input json.RawMessage
			}{e.ToolUse.Call.Name, e.ToolUse.Call.Input}
		case session.TypeToolResult:
			if i < selStart || e.ToolResult == nil {
				continue
			}
			if e.ToolResult.IsError || e.ToolResult.Content == "" {
				continue
			}
			if elided[e.ID] || stubs[e.ID] != "" || keepEdits[e.ID] {
				continue
			}
			cm := callNames[e.ToolResult.CallID]
			toks := compact.Tokens(len(e.ToolResult.Content))
			cands = append(cands, cand{id: e.ID, content: e.ToolResult.Content, name: cm.name, input: cm.input, tokens: toks})
			est += max(0, toks-80)
		}
	}
	if len(cands) == 0 || est < minSavings {
		return 0, 0, nil
	}
	var ids []string
	stubMap := map[string]string{}
	saved := 0
	for _, c := range cands {
		note, err := tools.Spill(a.opts.Env, "fold", c.content)
		if err != nil || note == "" {
			continue
		}
		stub := formatPrunedStub(c.name, c.input, c.content, note)
		stubMap[c.id] = stub
		ids = append(ids, c.id)
		saved += max(0, c.tokens-compact.Tokens(len(stub)))
	}
	if len(ids) == 0 {
		return 0, 0, nil
	}
	el := &session.Elision{IDs: ids, Tokens: saved, Stubs: stubMap}
	// On a ReplayReasoning route, a fold is the clean boundary that lets
	// completed turns stop replaying their reasoning_content (§14.2): the
	// boundary is the latest user message, so the active tool-call chain
	// (after it) keeps its thinking.
	if stripBoundary && a.model.ReplayReasoning && !a.model.HistoryBound() {
		if id := lastUserEntryID(entries, start); id != "" {
			el.StripThinkingBeforeID = id
		}
	}
	if _, err := a.append(session.Entry{Type: session.TypeElision, Elision: el}); err != nil {
		return 0, 0, err
	}
	a.logger().Info("folded", "results", len(ids), "saved", saved)
	a.mu.Lock()
	a.anchorValid = false
	a.batchesSinceWarmElide = 0
	a.lastElideSaved += saved
	a.mu.Unlock()
	return len(ids), saved, nil
}

// lastUserEntryID is the newest user message entry id at or after start, the
// boundary a thinking-strip marker points at.
func lastUserEntryID(entries []session.Entry, start int) string {
	id := ""
	for i := start; i < len(entries); i++ {
		e := entries[i]
		if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == llm.RoleUser {
			id = e.ID
		}
	}
	return id
}
