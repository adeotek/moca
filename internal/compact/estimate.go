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
			n += len(c.ToolResult.Content)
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

// MessageCharsOnWire counts a message's characters as the route sends them:
// like MessageChars, but BlockThinking contributes nothing when the route
// does not replay stored thinking on the wire (the adapter drops it, so
// counting it would overstate an unanchored estimate — §14.2).
func MessageCharsOnWire(m llm.Message, replaysThinking bool) int {
	if replaysThinking {
		return MessageChars(m)
	}
	n := 0
	for _, c := range m.Content {
		switch c.Type {
		case llm.BlockThinking:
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

// RequestCharsOnWire is RequestChars with MessageCharsOnWire per message.
func RequestCharsOnWire(system string, tools []llm.ToolSpec, msgs []llm.Message, replaysThinking bool) int {
	n := len(system)
	for _, t := range tools {
		n += len(t.Name) + len(t.Description) + len(t.Schema)
	}
	for _, m := range msgs {
		n += MessageCharsOnWire(m, replaysThinking)
	}
	return n
}

// UsageTokens is the usage-anchored token count of one response.
func UsageTokens(u llm.Usage) int { return u.Input + u.CacheRead + u.CacheWrite + u.Output }
