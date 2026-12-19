package tools

// codemode_display.go is the display-only capture record: a factual trace of
// what the host observed around one outer codemode call, attached to the
// model-facing Result as a non-serialized field for the interactive front ends
// (the TUI's row and pager, the ACP card's receipt text). It is
// presentation data, never part of the model receipt and never persisted
// (SPECS §4, docs/specs/codemode.md).
//
// Two rules shape this file:
//   - Observation, not inference. A row exists because the host dispatched a
//     capability and settled it — never because the guest said so, never from
//     the JS source, never from ExecutedSegments.
//   - One redaction choke point. Every display copy is built through
//     displayText (the secret package's span recognizer) and, for structured
//     arguments, the secret.Key predicate — commands, output, replies, argument
//     values and object keys, staged file paths, the cwd, an unserved
//     capability's own name and the generated diffs alike; the executed command
//     and the model result are never touched.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/codemode"
	"github.com/adeotek/moca/internal/secret"
)

// The display trace's own bounds. Args keeps the contract's 8 KiB (values are
// redacted first, then capped — a cap applied first leaves JSON that no
// key-based pass can parse). A reply keeps the runner's 64 KiB shell capture
// budget. A generated file diff is capped at 64 KiB per file and 256 KiB for
// the whole program, with a visible omission marker.
const (
	maxDisplayArgs      = 8 << 10
	maxDisplayReply     = 64 << 10
	maxDisplayDiff      = 64 << 10
	maxDisplayDiffTotal = 256 << 10
)

// CodemodeDisplay is one outer codemode call's display-only record.
type CodemodeDisplay struct {
	Lane    string
	Elapsed time.Duration // around the whole outer call: approval + apply included
	Stop    string        // "" | the admission barrier's cause (steer/cancel)
	Ops     []DisplayOp   // dispatch order
	Files   []DisplayFile // staged outcomes, declaration (landing) order
}

// DisplayOp is one host operation in dispatch order.
type DisplayOp struct {
	Kind    string // "shell" | "read" | "search" | "ls" | "web" | "mcp" | "stage" (an unserved capability keeps the guest's own name)
	Target  string // mcp: server/tool; else the operation's target
	Command string // shell: the complete submitted command line, redaction applied to this copy only
	Cwd     string
	Timeout time.Duration
	Outcome string // the effect rows' stored values: completed | refused | not_started | outcome_unknown
	Cause   string // timeout | cancelled | host | journal | steer
	Exit    *int
	Output  string          // shell: the runner's captured output (pre model-facing truncation)
	Args    json.RawMessage // non-shell: supplied arguments, values redacted first then capped at 8 KiB
	Reply   string          // non-shell: the host reply or typed error, redacted, capped at 64 KiB
	Elapsed time.Duration
}

// DisplayFile is one staged target's final outcome.
type DisplayFile struct {
	Op, Path, Status string // Status: applied | not_started | unknown
	Created          bool
	Bytes            int
	Diff             string // generated at finalize from the retained images, redacted, capped
}

// displayOf is the per-call collector Registry.Run bound, or nil (capture off,
// or a tool other than codemode).
func (e *Env) displayOf() *CodemodeDisplay {
	if e == nil {
		return nil
	}
	return e.codemodeDisplay
}

// recordDisplay appends one observed operation. A nil collector is the normal
// off-mode path and costs one branch.
func (e *Env) recordDisplay(op DisplayOp) {
	if d := e.displayOf(); d != nil {
		d.Ops = append(d.Ops, op)
	}
}

// noteDisplayStop records the admission barrier's cause, when it is what ended
// the call.
func (e *Env) noteDisplayStop(cause string) {
	if d := e.displayOf(); d != nil && cause != "" {
		d.Stop = cause
	}
}

// displayText is the one redaction choke point for free text: commands, output,
// replies, error text, argument values and generated diffs. It is best-effort
// recognition of known credential shapes, not a guarantee against arbitrary
// user secrets — the pager is local, and terminal scrollback can still retain
// what was displayed.
func displayText(s string) string {
	out, _ := secret.RedactSpans(s)
	return out
}

// capDisplay cuts s to at most max bytes, snapping to a rune boundary and
// appending a visible marker with the number of bytes omitted.
func capDisplay(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	keep := max
	for i := 0; i < 4; i++ {
		marker := fmt.Sprintf("\n[… %d bytes omitted]", len(s)-keep)
		next := max - len(marker)
		if next < 0 {
			next = 0
		}
		next = runeFloor(s, next)
		if next == keep {
			break
		}
		keep = next
	}
	out := s[:keep] + fmt.Sprintf("\n[… %d bytes omitted]", len(s)-keep)
	for len(out) > max && keep > 0 {
		keep = runeFloor(s, keep-1)
		out = s[:keep] + fmt.Sprintf("\n[… %d bytes omitted]", len(s)-keep)
	}
	return out
}

// runeFloor returns the largest index at or below i that starts a rune.
func runeFloor(s string, i int) int {
	if i >= len(s) {
		return len(s)
	}
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// displayArgs is the non-shell argument copy: values are redacted first (a
// sensitive key's value becomes "[redacted]"; free text runs through the span
// redactor), the redacted value is re-marshalled, and only then is the result
// capped. A cap applied first would leave unparseable JSON, so the key-based
// pass could never run.
//
// Numbers are decoded as json.Number: through float64 an argument like
// 9007199254740993 came back as 9007199254740992, a display copy that silently
// disagreed with what the guest sent — exactly the fact a reader checks when a
// call goes wrong.
func displayArgs(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if v, ok := decodeDisplayArgs(raw); ok {
		if b, err := json.Marshal(redactDisplayValue(v)); err == nil {
			return json.RawMessage(capDisplay(string(b), maxDisplayArgs))
		}
	}
	// Not parseable (already-malformed input): the display copy is text, still
	// redacted and capped, never treated as structured data.
	return json.RawMessage(capDisplay(displayText(string(raw)), maxDisplayArgs))
}

// decodeDisplayArgs decodes one argument value without losing number
// precision, and rejects trailing bytes the way json.Unmarshal does (a
// decoder alone would accept the first value and ignore the rest).
func decodeDisplayArgs(raw json.RawMessage) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return v, true
}

// redactDisplayValue walks one decoded argument tree. A key matching the
// sensitive-key table has its whole value replaced (a value that cannot be
// separated is "[redacted]"); every other string — and every object key — is
// span-redacted, so a credential pasted into a key name cannot ride through the
// one field the redactor does not look at.
func redactDisplayValue(v any) any {
	switch x := v.(type) {
	case string:
		return displayText(x)
	case json.Number:
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			key := displayText(k)
			if secret.Key(k) {
				out[key] = "[redacted]"
				continue
			}
			out[key] = redactDisplayValue(val)
		}
		return out
	case []any:
		for i := range x {
			x[i] = redactDisplayValue(x[i])
		}
		return x
	default:
		return v
	}
}

// displayReplyText is one non-shell reply or error, redacted and capped.
func displayReplyText(s string) string {
	return capDisplay(displayText(s), maxDisplayReply)
}

// displayKind maps a capability frame name to the record's kind. An unserved
// capability keeps the guest's own name: there is no enum member for it, and
// inventing one would hide what was asked for. The name is guest text, so it
// goes through the same span redactor as every other display copy.
func displayKind(name string) string {
	switch name {
	case "read", "search", "ls", "shell":
		return name
	case "web.fetch", "web.search":
		return "web"
	case "mcp.call", "mcp.search", "mcp.describe":
		return "mcp"
	case "stage.write", "stage.edit":
		return "stage"
	}
	return displayText(name)
}

// displayTarget is the operation's target as the guest supplied it.
func displayTarget(call codemode.Call) string {
	var a struct {
		Path    string `json:"path"`
		Pattern string `json:"pattern"`
		Command string `json:"command"`
		URL     string `json:"url"`
		Query   string `json:"query"`
		Server  string `json:"server"`
		Tool    string `json:"tool"`
	}
	_ = json.Unmarshal(call.Args, &a)
	switch call.Name {
	case "read", "ls", "stage.write", "stage.edit":
		return displayText(a.Path)
	case "search":
		return displayText(a.Pattern)
	case "shell":
		return displayText(a.Command)
	case "web.fetch":
		return displayText(a.URL)
	case "web.search":
		return displayText(a.Query)
	case "mcp.call", "mcp.describe":
		if a.Server != "" || a.Tool != "" {
			return displayText(a.Server) + "/" + displayText(a.Tool)
		}
		return displayText(a.Server)
	case "mcp.search":
		return displayText(a.Server)
	}
	return displayText(call.Name)
}

// displayShellCommand decodes the submitted command line (the copy only).
func displayShellCommand(raw json.RawMessage) string {
	var a struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(raw, &a)
	return displayText(a.Command)
}

// displayShellTimeout is the timeout the shell tool would run with: the
// requested seconds in the documented 1..300 band, else its 30-second default.
// The runner's record does not carry the value, so the display derives it from
// the submitted argument; a request outside the band never runs (the shell tool
// refuses it as invalid arguments), so the fallback only ever labels a block
// whose outcome already says the command did not start.
func displayShellTimeout(raw json.RawMessage) time.Duration {
	var a struct {
		Timeout *int `json:"timeout"`
	}
	_ = json.Unmarshal(raw, &a)
	if a.Timeout != nil && *a.Timeout >= 1 && *a.Timeout <= 300 {
		return time.Duration(*a.Timeout) * time.Second
	}
	return 30 * time.Second
}

// displayFailure maps a typed host refusal to the record's outcome/cause pair.
// A cancelled call and any policy/argument refusal are refusals (the host said
// no); a timeout or an unexplained host failure never produced an effect, so
// the operation did not start.
func displayFailure(class string) (outcome, cause string) {
	switch class {
	case "cancelled":
		return effectRefused, "cancelled"
	case "timeout":
		return effectNotStarted, "timeout"
	case "", "host", "limit", "not_found", "not_regular":
		return effectNotStarted, "host"
	default:
		return effectRefused, "host"
	}
}

// recordDispatchAnswer records a capability the dispatcher answered itself
// (read/search/ls/web): the operation, its supplied arguments and the host
// reply or typed error.
func (e *Env) recordDispatchAnswer(kind string, call codemode.Call, v json.RawMessage, cerr *codemode.CallError, elapsed time.Duration) {
	if e.displayOf() == nil {
		return
	}
	op := DisplayOp{Kind: kind, Target: displayTarget(call), Args: displayArgs(call.Args), Elapsed: elapsed}
	if cerr != nil {
		op.Outcome, op.Cause = displayFailure(cerr.Class)
		op.Reply = displayReplyText(cerr.Message)
	} else {
		op.Outcome = effectCompleted
		op.Reply = displayReplyText(string(v))
	}
	e.recordDisplay(op)
}

// recordDispatchRefusal records a refusal that happened before any lane ran:
// the dispatcher's admission barrier or an unserved capability. The outcome is
// refused and the reason rides in Cause/Reply — a refused inner call is shown
// even when the guest caught the error. Capture off is the model's own path
// (-p, `moca execute`, trust), so no copy is built there.
func (e *Env) recordDispatchRefusal(call codemode.Call, cause, reason string, elapsed time.Duration) {
	if e.displayOf() == nil {
		return
	}
	op := DisplayOp{
		Kind: displayKind(call.Name), Target: displayTarget(call), Outcome: effectRefused,
		Cause: cause, Reply: displayReplyText(reason), Elapsed: elapsed,
	}
	if op.Kind == "shell" {
		op.Command = op.Target
	} else {
		op.Args = displayArgs(call.Args)
	}
	e.recordDisplay(op)
}

// refuseShell records a shell call the lane refused before it could dispatch
// anything: the requested command is shown, the outcome is refused, and the
// reason rides in Reply. Capture off is the model's own path (-p,
// `moca execute`, trust), so the copies are not built at all there.
func (l *liveLane) refuseShell(raw json.RawMessage, msg string) {
	if l.env.displayOf() == nil {
		return
	}
	cmd := displayShellCommand(raw)
	l.env.recordDisplay(DisplayOp{Kind: "shell", Target: cmd, Command: cmd, Cwd: displayText(l.env.Root),
		Timeout: displayShellTimeout(raw), Outcome: effectRefused, Cause: "host", Reply: displayReplyText(msg)})
}

// refuseMCP records an MCP call the lane refused before it could reach the
// proxy. The remote text never exists here; the reason is the host's.
func (l *liveLane) refuseMCP(raw json.RawMessage, msg string) {
	if l.env.displayOf() == nil {
		return
	}
	l.env.recordDisplay(DisplayOp{Kind: "mcp", Target: displayTarget(codemode.Call{Name: "mcp.call", Args: raw}),
		Outcome: effectRefused, Cause: "host", Reply: displayReplyText(msg), Args: displayArgs(raw)})
}

// recordMCPAnswer records an MCP index read (search/describe): the operation,
// its supplied arguments and the host reply or typed error. Unlike a call, an
// index read's answer is host-read data, not another server's text. Capture
// off builds no copy at all, like every other recorder.
func (l *liveLane) recordMCPAnswer(name string, raw, v json.RawMessage, cerr *codemode.CallError, began time.Time) {
	if l.env.displayOf() == nil {
		return
	}
	op := DisplayOp{Kind: "mcp", Target: displayTarget(codemode.Call{Name: name, Args: raw}),
		Args: displayArgs(raw), Elapsed: time.Since(began)}
	if cerr != nil {
		op.Outcome, op.Cause = displayFailure(cerr.Class)
		op.Reply = displayReplyText(cerr.Message)
	} else {
		op.Outcome = effectCompleted
		op.Reply = displayReplyText(string(v))
	}
	l.env.recordDisplay(op)
}

// recordStageFailure records a stage call the host refused. A successful stage
// call's fact is its file row (the pager's file outcomes section), so repeating
// it as a block would show the same target twice; a refusal produced no row, so
// it is recorded here instead of vanishing.
func (e *Env) recordStageFailure(call codemode.Call, cerr *codemode.CallError, elapsed time.Duration) {
	if cerr == nil || e.displayOf() == nil {
		return
	}
	op := DisplayOp{Kind: "stage", Target: displayTarget(call), Args: displayArgs(call.Args),
		Reply: displayReplyText(cerr.Message), Elapsed: elapsed}
	op.Outcome, op.Cause = displayFailure(cerr.Class)
	e.recordDisplay(op)
}

// displayFileStatus maps a stage row status to the display vocabulary.
func displayFileStatus(status string) string {
	switch status {
	case rowConfirmed:
		return "applied"
	case rowUnknown:
		return "unknown"
	default:
		return "not_started"
	}
}
