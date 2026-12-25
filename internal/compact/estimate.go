// Package compact owns token accounting and (phase 4) compaction. It never
// imports provider: summarization is injected by agent (§2).
package compact

import "github.com/adeotek/moca/internal/llm"

// Tokens estimates tokens as chars/4, rounded up.
func Tokens(chars int) int { return (chars + 3) / 4 }

// TokensAt estimates tokens at a session-calibrated chars-per-token ratio,
// rounded up. A non-positive ratio falls back to 4.
func TokensAt(chars int, charsPerToken float64) int {
	if chars <= 0 {
		return 0
	}
	if charsPerToken <= 0 {
		charsPerToken = 4
	}
	return int(float64(chars)/charsPerToken + 0.999)
}

// ImageTokens prices one attached image at the model's image-token rate:
// (W*H)/750 clamped to [256, 2048] (Anthropic's formula, closely matching
// OpenAI high-detail tile pricing), or 1200 when dimensions are unknown (e.g.
// an unparsed WebP header).
func ImageTokens(img llm.Image) int {
	if img.Width > 0 && img.Height > 0 {
		const maxArea = 2048 * 750
		if int64(img.Width) > maxArea/int64(img.Height) {
			return 2048
		}
		t := int(int64(img.Width) * int64(img.Height) / 750)
		if t < 256 {
			t = 256
		}
		if t > 2048 {
			t = 2048
		}
		return t
	}
	return 1200
}

// ResultChars counts a tool result's content plus image token chars (each
// image token counts as 4 chars so Tokens/EntryTokens price images at
// ImageTokens, never as 15 text tokens). It is the chars/4 scale; calibrated
// estimates use ResultTokensAt so the fixed image cost is not scaled by the
// session's text ratio (M-3).
func ResultChars(r *llm.ToolResult) int {
	if r == nil {
		return 0
	}
	n := len(r.Content)
	for _, img := range r.Images {
		n += ImageTokens(img) * 4
	}
	return n
}

// ResultImageTokens is the fixed image-token cost of a tool result's attached
// images when the route accepts images; 0 for a text-only route, whose adapter
// strips Images from the wire (so they are never billed).
func ResultImageTokens(r *llm.ToolResult, supportsVision bool) int {
	if r == nil || !supportsVision {
		return 0
	}
	n := 0
	for _, img := range r.Images {
		n += ImageTokens(img)
	}
	return n
}

// ResultTokensAt prices a tool result at the session's chars-per-token ratio:
// its text content at cpt plus the fixed per-image token cost (images are not
// text and never scale with text tokenization density; 0 on a text-only
// route).
func ResultTokensAt(r *llm.ToolResult, cpt float64, supportsVision bool) int {
	if r == nil {
		return 0
	}
	return TokensAt(len(r.Content), cpt) + ResultImageTokens(r, supportsVision)
}

// MessageChars counts the characters of one message's text, thinking text,
// tool-call name/input and tool-result content.
func MessageChars(m llm.Message) int {
	n := 0
	for _, c := range m.Content {
		n += len(c.Text)
		if c.ToolCall != nil {
			n += len(c.ToolCall.Name) + len(c.ToolCall.Input)
		}
		if c.ToolResult != nil {
			n += ResultChars(c.ToolResult)
		}
	}
	return n
}

// ThinkingChars counts the characters of one message's stored thinking
// blocks: the reasoning text plus any opaque replay payload (Signature —
// anthropic signatures/redacted data, openai encrypted_content).
func ThinkingChars(m llm.Message) int {
	n := 0
	for _, c := range m.Content {
		if c.Type == llm.BlockThinking {
			n += len(c.Text) + len(c.Signature)
		}
	}
	return n
}

// messageTextChars counts a message's text characters as the route sends them:
// BlockThinking contributes nothing when the route does not replay stored
// thinking; otherwise a plain block counts its Text, while an opaque replay
// payload replaces that Text where the wire carries only the payload — the
// openai-responses encrypted_content (includeSignature) and an anthropic
// redacted block's echoed data field (M-4). Tool results count their text
// content alone (images are added by MessageImageTokens).
func messageTextChars(m llm.Message, replaysThinking, includeSignature bool) int {
	return messageTextCharsFor(m, "", replaysThinking, includeSignature)
}

// messageTextCharsFor counts a message's text characters as the route sends
// them, restricted to thinking blocks stamped with model when model != ""
// (TransformHistory drops or converts foreign blocks, so they are not wire
// thinking). BlockThinking contributes nothing when the route does not replay
// stored thinking; otherwise a plain block counts its Text, while an opaque
// replay payload replaces that Text where the wire carries only the payload —
// the openai-responses encrypted_content (includeSignature) and an anthropic
// redacted block's echoed data field (M-4). Tool results count their text
// content alone (images are added by MessageImageTokens).
func messageTextCharsFor(m llm.Message, model string, replaysThinking, includeSignature bool) int {
	n := 0
	for _, c := range m.Content {
		switch c.Type {
		case llm.BlockThinking:
			if !replaysThinking || (model != "" && c.Model != model) {
				continue
			}
			if (includeSignature || c.Redacted) && c.Signature != "" {
				n += len(c.Signature)
			} else {
				n += len(c.Text)
			}
		case llm.BlockText:
			n += len(c.Text)
		case llm.BlockToolUse:
			if c.ToolCall != nil {
				n += len(c.ToolCall.Name) + len(c.ToolCall.Input)
			}
		case llm.BlockToolResult:
			if c.ToolResult != nil {
				n += len(c.ToolResult.Content)
			}
		}
	}
	return n
}

// MessageTextCharsOnWire counts one message's text characters as the route
// sends them, excluding tool-result images (their fixed token cost is added
// after the ratio conversion; see MessageTokensOnWire).
func MessageTextCharsOnWire(m llm.Message, replaysThinking, includeSignature bool) int {
	return messageTextChars(m, replaysThinking, includeSignature)
}

// MessageTextCharsOnWireFor is MessageTextCharsOnWire restricted to thinking
// blocks stamped with model (the active route's qualified id): foreign
// thinking is dropped or converted to text by TransformHistory, so it must
// not be priced as replayed wire thinking.
func MessageTextCharsOnWireFor(m llm.Message, model string, replaysThinking, includeSignature bool) int {
	return messageTextCharsFor(m, model, replaysThinking, includeSignature)
}

// MessageImageTokens sums ResultImageTokens over m's tool results: the fixed
// image-token cost the route bills, 0 on a text-only route.
func MessageImageTokens(m llm.Message, supportsVision bool) int {
	if !supportsVision {
		return 0
	}
	n := 0
	for _, c := range m.Content {
		if c.Type == llm.BlockToolResult && c.ToolResult != nil {
			n += ResultImageTokens(c.ToolResult, true)
		}
	}
	return n
}

// MessagesImageTokens sums MessageImageTokens over msgs.
func MessagesImageTokens(msgs []llm.Message, supportsVision bool) int {
	if !supportsVision {
		return 0
	}
	n := 0
	for _, m := range msgs {
		n += MessageImageTokens(m, true)
	}
	return n
}

// MessageTokensOnWire prices one message at the session ratio cpt as the
// route sends it: its text characters at cpt plus the fixed image-token cost
// (0 on a text-only route). This is the calibrated estimate — images never
// scale with cpt (M-3).
func MessageTokensOnWire(m llm.Message, cpt float64, replaysThinking, includeSignature, supportsVision bool) int {
	return TokensAt(messageTextChars(m, replaysThinking, includeSignature), cpt) +
		MessageImageTokens(m, supportsVision)
}

// MessageCharsOnWire counts a message's characters on the chars/4 scale as
// the route sends them: like MessageChars, but BlockThinking contributes
// nothing when the route does not replay stored thinking, a Signature-bearing
// block counts its Signature instead of its Text (M-4), and image tokens are
// encoded as 4 chars each so Tokens() prices them at ImageTokens. Calibrated
// estimates use MessageTokensOnWire instead (M-3).
func MessageCharsOnWire(m llm.Message, replaysThinking bool, includeSignature ...bool) int {
	sig := len(includeSignature) > 0 && includeSignature[0]
	n := messageTextChars(m, replaysThinking, sig)
	for _, c := range m.Content {
		if c.Type == llm.BlockToolResult && c.ToolResult != nil {
			n += ResultChars(c.ToolResult) - len(c.ToolResult.Content)
		}
	}
	return n
}

// RequestChars counts the characters of everything a request carries.
func RequestChars(system string, tools []llm.ToolSpec, msgs []llm.Message) int {
	n := len(system)
	for _, t := range tools {
		n += len(t.Name) + len(t.Description) + len(t.Schema)
	}
	for _, m := range msgs {
		n += MessageChars(m)
	}
	return n
}

// RequestCharsOnWire is RequestChars with MessageCharsOnWire per message
// (includeSignature applies to openai-responses encrypted thinking replay).
func RequestCharsOnWire(system string, tools []llm.ToolSpec, msgs []llm.Message, replaysThinking bool, includeSignature ...bool) int {
	n := len(system)
	for _, t := range tools {
		n += len(t.Name) + len(t.Description) + len(t.Schema)
	}
	for _, m := range msgs {
		n += MessageCharsOnWire(m, replaysThinking, includeSignature...)
	}
	return n
}

// RequestTextCharsOnWire is RequestCharsOnWire at the text-only scale used for
// calibrated accounting: tool-result images contribute nothing (their fixed
// token cost is added by RequestTokensOnWire).
func RequestTextCharsOnWire(system string, tools []llm.ToolSpec, msgs []llm.Message, replaysThinking, includeSignature bool) int {
	n := len(system)
	for _, t := range tools {
		n += len(t.Name) + len(t.Description) + len(t.Schema)
	}
	for _, m := range msgs {
		n += messageTextChars(m, replaysThinking, includeSignature)
	}
	return n
}

// RequestTokensOnWire prices a whole request at cpt as the route sends it:
// text at cpt plus the fixed image-token cost (0 on a text-only route).
func RequestTokensOnWire(system string, tools []llm.ToolSpec, msgs []llm.Message, cpt float64, replaysThinking, includeSignature, supportsVision bool) int {
	return TokensAt(RequestTextCharsOnWire(system, tools, msgs, replaysThinking, includeSignature), cpt) +
		MessagesImageTokens(msgs, supportsVision)
}

// UsageTokens is the usage-anchored token count of one response.
func UsageTokens(u llm.Usage) int { return u.Input + u.CacheRead + u.CacheWrite + u.Output }
