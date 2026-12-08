package tools

// The codemode trace is the scrollback's view of what one program did: one
// display-only row per nested host call, in the same one-line shape a direct
// tool call prints ("read a.go 1-40/120", "shell go test ./... [exit 0]",
// "stage.edit a.go [+3 −1]"). The TUI is the only consumer: Result.Trace is
// never part of Content, never sent to the model, never persisted in the
// session, and never written to slog or the changeset journal
// (docs/specs/codemode.md, "Output and audit").

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/adeotek/moca/internal/codemode"
)

const (
	// maxTraceRows bounds the scrollback lines one program can print. The
	// engine's own call cap is the real bound (256); this is belt and braces
	// for a future budget change.
	maxTraceRows = 256
	// maxTraceDetail bounds one row's pager body (a staged diff, a command's
	// output). Truncate keeps whole head/tail lines and names what it dropped.
	maxTraceDetail = 16 << 10
	// traceSummaryMax leaves room for the scrollback's "▸ #N codemode " prefix:
	// the whole item line stays under the 128-column contract.
	traceSummaryMax = 108
)

// callTrace is one program's trace: serial because the engine dispatches host
// calls in order, but the mutex keeps a future concurrent dispatch honest.
type callTrace struct {
	mu      sync.Mutex
	rows    []TraceRow
	omitted int
}

// add appends one row, clipping its detail and counting past the row cap.
func (t *callTrace) add(row TraceRow) {
	if t == nil {
		return
	}
	row.Summary = strings.TrimSpace(row.Summary)
	row.Detail = Truncate(row.Detail, maxTraceDetail)
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.rows) >= maxTraceRows {
		t.omitted++
		return
	}
	t.rows = append(t.rows, row)
}

// snapshot returns a copy of the rows (the result must not alias the growing
// slice), with an explicit row when the display cap dropped calls.
func (t *callTrace) snapshot() []TraceRow {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.rows) == 0 {
		return nil
	}
	out := append([]TraceRow(nil), t.rows...)
	if t.omitted > 0 {
		out = append(out, TraceRow{Name: "codemode", Summary: fmt.Sprintf("%d more calls omitted (display cap)", t.omitted)})
	}
	return out
}

// detail renders the trace for the aggregate item's pager: the rows the
// scrollback showed, one line each.
func (t *callTrace) detail() string {
	rows := t.snapshot()
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "codemode trace: %d calls\n", len(rows))
	for _, r := range rows {
		mark := "▸"
		if r.IsError {
			mark = "✗"
		}
		fmt.Fprintf(&b, "%s %s %s\n", mark, r.Name, r.Summary)
	}
	return b.String()
}

// attach gives the outer result its trace and a pager body. It is called on
// every return path that ran a program, so a failed or stopped program still
// shows what it did before it stopped.
func (t *callTrace) attach(r Result) Result {
	r.Trace = t.snapshot()
	if r.Detail == "" {
		r.Detail = t.detail()
	}
	return r
}

// wrap records one row per successful or failed capability call. Stage calls
// are recorded by the stage lane itself, which holds the preimage and the edit
// hunks, so a successful stage call must not be duplicated here; a failed one
// has no lane row and is recorded as the error it was.
func (t *callTrace) wrap(next codemode.DispatchFunc) codemode.DispatchFunc {
	return func(ctx context.Context, call codemode.Call) (json.RawMessage, *codemode.CallError) {
		v, cerr := next(ctx, call)
		if cerr == nil && (call.Name == "stage.write" || call.Name == "stage.edit") {
			return v, nil
		}
		t.add(traceRow(call, v, cerr))
		return v, cerr
	}
}

// traceRow turns one completed or failed call into its scrollback row.
func traceRow(call codemode.Call, reply json.RawMessage, cerr *codemode.CallError) TraceRow {
	name := traceName(call.Name)
	a := decodeTraceArgs(call.Args)
	if cerr != nil {
		msg := traceFirstLine(cerr.Message)
		if msg == "" {
			msg = cerr.Class
		}
		return TraceRow{Name: name, Summary: strings.TrimSpace(cerr.Class + ": " + msg), IsError: true}
	}
	switch call.Name {
	case "read":
		var rec struct {
			Lines []struct {
				N int `json:"n"`
			} `json:"lines"`
			Offset int  `json:"offset"`
			Total  int  `json:"total"`
			Staged bool `json:"staged"`
		}
		_ = json.Unmarshal(reply, &rec)
		if rec.Total == 0 {
			return TraceRow{Name: name, Summary: strings.TrimSpace(a.Path + " (empty)")}
		}
		last := rec.Offset
		if n := len(rec.Lines); n > 0 {
			last = rec.Lines[n-1].N
		}
		summary := fmt.Sprintf("%s %d-%d/%d", a.Path, rec.Offset, last, rec.Total)
		if rec.Staged {
			summary += " (staged)"
		}
		return TraceRow{Name: name, Summary: summary, Subject: a.Path}
	case "search":
		var rec struct {
			Total int `json:"total"`
			Shown int `json:"shown"`
		}
		_ = json.Unmarshal(reply, &rec)
		n := rec.Shown
		if n == 0 {
			n = rec.Total
		}
		summary := fmt.Sprintf("%s (%d)", a.Pattern, n)
		if a.Path != "" {
			summary += " in " + a.Path
		}
		return TraceRow{Name: name, Summary: summary, Subject: a.Pattern}
	case "ls":
		var rec struct {
			Path  string `json:"path"`
			Total int    `json:"total"`
		}
		_ = json.Unmarshal(reply, &rec)
		path := rec.Path
		if path == "" {
			path = a.Path
		}
		if path == "" {
			path = "."
		}
		return TraceRow{Name: name, Summary: fmt.Sprintf("%s (%d)", path, rec.Total), Subject: path}
	case "shell":
		var rep struct {
			ExitCode int    `json:"exit_code"`
			Output   string `json:"output"`
			TimedOut bool   `json:"timed_out"`
		}
		_ = json.Unmarshal(reply, &rep)
		status := fmt.Sprintf("[exit %d]", rep.ExitCode)
		if rep.TimedOut {
			status = "[timed out]"
		}
		return TraceRow{
			Name:    name,
			Summary: strings.TrimSpace(traceFirstLine(a.Command) + " " + status),
			Detail:  rep.Output,
			IsError: rep.ExitCode != 0 || rep.TimedOut,
			Subject: a.Command,
		}
	case "mcp.call":
		if a.Server != "" && a.Tool != "" {
			return TraceRow{Name: name, Summary: a.Server + "/" + a.Tool}
		}
	case "mcp.search":
		return TraceRow{Name: name, Summary: strings.TrimSpace("search " + a.Query)}
	case "mcp.describe":
		return TraceRow{Name: name, Summary: strings.TrimSpace(a.Server + "/" + a.Tool)}
	case "web.fetch":
		return TraceRow{Name: name, Summary: traceSubject(call, a)}
	case "web.search":
		return TraceRow{Name: name, Summary: strings.TrimSpace("search " + a.Query)}
	}
	return TraceRow{Name: name, Summary: traceSubject(call, a)}
}

// traceName maps a guest capability to the tool name the scrollback shows.
func traceName(op string) string {
	switch op {
	case "mcp.call", "mcp.search", "mcp.describe":
		return "mcp"
	case "web.fetch", "web.search":
		return "web"
	}
	return op
}

type traceArgs struct {
	Path    string `json:"path"`
	Pattern string `json:"pattern"`
	Command string `json:"command"`
	Server  string `json:"server"`
	Tool    string `json:"tool"`
	Query   string `json:"query"`
	URL     string `json:"url"`
}

func decodeTraceArgs(raw json.RawMessage) traceArgs {
	var a traceArgs
	_ = json.Unmarshal(raw, &a)
	return a
}

// traceSubject is the one-line subject a call operates on, for the operations
// without a richer reply shape.
func traceSubject(call codemode.Call, a traceArgs) string {
	switch {
	case a.Path != "":
		return a.Path
	case a.Pattern != "":
		return a.Pattern
	case a.Command != "":
		return traceFirstLine(a.Command)
	case a.Server != "" && a.Tool != "":
		return a.Server + "/" + a.Tool
	case a.URL != "":
		return a.URL
	case a.Query != "":
		return a.Query
	}
	return call.Name
}

// traceFirstLine keeps a command or error message to one bounded display line.
func traceFirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if len(s) > 100 {
		s = codemode.ClipUTF8(s, 97) + "..."
	}
	return s
}

// traceStaged records one staging call's display row. The row says stage.*,
// not write/edit: nothing is on disk until the program returns and the batch
// applies, so the line must not read as an applied change. The detail is the
// same unified diff the direct edit item's pager shows.
func (s *stageLane) traceStaged(name string, t *stagedTarget, base []byte, hunks []hunk) {
	if s == nil || s.trace == nil || t == nil {
		return
	}
	diff := formatDiff(t.display, stageDiffLines(base), stageDiffLines(t.post), hunks)
	adds, dels := diffCounts(diff)
	summary := fmt.Sprintf("%s [+%d −%d]", t.display, adds, dels)
	if name == "stage.write" && t.absent {
		summary = fmt.Sprintf("%s [+%d]", t.display, adds)
	}
	s.trace.add(TraceRow{Name: name, Summary: summary, Detail: diff, Subject: t.display})
}

// stageDiffLines mirrors the edit tool's diff line model: BOM stripped and CRLF
// normalized before the unified diff is computed.
func stageDiffLines(b []byte) []string {
	return splitLines(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n"))
}

// diffCounts counts added and removed lines in a unified diff (header skipped).
func diffCounts(diff string) (adds, dels int) {
	for _, l := range strings.Split(diff, "\n")[2:] {
		switch {
		case strings.HasPrefix(l, "+"):
			adds++
		case strings.HasPrefix(l, "-"):
			dels++
		}
	}
	return adds, dels
}

// summary renders the compact one-line account of what the program did. It
// names commands and distinct changed files (first-seen order), falls back to
// read/search counts, and trims the action list so the summary stays within
// traceSummaryMax; the trailing duration is always kept.
func (t *callTrace) summary(ms int64) string {
	rows := t.snapshot()
	if len(rows) == 0 {
		return ""
	}
	var cmds, edits, reads []string
	seenEdit, seenRead := map[string]bool{}, map[string]bool{}
	searches, other := 0, 0
	for _, r := range rows {
		switch r.Name {
		case "shell":
			if cmd := oneLine(r.Subject); cmd != "" {
				cmds = append(cmds, cmd)
			} else {
				other++
			}
		case "stage.edit", "stage.write":
			switch {
			case r.Subject == "":
				other++
			case !seenEdit[r.Subject]:
				seenEdit[r.Subject] = true
				edits = append(edits, r.Subject)
			}
		case "read":
			if r.Subject != "" && !seenRead[r.Subject] {
				seenRead[r.Subject] = true
				reads = append(reads, r.Subject)
			}
		case "search":
			if r.Subject != "" {
				searches++
			}
		default:
			other++
		}
	}
	suffix := fmt.Sprintf(" (%dms)", ms)
	budget := traceSummaryMax - len(suffix)
	for cc := len(cmds); cc >= 0; cc-- {
		for ec := len(edits); ec >= 0; ec-- {
			body := composeTraceSummary(cmds[:cc], len(cmds), edits[:ec], len(edits), len(reads), searches, other)
			if body == "" {
				continue
			}
			if len(body) <= budget {
				return body + suffix
			}
		}
	}
	// One command or path alone can still be too long: clip it, and never drop
	// the count. Commands win over edit paths.
	if len(cmds) > 0 {
		prefix := fmt.Sprintf("ran %d %s (", len(cmds), pluralWord(len(cmds), "command"))
		if body := clippedTracePhrase(prefix, cmds[0], budget); body != "" {
			return body + suffix
		}
	}
	if len(edits) > 0 {
		prefix := fmt.Sprintf("changed %d %s (", len(edits), pluralWord(len(edits), "file"))
		if body := clippedTracePhrase(prefix, edits[0], budget); body != "" {
			return body + suffix
		}
	}
	return "program ok" + suffix
}

// composeTraceSummary renders the phrases for the shown entries; the totals
// stay the real counts, so a trimmed list still says how many there were.
func composeTraceSummary(cmds []string, totalCmds int, edits []string, totalEdits int, reads, searches, other int) string {
	var parts []string
	if totalCmds > 0 {
		parts = append(parts, fmt.Sprintf("ran %d %s (%s)", totalCmds, pluralWord(totalCmds, "command"), traceList(cmds, totalCmds)))
	}
	if totalEdits > 0 {
		parts = append(parts, fmt.Sprintf("changed %d %s (%s)", totalEdits, pluralWord(totalEdits, "file"), traceList(edits, totalEdits)))
	}
	if len(parts) == 0 {
		var bits []string
		if reads > 0 {
			bits = append(bits, fmt.Sprintf("read %d %s", reads, pluralWord(reads, "file")))
		}
		if searches > 0 {
			bits = append(bits, fmt.Sprintf("searched %d %s", searches, pluralWord(searches, "pattern")))
		}
		if other > 0 {
			bits = append(bits, fmt.Sprintf("ran %d %s", other, pluralWord(other, "call")))
		}
		if len(bits) == 0 {
			return ""
		}
		parts = append(parts, strings.Join(bits, ", "))
	}
	return strings.Join(parts, ", ")
}

// traceList joins the shown entries and marks an omitted tail.
func traceList(items []string, total int) string {
	s := strings.Join(items, "; ")
	if len(items) >= total {
		return s
	}
	if s == "" {
		return "\u2026"
	}
	return s + "; \u2026"
}

// clippedTracePhrase renders one clipped entry inside its phrase, with the
// ellipsis and closing paren charged to the budget.
func clippedTracePhrase(prefix, item string, budget int) string {
	avail := budget - len(prefix) - len("\u2026)")
	if avail < 1 {
		return ""
	}
	cut := codemode.ClipUTF8(item, avail)
	if cut == "" {
		return ""
	}
	return prefix + cut + "\u2026)"
}

func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// oneLine flattens a multi-line command into the single display list.
func oneLine(s string) string {
	var parts []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			parts = append(parts, l)
		}
	}
	return strings.Join(parts, " ; ")
}
