package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
)

// appendUser appends a plain user message entry (a turn start).
func appendUser(t *testing.T, a *Agent, text string) session.Entry {
	t.Helper()
	e, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(text)})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// appendToolResult appends an assistant tool-calling message, its tool_use and
// one shell result with the given content. final adds a trailing assistant
// text reply (making the turn complete); without it the turn is in progress.
func appendToolResult(t *testing.T, a *Agent, cmd, content, final string) session.Entry {
	t.Helper()
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
		Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "calling"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "call-" + cmd, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":%q}`, cmd))}}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: llm.ToolCall{ID: "call-" + cmd, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":%q}`, cmd))},
	}}); err != nil {
		t.Fatal(err)
	}
	r, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "call-" + cmd, Content: content,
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

func foldAgent(t *testing.T, extraTop, extraModels string) (*Agent, string) {
	t.Helper()
	a, work, _ := startTestWith(t, newScript(t), extraTop, extraModels)
	a.opts.Env.Commands = allowAll{}
	return a, work
}

// foldStubs returns the merged stub map of every fold elision.
func foldStubs(a *Agent) map[string]string {
	out := map[string]string{}
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil {
			for id, s := range e.Elision.Stubs {
				out[id] = s
			}
		}
	}
	return out
}

// Completed turns fold; the active turn (open tool call) and the assistant
// replies stay untouched.
func TestFoldCompletedTurnsKeepsActiveTurnAndReplies(t *testing.T) {
	a, _ := foldAgent(t, "", "")
	appendUser(t, a, "first")
	r1 := appendToolResult(t, a, "step one", strings.Repeat("a", 8000), "done one")
	appendUser(t, a, "second")
	r2 := appendToolResult(t, a, "step two", strings.Repeat("b", 8000), "")

	n, saved, err := a.FoldCompletedTurns(1)
	if err != nil || n != 1 || saved <= 0 {
		t.Fatalf("FoldCompletedTurns = %d, %d, %v; want 1 folded result with savings", n, saved, err)
	}
	stubs := foldStubs(a)
	if _, ok := stubs[r1.ID]; !ok {
		t.Fatalf("completed turn's result must be folded: %v", stubs)
	}
	if _, ok := stubs[r2.ID]; ok {
		t.Fatalf("active turn's result must not be folded: %v", stubs)
	}
	// The final text reply survives in the request.
	msgs := a.request(llm.ToolChoiceAuto).Messages
	var texts []string
	for _, m := range msgs {
		for _, b := range m.Content {
			if b.Type == llm.BlockText {
				texts = append(texts, b.Text)
			}
		}
	}
	joined := strings.Join(texts, "\n")
	if !strings.Contains(joined, "done one") || !strings.Contains(joined, "first") {
		t.Fatalf("folded turn lost its prompt or reply: %q", joined)
	}
	stubFound := false
	for _, m := range msgs {
		for _, b := range m.Content {
			if b.ToolResult != nil && strings.Contains(b.ToolResult.Content, "saved to") {
				stubFound = true
			}
		}
	}
	if !stubFound {
		t.Fatal("the folded result's stub carries a spill pointer")
	}
}

// Compact profile: on a warm follow-up prompt, Turn N-2 and older fold while
// the most recent completed turn survives.
func TestFoldCompactProfileKeepsMostRecentCompletedTurn(t *testing.T) {
	a, _ := foldAgent(t, "", "")
	if a.Policy().Name != "compact" {
		t.Fatalf("setup: default test model resolves %q, want compact", a.Policy().Name)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)

	appendUser(t, a, "t1")
	r1 := appendToolResult(t, a, "one", strings.Repeat("a", 12_000), "f1")
	appendUser(t, a, "t2")
	r2 := appendToolResult(t, a, "two", strings.Repeat("b", 12_000), "f2")
	appendUser(t, a, "t3")
	r3 := appendToolResult(t, a, "three", strings.Repeat("c", 12_000), "f3")
	appendUser(t, a, "t4") // the new prompt: active turn

	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	stubs := foldStubs(a)
	if _, ok := stubs[r1.ID]; !ok {
		t.Fatalf("Turn N-2 must fold: %v", stubs)
	}
	if _, ok := stubs[r2.ID]; !ok {
		t.Fatalf("Turn N-2 must fold: %v", stubs)
	}
	if _, ok := stubs[r3.ID]; ok {
		t.Fatalf("Turn N-1 must stay intact on a warm follow-up: %v", stubs)
	}
}

// Balanced profile: a cold cache (past the prefix-LRU TTL) folds every
// completed turn when the foldable volume reaches the policy's cold gate.
func TestFoldColdCacheFoldsCompletedTurns(t *testing.T) {
	a, _ := foldAgent(t, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0}}`)
	if a.Policy().Name != "balanced" {
		t.Fatalf("setup: priced 200K model resolves %q, want balanced", a.Policy().Name)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-61 * time.Minute) // openai-completions CacheWrite==0: 60m prefix-LRU TTL

	appendUser(t, a, "t1")
	r1 := appendToolResult(t, a, "one", strings.Repeat("a", 30_000), "f1")
	appendUser(t, a, "t2")
	r2 := appendToolResult(t, a, "two", strings.Repeat("b", 30_000), "f2")
	appendUser(t, a, "t3") // active prompt

	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	stubs := foldStubs(a)
	if _, ok := stubs[r1.ID]; !ok {
		t.Fatalf("cold-cache fold must include turn 1: %v", stubs)
	}
	if _, ok := stubs[r2.ID]; !ok {
		t.Fatalf("cold-cache fold must include turn 2: %v", stubs)
	}
}

// HistoryBound routes refuse folding (manual /fold gets the sentinel, the
// automatic paths are no-ops).
func TestFoldRefusesHistoryBoundRoutes(t *testing.T) {
	a, _ := foldAgent(t, "", "")
	a.model.ThinkingMode = "adaptive"
	appendUser(t, a, "t1")
	appendToolResult(t, a, "one", strings.Repeat("a", 12_000), "f1")
	if _, _, err := a.FoldCompletedTurns(1); err != ErrFoldHistoryBound {
		t.Fatalf("FoldCompletedTurns on HistoryBound = %v, want ErrFoldHistoryBound", err)
	}
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if len(foldStubs(a)) != 0 {
		t.Fatal("HistoryBound route must not fold on the automatic path")
	}
	if n, _ := a.autoFold(1); n != 0 {
		t.Fatal("autoFold must be a no-op on a HistoryBound route")
	}
}

// ReplayReasoning route: a fold persists a StripThinkingBeforeID marker that
// strips completed turns' thinking from the request while the active
// tool-call chain keeps its reasoning_content; the persisted transcript
// rebuilds byte-identically from file.
func TestFoldReplayReasoningKeepsActiveThinkingAndResumesIdentical(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", "")
	a.opts.Env.Commands = allowAll{}
	a.model.ThinkingMode = "openai"
	a.model.ReplayReasoning = true
	qual := a.model.Qualified()

	// Completed turn 1: thinking + tool call + final reply.
	appendUser(t, a, "first")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "old reasoning trace"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c1", Name: "shell", Input: json.RawMessage(`{"command":"run 1"}`)}},
		}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		Call: llm.ToolCall{ID: "c1", Name: "shell", Input: json.RawMessage(`{"command":"run 1"}`)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c1", Content: strings.Repeat("x", 12000)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "done one"}}}}); err != nil {
		t.Fatal(err)
	}
	// Active turn 2: thinking + tool call whose result has arrived.
	appendUser(t, a, "second")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "active reasoning trace"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c2", Name: "shell", Input: json.RawMessage(`{"command":"run 2"}`)}},
		}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		Call: llm.ToolCall{ID: "c2", Name: "shell", Input: json.RawMessage(`{"command":"run 2"}`)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c2", Content: strings.Repeat("y", 12000)}}); err != nil {
		t.Fatal(err)
	}

	if n, _, err := a.FoldCompletedTurns(1); err != nil || n != 1 {
		t.Fatalf("fold = %d, %v", n, err)
	}
	var marker string
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil && e.Elision.StripThinkingBeforeID != "" {
			marker = e.Elision.StripThinkingBeforeID
		}
	}
	if marker == "" {
		t.Fatal("a ReplayReasoning fold must persist StripThinkingBeforeID")
	}
	req := a.request(llm.ToolChoiceAuto)
	var sawOld, sawActive bool
	for _, m := range req.Messages {
		for _, b := range m.Content {
			if strings.Contains(b.Text, "old reasoning trace") {
				sawOld = true
			}
			if b.Type == llm.BlockThinking && strings.Contains(b.Text, "active reasoning trace") {
				sawActive = true
			}
		}
	}
	if sawOld {
		t.Fatal("completed turn's thinking must be stripped after a ReplayReasoning fold")
	}
	if !sawActive {
		t.Fatal("the active tool-call chain must keep its reasoning_content")
	}

	// Persisted transcript rebuilds the same request view byte-for-byte.
	pre, _ := json.Marshal(req.Messages)
	path := a.Session().Path()
	fileEntries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt := session.MessagesRequest(fileEntries, nil, a.model.KeepsTailThinking())
	post, _ := json.Marshal(TransformHistory(rebuilt, qual))
	if string(pre) != string(post) {
		t.Fatalf("resumed request differs from the persisted one:\npre:  %s\npost: %s", pre, post)
	}
}

// A warm cache in the balanced profile waits out WarmCooldownBatches, then a
// planned warm sweep fires once the aged gate is met.
func TestWarmElisionCooldownAndSweep(t *testing.T) {
	a, _ := foldAgent(t, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0}}`)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "go")
	for i := 0; i < 15; i++ {
		appendToolResult(t, a, fmt.Sprintf("run %d", i), strings.Repeat("z", 12_000)+"\n[exit 0]", "")
	}
	hasElision := func() bool {
		for _, e := range a.entries {
			if e.Type == session.TypeElision && len(e.Elision.IDs) > 0 {
				return true
			}
		}
		return false
	}

	a.batchesSinceWarmElide = 1 // inside the 8-batch cooldown
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if hasElision() {
		t.Fatal("the warm cooldown must suppress an unforced sweep")
	}
	// Once the cooldown has passed the 25% payoff gate (aged >= max(16K, ctx/4))
	// admits the sweep.
	pol := a.Policy()
	a.batchesSinceWarmElide = pol.WarmCooldownBatches
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if !hasElision() {
		t.Fatal("past the cooldown the warm sweep must fire when the aged gate is met")
	}
}

// SoftTarget escalation: a deterministic fold+sweep that reaches the target
// avoids the summarizer call entirely.
func TestSoftTargetSweepAvoidsCompaction(t *testing.T) {
	s := newScript(t)
	a, _, evs := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0}}`)
	a.opts.Env.Commands = allowAll{}
	tgt := 16_000
	a.opts.Config.Context.TargetTokens = &tgt
	if a.Policy().SoftTarget != tgt {
		t.Fatalf("SoftTarget = %d, want %d", a.Policy().SoftTarget, tgt)
	}
	appendUser(t, a, "t1")
	appendToolResult(t, a, "one", strings.Repeat("a", 40_000), "f1")
	appendToolResult(t, a, "two", strings.Repeat("b", 40_000), "f2")
	appendUser(t, a, "current prompt")

	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(a.entries) > 0 {
		for _, e := range a.entries {
			if e.Type == session.TypeCompaction {
				t.Fatal("a fold that reaches the target must avoid a compaction")
			}
		}
	}
	if s.bodyCount() != 0 {
		t.Fatalf("no summarizer call may run when the fold reaches the target: %d requests", s.bodyCount())
	}
	if len(foldStubs(a)) == 0 {
		t.Fatal("the completed turn's results must be folded")
	}
	for _, e := range *evs {
		if _, ok := e.(Compacted); ok {
			t.Fatal("no Compacted event when the fold avoids compaction")
		}
	}
}

// SoftTarget escalation: when the deterministic sweep cannot reach the target
// the compaction runs with a reason on its Compacted event.
func TestSoftTargetSweepThenCompactWithReason(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS"))
	a, _, evs := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0}}`)
	a.opts.Env.Commands = allowAll{}
	tgt := 16_000
	a.opts.Config.Context.TargetTokens = &tgt
	appendUser(t, a, "current prompt")
	// An active-turn result cannot fold; it stays above the target and over
	// keepRecent, so the compaction summarizes it.
	appendToolResult(t, a, "expensive", strings.Repeat("x", 120_000), "")

	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	var comp *Compacted
	for _, e := range *evs {
		if c, ok := e.(Compacted); ok {
			comp = &c
		}
	}
	if comp == nil || comp.Reason != "target 16k" {
		t.Fatalf("Compacted event = %+v, want reason \"target 16k\"", comp)
	}
	if len(summaryBodies(s)) != 1 {
		t.Fatalf("summary requests = %d, want 1", len(summaryBodies(s)))
	}
}

// SoftTarget on a HistoryBound route: in-place fold/prune is skipped and the
// escalation goes straight to a compaction boundary.
func TestSoftTargetHistoryBoundDirectToCompact(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS"))
	a, _, evs := startTestWith(t, s, `"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0}}`)
	a.opts.Env.Commands = allowAll{}
	a.model.ThinkingMode = "adaptive" // HistoryBound
	if !a.model.HistoryBound() {
		t.Fatal("setup: adaptive thinking must be HistoryBound")
	}
	tgt := 16_000
	a.opts.Config.Context.TargetTokens = &tgt
	appendUser(t, a, "t1")
	appendToolResult(t, a, "one", strings.Repeat("a", 40_000), "f1")
	appendUser(t, a, "current prompt")
	appendToolResult(t, a, "expensive", strings.Repeat("x", 120_000), "")

	if err := a.prepareRequest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	var comp *Compacted
	for _, e := range *evs {
		if c, ok := e.(Compacted); ok {
			comp = &c
		}
	}
	if comp == nil || comp.Reason != "target 16k" {
		t.Fatalf("HistoryBound SoftTarget must compact directly with a reason: %+v", comp)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatalf("HistoryBound route must not fold in place: %+v", e.Elision)
		}
	}
}

// /goal round boundary: the completed round's tool scaffolding folds after
// CONTINUE, before the next round starts.
func TestGoalRoundBoundaryFolds(t *testing.T) {
	const bigCmd = "yes x | head -c 20000"
	var calls [][2]string
	for i := 0; i < 5; i++ {
		calls = append(calls, [2]string{"shell", fmt.Sprintf(`{"command":"%s # %d"}`, bigCmd, i)})
	}
	s := newScript(t,
		toolTurn(calls...),
		textTurn("round one done"),
		textTurn("CONTINUE"),
		textTurn("round two done"),
		textTurn("COMPLETE"),
	)
	a, _, _ := startTest(t, s, 40)
	a.opts.Env.Commands = allowAll{}
	if _, err := a.StartGoal(context.Background(), "objective"); err != nil {
		t.Fatal(err)
	}
	if g, ok := a.Goal(); !ok || g.Status != session.GoalComplete {
		t.Fatalf("goal = %+v", g)
	}
	if len(foldStubs(a)) == 0 {
		t.Fatal("a CONTINUE round boundary must fold the completed round's results")
	}
}

// /compact [--all] [focus]: All summarizes the whole live window (no kept
// boundary), Focus reaches the summarizer payload.
func TestCompactWithOptionsAllAndFocus(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nall summarized"))
	a, _, _ := startTestWith(t, s, "", "")
	a.opts.Env.Commands = allowAll{}
	appendUser(t, a, "hello there")
	appendToolResult(t, a, "one", "some output", "done")

	if err := a.CompactWithOptions(context.Background(), CompactOpts{All: true, Focus: "keep the API names"}); err != nil {
		t.Fatal(err)
	}
	payload := ""
	msgs, _ := s.bodies[0]["messages"].([]any)
	if len(msgs) > 0 {
		if last, ok := msgs[len(msgs)-1].(map[string]any); ok {
			payload, _ = last["content"].(string)
		}
	}
	if !strings.Contains(payload, "Focus instructions from the user: keep the API names") {
		t.Fatalf("focus instructions missing from the summarizer payload: %q", payload)
	}
	var comp *session.Compaction
	for _, e := range a.entries {
		if e.Type == session.TypeCompaction {
			comp = e.Compaction
		}
	}
	if comp == nil || comp.FirstKeptEntryID != "" {
		t.Fatalf("--all must keep nothing (FirstKeptEntryID empty): %+v", comp)
	}
	if live, _ := a.liveEntries(); len(live) != 0 {
		t.Fatalf("--all leaves an empty live window, got %d entries", len(live))
	}
	// The rebuilt request starts with the summary and replays no old message.
	msgsOut := a.request(llm.ToolChoiceAuto).Messages
	if len(msgsOut) != 1 || !strings.HasPrefix(msgsOut[0].Content[0].Text, "[Summary of earlier conversation]") {
		t.Fatalf("--all rebuild: %+v", msgsOut)
	}
}

// A warm compact-profile Turn N-2 fold folds tool results but never strips
// reasoning: the thinking-strip marker belongs to cold-cache folds,
// compactions and other clean boundaries only (cache rule, §14.2).
func TestCompactWarmFoldDoesNotStripReasoning(t *testing.T) {
	a, _ := foldAgent(t, "", "")
	a.model.ThinkingMode = "openai"
	a.model.ReplayReasoning = true
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "t1")
	appendToolResult(t, a, "one", strings.Repeat("a", 12_000), "f1")
	appendUser(t, a, "t2")
	appendToolResult(t, a, "two", strings.Repeat("b", 12_000), "f2")
	appendUser(t, a, "t3")
	appendToolResult(t, a, "three", strings.Repeat("c", 12_000), "f3")
	appendUser(t, a, "t4")
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if len(foldStubs(a)) == 0 {
		t.Fatal("setup: warm compact fold must fold Turn N-2")
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil && e.Elision.StripThinkingBeforeID != "" {
			t.Fatalf("a warm Turn N-2 fold must not strip reasoning: %+v", e.Elision)
		}
	}
}

// Mid-turn steering, a progress nudge, or a `!` note lands after a tool
// batch's results but before the model has read them: the active turn is not
// complete and its unread results stay live.
func TestFoldNeverFoldsUnreadToolResults(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	makeAgent := func(t *testing.T) (*Agent, session.Entry) {
		t.Helper()
		a, _ := foldAgent(t, "", "")
		a.now = func() time.Time { return now }
		a.lastTurnAt = now.Add(-61 * time.Minute) // cold: elide(false) folds (60m TTL)
		appendUser(t, a, "t1")
		r := appendToolResult(t, a, "one", strings.Repeat("a", 12_000), "")
		return a, r
	}
	elided := func(a *Agent, id string) bool {
		if _, ok := foldStubs(a)[id]; ok {
			return true
		}
		return session.ElidedIDs(a.entries)[id]
	}
	t.Run("steer", func(t *testing.T) {
		a, r := makeAgent(t)
		appendUser(t, a, "steer now") // applySteering appends a plain user message
		if n, _, err := a.FoldCompletedTurns(1); err != nil || n != 0 {
			t.Fatalf("FoldCompletedTurns = %d, %v; want the unread result kept", n, err)
		}
		if elided(a, r.ID) {
			t.Fatal("steering after a tool batch folded the unread result")
		}
		if err := a.elide(false); err != nil {
			t.Fatal(err)
		}
		if elided(a, r.ID) {
			t.Fatal("cold elide folded an unread result after steering")
		}
	})
	t.Run("progress nudge", func(t *testing.T) {
		a, r := makeAgent(t)
		if err := a.nudge("progress", "act on what you know"); err != nil {
			t.Fatal(err)
		}
		if n, _, err := a.FoldCompletedTurns(1); err != nil || n != 0 {
			t.Fatalf("FoldCompletedTurns = %d, %v; want the unread result kept", n, err)
		}
		if elided(a, r.ID) {
			t.Fatal("a progress nudge let the unread result fold")
		}
		// The nudge belongs to the same turn: once the model answers it, the
		// completed turn folds normally.
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
			Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "answered"}}}}); err != nil {
			t.Fatal(err)
		}
		if n, _, err := a.FoldCompletedTurns(1); err != nil || n != 1 {
			t.Fatalf("FoldCompletedTurns after the reply = %d, %v; want 1", n, err)
		}
		if _, ok := foldStubs(a)[r.ID]; !ok {
			t.Fatal("the completed turn's result must fold once the nudge was answered")
		}
	})
	t.Run("note", func(t *testing.T) {
		a, r := makeAgent(t)
		if err := a.AddNote("ls output"); err != nil {
			t.Fatal(err)
		}
		if n, _, err := a.FoldCompletedTurns(1); err != nil || n != 0 {
			t.Fatalf("FoldCompletedTurns = %d, %v; want the unread result kept", n, err)
		}
		if elided(a, r.ID) {
			t.Fatal("a `!` note let the unread result fold")
		}
	})
}

// Between turns (no new user prompt yet), /fold must still strip the
// completed turn's reasoning_content: the boundary is a self-boundary when no
// later user turn anchors it.
func TestFoldBetweenTurnsStripsCompletedThinking(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", "")
	a.opts.Env.Commands = allowAll{}
	a.model.ThinkingMode = "openai"
	a.model.ReplayReasoning = true
	qual := a.model.Qualified()
	appendUser(t, a, "first")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "completed reasoning"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c1", Name: "shell", Input: json.RawMessage(`{"command":"run"}`)}},
		}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		Call: llm.ToolCall{ID: "c1", Name: "shell", Input: json.RawMessage(`{"command":"run"}`)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c1", Content: strings.Repeat("x", 12_000)}}); err != nil {
		t.Fatal(err)
	}
	appendFinalText(t, a, "done one")

	if n, _, err := a.FoldCompletedTurns(1); err != nil || n != 1 {
		t.Fatalf("fold = %d, %v; want 1", n, err)
	}
	var self bool
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil && e.Elision.StripThinkingUpToSelf {
			self = true
		}
	}
	if !self {
		t.Fatal("a between-turns fold must persist a self-boundary thinking strip")
	}
	var kept []string
	for _, m := range a.request(llm.ToolChoiceAuto).Messages {
		for _, b := range m.Content {
			if b.Type == llm.BlockThinking {
				kept = append(kept, b.Text)
			}
		}
	}
	if len(kept) != 0 {
		t.Fatalf("completed turn thinking survived a between-turns fold: %q", kept)
	}
}

// H-2: an incomplete turn between two completed turns is never folded even
// though its entries lie inside the selected completed span: only results of
// the selected completed turns fold.
func TestFoldSkipsIncompleteTurnBetweenCompletedTurns(t *testing.T) {
	a, _ := foldAgent(t, "", "")
	appendUser(t, a, "t1")
	r1 := appendToolResult(t, a, "one", strings.Repeat("a", 8000), "done one")
	appendUser(t, a, "t2")
	r2 := appendToolResult(t, a, "two", strings.Repeat("b", 8000), "") // no final reply: incomplete
	appendUser(t, a, "t3")
	r3 := appendToolResult(t, a, "three", strings.Repeat("c", 8000), "done three")

	n, saved, err := a.FoldCompletedTurns(1)
	if err != nil || n != 2 || saved <= 0 {
		t.Fatalf("FoldCompletedTurns = %d, %d, %v; want the two completed turns folded", n, saved, err)
	}
	stubs := foldStubs(a)
	if _, ok := stubs[r1.ID]; !ok {
		t.Fatalf("completed turn 1 result must fold: %v", stubs)
	}
	if _, ok := stubs[r3.ID]; !ok {
		t.Fatalf("completed turn 3 result must fold: %v", stubs)
	}
	if _, ok := stubs[r2.ID]; ok {
		t.Fatal("an incomplete turn between completed turns must not be folded")
	}
}
