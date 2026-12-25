package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/adeotek/moca/internal/llm"
)

type completionsAdapter struct {
	m    Model
	url  string
	cred CredentialFunc
	hc   *http.Client
	// cacheKey: the server is api.openai.com, which takes prompt_cache_key;
	// other OpenAI-compatible servers may reject unknown fields.
	cacheKey bool
}

func newOpenAICompletions(m Model, baseURL string, cred CredentialFunc, hc *http.Client) Adapter {
	u := strings.TrimRight(baseURL, "/") + "/chat/completions"
	official := false
	if pu, err := url.Parse(u); err == nil {
		official = pu.Hostname() == "api.openai.com"
	}
	return &completionsAdapter{m: m, url: u, cred: cred, hc: hc, cacheKey: official}
}

func (a *completionsAdapter) body(req llm.Request) map[string]any {
	var msgs []map[string]any
	if sys := req.FullSystem(); sys != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": sys})
	}
	for _, m := range req.Messages {
		var text, reasoning strings.Builder
		var calls []map[string]any
		var images []llm.Image
		for _, c := range m.Content {
			switch c.Type {
			case llm.BlockText:
				text.WriteString(c.Text)
			case llm.BlockThinking:
				// DeepSeek's thinking mode refuses a replayed assistant turn
				// that drops the reasoning_content it produced ("… must be
				// passed back to the API", a 400 that kills the run), so it
				// goes back on the message it came from. Only when the catalog
				// says the route wants it, and only for this model's own
				// blocks: another model's reasoning is foreign here (§14).
				//
				// Compared by qualified id, like the other two adapters: the
				// agent stamps a persisted thinking block with the qualified
				// model (agent.go, §3), while req.Model is the bare one — a
				// bare comparison here silently matched nothing and dropped
				// every echo on the floor (v0.7.2's echo was inert until
				// v0.7.6).
				if a.m.ReplayReasoning && a.m.ThinkingMode != "none" && m.Role == llm.RoleAssistant &&
					c.Model == a.m.Qualified() && !c.Redacted && c.Text != "" {
					reasoning.WriteString(c.Text)
				}
			case llm.BlockToolUse:
				calls = append(calls, map[string]any{"id": c.ToolCall.ID, "type": "function",
					"function": map[string]any{"name": c.ToolCall.Name, "arguments": string(toolInput(c.ToolCall.Input))}})
			case llm.BlockToolResult:
				content := c.ToolResult.Content
				if imgs := usableImages(c.ToolResult.Images); len(imgs) > 0 {
					// Chat Completions (and most compatible servers) reject
					// image_url inside role: "tool"; the image rides the
					// synthetic user message emitted right after this batch.
					if content != "" {
						content += "\n"
					}
					content += "[image attached in the following user message]"
					images = append(images, imgs...)
				}
				msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": c.ToolResult.CallID, "content": content})
			}
		}
		if len(images) > 0 {
			parts := []map[string]any{{"type": "text", "text": "[images from read tool results above]"}}
			for _, img := range images {
				parts = append(parts, map[string]any{"type": "image_url",
					"image_url": map[string]any{"url": "data:" + img.MediaType + ";base64," + img.Data}})
			}
			if m.Role == llm.RoleUser {
				// A user message can merge a tool result with steering text
				// (session.MessagesRequest coalesces consecutive user-side
				// entries): putting the text inside the same synthetic user
				// message keeps adjacent role:"user" messages from forming,
				// which strict chat templates reject with HTTP 400.
				if text.Len() > 0 {
					parts = append(parts, map[string]any{"type": "text", "text": text.String()})
				}
				msgs = append(msgs, map[string]any{"role": "user", "content": parts})
				continue
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": parts})
		}
		if text.Len() == 0 && calls == nil {
			continue
		}
		msg := map[string]any{"role": string(m.Role), "content": text.String()}
		if reasoning.Len() > 0 {
			msg["reasoning_content"] = reasoning.String()
		}
		if calls != nil {
			msg["tool_calls"] = calls
		}
		msgs = append(msgs, msg)
	}
	b := map[string]any{"model": req.Model, "messages": msgs, "stream": true, "max_tokens": req.MaxTokens,
		"stream_options": map[string]any{"include_usage": true}}
	if a.cacheKey && req.CacheKey != "" {
		b["prompt_cache_key"] = req.CacheKey
	}
	if req.Temperature != nil {
		b["temperature"] = *req.Temperature
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, len(req.Tools))
		for i, t := range req.Tools {
			tools[i] = map[string]any{"type": "function", "function": map[string]any{
				"name": t.Name, "description": t.Description, "parameters": t.Schema}}
		}
		b["tools"] = tools
		if req.ToolChoice != "" {
			b["tool_choice"] = string(req.ToolChoice)
		}
	}
	switch a.m.ThinkingMode {
	case "openai":
		if v := a.m.ThinkingLevelMap[req.Effort]; v != "" {
			b["reasoning_effort"] = v
		}
	case "effort-object":
		// OpenRouter's canonical reasoning control. The alias
		// (reasoning_effort) documents an enum without "max", so the object is
		// the only shape that carries every level moca offers.
		if v := a.m.ThinkingLevelMap[req.Effort]; v != "" {
			b["reasoning"] = map[string]any{"effort": v}
		}
	}
	return b
}

type completionsChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		Prompt     int `json:"prompt_tokens"`
		Completion int `json:"completion_tokens"`
		Details    struct {
			Cached int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string          `json:"message"`
		Type    string          `json:"type"`
		Code    json.RawMessage `json:"code"`
	} `json:"error"`
}

func (a *completionsAdapter) Stream(ctx context.Context, req llm.Request, emit func(llm.Event)) (llm.Response, error) {
	cred, err := a.cred(ctx, req)
	if err != nil {
		return llm.Response{}, err
	}
	hdr := http.Header{}
	if cred.Token != "" { // a local server (ollama) may need no key at all
		hdr.Set("Authorization", "Bearer "+cred.Token)
	}
	for k, v := range cred.Headers {
		hdr.Set(k, v)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, err := post(ctx, a.hc, a.url, hdr, a.body(req))
	if err != nil {
		return llm.Response{}, openaiOverflow(err)
	}
	defer resp.Body.Close()

	var thinking, text strings.Builder
	type pending struct {
		call *llm.ToolCall
		args strings.Builder
	}
	calls := map[int]*pending{}
	out := llm.Response{Stop: llm.StopEnd}
	done := false
	err = readSSE(ctx, resp.Body, stallTimeout, func(_, data string) error {
		if data == "[DONE]" {
			done = true
			return nil
		}
		var ch completionsChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			return fmt.Errorf("openai-completions: bad chunk: %w", err)
		}
		if ch.Error != nil {
			return openaiStreamError("openai-completions", ch.Error.Code, ch.Error.Type, ch.Error.Message)
		}
		if u := ch.Usage; u != nil {
			out.Usage = llm.Usage{Input: max(0, u.Prompt-u.Details.Cached), CacheRead: u.Details.Cached, Output: u.Completion}
		}
		for _, c := range ch.Choices {
			r := c.Delta.ReasoningContent
			if r == "" {
				r = c.Delta.Reasoning
			}
			if r != "" {
				thinking.WriteString(r)
				emit(llm.Event{Type: llm.EventThinking, Text: r})
			}
			if c.Delta.Content != "" {
				text.WriteString(c.Delta.Content)
				emit(llm.Event{Type: llm.EventText, Text: c.Delta.Content})
			}
			for _, tc := range c.Delta.ToolCalls {
				p := calls[tc.Index]
				if p == nil {
					p = &pending{call: &llm.ToolCall{}}
					calls[tc.Index] = p
				}
				if tc.ID != "" {
					p.call.ID = tc.ID
				}
				if tc.Function.Name != "" {
					p.call.Name = tc.Function.Name
				}
				p.args.WriteString(tc.Function.Arguments)
			}
			switch c.FinishReason {
			case "tool_calls":
				out.Stop = llm.StopToolUse
			case "length":
				out.Stop = llm.StopLength
			case "content_filter":
				out.Stop = llm.StopRefusal
			}
			if c.FinishReason != "" {
				done = true
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if !done {
		// A clean EOF without [DONE]/finish_reason is a truncated turn.
		return out, io.ErrUnexpectedEOF
	}
	out.Message.Role = llm.RoleAssistant
	if thinking.Len() > 0 {
		out.Message.Content = append(out.Message.Content, llm.ContentBlock{Type: llm.BlockThinking, Text: thinking.String(), Model: req.Model})
	}
	if text.Len() > 0 {
		out.Message.Content = append(out.Message.Content, llm.ContentBlock{Type: llm.BlockText, Text: text.String()})
	}
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		p := calls[i]
		in := p.args.String()
		if in == "" {
			in = "{}"
		}
		// Kept as assembled, even when cut off mid-JSON: the phase-2 loop
		// attaches a §6 error result for every call of a StopLength turn,
		// and the tool registry rejects invalid JSON itself.
		p.call.Input = json.RawMessage(in)
		emit(llm.Event{Type: llm.EventToolCall, ToolCall: p.call})
		out.Message.Content = append(out.Message.Content, llm.ContentBlock{Type: llm.BlockToolUse, ToolCall: p.call})
	}
	if len(calls) > 0 && out.Stop == llm.StopEnd {
		out.Stop = llm.StopToolUse // some servers send finish_reason "stop" with tool calls
	}
	return out, nil
}

func openaiOverflow(err error) error {
	var he *HTTPError
	if errors.As(err, &he) && he.Status == 400 &&
		(strings.Contains(he.Body, "context_length_exceeded") || strings.Contains(he.Body, "maximum context length")) {
		return fmt.Errorf("%w: %s", ErrContextOverflow, he.Body)
	}
	return err
}

// parseErrorCode decodes an SSE error object's `code` field, which OpenAI
// emits as a string ("context_length_exceeded", "rate_limit_exceeded") and
// OpenRouter/gateways emit as an HTTP status integer (429, 500, 502).
func parseErrorCode(raw json.RawMessage) (str string, status int) {
	if isJSONNull(raw) {
		return "", 0
	}
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return strconv.Itoa(n), n
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if n, err := strconv.Atoi(s); err == nil {
			return s, n
		}
		return s, 0
	}
	return "", 0
}

// openaiStreamError classifies an in-stream SSE error object consistently
// across completions and responses: context overflow becomes ErrContextOverflow
// (triggering compaction), rate-limit and server errors become retryable
// *HTTPError, and everything else stays a non-retryable error.
func openaiStreamError(proto string, codeRaw json.RawMessage, errType, msg string) error {
	code, status := parseErrorCode(codeRaw)
	if code == "context_length_exceeded" ||
		strings.Contains(msg, "context_length_exceeded") ||
		strings.Contains(msg, "maximum context length") {
		return fmt.Errorf("%w: %s", ErrContextOverflow, msg)
	}
	if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || (status >= 500 && status <= 599) {
		return &HTTPError{Status: status, Body: msg}
	}
	switch {
	case code == "rate_limit_exceeded" || errType == "rate_limit_exceeded" ||
		code == "rate_limit_error" || errType == "rate_limit_error":
		return &HTTPError{Status: http.StatusTooManyRequests, Body: msg}
	case code == "server_error" || errType == "server_error" ||
		code == "overloaded_error" || errType == "overloaded_error" ||
		code == "internal_error" || errType == "internal_error" ||
		code == "service_unavailable":
		return &HTTPError{Status: http.StatusInternalServerError, Body: msg}
	}
	if code != "" {
		return fmt.Errorf("%s: %s: %s", proto, code, msg)
	}
	return fmt.Errorf("%s: %s", proto, msg)
}
