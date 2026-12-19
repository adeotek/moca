package acp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

// outputCap bounds the tool output copied into a tool call's content: the
// editor shows it, the model already has the full result.
const outputCap = 8 << 10

// toolInput is the union of the eight frozen tools' input fields moca maps.
type toolInput struct {
	Path      string  `json:"path"`
	Content   *string `json:"content"`
	OldString string  `json:"old_string"`
	NewString string  `json:"new_string"`
	Command   string  `json:"command"`
	Pattern   string  `json:"pattern"`
	Op        string  `json:"op"`
	URL       string  `json:"url"`
	Query     string  `json:"query"`
	Action    string  `json:"action"`
	Server    string  `json:"server"`
	Tool      string  `json:"tool"`
}

var toolKinds = map[string]string{
	"read": "read", "write": "edit", "edit": "edit", "shell": "execute",
	"search": "search", "ls": "search", "web": "fetch",
}

func toolKind(name string) string {
	if k, ok := toolKinds[name]; ok {
		return k
	}
	return "other"
}

// parseInput decodes call input; a cut-off or invalid input yields ok=false.
// The meta fields that feed Title, Locations and diff Path are capped: a huge
// model-supplied path/pattern/url must not put a megabyte string into the
// frame even though RawInput itself is capped.
func parseInput(raw json.RawMessage) (toolInput, bool) {
	var in toolInput
	if !json.Valid(raw) || json.Unmarshal(raw, &in) != nil {
		return toolInput{}, false
	}
	in.Path = capHead(in.Path, outputCap)
	in.Pattern = capHead(in.Pattern, outputCap)
	in.Command = capHead(in.Command, outputCap)
	in.URL = capHead(in.URL, outputCap)
	in.Query = capHead(in.Query, outputCap)
	in.Action = capHead(in.Action, outputCap)
	in.Server = capHead(in.Server, outputCap)
	in.Tool = capHead(in.Tool, outputCap)
	in.Op = capHead(in.Op, outputCap)
	return in, true
}

func toolTitle(name string, in toolInput, ok bool) string {
	if !ok {
		return name
	}
	switch name {
	case "read", "write", "edit":
		if in.Path != "" {
			return name + " " + in.Path
		}
	case "shell":
		line, _, _ := strings.Cut(strings.TrimSpace(in.Command), "\n")
		if r := []rune(line); len(r) > 80 {
			line = string(r[:80])
		}
		if line != "" {
			return line
		}
	case "search":
		return "search " + in.Pattern
	case "ls":
		if in.Path == "" {
			return "ls ."
		}
		return "ls " + in.Path
	case "web":
		if in.Op == "search" {
			return "search " + in.Query
		}
		return "fetch " + in.URL
	case "mcp":
		if in.Action == "call" {
			return fmt.Sprintf("mcp %s/%s", in.Server, in.Tool)
		}
		return strings.TrimSpace("mcp " + in.Action + " " + in.Query)
	}
	return name
}

func absPath(cwd, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(cwd, p)
}

// startUpdate announces a tool call (status in_progress). The tool's
// programmatic name rides this first report only — ACP: agents SHOULD include
// it when available and SHOULD NOT change it later (updates omit it).
func startUpdate(id, cwd string, call llm.ToolCall) ToolCall {
	in, ok := parseInput(call.Input)
	u := ToolCall{SessionUpdate: updToolCall, ToolCallID: id, Name: call.Name, Title: capHead(toolTitle(call.Name, in, ok), outputCap),
		Kind: toolKind(call.Name), Status: statusInProgress}
	if ok {
		u.RawInput = capRawInput(call.Input, outputCap)
		if in.Path != "" && call.Name != "web" && call.Name != "mcp" {
			u.Locations = []ToolCallLocation{{Path: absPath(cwd, in.Path)}}
		}
	}
	return u
}

// capRawInput bounds rawInput JSON so a large write/edit call cannot emit an
// oversized JSON-RPC frame (F-7). Inputs within limit pass through unchanged;
// larger JSON objects have their string fields capped at limit, and if JSON
// escaping still expands the encoded result past the budget the string cap is
// halved and re-encoded until it fits. Only a structurally huge object (keys
// alone past the budget) is omitted.
func capRawInput(raw json.RawMessage, limit int) json.RawMessage {
	if len(raw) <= limit {
		return raw
	}
	if limit <= 0 {
		return nil
	}
	maxBytes := 3*limit + 512
	for capN := limit; ; capN /= 2 {
		var obj map[string]any
		if json.Unmarshal(raw, &obj) != nil {
			return nil
		}
		capJSONValue(obj, capN)
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(obj); err != nil {
			return nil
		}
		b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
		if len(b) <= maxBytes {
			return b
		}
		if capN == 0 {
			return nil
		}
	}
}

func capJSONValue(v any, limit int) any {
	switch x := v.(type) {
	case string:
		return capHead(x, limit)
	case map[string]any:
		for k, val := range x {
			x[k] = capJSONValue(val, limit)
		}
		return x
	case []any:
		for i, val := range x {
			x[i] = capJSONValue(val, limit)
		}
		return x
	}
	return v
}

// endUpdate reports a finished call: a diff for write/edit, the summary for
// read (never the file body), capped output text for the rest. A codemode
// call with a display record reports the host-observed receipt instead of the
// result JSON (codemode.go): commands first, then the staged-file outcome
// rows, the outputs and diffs, and the program's return.
func endUpdate(id, cwd string, call llm.ToolCall, r tools.Result) ToolCall {
	u := ToolCall{SessionUpdate: updToolUpdate, ToolCallID: id, Status: statusCompleted}
	if r.IsError {
		u.Status = statusFailed
	}
	if call.Name == "codemode" && r.CodemodeDisplay != nil {
		// The card text is rendered from the display record, not the
		// model-facing envelope — the envelope used to lead with the
		// program's value and the whole content is head-capped at 8 KiB, so
		// a long output buried the metadata and a shell program's command
		// was not in the result at all. A failed or stopped call carries the
		// envelope's own facts leading the receipt; a failure that never
		// became a readable envelope still leads with its message.
		if txt := codemodeReceipt(r.CodemodeDisplay, r.Content, r.IsError); txt != "" {
			u.Content = textContent(capHead(txt, outputCap))
			return u
		}
	}
	if r.IsError {
		u.Content = textContent(capHead(r.Content, outputCap))
		return u
	}
	in, ok := parseInput(call.Input)
	switch {
	case call.Name == "edit" && ok:
		// F-7: both sides are bounded — a 1 MB file became a 1 MB JSON-RPC
		// frame on every edit, and the editor has to parse it.
		u.Content = []ToolCallContent{{Type: "diff", Path: absPath(cwd, in.Path), OldText: strp(capHead(in.OldString, outputCap)), NewText: strp(capHead(in.NewString, outputCap))}}
	case call.Name == "write" && ok && in.Content != nil:
		u.Content = []ToolCallContent{{Type: "diff", Path: absPath(cwd, in.Path), NewText: strp(capHead(*in.Content, outputCap))}}
	case call.Name == "read":
		u.Content = textContent(r.Summary)
	case call.Name == "shell":
		u.Content = textContent(capTail(r.Content, outputCap))
	default:
		u.Content = textContent(capHead(r.Content, outputCap))
	}
	return u
}

func textContent(s string) []ToolCallContent {
	if s == "" {
		return nil
	}
	return []ToolCallContent{{Type: "content", Content: &ContentBlock{Type: "text", Text: s}}}
}

// capHead keeps the first n bytes (cut back to a rune boundary) and notes the rest.
func capHead(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + fmt.Sprintf("\n[… %d more bytes not shown]", len(s)-cut)
}

// capTail keeps the last n bytes (moved forward to a rune boundary).
func capTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	start := len(s) - n
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return fmt.Sprintf("[… %d earlier bytes not shown]\n", start) + s[start:]
}
