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

// highDiscountCacheRatio is the R threshold above which a warm cache is
// priced as deeply discounted: rewriting the prefix to chase a soft working-set
// target or a low-yield sweep would repay an R×-priced rebuild for cheaply
// cached tokens, so those passes defer or require ROI.
const highDiscountCacheRatio = 10

// isWarmHighDiscount reports whether the route is a priced, warm-horizon
// (balanced/full) route whose cache rebuild ratio meets highDiscountCacheRatio.
func (a *Agent) isWarmHighDiscount(pol compact.Policy, lastCache int) bool {
	return pol.WarmHorizonTurns > 0 && a.model.CostKnown && warmCacheRatio(a.model, lastCache) >= highDiscountCacheRatio
}

// warmCacheRatio is the rebuild-to-read price ratio R: what one uncached
// rebuild token costs relative to a cached read. Cache-writing routes use the
// published write price (clamped to [2, 100] so a 50× vendor cache is priced
// honestly — a warm sweep must amortize the real rebuild cost, S·H > K·(R−1)
// — while a pathological ratio still cannot stall a massive sweep);
// routes with no published cache-write price bill a miss at Input. An unpriced
// route assumes 4.0 when the provider reported cached tokens (a real prompt
// cache exists) and 2.0 without cache telemetry (a light KV-prefill guard).
func warmCacheRatio(m provider.Model, lastCacheTokens int) float64 {
	cWrite := m.Cost.CacheWrite
	if cWrite <= 0 {
		cWrite = m.Cost.Input
	}
	if m.Cost.CacheRead > 0 && cWrite > m.Cost.CacheRead {
		return math.Min(100, math.Max(2, cWrite/m.Cost.CacheRead))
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

// entryChars is the text-only character count of one live entry as the route
// sends it: non-wire thinking (a route that does not replay it), foreign
// thinking (TransformHistory drops or converts another model's blocks), and
// thinking already hidden by a persisted boundary or a compaction's implicit
// tail strip are excluded, an opaque replay payload replaces thinking text
// where the wire carries only it, and tool-result images are excluded —
// calibrated estimates add their fixed image-token cost separately
// (entryImageTokens), so image cost never scales with cpt (M-3).
func entryChars(e compact.Entry, target string, replaysThinking, includeSignature bool, stripped map[string]bool) int {
	switch {
	case e.Msg != nil:
		keepThinking := replaysThinking && !stripped[e.ID]
		return compact.MessageTextCharsOnWireFor(*e.Msg, target, keepThinking, includeSignature)
	case e.Call != nil:
		return len(e.Call.Name) + len(e.Call.Input)
	case e.Result != nil:
		return len(e.Result.Content)
	}
	return 0
}

// entryImageTokens is the fixed image-token cost of one live entry's attached
// tool-result images when the route accepts images; 0 on a text-only route,
// whose adapter strips Images from the wire.
func entryImageTokens(e compact.Entry, supportsVision bool) int {
	switch {
	case e.Msg != nil:
		return compact.MessageImageTokens(*e.Msg, supportsVision)
	case e.Result != nil:
		return compact.ResultImageTokens(e.Result, supportsVision)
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

// entrySave is one sweep mutation's savings attributed to a live entry index,
// used to tell cached suffix savings from uncached trailing ones (H-1).
type entrySave struct {
	idx    int
	tokens int
}

// summaryPrefixChars is the wire length of the persisted compaction summary
// that session.MessagesRequest prepends before live[0] (M-2).
func summaryPrefixChars(prev compact.Prev) int {
	if prev.Summary == "" {
		return 0
	}
	return len(session.SummaryPrefix) + 1 + len(prev.Summary)
}

// elisionInvalidation estimates the prompt-cache economics of a sweep that
// first mutates the live window at firstIdx and saves saved tokens (§14.2):
// invalidated (I) is the cached suffix the next request must re-pay — the raw
// suffix scaled by the session ratio when no cache telemetry is available, or
// the part of the warm cache that lies at or after firstIdx — and kept (K) is
// the surviving cached suffix rebuilt uncached on turn +1. Prefix-LRU routes
// (no reported cache writes) warm the full last turn's prompt, so their cached
// span is lastCache+lastUncached (H-1); uncached trailing savings never cancel
// cached rebuild mass (H-1). Text and thinking chars are priced at cpt; the
// compaction summary prefix is included (M-2); attached images add their fixed
// image-token cost (0 on a text-only route) without scaling (M-3).
func (a *Agent) elisionInvalidation(live []compact.Entry, firstIdx, saved int, env sweepEnv, saves []entrySave) (invalidated, kept int) {
	if firstIdx < 0 || firstIdx >= len(live) {
		return 0, 0
	}
	cpt := env.cpt
	if cpt <= 0 {
		cpt = 4
	}
	prefixChars, prefixImgs := a.systemAndToolsChars()+env.summaryChars, 0
	target := a.model.Qualified()
	for j := 0; j < firstIdx; j++ {
		prefixChars += entryChars(live[j], target, env.replays, env.includeSig, env.stripped)
		prefixImgs += entryImageTokens(live[j], env.supportsVision)
	}
	suffixChars, suffixImgs := 0, 0
	for j := firstIdx; j < len(live); j++ {
		suffixChars += entryChars(live[j], target, env.replays, env.includeSig, env.stripped)
		suffixImgs += entryImageTokens(live[j], env.supportsVision)
	}
	rawSuffix := compact.TokensAt(suffixChars, cpt) + suffixImgs
	cachedSpan := env.lastCache
	if a.model.Protocol != "anthropic-messages" && a.model.Cost.CacheWrite == 0 &&
		(env.lastCache > 0 || (env.lastUncached > 0 && a.model.Cost.CacheRead > 0)) {
		cachedSpan = env.lastCache + env.lastUncached
	}
	if cachedSpan <= 0 {
		return rawSuffix, max(0, rawSuffix-saved)
	}
	prefixBefore := compact.TokensAt(prefixChars, cpt) + prefixImgs
	invalidated = max(0, min(rawSuffix, cachedSpan-prefixBefore))
	// Attribute savings to their entries: only savings from entries that
	// start inside the warm cached span may reduce the cached rebuild mass K.
	cachedSaved := min(saved, invalidated)
	if len(saves) > 0 {
		startTokens := make(map[int]int, len(saves))
		offChars, offImgs := 0, 0
		for j := firstIdx; j < len(live); j++ {
			startTokens[j] = prefixBefore + compact.TokensAt(offChars, cpt) + offImgs
			offChars += entryChars(live[j], target, env.replays, env.includeSig, env.stripped)
			offImgs += entryImageTokens(live[j], env.supportsVision)
		}
		cachedSaved = 0
		for _, s := range saves {
			if s.tokens <= 0 || s.idx < firstIdx || s.idx >= len(live) {
				continue
			}
			if startTokens[s.idx] < cachedSpan {
				cachedSaved += s.tokens
			}
		}
		cachedSaved = min(cachedSaved, invalidated)
	}
	return invalidated, max(0, invalidated-cachedSaved)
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
	staleSaves  []entrySave // stale-result savings by live index
	agedSaves   []entrySave // aged-candidate savings by live index
	saves       []entrySave // staleSaves + agedSaves
	invalidated int         // I: cached suffix the sweep invalidates
	keptSuffix  int         // K: surviving suffix rebuilt uncached on turn +1
}

// planElision computes the sweep a forced or unforced elision would perform on
// live under pol without touching disk or the transcript.
func (a *Agent) planElision(live []compact.Entry, prev compact.Prev, pol compact.Policy) elisionPlan {
	plan := elisionPlan{firstIdx: -1}
	env := a.sweepEnv(prev)
	plan.staleIDs, plan.staleSaved = staleResultsAt(live, env.cpt, a.model.SupportsVision)
	stale := make(map[string]bool, len(plan.staleIDs))
	for _, id := range plan.staleIDs {
		stale[id] = true
	}
	if a.opts.Env != nil {
		raw, _ := agedResultsAt(live, pol, env.cpt, a.model.SupportsVision)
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
	stubTokens := compact.TokensAt(len(session.ElidedStub), env.cpt)
	staleSaveById := make(map[string]int, len(plan.staleIDs))
	for _, e := range live {
		if e.Kind != compact.KindToolResult || e.Result == nil {
			continue
		}
		if _, seen := staleSaveById[e.ID]; stale[e.ID] && !seen {
			staleSaveById[e.ID] = max(0, compact.ResultTokensAt(e.Result, env.cpt, a.model.SupportsVision)-stubTokens)
		}
	}
	mark := func(id string, tokens int, staleEntry bool) {
		at, ok := indexByID[id]
		if !ok {
			return
		}
		if plan.firstIdx < 0 || at < plan.firstIdx {
			plan.firstIdx = at
		}
		if tokens <= 0 {
			return
		}
		s := entrySave{idx: at, tokens: tokens}
		plan.saves = append(plan.saves, s)
		if staleEntry {
			plan.staleSaves = append(plan.staleSaves, s)
		} else {
			plan.agedSaves = append(plan.agedSaves, s)
		}
	}
	for _, id := range plan.staleIDs {
		mark(id, staleSaveById[id], true)
	}
	for _, c := range plan.aged {
		mark(c.id, max(0, c.tokens-80), false)
	}
	if plan.firstIdx >= 0 {
		// M-5: all savings and invalidation estimates share the session's
		// calibrated chars/token ratio, never a mixed chars/4 vs calibrated
		// scale; M-3: thinking is counted as the wire sends it.
		plan.invalidated, plan.keptSuffix = a.elisionInvalidation(live, plan.firstIdx, plan.totalSaved, env, plan.saves)
	}
	return plan
}

// agedCand is one older completed tool result eligible for pruning with a
// spill pointer, plus the call metadata its factual stub carries.
type agedCand struct {
	id, content string
	idx         int
	tokens      int
	name        string
	input       json.RawMessage
	images      []llm.Image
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

// prunedImageStub is the factual stub for an aged/folded image result: the
// image bytes need no text spill — the header names the source path and
// dimensions so the model can re-read when it needs the picture again.
func prunedImageStub(input json.RawMessage, images []llm.Image) string {
	path := "?"
	var in struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(input, &in) == nil && in.Path != "" {
		path = in.Path
	}
	var dims []string
	for _, img := range images {
		if img.Width <= 0 || img.Height <= 0 {
			dims = append(dims, img.MediaType)
			continue
		}
		dims = append(dims, fmt.Sprintf("%dx%d, %s", img.Width, img.Height, img.MediaType))
	}
	return fmt.Sprintf("[pruned image: %s (%s) — re-read to view]", path, strings.Join(dims, "; "))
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
	return agedResultsAt(live, pol, 4, true)
}

// liveImages is the concurrent tool-result image cap: the newest liveImages
// images stay protected, older ones are stubbed with their factual image
// metadata (Workstream 1, 2026-12-30).
const liveImages = 3

// agedResultsAt is agedResults with all token estimates at cpt (M-5),
// gating image tokens on the route's vision support (M-3).
func agedResultsAt(live []compact.Entry, pol compact.Policy, cpt float64, supportsVision bool) ([]agedCand, int) {
	if cpt <= 0 {
		cpt = 4
	}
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
	// LRU: modified paths first, then the most recently read paths. Image
	// results are excluded from the LRU: the liveImages cap bounds them on
	// every profile (including full, whose LRU is unbounded), and pinning
	// screenshots must not evict source files from LatestPathLRU (H-1).
	newestAt := map[string]int{}
	for i := len(live) - 1; i >= 0; i-- {
		e := live[i]
		if e.Kind != compact.KindToolResult || e.Result == nil || e.Result.IsError || len(e.Result.Images) > 0 {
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
	// liveImages bounds how many tool-result images stay live concurrently:
	// a multi-screenshot loop (read /tmp/screen_01.png, _02.png, …) otherwise
	// accumulates every screenshot until the token protect window or a
	// compaction catches up. The newest liveImages images stay protected;
	// older images become aged candidates and are stubbed with their factual
	// prunedImageStub metadata, and images age after at most two batches
	// (a short image half-life) instead of the read default.
	imageHalfLife := min(pol.ShortHalfLifeBatches, 2)
	tokens, toolBatches := 0, 0
	imagesSeen := 0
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
		tok := compact.ResultTokensAt(e.Result, cpt, supportsVision)
		if len(e.Result.Images) > 0 && !e.Result.IsError {
			imagesSeen += len(e.Result.Images)
			if imagesSeen > liveImages && toolBatches > 1 {
				// The excess image becomes a stub on the next sweep; it must
				// not charge phantom tokens against ProtectTokens and strip
				// protection from recent non-image results.
				out = append(out, agedCand{id: e.ID, content: e.Result.Content, idx: i, tokens: tok,
					name: resultName[i], input: resultInput[i], images: e.Result.Images})
				saved += max(0, tok-80)
				continue
			}
		}
		tokens += tok
		halfLife := halfLifeBatches(resultName[i], e.Result, pol)
		if len(e.Result.Images) > 0 {
			halfLife = min(halfLife, imageHalfLife)
		}
		if toolBatches <= halfLife || tokens <= protect || e.Result.IsError || isLatest {
			continue
		}
		out = append(out, agedCand{id: e.ID, content: e.Result.Content, idx: i, tokens: tok,
			name: resultName[i], input: resultInput[i], images: e.Result.Images})
		saved += max(0, tok-80) // spill stub headroom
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
func staleResults(live []compact.Entry) ([]string, int) { return staleResultsAt(live, 4, true) }

// staleResultsAt is staleResults with every token estimate at cpt (M-5),
// gating image tokens on the route's vision support (M-3).
func staleResultsAt(live []compact.Entry, cpt float64, supportsVision bool) ([]string, int) {
	if cpt <= 0 {
		cpt = 4
	}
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
	stub := compact.TokensAt(len(session.ElidedStub), cpt)
	var ids []string
	saved := 0
	for i, r := range order {
		if r.entry.Elided || r.entry.Result.IsError {
			continue // errors stay live: a failed call is evidence, not a stale view
		}
		if staleResult(r, order[i+1:]) {
			ids = append(ids, r.entry.ID)
			saved += max(0, compact.ResultTokensAt(r.entry.Result, cpt, supportsVision)-stub)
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
// On a route whose probe verified mid-loop reasoning strips (MidLoopStripSafe),
// a sweep that already mutates the prefix advances the thinking boundary,
// and a standalone reasoning-pressure sweep hides old reasoning when the warm
// ROI gate admits it (§14.2).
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
	// windowPressure is approaching the real compaction trigger/overflow: it
	// always bypasses the warm cache ROI gate (avoiding an LLM compaction or
	// an overflow is worth any rebuild). SoftTarget is a soft working-set
	// target, not real pressure; on a warm high-discount route it must still
	// clear warmSweepWorthIt rather than bust a 50×-cached prefix just to
	// shave cached tokens. highPressure keeps its historical meaning for the
	// logging/telemetry call sites.
	windowPressure := trig > 0 && ctxTok >= trig*80/100
	softPressure := pol.SoftTarget > 0 && ctxTok >= pol.SoftTarget*85/100
	highPressure := windowPressure ||
		(softPressure && (!warmCache || !a.isWarmHighDiscount(pol, lastCache)))
	live, prev := a.liveEntries()
	fired, err := a.elideSweep(force, cold, warmCache, highPressure, ctxTok, lastCache, pol, live, prev)
	if err != nil || fired {
		return err
	}
	if !force && a.model.MidLoopStripSafe() {
		return a.stripReasoning(pol, cold, warmCache, highPressure, ctxTok, lastCache, live, prev)
	}
	return nil
}

// sweepEnv is the route and session accounting state an elision sweep shares
// across its planning, gates and invalidation math.
type sweepEnv struct {
	cpt            float64
	lastCache      int
	lastUncached   int
	summaryChars   int
	replays        bool
	includeSig     bool
	supportsVision bool
	stripped       map[string]bool
}

func (a *Agent) sweepEnv(prev compact.Prev) sweepEnv {
	a.mu.Lock()
	cpt, lastCache, lastUncached := a.charsPerToken, a.lastCacheTokens, a.lastUncachedTokens
	a.mu.Unlock()
	if cpt <= 0 {
		cpt = 4
	}
	return sweepEnv{
		cpt:            cpt,
		lastCache:      lastCache,
		lastUncached:   lastUncached,
		summaryChars:   summaryPrefixChars(prev),
		replays:        a.model.ReplaysThinkingOnWire(),
		includeSig:     a.model.Protocol == "openai-responses",
		supportsVision: a.model.SupportsVision,
		stripped:       a.strippedThinkingIDs(),
	}
}

// warmCacheNow reports whether the prompt cache is warm for the active model:
// a turn ran within the route's cache TTL and this is not a resumed session's
// first request (whose cache is gone).
func (a *Agent) warmCacheNow() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.warmCacheLocked()
}

// warmCacheLocked is warmCacheNow's body for callers already holding a.mu.
func (a *Agent) warmCacheLocked() bool {
	if a.lastTurnAt.IsZero() || (a.resumed && a.turnsThisProcess == 0) {
		return false
	}
	return a.clock()().Sub(a.lastTurnAt) < coldCacheTTLFor(a.model)
}

// piggybackFor decides the reasoning-strip boundary a sweep attaches once its
// tool-result gates have qualified (M-1): the strip adds no prefix
// invalidation when its earliest newly hidden assistant lies at or after the
// tool sweep's own earliest mutation, and is free when the cache is already
// forfeit (force, cold/unwarmed cache) or the ROI gate is off (compact, high
// pressure). When it would open the rewrite earlier on a warm low-pressure
// pass, it is attached only if the combined sweep still clears the warm gate
// and ROI; otherwise it is dropped so a profitable tool-result sweep still
// runs, and a tiny aged candidate cannot smuggle a strip past ReasoningCapAt.
func (a *Agent) piggybackFor(live []compact.Entry, prev compact.Prev, pol compact.Policy, env sweepEnv,
	toolSaved, toolFirst int, toolSaves []entrySave, force, warmCache, highPressure bool, ctxTok int) (reasoningStripPlan, int) {
	none := reasoningStripPlan{firstIdx: -1}
	if toolSaved <= 0 || toolFirst < 0 || !env.replays || !a.model.MidLoopStripSafe() {
		return none, 0
	}
	keep := 3
	if pol.Name == "compact" {
		keep = 2
	}
	piggy := a.planReasoningStrip(live, a.model, env.stripped, keep, env.cpt, prev)
	if piggy.targetID == "" || piggy.firstIdx < 0 || piggy.stripped <= 0 {
		return none, 0
	}
	if force || !warmCache || pol.Name == "compact" || highPressure || piggy.firstIdx >= toolFirst {
		return piggy, piggy.stripped
	}
	combined := toolSaved + piggy.stripped
	saves := append(append([]entrySave(nil), toolSaves...), piggy.saves...)
	_, combinedKept := a.elisionInvalidation(live, piggy.firstIdx, combined, env, saves)
	if combined < pol.AgedGateWarmAt(ctxTok) ||
		!warmSweepWorthIt(combined, combinedKept, warmCacheRatio(a.model, env.lastCache), pol.WarmHorizonTurns) {
		return none, 0
	}
	return piggy, piggy.stripped
}

// sweepPreview is the effective sweep on live: the tool-result plan plus the
// piggybacked thinking strip a forced sweep would attach, with the kept suffix
// at the real earliest mutation index (M-2).
type sweepPreview struct {
	plan       elisionPlan
	piggySaved int
	firstIdx   int
	saved      int
	saves      []entrySave
	keptSuffix int
	lastCache  int
}

// previewSweep evaluates without writing anything the effective sweep a forced
// sweep (`a.elide(true)`) would persist on live, so foldAndPruneToTarget's
// SoftTarget decision sees both the piggybacked strip's savings and its
// earlier mutation boundary (M-2).
func (a *Agent) previewSweep(live []compact.Entry, prev compact.Prev, pol compact.Policy) sweepPreview {
	env := a.sweepEnv(prev)
	pv := sweepPreview{plan: a.planElision(live, prev, pol), firstIdx: -1, lastCache: env.lastCache}
	if pv.plan.totalSaved <= 0 {
		return pv
	}
	piggy, piggySaved := a.piggybackFor(live, prev, pol, env, pv.plan.totalSaved, pv.plan.firstIdx, pv.plan.saves, true, false, false, 0)
	pv.piggySaved = piggySaved
	pv.saved = pv.plan.totalSaved + piggySaved
	pv.saves = append(append([]entrySave(nil), pv.plan.saves...), piggy.saves...)
	pv.firstIdx = pv.plan.firstIdx
	if piggySaved > 0 && (pv.firstIdx < 0 || piggy.firstIdx < pv.firstIdx) {
		pv.firstIdx = piggy.firstIdx
	}
	pv.keptSuffix = pv.plan.keptSuffix
	if pv.firstIdx >= 0 {
		_, pv.keptSuffix = a.elisionInvalidation(live, pv.firstIdx, pv.saved, env, pv.saves)
	}
	return pv
}

// elideSweep is the stale/aged sweep half of elide: it plans the live-window
// sweep, applies the forced/cold or unified warm gate, spills and persists one
// elision entry. It reports whether an entry was persisted.
func (a *Agent) elideSweep(force, cold, warmCache, highPressure bool, ctxTok, lastCache int, pol compact.Policy, live []compact.Entry, prev compact.Prev) (bool, error) {
	plan := a.planElision(live, prev, pol)
	ids := plan.staleIDs
	cands := plan.aged
	saved := plan.staleSaved
	agedSaved := plan.agedSaved
	env := a.sweepEnv(prev)
	env.lastCache = lastCache

	// The tool-result sweep must justify itself on its own savings (M-1): a
	// piggybacked thinking strip never manufactures a sweep below the aged
	// gate or ElideMinTokens, nor lets a tiny aged candidate smuggle a strip
	// past ReasoningCapAt. The strip is decided only after these gates pass
	// (see piggybackFor).
	if force || !warmCache {
		// Compaction boundary, cold cache, resumed turn 0 or a fresh session
		// before turn 1: the legacy low gates apply; the cache is already
		// forfeit (or does not exist), so there is no warm ROI to amortize.
		gate := pol.AgedGateWarmAt(ctxTok)
		if cold {
			gate = pol.AgedGateCold
		}
		if !force && plan.totalSaved < gate {
			cands, agedSaved = nil, 0
		}
		if force {
			if plan.totalSaved == 0 {
				return false, nil
			}
		} else if plan.staleSaved < pol.ElideMinTokens && agedSaved == 0 {
			return false, nil
		}
	} else {
		// Warm cache, unforced: the unified warm gate (§14.2). Rewriting the
		// cached prefix forces the next turn to rebuild the surviving suffix
		// uncached, so the sweep must cross the aged gate (stale-only savings
		// no longer bypass it) and, below high pressure, repay that rebuild
		// over the profile's horizon: S·H > K·(R−1). The compact profile
		// bypasses the ROI gate (small-window headroom dominates) and high
		// pressure bypasses it too, so a nearly-full window can still avoid an
		// LLM compaction summary. The gate sees the tool-result sweep's own S
		// and K at its earliest mutation index in one token scale (M-5).
		switch {
		case pol.Name == "compact":
			if plan.totalSaved < pol.AgedGateWarmAt(ctxTok) {
				// Below the gate the compact profile may still run a
				// stale-only sweep, but the aged candidates stay out (L-5).
				cands, agedSaved = nil, 0
				if plan.staleSaved < pol.ElideMinTokens {
					return false, nil
				}
			}
		case highPressure:
			if plan.totalSaved < pol.AgedGateWarmAt(ctxTok) {
				return false, nil
			}
		default:
			if plan.totalSaved < pol.AgedGateWarmAt(ctxTok) {
				return false, nil
			}
			if !warmSweepWorthIt(plan.totalSaved, plan.keptSuffix, warmCacheRatio(a.model, lastCache), pol.WarmHorizonTurns) {
				return false, nil
			}
		}
	}
	// The qualified tool-result sweep: after a non-warm gate dropped the aged
	// candidates its earliest mutation is the first stale stub, not the
	// dropped candidates' index.
	plannedSaved := plan.staleSaved + agedSaved
	plannedFirst := plan.firstIdx
	plannedSaves := plan.saves
	if len(cands) == 0 {
		plannedFirst = firstLiveIdx(live, ids)
		plannedSaves = plan.staleSaves
	}
	piggy, piggySaved := a.piggybackFor(live, prev, pol, env, plannedSaved, plannedFirst, plannedSaves, force, warmCache, highPressure, ctxTok)
	piggyFirst := -1
	if piggySaved > 0 {
		piggyFirst = piggy.firstIdx
	}
	stubs := map[string]string{}
	spilledAged := 0
	toolSaves := append([]entrySave(nil), plan.staleSaves...)
	for _, c := range cands {
		var stub string
		if len(c.images) > 0 {
			stub = prunedImageStub(c.input, c.images)
		} else {
			note, err := tools.Spill(a.opts.Env, "prune", c.content)
			if err != nil || note == "" {
				continue
			}
			stub = formatPrunedStub(c.name, c.input, c.content, note)
		}
		stubs[c.id] = stub
		ids = append(ids, c.id)
		delta := max(0, c.tokens-compact.TokensAt(len(stub), env.cpt))
		saved += delta
		if delta > 0 {
			toolSaves = append(toolSaves, entrySave{idx: c.idx, tokens: delta})
		}
		spilledAged++
	}
	if len(ids) == 0 {
		return false, nil
	}
	achieved := saved // tool-result savings achieved after spills
	toolFirst := firstLiveIdx(live, ids)
	// M-1/M-4: aged candidates were checked against the warm gate before
	// spilling using their estimated savings; if spills fail (read-only
	// SpillDir) the achieved savings can drop below the gate. Re-check the
	// achieved tool-result savings and recomputed kept suffix on the warm
	// path before busting the cache for a sub-gate rewrite, and drop the
	// piggybacked strip when its earlier boundary fails combined ROI.
	if warmCache && !force {
		toolKept := plan.keptSuffix
		if toolFirst >= 0 {
			_, toolKept = a.elisionInvalidation(live, toolFirst, achieved, env, toolSaves)
		}
		belowGate := achieved < pol.AgedGateWarmAt(ctxTok) &&
			!(pol.Name == "compact" && achieved >= pol.ElideMinTokens)
		if belowGate || (pol.Name != "compact" && !highPressure &&
			!warmSweepWorthIt(achieved, toolKept, warmCacheRatio(a.model, lastCache), pol.WarmHorizonTurns)) {
			return false, nil
		}
		if pol.Name != "compact" && piggySaved > 0 && piggyFirst >= 0 && piggyFirst < toolFirst {
			combined := achieved + piggySaved
			combinedSaves := append(append([]entrySave(nil), toolSaves...), piggy.saves...)
			_, combinedKept := a.elisionInvalidation(live, piggyFirst, combined, env, combinedSaves)
			if !highPressure && !warmSweepWorthIt(combined, combinedKept, warmCacheRatio(a.model, lastCache), pol.WarmHorizonTurns) {
				piggySaved, piggyFirst, piggy = 0, -1, reasoningStripPlan{firstIdx: -1}
			}
		}
	}
	totalSaved := achieved + piggySaved
	if !force && achieved < pol.ElideMinTokens && spilledAged == 0 {
		return false, nil
	}
	if !shouldElide(achieved, pol.ElideMinTokens, force, a.model.HistoryBound()) && !(spilledAged > 0 && achieved > 0) {
		return false, nil
	}
	actualFirst := toolFirst
	if piggySaved > 0 && piggyFirst >= 0 && (actualFirst < 0 || piggyFirst < actualFirst) {
		actualFirst = piggyFirst
	}
	actualInvalidated, actualKept := 0, 0
	if actualFirst >= 0 {
		actualSaves := toolSaves
		if piggySaved > 0 {
			actualSaves = append(append([]entrySave(nil), toolSaves...), piggy.saves...)
		}
		actualInvalidated, actualKept = a.elisionInvalidation(live, actualFirst, totalSaved, env, actualSaves)
	}
	el := &session.Elision{IDs: ids, Tokens: totalSaved}
	if len(stubs) > 0 {
		el.Stubs = stubs
	}
	if piggySaved > 0 && piggy.targetID != "" {
		el.StripThinkingBeforeID = piggy.targetID
	}
	if _, err := a.append(session.Entry{Type: session.TypeElision, Elision: el}); err != nil {
		return false, err
	}
	a.logger().Info("elided", "results", len(ids), "saved", totalSaved, "spilled", len(stubs),
		"reasoning_tokens", piggySaved, "invalidated_est", actualInvalidated, "kept_suffix_est", actualKept,
		"cache_ratio", warmCacheRatio(a.model, lastCache), "cold", cold, "high_pressure", highPressure)
	a.mu.Lock()
	a.anchorValid = false
	a.rewriteSeq++
	a.batchesSinceWarmElide = 0
	a.lastElideSaved += totalSaved
	a.mu.Unlock()
	return true, nil
}

// firstLiveIdx returns the earliest live index among ids, or -1.
func firstLiveIdx(live []compact.Entry, ids []string) int {
	byID := make(map[string]int, len(live))
	for i, e := range live {
		if e.ID == "" {
			continue
		}
		if _, seen := byID[e.ID]; !seen {
			byID[e.ID] = i
		}
	}
	first := -1
	for _, id := range ids {
		if at, ok := byID[id]; ok && (first < 0 || at < first) {
			first = at
		}
	}
	return first
}

// thinkingCharsOnWire is one thinking block's character cost on the wire for
// the route: the reasoning text on completions/anthropic, the opaque
// encrypted payload (Signature) on openai-responses when present. A block
// stamped with another model is not wire thinking: TransformHistory drops or
// converts it, so it counts 0 here.
func thinkingCharsOnWire(c llm.ContentBlock, m provider.Model) int {
	if c.Type != llm.BlockThinking || c.Model != m.Qualified() {
		return 0
	}
	if (m.Protocol == "openai-responses" || c.Redacted) && c.Signature != "" {
		return len(c.Signature)
	}
	return len(c.Text)
}

// liveThinkingTokens is the wire-replayed thinking volume across the live
// window at the session ratio: 0 on routes whose adapter drops BlockThinking
// (non-ReplayReasoning completions), and only entries not already hidden by
// a persisted strip boundary (stripped ids). Text counts on
// completions/anthropic; the encrypted payload counts on openai-responses
// when present (§14.2).
func liveThinkingTokens(live []compact.Entry, m provider.Model, cpt float64, stripped map[string]bool) int {
	if !m.ReplaysThinkingOnWire() {
		return 0
	}
	if cpt <= 0 {
		cpt = 4
	}
	chars := 0
	for _, e := range live {
		if e.Msg == nil || e.Msg.Role != llm.RoleAssistant {
			continue
		}
		if e.ID != "" && stripped[e.ID] {
			continue
		}
		for _, c := range e.Msg.Content {
			chars += thinkingCharsOnWire(c, m)
		}
	}
	if chars == 0 {
		return 0
	}
	return compact.TokensAt(chars, cpt)
}

// liveAssistant is one assistant message entry in the live window with its
// live index.
type liveAssistant struct {
	idx int
	e   compact.Entry
}

func liveAssistants(live []compact.Entry) []liveAssistant {
	var out []liveAssistant
	for i, e := range live {
		if e.Kind == compact.KindAssistant && e.Msg != nil && e.Msg.Role == llm.RoleAssistant {
			out = append(out, liveAssistant{idx: i, e: e})
		}
	}
	return out
}

// strippedThinkingIDs is the set of assistant message ids whose stored
// thinking the request view hides (a persisted StripThinkingBefore boundary,
// or a compaction's implicit strip when the route does not keep the tail's
// thinking).
func (a *Agent) strippedThinkingIDs() map[string]bool {
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	a.mu.Unlock()
	return session.StrippedThinkingIDs(entries, a.model.KeepsTailThinking())
}

// reasoningStripPlan is one planned standalone mid-loop thinking strip.
type reasoningStripPlan struct {
	targetID    string
	firstIdx    int         // live index of the earliest assistant whose thinking is newly hidden
	stripped    int         // S: thinking tokens newly hidden
	saves       []entrySave // per-assistant thinking savings by live index
	invalidated int         // I: cached suffix the mutation invalidates
	keptSuffix  int         // K: surviving suffix rebuilt uncached on turn +1
}

// planReasoningStrip plans hiding the on-wire thinking of every live
// assistant before the assistant `keep` turns from the end (the standalone
// sweep keeps the newest two, §14.2). Thinking already hidden by a persisted
// boundary is not counted again.
func (a *Agent) planReasoningStrip(live []compact.Entry, m provider.Model, stripped map[string]bool, keep int, cpt float64, prev compact.Prev) reasoningStripPlan {
	p := reasoningStripPlan{firstIdx: -1}
	if !m.ReplaysThinkingOnWire() {
		return p
	}
	if cpt <= 0 {
		cpt = 4
	}
	as := liveAssistants(live)
	if len(as) <= keep {
		return p
	}
	target := as[len(as)-keep]
	if target.e.ID == "" {
		return p
	}
	p.targetID = target.e.ID
	chars := 0
	for _, x := range as[:len(as)-keep] {
		if x.e.ID != "" && stripped[x.e.ID] {
			continue
		}
		c := 0
		for _, b := range x.e.Msg.Content {
			c += thinkingCharsOnWire(b, m)
		}
		if c == 0 {
			continue
		}
		if p.firstIdx < 0 {
			p.firstIdx = x.idx
		}
		chars += c
		if toks := compact.TokensAt(c, cpt); toks > 0 {
			p.saves = append(p.saves, entrySave{idx: x.idx, tokens: toks})
		}
	}
	if p.firstIdx < 0 || chars == 0 {
		return p
	}
	env := a.sweepEnv(prev)
	env.cpt = cpt
	env.replays = m.ReplaysThinkingOnWire()
	env.includeSig = m.Protocol == "openai-responses"
	env.supportsVision = m.SupportsVision
	env.stripped = stripped
	p.stripped = compact.TokensAt(chars, cpt)
	p.invalidated, p.keptSuffix = a.elisionInvalidation(live, p.firstIdx, p.stripped, env, p.saves)
	return p
}

// stripReasoning is the standalone reasoning-pressure sweep on a
// mid-loop-strip-safe ReplayReasoning route (§14.2): once the wire-replayed
// thinking reaches the profile's cap at the current context estimate, hide
// the thinking before assistant N − 2 when the same warm cache-amortization
// gate a planned sweep uses admits the rewrite (a cold cache uses the cold
// gate; compact and high pressure bypass the ROI check).
func (a *Agent) stripReasoning(pol compact.Policy, cold, warmCache, highPressure bool, ctxTok, lastCache int, live []compact.Entry, prev compact.Prev) error {
	if !a.model.ReplaysThinkingOnWire() || !a.model.MidLoopStripSafe() {
		return nil
	}
	capTok := pol.ReasoningCapAt(ctxTok)
	if capTok <= 0 {
		return nil
	}
	a.mu.Lock()
	cpt := a.charsPerToken
	a.mu.Unlock()
	if cpt <= 0 {
		cpt = 4
	}
	stripped := a.strippedThinkingIDs()
	if liveThinkingTokens(live, a.model, cpt, stripped) < capTok {
		return nil
	}
	plan := a.planReasoningStrip(live, a.model, stripped, 2, cpt, prev)
	if plan.stripped <= 0 || plan.targetID == "" {
		return nil
	}
	if warmCache {
		if plan.stripped < pol.AgedGateWarmAt(ctxTok) {
			return nil
		}
		if pol.Name != "compact" && !highPressure &&
			!warmSweepWorthIt(plan.stripped, plan.keptSuffix, warmCacheRatio(a.model, lastCache), pol.WarmHorizonTurns) {
			return nil
		}
	} else if plan.stripped < pol.AgedGateCold {
		return nil
	}
	if _, err := a.append(session.Entry{Type: session.TypeElision, Elision: &session.Elision{
		StripThinkingBeforeID: plan.targetID, Tokens: plan.stripped,
	}}); err != nil {
		return err
	}
	a.logger().Info("reasoning_stripped", "tokens", plan.stripped, "cap", capTok,
		"invalidated_est", plan.invalidated, "kept_suffix_est", plan.keptSuffix,
		"cache_ratio", warmCacheRatio(a.model, lastCache), "cold", cold, "high_pressure", highPressure)
	a.mu.Lock()
	a.anchorValid = false // the next request differs from what the anchor measured
	a.rewriteSeq++
	a.batchesSinceWarmElide = 0
	a.lastElideSaved += plan.stripped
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
	callInput := map[string]json.RawMessage{}
	var ids []string
	stubs := map[string]string{}
	saved := 0
	for _, e := range live {
		if e.Kind == compact.KindToolUse && e.Call != nil {
			callInput[e.Call.ID] = e.Call.Input
		}
		if e.Kind != compact.KindToolResult || e.Result == nil || e.Result.IsError || e.Elided {
			continue
		}
		var stub string
		if len(e.Result.Images) > 0 {
			// An image result needs no text spill: its factual image stub is
			// built from metadata alone (L-4), even with no writable SpillDir.
			stub = prunedImageStub(callInput[e.Result.CallID], e.Result.Images)
		} else {
			note, err := tools.Spill(a.opts.Env, "prune", e.Result.Content)
			if err != nil || note == "" {
				continue
			}
			stub = "[pruned: " + note + "]"
		}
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
	a.rewriteSeq++
	a.mu.Unlock()
	return nil
}
