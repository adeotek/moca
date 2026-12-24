package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func TestTransformHistory(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "deep thought", Signature: "SIG", Model: "anthropic/claude-x"},
			{Type: llm.BlockThinking, Text: "", Signature: "OMITTED", Model: "anthropic/claude-x"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "toolu_01:weird/id", Name: "ls", Input: json.RawMessage(`{}`)}}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: &llm.ToolResult{CallID: "toolu_01:weird/id", Content: "x"}}}},
	}
	same := TransformHistory(msgs, "anthropic/claude-x")
	if same[1].Content[0].Signature != "SIG" || len(same[1].Content) != 3 {
		t.Fatal("same model: thinking replayed unchanged")
	}
	other := TransformHistory(msgs, "opencode-go/glm-5.3")
	c := other[1].Content
	if len(c) != 2 || c[0].Type != llm.BlockText || c[0].Text != "[prior reasoning]\ndeep thought" {
		t.Fatalf("other model: %+v", c)
	}
	id := c[1].ToolCall.ID
	if id != other[2].Content[0].ToolResult.CallID || strings.ContainsAny(id, ":/") || len(id) > 40 {
		t.Fatalf("ids normalized consistently: %q", id)
	}
	if msgs[1].Content[0].Signature != "SIG" || msgs[1].Content[2].ToolCall.ID != "toolu_01:weird/id" {
		t.Fatal("input must not be mutated (transcript keeps originals)")
	}
}

func TestTransformDropsEmptiedAssistantAndMerges(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "a"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockThinking, Model: "x/y"}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "b"}}},
	}
	out := TransformHistory(msgs, "p/q")
	if len(out) != 1 || len(out[0].Content) != 2 {
		t.Fatalf("empty assistant dropped, users merged: %+v", out)
	}
}

// A thinking block from a different provider sharing the same bare id must not
// replay verbatim: the comparison is on the qualified id.
func TestTransformSameBareIDDifferentProvider(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "theirs", Signature: "SIG", Model: "other/claude-x"}}},
	}
	out := TransformHistory(msgs, "anthropic/claude-x")
	if out[0].Content[0].Type != llm.BlockText || out[0].Content[0].Text != "[prior reasoning]\ntheirs" {
		t.Fatalf("foreign-provider thinking must degrade: %+v", out[0].Content)
	}
}

// A foreign model's reasoning on older assistant messages is dropped entirely;
// only the latest assistant message keeps a bounded tail, and a long one is
// truncated on a rune boundary.
func TestTransformBoundsOlderForeignReasoning(t *testing.T) {
	long := strings.Repeat("r", 5000) + "TAIL"
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q1"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: long, Model: "other/model"},
			{Type: llm.BlockText, Text: "a1"}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q2"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: long, Model: "other/model"},
			{Type: llm.BlockText, Text: "a2"}}},
	}
	out := TransformHistory(msgs, "target/model")
	// First assistant: foreign thinking dropped, text kept.
	for _, b := range out[1].Content {
		if b.Type == llm.BlockThinking || strings.Contains(b.Text, "prior reasoning") {
			t.Fatalf("older foreign reasoning must be dropped: %+v", out[1].Content)
		}
	}
	// Latest assistant: tail-capped, rune-safe, labelled truncated.
	var prior string
	for _, b := range out[3].Content {
		if strings.Contains(b.Text, "prior reasoning") {
			prior = b.Text
		}
	}
	if !strings.HasPrefix(prior, "[prior reasoning (truncated)]\n") || !strings.HasSuffix(prior, "TAIL") {
		t.Fatalf("latest foreign reasoning shape: %q", prior[:min(len(prior), 60)])
	}
	if len(prior) > priorReasoningMaxBytes+len("[prior reasoning (truncated)]\n…") {
		t.Fatalf("latest foreign reasoning not bounded: %d bytes", len(prior))
	}
	// Short foreign reasoning on the latest assistant keeps the plain label.
	short := TransformHistory([]llm.Message{{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockThinking, Text: "short", Model: "other/model"}}}}, "target/model")
	if short[0].Content[0].Text != "[prior reasoning]\nshort" {
		t.Fatalf("short latest reasoning: %q", short[0].Content[0].Text)
	}
}

func TestNormalizeToolID(t *testing.T) {
	if NormalizeToolID("call_abc-1") != "call_abc-1" {
		t.Fatal("valid ids unchanged")
	}
	long := strings.Repeat("a", 41)
	if n := NormalizeToolID(long); len(n) > 40 || n != NormalizeToolID(long) {
		t.Fatal("deterministic and bounded")
	}
}

// Redacted reasoning from another model has nothing worth keeping: its
// placeholder text must not reach the new model as "[prior reasoning]".
func TestTransformDropsRedactedForeignThinking(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "[Reasoning redacted]", Signature: "OPAQUE", Model: "anthropic/claude-x", Redacted: true},
			{Type: llm.BlockText, Text: "answer"}}},
	}
	if got := TransformHistory(msgs, "anthropic/claude-x")[1].Content; len(got) != 2 || !got[0].Redacted {
		t.Fatal("same model keeps the redacted block verbatim")
	}
	got := TransformHistory(msgs, "opencode-go/glm-5.3")[1].Content
	if len(got) != 1 || got[0].Text != "answer" {
		t.Fatalf("foreign redacted thinking must be dropped: %+v", got)
	}
}

// H-1: the [prior reasoning] handoff block on the last foreign-thinking
// assistant message stays byte-stable when the target model answers and a tool
// result returns: anchoring on the last assistant message instead dropped the
// block on step 2, mutating the prefix right after paying the cache write.
func TestTransformForeignHandoffStaysStableAcrossSteps(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q1"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "first foreign thought", Model: "other/model"},
			{Type: llm.BlockText, Text: "a1"}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q2"}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "handoff thought", Model: "other/model"},
			{Type: llm.BlockText, Text: "a2"}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q3"}}},
	}
	first := TransformHistory(msgs, "target/model")
	// A1's older foreign reasoning is dropped; A2 is the handoff turn whose
	// bounded prior reasoning block is kept.
	for _, b := range first[1].Content {
		if strings.Contains(b.Text, "prior reasoning") {
			t.Fatalf("older foreign reasoning must stay dropped: %+v", first[1].Content)
		}
	}
	var handoff string
	for _, b := range first[3].Content {
		if strings.Contains(b.Text, "prior reasoning") {
			handoff = b.Text
		}
	}
	if handoff != "[prior reasoning]\nhandoff thought" {
		t.Fatalf("handoff prior reasoning = %q", handoff)
	}
	// Step 2: the target model answered and the tool result came back. The
	// rendered prefix through the pre-existing messages must be byte-identical.
	next := append(append([]llm.Message{}, msgs...),
		llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "target thought", Model: "target/model"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c1", Name: "ls", Input: json.RawMessage(`{}`)}}}},
		llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{
			{Type: llm.BlockToolResult, ToolResult: &llm.ToolResult{CallID: "c1", Content: "out"}}}},
	)
	second := TransformHistory(next, "target/model")
	if len(second) < len(first) {
		t.Fatalf("step 2 history lost messages: %d < %d", len(second), len(first))
	}
	for i := range first {
		if !reflect.DeepEqual(first[i], second[i]) {
			t.Fatalf("prefix message %d changed on step 2: %+v != %+v", i, first[i], second[i])
		}
	}
}
