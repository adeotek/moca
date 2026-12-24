package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/llm"
)

var validToolID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

// NormalizeToolID maps a tool-call id to [a-zA-Z0-9_-]{1,40} deterministically:
// valid ids are unchanged, anything else becomes "c" + the first 16 hex chars
// of its sha256 (§3).
func NormalizeToolID(id string) string {
	if validToolID.MatchString(id) {
		return id
	}
	h := sha256.Sum256([]byte(id))
	return "c" + hex.EncodeToString(h[:])[:16]
}

// priorReasoningMaxBytes bounds the foreign reasoning text carried on the
// latest assistant message: the tail matters (where the model stopped), and an
// unbounded dump would spend the new model's context on another model's
// scratchpad (§14.4).
const priorReasoningMaxBytes = 1500

// tailBytes returns at most n trailing bytes of s, snapped to a rune start.
func tailBytes(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// TransformHistory adapts stored history for the target model (§3): thinking
// blocks replay unchanged only to the exact (qualified) model that produced
// them; foreign thinking on older assistant messages is dropped, and on the
// latest assistant message that carries foreign thinking it becomes a bounded
// "[prior reasoning]" text block (tail-capped at 1,500 bytes; empty and
// redacted ones are dropped); tool-call ids are normalized consistently on
// both sides. Anchoring on the last foreign-thinking message keeps the
// rendered prefix byte-stable after a /model or /hard switch: newer assistant
// messages on the target model never retroactively drop the handoff block
// (which would bust the prompt cache and mutate history behind a bound
// thinking block). The input is never mutated — the transcript keeps the
// originals.
func TransformHistory(msgs []llm.Message, target string) []llm.Message {
	// The latest assistant message carrying foreign reasoning is the handoff
	// turn; foreign reasoning older than it buys nothing on the new model.
	lastForeign := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != llm.RoleAssistant {
			continue
		}
		for _, c := range msgs[i].Content {
			if c.Type == llm.BlockThinking && c.Model != target && c.Text != "" && !c.Redacted {
				lastForeign = i
				break
			}
		}
		if lastForeign >= 0 {
			break
		}
	}
	var out []llm.Message
	for mi, m := range msgs {
		var blocks []llm.ContentBlock
		for _, c := range m.Content {
			switch c.Type {
			case llm.BlockThinking:
				if c.Model == target {
					blocks = append(blocks, c)
					continue
				}
				if c.Text == "" || c.Redacted {
					continue
				}
				if mi < lastForeign {
					continue // older assistant turn: drop foreign reasoning
				}
				text := c.Text
				label := "[prior reasoning]\n"
				if len(text) > priorReasoningMaxBytes {
					text = "…" + tailBytes(text, priorReasoningMaxBytes)
					label = "[prior reasoning (truncated)]\n"
				}
				blocks = append(blocks, llm.ContentBlock{Type: llm.BlockText, Text: label + text})
			case llm.BlockToolUse:
				call := *c.ToolCall
				call.ID = NormalizeToolID(call.ID)
				blocks = append(blocks, llm.ContentBlock{Type: llm.BlockToolUse, ToolCall: &call})
			case llm.BlockToolResult:
				r := *c.ToolResult
				r.CallID = NormalizeToolID(r.CallID)
				blocks = append(blocks, llm.ContentBlock{Type: llm.BlockToolResult, ToolResult: &r})
			default:
				blocks = append(blocks, c)
			}
		}
		if len(blocks) == 0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == m.Role {
			out[n-1].Content = append(out[n-1].Content, blocks...)
			continue
		}
		out = append(out, llm.Message{Role: m.Role, Content: blocks})
	}
	return out
}
