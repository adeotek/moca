package provider

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func imageToolResult() *llm.ToolResult {
	return &llm.ToolResult{
		CallID:  "call_1",
		Content: "[image: shot.png, 2x2, image/png, 80 B]",
		Images: []llm.Image{{
			MediaType: "image/png", Data: "QUJD", SHA256: "abc", Width: 2, Height: 2, Bytes: 3,
		}},
	}
}

func imageRequestMessages() []llm.Message {
	return []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
		Type: llm.BlockToolResult, ToolResult: imageToolResult(),
	}}}}
}

func TestImageWireAnthropic(t *testing.T) {
	a := &anthropicAdapter{m: Model{Protocol: "anthropic-messages"}}
	body := a.body(llm.Request{Messages: imageRequestMessages(), MaxTokens: 100})
	raw, _ := json.Marshal(body)
	s := string(raw)
	for _, want := range []string{
		`"type":"tool_result"`,
		`"type":"image"`,
		`"type":"base64"`,
		`"media_type":"image/png"`,
		`"data":"QUJD"`,
		`"text":"[image: shot.png, 2x2, image/png, 80 B]"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("anthropic body missing %s: %s", want, s)
		}
	}
	// No-image results keep the plain string content shape.
	plain := &llm.ToolResult{CallID: "call_2", Content: "plain"}
	b2 := a.body(llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
		Type: llm.BlockToolResult, ToolResult: plain,
	}}}}})
	raw2, _ := json.Marshal(b2)
	if !strings.Contains(string(raw2), `"content":"plain"`) {
		t.Fatalf("anthropic plain tool result changed shape: %s", raw2)
	}
}

func TestImageWireResponses(t *testing.T) {
	a := &responsesAdapter{m: Model{Protocol: "openai-responses"}}
	body := a.body(llm.Request{Messages: imageRequestMessages()}, false)
	raw, _ := json.Marshal(body)
	s := string(raw)
	for _, want := range []string{
		`"type":"function_call_output"`,
		`"type":"input_text"`,
		`"type":"input_image"`,
		`"image_url":"data:image/png;base64,QUJD"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("responses body missing %s: %s", want, s)
		}
	}
	plain := &llm.ToolResult{CallID: "call_2", Content: "plain"}
	b2 := a.body(llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
		Type: llm.BlockToolResult, ToolResult: plain,
	}}}}}, false)
	raw2, _ := json.Marshal(b2)
	if !strings.Contains(string(raw2), `"output":"plain"`) {
		t.Fatalf("responses plain tool result changed shape: %s", raw2)
	}
}

func TestImageWireCompletionsSyntheticUserMessage(t *testing.T) {
	a := &completionsAdapter{m: Model{Protocol: "openai-completions"}}
	body := a.body(llm.Request{Messages: []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "show me"}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: imageToolResult()}}},
	}})
	raw, _ := json.Marshal(body)
	var got struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 3 {
		t.Fatalf("messages = %d, want user + tool + synthetic user: %s", len(got.Messages), raw)
	}
	if got.Messages[1].Role != "tool" {
		t.Fatalf("second message role = %s, want tool", got.Messages[1].Role)
	}
	var toolContent string
	if err := json.Unmarshal(got.Messages[1].Content, &toolContent); err != nil {
		t.Fatalf("tool content must stay a string: %s", got.Messages[1].Content)
	}
	if !strings.HasSuffix(toolContent, "[image attached in the following user message]") {
		t.Fatalf("tool content lacks the synthetic-user note: %q", toolContent)
	}
	if strings.Contains(string(got.Messages[1].Content), "image_url") {
		t.Fatalf("image_url must not be inside role:tool: %s", raw)
	}
	if got.Messages[2].Role != "user" {
		t.Fatalf("synthetic role = %s, want user", got.Messages[2].Role)
	}
	if !strings.Contains(string(got.Messages[2].Content), `"type":"image_url"`) ||
		!strings.Contains(string(got.Messages[2].Content), `"url":"data:image/png;base64,QUJD"`) {
		t.Fatalf("synthetic user message lacks the image: %s", got.Messages[2].Content)
	}
	if !strings.Contains(string(got.Messages[2].Content), "[images from read tool results above]") {
		t.Fatalf("synthetic user message lacks the text part: %s", got.Messages[2].Content)
	}
}
