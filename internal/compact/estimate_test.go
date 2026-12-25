package compact

import (
	"encoding/json"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func TestEstimate(t *testing.T) {
	if Tokens(0) != 0 || Tokens(1) != 1 || Tokens(8) != 2 {
		t.Fatal("chars/4 rounded up")
	}
	m := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockText, Text: "abcd"},
		{Type: llm.BlockThinking, Text: "efgh"},
		{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{Name: "ls", Input: json.RawMessage(`{}`)}},
		{Type: llm.BlockToolResult, ToolResult: &llm.ToolResult{Content: "123456"}},
	}}
	if MessageChars(m) != 4+4+2+2+6 {
		t.Fatal(MessageChars(m))
	}
	if RequestChars("sys", []llm.ToolSpec{{Name: "a", Description: "bb", Schema: json.RawMessage(`{}`)}}, []llm.Message{m}) != 3+1+2+2+18 {
		t.Fatal("request chars")
	}
	if UsageTokens(llm.Usage{Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4}) != 10 {
		t.Fatal("usage")
	}
}

// ThinkingChars and the on-wire variants price stored reasoning per route:
// a completions route without ReplayReasoning drops BlockThinking before
// sending, so counting it would overstate the unanchored estimate (§14.2).
func TestEstimateOnWire(t *testing.T) {
	m := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockText, Text: "abcd"},
		{Type: llm.BlockThinking, Text: "efgh", Signature: "sig"},
		{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{Name: "ls", Input: json.RawMessage(`{}`)}},
		{Type: llm.BlockToolResult, ToolResult: &llm.ToolResult{Content: "123456"}},
	}}
	if got := ThinkingChars(m); got != 4+3 {
		t.Fatalf("ThinkingChars = %d, want 7 (text + signature)", got)
	}
	if got := MessageCharsOnWire(m, true); got != MessageChars(m) {
		t.Fatalf("replaying route: MessageCharsOnWire = %d, want MessageChars %d", got, MessageChars(m))
	}
	if got := MessageCharsOnWire(m, false); got != 4+2+2+6 {
		t.Fatalf("dropping route: MessageCharsOnWire = %d, want 14", got)
	}
	tools := []llm.ToolSpec{{Name: "a", Description: "bb", Schema: json.RawMessage(`{}`)}}
	// RequestChars counts only thinking Text (not Signature): 3 sys + 5 tool
	// spec + 14 message = 22 when dropped, 26 when replayed.
	if got := RequestCharsOnWire("sys", tools, []llm.Message{m}, false); got != 22 {
		t.Fatalf("RequestCharsOnWire dropping = %d, want 22", got)
	}
	if got := RequestCharsOnWire("sys", tools, []llm.Message{m}, true); got != 26 {
		t.Fatalf("RequestCharsOnWire replaying = %d, want 26", got)
	}
}

func TestMessageCharsOnWireResponsesSignature(t *testing.T) {
	m := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockThinking, Text: "summary", Signature: "encrypted-content-payload"},
		{Type: llm.BlockText, Text: "answer"},
	}}
	base := MessageChars(m)
	if got := MessageCharsOnWire(m, true); got != base {
		t.Fatalf("includeSignature omitted: got %d, want %d", got, base)
	}
	if got, want := MessageCharsOnWire(m, true, true), base+len("encrypted-content-payload"); got != want {
		t.Fatalf("includeSignature true: got %d, want %d", got, want)
	}
	if got := MessageCharsOnWire(m, false, true); got != len("answer") {
		t.Fatalf("dropping route must ignore signature too: got %d", got)
	}
	msgs := []llm.Message{m}
	if got, want := RequestCharsOnWire("sys", nil, msgs, true, true), 3+base+len("encrypted-content-payload"); got != want {
		t.Fatalf("RequestCharsOnWire includeSignature = %d, want %d", got, want)
	}
}
