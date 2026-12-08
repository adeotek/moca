package tools

// The codemode display trace: the outer result carries one row per nested
// call for the pager and the compact summary; the rows are display-only and
// the model-facing Content is unchanged.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/codemode"
)

// One row per nested call, in script order; the staged edit's row carries the
// direct edit tool's unified diff and the aggregate pager body lists the rows.
func TestCodemodeTraceStageRowsAndDiff(t *testing.T) {
	env, root := testEnv(t)
	writeAndRead(t, env, root, "a.txt", "alpha\nbeta\n")
	r := stageRun(t, env, `
		const rec = await tools.read({path:"a.txt"});
		await tools.stageEdit({path:"a.txt", old_string:"alpha", new_string:"ALPHA"});
		return rec.total;`)
	if r.IsError {
		t.Fatalf("program: %s", r.Content)
	}
	if len(r.Trace) != 2 {
		t.Fatalf("trace rows = %d, want read + stage.edit: %+v", len(r.Trace), r.Trace)
	}
	if got := r.Trace[0]; got.Name != "read" || got.Summary != "a.txt 1-2/2" || got.IsError {
		t.Fatalf("read row = %+v", got)
	}
	edit := r.Trace[1]
	if edit.Name != "stage.edit" || edit.Summary != "a.txt [+1 −1]" || edit.IsError {
		t.Fatalf("edit row = %+v", edit)
	}
	for _, want := range []string{"--- a.txt", "+++ a.txt", "-alpha", "+ALPHA"} {
		if !strings.Contains(edit.Detail, want) {
			t.Fatalf("edit diff missing %q:\n%s", want, edit.Detail)
		}
	}
	if !strings.Contains(r.Detail, "codemode trace: 2 calls") || !strings.Contains(r.Detail, "stage.edit a.txt [+1 −1]") {
		t.Fatalf("aggregate pager body = %q", r.Detail)
	}
	if strings.HasPrefix(r.Summary, "codemode:") {
		t.Fatalf("summary keeps its own name prefix: %q", r.Summary)
	}
	if !strings.HasPrefix(r.Summary, "changed 1 file (a.txt)") {
		t.Fatalf("summary = %q", r.Summary)
	}
	if len(r.Summary) >= 128 {
		t.Fatalf("summary is %d chars, want < 128: %q", len(r.Summary), r.Summary)
	}
}

// A failed program still reports what it did before it failed: the trace is
// attached on the failure path, not only on success.
func TestCodemodeTraceSurvivesFailure(t *testing.T) {
	env, root := testEnv(t)
	writeAndRead(t, env, root, "a.txt", "one\n")
	r := stageRun(t, env, `
		await tools.read({path:"a.txt"});
		throw new Error("boom");`)
	if !r.IsError {
		t.Fatal("the program must fail")
	}
	if len(r.Trace) != 1 || r.Trace[0].Name != "read" {
		t.Fatalf("failed program trace = %+v", r.Trace)
	}
	if !strings.Contains(r.Detail, "codemode trace: 1 calls") {
		t.Fatalf("failed program pager body = %q", r.Detail)
	}
}

// A refused nested call is a row too (marked failed), not a hole in the trace.
func TestCodemodeTraceCarriesRefusals(t *testing.T) {
	env, _ := testEnv(t)
	r := stageRun(t, env, `
		try { await tools.read({path:"nope.txt"}); } catch (e) {}
		return 1;`)
	if r.IsError {
		t.Fatalf("the program caught its refusal: %s", r.Content)
	}
	if len(r.Trace) != 1 {
		t.Fatalf("trace rows = %+v", r.Trace)
	}
	row := r.Trace[0]
	if row.Name != "read" || !row.IsError || row.Summary == "" {
		t.Fatalf("refused row = %+v", row)
	}
}

// A stage.write row is a create summary for an absent target.
func TestCodemodeTraceStageWriteRow(t *testing.T) {
	env, _ := testEnv(t)
	r := stageRun(t, env, `await tools.stageWrite({path:"new.txt", content:"a\nb\n"}); return 1;`)
	if r.IsError {
		t.Fatalf("program: %s", r.Content)
	}
	if len(r.Trace) != 1 {
		t.Fatalf("trace rows = %+v", r.Trace)
	}
	row := r.Trace[0]
	if row.Name != "stage.write" || row.Summary != "new.txt [+2]" {
		t.Fatalf("write row = %+v", row)
	}
	if !strings.Contains(row.Detail, "+a") || !strings.Contains(row.Detail, "+b") {
		t.Fatalf("write diff = %q", row.Detail)
	}
	if !strings.HasPrefix(r.Summary, "changed 1 file (new.txt)") {
		t.Fatalf("summary = %q", r.Summary)
	}
}

// The shell row carries the command, its exit status and its output (the pager
// body), with a nonzero exit marked as a failed inner action.
func TestCodemodeTraceShellRow(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"command": "go test ./...\necho second"})
	reply, _ := json.Marshal(map[string]any{"exit_code": 1, "output": "FAIL\n"})
	row := traceRow(codemode.Call{Name: "shell", Args: args}, reply, nil)
	if row.Name != "shell" || row.Summary != "go test ./... [exit 1]" || !row.IsError || row.Detail != "FAIL\n" {
		t.Fatalf("shell row = %+v", row)
	}
	if row.Subject != "go test ./...\necho second" {
		t.Fatalf("shell subject = %q, want the full command", row.Subject)
	}
	timed, _ := json.Marshal(map[string]any{"exit_code": 0, "timed_out": true})
	row = traceRow(codemode.Call{Name: "shell", Args: args}, timed, nil)
	if row.Summary != "go test ./... [timed out]" || !row.IsError {
		t.Fatalf("timed-out row = %+v", row)
	}
}

// The MCP and web names collapse to the direct tools' names, and an error row
// carries the typed class without a second tool prefix.
func TestCodemodeTraceNamesAndErrors(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"server": "srv", "tool": "lookup"})
	row := traceRow(codemode.Call{Name: "mcp.call", Args: args}, json.RawMessage(`{}`), nil)
	if row.Name != "mcp" || row.Summary != "srv/lookup" {
		t.Fatalf("mcp row = %+v", row)
	}
	row = traceRow(codemode.Call{Name: "stage.edit", Args: json.RawMessage(`{}`)}, nil,
		&codemode.CallError{Class: "refused", Message: "the file was not read"})
	if row.Name != "stage.edit" || !row.IsError || row.Summary != "refused: the file was not read" {
		t.Fatalf("error row = %+v", row)
	}
}

// Two shell calls compress into the requested one-line account, with the full
// commands and the duration.
func TestCodemodeTraceSummaryCommands(t *testing.T) {
	tr := &callTrace{}
	tr.add(TraceRow{Name: "shell", Subject: "rtk grep <args>"})
	tr.add(TraceRow{Name: "shell", Subject: "ls <args>"})
	got := tr.summary(4840)
	want := "ran 2 commands (rtk grep <args>; ls <args>) (4840ms)"
	if got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	if len(got) >= 128 {
		t.Fatalf("summary is %d chars, want < 128", len(got))
	}
}

// A long action list is trimmed with an explicit ellipsis, keeps the real
// count and the duration, and never exceeds the 128-character contract.
func TestCodemodeTraceSummaryTruncates(t *testing.T) {
	tr := &callTrace{}
	for i := 0; i < 4; i++ {
		tr.add(TraceRow{Name: "shell", Subject: strings.Repeat("x", 80)})
	}
	got := tr.summary(4840)
	if len(got) >= 128 {
		t.Fatalf("summary is %d chars, want < 128: %q", len(got), got)
	}
	if !strings.HasPrefix(got, "ran 4 commands (") {
		t.Fatalf("the total count must survive truncation: %q", got)
	}
	if !strings.Contains(got, "…") || !strings.HasSuffix(got, " (4840ms)") {
		t.Fatalf("summary = %q", got)
	}
}

// Changed files are distinct paths, in first-seen order; commands come first.
func TestCodemodeTraceSummaryEditsAndReads(t *testing.T) {
	tr := &callTrace{}
	tr.add(TraceRow{Name: "stage.edit", Subject: "a.go"})
	tr.add(TraceRow{Name: "stage.edit", Subject: "a.go"})
	tr.add(TraceRow{Name: "stage.write", Subject: "b.go"})
	tr.add(TraceRow{Name: "shell", Subject: "go test ./..."})
	if got, want := tr.summary(456), "ran 1 command (go test ./...), changed 2 files (a.go; b.go) (456ms)"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}

	ro := &callTrace{}
	ro.add(TraceRow{Name: "read", Subject: "a.go"})
	ro.add(TraceRow{Name: "read", Subject: "a.go"})
	ro.add(TraceRow{Name: "search", Subject: "Parse"})
	if got, want := ro.summary(90), "read 1 file, searched 1 pattern (90ms)"; got != want {
		t.Fatalf("read-only summary = %q, want %q", got, want)
	}
}
