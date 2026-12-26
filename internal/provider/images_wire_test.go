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
	// An image-only result (empty content) must not carry an empty text block:
	// Anthropic rejects empty text blocks with HTTP 400 (L-4).
	only := &llm.ToolResult{CallID: "call_3", Images: []llm.Image{{MediaType: "image/png", Data: "QUJD"}}}
	b3 := a.body(llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
		Type: llm.BlockToolResult, ToolResult: only,
	}}}}})
	raw3, _ := json.Marshal(b3)
	if strings.Contains(string(raw3), `"type":"text"`) {
		t.Fatalf("anthropic empty-content image result carries an empty text block: %s", raw3)
	}
	if !strings.Contains(string(raw3), `"type":"image"`) || !strings.Contains(string(raw3), `"data":"QUJD"`) {
		t.Fatalf("anthropic empty-content image result lost its image: %s", raw3)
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

// A user message merging an image tool result with steering text yields one
// role:user message carrying both the image and the text (no adjacent user
// messages that strict chat templates reject).
func TestImageWireCompletionsMergedSteeringText(t *testing.T) {
	a := &completionsAdapter{m: Model{Protocol: "openai-completions"}}
	body := a.body(llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{
		{Type: llm.BlockToolResult, ToolResult: imageToolResult()},
		{Type: llm.BlockText, Text: "also check the layout"},
	}}}})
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
	var roles []string
	for _, m := range got.Messages {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, ",") != "tool,user" {
		t.Fatalf("roles = %v, want tool,user (no adjacent user): %s", roles, raw)
	}
	// Both the synthetic image parts and the steering text live in that one
	// user message, with the text after the image_url part.
	uc := string(got.Messages[1].Content)
	if !strings.Contains(uc, `"type":"image_url"`) || !strings.Contains(uc, `"text":"also check the layout"`) {
		t.Fatalf("merged user content missing image or steering text: %s", uc)
	}
	if strings.Index(uc, `"type":"image_url"`) > strings.Index(uc, `"text":"also check the layout"`) {
		t.Fatalf("steering text must follow the image part: %s", uc)
	}
	if strings.Contains(string(got.Messages[0].Content), "image_url") {
		t.Fatalf("tool message must stay plain text: %s", got.Messages[0].Content)
	}
}

// Unhydrated images (empty Data or MediaType) are skipped on all three
// adapters, falling back to the plain string tool-result content shape.
func TestImageWireUnhydratedImagesSkipped(t *testing.T) {
	bad := []llm.Image{
		{MediaType: "image/png"}, // no Data
		{Data: "QUJD"},           // no MediaType
		{MediaType: "", Data: ""},
	}
	tr := &llm.ToolResult{CallID: "call_bad", Content: "[image: shot.png, 2x2, image/png, 80 B]", Images: bad}
	msgs := []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: tr}}}}
	rawMsg := `"[image: shot.png, 2x2, image/png, 80 B]"`

	anth := &anthropicAdapter{m: Model{Protocol: "anthropic-messages"}}
	araw, _ := json.Marshal(anth.body(llm.Request{Messages: msgs, MaxTokens: 100}))
	if strings.Contains(string(araw), `"type":"image"`) || !strings.Contains(string(araw), `"content":`+rawMsg) {
		t.Fatalf("anthropic unhydrated images must fall back to string content: %s", araw)
	}

	resp := &responsesAdapter{m: Model{Protocol: "openai-responses"}}
	rraw, _ := json.Marshal(resp.body(llm.Request{Messages: msgs}, false))
	if strings.Contains(string(rraw), `"type":"input_image"`) || !strings.Contains(string(rraw), `"output":`+rawMsg) {
		t.Fatalf("responses unhydrated images must fall back to string output: %s", rraw)
	}

	comp := &completionsAdapter{m: Model{Protocol: "openai-completions"}}
	body := comp.body(llm.Request{Messages: msgs})
	craw, _ := json.Marshal(body)
	var cm struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(craw, &cm); err != nil {
		t.Fatal(err)
	}
	if len(cm.Messages) != 1 || cm.Messages[0]["role"] != "tool" {
		t.Fatalf("completions must emit only the tool message (no synthetic user): %s", craw)
	}
	content, _ := cm.Messages[0]["content"].(string)
	if content != "[image: shot.png, 2x2, image/png, 80 B]" || strings.Contains(content, "image attached") {
		t.Fatalf("completions tool content = %q, want the plain header without the attachment note", content)
	}
}
