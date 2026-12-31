package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
)

// Small-window model (32K): reserve 8192, keepRecent 8192, trigger 24576 tokens.
const smallModel = `"m":{"contextWindow":32768,"maxOutputTokens":4096}`

// The config minimum window (16K): reserve 4096, keepRecent 4096, trigger
// 12288 — small enough that one big read busts it.
const minWindowModel = `"m":{"contextWindow":16384,"maxOutputTokens":4096}`

// A 200K window keeps 80K-char prompts inside the P3 trim budget, so the
// provider-overflow recovery tests still exercise the overflow path.
const bigWindowModel = `"m":{"contextWindow":200000,"maxOutputTokens":4096}`

// bigToolTurns scripts n shell turns each returning 2×10000 chars (~5000
// tokens); with smallModel the trigger (24576) fires exactly after the 5th
// batch. (The script server answers every agent request in order, including
// summary requests, so the follow-up turns must be planned with that.)
func bigToolTurns(n int) []string {
	var turns []string
	for i := range n {
		// Two 10000-char calls: each stays under the shell's 12K cap (no
		// overflow note), together they are the turn's ~5000 tokens.
		// Distinct byte counts keep every call unique: identical calls
		// would be elided as superseded (elision.go).
		half := func(n int) [2]string {
			return [2]string{"shell", fmt.Sprintf("{\"command\":\"head -c %d /dev/zero | tr '\\\\0' x\"}", n)}
		}
		turns = append(turns, toolTurn(half(10000+2*i), half(10001+2*i)))
	}
	return turns
}

// textTurnUsage is textTurn with an explicit usage report: tests use it to
// plant a chosen anchored estimate.
func textTurnUsage(text string, prompt, completion int) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d}}\n\ndata: [DONE]\n\n", b, prompt, completion)
}

func summaryBodies(s *scriptServer) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, b := range s.bodies {
		msgs, _ := b["messages"].([]any)
		if len(msgs) == 0 {
			continue
		}
		m0, _ := msgs[0].(map[string]any)
		if sys, _ := m0["content"].(string); strings.Contains(sys, "## Constraints & Preferences") {
			out = append(out, b)
		}
	}
	return out
}

func TestAutoCompactionShrinksContext(t *testing.T) {
	turns := bigToolTurns(5)
	turns = append(turns, textTurn("## Goal\nsummary"), textTurn("done"))
	s := newScript(t, turns...)
	a, _, evs := startTestWith(t, s, "", smallModel)
	a.opts.Config.Context.Profile = "full" // legacy gate assertions
	a.syncToolCaps()
	a.opts.Env.Commands = allowAll{}
	out, err := a.Run(context.Background(), "make output")
	if err != nil || out.Text != "done" {
		t.Fatal(out, err)
	}
	var comp *Compacted
	for _, e := range *evs {
		if c, ok := e.(Compacted); ok {
			comp = &c
		}
	}
	if comp == nil || comp.TokensAfter >= comp.TokensBefore {
		t.Fatalf("compaction must shrink context: %+v", comp)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	if len(session.Repair(entries, "")) != 0 {
		t.Fatal("no orphaned tool calls")
	}
	msgs := session.Messages(entries)
	if !strings.HasPrefix(msgs[0].Content[0].Text, "[Summary of earlier conversation]") {
		t.Fatal("request starts from the summary")
	}
	// The summary request: no tools, max_tokens ≤ 4096, one structured ask.
	sums := summaryBodies(s)
	if len(sums) != 1 || sums[0]["tools"] != nil {
		t.Fatalf("summary request shape: %v", sums)
	}
	if mt, _ := sums[0]["max_tokens"].(float64); mt == 0 || mt > 4096 {
		t.Fatalf("summary max_tokens: %v", sums[0]["max_tokens"])
	}
}

func TestProtectedPruneFitsAnOversizedEntry(t *testing.T) {
	s := newScript(t, toolTurn([2]string{"read", `{"path":"dist/app.min.js","limit":2000}`}), textTurn("## Goal\ns"), textTurn("never"))
	a, work, _ := startTestWith(t, s, "", minWindowModel)
	a.opts.Config.Context.Profile = "full" // legacy 50K read cap and ceiling path
	a.syncToolCaps()
	// One read of a big file is capped at 50K chars ≈ 12k tokens: larger
	// than keepRecent (4096) and, kept verbatim, still over the ceiling
	// (13107). The last-resort prune must spill it and keep the run alive.
	var sb strings.Builder
	for sb.Len() < 300_000 {
		sb.WriteString("const v000000000000000000000000 = 1;\n")
	}
	if err := os.MkdirAll(filepath.Join(work, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "dist", "app.min.js"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "x"); err != nil {
		t.Fatalf("last-resort prune must fit the request: %v", err)
	}
	var stubbed bool
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			for _, stub := range e.Elision.Stubs {
				if strings.Contains(stub, "pruned:") && strings.Contains(stub, "saved to") {
					stubbed = true
				}
			}
		}
	}
	if !stubbed {
		t.Fatal("the oversized read must be stubbed with a spill pointer")
	}
}

func TestOverflowCompactsAndRetriesOnce(t *testing.T) {
	overflow := "HTTP400:" + `{"error":{"code":"context_length_exceeded","message":"maximum context length"}}`
	// Requests: q-prompt, r-prompt, overflow; summary A (history), summary B
	// (split turn part), retry. 80K-char prompts put ~20k tokens per turn, so
	// the cut splits the turn (keepRecent 16384) and two summaries merge.
	s := newScript(t, textTurn("a1"), textTurn("a2"), overflow, textTurn("## Goal\ns"), textTurn("## Turn\ns"), textTurn("recovered"))
	a, _, _ := startTestWith(t, s, "", bigWindowModel)
	if _, err := a.Run(context.Background(), strings.Repeat("q", 80000)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), strings.Repeat("r", 80000)); err != nil {
		t.Fatal(err)
	}
	out, err := a.Run(context.Background(), "third")
	if err != nil || out.Text != "recovered" {
		t.Fatal(out, err)
	}
	if sums := summaryBodies(s); len(sums) != 2 {
		t.Fatalf("split-turn overflow recovery issues exactly two summaries, got %d", len(sums))
	}
	// Exactly-once: 2 runs × 1 turn + overflow turn + 2 summaries + 1 retry.
	if n := len(s.bodies); n != 6 {
		t.Fatalf("request count %d != 6: the compact-and-retry must fire exactly once", n)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	var comps, recovered int
	for _, e := range entries {
		if e.Type == session.TypeCompaction {
			comps++
		}
		if e.Type == session.TypeMessage && e.Message.Role == llm.RoleAssistant &&
			len(e.Message.Content) > 0 && e.Message.Content[0].Text == "recovered" {
			recovered++
		}
	}
	if comps != 1 || recovered != 1 {
		t.Fatalf("compactions=%d recovered=%d", comps, recovered)
	}
}

func TestOverflowRecoveryFailsWithoutHistory(t *testing.T) {
	overflow := "HTTP400:" + `{"error":{"code":"context_length_exceeded","message":"maximum context length"}}`
	s := newScript(t, overflow, textTurn("unused"))
	a, _, _ := startTestWith(t, s, "", "")
	_, err := a.Run(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "context") {
		t.Fatalf("overflow with nothing to compact must surface the original error: %v", err)
	}
	// Nothing was persisted beyond the user prompt: no error entry, no
	// compaction entry, no assistant response.
	entries, _ := session.ReadFile(a.Session().Path())
	if len(entries) != 2 || entries[1].Type != session.TypeMessage {
		t.Fatalf("nothing but the prompt must be persisted: %d entries", len(entries))
	}
}

func TestManualCompactNothing(t *testing.T) {
	s := newScript(t, textTurn("hi"))
	a, _, _ := startTestWith(t, s, "", "")
	a.Run(context.Background(), "hello")
	n := len(s.bodies)
	if err := a.Compact(context.Background()); err != ErrNothingToCompact || len(s.bodies) != n {
		t.Fatal(err)
	}
}

// A configured summary model whose credential is missing must not kill a run
// the active model handles fine: the summarizer falls back to the active model
// with one warning and still compacts.
func TestAutoCompactionFallsBackToActiveModel(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MOCA_T_KEY", "k")   // working provider
	t.Setenv("MOCA_T_BROKEN", "") // missing key for the configured summary model
	s := newScript(t, append(bigToolTurns(5), textTurn("## Goal\ns"), textTurn("done"))...)
	cfg, err := config.Parse([]byte(fmt.Sprintf(`{"model":"broken/x","context":{"maxSteps":40},
		"providers":{
		  "fake":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768,"maxOutputTokens":4096}}},
		  "broken":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_BROKEN","models":{"x":{"contextWindow":32768,"maxOutputTokens":4096}}}}}`,
		s.srv.URL, s.srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	var evs []Event
	a, err := Start(StartOptions{Config: cfg, Workdir: t.TempDir(), Emit: func(e Event) { evs = append(evs, e) }, HTTP: s.srv.Client(), Slug: "t"})
	if err != nil {
		t.Fatal(err)
	}
	a.opts.Env.Commands = allowAll{}
	a.opts.Config.Context.Profile = "full" // legacy gate assertions
	a.syncToolCaps()
	if err := a.SetModel("fake/m", ""); err != nil { // active model: the keyed one
		t.Fatal(err)
	}
	out, err := a.Run(context.Background(), "make output")
	if err != nil || out.Text != "done" {
		t.Fatalf("the run must continue when the summary model is unusable: %v %q", err, out.Text)
	}
	var warned bool
	for _, e := range evs {
		if w, ok := e.(Warning); ok && strings.Contains(w.Text, "summary model") && strings.Contains(w.Text, "using the active model") {
			warned = true
		}
	}
	if !warned {
		t.Fatal("a warning must report the summary-model fallback")
	}
	entries, _ := session.ReadFile(a.Session().Path())
	c, _ := session.LatestCompaction(entries)
	if c == nil || !strings.Contains(c.Summary, "## Goal") {
		t.Fatal("the active model must still produce the compaction summary")
	}
}

// When the fixed overhead alone exceeds the 80% ceiling, the run warns and
// continues under the fixed-overhead exception instead of failing.
func TestLoopGuardReportsFixedOverhead(t *testing.T) {
	s := newScript(t, textTurnUsage("hi", 27000, 15))
	a, _, evs := startTestWith(t, s, "", smallModel)
	if out, err := a.Run(context.Background(), "one"); err != nil || out.Text != "hi" {
		t.Fatal(out, err)
	}
	if err := a.prepareRequest(context.Background(), false); err != nil {
		t.Fatalf("fixed-overhead exception must keep the request possible: %v", err)
	}
	var warned bool
	for _, e := range *evs {
		if w, ok := e.(Warning); ok && strings.Contains(w.Text, "fixed context overhead") {
			warned = true
		}
	}
	if !warned {
		t.Fatal("fixed-overhead exception must warn once")
	}
}

// A compaction whose firstKeptEntryID is gone (trimmed file) must not make
// the next compaction re-serialize already-summarized history.
func TestLiveEntriesMissingFirstKeptFallback(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", "")
	a.append(session.Entry{Type: session.TypeMessage, Message: userText("old")})
	a.append(session.Entry{Type: session.TypeCompaction, Compaction: &session.Compaction{Summary: "S", FirstKeptEntryID: "gone"}})
	a.append(session.Entry{Type: session.TypeMessage, Message: userText("kept")})
	live, prev := a.liveEntries()
	if prev.Summary != "S" {
		t.Fatalf("%+v", prev)
	}
	if len(live) != 1 || live[0].Msg == nil || live[0].Msg.Content[0].Text != "kept" {
		t.Fatalf("live window must start after the compaction entry: %+v", live)
	}
}

func TestManualCompactWritesEntryUsageAndRebuild(t *testing.T) {
	turns := bigToolTurns(2)
	turns = append(turns, textTurn("early done"), textTurn("## Goal\nmanual"), textTurn("after"))
	s := newScript(t, turns...)
	a, _, _ := startTestWith(t, s, "", smallModel)
	a.opts.Config.Context.Profile = "full" // legacy gate assertions
	a.syncToolCaps()
	a.opts.Env.Commands = allowAll{}
	if _, err := a.Run(context.Background(), "make output"); err != nil {
		t.Fatal(err)
	}
	u0, c0 := a.Totals()
	if err := a.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	u1, c1 := a.Totals()
	if u1.Input <= u0.Input || u1.Output <= u0.Output || c1 < c0 {
		t.Fatalf("summary usage must count towards session totals: %+v/%v → %+v/%v", u0, c0, u1, c1)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	c, _ := session.LatestCompaction(entries)
	if c == nil || !strings.Contains(c.Summary, "manual") || c.FirstKeptEntryID == "" {
		t.Fatalf("compaction entry: %+v", c)
	}
	out, err := a.Run(context.Background(), "now")
	if err != nil || out.Text != "after" {
		t.Fatal(out, err)
	}
	last, _ := json.Marshal(s.bodies[len(s.bodies)-1])
	if !strings.Contains(string(last), "[Summary of earlier conversation]") {
		t.Fatalf("the next request must start from the summary: %s", last)
	}
}

const overflowBody = "HTTP400:" + `{"error":{"code":"context_length_exceeded","message":"maximum context length"}}`

// esc during the recovery compaction is an interrupt, not the provider error
// the recovery was trying to get past.
func TestOverflowRecoveryCancelSurfacesCancellation(t *testing.T) {
	s := newScript(t, textTurn("a1"), textTurn("a2"), overflowBody, textTurn("## Goal\ns"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, _, _ := startWith(t, s, 40, "", bigWindowModel, func(o *StartOptions) {
		// StreamReset is emitted right as the overflow is detected, before
		// the recovery compaction starts.
		o.Emit = func(e Event) {
			if _, ok := e.(StreamReset); ok {
				cancel()
			}
		}
	})
	for _, p := range []string{strings.Repeat("q", 80000), strings.Repeat("r", 80000)} {
		if _, err := a.Run(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	_, err := a.Run(ctx, "third")
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "maximum context length") {
		t.Fatalf("a cancelled recovery must surface the cancellation, got: %v", err)
	}
}

// Tokens a summary spent before the compaction failed were billed: the first
// of the two split-turn calls succeeds, the second fails.
func TestFailedCompactionStillCountsSpentUsage(t *testing.T) {
	s := newScript(t, textTurn("a1"), textTurn("a2"), overflowBody,
		textTurnUsage("## Goal\nA", 1234, 56), "HTTP400:"+`{"error":{"message":"nope"}}`)
	a, _, _ := startTestWith(t, s, "", bigWindowModel)
	for _, p := range []string{strings.Repeat("q", 80000), strings.Repeat("r", 80000)} {
		if _, err := a.Run(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	u0, _ := a.Totals()
	if _, err := a.Run(context.Background(), "third"); err == nil {
		t.Fatal("recovery fails: the original overflow error surfaces")
	}
	u1, c1 := a.Totals()
	if u1.Input-u0.Input != 1234 || u1.Output-u0.Output != 56 {
		t.Fatalf("the first summary call's usage must be counted: %+v → %+v", u0, u1)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	var booked bool
	for _, e := range entries {
		if e.Type == session.TypeError && e.Usage != nil && e.Usage.Input == 1234 {
			booked = true
		}
	}
	if !booked {
		t.Fatal("the spent usage must be in the session file so a resume restores it")
	}
	_ = c1
}

// The input cap is an estimate: a summarizer that still overflows gets the
// newer half of the payload once instead of failing the compaction.
func TestSummarizerOverflowRetriesWithHalfThePayload(t *testing.T) {
	s := newScript(t, textTurn("a1"), textTurn("a2"), overflowBody,
		overflowBody, textTurn("## Goal\nA"), textTurn("## Turn\nB"), textTurn("recovered"))
	a, _, _ := startTestWith(t, s, "", bigWindowModel)
	for _, p := range []string{strings.Repeat("q", 80000), strings.Repeat("r", 80000)} {
		if _, err := a.Run(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	out, err := a.Run(context.Background(), "third")
	if err != nil || out.Text != "recovered" {
		t.Fatalf("%q %v", out.Text, err)
	}
	sums := summaryBodies(s)
	if len(sums) != 3 {
		t.Fatalf("overflowed attempt + halved retry + split-turn part = 3 summary requests, got %d", len(sums))
	}
	userLen := func(b map[string]any) int {
		msgs := b["messages"].([]any)
		c, _ := msgs[len(msgs)-1].(map[string]any)["content"].(string)
		return len(c)
	}
	if userLen(sums[1]) >= userLen(sums[0]) {
		t.Fatalf("the retry must send less: %d then %d", userLen(sums[0]), userLen(sums[1]))
	}
}

// TestCompactionFailureArmsCooldownAndFallsBack: a summarizer that fails
// above the hard ceiling falls back deterministically, emits a warning and
// arms the cooldown; the next above-trigger preflight skips the summarizer.
func TestCompactionFailureArmsCooldownAndFallsBack(t *testing.T) {
	// Three ~2500-token results per turn (the 12K shell cap): two turns put
	// the estimate ~4.5K tokens above the 13 107 ceiling. The prompt itself
	// is not a fixed size — the rtk hint and the seeded tool skills appear
	// only when those CLIs are on PATH (~250 tokens), and the setup paths
	// vary by host — so the old two-call turns (~5K tokens) sat within that
	// spread and landed under the ceiling on CI, skipping the fallback.
	half := func(n int) [2]string {
		return [2]string{"shell", fmt.Sprintf("{\"command\":\"head -c %d /dev/zero | tr '\\\\0' x\"}", n)}
	}
	turns := []string{
		toolTurn(half(10002), half(10003), half(10004)),
		toolTurn(half(10005), half(10006), half(10007)),
		`HTTP400:{"error":{"message":"summarizer broken"}}`,
		toolTurn([2]string{"ls", `{}`}),
		textTurn("done"),
	}
	s := newScript(t, turns...)
	a, _, evs := startTestWith(t, s, "", minWindowModel)
	a.opts.Config.Context.Profile = "full" // legacy gate assertions
	a.syncToolCaps()
	a.opts.Env.Commands = allowAll{}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	out, err := a.Run(context.Background(), "make output")
	if err != nil || out.Text != "done" {
		t.Fatalf("run must continue after a summarizer failure, got %q / %v", out.Text, err)
	}
	var warned bool
	for _, e := range *evs {
		if w, ok := e.(Warning); ok && strings.Contains(w.Text, "auto-compaction failed (falling back if needed):") {
			warned = true
		}
	}
	if !warned {
		t.Fatal("a failed summarizer must emit the fallback warning")
	}
	entries, _ := session.ReadFile(a.Session().Path())
	var fallback bool
	for _, e := range entries {
		if e.Type == session.TypeCompaction && e.Compaction != nil && e.Compaction.Fallback {
			fallback = true
		}
	}
	if !fallback {
		t.Fatal("above the ceiling a failed summarizer must fall back to compactDeterministic")
	}
	if a.summaryFails != 1 || a.summaryCooldownUntil.IsZero() {
		t.Fatalf("cooldown not armed: fails=%d until=%v", a.summaryFails, a.summaryCooldownUntil)
	}
	if got := len(summaryBodies(s)); got != 1 {
		t.Fatalf("summary requests after failure = %d, want 1", got)
	}
	// While the cooldown is active a fresh above-trigger request must not call
	// the summarizer again.
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("x%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"cat %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat("z", 80_000),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatalf("prepareRequest under cooldown: %v", err)
	}
	if got := len(summaryBodies(s)); got != 1 {
		t.Fatalf("summarizer called again during cooldown: %d requests", got)
	}
}

// M-3: an internal summarizer timeout (DeadlineExceeded while the run's own
// context is alive) arms the cooldown and falls back deterministically
// instead of aborting the turn.
type deadlineSummarizer struct{ calls int }

func (d *deadlineSummarizer) Stream(context.Context, llm.Request, func(llm.Event)) (llm.Response, error) {
	d.calls++
	return llm.Response{}, context.DeadlineExceeded
}

func TestInternalSummarizerTimeoutFallsBack(t *testing.T) {
	a, _, evs := startTestWith(t, newScript(t), "", minWindowModel)
	a.opts.Config.Context.Profile = "full" // legacy gate assertions
	a.syncToolCaps()
	// An unresolvable summary model forces the active-model adapter fallback.
	a.opts.Config.Context.SummaryModel = "nope/missing"
	ad := &deadlineSummarizer{}
	a.adapter = ad
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText("go")}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		id := fmt.Sprintf("c%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
			Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: fmt.Sprintf("step %d", i)}},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"cmd %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		// 4 × 12 000 chars leaves ~2 000 tokens of headroom over the 13 107
		// ceiling: the system-prompt environment block differs between
		// machines (CI's estimate ran 340 tokens below a local one at 4 ×
		// 10 000, right under the ceiling).
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat(string(rune('a'+i)), 12_000),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if est, ceiling := a.ContextTokens(), a.Budget().Ceiling(); est <= ceiling {
		t.Fatalf("setup: estimate %d must exceed ceiling %d", est, ceiling)
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatalf("an internal summarizer deadline must not abort the request: %v", err)
	}
	if ad.calls == 0 {
		t.Fatal("the summarizer was not called")
	}
	if a.summaryFails != 1 || a.summaryCooldownUntil.IsZero() {
		t.Fatalf("cooldown not armed: fails=%d until=%v", a.summaryFails, a.summaryCooldownUntil)
	}
	var warned bool
	for _, e := range *evs {
		if w, ok := e.(Warning); ok && strings.Contains(w.Text, "auto-compaction failed (falling back if needed)") {
			warned = true
		}
	}
	if !warned {
		t.Fatal("missing the summarizer-failure fallback warning")
	}
	c, _ := session.LatestCompaction(a.entries)
	if c == nil || !c.Fallback {
		t.Fatalf("a failed summarizer above the ceiling must fall back deterministically: %+v", c)
	}
}

// Repeated compactions (Global Constraint): the second one summarizes from the
// first one's kept boundary, is fed the first summary, and the file lists
// accumulate even though the call that read the file is long out of the window.
func TestRepeatedCompactionBuildsOnThePreviousOne(t *testing.T) {
	const bigModel = `"m":{"contextWindow":100000,"maxOutputTokens":4096}`
	var turns []string
	turns = append(turns, toolTurn([2]string{"read", `{"path":"a.txt"}`}))
	turns = append(turns, bigToolTurns(5)...)
	turns = append(turns, textTurn("r1 done"), textTurn("## Goal\nS1marker"))
	turns = append(turns, bigToolTurns(5)...)
	turns = append(turns, textTurn("r2 done"), textTurn("## Goal\nS2marker"), textTurn("## Turn\nS2b"))
	s := newScript(t, turns...)
	a, work, _ := startTestWith(t, s, "", bigModel)
	a.opts.Config.Context.Profile = "full" // legacy 20K protect-window assertions
	a.syncToolCaps()
	// Keep the kept tail smaller than the aged-elision protected window
	// (20K): forced elision before Compact would otherwise leave the whole
	// live window inside keepRecent and make the second compaction a no-op.
	a.opts.Config.Context.KeepRecentTokens = 4096
	a.opts.Env.Commands = allowAll{}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "FIRSTPROMPT read a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := a.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "SECONDPROMPT"); err != nil {
		t.Fatal(err)
	}
	if err := a.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	sums := summaryBodies(s)
	// The first compaction cuts between turns (one request); the second cuts
	// inside the SECONDPROMPT turn (history + turn prefix = two requests).
	if len(sums) != 3 {
		t.Fatalf("1 + 2 summary requests expected, got %d", len(sums))
	}
	payload := func(b map[string]any) string {
		msgs := b["messages"].([]any)
		c, _ := msgs[len(msgs)-1].(map[string]any)["content"].(string)
		return c
	}
	if !strings.Contains(payload(sums[0]), "FIRSTPROMPT") {
		t.Fatal("the first compaction summarizes the opening of the session")
	}
	second := payload(sums[1])
	if !strings.Contains(second, "Previous summary") || !strings.Contains(second, "S1marker") {
		t.Fatal("the second compaction must be fed the first summary")
	}
	if strings.Contains(second, "FIRSTPROMPT") {
		t.Fatal("the second compaction must start at the first one's kept boundary, not re-serialize old history")
	}
	entries, _ := session.ReadFile(a.Session().Path())
	var comps []*session.Compaction
	var idx = map[string]int{}
	for i, e := range entries {
		idx[e.ID] = i
		if e.Type == session.TypeCompaction {
			comps = append(comps, e.Compaction)
		}
	}
	if len(comps) != 2 || idx[comps[1].FirstKeptEntryID] <= idx[comps[0].FirstKeptEntryID] {
		t.Fatalf("the kept boundary must advance: %+v", comps)
	}
	if !slices.Contains(comps[1].ReadFiles, "a.txt") {
		t.Fatalf("read-file list must accumulate across compactions: %v", comps[1].ReadFiles)
	}
}

// M-17: when a completed StopLength turn triggers errOverflow (context full),
// its billed usage and cost must still be booked in Totals(), Status(), and the
// persisted transcript so resumed totals preserve them.
func TestStopLengthOverflowBooksUsageAndSurvivesResume(t *testing.T) {
	// smallModel: 32768 window, reserve 8192 -> input >= 24576 with StopLength triggers errOverflow.
	stopLenFull := "data: {\"choices\":[{\"delta\":{\"content\":\"cut\"},\"finish_reason\":\"length\"}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":25000,\"completion_tokens\":500}}\n\ndata: [DONE]\n\n"
	s := newScript(t, stopLenFull)
	a, _, _ := startTestWith(t, s, "", smallModel)
	if _, err := a.Run(context.Background(), "go"); err == nil {
		t.Fatal("expected overflow error when nothing can be compacted")
	}
	u1, c1 := a.Totals()
	if u1.Input != 25000 || u1.Output != 500 {
		t.Fatalf("Totals() dropped StopLength overflow usage: %+v", u1)
	}
	if st := a.Status().Usage; st != u1 {
		t.Fatalf("Status().Usage = %+v, want %+v", st, u1)
	}
	path := a.Session().Path()
	a.Session().Close()
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	u2, c2 := b.Totals()
	if u2 != u1 || c2 != c1 {
		t.Fatalf("resumed totals = %+v/%v, want %+v/%v", u2, c2, u1, c1)
	}
}

// appendCallResult appends an assistant tool-calling message, its tool_use and
// one result under a unique call id, returning the result entry.
func appendCallResult(t *testing.T, a *Agent, name, input, content string) session.Entry {
	t.Helper()
	id := fmt.Sprintf("call-%d", len(a.entries))
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "calling " + name}, {Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(input)}}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(input)}}}); err != nil {
		t.Fatal(err)
	}
	r, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{CallID: id, Content: content}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func appendFinalText(t *testing.T, a *Agent, text string) {
	t.Helper()
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{{Type: llm.BlockText, Text: text}}}}); err != nil {
		t.Fatal(err)
	}
}

// SummaryState, telemetry fields and chained carry: facts from the first
// compaction survive a second compaction whose own span never saw them.
func TestSummaryStateCarriesAcrossCompactions(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS1"), textTurn("## Goal\nS2"))
	a, _, _ := startTestWith(t, s, "", bigWindowModel)
	a.opts.Env.Commands = allowAll{}
	a.opts.Config.Context.KeepRecentTokens = 4096

	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText("first")}); err != nil {
		t.Fatal(err)
	}
	appendCallResult(t, a, "read", `{"path":"a.go","offset":1,"limit":400}`, strings.Repeat("r", 60_000))
	appendCallResult(t, a, "edit", `{"path":"x.go","old_string":"a","new_string":"b"}`, "diff")
	appendCallResult(t, a, "shell", `{"command":"go test ./..."}`, "ok\n[exit 0]")
	appendFinalText(t, a, "done one")

	if err := a.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	c1, _ := session.LatestCompaction(entries)
	if c1 == nil || c1.SummaryState == nil {
		t.Fatalf("first compaction must persist SummaryState: %+v", c1)
	}
	if len(c1.SummaryState.ReadFiles) == 0 || c1.SummaryState.ReadFiles[0] != "a.go" {
		t.Fatalf("first SummaryState read files = %v", c1.SummaryState.ReadFiles)
	}
	if c1.TokensAfter <= 0 || c1.SummaryTokens <= 0 {
		t.Fatalf("compaction telemetry not populated: after=%d summary=%d", c1.TokensAfter, c1.SummaryTokens)
	}

	// Second span: a duplicated call and the carried facts must survive the
	// second compaction (the post-compaction elide savings belong to the next
	// compaction's PrunedTokens).
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText("second")}); err != nil {
		t.Fatal(err)
	}
	appendCallResult(t, a, "shell", `{"command":"go test -v"}`, strings.Repeat("v", 60_000)+"\n[exit 0]")
	appendCallResult(t, a, "shell", `{"command":"go test -v"}`, strings.Repeat("v", 60_000)+"\n[exit 0]")
	appendFinalText(t, a, "done two")

	if err := a.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries, _ = session.ReadFile(a.Session().Path())
	c2, _ := session.LatestCompaction(entries)
	if c2 == nil || c2.SummaryState == nil {
		t.Fatal("second compaction must persist SummaryState")
	}
	st := c2.SummaryState
	if !slices.Contains(st.ReadFiles, "a.go") {
		t.Fatalf("read-file fact decayed across compactions: %v", st.ReadFiles)
	}
	if !slices.Contains(st.ModifiedFiles, "x.go") {
		t.Fatalf("modified-file fact lost across compactions: %v", st.ModifiedFiles)
	}
	var verified bool
	for _, c := range st.Commands {
		if c.Command == "go test ./..." && c.Verified {
			verified = true
		}
	}
	if !verified {
		t.Fatalf("verified command lost across compactions: %+v", st.Commands)
	}
	if c2.TokensAfter <= 0 || c2.SummaryTokens <= 0 {
		t.Fatalf("second telemetry: after=%d summary=%d", c2.TokensAfter, c2.SummaryTokens)
	}
}

// H-2: a HistoryBound route never rewrites history in place. A SoftTarget
// escalation whose compaction returns ErrNothingToCompact must leave no
// TypeElision behind.
func TestHistoryBoundSoftTargetCompactionFailureWritesNoElision(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS"))
	a, _, _ := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0}}`)
	a.opts.Env.Commands = allowAll{}
	a.model.ThinkingMode = "adaptive" // HistoryBound
	if !a.model.HistoryBound() || a.Policy().Name != "balanced" {
		t.Fatalf("setup: HistoryBound=%v policy=%q", a.model.HistoryBound(), a.Policy().Name)
	}
	appendUser(t, a, "go")
	appendToolResult(t, a, "read one", strings.Repeat("a", 30_000), "")
	appendToolResult(t, a, "read one", strings.Repeat("b", 30_000), "")
	live, _ := a.liveEntries()
	if _, _, ok := compact.FindCut(live, a.Budget().KeepRecent); ok {
		t.Fatal("setup: the live window must fit keepRecent so FindCut refuses")
	}
	tgt := a.ContextTokens() - 1 // below the estimate, so SoftTarget escalates
	a.opts.Config.Context.TargetTokens = &tgt
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatalf("HistoryBound SoftTarget compaction failure left an elision: %+v", e.Elision)
		}
	}
	if s.bodyCount() != 0 {
		t.Fatalf("FindCut should refuse before any summarizer request: %d", s.bodyCount())
	}
}

// The deterministic fallback must not persist a pre-cut elision when it
// returns ErrNothingToCompact (previously the forced elide ran first and was
// left behind).
func TestCompactDeterministicNothingToCompactWritesNoElision(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", "")
	a.opts.Env.Commands = allowAll{}
	appendUser(t, a, "go")
	appendToolResult(t, a, "read one", strings.Repeat("a", 20_000), "")
	appendToolResult(t, a, "read one", strings.Repeat("b", 20_000), "")
	live, _ := a.liveEntries()
	if _, _, ok := compact.FindCut(live, a.Budget().KeepRecent); ok {
		t.Fatal("setup: the live window must fit keepRecent so FindCut refuses")
	}
	if err := a.compactDeterministic(); err != ErrNothingToCompact {
		t.Fatalf("compactDeterministic = %v, want ErrNothingToCompact", err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatalf("failed deterministic compaction left an elision: %+v", e.Elision)
		}
	}
}

// M-4: the goal state is set before BuildState/FormatState so it reaches the
// model-facing summary text, and a finished (complete/cleared) goal is
// cleared instead of carrying forward across compactions.
func TestCompactionSummaryStateGoal(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS1"), textTurn("## Goal\nS2"), textTurn("## Turn\nT"))
	a, _, _ := startTestWith(t, s, "", bigWindowModel)
	a.opts.Env.Commands = allowAll{}
	a.opts.Config.Context.KeepRecentTokens = 4096
	g, err := a.setGoal("ship the fixture")
	if err != nil {
		t.Fatal(err)
	}
	appendUser(t, a, "first")
	appendCallResult(t, a, "read", `{"path":"a.go"}`, strings.Repeat("r", 60_000))
	appendFinalText(t, a, "done one")
	if err := a.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	c1, _ := session.LatestCompaction(entries)
	if c1 == nil || c1.SummaryState == nil {
		t.Fatalf("first compaction missing SummaryState: %+v", c1)
	}
	if c1.SummaryState.GoalID != g.ID || c1.SummaryState.GoalStatus != string(session.GoalActive) {
		t.Fatalf("first SummaryState goal = %q/%q, want %q/active", c1.SummaryState.GoalID, c1.SummaryState.GoalStatus, g.ID)
	}
	if !strings.Contains(c1.Summary, "goal: "+g.ID+" (active)") {
		t.Fatalf("first compaction summary text omits the goal line: %q", c1.Summary)
	}
	if err := a.completeGoal(g.ID); err != nil {
		t.Fatal(err)
	}
	appendUser(t, a, "second")
	appendCallResult(t, a, "read", `{"path":"b.go"}`, strings.Repeat("s", 60_000))
	appendFinalText(t, a, "done two")
	if err := a.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries, _ = session.ReadFile(a.Session().Path())
	c2, _ := session.LatestCompaction(entries)
	if c2 == nil || c2.SummaryState == nil {
		t.Fatalf("second compaction missing SummaryState: %+v", c2)
	}
	if c2.SummaryState.GoalID != "" || c2.SummaryState.GoalStatus != "" {
		t.Fatalf("finished goal carried into the next SummaryState: %q/%q",
			c2.SummaryState.GoalID, c2.SummaryState.GoalStatus)
	}
	if strings.Contains(c2.Summary, "goal:") {
		t.Fatalf("finished goal still rendered in the summary text: %q", c2.Summary)
	}
}

// M-6/M-1: lastElideSaved accumulates folds and post-compaction elisions into
// the next compaction's PrunedTokens; the compaction's own forced elide runs
// only after the compaction entry is appended, so its savings land on the
// following compaction.
func TestCompactionPrunedTokensAccumulatesFoldsAndElision(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS1"), textTurn("## Goal\nS2"))
	a, _, evs := startTestWith(t, s, "", smallModel)
	a.opts.Env.Commands = allowAll{}
	appendUser(t, a, "t1")
	appendToolResult(t, a, "one", strings.Repeat("a", 40_000), "done one")
	n, folded, err := a.FoldCompletedTurns(1)
	if err != nil || n != 1 || folded <= 0 {
		t.Fatalf("FoldCompletedTurns = %d, %d, %v", n, folded, err)
	}
	// A completed second turn with big output forces a cut, and the trailing
	// incomplete turn's duplicate small call survives in the kept tail so the
	// post-compaction forced elide has something to prune.
	appendUser(t, a, "t2")
	appendToolResult(t, a, "huge", strings.Repeat("b", 60_000), "done two")
	appendUser(t, a, "t3")
	stale := appendToolResult(t, a, "again", strings.Repeat("c", 4000), "")
	appendToolResult(t, a, "again", strings.Repeat("d", 4000), "")
	if err := a.CompactWithOptions(context.Background(), CompactOpts{}); err != nil {
		t.Fatal(err)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	c1, idx1 := session.LatestCompaction(entries)
	if c1 == nil {
		t.Fatal("no first compaction persisted")
	}
	if c1.PrunedTokens != folded {
		t.Fatalf("first compaction PrunedTokens = %d, want the prior fold's %d", c1.PrunedTokens, folded)
	}
	if !session.ElidedIDs(entries)[stale.ID] {
		t.Fatal("the post-compaction forced elide must elide the stale duplicate in the kept tail")
	}
	a.mu.Lock()
	postSaved := a.lastElideSaved
	a.mu.Unlock()
	if postSaved <= 0 {
		t.Fatal("setup: post-compaction elision must accumulate savings for the next compaction")
	}
	// The emitted Compacted event is measured after the post-compaction elide
	// (and thinking-strip marker), so the TUI/ACP report the real next-request
	// size rather than the pre-elision projection persisted on the entry.
	var comp *Compacted
	for _, e := range *evs {
		if c, ok := e.(Compacted); ok {
			c := c
			comp = &c
		}
	}
	if comp == nil {
		t.Fatal("no Compacted event emitted")
	}
	if got, want := comp.TokensAfter, a.ContextTokens(); got != want {
		t.Fatalf("reported TokensAfter = %d, want post-elision context %d", got, want)
	}
	if comp.TokensAfter >= c1.TokensAfter {
		t.Fatalf("reported TokensAfter = %d must reflect the post-compaction elision (persisted projection %d)", comp.TokensAfter, c1.TokensAfter)
	}
	// Another big turn makes a second compaction possible; its PrunedTokens
	// carries the post-compaction elision savings.
	appendUser(t, a, "t4")
	appendToolResult(t, a, "huge2", strings.Repeat("e", 60_000), "done four")
	if err := a.CompactWithOptions(context.Background(), CompactOpts{}); err != nil {
		t.Fatal(err)
	}
	entries, _ = session.ReadFile(a.Session().Path())
	c2, idx2 := session.LatestCompaction(entries)
	if c2 == nil || idx2 <= idx1 {
		t.Fatal("no second compaction persisted")
	}
	if c2.PrunedTokens != postSaved {
		t.Fatalf("second compaction PrunedTokens = %d, want the post-compaction elision savings %d", c2.PrunedTokens, postSaved)
	}
}

// L-1: trimOversizedPrompts starts after an --all compaction, never rewinding
// to an earlier entry that happens to have an empty ID.
func TestTrimOversizedPromptsAllBoundary(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", "")
	huge := strings.Repeat("x", 200_000)
	a.entries = append(a.entries,
		session.Entry{ID: "", Type: session.TypeMessage, Message: userText(huge)},
		session.Entry{ID: "c1", Type: session.TypeCompaction, Compaction: &session.Compaction{Summary: "S", FirstKeptEntryID: ""}},
	)
	if err := a.trimOversizedPrompts(a.Budget(), true); err != nil {
		t.Fatal(err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeTrim {
			t.Fatal("a prompt before the --all compaction must not be trimmed as an unsent prompt")
		}
	}
}

// M-1(a): /compact with nothing older than keepRecent must not persist a
// forced elision or reset the accumulated PrunedTokens telemetry.
func TestCompactNothingToCompactLeavesElisionAndSavedIntact(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", bigWindowModel)
	a.opts.Env.Commands = allowAll{}
	appendUser(t, a, "go")
	appendCallResult(t, a, "read", `{"path":"a.go"}`, strings.Repeat("x", 4000))
	appendCallResult(t, a, "read", `{"path":"a.go"}`, strings.Repeat("y", 4000))
	live, _ := a.liveEntries()
	if ids, saved := staleResults(live); len(ids) == 0 || saved <= 0 {
		t.Fatalf("setup: staleResults = %v, %d", ids, saved)
	}
	if _, _, ok := compact.FindCut(live, a.Budget().KeepRecent); ok {
		t.Fatal("setup: the short window must fit keepRecent so FindCut refuses")
	}
	a.mu.Lock()
	a.lastElideSaved = 4321
	a.mu.Unlock()
	if err := a.CompactWithOptions(context.Background(), CompactOpts{}); err != ErrNothingToCompact {
		t.Fatalf("CompactWithOptions = %v, want ErrNothingToCompact", err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatalf("a refused compaction must not write an elision: %+v", e.Elision)
		}
	}
	a.mu.Lock()
	got := a.lastElideSaved
	a.mu.Unlock()
	if got != 4321 {
		t.Fatalf("lastElideSaved = %d, want 4321 preserved across a refused compaction", got)
	}
}

// M-1(b): a failing summarizer leaves the transcript and the accumulated
// PrunedTokens telemetry intact; the next successful compaction records it.
func TestCompactSummarizerFailurePreservesSavedTelemetry(t *testing.T) {
	s := newScript(t, `HTTP400:{"error":{"message":"boom"}}`, textTurn("## Goal\nS"))
	a, _, _ := startTestWith(t, s, "", smallModel)
	a.opts.Env.Commands = allowAll{}
	appendUser(t, a, "go")
	appendToolResult(t, a, "huge", strings.Repeat("x", 60_000), "")
	a.mu.Lock()
	a.lastElideSaved = 777
	a.mu.Unlock()
	err := a.CompactWithOptions(context.Background(), CompactOpts{})
	if err == nil {
		t.Fatal("failing summarizer must return an error")
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatalf("a failed compaction must not write an elision: %+v", e.Elision)
		}
	}
	a.mu.Lock()
	got := a.lastElideSaved
	a.mu.Unlock()
	if got != 777 {
		t.Fatalf("lastElideSaved = %d after summarizer failure, want 777 preserved", got)
	}
	if err := a.CompactWithOptions(context.Background(), CompactOpts{}); err != nil {
		t.Fatalf("retry with a healthy summarizer: %v", err)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	c, _ := session.LatestCompaction(entries)
	if c == nil || c.PrunedTokens != 777 {
		t.Fatalf("successful compaction must record the preserved telemetry: %+v", c)
	}
}

// A model or effort switch starts a new cache: the old model's last turn must
// not make the warm-cache gates treat the new route as warm (cooldown + ROI
// against an empty cache), nor suppress the first elision opportunistically.
func TestModelSwitchResetsWarmCacheState(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096}`)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	a.batchesSinceWarmElide = 3
	a.lastCacheTokens, a.lastUncachedTokens = 500, 200
	a.keepaliveSpent = 9
	a.lastReq = llm.Request{System: "stale"}
	if !a.warmCacheNow() {
		t.Fatal("setup: warmCacheNow must be true before the switch")
	}
	if err := a.SetModel("fake/m", a.Effort()); err != nil {
		t.Fatal(err)
	}
	if a.warmCacheNow() {
		t.Fatal("warmCacheNow must be false after a model switch (the old model's cache does not carry over)")
	}
	a.mu.Lock()
	if !a.lastTurnAt.IsZero() || a.batchesSinceWarmElide != 0 {
		a.mu.Unlock()
		t.Fatalf("switch left warm-cache state behind: lastTurnAt=%v batches=%d", a.lastTurnAt, a.batchesSinceWarmElide)
	}
	if a.lastCacheTokens != 0 || a.lastUncachedTokens != 0 || a.keepaliveSpent != 0 || a.lastReq.System != "" {
		a.mu.Unlock()
		t.Fatalf("model switch left cache/keepalive state behind: cache=%d uncached=%d spent=%v req=%q",
			a.lastCacheTokens, a.lastUncachedTokens, a.keepaliveSpent, a.lastReq.System)
	}
	// The same reset applies to an effort switch, which starts a new cache.
	a.lastTurnAt = now.Add(-time.Minute)
	a.batchesSinceWarmElide = 3
	a.lastCacheTokens, a.lastUncachedTokens = 300, 100
	a.keepaliveSpent = 4
	a.lastReq = llm.Request{System: "stale-effort"}
	a.mu.Unlock()
	if _, err := a.SetEffort(llm.EffortHigh); err != nil {
		t.Fatal(err)
	}
	if a.warmCacheNow() {
		t.Fatal("warmCacheNow must be false after an effort switch (the old effort's cache does not carry over)")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.lastTurnAt.IsZero() || a.batchesSinceWarmElide != 0 ||
		a.lastCacheTokens != 0 || a.lastUncachedTokens != 0 || a.keepaliveSpent != 0 || a.lastReq.System != "" {
		t.Fatalf("effort switch left cache state behind: lastTurnAt=%v batches=%d cache=%d uncached=%d spent=%v req=%q",
			a.lastTurnAt, a.batchesSinceWarmElide, a.lastCacheTokens, a.lastUncachedTokens, a.keepaliveSpent, a.lastReq.System)
	}
}

// SoftTarget sawtooth guard (§14.2): at est above the target, a forced
// elision that frees too little headroom to clear 80% of the target AND fails
// the warm ROI check is skipped so prepareRequest pays one clean compaction
// instead of an elide-then-compact double cache bust.
func TestSoftTargetSkipsFutileForcedElisionAndCompactsOnce(t *testing.T) {
	// A moderate-discount route (R = 5, below the high-discount threshold):
	// the warm cache still activates the amortization ROI guard (the futile
	// sweep is skipped), while SoftTarget escalation is not deferred.
	s := newScript(t, textTurn("## Goal\nS"))
	a, _, evs := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.2,"cacheWrite":1}}`)
	a.opts.Env.Commands = allowAll{}
	// A warm cache activates the amortization ROI guard: the forced elision
	// frees too little headroom and fails ROI, so it is skipped (M-2).
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	// Single in-progress turn: foldTurns has no completed turn to fold.
	appendUser(t, a, "go "+strings.Repeat("p", 315_000))
	appendToolResult(t, a, "old", strings.Repeat("o", 40_000), "") // ≈10K tokens, eligible for aging
	for i := 0; i < 3; i++ {
		appendToolResult(t, a, fmt.Sprintf("recent %d", i), strings.Repeat("r", 40_000), "") // newest 3 batches stay protected
	}
	pol := a.Policy()
	est := a.ContextTokens()
	if pol.SoftTarget != 120_000 {
		t.Fatalf("setup: SoftTarget = %d, want 120000", pol.SoftTarget)
	}
	if est <= pol.SoftTarget || a.Budget().Over(est) {
		t.Fatalf("setup: est %d must sit between SoftTarget %d and the %d trigger", est, pol.SoftTarget, a.Budget().Trigger())
	}
	live, _ := a.liveEntries()
	plan := a.planElision(live, compact.Prev{}, pol)
	if plan.totalSaved <= 0 || est-plan.totalSaved <= pol.SoftTarget*80/100 {
		t.Fatalf("setup: forced elision must save little (S=%d, est %d, 80%% = %d)", plan.totalSaved, est, pol.SoftTarget*80/100)
	}
	if warmSweepWorthIt(plan.totalSaved, plan.keptSuffix, warmCacheRatio(a.model, 0), pol.WarmHorizonTurns) {
		t.Fatalf("setup: the futile sweep must fail ROI (S=%d K=%d)", plan.totalSaved, plan.keptSuffix)
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	// Exactly one clean compaction, with the target reason; the summary
	// payload still carried the old result in full (no forced elision ran
	// before the compaction boundary).
	sums := summaryBodies(s)
	if len(sums) != 1 {
		t.Fatalf("summary requests = %d, want 1", len(sums))
	}
	payload, _ := json.Marshal(sums[0])
	if !strings.Contains(string(payload), strings.Repeat("o", 200)) || strings.Contains(string(payload), "[pruned shell:") {
		t.Fatal("the futile pre-compaction forced elision must be skipped")
	}
	compIdx := -1
	for i, e := range a.entries {
		if e.Type == session.TypeElision && compIdx < 0 {
			t.Fatalf("an elision was persisted before the compaction entry: %+v", e.Elision)
		}
		if e.Type == session.TypeCompaction {
			if compIdx >= 0 {
				t.Fatal("more than one compaction entry")
			}
			compIdx = i
		}
	}
	if compIdx < 0 {
		t.Fatal("compaction entry missing")
	}
	var comp *Compacted
	for _, e := range *evs {
		if c, ok := e.(Compacted); ok {
			c := c
			comp = &c
		}
	}
	if comp == nil || comp.Reason != "target 120k" {
		t.Fatalf("Compacted event = %+v, want reason \"target 120k\"", comp)
	}
}

// A rewrite earlier in the same preflight (a fold or sweep) already forfeited
// the prompt cache: the warm-cache ROI guard must not block the forced
// SoftTarget prune because it would be measuring a cache that no longer
// exists.
// softTargetFoldSetup builds a completed turn plus an active turn whose
// deterministic fold + sweep can bring the estimate under SoftTarget.
func softTargetFoldSetup(t *testing.T) (a *Agent, now time.Time, foldedID, oldID string) {
	t.Helper()
	return softTargetFoldSetupWithFold(t, 40_000)
}

func softTargetFoldSetupWithFold(t *testing.T, foldChars int) (a *Agent, now time.Time, foldedID, oldID string) {
	t.Helper()
	return softTargetFoldSetupWithFoldAndPrompt(t, foldChars, 330_000)
}

// appendReadResult appends a read tool call + result (final text makes the
// turn complete). The result's path pins it as the latest read on that path,
// so an aged sweep leaves it for a fold to pick up.
func appendReadResult(t *testing.T, a *Agent, path, content, final string) session.Entry {
	t.Helper()
	call := llm.ToolCall{ID: "call-read-fold", Name: "read", Input: json.RawMessage(fmt.Sprintf(`{"path":%q}`, path))}
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
		Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "calling"},
			{Type: llm.BlockToolUse, ToolCall: &call}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: call,
	}}); err != nil {
		t.Fatal(err)
	}
	r, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: call.ID, Content: content,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if final != "" {
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
			Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: final}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func softTargetFoldSetupWithFoldAndPrompt(t *testing.T, foldChars, promptChars int) (a *Agent, now time.Time, foldedID, oldID string) {
	t.Helper()
	s := newScript(t)
	a, _, _ = startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":2,"output":10,"cacheRead":0.2,"cacheWrite":2.5}}`)
	a.opts.Env.Commands = allowAll{}
	now = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "first")
	folded := appendReadResult(t, a, "fold-me.txt", strings.Repeat("f", foldChars), "done") // completed turn
	appendUser(t, a, "go "+strings.Repeat("p", promptChars))
	old := appendToolResult(t, a, "old", strings.Repeat("o", 40_000), "")
	for i := 0; i < 3; i++ {
		appendToolResult(t, a, fmt.Sprintf("recent %d", i), strings.Repeat("r", 40_000), "")
	}
	pol := a.Policy()
	if pol.Name != "balanced" || pol.SoftTarget != 120_000 {
		t.Fatalf("setup: policy %q SoftTarget %d, want balanced/120000", pol.Name, pol.SoftTarget)
	}
	est := a.ContextTokens()
	b := a.Budget()
	if est <= pol.SoftTarget || b.Over(est) {
		t.Fatalf("setup: est %d must sit between SoftTarget %d and the %d trigger", est, pol.SoftTarget, b.Trigger())
	}
	if a.batchesSinceWarmElide != 0 {
		t.Fatal("setup: cold-start batch counter expected")
	}
	return a, now, folded.ID, old.ID
}

func TestSoftTargetFoldPrunesToTargetColdCache(t *testing.T) {
	a, now, foldedID, oldID := softTargetFoldSetupWithFoldAndPrompt(t, 18_000, 340_000)
	a.lastTurnAt = now.Add(-24 * time.Hour) // cold: no warm ROI guard
	pol := a.Policy()
	// The leading cold elide(false) must leave the estimate above SoftTarget
	// and the fold candidate live so foldAndPruneToTarget is the code that
	// folds and prunes to the target.
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	mid := a.ContextTokens()
	if _, ok := session.ElidedStubs(a.entries)[foldedID]; ok {
		t.Fatal("setup: the leading cold elide already folded the small candidate; foldAndPruneToTarget would not run")
	}
	if mid <= pol.SoftTarget {
		t.Fatalf("setup: leading cold elide left est %d under SoftTarget %d; foldAndPruneToTarget would not run", mid, pol.SoftTarget)
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	nComp := 0
	for _, e := range a.entries {
		if e.Type == session.TypeCompaction {
			nComp++
		}
	}
	if nComp != 0 {
		t.Fatalf("the forced prune must reach the target after the fold; got %d compaction(s)", nComp)
	}
	stubs := session.ElidedStubs(a.entries)
	if _, ok := stubs[foldedID]; !ok {
		t.Fatal("the completed turn must fold on a cold cache")
	}
	if _, ok := stubs[oldID]; !ok {
		t.Fatalf("the forced SoftTarget prune skipped the aged result after the fold (stubs=%v)", stubs)
	}
	if got := a.ContextTokens(); got > pol.SoftTarget {
		t.Fatalf("estimate after forced prune = %d, want <= SoftTarget %d", got, pol.SoftTarget)
	}
}

// H-2: on a warm high-discount (R >= 10) route whose combined fold + sweep
// savings fail the warm ROI guard, the preflight must not fold or prune, and
// it must not fall back to an LLM compaction to SoftTarget either: the soft
// target is a working-set preference, and compacting to it would pay a
// summary plus an R×-priced cache rebuild. Wait for the configured trigger.
func TestSoftTargetFoldSkipsUnprofitableWarmROI(t *testing.T) {
	a, _, foldedID, oldID := softTargetFoldSetup(t)
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	nComp := 0
	for _, e := range a.entries {
		if e.Type == session.TypeCompaction {
			nComp++
		}
	}
	if nComp != 0 {
		t.Fatalf("unprofitable warm fold+prune must defer compaction below the trigger; got %d", nComp)
	}
	stubs := session.ElidedStubs(a.entries)
	if _, ok := stubs[foldedID]; ok {
		t.Fatal("fold ran before the warm ROI guard (H-2)")
	}
	if _, ok := stubs[oldID]; ok {
		t.Fatal("forced sweep ran before the warm ROI guard (H-2)")
	}
}

// H-3: on a warm R >= 10 route at window pressure (>= 80% of the trigger), a
// deterministic fold+prune that reaches 80% of SoftTarget must not be refused
// for failing warmSweepWorthIt — doing so leaves prepareRequest to trigger a
// full LLM autoCompact (summarizer call + 100% cache invalidation) instead.
// 200K window, default 75% trigger = 150K, 80% = 120K == SoftTarget: est at
// ~125K sits in window pressure above SoftTarget.
func TestSoftTargetFoldWindowPressureBypassesWarmROI(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":65536,"cost":{"input":0.15,"output":1.2,"cacheRead":0.003,"cacheWrite":0.15}}`)
	if !a.model.CostKnown || warmCacheRatio(a.model, 0) != 50 {
		t.Fatalf("setup: fake/m2 must be priced at R=50 (known=%v ratio=%v)", a.model.CostKnown, warmCacheRatio(a.model, 0))
	}
	a.opts.Env.Commands = allowAll{}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	b := a.Budget()
	pol := a.Policy()
	if pol.Name != "balanced" || pol.SoftTarget != 120_000 || b.Trigger() != 150_000 {
		t.Fatalf("setup: policy %q SoftTarget %d trigger %d, want balanced/120000/150000", pol.Name, pol.SoftTarget, b.Trigger())
	}
	appendUser(t, a, "first")
	folded := appendReadResult(t, a, "fold-me.txt", strings.Repeat("f", 100_000), "done") // completed turn, ~25K tokens
	appendUser(t, a, "go "+strings.Repeat("p", 180_000))
	old := appendToolResult(t, a, "old", strings.Repeat("o", 100_000), "")
	for i := 0; i < 3; i++ {
		appendToolResult(t, a, fmt.Sprintf("recent %d", i), strings.Repeat("r", 30_000), "")
	}
	est := a.ContextTokens()
	if est <= pol.SoftTarget || b.Over(est) {
		t.Fatalf("setup: est %d must sit above SoftTarget %d and below the %d trigger", est, pol.SoftTarget, b.Trigger())
	}
	if est < b.Trigger()*80/100 {
		t.Fatalf("setup: est %d must reach window pressure (80%% of trigger %d)", est, b.Trigger()*80/100)
	}
	live, prev := a.liveEntries()
	fp := a.planFoldTurns(a.entries, 1, false, true, live, a.charsPerToken)
	pv := a.previewSweep(live, prev, pol)
	foldIdx := make(map[int]bool, len(fp.saves))
	for _, sv := range fp.saves {
		foldIdx[sv.idx] = true
	}
	combinedSaves := append([]entrySave(nil), fp.saves...)
	for _, sv := range pv.saves {
		if !foldIdx[sv.idx] {
			combinedSaves = append(combinedSaves, sv)
		}
	}
	var combined, combinedFirst int
	combinedFirst = -1
	for _, sv := range combinedSaves {
		combined += sv.tokens
		if combinedFirst < 0 || sv.idx < combinedFirst {
			combinedFirst = sv.idx
		}
	}
	if combined <= 0 || est-combined > pol.SoftTarget {
		t.Fatalf("setup: fold+prune savings %d must reach SoftTarget %d from est %d", combined, pol.SoftTarget, est)
	}
	if est-combined > pol.SoftTarget*80/100 {
		t.Fatalf("setup: post-savings estimate %d must clear 80%% of SoftTarget (%d)", est-combined, pol.SoftTarget*80/100)
	}
	env := a.sweepEnv(prev)
	_, kept := a.elisionInvalidation(live, combinedFirst, combined, env, combinedSaves)
	if warmSweepWorthIt(combined, kept, warmCacheRatio(a.model, env.lastCache), pol.WarmHorizonTurns) {
		t.Fatalf("setup: warm ROI must fail at window pressure so only the H-3 bypass avoids compaction (S=%d K=%d)", combined, kept)
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if s.bodyCount() != 0 {
		t.Fatalf("window pressure: the deterministic fold+prune must avoid autoCompact (summary requests=%d)", s.bodyCount())
	}
	for _, e := range a.entries {
		if e.Type == session.TypeCompaction {
			t.Fatalf("window pressure: no LLM compaction when fold+prune clears 80%% of SoftTarget: %+v", e.Compaction)
		}
	}
	stubs := session.ElidedStubs(a.entries)
	if _, ok := stubs[folded.ID]; !ok {
		t.Fatal("window pressure: foldAndPruneToTarget must fold the completed turn")
	}
	if _, ok := stubs[old.ID]; !ok {
		t.Fatalf("window pressure: foldAndPruneToTarget must prune the aged result (stubs=%v)", stubs)
	}
	if got := a.ContextTokens(); got > pol.SoftTarget {
		t.Fatalf("estimate after fold+prune = %d, want <= SoftTarget %d", got, pol.SoftTarget)
	}
}

// A rewrite earlier in the same preflight (an earlier sweep or fold) already
// forfeited the prompt cache: the warm ROI guard must not block the forced
// SoftTarget fold + prune because the cache it would measure no longer
// exists (M-1 rewriteSeq guard).
func TestSoftTargetFoldForfeitsWarmCacheROI(t *testing.T) {
	a, _, foldedID, oldID := softTargetFoldSetup(t)
	pol := a.Policy()
	seq := a.rewriteSeq
	a.mu.Lock()
	a.rewriteSeq++ // an earlier rewrite in this preflight forfeited the cache
	a.mu.Unlock()
	a.foldAndPruneToTarget(pol, seq, a.Budget())
	stubs := session.ElidedStubs(a.entries)
	if _, ok := stubs[foldedID]; !ok {
		t.Fatal("a forfeited cache must let foldAndPruneToTarget fold the completed turn")
	}
	if _, ok := stubs[oldID]; !ok {
		t.Fatalf("a forfeited cache must let foldAndPruneToTarget prune the aged result (stubs=%v)", stubs)
	}
	if got := a.ContextTokens(); got > pol.SoftTarget {
		t.Fatalf("estimate after forced fold+prune = %d, want <= SoftTarget %d", got, pol.SoftTarget)
	}
}

// M-2(a): a cold (resumed turn 0) cache is already forfeit, so the warm ROI
// guard must not block a deterministic prune that brings the estimate under
// SoftTarget — and no compaction runs.
func TestSoftTargetColdCachePruneAvoidsCompaction(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":5}}`)
	a.opts.Env.Commands = allowAll{}
	a.resumed = true // resumed session, turn 0: the cache is cold
	appendUser(t, a, "go")
	// The stale saving stays under AgedGateCold (6K) and ElideMinTokens (6K),
	// so prepareRequest's leading cold elide(false) leaves it alone; only the
	// forced SoftTarget prune can take it.
	appendToolResult(t, a, "dup", strings.Repeat("x", 20_000), "") // ≈5K tokens, stale below
	appendToolResult(t, a, "dup", "ok", "")
	for i := 0; i < 3; i++ {
		appendToolResult(t, a, fmt.Sprintf("tail %d", i), strings.Repeat("t", 30_000), "")
	}
	live, _ := a.liveEntries()
	est := a.ContextTokens()
	pv := a.previewSweep(live, compact.Prev{}, a.Policy())
	remain := est - pv.saved
	if remain <= 0 {
		t.Fatalf("setup: preview saved %d exceeds est %d", pv.saved, est)
	}
	tgt := remain + 1000 // just above the post-prune estimate
	a.opts.Config.Context.TargetTokens = &tgt
	pol := a.Policy()
	if pol.SoftTarget != tgt {
		t.Fatalf("setup: SoftTarget = %d, want %d", pol.SoftTarget, tgt)
	}
	if ram := pol.SoftTarget * 80 / 100; remain <= ram {
		t.Fatalf("setup: post-prune estimate %d must stay above 80%% of target (%d) to exercise the guard", remain, ram)
	}
	if warmSweepWorthIt(pv.saved, pv.keptSuffix, warmCacheRatio(a.model, pv.lastCache), pol.WarmHorizonTurns) {
		t.Fatalf("setup: warm ROI must fail so only the cold-cache rule lets the prune run (S=%d K=%d)", pv.saved, pv.keptSuffix)
	}
	if a.warmCacheNow() {
		t.Fatal("setup: a resumed turn 0 must be cold")
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if s.bodyCount() != 0 {
		t.Fatalf("cold cache: the deterministic prune must avoid compaction (summary requests=%d)", s.bodyCount())
	}
	for _, e := range a.entries {
		if e.Type == session.TypeCompaction {
			t.Fatalf("cold cache: no compaction when the prune reaches SoftTarget: %+v", e.Compaction)
		}
	}
	if got := a.ContextTokens(); got > pol.SoftTarget {
		t.Fatalf("estimate after prune = %d, want <= SoftTarget %d", got, pol.SoftTarget)
	}
	elided := false
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil && len(e.Elision.IDs) > 0 {
			elided = true
		}
	}
	if !elided {
		t.Fatal("the forced prune must persist an elision stub")
	}
}

// M-2(b): when even the effective forced sweep leaves the estimate above
// SoftTarget, the pre-compaction elide is skipped so the compaction runs once
// on the full un-stubbed history (no elide-then-compact sawtooth).
func TestSoftTargetUnsavableSkipsPreCompactionElision(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS"))
	// A moderate cache-discount route (R = 5 < 10) keeps the SoftTarget
	// escalation active; at R >= 10 a warm high-discount route defers it
	// (TestSoftTargetWarmHighDiscountDefersEscalation).
	a, _, evs := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0.5}}`)
	a.opts.Env.Commands = allowAll{}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "go "+strings.Repeat("p", 100_000)) // ≈25K tokens that no sweep can remove
	appendToolResult(t, a, "dup", strings.Repeat("x", 120_000), "")
	appendToolResult(t, a, "dup", "ok", "")
	appendToolResult(t, a, "tail", strings.Repeat("t", 8_000), "")
	live, _ := a.liveEntries()
	est := a.ContextTokens()
	pv := a.previewSweep(live, compact.Prev{}, a.Policy())
	remain := est - pv.saved
	tgt := remain - 8000
	if tgt < 16_000 || tgt >= a.Budget().Trigger() {
		t.Fatalf("setup: target %d out of range for remain %d (trigger %d)", tgt, remain, a.Budget().Trigger())
	}
	a.opts.Config.Context.TargetTokens = &tgt
	pol := a.Policy()
	if pol.SoftTarget != tgt {
		t.Fatalf("setup: SoftTarget = %d, want %d", pol.SoftTarget, tgt)
	}
	if remain <= pol.SoftTarget {
		t.Fatalf("setup: the effective sweep must leave %d > SoftTarget %d", remain, pol.SoftTarget)
	}
	if !warmSweepWorthIt(pv.saved, pv.keptSuffix, warmCacheRatio(a.model, pv.lastCache), pol.WarmHorizonTurns) {
		t.Fatalf("setup: ROI must pass so a pre-M-2 pass would elide first (S=%d K=%d)", pv.saved, pv.keptSuffix)
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	sums := summaryBodies(s)
	if len(sums) != 1 {
		t.Fatalf("summary requests = %d, want 1 clean compaction", len(sums))
	}
	payload, _ := json.Marshal(sums[0])
	if !strings.Contains(string(payload), strings.Repeat("x", 200)) || strings.Contains(string(payload), "[pruned shell:") {
		t.Fatal("the futile pre-compaction forced elision must be skipped: the summary sees the un-stubbed result")
	}
	compIdx := -1
	for i, e := range a.entries {
		if e.Type == session.TypeElision && compIdx < 0 {
			t.Fatalf("an elision was persisted before the compaction entry: %+v", e.Elision)
		}
		if e.Type == session.TypeCompaction {
			if compIdx >= 0 {
				t.Fatal("more than one compaction entry")
			}
			compIdx = i
		}
	}
	if compIdx < 0 {
		t.Fatal("compaction entry missing")
	}
	var comp *Compacted
	for _, e := range *evs {
		if c, ok := e.(Compacted); ok {
			c := c
			comp = &c
		}
	}
	if comp == nil || !strings.HasPrefix(comp.Reason, "target ") {
		t.Fatalf("Compacted event = %+v, want a target reason", comp)
	}
}

// M-2(c): on a MidLoopStripSafe route the SoftTarget preview includes the
// piggybacked thinking strip: tool + reasoning savings cross 80% of the target
// so the warm ROI guard is skipped and the forced sweep avoids compaction,
// while the tool-only view alone would fail the guard.
func TestSoftTargetPiggybackPreviewAvoidsCompaction(t *testing.T) {
	s := newScript(t)
	a := startReasoning(t, s)
	// A moderate cache-discount route (R = 8 < 10): crossing 80% of SoftTarget
	// is what skips the warm ROI guard. A high-discount route (R >= 10, e.g.
	// deepseek's 50× pricing) keeps the ROI guard even past 80%.
	a.model.Cost = config.CostConfig{Input: 2, Output: 3, CacheRead: 0.2, CacheWrite: 1.6}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	pol := a.Policy()
	if pol.Name != "balanced" || pol.SoftTarget != 120_000 {
		t.Fatalf("setup: policy %+v, want balanced SoftTarget 120000", pol)
	}
	appendUser(t, a, "go "+strings.Repeat("p", 250_000)) // ≈62.5K tokens
	// The first assistant carries the thinking the piggyback strips; the first
	// two calls share a key so the older result is stale.
	appendThinkCall(t, a, strings.Repeat("t", 100_000), "dup", strings.Repeat("x", 60_000)) // 25K thinking + 15K stale
	appendThinkCall(t, a, "thought-2", "dup", "ok")
	appendThinkCall(t, a, "thought-3", "tail-a", strings.Repeat("y", 50_000))
	appendThinkCall(t, a, "thought-4", "tail-b", strings.Repeat("z", 50_000))
	live, _ := a.liveEntries()
	est := a.ContextTokens()
	pv := a.previewSweep(live, compact.Prev{}, pol)
	tool := a.planElision(live, compact.Prev{}, pol)
	if pv.piggySaved <= 0 || pv.saved <= tool.totalSaved {
		t.Fatalf("setup: preview must include the piggybacked strip (preview=%d tool=%d)", pv.saved, tool.totalSaved)
	}
	if est <= pol.SoftTarget {
		t.Fatalf("setup: est %d must exceed SoftTarget %d", est, pol.SoftTarget)
	}
	if ram := pol.SoftTarget * 80 / 100; est-tool.totalSaved <= ram {
		t.Fatalf("setup: tool-only savings %d must leave est-tool > %d (est %d)", tool.totalSaved, ram, est)
	}
	if warmSweepWorthIt(tool.totalSaved, tool.keptSuffix, warmCacheRatio(a.model, pv.lastCache), pol.WarmHorizonTurns) {
		t.Fatalf("setup: tool-only ROI must fail so only the piggybacked preview avoids compaction (S=%d K=%d)", tool.totalSaved, tool.keptSuffix)
	}
	if est-pv.saved > pol.SoftTarget*80/100 {
		t.Fatalf("setup: effective savings %d must cross 80%% of SoftTarget (est-saved=%d, 80%%=%d)", pv.saved, est-pv.saved, pol.SoftTarget*80/100)
	}
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if s.bodyCount() != 0 {
		t.Fatalf("the piggybacked sweep must avoid compaction (requests=%d)", s.bodyCount())
	}
	var el *session.Elision
	for _, e := range a.entries {
		if e.Type == session.TypeCompaction {
			t.Fatalf("no compaction when the piggybacked sweep reaches SoftTarget: %+v", e.Compaction)
		}
		if e.Type == session.TypeElision && e.Elision != nil && e.Elision.StripThinkingBeforeID != "" {
			el = e.Elision
		}
	}
	if el == nil || el.Tokens < pv.saved {
		t.Fatalf("elision = %+v, want the piggybacked strip persisted with ~%d tokens", el, pv.saved)
	}
	if got := a.ContextTokens(); got > pol.SoftTarget {
		t.Fatalf("estimate after the sweep = %d, want <= SoftTarget %d", got, pol.SoftTarget)
	}
}

// softTargetWarmDeferred pins the deferral predicate's branches: on a warm
// budget below window pressure, SoftTarget compaction is deferred only for a
// priced route whose published cache prices give R >= 10; a cold cache, a
// resumed first request, an unpriced route, a moderate-discount route and
// genuine window pressure (>= 80% of the trigger) all keep the escalation.
// The end-to-end behavior is TestWarmHighDiscountRouteRespectsROI's 125k arm.
func TestSoftTargetWarmHighDiscountDefersEscalation(t *testing.T) {
	const highDiscount = `"m2":{"contextWindow":1000000,"maxOutputTokens":65536,"cost":{"input":0.15,"output":1.2,"cacheRead":0.003,"cacheWrite":0.15}}`
	s := newScript(t)
	a, _, _ := startTestWith(t, s, `"model":"fake/m2"`, highDiscount)
	if !a.model.CostKnown || warmCacheRatio(a.model, 0) != 50 {
		t.Fatalf("setup: fake/m2 must be priced at R=50 (known=%v ratio=%v)", a.model.CostKnown, warmCacheRatio(a.model, 0))
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	b := a.Budget()
	pol := a.Policy()
	if b.Trigger() <= 0 {
		t.Fatalf("setup: trigger %d too small", b.Trigger())
	}
	if !a.softTargetWarmDeferred(b, pol) {
		t.Fatalf("warm R=50 route below the trigger must defer (trigger %d)", b.Trigger())
	}
	if !a.Status().TargetDeferred {
		t.Fatal("Status must report the deferred soft target on a warm R=50 route below the trigger")
	}
	if a.softTargetWarmDeferred(compact.Budget{}, pol) {
		t.Fatal("a budget without a trigger must not defer")
	}
	if a.softTargetWarmDeferred(b, compact.Policy{}) {
		t.Fatal("a policy without a warm horizon (compact) must not defer")
	}
	a.lastTurnAt = now.Add(-anthropicCacheTTL) // exactly the write-billed TTL: cold
	if a.softTargetWarmDeferred(b, pol) {
		t.Fatal("a cold cache must not defer")
	}
	if a.Status().TargetDeferred {
		t.Fatal("Status must not report a deferred target on a cold cache")
	}
	a.resumed = true
	a.lastTurnAt = now.Add(-time.Minute)
	if a.softTargetWarmDeferred(b, pol) {
		t.Fatal("a resumed session's first request must not defer")
	}
	a.resumed = false
	a.model.Cost = config.CostConfig{Input: 1, Output: 3, CacheRead: 0.1, CacheWrite: 0.5} // R = 5
	if a.softTargetWarmDeferred(b, pol) {
		t.Fatal("a moderate-discount route (R=5 < 10) must not defer")
	}
	a.model.Cost = config.CostConfig{Input: 0.15, Output: 1.2, CacheRead: 0.003, CacheWrite: 0.15}
	a.model.CostKnown = false
	if a.softTargetWarmDeferred(b, pol) {
		t.Fatal("an unpriced route must not defer")
	}
}

// H-1: a 1M-window, 120K SoftTarget, R=50 route at 610K tokens (within 20%
// of the 750K trigger) must still defer the SoftTarget compaction — the old
// est >= 80% trigger cutoff let the 80%-of-trigger window pressure re-enable
// the escalation, turning a 610K/1M request into an autoCompact("target 120k")
// with a full cache bust. Only the trigger itself (b.Over) may compact.
func TestWarmSoftTargetDefersBelowTriggerAtWindowPressure(t *testing.T) {
	const model = `"m2":{"contextWindow":1000000,"maxOutputTokens":65536,"cost":{"input":0.15,"output":1.2,"cacheRead":0.003,"cacheWrite":0.15}}`
	s := newScript(t)
	a, _, _ := startTestWith(t, s, `"model":"fake/m2"`, model)
	a.opts.Env.Commands = allowAll{}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "go "+strings.Repeat("p", 2_400_000))
	appendToolResult(t, a, "big old", strings.Repeat("o", 160_000), "")
	for i := 0; i < 4; i++ {
		appendErrorToolResult(t, a, fmt.Sprintf("tail %d", i), strings.Repeat("t", 50_000))
	}
	pol := a.Policy()
	b := a.Budget()
	ctx := a.ContextTokens()
	if ctx < b.Trigger()*80/100 || ctx >= b.Trigger() {
		t.Fatalf("setup: ctx %d must sit in window pressure [%d, %d)", ctx, b.Trigger()*80/100, b.Trigger())
	}
	if ctx <= pol.SoftTarget {
		t.Fatalf("setup: ctx %d must exceed SoftTarget %d", ctx, pol.SoftTarget)
	}
	if !a.softTargetWarmDeferred(b, pol) {
		t.Fatal("setup: warm R=50 route below the trigger must defer")
	}
	a.batchesSinceWarmElide = pol.WarmCooldownBatches
	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if s.bodyCount() != 0 {
		t.Fatalf("620K on a 1M window must not call the summarizer (requests=%d)", s.bodyCount())
	}
	for _, e := range a.entries {
		if e.Type == session.TypeCompaction {
			t.Fatalf("warm 1M route below the trigger must not autoCompact to SoftTarget: %+v", e.Compaction)
		}
	}
	if !a.Status().TargetDeferred {
		t.Fatal("Status must report the deferred target while the route is warm")
	}
}
