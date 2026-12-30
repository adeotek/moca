package agent

// The reasoning-required route (DeepSeek's thinking mode) has two wire
// contracts, both proven live in §15 and both broken by the same mistake —
// comparing a persisted thinking block against the *bare* model id:
//
//  1. an assistant turn replayed in a later request must carry the
//     reasoning_content it produced, or the API answers
//     `400 The reasoning_content in the thinking mode must be passed back to
//     the API` and the run dies on the second turn;
//  2. after a compaction the kept tail must not be stripped of that thinking —
//     it is the same history the API demands back.
//
// These tests drive the agent, not the adapter: the bug lived in the seam
// between them (the adapter compared c.Model to req.Model, the bare id, while
// the agent persists the qualified one).

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
)

// reasoningModel is a builtin catalog row that replays reasoning: the label
// and the wire shape matter, the upstream does not (the script server answers).
const reasoningModel = "opencode-go/deepseek-v4.1-flash"

// reasoningTurn is one assistant turn that thinks, then calls a tool.
func reasoningTurn(think string, calls ...[2]string) string {
	out := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"reasoning_content\":%q}}]}\n\n", think)
	return out + toolTurn(calls...)
}

// startReasoning drives an agent on a builtin ReplayReasoning row: the model
// keeps its catalog entry (so ReplayReasoning is on) and only the base URL
// points at the script server.
func startReasoning(t *testing.T, s *scriptServer, mods ...func(*StartOptions)) *Agent {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MOCA_T_KEY", "k")
	cfg, err := config.Parse([]byte(fmt.Sprintf(
		`{"model":%q,"providers":{"opencode-go":{"baseUrl":%q,"apiKey":"env:MOCA_T_KEY"}}}`,
		reasoningModel, s.srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	o := StartOptions{Config: cfg, Workdir: t.TempDir(), Mode: ModeYolo, HTTP: s.srv.Client(), Slug: "r"}
	for _, mod := range mods {
		mod(&o)
	}
	a, err := Start(o)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRequestReplaysReasoningContent(t *testing.T) {
	const think = "the file must be listed first"
	s := newScript(t, reasoningTurn(think, [2]string{"ls", `{}`}), textTurn("done"))
	a := startReasoning(t, s)
	if _, err := a.Run(context.Background(), "list the workdir"); err != nil {
		t.Fatal(err)
	}
	if got := s.bodyCount(); got < 2 {
		t.Fatalf("expected a second request, got %d", got)
	}
	msgs := s.bodies[1]["messages"].([]any)
	var assistant map[string]any
	for _, m := range msgs {
		if mm := m.(map[string]any); mm["role"] == "assistant" {
			assistant = mm
		}
	}
	if assistant == nil {
		t.Fatalf("no assistant turn replayed: %v", msgs)
	}
	if got, _ := assistant["reasoning_content"].(string); got != think {
		t.Fatalf("the replayed assistant turn lost its reasoning_content (v0.7.2's echo compared the block against the bare model id): %v", assistant)
	}
	// The transcript is the other half of the contract: what the agent persists
	// is stamped with the qualified id, which is what the adapter compares to.
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var stamped string
	for _, e := range entries {
		if e.Type != session.TypeMessage || e.Message == nil {
			continue
		}
		for _, c := range e.Message.Content {
			if c.Type == llm.BlockThinking {
				stamped = c.Model
			}
		}
	}
	if stamped != reasoningModel {
		t.Fatalf("persisted thinking block model = %q, want the qualified id %q", stamped, reasoningModel)
	}
}

// TestKeptTailThinkingFollowsTheRoute: a compaction on a reasoning-required
// route keeps the kept tail's thinking blocks; a route that does not need them
// still gets the strip (the token saving is the point there).
func TestKeptTailThinkingFollowsTheRoute(t *testing.T) {
	for _, tc := range []struct {
		model string
		keep  bool
	}{
		{reasoningModel, true},
		{"opencode-go/glm-5.3-flash", false},
	} {
		t.Run(tc.model, func(t *testing.T) {
			s := newScript(t)
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("MOCA_T_KEY", "k")
			cfg, err := config.Parse([]byte(fmt.Sprintf(
				`{"model":%q,"providers":{"opencode-go":{"baseUrl":%q,"apiKey":"env:MOCA_T_KEY"}}}`,
				tc.model, s.srv.URL)))
			if err != nil {
				t.Fatal(err)
			}
			a, err := Start(StartOptions{Config: cfg, Workdir: t.TempDir(), Mode: ModeYolo,
				HTTP: s.srv.Client(), Slug: "c"})
			if err != nil {
				t.Fatal(err)
			}
			// A transcript with a compaction: user, assistant (thinking + call),
			// tool result, summary, user. The assistant turn is in the kept
			// tail (before the compaction entry).
			a.mu.Lock()
			a.entries = append(a.entries,
				session.Entry{ID: "e1", Type: session.TypeMessage, Message: userText("go")},
				session.Entry{ID: "e2", Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
					Content: []llm.ContentBlock{
						{Type: llm.BlockThinking, Text: "reasoned", Model: a.model.Qualified(), Signature: "sig"},
						{Type: llm.BlockText, Text: "listing"},
						{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "call_1", Name: "ls", Input: []byte(`{}`)}},
					}}},
				session.Entry{ID: "e3", Type: session.TypeToolResult, ToolResult: &llm.ToolResult{CallID: "call_1", Content: "a.txt"}},
				session.Entry{ID: "e4", Type: session.TypeCompaction, Compaction: &session.Compaction{
					FirstKeptEntryID: "e1", Summary: "listing the workdir"}},
				session.Entry{ID: "e5", Type: session.TypeMessage, Message: userText("and now?")},
			)
			a.mu.Unlock()

			var kept bool
			for _, m := range a.request(llm.ToolChoiceAuto).Messages {
				for _, c := range m.Content {
					if c.Type == llm.BlockThinking {
						kept = true
					}
				}
			}
			if kept != tc.keep {
				t.Fatalf("kept tail thinking kept = %v, want %v", kept, tc.keep)
			}
		})
	}
}

// M-3: a compaction between turns whose kept tail is a completed turn must
// still strip that turn's thinking (the boundary is a self-boundary when no
// active user turn anchors it). Before the fix the marker pointed at the kept
// turn's own user message (index start), stripping nothing in the kept tail.
func TestCompactionBetweenTurnsStripsKeptTailThinking(t *testing.T) {
	s := newScript(t, textTurn("## Goal\nS"), textTurn("## Turn\nT"))
	a := startReasoning(t, s)
	qual := a.model.Qualified()
	appendUser(t, a, "old")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "old reasoning", Signature: "sig"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c1", Name: "shell", Input: json.RawMessage(`{"command":"run old"}`)}},
		}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		Call: llm.ToolCall{ID: "c1", Name: "shell", Input: json.RawMessage(`{"command":"run old"}`)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c1", Content: strings.Repeat("x", 300_000)}}); err != nil {
		t.Fatal(err)
	}
	appendFinalText(t, a, "done old")
	// The kept tail: a completed turn with its own thinking.
	appendUser(t, a, "kept question")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "kept reasoning", Signature: "sig"},
			{Type: llm.BlockText, Text: "kept answer"},
		}}}); err != nil {
		t.Fatal(err)
	}
	if err := a.CompactWithOptions(context.Background(), CompactOpts{}); err != nil {
		t.Fatal(err)
	}
	var self bool
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil && e.Elision.StripThinkingUpToSelf {
			self = true
		}
	}
	if !self {
		t.Fatal("a between-turns compaction must persist a self-boundary thinking-strip marker")
	}
	var kept []string
	for _, m := range a.request(llm.ToolChoiceAuto).Messages {
		for _, b := range m.Content {
			if b.Type == llm.BlockThinking {
				kept = append(kept, b.Text)
			}
		}
	}
	for _, text := range kept {
		if strings.Contains(text, "kept reasoning") || strings.Contains(text, "old reasoning") {
			t.Fatalf("completed turn thinking survived the between-turns compaction: %q", kept)
		}
	}
}

// M-2: the deterministic fallback is still a compaction boundary on a
// ReplayReasoning route: it persists a thinking-strip marker, resets the
// warm-elide batch counter, and strips completed kept-turn thinking while a
// later active tool turn keeps its own.
func TestCompactDeterministicPersistsStripMarkerAndResetsBatches(t *testing.T) {
	s := newScript(t)
	var events []Event
	a := startReasoning(t, s, func(o *StartOptions) { o.Emit = func(e Event) { events = append(events, e) } })
	qual := a.model.Qualified()
	appendUser(t, a, "huge question")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "old reasoning", Signature: "sig"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c-old", Name: "shell", Input: json.RawMessage(`{"command":"big"}`)}},
		}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: llm.ToolCall{ID: "c-old", Name: "shell", Input: json.RawMessage(`{"command":"big"}`)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c-old", Content: strings.Repeat("a", 300_000)}}); err != nil {
		t.Fatal(err)
	}
	appendFinalText(t, a, "done old")
	appendUser(t, a, "kept question")
	// A stale duplicate pair in the kept completed turn gives the
	// post-compaction forced elide something to prune.
	stale := appendToolResult(t, a, "dup", strings.Repeat("d", 4000), "")
	appendToolResult(t, a, "dup", strings.Repeat("e", 4000), "")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "kept reasoning", Signature: "sig"},
			{Type: llm.BlockText, Text: "kept answer"},
		}}}); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.batchesSinceWarmElide = 4
	a.mu.Unlock()
	if err := a.compactDeterministic(); err != nil {
		t.Fatalf("compactDeterministic: %v", err)
	}
	a.mu.Lock()
	batches := a.batchesSinceWarmElide
	a.mu.Unlock()
	if batches != 0 {
		t.Fatalf("batchesSinceWarmElide = %d after deterministic compaction, want 0", batches)
	}
	entries, _ := session.ReadFile(a.Session().Path())
	if !session.ElidedIDs(entries)[stale.ID] {
		t.Fatal("setup: the post-compaction forced elide must elide the stale duplicate in the kept tail")
	}
	var comp *Compacted
	for _, e := range events {
		if c, ok := e.(Compacted); ok {
			c := c
			comp = &c
		}
	}
	if comp == nil {
		t.Fatal("no Compacted event emitted")
	}
	c, _ := session.LatestCompaction(entries)
	if c == nil {
		t.Fatal("no compaction persisted")
	}
	if got, want := comp.TokensAfter, a.ContextTokens(); got != want {
		t.Fatalf("reported TokensAfter = %d, want post-elision context %d", got, want)
	}
	if comp.TokensAfter >= c.TokensAfter {
		t.Fatalf("reported TokensAfter = %d must reflect the post-compaction elision (persisted projection %d)", comp.TokensAfter, c.TokensAfter)
	}
	var marker bool
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil &&
			(e.Elision.StripThinkingBeforeID != "" || e.Elision.StripThinkingUpToSelf) {
			marker = true
		}
	}
	if !marker {
		t.Fatal("deterministic compaction on ReplayReasoning must persist a thinking-strip marker")
	}
	thinkingTexts := func() []string {
		var out []string
		for _, m := range a.request(llm.ToolChoiceAuto).Messages {
			for _, b := range m.Content {
				if b.Type == llm.BlockThinking {
					out = append(out, b.Text)
				}
			}
		}
		return out
	}
	if got := thinkingTexts(); len(got) != 0 {
		t.Fatalf("completed kept-turn thinking survived the deterministic compaction: %q", got)
	}
	// A new active tool turn appended after the marker keeps its own thinking.
	appendUser(t, a, "active question")
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Model: qual, Text: "active reasoning", Signature: "sig"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c-active", Name: "shell", Input: json.RawMessage(`{"command":"run"}`)}},
		}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: llm.ToolCall{ID: "c-active", Name: "shell", Input: json.RawMessage(`{"command":"run"}`)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c-active", Content: "ok"}}); err != nil {
		t.Fatal(err)
	}
	got := thinkingTexts()
	if len(got) != 1 || got[0] != "active reasoning" {
		t.Fatalf("active tool turn must keep its thinking while the completed turn stays stripped: %q", got)
	}
}

// appendThinkCall appends one assistant message carrying a thinking block
// and a tool call, its tool_use entry and its result — the shape a
// reasoning-replay tool loop persists.
func appendThinkCall(t *testing.T, a *Agent, think, cmd, result string) session.Entry {
	t.Helper()
	call := llm.ToolCall{ID: "call-" + cmd, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":%q}`, cmd))}
	msg, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: think, Model: a.model.Qualified()},
			{Type: llm.BlockToolUse, ToolCall: &call},
		}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: msg.ID, Call: call}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{CallID: call.ID, Content: result}}); err != nil {
		t.Fatal(err)
	}
	return msg
}

func thinkingTexts(msgs []llm.Message) []string {
	var out []string
	for _, m := range msgs {
		for _, c := range m.Content {
			if c.Type == llm.BlockThinking {
				out = append(out, c.Text)
			}
		}
	}
	return out
}

// Wire-replayed thinking accounting by protocol (§14.2): completions echoes
// reasoning text only when ReplayReasoning is on, anthropic counts the text,
// openai-responses counts the opaque encrypted payload when present, and a
// persisted strip boundary excludes the hidden entries.
func TestThinkingWireAccountingByProtocol(t *testing.T) {
	think := llm.ContentBlock{Type: llm.BlockThinking, Model: "p/m", Text: "abcdefgh", Signature: strings.Repeat("s", 400)}
	live := []compact.Entry{
		{ID: "u1", Kind: compact.KindUser, Msg: userText("go")},
		{ID: "a1", Kind: compact.KindAssistant, Msg: &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{think}}},
	}
	completionsReplay := provider.Model{Provider: "p", ID: "m", Protocol: "openai-completions", ReplayReasoning: true}
	completionsPlain := provider.Model{Provider: "p", ID: "m", Protocol: "openai-completions"}
	anthropic := provider.Model{Provider: "p", ID: "m", Protocol: "anthropic-messages", ThinkingMode: "budget"}
	responses := provider.Model{Provider: "p", ID: "m", Protocol: "openai-responses", ThinkingMode: "openai"}
	if got := liveThinkingTokens(live, completionsReplay, 4, nil); got != 2 {
		t.Fatalf("completions replay liveThinkingTokens = %d, want 2 (text only)", got)
	}
	if got := liveThinkingTokens(live, completionsPlain, 4, nil); got != 0 {
		t.Fatalf("plain completions liveThinkingTokens = %d, want 0", got)
	}
	if got := liveThinkingTokens(live, anthropic, 4, nil); got != 2 {
		t.Fatalf("anthropic liveThinkingTokens = %d, want 2", got)
	}
	if got := liveThinkingTokens(live, responses, 4, nil); got != 100 {
		t.Fatalf("responses liveThinkingTokens = %d, want 100 (Signature 400/4)", got)
	}
	if got := liveThinkingTokens(live, completionsReplay, 4, map[string]bool{"a1": true}); got != 0 {
		t.Fatalf("stripped boundary: liveThinkingTokens = %d, want 0", got)
	}
}

// Foreign thinking blocks (stamped with another model) are never wire
// thinking — TransformHistory drops or converts them — so elision accounting
// must neither count them nor advance a strip boundary for them.
func TestForeignThinkingIsNotCountedOrStripped(t *testing.T) {
	a := startReasoning(t, newScript(t))
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "go")
	for i := 0; i < 8; i++ {
		call := llm.ToolCall{ID: fmt.Sprintf("foreign-%d", i), Name: "shell",
			Input: json.RawMessage(fmt.Sprintf(`{"command":"probe %d"}`, i))}
		msg, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
			Content: []llm.ContentBlock{
				{Type: llm.BlockThinking, Model: "other/model", Text: strings.Repeat("t", 40_000)},
				{Type: llm.BlockToolUse, ToolCall: &call},
			}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: msg.ID, Call: call}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{CallID: call.ID, Content: "ok"}}); err != nil {
			t.Fatal(err)
		}
	}
	live, _ := a.liveEntries()
	if got := liveThinkingTokens(live, a.model, 4, nil); got != 0 {
		t.Fatalf("liveThinkingTokens = %d, want 0 for foreign-only thinking", got)
	}
	if plan := a.planReasoningStrip(live, a.model, nil, 2, 4, compact.Prev{}); plan.stripped != 0 || plan.firstIdx >= 0 {
		t.Fatalf("planReasoningStrip credited foreign thinking: %+v", plan)
	}
	a.batchesSinceWarmElide = a.Policy().WarmCooldownBatches
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil && e.Elision.StripThinkingBeforeID != "" {
			t.Fatalf("elide persisted a phantom strip boundary %q for foreign thinking", e.Elision.StripThinkingBeforeID)
		}
	}
}

// Non-ReplayReasoning openai-completions routes already drop BlockThinking
// on the wire: liveThinkingTokens is zero and no reasoning sweep ever runs.
func TestNonReplayCompletionsReportsZeroThinkingAndNeverSweeps(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", "")
	if a.model.Protocol != "openai-completions" || a.model.ReplayReasoning {
		t.Fatalf("setup: model %+v, want a plain openai-completions route", a.model)
	}
	if a.model.ReplaysThinkingOnWire() {
		t.Fatal("plain openai-completions must not report wire-replayed thinking")
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "go")
	for i := 0; i < 8; i++ {
		appendThinkCall(t, a, fmt.Sprintf("think-%02d ", i)+strings.Repeat("t", 20_000), fmt.Sprintf("probe %d", i), "ok")
	}
	live, _ := a.liveEntries()
	if got := liveThinkingTokens(live, a.model, 4, nil); got != 0 {
		t.Fatalf("liveThinkingTokens = %d, want 0 on a dropping route", got)
	}
	a.batchesSinceWarmElide = a.Policy().WarmCooldownBatches
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if n := countElisionEntries(a); n != 0 {
		t.Fatalf("plain completions route wrote %d elision entries, want 0", n)
	}
	// The unanchored estimate does not inflate with dropped thinking text.
	msg := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockThinking, Text: strings.Repeat("x", 40_000)},
		{Type: llm.BlockText, Text: "hi"},
	}}
	if got := compact.MessageCharsOnWire(msg, a.model.ReplaysThinkingOnWire()); got != 2 {
		t.Fatalf("MessageCharsOnWire on a dropping route = %d, want 2", got)
	}
}

// Anthropic adaptive/budget and openai-responses routes never strip
// reasoning mid-loop: adaptive is HistoryBound (no in-place rewrite at all),
// budget and responses are not live-probed strip-safe.
func TestMidLoopStripNeverOnUnverifiedRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, protocol, mode string
	}{
		{"anthropic adaptive", "anthropic-messages", "adaptive"},
		{"anthropic budget", "anthropic-messages", "budget"},
		{"openai responses", "openai-responses", "openai"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, _ := startTestWith(t, newScript(t), "", "")
			a.model.Protocol = tc.protocol
			a.model.ThinkingMode = tc.mode
			a.model.ReplayReasoning = false
			if a.model.MidLoopStripSafe() {
				t.Fatal("setup: an unverified route must not be MidLoopStripSafe")
			}
			if !a.model.ReplaysThinkingOnWire() {
				t.Fatal("setup: the route replays thinking on the wire")
			}
			now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
			a.now = func() time.Time { return now }
			a.lastTurnAt = now.Add(-time.Minute)
			appendUser(t, a, "go")
			for i := 0; i < 8; i++ {
				appendThinkCall(t, a, fmt.Sprintf("think-%02d ", i)+strings.Repeat("t", 24_000), fmt.Sprintf("probe %d", i), "ok")
			}
			pol := a.Policy()
			a.batchesSinceWarmElide = pol.WarmCooldownBatches
			live, _ := a.liveEntries()
			ctx := a.ContextTokens()
			capTok := pol.ReasoningCapAt(ctx)
			if capTok <= 0 || liveThinkingTokens(live, a.model, 4, nil) < capTok {
				t.Fatalf("setup: cap %d must be reached by thinking at ctx %d", capTok, ctx)
			}
			if err := a.elide(false); err != nil {
				t.Fatal(err)
			}
			if n := countElisionEntries(a); n != 0 {
				t.Fatalf("%s wrote %d elision entries, want 0", tc.name, n)
			}
		})
	}
}

// A sweep that already mutates the prefix on a MidLoopStripSafe route
// advances StripThinkingBeforeID for free: the (N − K)-th live assistant
// becomes the boundary, keeping the newest K assistant turns' reasoning (K = 3
// balanced, K = 2 compact) while the audit view keeps every block.
func TestSweepPiggybacksThinkingStripBoundary(t *testing.T) {
	run := func(t *testing.T, profile string, resultChars, wantKeep int) {
		t.Helper()
		a := startReasoning(t, newScript(t))
		if !a.model.MidLoopStripSafe() || !a.model.ReplaysThinkingOnWire() {
			t.Fatalf("setup: %s must be mid-loop-strip-safe (model %+v)", a.model.Qualified(), a.model)
		}
		if profile != "" {
			a.opts.Config.Context.Profile = profile
			a.syncToolCaps()
		}
		pol := a.Policy()
		now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
		a.now = func() time.Time { return now }
		a.lastTurnAt = now.Add(-time.Minute)
		appendUser(t, a, "go")
		var assistants []session.Entry
		for i := 0; i < 4; i++ {
			// The newest batch stays small: at the real 50× deepseek cache
			// discount the sweep must clear S·H > K·(R−1) (K is ~50× S).
			rc := resultChars
			if i == 3 {
				rc = 200
			}
			asst := appendThinkCall(t, a, fmt.Sprintf("thought-%02d ", i)+strings.Repeat("t", 400),
				"same command", strings.Repeat("z", rc))
			assistants = append(assistants, asst)
		}
		a.batchesSinceWarmElide = pol.WarmCooldownBatches
		if err := a.elide(false); err != nil {
			t.Fatal(err)
		}
		var el *session.Elision
		for _, e := range a.entries {
			if e.Type == session.TypeElision && e.Elision != nil {
				el = e.Elision
			}
		}
		if el == nil {
			t.Fatal("setup: the warm sweep must fire")
		}
		want := assistants[len(assistants)-wantKeep].ID
		if el.StripThinkingBeforeID != want {
			t.Fatalf("StripThinkingBeforeID = %q, want the (N-%d)-th assistant %q", el.StripThinkingBeforeID, wantKeep, want)
		}
		entries, err := session.ReadFile(a.Session().Path())
		if err != nil {
			t.Fatal(err)
		}
		auditT := thinkingTexts(session.Messages(entries))
		reqT := thinkingTexts(session.MessagesRequest(entries, nil, a.model.KeepsTailThinking()))
		if len(auditT) != 4 {
			t.Fatalf("audit view lost thinking: %d blocks, want 4", len(auditT))
		}
		if len(reqT) != wantKeep {
			t.Fatalf("request thinking blocks = %d, want the newest %d", len(reqT), wantKeep)
		}
		for i := range reqT {
			if wantText := fmt.Sprintf("thought-%02d ", 4-wantKeep+i); !strings.HasPrefix(reqT[i], wantText) {
				t.Fatalf("request kept thinking %q, want %q", reqT[i][:min(len(reqT[i]), 12)], wantText)
			}
		}
		pre, _ := json.Marshal(a.request(llm.ToolChoiceAuto).Messages)
		post, _ := json.Marshal(TransformHistory(session.MessagesRequest(entries, nil, a.model.KeepsTailThinking()), a.model.Qualified()))
		if string(pre) != string(post) {
			t.Fatalf("resumed request differs from the original:\npre:  %s\npost: %s", pre, post)
		}
	}
	t.Run("balanced keeps newest 3", func(t *testing.T) { run(t, "", 120_000, 3) })
	t.Run("compact keeps newest 2", func(t *testing.T) { run(t, "compact", 20_000, 2) })
}

// buildReasoningPressureAgent builds a balanced deepseek transcript whose
// wire-replayed thinking dominates: the six older assistants carry ~6K
// tokens each and the newest two ~20K tokens each (~76K thinking total).
func buildReasoningPressureAgent(t *testing.T, prompt string) (*Agent, []session.Entry, []string) {
	t.Helper()
	a := startReasoning(t, newScript(t))
	if !a.model.MidLoopStripSafe() {
		t.Fatal("setup: deepseek must be mid-loop-strip-safe")
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, prompt)
	var assistants []session.Entry
	var thoughts []string
	for i := 0; i < 8; i++ {
		chars := 24_000
		if i >= 6 {
			chars = 80_000
		}
		think := fmt.Sprintf("thought-%02d ", i) + strings.Repeat(string(rune('a'+i)), chars)
		thoughts = append(thoughts, think)
		assistants = append(assistants, appendThinkCall(t, a, think, fmt.Sprintf("cmd %d", i), "ok"))
	}
	return a, assistants, thoughts
}

// The standalone reasoning-pressure sweep (§14.2): it fires only when the
// wire-replayed thinking reaches the profile cap, and only through the same
// warm gate a planned sweep uses — a warm net-negative strip is blocked
// below high pressure, high pressure bypasses the ROI check, the audit view
// keeps every thinking block, the request view strips cleanly, and resume
// replays byte-identically.
func TestStandaloneReasoningPressureSweep(t *testing.T) {
	t.Run("warm ROI blocks a net-negative strip", func(t *testing.T) {
		a, _, _ := buildReasoningPressureAgent(t, "go")
		pol := a.Policy()
		if pol.Name != "balanced" {
			t.Fatalf("setup: profile %q, want balanced", pol.Name)
		}
		ctx := a.ContextTokens()
		if ctx >= pol.SoftTarget*85/100 {
			t.Fatalf("setup: ctx %d must stay below 85%% SoftTarget %d", ctx, pol.SoftTarget)
		}
		live, _ := a.liveEntries()
		capTok := pol.ReasoningCapAt(ctx)
		if capTok <= 0 || liveThinkingTokens(live, a.model, 4, nil) < capTok {
			t.Fatalf("setup: cap %d must be reached by thinking at ctx %d", capTok, ctx)
		}
		plan := a.planReasoningStrip(live, a.model, nil, 2, 4, compact.Prev{})
		if plan.stripped < 35_000 || plan.stripped > 37_000 {
			t.Fatalf("setup: stripped S = %d, want ≈36K (six older assistants)", plan.stripped)
		}
		if plan.stripped < pol.AgedGateWarmAt(ctx) {
			t.Fatalf("setup: S=%d must cross the warm gate %d to exercise the ROI check", plan.stripped, pol.AgedGateWarmAt(ctx))
		}
		r := warmCacheRatio(a.model, 0)
		if r != 50 {
			t.Fatalf("warmCacheRatio = %v, want 50 for deepseek pricing", r)
		}
		if warmSweepWorthIt(plan.stripped, plan.keptSuffix, r, pol.WarmHorizonTurns) {
			t.Fatalf("setup: strip must fail ROI (S=%d K=%d R=%v)", plan.stripped, plan.keptSuffix, r)
		}
		a.batchesSinceWarmElide = pol.WarmCooldownBatches
		if err := a.elide(false); err != nil {
			t.Fatal(err)
		}
		if n := countElisionEntries(a); n != 0 {
			t.Fatalf("a warm net-negative reasoning strip must not fire: %d entries", n)
		}
	})
	t.Run("high pressure bypasses ROI, audit preserved, resume identical", func(t *testing.T) {
		a, assistants, thoughts := buildReasoningPressureAgent(t, "go "+strings.Repeat("p", 120_000))
		// Genuine window pressure (ctx >= 80% of the compaction trigger) is
		// what bypasses the warm ROI gate: SoftTarget alone does not on a
		// high-discount route. compactAtPercent 10 puts the trigger at 100k.
		pct := 10
		a.opts.Config.Context.CompactAtPercent = &pct
		pol := a.Policy()
		ctx := a.ContextTokens()
		if trig := a.Budget().Trigger(); ctx < trig*80/100 {
			t.Fatalf("setup: ctx %d must reach 80%% of the trigger %d", ctx, trig*80/100)
		}
		live, _ := a.liveEntries()
		capTok := pol.ReasoningCapAt(ctx)
		if capTok <= 0 || liveThinkingTokens(live, a.model, 4, nil) < capTok {
			t.Fatalf("setup: cap %d must be reached by thinking at ctx %d", capTok, ctx)
		}
		plan := a.planReasoningStrip(live, a.model, nil, 2, 4, compact.Prev{})
		if plan.stripped < 35_000 || plan.stripped < pol.AgedGateWarmAt(ctx) {
			t.Fatalf("setup: S=%d must cross the warm gate %d", plan.stripped, pol.AgedGateWarmAt(ctx))
		}
		if warmSweepWorthIt(plan.stripped, plan.keptSuffix, warmCacheRatio(a.model, 0), pol.WarmHorizonTurns) {
			t.Fatalf("setup: slice must fail ROI (S=%d K=%d)", plan.stripped, plan.keptSuffix)
		}
		a.batchesSinceWarmElide = pol.WarmCooldownBatches
		if err := a.elide(false); err != nil {
			t.Fatal(err)
		}
		var el *session.Elision
		for _, e := range a.entries {
			if e.Type == session.TypeElision && e.Elision != nil {
				el = e.Elision
			}
		}
		if el == nil || el.StripThinkingBeforeID != assistants[6].ID {
			t.Fatalf("standalone strip = %+v, want StripThinkingBeforeID %q (assistant N-2)", el, assistants[6].ID)
		}
		if len(el.IDs) != 0 || len(el.Stubs) != 0 {
			t.Fatalf("standalone reasoning strip must not stub results: %+v", el)
		}
		if el.Tokens != plan.stripped {
			t.Fatalf("persisted Tokens = %d, want stripped S=%d", el.Tokens, plan.stripped)
		}
		entries, err := session.ReadFile(a.Session().Path())
		if err != nil {
			t.Fatal(err)
		}
		auditT := thinkingTexts(session.Messages(entries))
		if len(auditT) != 8 {
			t.Fatalf("audit view lost thinking: %d blocks, want 8", len(auditT))
		}
		for i := range auditT {
			if auditT[i] != thoughts[i] {
				t.Fatalf("audit thinking %d differs from what the model produced", i)
			}
		}
		reqT := thinkingTexts(session.MessagesRequest(entries, nil, a.model.KeepsTailThinking()))
		if len(reqT) != 2 || !strings.HasPrefix(reqT[0], "thought-06 ") || !strings.HasPrefix(reqT[1], "thought-07 ") {
			t.Fatalf("request view must keep only the newest 2 assistants' thinking, got %d blocks", len(reqT))
		}
		pre, _ := json.Marshal(a.request(llm.ToolChoiceAuto).Messages)
		post, _ := json.Marshal(TransformHistory(session.MessagesRequest(entries, nil, a.model.KeepsTailThinking()), a.model.Qualified()))
		if string(pre) != string(post) {
			t.Fatalf("resumed request differs from the original:\npre:  %s\npost: %s", pre, post)
		}
		// A second pass after the cooldown is a no-op: the boundary already
		// hides every assistant before N-2, so there is nothing new to strip.
		a.batchesSinceWarmElide = pol.WarmCooldownBatches
		if err := a.elide(false); err != nil {
			t.Fatal(err)
		}
		if n := countElisionEntries(a); n != 1 {
			t.Fatalf("a repeat pass wrote %d elision entries, want the one boundary", n)
		}
	})
}
