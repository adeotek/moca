package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/adeotek/moca/internal/llm"
)

type anthropicAdapter struct {
	m    Model
	url  string
	cred CredentialFunc
	hc   *http.Client
}

func newAnthropic(m Model, baseURL string, cred CredentialFunc, hc *http.Client) Adapter {
	return &anthropicAdapter{m: m, url: strings.TrimRight(baseURL, "/") + "/v1/messages", cred: cred, hc: hc}
}

// usableImages filters a tool result's images to complete attachments; an
// unhydrated entry (empty Data or unsupported MediaType) would serialize as
// an empty image block the provider rejects with HTTP 400.
func usableImages(imgs []llm.Image) []llm.Image {
	var out []llm.Image
	for _, img := range imgs {
		if llm.IsSupportedImageMediaType(img.MediaType) && img.Data != "" {
			out = append(out, img)
		}
	}
	return out
}

var ephemeral = map[string]string{"type": "ephemeral"}

func (a *anthropicAdapter) body(req llm.Request) map[string]any {
	cache := !req.NoCacheWrite
	b := map[string]any{"model": req.Model, "max_tokens": req.MaxTokens, "stream": true}
	if req.System != "" || req.SystemTail != "" {
		// Two blocks: the cache breakpoint sits on the head, so the
		// per-session date/git lines below it never invalidate the cached
		// prefix (§14). A request without a tail is unchanged — one block.
		blocks := make([]any, 0, 2)
		if req.System != "" {
			head := map[string]any{"type": "text", "text": req.System}
			if cache {
				head["cache_control"] = ephemeral
			}
			blocks = append(blocks, head)
		}
		if req.SystemTail != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": req.SystemTail})
		}
		b["system"] = blocks
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, len(req.Tools))
		for i, t := range req.Tools {
			tools[i] = map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Schema}
		}
		if cache {
			tools[len(tools)-1]["cache_control"] = ephemeral
		}
		b["tools"] = tools
		if req.ToolChoice != "" {
			b["tool_choice"] = map[string]string{"type": string(req.ToolChoice)}
		}
	}
	msgs := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		blocks := make([]map[string]any, 0, len(m.Content))
		for _, c := range m.Content {
			switch c.Type {
			case llm.BlockText:
				blocks = append(blocks, map[string]any{"type": "text", "text": c.Text})
			case llm.BlockThinking:
				switch {
				case !replaysVerbatim(c, a.m.Qualified()):
					// Another model's (or an unsigned) reasoning is a 400 if replayed
					// as thinking; keep what is worth keeping as labelled text (§3).
					// Blocks are compared by their qualified id: two providers can
					// share a bare model id while their thinking is vendor-bound.
					if t := priorReasoningText(c); t != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": t})
					}
				case c.Redacted:
					// Redacted blocks must be echoed back verbatim; filtering
					// them out (or replaying them as thinking) is a 400.
					blocks = append(blocks, map[string]any{"type": "redacted_thinking", "data": c.Signature})
				default:
					blocks = append(blocks, map[string]any{"type": "thinking", "thinking": c.Text, "signature": c.Signature})
				}
			case llm.BlockToolUse:
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": c.ToolCall.ID, "name": c.ToolCall.Name, "input": toolInput(c.ToolCall.Input)})
			case llm.BlockToolResult:
				content := any(c.ToolResult.Content)
				if imgs := usableImages(c.ToolResult.Images); len(imgs) > 0 {
					// Anthropic rejects an empty text block (HTTP 400): only
					// prepend the text part when the result carries one (L-4).
					var parts []map[string]any
					if c.ToolResult.Content != "" {
						parts = append(parts, map[string]any{"type": "text", "text": c.ToolResult.Content})
					}
					for _, img := range imgs {
						parts = append(parts, map[string]any{"type": "image",
							"source": map[string]any{"type": "base64", "media_type": img.MediaType, "data": img.Data}})
					}
					content = parts
				}
				blocks = append(blocks, map[string]any{"type": "tool_result", "tool_use_id": c.ToolResult.CallID,
					"content": content, "is_error": c.ToolResult.IsError})
			}
		}
		if len(blocks) == 0 {
			continue // empty content is a 400; skip the message
		}
		msgs = append(msgs, map[string]any{"role": string(m.Role), "content": blocks})
	}
	if cache && len(msgs) > 0 {
		// Cache breakpoints cannot sit on thinking (or empty text) blocks;
		// use the last eligible block of the last message, mirroring the
		// API's automatic-caching walk-back.
		last := msgs[len(msgs)-1]["content"].([]map[string]any)
		for i := len(last) - 1; i >= 0; i-- {
			t, _ := last[i]["type"].(string)
			if t == "thinking" || t == "redacted_thinking" {
				continue
			}
			if s, _ := last[i]["text"].(string); t == "text" && s == "" {
				continue
			}
			last[i]["cache_control"] = ephemeral
			break
		}
	}
	b["messages"] = msgs
	thinkingSent := false
	switch a.m.ThinkingMode {
	case "adaptive":
		b["thinking"] = map[string]any{"type": "adaptive", "display": "summarized"}
		b["output_config"] = map[string]any{"effort": a.m.ThinkingLevelMap[req.Effort]}
		thinkingSent = true
	case "budget":
		if n := a.m.BudgetTokens(req.MaxTokens, req.Effort); req.Effort != llm.EffortOff && n > 0 {
			b["thinking"] = map[string]any{"type": "enabled", "budget_tokens": n}
			thinkingSent = true
		}
	}
	// Thinking requires default sampling: a temperature on a request that
	// sends a thinking block is a 400, so it is dropped there (the
	// configured value still applies whenever thinking is off).
	if req.Temperature != nil && !thinkingSent {
		b["temperature"] = *req.Temperature
	}
	return b
}

type anthropicEvent struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message struct {
		Usage anthropicUsage `json:"usage"`
	} `json:"message"`
	ContentBlock struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
		Text string `json:"text"`
		Data string `json:"data"`
	} `json:"content_block"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage anthropicUsage `json:"usage"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type anthropicUsage struct {
	Input      int `json:"input_tokens"`
	Output     int `json:"output_tokens"`
	CacheRead  int `json:"cache_read_input_tokens"`
	CacheWrite int `json:"cache_creation_input_tokens"`
}

func (a *anthropicAdapter) headers(ctx context.Context, req llm.Request) (http.Header, error) {
	cred, err := a.cred(ctx, req)
	if err != nil {
		return nil, err
	}
	hdr := http.Header{}
	hdr.Set("anthropic-version", "2023-06-01")
	if cred.OAuth {
		hdr.Set("Authorization", "Bearer "+cred.Token)
	} else {
		hdr.Set("x-api-key", cred.Token)
	}
	for k, v := range cred.Headers {
		hdr.Set(k, v)
	}
	return hdr, nil
}

// Keepalive sends the cached request body with max_tokens=1 and the same
// thinking/output_config parameters as the real request, then consumes the
// SSE stream for its usage. It keeps Anthropic's 5-minute ephemeral cache
// warm during a long blocking shell call. Changing thinking would
// change the request and miss the very cache being kept warm (paying a 1.25×
// write for an entry the next real turn cannot read); a budget-thinking body
// needs max_tokens above budget_tokens, so it returns ErrKeepaliveUnsupported
// and the agent skips the refresh.
func (a *anthropicAdapter) Keepalive(ctx context.Context, req llm.Request) (llm.Usage, error) {
	hdr, err := a.headers(ctx, req)
	if err != nil {
		return llm.Usage{}, err
	}
	body := a.body(req)
	if t, ok := body["thinking"].(map[string]any); ok && t["type"] == "enabled" {
		return llm.Usage{}, ErrKeepaliveUnsupported
	}
	body["max_tokens"] = 1
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, err := post(ctx, a.hc, a.url, hdr, body)
	if err != nil {
		return llm.Usage{}, err
	}
	defer resp.Body.Close()
	var out llm.Usage
	err = readSSE(ctx, resp.Body, stallTimeout, func(_, data string) error {
		var ev anthropicEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return fmt.Errorf("anthropic: bad event: %w", err)
		}
		switch ev.Type {
		case "message_start":
			u := ev.Message.Usage
			out = llm.Usage{Input: u.Input, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Output: u.Output}
		case "message_delta":
			out.Output = ev.Usage.Output
		case "error":
			return fmt.Errorf("anthropic: %s: %s", ev.Error.Type, ev.Error.Message)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	return out, nil
}

func (a *anthropicAdapter) Stream(ctx context.Context, req llm.Request, emit func(llm.Event)) (llm.Response, error) {
	hdr, err := a.headers(ctx, req)
	if err != nil {
		return llm.Response{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, err := post(ctx, a.hc, a.url, hdr, a.body(req))
	if err != nil {
		return llm.Response{}, anthropicOverflow(err)
	}
	defer resp.Body.Close()

	var out llm.Response
	out.Message.Role = llm.RoleAssistant
	blocks := map[int]*llm.ContentBlock{}
	partial := map[int]*strings.Builder{}
	var order []int
	sawStop := false
	err = readSSE(ctx, resp.Body, stallTimeout, func(_, data string) error {
		var ev anthropicEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return fmt.Errorf("anthropic: bad event: %w", err)
		}
		// F-3: a negative index is not a block position in any protocol, and
		// the slices built from it (order, the assembled content) would not
		// survive it — refuse the stream while it is still cheap.
		if ev.Index < 0 {
			return fmt.Errorf("anthropic: stream corruption: content block index %d", ev.Index)
		}
		switch ev.Type {
		case "message_start":
			u := ev.Message.Usage
			out.Usage = llm.Usage{Input: u.Input, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Output: u.Output}
		case "content_block_start":
			if _, exists := blocks[ev.Index]; exists {
				return fmt.Errorf("anthropic: stream corruption: duplicate content block index %d", ev.Index)
			}
			cb := &llm.ContentBlock{}
			switch ev.ContentBlock.Type {
			case "text":
				cb.Type = llm.BlockText
			case "thinking":
				cb.Type, cb.Model = llm.BlockThinking, req.Model
			case "redacted_thinking":
				// The opaque payload arrives complete in `data`; keep it in
				// Signature so the block replays verbatim (never as thinking).
				cb.Type, cb.Model, cb.Redacted, cb.Signature = llm.BlockThinking, req.Model, true, ev.ContentBlock.Data
				cb.Text = "[Reasoning redacted]"
			case "tool_use":
				cb.Type = llm.BlockToolUse
				cb.ToolCall = &llm.ToolCall{ID: ev.ContentBlock.ID, Name: ev.ContentBlock.Name}
				partial[ev.Index] = &strings.Builder{}
			default:
				return nil
			}
			blocks[ev.Index] = cb
			order = append(order, ev.Index)
		case "content_block_delta":
			cb := blocks[ev.Index]
			if cb == nil {
				return nil
			}
			switch ev.Delta.Type {
			case "text_delta":
				cb.Text += ev.Delta.Text
				emit(llm.Event{Type: llm.EventText, Text: ev.Delta.Text})
			case "thinking_delta":
				cb.Text += ev.Delta.Thinking
				emit(llm.Event{Type: llm.EventThinking, Text: ev.Delta.Thinking})
			case "signature_delta":
				cb.Signature += ev.Delta.Signature
			case "input_json_delta":
				// F-3: partial exists only for a tool_use block. Deltas for
				// anything else used to dereference a nil builder.
				b, ok := partial[ev.Index]
				if !ok || b == nil {
					return fmt.Errorf("anthropic: stream corruption: input_json_delta for block %d, which is not a tool_use", ev.Index)
				}
				b.WriteString(ev.Delta.PartialJSON)
			}
		case "content_block_stop":
			if cb := blocks[ev.Index]; cb != nil && cb.Type == llm.BlockToolUse {
				var in string
				if b := partial[ev.Index]; b != nil {
					in = b.String()
				}
				if in == "" {
					in = "{}"
				}
				// Arguments are kept as assembled, even when the output was
				// cut off mid-JSON: the phase-2 loop attaches a §6 error
				// result for every call of a StopLength turn, and the tool
				// registry rejects invalid JSON with its own error result.
				cb.ToolCall.Input = json.RawMessage(in)
				emit(llm.Event{Type: llm.EventToolCall, ToolCall: cb.ToolCall})
			}
		case "message_delta":
			out.Usage.Output = ev.Usage.Output
			out.Stop = anthropicStop(ev.Delta.StopReason)
		case "message_stop":
			sawStop = true
		case "error":
			if ev.Error.Type == "overloaded_error" {
				return &HTTPError{Status: 529, Body: ev.Error.Message}
			}
			return fmt.Errorf("anthropic: %s: %s", ev.Error.Type, ev.Error.Message)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if !sawStop {
		// A clean EOF without the terminal event is a truncated turn.
		return out, io.ErrUnexpectedEOF
	}
	for _, i := range order {
		out.Message.Content = append(out.Message.Content, *blocks[i])
	}
	return out, nil
}

func anthropicStop(s string) llm.StopReason {
	switch s {
	case "tool_use":
		return llm.StopToolUse
	case "max_tokens", "model_context_window_exceeded":
		return llm.StopLength
	case "refusal":
		return llm.StopRefusal
	}
	return llm.StopEnd
}

func anthropicOverflow(err error) error {
	var he *HTTPError
	if errors.As(err, &he) && he.Status == 400 && strings.Contains(he.Body, "prompt is too long") {
		return fmt.Errorf("%w: %s", ErrContextOverflow, he.Body)
	}
	return err
}
