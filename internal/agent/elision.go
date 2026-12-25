package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// Elision (§6): tool results superseded later in the live window — the same
// call ran again (a re-read, a re-run test, a re-fetched page), or a file
// read earlier was rewritten whole by write (its new content is in the write
// call) — are replaced with a one-line stub in requests. An elision entry
// persists the choice, so resume rebuilds byte-identical requests.

// Cold-cache pruning: once the provider's prompt cache has plausibly expired,
// an unforced elision may cross the policy's lowered cold-cache gate (§14.2).
// Anthropic's ephemeral cache and write-billed routes expire in 5 minutes;
// prefix-LRU gateways (DeepSeek, OpenCode-Go, OpenAI, Ollama) keep a prefix
// warm for far longer, so treating a 5-minute gap as cold there busted live
// caches (measured warm at 5–58 minutes on opencode-go/deepseek).
func coldCacheTTLFor(m provider.Model) time.Duration {
	if m.Protocol == "anthropic-messages" || m.Cost.CacheWrite > 0 {
		return anthropicCacheTTL
	}
	return 60 * time.Minute
}

// warmCacheRatio is the rebuild-to-read price ratio R: what one uncached
// rebuild token costs relative to a cached read. Cache-writing routes use the
// published write price (clamped to [2, 20] so a 50× vendor cache still lets
// a massive sweep amortize while every net-negative mid-run bust is
// rejected); routes with no published cache-write price bill a miss at Input.
// An unpriced route assumes 4.0 when the provider reported cached tokens (a
// real prompt cache exists) and 2.0 without cache telemetry (a light
// KV-prefill guard).
func warmCacheRatio(m provider.Model, lastCacheTokens int) float64 {
	cWrite := m.Cost.CacheWrite
	if cWrite <= 0 {
		cWrite = m.Cost.Input
	}
	if m.Cost.CacheRead > 0 && cWrite > m.Cost.CacheRead {
		return math.Min(20, math.Max(2, cWrite/m.Cost.CacheRead))
	}
	if lastCacheTokens > 0 {
		return 4.0
	}
	return 2.0
}

// warmSweepWorthIt is the exact break-even inequality over the expected
// remaining horizon H: the saving S must repay rebuilding the kept suffix K at
// the ratio R — S·H > K·(R−1) (§14.2). A non-positive horizon disables the
// gate (the compact profile: small-window headroom dominates cache latency).
func warmSweepWorthIt(saved, keptSuffix int, ratio float64, horizon int) bool {
	if horizon <= 0 {
		return true
	}
	if saved <= 0 {
		return false
	}
	return float64(saved)*float64(horizon) > float64(keptSuffix)*(ratio-1)
}

// entryChars is the character count EntryTokens is derived from.
func entryChars(e compact.Entry) int {
	switch {
	case e.Msg != nil:
		return compact.MessageChars(*e.Msg)
	case e.Call != nil:
		return len(e.Call.Name) + len(e.Call.Input)
	case e.Result != nil:
		return len(e.Result.Content)
	}
	return 0
}

// systemAndToolsChars is the fixed request overhead RequestChars counts
// before the messages: the system prompt and the tool schemas.
func (a *Agent) systemAndToolsChars() int {
	n := len(a.opts.System)
	if a.opts.Tools != nil {
		for _, t := range a.opts.Tools.Specs() {
			n += len(t.Name) + len(t.Description) + len(t.Schema)
		}
	}
	return n
}

// elisionInvalidation estimates the prompt-cache economics of a sweep that
// first mutates the live window at firstIdx and saves saved tokens (§14.2):
// invalidated (I) is the cached suffix the next request must re-pay — the raw
// suffix scaled by the session ratio when no cache telemetry is available, or
// the part of the reported cache that lies at or after firstIdx — and kept
// (K) is the surviving suffix that must be rebuilt uncached on turn +1.
func (a *Agent) elisionInvalidation(live []compact.Entry, firstIdx, saved, lastCacheTokens int, cpt float64) (invalidated, kept int) {
	if firstIdx < 0 || firstIdx >= len(live) {
		return 0, 0
	}
	if cpt <= 0 {
		cpt = 4
	}
	prefixChars := a.systemAndToolsChars()
	for j := 0; j < firstIdx; j++ {
		prefixChars += entryChars(live[j])
	}
	suffixChars := 0
	for j := firstIdx; j < len(live); j++ {
		suffixChars += entryChars(live[j])
	}
	rawSuffix := compact.TokensAt(suffixChars, cpt)
	if lastCacheTokens > 0 {
		prefixBefore := compact.TokensAt(prefixChars, cpt)
		invalidated = max(0, min(rawSuffix, lastCacheTokens-prefixBefore))
	} else {
		invalidated = rawSuffix
	}
	return invalidated, max(0, invalidated-saved)
}

// elisionPlan is the side-effect-free result of planning one sweep over the
// live window: the stale result ids, the aged candidates not already stale,
// the estimated savings, the earliest mutated entry index and the
// cache-amortization numbers. Nothing is spilled or appended.
type elisionPlan struct {
	staleIDs    []string
	aged        []agedCand
	staleSaved  int
	agedSaved   int
	totalSaved  int
	firstIdx    int
	invalidated int // I: cached suffix the sweep invalidates
	keptSuffix  int // K: surviving suffix rebuilt uncached on turn +1
}

// planElision computes the sweep a forced or unforced elision would perform on
// live under pol without touching disk or the transcript.
func (a *Agent) planElision(live []compact.Entry, pol compact.Policy) elisionPlan {
	plan := elisionPlan{firstIdx: -1}
	plan.staleIDs, plan.staleSaved = staleResults(live)
	stale := make(map[string]bool, len(plan.staleIDs))
	for _, id := range plan.staleIDs {
		stale[id] = true
	}
	if a.opts.Env != nil {
		raw, _ := agedResults(live, pol)
		for _, c := range raw {
			if stale[c.id] {
				continue
			}
			est := max(0, c.tokens-80)
			if est == 0 {
				continue
			}
			plan.aged = append(plan.aged, c)
			plan.agedSaved += est
		}
	}
	plan.totalSaved = plan.staleSaved + plan.agedSaved
	indexByID := make(map[string]int, len(live))
	for i, e := range live {
		if e.ID != "" {
			if _, seen := indexByID[e.ID]; !seen {
				indexByID[e.ID] = i
			}
		}
	}
	mark := func(id string) {
		if at, ok := indexByID[id]; ok && (plan.firstIdx < 0 || at < plan.firstIdx) {
			plan.firstIdx = at
		}
	}
	for _, id := range plan.staleIDs {
		mark(id)
	}
	for _, c := range plan.aged {
		mark(c.id)
	}
	if plan.firstIdx >= 0 {
		a.mu.Lock()
		cpt := a.charsPerToken
		lastCache := a.lastCacheTokens
		a.mu.Unlock()
		plan.invalidated, plan.keptSuffix = a.elisionInvalidation(live, plan.firstIdx, plan.totalSaved, lastCache, cpt)
	}
	return plan
}

// agedCand is one older completed tool result eligible for pruning with a
// spill pointer, plus the call metadata its factual stub carries.
type agedCand struct {
	id, content string
	tokens      int
	name        string
	input       json.RawMessage
}

var (
	exitSuffixRe    = regexp.MustCompile(`\[exit (\d+)\]\s*$`)
	timeoutSuffixRe = regexp.MustCompile(`\[(timed out[^\]]*)\]\s*$`)
	noticeLineRe    = regexp.MustCompile(`^\[(meter|hint): .*\]$`)
	subdirHintRe    = regexp.MustCompile(`^\[subdir instructions: .*\]$`)
)

// stripTrailingNotices removes harness-appended notices ([meter: …],
// [hint: …], and a trailing multi-line [subdir instructions: …] block) from
// the end of a tool result, so the tool's own status line stays last and the
// pruned stub reports the real exit status and output tail.
func stripTrailingNotices(content string) string {
	t := strings.TrimRight(content, " 	\r\n")
	for {
		lines := strings.Split(t, "\n")
		n := len(lines)
		for n > 0 && noticeLineRe.MatchString(lines[n-1]) {
			n--
		}
		lines = lines[:n]
		// A subdir instructions block starts at its header line and its file
		// body runs to the end of the result. Harness notices always follow
		// the tool's own status line, so the scan stops at the last
		// [exit N]/timeout line: a matching line in command stdout (git diff,
		// rg, a test log) is output, not a notice (M-1).
		cut := -1
		for i := n - 1; i >= 0; i-- {
			if exitSuffixRe.MatchString(lines[i]) || timeoutSuffixRe.MatchString(lines[i]) {
				break
			}
			if subdirHintRe.MatchString(lines[i]) {
				cut = i
				break
			}
		}
		if cut >= 0 {
			lines = lines[:cut]
		}
		next := strings.TrimRight(strings.Join(lines, "\n"), " 	\r\n")
		if next == t {
			return t
		}
		t = next
	}
}

func contentLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func stubOneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func lastNonEmptyLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// formatPrunedStub builds the one-line factual replacement for an aged tool
// result: the tool, its target/command and status metadata, and the spill
// pointer where the full output can be read.
func formatPrunedStub(name string, input json.RawMessage, content, spillNote string) string {
	content = stripTrailingNotices(content)
	switch name {
	case "shell":
		var in struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(input, &in)
		cmd := headRunes(stubOneLine(in.Command), 80)
		clean := content
		body := clean
		exit := "[exit ?]"
		if m := exitSuffixRe.FindStringSubmatch(clean); m != nil {
			exit = "[exit " + m[1] + "]"
			body = clean[:len(clean)-len(m[0])]
		} else if m := timeoutSuffixRe.FindStringSubmatch(clean); m != nil {
			exit = "[" + m[1] + "]"
			body = clean[:len(clean)-len(m[0])]
		}
		extra := ""
		if exit != "[exit 0]" {
			if last := lastNonEmptyLine(body); last != "" {
				extra = ", last: " + headRunes(stubOneLine(last), 100)
			}
		}
		return fmt.Sprintf("[pruned shell: `%s` -> %s, %d lines%s | %s]", cmd, exit, contentLines(body), extra, spillNote)
	case "search":
		var in struct {
			Pattern string `json:"pattern"`
			Path    string `json:"path"`
		}
		_ = json.Unmarshal(input, &in)
		target := in.Path
		if target == "" {
			target = "."
		}
		return fmt.Sprintf("[pruned search: '%s' in %s -> %d lines | %s]",
			headRunes(stubOneLine(in.Pattern), 80), headRunes(stubOneLine(target), 80), contentLines(content), spillNote)
	default:
		var in struct {
			Path string `json:"path"`
			URL  string `json:"url"`
		}
		_ = json.Unmarshal(input, &in)
		target := in.Path
		if target == "" {
			target = in.URL
		}
		if target == "" {
			target = "?"
		}
		return fmt.Sprintf("[pruned %s: %s (%d lines) | %s]", name, headRunes(stubOneLine(target), 80), contentLines(content), spillNote)
	}
}

// lastPriorTurnAt is the time of the last assistant message in a resumed
// transcript, so the cold-cache elision gate knows how stale the cache is on
// the first turn after a resume.
func lastPriorTurnAt(prior []session.Entry) time.Time {
	var at time.Time
	for _, e := range prior {
		if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == llm.RoleAssistant && !e.Time.IsZero() {
			at = e.Time
		}
	}
	return at
}

// agedResults returns older completed results beyond the policy's protected
// window (§14.2): the newest pol.ProtectTokens tool-output tokens, the tool
// half-life batches (short-lived ls/search/green shell for
// ShortHalfLifeBatches, medium read/web/mcp/edit for MedHalfLifeBatches),
// errors, and the latest result per pinned path stay. Pinned paths are
// bounded by pol.LatestPathLRU (modified paths first, then most recently
// read; 0 = unbounded). The saving estimate reserves the spill stub's text.
func agedResults(live []compact.Entry, pol compact.Policy) ([]agedCand, int) {
	protect := pol.ProtectTokens
	// Pair each result with the call that preceded it (sequentially, because
	// providers may reuse call IDs across turns).
	resultPath := make([]string, len(live))
	resultName := make([]string, len(live))
	resultInput := make([]json.RawMessage, len(live))
	type callMeta struct {
		path  string
		name  string
		input json.RawMessage
	}
	calls := map[string]callMeta{}
	modifiedPaths := map[string]bool{}
	for i, e := range live {
		switch e.Kind {
		case compact.KindToolUse:
			if e.Call == nil {
				continue
			}
			p := ""
			var in struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(e.Call.Input, &in) == nil && in.Path != "" {
				p = filepath.Clean(in.Path)
			}
			calls[e.Call.ID] = callMeta{path: p, name: e.Call.Name, input: e.Call.Input}
		case compact.KindToolResult:
			if e.Result != nil {
				cm := calls[e.Result.CallID]
				resultPath[i] = cm.path
				resultName[i] = cm.name
				resultInput[i] = cm.input
				if !e.Result.IsError && cm.path != "" && (cm.name == "write" || cm.name == "edit") {
					modifiedPaths[cm.path] = true
				}
			}
		}
	}
	// Newest non-error result per path (anywhere in the live window,
	// protected suffix included), and the pinned-path set from the bounded
	// LRU: modified paths first, then the most recently read paths.
	newestAt := map[string]int{}
	for i := len(live) - 1; i >= 0; i-- {
		e := live[i]
		if e.Kind != compact.KindToolResult || e.Result == nil || e.Result.IsError {
			continue
		}
		if p := resultPath[i]; p != "" {
			if _, ok := newestAt[p]; !ok {
				newestAt[p] = i
			}
		}
	}
	pinned := map[string]bool{}
	if pol.LatestPathLRU <= 0 {
		for p := range newestAt {
			pinned[p] = true
		}
	} else {
		type pathAt struct {
			path string
			at   int
		}
		var mods, reads []pathAt
		for p, at := range newestAt {
			// A path whose newest result is already elided pins nothing: it
			// must not consume an LRU slot and starve live reads (M-4).
			if live[at].Elided {
				continue
			}
			if modifiedPaths[p] {
				mods = append(mods, pathAt{p, at})
			} else {
				reads = append(reads, pathAt{p, at})
			}
		}
		byRecency := func(ps []pathAt) {
			for i := 1; i < len(ps); i++ {
				for j := i; j > 0 && ps[j].at > ps[j-1].at; j-- {
					ps[j], ps[j-1] = ps[j-1], ps[j]
				}
			}
		}
		byRecency(mods)
		byRecency(reads)
		for _, list := range [][]pathAt{mods, reads} {
			for _, pa := range list {
				if len(pinned) >= pol.LatestPathLRU {
					break
				}
				pinned[pa.path] = true
			}
		}
	}
	tokens, toolBatches := 0, 0
	inResultGroup := false
	var out []agedCand
	saved := 0
	for i := len(live) - 1; i >= 0; i-- {
		e := live[i]
		if e.Kind == compact.KindToolResult && e.Result != nil {
			if !inResultGroup {
				toolBatches++
				inResultGroup = true
			}
		} else {
			inResultGroup = false
		}
		if e.Kind != compact.KindToolResult || e.Result == nil {
			continue
		}
		// Track the newest pinned result per path before the protected-suffix
		// skip, so a recent read in the suffix lets older reads of the same
		// path be pruned instead of pinning them as "latest".
		path := resultPath[i]
		isLatest := path != "" && pinned[path] && newestAt[path] == i
		if e.Elided {
			continue
		}
		tokens += compact.EntryTokens(e)
		halfLife := halfLifeBatches(resultName[i], e.Result, pol)
		if toolBatches <= halfLife || tokens <= protect || e.Result.IsError || isLatest {
			continue
		}
		out = append(out, agedCand{id: e.ID, content: e.Result.Content, tokens: compact.EntryTokens(e),
			name: resultName[i], input: resultInput[i]})
		saved += max(0, compact.EntryTokens(e)-80) // spill stub headroom
	}
	return out, saved
}

// halfLifeBatches is the number of newest tool-result batches a result is
// protected by, by tool class: short-lived listings, searches and a green
// shell result are protected less long than a file read or fetch (§14.2).
func halfLifeBatches(name string, res *llm.ToolResult, pol compact.Policy) int {
	switch name {
	case "ls", "search":
		return pol.ShortHalfLifeBatches
	case "shell":
		if res != nil && !res.IsError && strings.HasSuffix(strings.TrimSpace(stripTrailingNotices(res.Content)), "[exit 0]") {
			return pol.ShortHalfLifeBatches
		}
		return pol.MedHalfLifeBatches
	default:
		return pol.MedHalfLifeBatches
	}
}

// readRangeRe parses a read result's footer: `[lines A-B of TOTAL]` with an
// optional continuation hint after a space. An `[empty file]` result is
// treated as the empty range (1, 0, 0).
var readRangeRe = regexp.MustCompile(`^\[lines (\d+)-(\d+) of (\d+)(?: [^\]]*)?\]$`)

// parseReadRange returns the actual line range a read result covered, read
// from its footer rather than from the requested offset/limit: read stops at
// its byte cap, so a requested [1, 400] window can have returned only lines
// 1-60. A missing or unparseable footer returns ok=false — never assume
// coverage from a requested window.
func parseReadRange(content string) (start, end, total int, ok bool) {
	lines := strings.Split(stripTrailingNotices(content), "\n")
	if len(lines) == 0 {
		return 0, 0, 0, false
	}
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "[empty file]" {
		return 1, 0, 0, true
	}
	m := readRangeRe.FindStringSubmatch(last)
	if m == nil {
		return 0, 0, 0, false
	}
	start, err1 := strconv.Atoi(m[1])
	end, err2 := strconv.Atoi(m[2])
	total, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil || start < 1 || end < start || end > total {
		return 0, 0, 0, false
	}
	return start, end, total, true
}

// elideCall is the call metadata the elision rules need.
type elideCall struct {
	key, name string
	path      string
}

// elideResult pairs a tool result with the call that produced it, plus the
// actual line range read's footer reports (for a read result).
type elideResult struct {
	entry compact.Entry
	call  elideCall
	// readStart/readEnd/readTotal are the returned range parsed from the
	// footer; readRange is false when the result carries no parseable footer.
	readStart, readEnd, readTotal int
	readRange                     bool
}

// staleResults returns the ids of live tool results superseded by a later
// call, and the tokens their stubs save.
func staleResults(live []compact.Entry) ([]string, int) {
	// Results bind to the call that preceded them: ids may repeat across
	// turns (some servers number calls per turn), so a map of all calls
	// would pair an old result with a newer call.
	calls := map[string]elideCall{}
	var order []elideResult
	for _, e := range live {
		switch e.Kind {
		case compact.KindToolUse:
			if e.Call == nil {
				continue
			}
			ci := elideCall{key: callKey(e.Call.Name, e.Call.Input), name: e.Call.Name}
			// Decode the path on its own: tools.decode accepts string-encoded
			// ints (coerceInputForStruct), so unmarshalling the whole input
			// into *int fields fails and would drop the path for that entry.
			var pin struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(e.Call.Input, &pin) == nil && pin.Path != "" {
				ci.path = filepath.Clean(pin.Path)
			}
			calls[e.Call.ID] = ci
		case compact.KindToolResult:
			if e.Result == nil {
				continue
			}
			r := elideResult{entry: e, call: calls[e.Result.CallID]}
			if r.call.name == "read" {
				r.readStart, r.readEnd, r.readTotal, r.readRange = parseReadRange(e.Result.Content)
			}
			order = append(order, r)
		}
	}
	stub := compact.Tokens(len(session.ElidedStub))
	var ids []string
	saved := 0
	for i, r := range order {
		if r.entry.Elided || r.entry.Result.IsError {
			continue // errors stay live: a failed call is evidence, not a stale view
		}
		if staleResult(r, order[i+1:]) {
			ids = append(ids, r.entry.ID)
			saved += max(0, compact.EntryTokens(r.entry)-stub)
		}
	}
	return ids, saved
}

// staleResult reports whether a non-error result r is superseded by a later
// non-error result:
//   - the same call ran again (re-read, re-run test, re-fetched page);
//   - a read was followed by a write of the whole file;
//   - a read's returned line range (its footer, not the requested window) is
//     covered by a later read of the same path; after an edit a later read
//     supersedes an earlier read only when it covers that returned range
//     (widened by the worst-case line shift when the file's line count moved)
//     or reads the whole file;
//   - an edit diff is superseded by a later write of the same path, or by
//     three or more later edits to it (the latest three diffs stay live).
//
// Every rule requires the later result to be a non-error: a failed call never
// replaces a good result.
func staleResult(r elideResult, later []elideResult) bool {
	rp := r.call.path
	sawEdit := false
	laterEdits := 0
	for _, l := range later {
		if l.entry.Result.IsError {
			continue
		}
		if r.call.key != "" && l.call.key == r.call.key {
			return true
		}
		if rp == "" || l.call.path != rp {
			continue
		}
		switch r.call.name {
		case "read":
			switch l.call.name {
			case "write":
				return true
			case "edit":
				sawEdit = true
			case "read":
				if r.readRange && l.readRange {
					// After an edit the line count may have moved: lines the
					// earlier read saw can shift by up to the size delta, so
					// the later read must cover the shifted range, not merely
					// the same absolute numbers.
					growth := max(0, l.readTotal-r.readTotal)
					shrink := max(0, r.readTotal-l.readTotal)
					if l.readStart <= max(1, r.readStart-shrink) && l.readEnd >= min(l.readTotal, r.readEnd+growth) {
						return true
					}
				}
				if sawEdit && l.readRange && l.readStart == 1 && l.readEnd == l.readTotal {
					return true // a whole-file re-read supersedes any earlier window
				}
			}
		case "edit":
			switch l.call.name {
			case "write":
				return true
			case "edit":
				laterEdits++
			}
		}
	}
	return r.call.name == "edit" && laterEdits >= 3
}

func callKey(name string, input json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, input) != nil {
		return name + "\x00" + string(input)
	}
	return name + "\x00" + buf.String()
}

// shouldElide decides whether stubbing the stale results is worth rewriting
// earlier messages at all. force: right after a compaction, which resets the
// cache anyway — whatever is stale goes. historyBound: a preserved-thinking
// route binds the history to the exact prefix its thinking was produced
// against, so no in-place elision (forced or not) is ever allowed there (§14).
// minTokens is the policy's stale threshold (compact.Policy.ElideMinTokens).
func shouldElide(saved, minTokens int, force, historyBound bool) bool {
	if historyBound {
		return false
	}
	if force {
		return saved > 0
	}
	return saved >= minTokens
}

// elide persists an elision of the live window's stale results when they
// are worth it (force: whatever is stale — right before or after a
// compaction, which resets the cache anyway). Older completed results are
// pruned against the resolved policy's gates (§14.2): the warm gate is
// AgedGateWarm (balanced/full add ctx/4), a cold cache lowers it to
// AgedGateCold, and an unforced warm pass waits out WarmCooldownBatches since
// the last elision. HistoryBound routes never persist an in-place rewrite.
func (a *Agent) elide(force bool) error {
	if a.model.HistoryBound() {
		return nil
	}
	pol := a.Policy()
	a.mu.Lock()
	lastTurn := a.lastTurnAt
	sinceWarm := a.batchesSinceWarmElide
	lastCache := a.lastCacheTokens
	resumed, turns := a.resumed, a.turnsThisProcess
	a.mu.Unlock()
	ttl := coldCacheTTLFor(a.model)
	now := a.clock()()
	cold := !force && !lastTurn.IsZero() && now.Sub(lastTurn) >= ttl
	if !force && resumed && turns == 0 {
		cold = true // a resumed session's first request has no live cache
	}
	// Turn Folding at clean boundaries (§14.2): a cold cache folds completed
	// turns when the strategy allows; the compact profile folds Turn N-2 and
	// older on every new prompt (keeping the most recent completed turn intact
	// unless cache is cold or pressure is past half the effective window).
	// Forced compaction summarizes rather than folding, so a compaction's cut
	// still sees the full window it was asked to reduce.
	if !force {
		if cold && pol.FoldOldTurnsMode != compact.FoldManual {
			_, _, _ = a.foldTurns(pol.AgedGateCold, 0, false, true)
		} else if !cold && pol.FoldOldTurnsMode == compact.FoldOlderThanOne {
			keepLast := 1
			if a.ContextTokens() > a.Budget().Effective/2 {
				keepLast = 0
			}
			if _, saved, err := a.foldTurns(1, keepLast, false, false); err == nil && saved > 0 {
				return nil // the fold rewrote history this pass; requeue the sweep
			}
		}
	}
	// Planned warm sweeps wait out the cooldown: rewriting earlier messages
	// mid-run forfeits the warm prompt cache, so the pass spaces out. A
	// session with no request yet has no cache to forfeit, and a cold cache
	// (including a resumed session's first request) is not warm: the sweep
	// must not wait out a cooldown there.
	warmCache := !cold && !lastTurn.IsZero() && now.Sub(lastTurn) < ttl
	if !force && warmCache && pol.WarmCooldownBatches > 0 && sinceWarm < pol.WarmCooldownBatches {
		return nil
	}
	ctxTok := a.ContextTokens()
	trig := a.Budget().Trigger()
	highPressure := (pol.SoftTarget > 0 && ctxTok >= pol.SoftTarget*85/100) || (trig > 0 && ctxTok >= trig*80/100)
	live, _ := a.liveEntries()
	plan := a.planElision(live, pol)
	ids := plan.staleIDs
	cands := plan.aged
	saved := plan.staleSaved
	agedSaved := plan.agedSaved
	if force || !warmCache {
		// Compaction boundary, cold cache, resumed turn 0 or a fresh session
		// before turn 1: the legacy low gates apply; the cache is already
		// forfeit (or does not exist), so there is no warm ROI to amortize.
		gate := pol.AgedGateWarmAt(ctxTok)
		if cold {
			gate = pol.AgedGateCold
		}
		if !force && saved+agedSaved < gate {
			cands, agedSaved = nil, 0
		}
		if force {
			if saved+agedSaved == 0 {
				return nil
			}
		} else if saved < pol.ElideMinTokens && agedSaved == 0 {
			return nil
		}
	} else {
		// Warm cache, unforced: the unified warm gate (§14.2). Rewriting the
		// cached prefix forces the next turn to rebuild the surviving suffix
		// uncached, so the sweep must cross the aged gate (stale-only savings
		// no longer bypass it) and, below high pressure, repay that rebuild
		// over the profile's horizon: S·H > K·(R−1). The compact profile
		// bypasses the ROI gate (small-window headroom dominates) and high
		// pressure bypasses it too, so a nearly-full window can still avoid an
		// LLM compaction summary.
		totalSaved := plan.totalSaved
		switch {
		case pol.Name == "compact":
			if totalSaved < pol.AgedGateWarmAt(ctxTok) && plan.staleSaved < pol.ElideMinTokens {
				return nil
			}
		case highPressure:
			if totalSaved < pol.AgedGateWarmAt(ctxTok) {
				return nil
			}
		default:
			if totalSaved < pol.AgedGateWarmAt(ctxTok) {
				return nil
			}
			if !warmSweepWorthIt(totalSaved, plan.keptSuffix, warmCacheRatio(a.model, lastCache), pol.WarmHorizonTurns) {
				return nil
			}
		}
	}
	stubs := map[string]string{}
	spilledAged := 0
	for _, c := range cands {
		note, err := tools.Spill(a.opts.Env, "prune", c.content)
		if err != nil || note == "" {
			continue
		}
		stub := formatPrunedStub(c.name, c.input, c.content, note)
		stubs[c.id] = stub
		ids = append(ids, c.id)
		saved += max(0, c.tokens-compact.Tokens(len(stub)))
		spilledAged++
	}
	if len(ids) == 0 {
		return nil
	}
	if !force && saved < pol.ElideMinTokens && spilledAged == 0 {
		return nil
	}
	if !shouldElide(saved, pol.ElideMinTokens, force, a.model.HistoryBound()) && !(spilledAged > 0 && saved > 0) {
		return nil
	}
	el := &session.Elision{IDs: ids, Tokens: saved}
	if len(stubs) > 0 {
		el.Stubs = stubs
	}
	if _, err := a.append(session.Entry{Type: session.TypeElision, Elision: el}); err != nil {
		return err
	}
	a.logger().Info("elided", "results", len(ids), "saved", saved, "spilled", len(stubs),
		"invalidated_est", plan.invalidated, "kept_suffix_est", plan.keptSuffix,
		"cache_ratio", warmCacheRatio(a.model, lastCache), "cold", cold, "high_pressure", highPressure)
	a.mu.Lock()
	a.anchorValid = false // the next request differs from what the anchor measured
	a.batchesSinceWarmElide = 0
	a.lastElideSaved += saved
	a.mu.Unlock()
	return nil
}

// pruneProtected is the last-resort reduction (§5.2 rule 4): when the hard
// ceiling is otherwise unreachable, even the working set and the latest
// results are stubbed, but only with a verified spill pointer. Errors stay.
func (a *Agent) pruneProtected() error {
	// HistoryBound routes never rewrite history in place: even the last-resort
	// prune would mutate the prefix behind bound adaptive-thinking blocks, so
	// prepareRequest fails cleanly with errContextCannotFit instead (L-5).
	if a.model.HistoryBound() {
		return nil
	}
	if a.opts.Env == nil {
		return nil
	}
	live, _ := a.liveEntries()
	var ids []string
	stubs := map[string]string{}
	saved := 0
	for _, e := range live {
		if e.Kind != compact.KindToolResult || e.Result == nil || e.Result.IsError || e.Elided {
			continue
		}
		note, err := tools.Spill(a.opts.Env, "prune", e.Result.Content)
		if err != nil || note == "" {
			continue
		}
		stub := "[pruned: " + note + "]"
		ids = append(ids, e.ID)
		stubs[e.ID] = stub
		saved += max(0, compact.EntryTokens(e)-compact.Tokens(len(stub)))
	}
	if len(ids) == 0 {
		return nil
	}
	if _, err := a.append(session.Entry{Type: session.TypeElision, Elision: &session.Elision{IDs: ids, Tokens: saved, Stubs: stubs}}); err != nil {
		return err
	}
	a.logger().Info("pruned protected results", "results", len(ids), "saved", saved)
	a.mu.Lock()
	a.anchorValid = false
	a.mu.Unlock()
	return nil
}
