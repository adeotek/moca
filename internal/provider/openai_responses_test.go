// internal/provider/openai_responses_test.go
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

const responsesStream = `event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","item_id":"rs_1","delta":"plan"}

event: response.output_item.done
data: {"type":"response.output_item.done","item":{"type":"reasoning","id":"rs_1","encrypted_content":"ENC","summary":[{"type":"summary_text","text":"plan"}]}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","delta":"Hello"}

event: response.output_item.added
data: {"type":"response.output_item.added","item":{"type":"function_call","id":"fc_1","call_id":"call_9","name":"read","arguments":""}}

event: response.function_call_arguments.delta
data: {"type":"response.function_call_arguments.delta","item_id":"fc_1","delta":"{\"path\":\"a\"}"}

event: response.output_item.done
data: {"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1","call_id":"call_9","name":"read","arguments":"{\"path\":\"a\"}"}}

event: response.completed
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":50,"output_tokens":7,"input_tokens_details":{"cached_tokens":40}}}}

`

func TestResponsesStream(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, 200, responsesStream, &body, nil)
	defer srv.Close()
	m := Model{ID: "gpt", ThinkingMode: "openai", ThinkingLevelMap: openaiReasoning}
	a := newOpenAIResponses(m, srv.URL, keyCred("K"), srv.Client())
	var calls []*llm.ToolCall
	resp, err := a.Stream(context.Background(), llm.Request{Model: "gpt", System: "sys", MaxTokens: 500, Effort: llm.EffortLow,
		Tools:    []llm.ToolSpec{{Name: "read", Description: "d", Schema: json.RawMessage(`{"type":"object"}`)}},
		Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q"}}}},
	}, func(e llm.Event) {
		if e.Type == llm.EventToolCall {
			calls = append(calls, e.ToolCall)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].ID != "call_9" || string(calls[0].Input) != `{"path":"a"}` {
		t.Fatalf("calls %+v", calls)
	}
	th := resp.Message.Content[0]
	if th.Type != llm.BlockThinking || th.ThinkingID != "rs_1" || th.Signature != "ENC" || th.Text != "plan" {
		t.Fatalf("reasoning %+v", th)
	}
	if resp.Stop != llm.StopToolUse || resp.Usage != (llm.Usage{Input: 10, Output: 7, CacheRead: 40}) {
		t.Fatalf("stop %s usage %+v", resp.Stop, resp.Usage)
	}
	if body["store"] != false || body["instructions"] != "sys" || body["max_output_tokens"].(float64) != 500 {
		t.Fatalf("body %v", body)
	}
	if body["reasoning"].(map[string]any)["effort"] != "low" {
		t.Fatal("effort")
	}
	if !strings.Contains(mustJSON(body["include"]), "reasoning.encrypted_content") {
		t.Fatal("include encrypted reasoning")
	}
}

// When the final reasoning item carries no summary, the streamed
// reasoning_summary_text.delta text must still land in the persisted block.
func TestResponsesReasoningSummaryFallback(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, 200, `event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","item_id":"rs_9","delta":"part1 "}

event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","item_id":"rs_9","delta":"part2"}

event: response.output_item.done
data: {"type":"response.output_item.done","item":{"type":"reasoning","id":"rs_9","encrypted_content":"E2","summary":[]}}

event: response.completed
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":1,"output_tokens":1}}}

`, &body, nil)
	defer srv.Close()
	a := newOpenAIResponses(Model{ID: "gpt", ThinkingMode: "openai", ThinkingLevelMap: openaiReasoning}, srv.URL, keyCred("K"), srv.Client())
	resp, err := a.Stream(context.Background(), llm.Request{Model: "gpt", MaxTokens: 10, Effort: llm.EffortLow}, func(llm.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	th := resp.Message.Content[0]
	if th.Type != llm.BlockThinking || th.Text != "part1 part2" || th.ThinkingID != "rs_9" || th.Signature != "E2" {
		t.Fatalf("summary fallback %+v", th)
	}
}

func TestResponsesTruncatedStream(t *testing.T) {
	srv := sseServer(t, 200, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"cut\"}\n\n", nil, nil)
	defer srv.Close()
	a := newOpenAIResponses(Model{ID: "m", ThinkingMode: "none"}, srv.URL, keyCred("K"), srv.Client())
	_, err := a.Stream(context.Background(), llm.Request{Model: "m", MaxTokens: 10}, func(llm.Event) {})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("clean EOF without response.completed must be an error, got %v", err)
	}
}

func TestResponsesHistoryAndIncomplete(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, 200, `event: response.incomplete
data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":1,"output_tokens":1}}}

`, &body, nil)
	defer srv.Close()
	a := newOpenAIResponses(Model{Provider: "p", ID: "gpt", ThinkingMode: "openai", ThinkingLevelMap: openaiReasoning}, srv.URL, keyCred("K"), srv.Client())
	resp, err := a.Stream(context.Background(), llm.Request{Model: "gpt", MaxTokens: 1, Effort: llm.EffortLow, Messages: []llm.Message{
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, ThinkingID: "rs_1", Signature: "ENC", Model: "p/gpt"},
			{Type: llm.BlockText, Text: "ok"},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "c1", Name: "ls", Input: json.RawMessage(`{}`)}}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: &llm.ToolResult{CallID: "c1", Content: "x"}}}},
	}}, func(llm.Event) {})
	if err != nil || resp.Stop != llm.StopLength {
		t.Fatalf("incomplete → length: %v %s", err, resp.Stop)
	}
	got := mustJSON(body["input"])
	for _, want := range []string{`"type":"reasoning"`, `"encrypted_content":"ENC"`, `"id":"rs_1"`,
		`"type":"output_text"`, `"type":"function_call"`, `"call_id":"c1"`, `"type":"function_call_output"`} {
		if !strings.Contains(got, want) {
			t.Errorf("input missing %s: %s", want, got)
		}
	}
}

func TestResponsesTruncatedFunctionCallKept(t *testing.T) {
	// Kept with its partial arguments: the phase-2 loop attaches the §6 error
	// result for every call of a StopLength turn; the registry reports the
	// invalid JSON if the call ever reaches execution.
	srv := sseServer(t, 200, `event: response.output_item.done
data: {"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"read","arguments":"{\"path\":\"/a"}}

event: response.incomplete
data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":1,"output_tokens":1}}}

`, nil, nil)
	defer srv.Close()
	a := newOpenAIResponses(Model{ID: "m", ThinkingMode: "none"}, srv.URL, keyCred("K"), srv.Client())
	var calls []*llm.ToolCall
	resp, err := a.Stream(context.Background(), llm.Request{Model: "m", MaxTokens: 1}, func(e llm.Event) {
		if e.Type == llm.EventToolCall {
			calls = append(calls, e.ToolCall)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Stop != llm.StopLength {
		t.Fatalf("stop %s, want length", resp.Stop)
	}
	if len(calls) != 1 || string(calls[0].Input) != `{"path":"/a` || json.Valid(calls[0].Input) {
		t.Fatalf("truncated call must be emitted with its partial arguments: %+v", calls)
	}
	if len(resp.Message.Content) != 1 || resp.Message.Content[0].Type != llm.BlockToolUse {
		t.Fatalf("truncated call must be kept for the phase-2 error result: %+v", resp.Message.Content)
	}
}

func TestResponsesHistoryToolInputSanitized(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, 200, `event: response.completed
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":1,"output_tokens":1}}}

`, &body, nil)
	defer srv.Close()
	a := newOpenAIResponses(Model{ID: "m", ThinkingMode: "none"}, srv.URL, keyCred("K"), srv.Client())
	a.Stream(context.Background(), llm.Request{Model: "m", MaxTokens: 1, Messages: []llm.Message{
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "a", Name: "ls"}},
			{Type: llm.BlockToolUse, ToolCall: &llm.ToolCall{ID: "b", Name: "ls", Input: json.RawMessage(`{"path":"/a`)}},
		}},
	}}, func(llm.Event) {})
	got := mustJSON(body["input"])
	if strings.Contains(got, `"arguments":""`) || strings.Count(got, `"arguments":"{}"`) != 2 {
		t.Fatalf("tool input not sanitized: %s", got)
	}
}

// Encrypted reasoning only replays to the model that produced it; anything
// else (an anthropic signature, a glm summary) degrades to labelled text.
func TestResponsesForeignThinking(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, 200, `event: response.completed
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":1,"output_tokens":1}}}

`, &body, nil)
	defer srv.Close()
	a := newOpenAIResponses(Model{Provider: "p", ID: "gpt", ThinkingMode: "none"}, srv.URL, keyCred("K"), srv.Client())
	if _, err := a.Stream(context.Background(), llm.Request{Model: "gpt", MaxTokens: 1, Messages: []llm.Message{
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "from claude", Signature: "ANTHROPIC-SIG", Model: "claude"},
			{Type: llm.BlockThinking, Text: "[Reasoning redacted]", Signature: "ANTHROPIC-DATA", Model: "claude", Redacted: true},
			{Type: llm.BlockThinking, Text: "from glm", Model: "glm"},
			{Type: llm.BlockThinking, Text: "same bare id, other provider", ThinkingID: "rs_x", Signature: "OTHER-ENC", Model: "other/gpt"},
			{Type: llm.BlockThinking, ThinkingID: "rs_1", Signature: "ENC", Model: "p/gpt"},
		}},
	}}, func(llm.Event) {}); err != nil {
		t.Fatal(err)
	}
	got := mustJSON(body["input"])
	for _, bad := range []string{"ANTHROPIC-SIG", "ANTHROPIC-DATA", "OTHER-ENC", `"id":""`} {
		if strings.Contains(got, bad) {
			t.Errorf("foreign reasoning leaked %s: %s", bad, got)
		}
	}
	for _, want := range []string{`"encrypted_content":"ENC"`, "[prior reasoning]\\nfrom claude", "[prior reasoning]\\nfrom glm", "[prior reasoning]\\nsame bare id, other provider"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s: %s", want, got)
		}
	}
	if strings.Count(got, `"type":"reasoning"`) != 1 {
		t.Errorf("only the gpt-produced item replays as reasoning: %s", got)
	}
}

func TestResponsesOAuthRouteShaping(t *testing.T) {
	// On the subscription route (docs/specs/oauth-verification.md §2.4):
	// no max_output_tokens, function tools grouped in one namespace, and
	// store/stream as usual.
	var body map[string]any
	srv := sseServer(t, 200, responsesStream, &body, nil)
	defer srv.Close()
	m := Model{Provider: "openai", ID: "gpt", ThinkingMode: "openai", ThinkingLevelMap: openaiReasoning}
	cred := func(context.Context, llm.Request) (Credential, error) {
		return Credential{Token: "AT", OAuth: true}, nil
	}
	a := newOpenAIResponses(m, srv.URL, cred, srv.Client())
	_, err := a.Stream(context.Background(), llm.Request{Model: "gpt", System: "sys", MaxTokens: 500, Effort: llm.EffortLow,
		Tools:    []llm.ToolSpec{{Name: "read", Description: "d", Schema: json.RawMessage(`{"type":"object"}`)}},
		Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "q"}}}},
	}, func(llm.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := body["max_output_tokens"]; ok {
		t.Fatalf("subscription route must omit max_output_tokens: %v", body)
	}
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools: %v", body["tools"])
	}
	ns, _ := tools[0].(map[string]any)
	if ns["type"] != "namespace" || ns["name"] != "moca" || ns["description"] == "" {
		t.Fatalf("tools must be namespaced on the subscription route: %v", ns)
	}
	inner, _ := ns["tools"].([]any)
	if len(inner) != 1 || inner[0].(map[string]any)["name"] != "read" {
		t.Fatalf("inner tools: %v", inner)
	}
	if body["store"] != false || body["stream"] != true || body["instructions"] != "sys" {
		t.Fatalf("store/stream/instructions: %v", body)
	}
}

func TestResponsesCredentialHeaders(t *testing.T) {
	var hdr http.Header
	srv := sseServer(t, 200, `event: response.completed
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":1,"output_tokens":1}}}

`, nil, &hdr)
	defer srv.Close()
	cred := func(context.Context, llm.Request) (Credential, error) {
		return Credential{Token: "K", Headers: map[string]string{"x-opencode-session": "s1"}}, nil
	}
	a := newOpenAIResponses(Model{ID: "m", ThinkingMode: "none"}, srv.URL, cred, srv.Client())
	if _, err := a.Stream(context.Background(), llm.Request{Model: "m", MaxTokens: 16}, func(llm.Event) {}); err != nil {
		t.Fatal(err)
	}
	if hdr.Get("x-opencode-session") != "s1" {
		t.Fatalf("credential headers must be applied: %v", hdr)
	}
}

func TestResponsesCacheKey(t *testing.T) {
	a := newOpenAIResponses(Model{ID: "m"}, "https://api.openai.com/v1", nil, nil).(*responsesAdapter)
	for _, oauth := range []bool{false, true} {
		if v := a.body(llm.Request{Model: "m", CacheKey: "moca-ab12cd34"}, oauth)["prompt_cache_key"]; v != "moca-ab12cd34" {
			t.Fatalf("oauth=%v: %v", oauth, v)
		}
	}
	if _, ok := a.body(llm.Request{Model: "m"}, false)["prompt_cache_key"]; ok {
		t.Fatal("no key, no field")
	}
	// A Responses-compatible server that is not api.openai.com must not
	// receive the key; the subscription route (oauth) still carries it.
	other := newOpenAIResponses(Model{ID: "m"}, "https://opencode.ai/zen/go/v1", nil, nil).(*responsesAdapter)
	if _, ok := other.body(llm.Request{Model: "m", CacheKey: "moca-ab12cd34"}, false)["prompt_cache_key"]; ok {
		t.Fatal("a compatible server must not get prompt_cache_key")
	}
	if v := other.body(llm.Request{Model: "m", CacheKey: "moca-ab12cd34"}, true)["prompt_cache_key"]; v != "moca-ab12cd34" {
		t.Fatalf("the subscription route keeps it: %v", v)
	}
}

// TestResponsesTemperature: the responses body carries temperature only when
// the model row sets one (0 is a value, not absent).
func TestResponsesTemperature(t *testing.T) {
	a := newOpenAIResponses(Model{ID: "gpt"}, "http://x/v1", keyCred("K"), http.DefaultClient).(*responsesAdapter)
	if _, has := a.body(llm.Request{Model: "gpt"}, false)["temperature"]; has {
		t.Fatal("no configured temperature must send no field")
	}
	temp := 0.0
	if got, has := a.body(llm.Request{Model: "gpt", Temperature: &temp}, false)["temperature"]; !has || got != 0.0 {
		t.Fatalf("temperature = %v (has=%v), want 0", got, has)
	}
}

// TestResponsesInStreamErrorsAndContentFilter (M-24 & L-14): `event: error`
// classifies overflow/retryable errors consistently, `response.incomplete`
// with `content_filter` maps to StopRefusal, and Usage.Input never goes
// negative when cached_tokens exceeds input_tokens.
func TestResponsesInStreamErrorsAndContentFilter(t *testing.T) {
	errCases := []struct {
		name     string
		sse      string
		overflow bool
		retry    bool
		wantCode int
	}{
		{"error-overflow", "event: error\ndata: {\"type\":\"error\",\"code\":\"context_length_exceeded\",\"message\":\"too long\"}\n\n", true, false, 0},
		{"error-rate-limit", "event: error\ndata: {\"type\":\"error\",\"code\":\"rate_limit_exceeded\",\"message\":\"slow down\"}\n\n", false, true, 429},
		{"error-nested-server", "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"server_error\",\"message\":\"boom\"}}\n\n", false, true, 500},
		{"error-non-retryable", "event: error\ndata: {\"type\":\"error\",\"code\":\"invalid_request_error\",\"message\":\"bad\"}\n\n", false, false, 0},
		{"error-null-code", "event: error\ndata: {\"type\":\"error\",\"code\":null,\"message\":\"bad\"}\n\n", false, false, 0},
		{"error-nested-null-outer-code", "event: error\ndata: {\"type\":\"error\",\"code\":\"rate_limit_exceeded\",\"error\":{\"code\":null,\"message\":\"slow down\"}}\n\n", false, true, 429},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := sseServer(t, 200, tc.sse, nil, nil)
			defer srv.Close()
			a := newOpenAIResponses(Model{ID: "m", ThinkingMode: "none"}, srv.URL, keyCred("K"), srv.Client())
			_, err := a.Stream(context.Background(), llm.Request{Model: "m", MaxTokens: 16}, func(llm.Event) {})
			if err == nil {
				t.Fatal("want error")
			}
			if errors.Is(err, ErrContextOverflow) != tc.overflow {
				t.Fatalf("overflow=%v, want %v (err=%v)", errors.Is(err, ErrContextOverflow), tc.overflow, err)
			}
			if retryable(err) != tc.retry {
				t.Fatalf("retryable=%v, want %v (err=%v)", retryable(err), tc.retry, err)
			}
			if tc.wantCode != 0 {
				var he *HTTPError
				if !errors.As(err, &he) || he.Status != tc.wantCode {
					t.Fatalf("status=%v, want HTTP %d", err, tc.wantCode)
				}
			}
		})
	}

	// content_filter -> StopRefusal, and cached_tokens > input_tokens clamps to 0.
	srv := sseServer(t, 200, `event: response.incomplete
data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"usage":{"input_tokens":5,"output_tokens":2,"input_tokens_details":{"cached_tokens":25}}}}

`, nil, nil)
	defer srv.Close()
	a := newOpenAIResponses(Model{ID: "m", ThinkingMode: "none"}, srv.URL, keyCred("K"), srv.Client())
	resp, err := a.Stream(context.Background(), llm.Request{Model: "m", MaxTokens: 16}, func(llm.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Stop != llm.StopRefusal {
		t.Fatalf("stop = %s, want refusal", resp.Stop)
	}
	if resp.Usage != (llm.Usage{Input: 0, CacheRead: 25, Output: 2}) {
		t.Fatalf("usage = %+v, want Input clamped to 0", resp.Usage)
	}
}
