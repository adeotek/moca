package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// Compacted reports a completed compaction (§6): the context estimate before
// and after, for the status line and the TUI's scrollback note. Reason names
// the trigger when it is not the ordinary trigger (e.g. "target 120k").
type Compacted struct {
	TokensBefore, TokensAfter int
	Reason                    string
}

func (Compacted) isEvent() {}

var (
	ErrNothingToCompact = errors.New("nothing to compact")
	errOverflow         = errors.New("context overflow")
	errContextCannotFit = errors.New("context cannot fit")
	// errSummarizerConfig marks a summarizer that cannot be used at all
	// (unknown cheap model): auto-compaction skips those instead of killing
	// a run the active model handles fine.
	errSummarizerConfig = errors.New("summarizer unavailable")
)

// minUsefulOutput is the smallest output budget a fitted request may carry;
// below it the plan returns contextCannotFit instead of a truncated answer.
const minUsefulOutput = 256

// summaryCooldowns are the escalating summarizer-failure cooldowns (index =
// a.summaryFails clamped at the last slot): a stalled summarizer falls back
// deterministically and is not retried on every turn.
var summaryCooldowns = [...]time.Duration{60 * time.Second, 300 * time.Second, 900 * time.Second}

func (a *Agent) armSummaryCooldown() {
	idx := a.summaryFails
	if idx > len(summaryCooldowns)-1 {
		idx = len(summaryCooldowns) - 1
	}
	a.summaryCooldownUntil = a.clock()().Add(summaryCooldowns[idx])
	if a.summaryFails < len(summaryCooldowns)-1 {
		a.summaryFails++
	}
}

// summarizerUnavailable reports whether a compaction failure is a
// configuration problem — the cheap model or its credential is unusable —
// rather than a stream failure. Auto-compaction skips these; only the
// overflow path (which must compact or fail) surfaces them.
func summarizerUnavailable(err error) bool {
	var ee *config.EnvError
	return errors.As(err, &ee) || errors.Is(err, errSummarizerConfig)
}

// Budget is the current model's token budget (§14.1).
func (a *Agent) Budget() compact.Budget {
	c := a.opts.Config.Context
	return compact.NewBudget(a.model.ContextWindow, c.MaxWindow(), c.CompactPercent(), c.ReserveTokens, c.KeepRecentTokens)
}

// Policy is the current model/config context-hygiene strategy (§14.2).
func (a *Agent) Policy() compact.Policy {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.policyForLocked(a.contextProfileLocked())
}

// policyForLocked resolves the policy one profile would choose for the
// active model/config pair; the caller holds a.mu. The trigger comes from the
// resolved budget so a custom context.compactAtPercent decides whether a
// soft target sits below it.
func (a *Agent) policyForLocked(profile string) compact.Policy {
	c := a.opts.Config.Context
	b := a.Budget()
	return compact.ResolvePolicy(profile, b.Effective, a.model.Cost.CacheRead, b.KeepRecent, c.Target(), b.Trigger())
}

// syncToolCaps pushes the policy's window-scaled tool caps into the tool env
// (§14.2): the compact profile scales read/shell/web/mcp caps down. Called at
// startup and on every /model or /hard switch.
func (a *Agent) syncToolCaps() {
	if a.opts.Env == nil {
		return
	}
	pol := a.Policy()
	a.opts.Env.MaxResultBytes = pol.MaxToolResultBytes
	a.opts.Env.ReadDefaultLines = pol.ReadDefaultLines
	a.opts.Env.SupportsVision = a.model.SupportsVision
}

// liveEntries returns the transcript entries after the latest compaction's
// first kept entry, as compact entries, plus the previous compaction state.
func (a *Agent) liveEntries() ([]compact.Entry, compact.Prev) {
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	a.mu.Unlock()
	var prev compact.Prev
	start := 0
	if c, idx := session.LatestCompaction(entries); c != nil {
		st := fromSessionSummaryState(c.SummaryState)
		if c.SummaryState == nil { // pre-SummaryState compactions: carry their file lists
			st.ReadFiles, st.ModifiedFiles = c.ReadFiles, c.ModifiedFiles
		}
		prev = compact.Prev{Summary: c.Summary, Read: c.ReadFiles, Modified: c.ModifiedFiles, State: st}
		found := false
		if c.FirstKeptEntryID == "" {
			// An --all compaction keeps nothing: the live window starts after
			// the compaction entry itself (§14.2).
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
			// The kept boundary is gone (trimmed file): resume from the
			// compaction entry itself, as session.Messages does, instead of
			// re-serializing already-summarized history.
			start = idx
		}
	}
	var out []compact.Entry
	elided := session.ElidedIDs(entries)
	stubs := session.ElidedStubs(entries)
	trims := session.Trims(entries)
	for _, e := range entries[start:] {
		switch e.Type {
		case session.TypeMessage:
			k := compact.KindUser
			if e.Message.Role == llm.RoleAssistant {
				k = compact.KindAssistant
			}
			msg := e.Message
			if k == compact.KindUser {
				if t, ok := trims[e.ID]; ok {
					m := *e.Message
					m.Content = make([]llm.ContentBlock, 0, len(e.Message.Content))
					for _, c := range e.Message.Content {
						if c.Type == llm.BlockText {
							c.Text = session.ApplyTrim(c.Text, t)
						}
						m.Content = append(m.Content, c)
					}
					msg = &m
				}
			}
			out = append(out, compact.Entry{ID: e.ID, Kind: k, Msg: msg})
		case session.TypeToolUse:
			c := e.ToolUse.Call
			out = append(out, compact.Entry{ID: e.ID, Kind: compact.KindToolUse, Call: &c})
		case session.TypeToolResult:
			r := e.ToolResult
			isElided := elided[e.ID] || stubs[e.ID] != ""
			if isElided {
				stub := *r
				stub.Content = session.ElidedStub
				stub.Images = nil
				if s, ok := stubs[e.ID]; ok {
					stub.Content = s
				}
				r = &stub
			} else if t, ok := trims[e.ID]; ok {
				trimmed := *r
				trimmed.Content = session.ApplyTrim(r.Content, t)
				r = &trimmed
			}
			// A text-only active route strips Images in the adapter, so they
			// are not on the wire and must not be priced by any downstream
			// estimate (aged/stale/fold/cut/largestEntries): drop them at the
			// one choke point every live estimate reads (M-3).
			if !a.model.SupportsVision && len(r.Images) > 0 {
				noImg := *r
				noImg.Images = nil
				r = &noImg
			}
			out = append(out, compact.Entry{ID: e.ID, Kind: compact.KindToolResult, Result: r, Elided: isElided})
		}
	}
	return out, prev
}

// summarizer returns the summary function over the configured
// context.summaryModel, else the configured `model` (not the /hard model),
// falling back to the active model when that choice is unusable. The summary
// request carries no tools, minimal effort and no cache writes — a one-off
// prompt (§14.1).
func (a *Agent) summarizer() (compact.Summarizer, int, provider.Model, error) {
	q := a.opts.Config.Context.SummaryModel
	if q == "" {
		q = a.opts.Config.Model
	}
	var (
		m   provider.Model
		ad  provider.Adapter
		err error
	)
	if cerr := a.opts.Providers.CheckCredential(q); cerr != nil {
		err = cerr
	} else {
		m, ad, err = a.opts.Providers.Resolve(q)
	}
	if err != nil {
		m, ad = a.model, a.adapter
		if !a.summaryFallbackWarned {
			a.summaryFallbackWarned = true
			a.emit(Warning{Text: fmt.Sprintf("summary model %s is unavailable (%v); using the active model %s", q, err, a.model.Qualified())})
		}
	}
	maxTok := min(4096, m.MaxOutput)
	// 3 chars per token, not the estimator's 4: code, JSON and non-Latin text
	// run denser, and the summary request must fit the window.
	capChars := max(0, (m.ContextWindow-maxTok-len(compact.SummarySystem)/4-512)*3)
	stream := func(ctx context.Context, system, user string) (llm.Response, error) {
		return ad.Stream(ctx, llm.Request{Model: m.ID, System: system, MaxTokens: maxTok,
			Effort: m.ClampEffort(llm.EffortMinimal), NoCacheWrite: true, Temperature: m.Temperature,
			Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: user}}}}},
			func(llm.Event) {})
	}
	fn := func(ctx context.Context, system, user string) (string, llm.Usage, error) {
		resp, err := stream(ctx, system, user)
		if errors.Is(err, provider.ErrContextOverflow) && len(user) > 1 {
			// The cap is only an estimate: if the summarizer still overflows,
			// keep the newer half of the payload and try once more.
			resp, err = stream(ctx, system, compact.CapChars(user, len(user)/2))
		}
		if err != nil {
			return "", resp.Usage, err
		}
		return llm.TextOf(resp.Message), resp.Usage, nil
	}
	return fn, capChars, m, nil
}

// CompactOpts tunes one compaction call (§14.2).
type CompactOpts struct {
	// All summarizes the entire live window and keeps nothing: the summary is
	// the whole rebuilt context.
	All bool
	// Focus is a user focus instruction passed to the summarizer.
	Focus string
	// Reason names a non-default trigger (e.g. "target 120k"); it rides the
	// Compacted event so the TUI note says why the compaction happened.
	Reason string
}

// ParseCompactArgs parses a /compact argument string ("[--all] [focus...]")
// into CompactOpts (§14.2). The TUI and ACP share this one parser so the
// surfaces agree: a first whitespace-delimited token "--all" sets All and the
// rest becomes Focus; otherwise the whole trimmed text is Focus.
func ParseCompactArgs(args string) CompactOpts {
	s := strings.TrimSpace(args)
	if s == "" {
		return CompactOpts{}
	}
	if rest, ok := strings.CutPrefix(s, "--all"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n' || rest[0] == '\r') {
		return CompactOpts{All: true, Focus: strings.TrimSpace(rest)}
	}
	return CompactOpts{Focus: s}
}

// Compact is the manual (/compact) and automatic (threshold, overflow) path:
// it summarizes the live window's older history into a compaction entry and
// returns ErrNothingToCompact when there is nothing older than keepRecent.
func (a *Agent) Compact(ctx context.Context) error {
	return a.CompactWithOptions(ctx, CompactOpts{})
}

// CompactWithOptions is Compact with the /compact options (§14.2). Nothing is
// mutated before the compaction is committed: a summarizer failure or
// ErrNothingToCompact leaves the transcript and the accumulated PrunedTokens
// telemetry untouched. Superseded and aged results are elided only after the
// compaction entry is appended (H-2); those savings accrue to the next
// compaction's PrunedTokens.
func (a *Agent) CompactWithOptions(ctx context.Context, o CompactOpts) error {
	live, prev := a.liveEntries()
	a.applyGoalState(&prev.State)
	sum, capChars, cheap, err := a.summarizer()
	if err != nil {
		return err
	}
	before := a.ContextTokens()
	r, ok, err := compact.CompactWith(ctx, live, prev, a.Budget().KeepRecent, capChars, sum, compact.Options{All: o.All, Focus: o.Focus})
	if err != nil {
		a.recordFailedCompaction(r.Usage, cheap, err)
		return fmt.Errorf("compaction failed: %w", err)
	}
	if !ok {
		return ErrNothingToCompact
	}
	u := r.Usage
	cost := cheap.CostOf(u)
	after := a.projectedCompactionTokens(r.Summary, r.FirstKept)
	pruned := a.takeElideSaved()
	st := r.State
	if _, err := a.append(session.Entry{Type: session.TypeCompaction, Usage: &u, Cost: cost, Compaction: &session.Compaction{
		Summary: r.Summary, FirstKeptEntryID: r.FirstKept, TokensBefore: before, TokensAfter: after, Usage: u,
		ReadFiles: r.Read, ModifiedFiles: r.Modified, SummaryState: toSessionSummaryState(st),
		PrunedTokens: pruned, SummaryTokens: compact.Tokens(len(r.Summary))}}); err != nil {
		a.mu.Lock()
		a.lastElideSaved += pruned
		a.mu.Unlock()
		return err
	}
	a.markPriorThinkingStrip()
	// The summary's own usage counts towards session totals (the entry above
	// restores them on resume). The estimate anchor is dropped: the rebuilt
	// request differs from everything the anchor measured.
	a.mu.Lock()
	a.usage, a.cost = a.usage.Add(u), a.cost+cost
	a.anchorValid = false
	a.rewriteSeq++
	a.batchesSinceWarmElide = 0
	a.mu.Unlock()
	// The cache is reset by this compaction anyway: prune superseded and older
	// completed results (with verified spill pointers) now that the entry is
	// committed. Their savings accumulate into the next compaction's
	// PrunedTokens, like compactDeterministic's post-compaction elide.
	if err := a.elide(true); err != nil {
		return err
	}
	a.summaryFails, a.summaryCooldownUntil = 0, time.Time{}
	// Reported after the post-compaction elide and thinking-strip marker so
	// the TUI/ACP see the actual next-request size, matching compactDeterministic.
	a.emit(Compacted{TokensBefore: before, TokensAfter: a.ContextTokens(), Reason: o.Reason})
	return nil
}

// takeElideSaved returns and resets the tokens elided/folded since the last
// compaction (Compaction.PrunedTokens telemetry).
func (a *Agent) takeElideSaved() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := a.lastElideSaved
	a.lastElideSaved = 0
	return n
}

// projectedCompactionTokens estimates the next request after a compaction
// with this summary and kept boundary would be appended, using the same
// chars-per-token math as ContextTokens (§6).
func (a *Agent) projectedCompactionTokens(summary, firstKept string) int {
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	cpt := a.charsPerToken
	qual := a.model.Qualified()
	a.mu.Unlock()
	if cpt <= 0 {
		cpt = 4
	}
	probe := append(entries, session.Entry{ID: "\x00compaction-probe", Type: session.TypeCompaction,
		Compaction: &session.Compaction{Summary: summary, FirstKeptEntryID: firstKept}})
	msgs := session.MessagesRequest(probe, nil, a.model.KeepsTailThinking())
	return compact.RequestTokensOnWire(a.opts.System, a.opts.Tools.Specs(),
		TransformHistory(msgs, qual), cpt, a.model.ReplaysThinkingOnWire(),
		a.model.Protocol == "openai-responses", a.model.SupportsVision)
}

// applyGoalState copies the session's current goal into st: an active or
// paused goal is named, while an absent or finished (complete/cleared) goal
// clears it so a stale goal never carries across compactions. Called before
// the state is built so the model-facing <session-state> block and the
// persisted SummaryState agree.
func (a *Agent) applyGoalState(st *compact.State) {
	st.GoalID, st.GoalStatus = "", ""
	if g, ok := a.Goal(); ok && g.Status != session.GoalComplete && g.Status != session.GoalCleared {
		st.GoalID, st.GoalStatus = g.ID, string(g.Status)
	}
}

// markPriorThinkingStrip persists the StripThinkingBeforeID boundary after a
// compaction on a non-HistoryBound ReplayReasoning route (§14.2): completed
// turns before the active turn drop their reasoning_content, while the active
// tool-call chain keeps its own. When no turn is active (compaction between
// turns), the marker is a self-boundary so the kept tail's completed turns
// drop their thinking too. The marker is one append-only elision entry, so
// later warm requests stay byte-identical.
func (a *Agent) markPriorThinkingStrip() {
	if a.model.Protocol != "openai-completions" || !a.model.ReplaysThinkingOnWire() || a.model.HistoryBound() {
		return
	}
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	a.mu.Unlock()
	start := liveWindowStart(entries)
	if start >= len(entries) {
		return
	}
	el := &session.Elision{}
	turns := foldTurnsOf(entries, start)
	if len(turns) == 0 {
		// The kept tail begins mid-turn (the cut split a turn whose user
		// prompt was summarized) or holds no user turn. A mid-turn tail with
		// an open tool call after its last assistant message is the active
		// chain: boundary at the tail start, stripping nothing. A tail with
		// no open tool call is a completed fragment, so the self-boundary
		// strips its thinking.
		lastAssistant := -1
		for i := start; i < len(entries); i++ {
			e := entries[i]
			if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == llm.RoleAssistant {
				lastAssistant = i
			}
		}
		openTool := false
		for i := max(start, lastAssistant+1); i < len(entries); i++ {
			if entries[i].Type == session.TypeToolUse {
				openTool = true
				break
			}
		}
		if openTool {
			id := entries[start].ID
			if id == "" {
				return
			}
			el.StripThinkingBeforeID = id
		} else {
			el.StripThinkingUpToSelf = true
		}
	} else {
		last := turns[len(turns)-1]
		if !last.complete {
			id := entries[last.start].ID
			if id == "" {
				return
			}
			el.StripThinkingBeforeID = id
		} else {
			el.StripThinkingUpToSelf = true
		}
	}
	if _, err := a.append(session.Entry{Type: session.TypeElision, Elision: el}); err != nil {
		a.logger().Debug("thinking-strip marker not persisted", "err", err)
	}
}

// autoCompact runs one automatic compaction with the shared failure handling:
// a success clears the failure cooldown, an unavailable summarizer warns, an
// internal failure arms the escalating cooldown and falls back deterministically
// (M-3), and a cancelled context surfaces the cancellation.
func (a *Agent) autoCompact(ctx context.Context, o CompactOpts) error {
	if !a.summaryCooldownUntil.IsZero() && a.clock()().Before(a.summaryCooldownUntil) {
		slog.Debug("auto-compaction skipped: summary cooldown active", "until", a.summaryCooldownUntil)
		return nil
	}
	err := a.CompactWithOptions(ctx, o)
	switch {
	case err == nil, errors.Is(err, ErrNothingToCompact):
		a.summaryFails, a.summaryCooldownUntil = 0, time.Time{}
	case summarizerUnavailable(err):
		a.emit(Warning{Text: "auto-compaction skipped: " + err.Error()})
	// Only the run's own context ending aborts the turn. An internal
	// timeout inside Compact (an OAuth refresh's 30 s budget, a
	// per-request client deadline) is a summarizer failure: arm the
	// cooldown and fall back deterministically instead (M-3).
	case ctx.Err() != nil:
		return err
	default:
		a.armSummaryCooldown()
		a.emit(Warning{Text: "auto-compaction failed (falling back if needed): " + err.Error()})
	}
	return nil
}

// softTargetWarmDeferred reports whether the SoftTarget LLM compaction must
// be skipped: on a warm high-discount route (R >= 10) the soft target is a
// working-set preference, not real pressure while the request is below the
// compaction trigger, so compacting to it — or dropping into compaction at
// 80% of the trigger — would pay a summary plus an R×-priced rebuild to shave
// cheaply cached tokens (~$0.00009/turn at 50×). A cold cache, an
// unpriced/cheap route (R < 10), a profile without a warm horizon (compact)
// or a budget without a trigger keep the escalation.
func (a *Agent) softTargetWarmDeferred(b compact.Budget, pol compact.Policy) bool {
	if b.Trigger() <= 0 || !a.warmCacheNow() {
		return false
	}
	a.mu.Lock()
	lastCache := a.lastCacheTokens
	a.mu.Unlock()
	return a.isWarmHighDiscount(pol, lastCache)
}

// softTargetWarmDeferredLocked is softTargetWarmDeferred for callers already
// holding a.mu (Status).
func (a *Agent) softTargetWarmDeferredLocked(b compact.Budget, pol compact.Policy) bool {
	if b.Trigger() <= 0 || !a.warmCacheLocked() {
		return false
	}
	return a.isWarmHighDiscount(pol, a.lastCacheTokens)
}

// foldAndPruneToTarget is the SoftTarget escalation's deterministic step
// (§3.4): fold completed turns, then force the stale/aged prune, until the
// estimate drops below the target or nothing more is eligible. The forced
// sweep is evaluated through the same effective preview elideSweep runs (tool
// results + any attached piggybacked thinking strip): when even that preview
// cannot bring the estimate to the target, the forced elision is skipped so
// prepareRequest pays one clean compaction instead of an elide-then-compact
// sawtooth; when it can (leaving the post-saving estimate above 80% of the
// target) the warm amortization ROI must still pass — a cold or resumed cache
// is already forfeit, so the guard does not apply there (M-2). A rewrite this
// preflight already made (an earlier sweep/fold, tracked by rewriteSeq)
// forfeited the cache too: the ROI guard measures a cache that no longer
// exists and must not block the free forced prune. Genuine window pressure
// (>= 80% of the trigger) disables the high-discount override: a fold + prune
// that reaches 80% of the target avoids the imminent LLM compaction and its
// full cache bust, so it must not be refused for failing warmSweepWorthIt
// (H-3). A saving too small to clear 80% of the target still runs the ROI
// guard, since compaction follows either way (M-2).
func (a *Agent) foldAndPruneToTarget(pol compact.Policy, seq uint64, b compact.Budget) {
	if a.model.HistoryBound() {
		return
	}
	est := a.ContextTokens()
	if est <= pol.SoftTarget {
		return
	}
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	cpt := a.charsPerToken
	a.mu.Unlock()
	if cpt <= 0 {
		cpt = 4
	}
	live, prev := a.liveEntries()
	fp := a.planFoldTurns(entries, 1, false, true, live, cpt)
	pv := a.previewSweep(live, prev, pol)
	if fp.saved <= 0 && pv.saved <= 0 {
		return
	}
	// Combine the fold preview with the post-fold sweep, dropping sweep
	// savings on entries the fold already stubs or strips (H-2).
	foldIdx := make(map[int]bool, len(fp.saves))
	for _, s := range fp.saves {
		foldIdx[s.idx] = true
	}
	combinedSaves := append([]entrySave(nil), fp.saves...)
	for _, s := range pv.saves {
		if !foldIdx[s.idx] {
			combinedSaves = append(combinedSaves, s)
		}
	}
	combinedSaved := 0
	combinedFirst := -1
	for _, s := range combinedSaves {
		combinedSaved += s.tokens
		if combinedFirst < 0 || s.idx < combinedFirst {
			combinedFirst = s.idx
		}
	}
	if combinedSaved <= 0 || est-combinedSaved > pol.SoftTarget {
		return
	}
	windowPressure := b.Trigger() > 0 && est >= b.Trigger()*80/100
	reachesMost := est-combinedSaved <= pol.SoftTarget*80/100
	if a.rewriteSeqUnchanged(seq) && a.warmCacheNow() {
		env := a.sweepEnv(prev)
		highDiscount := a.isWarmHighDiscount(pol, env.lastCache)
		// Genuine window pressure with a fold+prune that reaches 80% of the
		// target bypasses the ROI gate (H-3): the deterministic cut avoids
		// the imminent compaction. Every other warm pass on a high-discount
		// route must repay its cache rebuild, and a shallow cut below the
		// target always does (M-2).
		if !(windowPressure && reachesMost) && (highDiscount || !reachesMost) {
			_, kept := a.elisionInvalidation(live, combinedFirst, combinedSaved, env, combinedSaves)
			if !warmSweepWorthIt(combinedSaved, kept, warmCacheRatio(a.model, env.lastCache), pol.WarmHorizonTurns) {
				return
			}
		}
	}
	if fp.saved > 0 {
		_, _, _ = a.foldTurns(1, 0, false, true)
	}
	if pv.saved > 0 {
		_ = a.elide(true)
	}
}

// rewriteSeqUnchanged reports whether no in-place rewrite or model switch
// happened since seq (the preflight's starting point).
func (a *Agent) rewriteSeqUnchanged(seq uint64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.rewriteSeq == seq
}

// fmtTokensShort renders a token count the way the status bar's target
// segment does (120000 -> "120k") for the Compacted reason.
func fmtTokensShort(n int) string {
	switch {
	case n >= 1_000_000 && n%1_000_000 == 0:
		return strconv.Itoa(n/1_000_000) + "M"
	case n >= 1000 && n%1000 == 0:
		return strconv.Itoa(n/1000) + "k"
	case n >= 1000:
		return strconv.Itoa((n+500)/1000) + "k"
	}
	return strconv.Itoa(n)
}

// recordFailedCompaction books the tokens a failed summary spent (e.g. the
// first of two split-turn calls): they were billed, so totals and the session
// file (which restores totals on resume) must show them.
func (a *Agent) recordFailedCompaction(u llm.Usage, cheap provider.Model, cause error) {
	if u == (llm.Usage{}) {
		return
	}
	cost := cheap.CostOf(u)
	if _, err := a.append(session.Entry{Type: session.TypeError, Usage: &u, Cost: cost,
		Error: &session.ErrorInfo{Message: "compaction failed: " + cause.Error()}}); err != nil {
		return
	}
	a.mu.Lock()
	a.usage, a.cost = a.usage.Add(u), a.cost+cost
	a.mu.Unlock()
}

// prepareRequest is the one work-request preflight (§14.1): measure the next
// request, compact once when above the operating trigger, then enforce the hard
// ceiling and fit the output budget. allowCompact is false for the immediate
// retry after an overflow compaction, where a second compaction would be a
// loop; the ceiling is still enforced.
func (a *Agent) prepareRequest(ctx context.Context, allowCompact bool) error {
	a.preflightMaxTokens = 0
	b := a.Budget()
	if b.Effective < 4096 {
		return fmt.Errorf("%w: effective window %d is below the 4096-token minimum", errContextCannotFit, b.Effective)
	}
	if err := a.trimOversizedPrompt(b); err != nil {
		return err
	}
	a.mu.Lock()
	seq := a.rewriteSeq
	a.mu.Unlock()
	if err := a.elide(false); err != nil {
		return err
	}
	est := a.ContextTokens()
	// SoftTarget escalation (§3.4): below the compaction trigger but above the
	// balanced profile's target, reduce deterministically first (fold + force
	// prune) and compact with a reason only if that cannot reach the target.
	// HistoryBound routes skip the in-place step and compact directly.
	pol := a.Policy()
	if pol.SoftTarget > 0 && est > pol.SoftTarget && !b.Over(est) {
		if !a.model.HistoryBound() {
			a.foldAndPruneToTarget(pol, seq, b)
			est = a.ContextTokens()
		}
		// On a warm high-discount route the soft target is a working-set
		// preference, not pressure: foldAndPruneToTarget already required a
		// profitable sweep there (warmSweepWorthIt), and once the deterministic
		// reduction cannot reach the target, compacting to it would pay a
		// summary plus an R×-priced rebuild to shave cheaply cached tokens.
		// Wait for genuine window pressure instead.
		if est > pol.SoftTarget && allowCompact && !a.softTargetWarmDeferred(b, pol) {
			if err := a.autoCompact(ctx, CompactOpts{Reason: fmt.Sprintf("target %s", fmtTokensShort(pol.SoftTarget))}); err != nil {
				return err
			}
			est = a.ContextTokens()
		}
	}
	if !b.Over(est) {
		return a.prepareOutput(est, b)
	}
	if allowCompact {
		if err := a.autoCompact(ctx, CompactOpts{}); err != nil {
			return err
		}
		est = a.ContextTokens()
	}
	if est > b.Ceiling() {
		// No summarizer (or no useful summary) left the request over the hard
		// ceiling: P0a still ships a deterministic reduction floor. It never
		// calls a model; it replaces the older span with a bounded recap.
		if allowCompact {
			if derr := a.compactDeterministic(); derr == nil {
				est = a.ContextTokens()
			}
		}
	}
	if est > b.Ceiling() {
		// Last resort before the fixed-overhead exception: prune even the
		// protected working set with verified spill pointers, and allow
		// trimming already-sent oversized user prompts if still over ceiling.
		if err := a.pruneProtected(); err != nil {
			return err
		}
		est = a.ContextTokens()
	}
	if est > b.Ceiling() {
		if err := a.trimOversizedPrompts(b, false); err != nil {
			return err
		}
		est = a.ContextTokens()
	}
	if est > b.Ceiling() {
		// The fixed-overhead exception: only when the fixed system + tool
		// schemas alone already exceed the ceiling and no reducible history
		// remains. Mutable history cannot declare itself fixed.
		if ovh := a.fixedOverhead(est); ovh >= b.Ceiling() {
			if err := a.prepareOutput(est, b); err != nil {
				return err
			}
			if !a.warnedFixedOverhead {
				a.warnedFixedOverhead = true
				a.emit(Warning{Text: fmt.Sprintf("fixed context overhead is %dk tokens (system prompt + tools), already above the %dk ceiling; continuing with %dk of history",
					ovh/1000, b.Ceiling()/1000, max(0, est-ovh)/1000)})
			}
			return nil
		}
		return a.cannotFit(est, b)
	}
	if err := a.prepareOutput(est, b); err != nil {
		return err
	}
	if est > b.Trigger() && !a.pressureWarned {
		a.pressureWarned = true
		a.emit(ContextPressure{Input: est, Threshold: b.Trigger(), Ceiling: b.Ceiling()})
	}
	return nil
}

// trimOversizedPrompt bounds oversized unsent user prompts in the live window:
// when any untrimmed unsent user message (after the last assistant turn) exceeds
// min(Effective/4, 32K) estimated tokens, its full text is spilled and a Trim
// record makes the request carry a head/tail window. Already-sent user messages
// are left untouched during normal preflight so downward charsPerToken
// calibration never breaks HistoryBound() prefix binding or prompt caching;
// they are only trimmed as a last resort when over the hard ceiling.
func (a *Agent) trimOversizedPrompt(b compact.Budget) error {
	return a.trimOversizedPrompts(b, true)
}

func (a *Agent) trimOversizedPrompts(b compact.Budget, unsentOnly bool) error {
	if a.opts.Env == nil {
		return nil
	}
	budgetTokens := min(b.Effective/4, 32_000)
	if budgetTokens < 1 {
		return nil
	}
	type candidate struct {
		id, text string
	}
	a.mu.Lock()
	cpt := a.charsPerToken
	if cpt <= 0 {
		cpt = 4
	}
	start := liveWindowStart(a.entries)
	if unsentOnly {
		for i := len(a.entries) - 1; i >= start; i-- {
			e := a.entries[i]
			if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == llm.RoleAssistant {
				start = i + 1
				break
			}
		}
	}
	trims := session.Trims(a.entries)
	var cands []candidate
	for i := start; i < len(a.entries); i++ {
		e := a.entries[i]
		if e.Type != session.TypeMessage || e.Message == nil || e.Message.Role != llm.RoleUser {
			continue
		}
		if _, ok := trims[e.ID]; ok {
			continue
		}
		var text strings.Builder
		for _, c := range e.Message.Content {
			if c.Type == llm.BlockText {
				text.WriteString(c.Text)
			}
		}
		if s := text.String(); s != "" && compact.TokensAt(len(s), cpt) > budgetTokens {
			cands = append(cands, candidate{id: e.ID, text: s})
		}
	}
	a.mu.Unlock()
	if len(cands) == 0 {
		return nil
	}
	// Conservative window: never assume more characters per token than the
	// session-calibrated ratio (and never more than the 3 used before
	// calibration existed), so the retained head/tail stays within budgetTokens.
	budgetBytes := int(float64(budgetTokens) * min(cpt, 3.0))
	head := budgetBytes * 6 / 10
	tail := budgetBytes - head
	trimmed := false
	defer func() {
		if trimmed {
			a.mu.Lock()
			a.anchorValid = false
			a.rewriteSeq++
			a.mu.Unlock()
		}
	}()
	for _, c := range cands {
		note, err := tools.Spill(a.opts.Env, "trim", c.text)
		if err != nil || note == "" {
			continue
		}
		path := spillPath(note)
		if path == "" {
			continue
		}
		if _, err := a.append(session.Entry{Type: session.TypeTrim, Trim: &session.Trim{
			IDs: []string{c.id}, Path: path, HeadBytes: head, TailBytes: tail,
			Notice: "[prompt trimmed to fit the context; full text saved to " + path + " — read it with offset/limit]",
		}}); err != nil {
			return err
		}
		trimmed = true
	}
	return nil
}

// spillPath extracts the path from tools.Spill's note.
func spillPath(note string) string {
	const marker = "saved to "
	i := strings.Index(note, marker)
	if i < 0 {
		return ""
	}
	p := note[i+len(marker):]
	if j := strings.Index(p, " — "); j >= 0 {
		p = p[:j]
	}
	return strings.TrimSpace(p)
}

// compactDeterministic is the P0a reduction floor: it replaces the older span
// with a bounded, model-free recap. It is used only when a summary is
// unavailable or did not get the request under the hard ceiling.
func (a *Agent) compactDeterministic() error {
	live, prev := a.liveEntries()
	a.applyGoalState(&prev.State)
	cut, _, ok := compact.FindCut(live, a.Budget().KeepRecent)
	if !ok {
		return ErrNothingToCompact
	}
	before := a.ContextTokens()
	var b strings.Builder
	b.WriteString("[deterministic compaction fallback: no model summary was available]\n")
	if prev.Summary != "" {
		b.WriteString("Previous summary:\n")
		b.WriteString(headRunes(prev.Summary, 4000))
		b.WriteString("\n")
	}
	b.WriteString(compact.Serialize(live[:cut]))
	recap := headRunes(b.String(), 12_000)
	// The tail of a long span often holds the exact failure the next turn
	// needs; keep the most recent error separately even when the head cap cut
	// it. It is still a persisted captured result, not a reconstructed one.
	for i := len(live[:cut]) - 1; i >= 0; i-- {
		if live[i].Kind == compact.KindToolResult && live[i].Result != nil && live[i].Result.IsError {
			recap += "\n[most recent error] " + headRunes(live[i].Result.Content, 1000)
			break
		}
	}
	st := compact.BuildState(live[:cut], prev.State)
	recap += "\n\n" + compact.FormatState(st)
	recap += fmt.Sprintf("\n[deterministic recap: %d entries replaced; exact detail may be recovered from the session transcript]", cut)
	span := 0
	for _, e := range live[:cut] {
		span += compact.EntryTokens(e)
	}
	recapTokens := compact.Tokens(len(recap))
	ceiling := a.Budget().Ceiling()
	projected := before - span + recapTokens
	if recapTokens >= span || projected > ceiling {
		// The recap would grow the request or still miss the hard ceiling;
		// do not persist a compaction that cannot help.
		return ErrNothingToCompact
	}
	after := a.projectedCompactionTokens(recap, live[cut].ID)
	pruned := a.takeElideSaved()
	if _, err := a.append(session.Entry{Type: session.TypeCompaction, Compaction: &session.Compaction{
		Summary: recap, FirstKeptEntryID: live[cut].ID, TokensBefore: before, TokensAfter: after,
		ReadFiles: st.ReadFiles, ModifiedFiles: st.ModifiedFiles, SummaryState: toSessionSummaryState(st),
		PrunedTokens: pruned, SummaryTokens: recapTokens, Fallback: true,
	}}); err != nil {
		return err
	}
	a.mu.Lock()
	a.anchorValid = false
	a.rewriteSeq++
	a.batchesSinceWarmElide = 0
	a.mu.Unlock()
	// A ReplayReasoning fallback is still a compaction boundary: persist the
	// thinking-strip marker (M-2), and run the post-compaction elide whose
	// savings belong to the next compaction's lastElideSaved. The emitted
	// TokensAfter is measured after both (the actual next-request size,
	// matching CompactWithOptions); the persisted Compaction.TokensAfter stays
	// the projected next-request estimate written on the entry.
	a.markPriorThinkingStrip()
	if err := a.elide(true); err != nil {
		return err
	}
	a.emit(Compacted{TokensBefore: before, TokensAfter: a.ContextTokens()})
	return nil
}

// toSessionSummaryState converts compact.State to the session wire shape (§14.2).
func toSessionSummaryState(st compact.State) *session.SummaryState {
	out := &session.SummaryState{
		GoalID: st.GoalID, GoalStatus: st.GoalStatus,
		ReadFiles: st.ReadFiles, ModifiedFiles: st.ModifiedFiles,
		Decisions: st.Decisions, Omitted: st.Omitted,
		Artifacts: st.Artifacts,
	}
	for _, c := range st.Constraints {
		out.Constraints = append(out.Constraints, session.ConstraintRef{EntryID: c.EntryID, Tokens: c.Tokens})
	}
	for _, r := range st.Reads {
		out.Reads = append(out.Reads, session.ReadWindow{Path: r.Path, Offset: r.Offset, Limit: r.Limit})
	}
	for _, c := range st.Commands {
		out.Commands = append(out.Commands, session.CommandState{Command: c.Command, Exit: c.Exit, Verified: c.Verified})
	}
	for _, e := range st.Errors {
		out.Errors = append(out.Errors, session.ErrorState{Tool: e.Tool, Text: e.Text, Artifact: e.Artifact, Command: e.Command})
	}
	return out
}

// fromSessionSummaryState converts the persisted state back for the next
// compaction so facts never decay across chained compactions (§14.2).
func fromSessionSummaryState(st *session.SummaryState) compact.State {
	if st == nil {
		return compact.State{}
	}
	out := compact.State{
		GoalID: st.GoalID, GoalStatus: st.GoalStatus,
		ReadFiles: st.ReadFiles, ModifiedFiles: st.ModifiedFiles,
		Decisions: st.Decisions, Omitted: st.Omitted,
		Artifacts: st.Artifacts,
	}
	for _, c := range st.Constraints {
		out.Constraints = append(out.Constraints, compact.ConstraintRef{EntryID: c.EntryID, Tokens: c.Tokens})
	}
	for _, r := range st.Reads {
		out.Reads = append(out.Reads, compact.ReadWindow{Path: r.Path, Offset: r.Offset, Limit: r.Limit})
	}
	for _, c := range st.Commands {
		out.Commands = append(out.Commands, compact.CommandState{Command: c.Command, Exit: c.Exit, Verified: c.Verified})
	}
	for _, e := range st.Errors {
		out.Errors = append(out.Errors, compact.ErrorState{Tool: e.Tool, Text: e.Text, Artifact: e.Artifact, Command: e.Command})
	}
	return out
}

// headRunes returns at most n runes of s, never splitting a UTF-8 sequence.
func headRunes(s string, n int) string {
	if n <= 0 || s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// prepareOutput caps the next request's max_tokens at the room the effective
// window actually leaves. Below minUsefulOutput the request cannot fit.
func (a *Agent) prepareOutput(est int, b compact.Budget) error {
	a.preflightMaxTokens = 0
	want := a.turnMaxTokens()
	floor := minUsefulOutput
	if want < floor {
		floor = want
	}
	room := b.Effective - est
	if room < floor {
		return a.cannotFit(est, b)
	}
	if want > room {
		a.preflightMaxTokens = room
	}
	return nil
}

// historyTokens estimates the mutable conversation history tokens (including
// any prior compaction summary and request envelopes) using the same
// chars-per-token ratio as contextTokensLocked.
func (a *Agent) historyTokens() int {
	a.mu.Lock()
	cpt := a.charsPerToken
	msgs := a.messagesLocked()
	qual := a.model.Qualified()
	a.mu.Unlock()
	if cpt <= 0 {
		cpt = 4
	}
	chars, imgs := 0, 0
	for _, m := range TransformHistory(msgs, qual) {
		chars += compact.MessageTextCharsOnWire(m, a.model.ReplaysThinkingOnWire(), a.model.Protocol == "openai-responses")
		imgs += compact.MessageImageTokens(m, a.model.SupportsVision)
	}
	return compact.TokensAt(chars, cpt) + imgs
}

// fixedOverhead estimates the part of the request that no history reduction can
// remove: stored system blocks, tool schemas and request framing.
func (a *Agent) fixedOverhead(est int) int {
	return max(0, est-a.historyTokens())
}

func (a *Agent) cannotFit(est int, b compact.Budget) error {
	return fmt.Errorf("%w: %d input tokens > %d ceiling (trigger %d, effective window %d); largest entries: %s%s",
		errContextCannotFit, est, b.Ceiling(), b.Trigger(), b.Effective, a.largestEntries(3), a.fixedOverheadNote(est))
}

// fixedOverheadNote names the system-prompt + tool-schema overhead when it
// dominates the estimate: largestEntries then points at near-empty transcript
// entries, which would misattribute the overage to the history.
func (a *Agent) fixedOverheadNote(estimate int) string {
	if ovh := a.fixedOverhead(estimate); ovh > 0 && ovh >= estimate/4 {
		return fmt.Sprintf("; fixed overhead (system prompt + tools) ≈ %dk tokens", ovh/1000)
	}
	return ""
}

// largestEntries describes the n biggest live entries for the loop-guard
// error: "tool_result for read(path=…) ≈ 30k tokens".
func (a *Agent) largestEntries(n int) string {
	live, _ := a.liveEntries()
	calls := map[string]string{}
	for _, e := range live {
		if e.Kind == compact.KindToolUse {
			calls[e.Call.ID] = fmt.Sprintf("%s(%s)", e.Call.Name,
				strings.TrimSuffix(strings.TrimPrefix(string(e.Call.Input), "{"), "}"))
		}
	}
	slices.SortFunc(live, func(x, y compact.Entry) int { return compact.EntryTokens(y) - compact.EntryTokens(x) })
	var parts []string
	for _, e := range live[:min(n, len(live))] {
		label := map[compact.Kind]string{compact.KindUser: "user message", compact.KindAssistant: "assistant message",
			compact.KindToolUse: "tool call", compact.KindToolResult: "tool_result"}[e.Kind]
		if e.Kind == compact.KindToolResult {
			label += " for " + calls[e.Result.CallID]
		}
		parts = append(parts, fmt.Sprintf("%s ≈ %dk tokens", label, compact.EntryTokens(e)/1000))
	}
	return strings.Join(parts, "; ")
}
