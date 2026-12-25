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
	// M-4: the responses wire sends encrypted_content only — the Signature
	// replaces the local summary Text instead of adding to it.
	base := len("summary") + len("answer")
	if got := MessageCharsOnWire(m, true); got != base {
		t.Fatalf("includeSignature omitted: got %d, want %d (Text counted)", got, base)
	}
	if got, want := MessageCharsOnWire(m, true, true), len("encrypted-content-payload")+len("answer"); got != want {
		t.Fatalf("includeSignature true: got %d, want %d (Signature replaces Text)", got, want)
	}
	if got := MessageCharsOnWire(m, false, true); got != len("answer") {
		t.Fatalf("dropping route must ignore signature too: got %d", got)
	}
	msgs := []llm.Message{m}
	if got, want := RequestCharsOnWire("sys", nil, msgs, true, true), 3+len("encrypted-content-payload")+len("answer"); got != want {
		t.Fatalf("RequestCharsOnWire includeSignature = %d, want %d", got, want)
	}
	// No Signature: the Text is what the wire carries.
	plain := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockThinking, Text: "reasoning"},
	}}
	if got, want := MessageCharsOnWire(plain, true, true), len("reasoning"); got != want {
		t.Fatalf("missing signature fallback: got %d, want Text %d", got, want)
	}
	// An anthropic redacted block echoes its Signature data verbatim even
	// without includeSignature (M-4).
	redacted := llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
		{Type: llm.BlockThinking, Redacted: true, Signature: "opaque-redacted"},
	}}
	if got, want := MessageCharsOnWire(redacted, true), len("opaque-redacted"); got != want {
		t.Fatalf("redacted signature: got %d, want %d", got, want)
	}
}
