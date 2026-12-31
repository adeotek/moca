// internal/provider/catalog_test.go
package provider

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
)

func TestClampEffort(t *testing.T) {
	m := Model{ThinkingMode: "adaptive", ThinkingLevelMap: map[llm.Effort]string{
		llm.EffortLow: "low", llm.EffortMedium: "medium", llm.EffortHigh: "high", llm.EffortMax: "max",
	}}
	cases := map[llm.Effort]llm.Effort{
		llm.EffortOff:     llm.EffortLow, // cannot disable → lowest supported
		llm.EffortMinimal: llm.EffortLow,
		llm.EffortMedium:  llm.EffortMedium,
		llm.EffortXHigh:   llm.EffortHigh, // nearest at or below
		llm.EffortMax:     llm.EffortMax,
	}
	for in, want := range cases {
		if got := m.ClampEffort(in); got != want {
			t.Errorf("Clamp(%s) = %s, want %s", in, got, want)
		}
	}
	none := Model{ThinkingMode: "none"}
	if none.ClampEffort(llm.EffortHigh) != llm.EffortOff {
		t.Fatal("non-thinking model clamps everything to off")
	}
}

func TestDefaultEffort(t *testing.T) {
	m := Model{ThinkingMode: "openai", ThinkingLevelMap: map[llm.Effort]string{llm.EffortLow: "low", llm.EffortHigh: "high"}}
	if m.DefaultEffort() != llm.EffortLow {
		t.Fatal("medium unsupported → clamp(medium)")
	}
}

func TestMaxTokensAndBudget(t *testing.T) {
	m := Model{MaxOutput: 64000, ThinkingMode: "budget"}
	if m.MaxTokens(16384) != 16384 {
		t.Fatal("capped at reserve")
	}
	if (Model{MaxOutput: 8192}).MaxTokens(16384) != 8192 {
		t.Fatal("catalog max wins when smaller")
	}
	if got := m.BudgetTokens(16384, llm.EffortHigh); got != 12288 {
		t.Fatalf("high = 75%% of max_tokens, got %d", got)
	}
	if got := m.BudgetTokens(16384, llm.EffortMax); got != 16384-1024 {
		t.Fatalf("max leaves 1024 tokens of answer room, got %d", got)
	}
	if got := m.BudgetTokens(4096, llm.EffortLow); got != 1024 {
		t.Fatalf("budget floor 1024, got %d", got)
	}
	if got := m.BudgetTokens(2047, llm.EffortMax); got != 0 {
		t.Fatalf("no room for a budget → 0 (thinking off), got %d", got)
	}
}

func TestCostOf(t *testing.T) {
	m := Model{Cost: costM(1.4, 4.4, 0.14, 0)}
	got := m.CostOf(llm.Usage{Input: 1_000_000, Output: 500_000, CacheRead: 2_000_000})
	if math.Abs(got-(1.4+2.2+0.28)) > 1e-9 {
		t.Fatalf("cost %v", got)
	}
}

// wireModel is the row a provider's payload plus the vendor quirk produces for
// an id, without a registry: the catalog-independent stand-in the pins below
// use (a discovered row's own facts are covered by the discovery tests).
func wireModel(providerName, id string) Model {
	m := Model{Provider: providerName, ID: id, Protocol: defaultProtocolFor(providerName),
		ContextWindow: 1_000_000, MaxOutput: 8192, ThinkingMode: "openai"}
	if q, ok := quirkFor(providerName, id); ok {
		m = applyQuirk(m, q, m.ContextWindow > 0, false)
	}
	return m
}

// TestQuirkAndFallbackTablesSane: the two tables that stand in for a payload
// are small and self-consistent. A quirk names a quirk only; a fallback row is
// complete, because it is shown when no payload could describe it.
func TestQuirkAndFallbackTablesSane(t *testing.T) {
	for id, q := range catalogQuirks {
		if id == "" {
			t.Fatal("empty quirk id")
		}
		if q.Provider != "" {
			if _, ok := config.BuiltinProviders[q.Provider]; !ok {
				t.Fatalf("%s: quirk names unknown provider %q", id, q.Provider)
			}
		}
		for _, p := range q.Providers {
			if _, ok := config.BuiltinProviders[p]; !ok {
				t.Fatalf("%s: quirk names unknown provider %q", id, p)
			}
		}
		for lvl := range q.Levels {
			if lvl.Rank() < 0 {
				t.Fatalf("%s: unknown effort level %q", id, lvl)
			}
		}
		if q.Mode != "" && q.Mode != "openai" && q.Mode != "budget" && q.Mode != "adaptive" {
			t.Fatalf("%s: unknown thinking mode %q", id, q.Mode)
		}
	}
	seen := map[string]bool{}
	for _, m := range fallbackCatalog {
		q := m.Qualified()
		if seen[q] {
			t.Fatalf("duplicate fallback row %s", q)
		}
		seen[q] = true
		if m.ContextWindow < config.MinContextWindow || m.MaxOutput <= 0 || m.Protocol == "" || m.ThinkingMode == "" || !m.CostKnown {
			t.Fatalf("incomplete fallback row %+v", m)
		}
		if m.ReplayReasoning && !m.KeepsTailThinking() {
			t.Fatalf("%s requires reasoning replay but would strip the kept tail", q)
		}
	}
	for _, q := range []string{"opencode-go/glm-5.3-flash", "opencode/glm-5.3-flash"} {
		if !seen[q] {
			t.Fatalf("default-model fallback %s missing", q)
		}
	}
}

// TestGLMEffortMapsMatchTheThinkingOnlyServingVariants pins the 2026-10-16
// live-verified reality (zen go; https://opencode.ai/zen/go/v1): glm-5.3 and
// glm-5.3-flash no longer allow disabling thinking ("none" → `[1210] … cannot
// be disabled`), and the variants accept different levels — flash takes
// low|high|max only, so moca's default medium must clamp to low before
// hitting the wire (it used to be sent as-is and 400'd mid-run). kimi-k3
// still disables thinking through "none". The gateway's own payload
// under-reports all three, which is why the quirks carry them.
func TestGLMEffortMapsMatchTheThinkingOnlyServingVariants(t *testing.T) {
	flash := wireModel("opencode-go", "glm-5.3-flash")
	if _, ok := flash.ThinkingLevelMap[llm.EffortOff]; ok {
		t.Fatal("glm-5.3-flash: off must not be mapped (thinking cannot be disabled)")
	}
	if got := flash.ClampEffort(llm.EffortMedium); got != llm.EffortLow {
		t.Fatalf("glm-5.3-flash: default medium clamps to %q, want low", got)
	}
	if got := flash.ClampEffort(llm.EffortMax); got != llm.EffortMax {
		t.Fatalf("glm-5.3-flash: max clamps to %q", got)
	}
	glm := wireModel("opencode-go", "glm-5.3")
	if _, ok := glm.ThinkingLevelMap[llm.EffortOff]; ok {
		t.Fatal("glm-5.3: off must not be mapped (thinking cannot be disabled)")
	}
	if got := glm.ClampEffort(llm.EffortMedium); got != llm.EffortMedium {
		t.Fatalf("glm-5.3: medium clamps to %q, want medium", got)
	}
	if got := glm.ClampEffort(llm.EffortOff); got != llm.EffortMinimal {
		t.Fatalf("glm-5.3: off clamps to %q, want minimal", got)
	}
	if v := wireModel("opencode-go", "kimi-k3").ThinkingLevelMap[llm.EffortOff]; v != "none" {
		t.Fatalf("kimi-k3: off must map to \"none\", got %q", v)
	}
}

// TestHistoryBoundIsAdaptiveOnly (B1.2): exactly the adaptive thinking routes
// bind the history to their thinking prefix; the payload's thinking mode is
// what decides it, so no model needs an entry for this.
func TestHistoryBoundIsAdaptiveOnly(t *testing.T) {
	adaptive := modelFromCached("anthropic", CachedModel{ID: "claude-new", Protocol: "anthropic-messages", Mode: "adaptive", Ctx: 200000}, 0)
	if !adaptive.HistoryBound() {
		t.Fatal("an adaptive row must be history-bound")
	}
	budget := modelFromCached("anthropic", CachedModel{ID: "claude-old", Protocol: "anthropic-messages", Mode: "budget", Ctx: 200000}, 0)
	if budget.HistoryBound() {
		t.Fatal("a budget row must not be history-bound")
	}
	// The openai-responses rows ride the same encrypted-reasoning replay as
	// the anthropic ones; the v0.6.4 probe (§15) settled that a dropped
	// reasoning item next to a kept function_call is accepted, so they stay
	// out of the bound set by evidence, not by omission.
	for _, q := range []string{"opencode-go/glm-5.3-flash", "opencode-go/minimax-m3", "opencode-go/gpt-6-luna",
		"opencode-go/grok-4.7", "openai/gpt-6-astra", "openai/gpt-6-luna"} {
		p, id, _ := strings.Cut(q, "/")
		if m := wireModel(p, id); m.HistoryBound() {
			t.Fatalf("%s must not be history-bound", q)
		}
	}
}

// TestKeepsTailThinkingFollowsReasoningReplay: a compaction's kept tail keeps
// its thinking blocks on the routes that need them back — a preserved-thinking
// route binds the prefix, a reasoning-required route refuses a history where
// its own turns lost reasoning_content — and nowhere else (the strip is the
// token saving there).
func TestKeepsTailThinkingFollowsReasoningReplay(t *testing.T) {
	for _, q := range []string{"opencode-go/deepseek-v4.1-flash", "opencode-go/deepseek-v4-pro",
		"opencode-go/deepseek-v4-flash-vision-exp", "opencode/deepseek-v4.1-flash"} {
		p, id, _ := strings.Cut(q, "/")
		m := wireModel(p, id)
		if !m.ReplayReasoning || !m.KeepsTailThinking() {
			t.Fatalf("%s must replay reasoning and keep the kept tail's thinking", q)
		}
	}
	for _, q := range []string{"opencode-go/glm-5.3-flash", "opencode-go/glm-5.3", "opencode-go/kimi-k3"} {
		p, id, _ := strings.Cut(q, "/")
		if wireModel(p, id).KeepsTailThinking() {
			t.Fatalf("%s must strip the kept tail (it needs no reasoning back)", q)
		}
	}
}

// TestAdaptiveMapIncludesXHigh (B1.2): the adaptive map accepts xhigh, so the
// clamp no longer pulls it down to high.
func TestAdaptiveMapIncludesXHigh(t *testing.T) {
	if v := anthropicAdaptive[llm.EffortXHigh]; v != "xhigh" {
		t.Fatalf("anthropicAdaptive[xhigh] = %q, want \"xhigh\"", v)
	}
	m := modelFromCached("anthropic", CachedModel{ID: "claude-opus-new", Protocol: "anthropic-messages",
		Mode: "adaptive", Ctx: 200000, Efforts: []string{"low", "medium", "high", "xhigh", "max"}}, 0)
	if got := m.ClampEffort(llm.EffortXHigh); got != llm.EffortXHigh {
		t.Fatalf("xhigh clamps to %q on an adaptive model, want xhigh", got)
	}
	// A payload with no effort list falls back to the curated adaptive set.
	quiet := modelFromCached("anthropic", CachedModel{ID: "claude-quiet", Protocol: "anthropic-messages", Mode: "adaptive", Ctx: 200000}, 0)
	if got := quiet.ClampEffort(llm.EffortXHigh); got != llm.EffortXHigh {
		t.Fatalf("the fallback adaptive map must carry xhigh, got %q", got)
	}
}

// Per-route thinking-replay capabilities (§14.2): which protocols put stored
// thinking on the wire, and which routes carry a live-probed mid-loop strip
// permission (quirk-set only — never inferred).
func TestThinkingReplayCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name  string
		m     Model
		wire  bool
		strip bool
	}{
		{"anthropic adaptive", Model{Protocol: "anthropic-messages", ThinkingMode: "adaptive"}, true, false},
		{"anthropic budget", Model{Protocol: "anthropic-messages", ThinkingMode: "budget"}, true, false},
		// Stored signed blocks replay verbatim even when new thinking is off.
		{"anthropic none", Model{Protocol: "anthropic-messages", ThinkingMode: "none"}, true, false},
		{"openai responses", Model{Protocol: "openai-responses", ThinkingMode: "openai"}, true, false},
		{"openai responses none", Model{Protocol: "openai-responses", ThinkingMode: "none"}, true, false},
		{"completions plain", Model{Protocol: "openai-completions", ThinkingMode: "openai"}, false, false},
		// ReplayReasoning echoes on the wire, but MidLoopStripSafe is quirk-only.
		{"completions replay", Model{Protocol: "openai-completions", ReplayReasoning: true}, true, false},
		// thinkingMode none disables new thinking requests but never drops
		// stored wire replay (the provider requires reasoning_content back,
		// and anthropic/responses replay stored blocks the same way).
		{"completions replay thinking none", Model{Protocol: "openai-completions", ReplayReasoning: true, ThinkingMode: "none"}, true, false},
	} {
		if got := tc.m.ReplaysThinkingOnWire(); got != tc.wire {
			t.Errorf("%s: ReplaysThinkingOnWire = %v, want %v", tc.name, got, tc.wire)
		}
		if got := tc.m.MidLoopStripSafe(); got != tc.strip {
			t.Errorf("%s: MidLoopStripSafe = %v, want %v", tc.name, got, tc.strip)
		}
	}
	// The deepseek family quirk marks the live-probed routes (opencode-go and
	// opencode both answered 200 for an omitted/empty older reasoning_content
	// on 2026-12-25).
	q, ok := quirkFor("opencode-go", "deepseek-v4.1-flash")
	if !ok || !q.Replay || !q.MidLoopStrip {
		t.Fatalf("deepseek family quirk = %+v, want Replay+MidLoopStrip", q)
	}
	m := applyQuirk(Model{Provider: "opencode-go", ID: "deepseek-v4.1-flash", Protocol: "openai-completions"}, q, true, false)
	if !m.ReplayReasoning || !m.MidLoopStripSafe() || !m.ReplaysThinkingOnWire() {
		t.Fatalf("deepseek row after quirk = %+v, want replay+strip-safe", m)
	}
	// Other families stay untouched.
	if q, _ := quirkFor("opencode-go", "glm-5.3-flash"); q.MidLoopStrip {
		t.Fatal("glm must not be marked mid-loop-strip-safe")
	}
	// Both fallback rows carry the capability only when the list was never read.
	var seen int
	for _, fm := range fallbackCatalog {
		if fm.ID != "deepseek-v4.1-flash" {
			continue
		}
		seen++
		if !fm.MidLoopStripSafe() || !fm.ReplaysThinkingOnWire() {
			t.Fatalf("fallback %s must be mid-loop-strip-safe: %+v", fm.Qualified(), fm)
		}
	}
	if seen != 2 {
		t.Fatalf("fallback deepseek rows = %d, want 2", seen)
	}
}

// thinkingMode "none" never removes stored wire replay: anthropic/responses
// replay the model's own signed/encrypted blocks and a ReplayReasoning
// completions route still echoes reasoning_content (the DeepSeek contract);
// none only stops new thinking requests.
func TestThinkingModeNoneWireConsistency(t *testing.T) {
	block := llm.ContentBlock{Type: llm.BlockThinking, Model: "p/m", Signature: "sig", Text: "thought", ThinkingID: "r1"}
	msg := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{block, {Type: llm.BlockText, Text: "hi"}}}
	anthModel := Model{Provider: "p", ID: "m", Protocol: "anthropic-messages", ThinkingMode: "none"}
	if !anthModel.ReplaysThinkingOnWire() {
		t.Fatal("anthropic none still replays stored signed thinking")
	}
	anth := &anthropicAdapter{m: anthModel}
	raw, _ := json.Marshal(anth.body(llm.Request{Messages: []llm.Message{msg}, MaxTokens: 10}))
	if !strings.Contains(string(raw), `"type":"thinking"`) || !strings.Contains(string(raw), `"signature":"sig"`) {
		t.Fatalf("anthropic none must replay the stored signed thinking: %s", raw)
	}
	respModel := Model{Provider: "p", ID: "m", Protocol: "openai-responses", ThinkingMode: "none"}
	if !respModel.ReplaysThinkingOnWire() {
		t.Fatal("responses none still replays stored reasoning items")
	}
	resp := &responsesAdapter{m: respModel}
	raw, _ = json.Marshal(resp.body(llm.Request{Messages: []llm.Message{msg}}, false))
	if !strings.Contains(string(raw), `"type":"reasoning"`) || !strings.Contains(string(raw), `"encrypted_content":"sig"`) {
		t.Fatalf("responses none must replay the stored reasoning item: %s", raw)
	}
	compModel := Model{Provider: "p", ID: "m", Protocol: "openai-completions", ReplayReasoning: true, ThinkingMode: "none"}
	if !compModel.ReplaysThinkingOnWire() {
		t.Fatal("completions ReplayReasoning must report wire thinking even with thinking none")
	}
	if !compModel.KeepsTailThinking() {
		t.Fatal("completions ReplayReasoning must keep the kept tail with thinking none")
	}
	comp := &completionsAdapter{m: compModel}
	raw, _ = json.Marshal(comp.body(llm.Request{Messages: []llm.Message{msg}}))
	if !strings.Contains(string(raw), `"reasoning_content":"thought"`) {
		t.Fatalf("completions ReplayReasoning thinking none must still echo stored reasoning_content: %s", raw)
	}
	if strings.Contains(string(raw), `"reasoning_effort"`) {
		t.Fatalf("thinking none must not request new reasoning_effort: %s", raw)
	}
}

// A discovered deepseek-* row whose /models payload publishes no effort list
// (so modelFromCached falls back to ThinkingMode none) is still a
// ReplayReasoning route: it must echo stored reasoning_content like the
// fallback deepseek rows, or DeepSeek answers 400 on the second turn.
func TestDiscoveredDeepSeekWithoutEffortsStillReplays(t *testing.T) {
	m := modelFromCached("custom", CachedModel{ID: "deepseek-r1", Protocol: "openai-completions", Ctx: 128000}, 0)
	if m.ThinkingMode != "none" {
		t.Fatalf("setup: discovered row without efforts = %q thinking mode, want none", m.ThinkingMode)
	}
	q, ok := quirkFor("custom", "deepseek-r1")
	if !ok {
		t.Fatal("setup: the deepseek family quirk must apply")
	}
	m = applyQuirk(m, q, true, false)
	if !m.ReplayReasoning || m.ThinkingMode != "none" {
		t.Fatalf("setup: row after quirk = %+v, want ReplayReasoning with unchanged none mode", m)
	}
	if !m.ReplaysThinkingOnWire() || !m.KeepsTailThinking() {
		t.Fatalf("row = %+v, want wire replay and kept tail", m)
	}
	msg := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockThinking, Model: m.Qualified(), Text: "stored reasoning"},
		{Type: llm.BlockText, Text: "hi"},
	}}
	raw, _ := json.Marshal((&completionsAdapter{m: m}).body(llm.Request{Messages: []llm.Message{msg}}))
	if !strings.Contains(string(raw), `"reasoning_content":"stored reasoning"`) {
		t.Fatalf("discovered deepseek row dropped its reasoning_content echo: %s", raw)
	}
}

// Mid-loop reasoning omission is enabled only on the two gateways live-probed
// on 2026-12-25; every other deepseek-* provider still replays reasoning but
// keeps MidLoopStripSafe false (strict providers 400 on omission).
func TestMidLoopStripScopedToProbedGateways(t *testing.T) {
	for _, providerName := range []string{"opencode-go", "opencode"} {
		q, ok := quirkFor(providerName, "deepseek-v4.1-flash")
		if !ok || !q.Replay || !q.MidLoopStrip {
			t.Errorf("%s deepseek quirk = %+v (ok=%v), want Replay+MidLoopStrip", providerName, q, ok)
		}
	}
	for _, providerName := range []string{"custom", "api.deepseek.com", "deepseek", "vllm"} {
		for _, id := range []string{"deepseek-r1", "deepseek-v4.1-flash"} {
			q, ok := quirkFor(providerName, id)
			if !ok || !q.Replay || q.MidLoopStrip {
				t.Errorf("%s/%s quirk = %+v (ok=%v), want Replay only (no MidLoopStrip)", providerName, id, q, ok)
			}
			m := applyQuirk(Model{Provider: providerName, ID: id, Protocol: "openai-completions"}, q, true, false)
			if !m.ReplaysThinkingOnWire() || m.MidLoopStripSafe() {
				t.Errorf("%s/%s row = %+v, want replay on wire but not mid-loop-strip-safe", providerName, id, m)
			}
		}
	}
}

// The deepseek-v4.1-flash vision quirk was live-probed on 2026-12-30 on
// opencode-go and is scoped to the OpenCode gateways (opencode-go, opencode);
// a deepseek-* id on any other provider stays fail-closed text-only when its
// payload omits vision.
func TestVisionQuirkScopedToProbedGateways(t *testing.T) {
	for _, providerName := range []string{"opencode-go", "opencode"} {
		q, ok := quirkFor(providerName, "deepseek-v4.1-flash")
		if !ok || !q.Vision {
			t.Errorf("%s deepseek-v4.1-flash quirk = %+v (ok=%v), want Vision", providerName, q, ok)
		}
		m := applyQuirk(Model{Provider: providerName, ID: "deepseek-v4.1-flash", Protocol: "openai-completions"}, q, true, false)
		if !m.SupportsVision {
			t.Errorf("%s/deepseek-v4.1-flash must be vision-capable when the payload omits the capability", providerName)
		}
	}
	// Unprobed providers and other ids stay fail-closed.
	for _, tc := range []struct{ provider, id string }{
		{"custom", "deepseek-v4.1-flash"},
		{"api.deepseek.com", "deepseek-v4.1-flash"},
		{"deepseek", "deepseek-v4.1-flash"},
		{"vllm", "deepseek-v4.1-flash"},
		{"opencode-go", "deepseek-r1"},
	} {
		q, _ := quirkFor(tc.provider, tc.id)
		m := applyQuirk(Model{Provider: tc.provider, ID: tc.id, Protocol: "openai-completions"}, q, true, false)
		if q.Vision || m.SupportsVision {
			t.Errorf("%s/%s = quirk %+v model.SupportsVision=%v, want fail-closed", tc.provider, tc.id, q, m.SupportsVision)
		}
	}
	// An explicit payload false still beats the quirk even on a probed gateway.
	q, _ := quirkFor("opencode-go", "deepseek-v4.1-flash")
	m := applyQuirk(Model{Provider: "opencode-go", ID: "deepseek-v4.1-flash", Protocol: "openai-completions"}, q, true, true)
	if m.SupportsVision {
		t.Error("explicit payload vision=false must win over the quirk")
	}
}
