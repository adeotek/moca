package tui

// codemode_item.go renders the display-only record of one outer codemode call
// (tools.CodemodeDisplay) in the two places it is seen: a single fitted row in
// the scrollback and the full receipt the pager opens on demand.
//
// Every fact comes from that record — host-observed dispatch and settle points,
// already redacted by its producer. This file adds no second redaction policy.
// What it does add is a rendering rule the record cannot express: untrusted
// text is single-lined and sanitized *before* it is measured, so a control byte
// never reaches a styled string and a fit is never computed over text that the
// sanitizer would then grow.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/tools"
)

const (
	// codemodePreviewClusters is the operand list's budget in grapheme
	// clusters, the ellipsis inside it (Design §"Preview algorithm" step 3).
	codemodePreviewClusters = 128
)

// codemodeFacts are the row's derived counts, its leading status and the
// pager header's single status word.
type codemodeFacts struct {
	status string   // "" or the phrase the row leads with
	word   string   // the header's status word
	head   string   // the headline after "codemode "
	ops    []string // the leading kind's operands, dispatch order
	extra  string   // lower-priority kinds as counts
}

// codemodeFactsOf derives the headline. Priority is confirmed file applies →
// started shell commands → other operations; a lower-priority kind appears as
// a count, never as an extra operand. Refused and never-started calls do not
// enter a count, but their outcome outranks any success-sounding headline. A
// stop that observed nothing leads with the stop and its cause and carries no
// headline: the host saw no computation, so the row claims none.
func codemodeFactsOf(rec *tools.CodemodeDisplay) codemodeFacts {
	var f codemodeFacts
	var applied, ran, other []string
	unknown, refused, notRun, unapplied := false, false, false, false
	for _, op := range rec.Ops {
		if op.Kind == "shell" {
			switch op.Outcome {
			case "completed":
				ran = append(ran, codemodeOperand(op))
			case "outcome_unknown":
				// It started, so it is a command that ran — and its settle is
				// unknown, which the status word says.
				unknown = true
				ran = append(ran, codemodeOperand(op))
			case "refused":
				refused = true
			default:
				notRun = true
			}
			continue
		}
		switch op.Outcome {
		case "completed":
			other = append(other, codemodeOperand(op))
		case "outcome_unknown":
			unknown = true
		case "refused":
			refused = true
		default:
			notRun = true
		}
	}
	for _, file := range rec.Files {
		switch file.Status {
		case "applied":
			applied = append(applied, codemodeOneLine(file.Path))
		case "unknown":
			unknown, unapplied = true, true
		default:
			notRun, unapplied = true, true
		}
	}
	switch {
	case rec.Stop != "":
		f.status, f.word = "stopped", Sanitize("stopped ("+rec.Stop+")")
	case unknown:
		f.status, f.word = "started · outcome unknown", "outcome unknown"
	case len(applied) > 0 && unapplied:
		f.status, f.word = "partial", "partial"
	case refused:
		f.status, f.word = "refused", "refused"
	case notRun:
		f.status, f.word = "not run", "not run"
	default:
		f.word = "ok"
	}
	switch {
	case len(applied) > 0:
		f.head = fmt.Sprintf("applied %d %s", len(applied), plural(len(applied), "file"))
		f.ops = applied
		if n := len(ran); n > 0 {
			f.extra = fmt.Sprintf(" · ran %d %s", n, plural(n, "command"))
		}
	case len(ran) > 0:
		f.head = fmt.Sprintf("ran %d %s", len(ran), plural(len(ran), "command"))
		f.ops = ran
	case len(other) > 0:
		f.head = fmt.Sprintf("inspected %d %s", len(other), plural(len(other), "item"))
		f.ops = other
	case rec.Stop != "" && len(rec.Ops) == 0 && len(rec.Files) == 0:
		// The admission barrier stopped the call before anything was
		// dispatched, so the host observed no computation at all: lead with
		// the stop and its cause, never with a headline that claims one.
		f.status, f.head = f.word, ""
	case len(rec.Ops) == 0 && len(rec.Files) == 0:
		f.head = "computed locally (0 host calls)"
	case len(rec.Files) > 0:
		f.head = "no files applied"
	default:
		f.head = "no calls ran"
	}
	return f
}

// codemodeSawNothing reports whether a record carries no dispatch evidence at
// all: no host operation, no staged file and no admission-barrier stop. A
// program rejected before dispatch (a compile error, a thrown prologue) gets
// exactly this shape — Registry.Run attaches the collector on every return
// path — so the record cannot say the program ran, and the reason lives only in
// the model-facing result.
func codemodeSawNothing(rec *tools.CodemodeDisplay) bool {
	return rec != nil && len(rec.Ops) == 0 && len(rec.Files) == 0 && rec.Stop == ""
}

// codemodeRow renders the text after the "mark #n " prefix: the headline, the
// leading kind's operands and the whole call's elapsed, fitted to avail cells
// (V3-3). avail is not the terminal width — every item line also carries its
// "mark #n " prefix, which add subtracts before calling this (V4-1); avail ≤ 0
// means unbounded (no WindowSizeMsg yet, or a unit test).
func codemodeRow(rec *tools.CodemodeDisplay, avail int) (string, bool) {
	if rec == nil {
		return "", false
	}
	f := codemodeFactsOf(rec)
	dur := " (" + codemodeMS(rec.Elapsed) + ")"
	head := "codemode "
	if f.status != "" {
		head += f.status
		if f.head != "" {
			head += " · "
		}
	}
	head += f.head
	base := head + f.extra
	var full string
	if len(f.ops) > 0 {
		joined := clipClusters(strings.Join(f.ops, "; "), codemodePreviewClusters)
		full = base + " (" + joined + ")" + dur
	} else {
		full = base + dur
	}
	if avail <= 0 || ansi.StringWidth(full) <= avail {
		return full, true
	}
	// Shrink the preview first: the number, the count, the outcome and the
	// elapsed time stay; the operand list gives way.
	if len(f.ops) > 0 {
		if room := avail - ansi.StringWidth(base+" ()"+dur); room >= 1 {
			joined := clipClusters(strings.Join(f.ops, "; "), codemodePreviewClusters)
			return base + " (" + truncEllipsis(joined, room) + ")" + dur, true
		}
	}
	// Then drop the parentheses and the operand list: the row never wraps.
	noOps := base + dur
	if ansi.StringWidth(noOps) <= avail {
		return noOps, true
	}
	return truncEllipsis(noOps, avail), true
}

// codemodeHeader is the pager title: the item number, the lane, the settled
// status and the whole call's elapsed. The record's word leads whenever it
// says anything but success — a stop, an uncertain settle, a partial apply, a
// refusal and a not-run call are all honest and outrank the outer status. Only
// when the record reads ok does the outer result status decide: a call that
// dispatched operations and then failed says failed, never ok.
func codemodeHeader(n int, rec *tools.CodemodeDisplay, failed bool) string {
	parts := []string{fmt.Sprintf("#%d", n), "codemode"}
	if rec.Lane != "" {
		parts = append(parts, rec.Lane)
	}
	word := codemodeFactsOf(rec).word
	if word == "ok" && failed {
		word = "failed"
	}
	parts = append(parts, word, codemodeMS(rec.Elapsed))
	return Sanitize(strings.Join(parts, " · "))
}

// codemodeBody is the pager's full receipt: one numbered block per host
// operation in dispatch order, then the staged file outcomes. It is built only
// when the pager opens, never at capture time, and never from the row or the
// model-facing Summary.
func codemodeBody(rec *tools.CodemodeDisplay) string {
	if rec == nil {
		return ""
	}
	var blocks []string
	for i, op := range rec.Ops {
		blocks = append(blocks, codemodeOpBlock(i+1, op))
	}
	if len(rec.Files) > 0 {
		blocks = append(blocks, codemodeFileBlock(rec.Files))
	}
	return strings.Join(blocks, "\n\n")
}

// codemodeOpBlock is one host operation: the complete submitted command line
// (multiline preserved), the effective cwd and timeout, the observed outcome,
// the exit code when known, the per-operation elapsed and the captured output;
// a non-shell operation carries its supplied arguments and the host reply. A
// refused or unstarted operation says so and carries no exit code.
func codemodeOpBlock(n int, op tools.DisplayOp) string {
	kind := op.Kind
	if kind == "" {
		kind = "operation"
	}
	lines := []string{fmt.Sprintf("#%d · %s · %s · %s", n, kind, codemodeOutcome(op), codemodeMS(op.Elapsed))}
	if op.Kind == "shell" || op.Command != "" {
		if cmd := op.Command; cmd != "" {
			lines = append(lines, "command: "+cmd)
		} else if op.Target != "" {
			lines = append(lines, "command: "+op.Target)
		}
		if op.Cwd != "" {
			lines = append(lines, "cwd: "+op.Cwd)
		}
		if op.Timeout > 0 {
			lines = append(lines, "timeout: "+op.Timeout.String())
		}
	}
	if op.Exit != nil && (op.Outcome == "completed" || op.Outcome == "outcome_unknown") {
		lines = append(lines, fmt.Sprintf("exit: %d", *op.Exit))
	}
	if op.Cause != "" {
		lines = append(lines, "cause: "+op.Cause)
	}
	if len(op.Args) > 0 {
		// Text, never parsed: a capped argument copy is no longer JSON.
		lines = append(lines, "args: "+string(op.Args))
	}
	if op.Outcome == "completed" {
		if op.Output != "" {
			lines = append(lines, "output:", strings.TrimRight(op.Output, "\n"))
		}
		if op.Reply != "" {
			lines = append(lines, "reply:", strings.TrimRight(op.Reply, "\n"))
		}
	} else if op.Reply != "" {
		lines = append(lines, "reason: "+op.Reply)
	}
	return strings.Join(lines, "\n")
}

// codemodeOutcome is the block's observed outcome in display words. A refused
// or unstarted operation says `not run — refused` with its reason (the cause
// field keeps timeout/cancel distinct).
func codemodeOutcome(op tools.DisplayOp) string {
	switch op.Outcome {
	case "completed":
		return "completed"
	case "outcome_unknown":
		return "started · outcome unknown"
	case "refused", "not_started":
		return "not run — refused"
	case "":
		return "unknown"
	}
	return op.Outcome
}

// codemodeFileBlock is the file outcomes section: the confirmed stage rows,
// their verb and bytes, and the pre-rendered diff for an applied text change.
// The diff is Task 1's stageHunks→formatDiff output — printed, never
// regenerated — so a discarded proposal cannot grow a diff it never had.
func codemodeFileBlock(files []tools.DisplayFile) string {
	lines := []string{"files:"}
	for i, f := range files {
		if i > 0 {
			lines = append(lines, "")
		}
		verb := "replaced"
		switch {
		case f.Op == "edit":
			verb = "edited"
		case f.Op == "create" || f.Created:
			verb = "created"
		}
		status := f.Status
		if status == "" {
			status = "unknown"
		}
		lines = append(lines, fmt.Sprintf("%s %s · %s · %d bytes", verb, f.Path, status, f.Bytes))
		if f.Diff != "" {
			lines = append(lines, strings.TrimRight(f.Diff, "\n"))
		}
	}
	return strings.Join(lines, "\n")
}

// codemodeEnvelope is the model-facing result envelope as the pager's return
// section and the replay receipt read it. Only data is taken from it: the
// display facts stay in the record.
type codemodeEnvelope struct {
	Version   int                 `json:"version"`
	Status    string              `json:"status"`
	Class     string              `json:"class"`
	Message   string              `json:"message"`
	Calls     int                 `json:"calls"`
	MS        int64               `json:"ms"`
	Discarded int                 `json:"discarded"`
	Unknown   int                 `json:"unknown"`
	Landed    []string            `json:"landed"`
	Applied   []codemodeEnvTarget `json:"applied"`
	Batch     *codemodeEnvBatch   `json:"batch"`
	Effects   []codemodeEnvEffect `json:"effects"`
	Value     json.RawMessage     `json:"value"`
	Text      []string            `json:"text"`
	Log       []string            `json:"log"`
}

// codemodeEnvEffect is one live effect row as the envelope carries it: the
// call's sequence, its operation, its typed outcome and — for an unknown
// outcome — the cause. It is content-free by construction (internal/tools'
// effectRow carries no command, arguments or output), so a replay may show it
// verbatim: it is the only place the durable "an effect may have run" fact
// survives a session.
type codemodeEnvEffect struct {
	Seq     int    `json:"seq"`
	Op      string `json:"op"`
	Outcome string `json:"outcome"`
	Cause   string `json:"cause"`
}

// The effect outcomes the producer stamps (internal/tools' effect rows). An
// unknown outcome is the one that must never be summarized as a success: the
// command may have run, so the receipt says so.
const (
	effectOutcomeCompleted = "completed"
	effectOutcomeRefused   = "refused"
	effectOutcomeUnknown   = "outcome_unknown"
)

type codemodeEnvTarget struct {
	Op      string `json:"op"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Bytes   int    `json:"bytes"`
	Created bool   `json:"created"`
}

type codemodeEnvBatch struct {
	Outcome string              `json:"outcome"`
	Targets []codemodeEnvTarget `json:"targets"`
}

// codemodeParseEnvelope accepts only an envelope this build understands: a
// missing, malformed or older receipt must say so, never borrow facts. The
// accepted version is the tools package's own constant, so a producer-side
// bump can never leave the TUI silently reading an older wire shape.
func codemodeParseEnvelope(content string) (codemodeEnvelope, bool) {
	var e codemodeEnvelope
	if strings.TrimSpace(content) == "" {
		return e, false
	}
	if json.Unmarshal([]byte(content), &e) != nil || e.Version != tools.CodemodeEnvelopeVersion {
		return e, false
	}
	return e, true
}

// codemodeEnvelopeFailed reports whether the outer envelope is a failure the
// pager must state: an ordinary failed run, or a program whose return JSON
// cannot carry (a completion status that is still an error). A stopped or
// successful envelope is not one — the record's own stop word and the row
// already say what happened.
func codemodeEnvelopeFailed(e codemodeEnvelope) bool {
	return e.Status == "failed" || e.Status == "unserializable"
}

// codemodeFailureFacts is the outer result's own receipt — status, class and
// message — as the pager's leading section. It reads the model-facing envelope
// the live item already carries in Body (the same reader as
// codemodeProgramReturn), never the display record: a call that dispatched
// operations and then failed keeps the record's row and op blocks, and this
// section is how the outer failure reaches the same pager. A success, stop or
// unreadable envelope adds nothing, so those bodies are unchanged.
func codemodeFailureFacts(content string) string {
	e, ok := codemodeParseEnvelope(content)
	if !ok || !codemodeEnvelopeFailed(e) {
		return ""
	}
	lines := []string{"failure:", "status: " + e.Status}
	if e.Class != "" {
		lines = append(lines, "class: "+e.Class)
	}
	if e.Message != "" {
		lines = append(lines, "message: "+e.Message)
	}
	return strings.Join(lines, "\n")
}

// codemodeProgramReturn is the program's own return — guest text, log and
// value — as data under distinct labels, never as host operation rows.
func codemodeProgramReturn(content string) string {
	e, ok := codemodeParseEnvelope(content)
	if !ok {
		return ""
	}
	var parts []string
	if len(e.Text) > 0 {
		parts = append(parts, "text:\n"+strings.TrimRight(strings.Join(e.Text, "\n"), "\n"))
	}
	if len(e.Log) > 0 {
		parts = append(parts, "log:\n"+strings.TrimRight(strings.Join(e.Log, "\n"), "\n"))
	}
	if v := strings.TrimSpace(string(e.Value)); v != "" && v != "null" {
		parts = append(parts, "value: "+v)
	}
	if len(parts) == 0 {
		return ""
	}
	return "program return:\n" + strings.Join(parts, "\n")
}

// codemodeMS is the record's elapsed in the unit the design's rows use.
func codemodeMS(d time.Duration) string { return fmt.Sprintf("%dms", d.Milliseconds()) }

// codemodeOperand is one operation as the row shows it: a shell's complete
// submitted command line as displayed, or "<kind> <target>" for any other
// capability.
func codemodeOperand(op tools.DisplayOp) string {
	s := strings.TrimSpace(op.Kind + " " + op.Target)
	if op.Kind == "shell" && op.Command != "" {
		s = op.Command
	}
	return codemodeOneLine(s)
}

// codemodeOneLine makes an operand safe for the one-row form: newlines and
// tabs become visible, then the sanitizer neutralizes every other control
// byte. Both happen before the budget is measured, because "…" and "^[" are
// wider than the bytes they replace.
func codemodeOneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\n', '\r':
			b.WriteString("⏎")
		case '\t':
			b.WriteString("⇥")
		default:
			b.WriteRune(r)
		}
	}
	return Sanitize(b.String())
}

// clipClusters keeps at most max grapheme clusters, the ellipsis inside the
// budget. Counted, never truncated by cells: ansi.Truncate is a cell budget,
// and a 128-cell cut holds fewer than 128 wide clusters (V3-6).
func clipClusters(s string, max int) string {
	if max <= 0 {
		return ""
	}
	for i, n := 0, 0; i < len(s); n++ {
		cluster, _ := ansi.FirstGraphemeCluster(s[i:], ansi.GraphemeWidth)
		if cluster == "" {
			break
		}
		next := i + len(cluster)
		if n+1 == max {
			if next < len(s) {
				return s[:i] + "…"
			}
			return s
		}
		i = next
	}
	return s
}

// truncEllipsis fits s to at most cells terminal cells with the ellipsis
// inside the budget (ansi.Truncate writes its tail outside the length).
func truncEllipsis(s string, cells int) string {
	if cells <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= cells {
		return s
	}
	if cells == 1 {
		return "…"
	}
	return ansi.Truncate(s, cells-1, "") + "…"
}
