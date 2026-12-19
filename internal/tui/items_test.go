package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

func TestItems(t *testing.T) {
	var s Items
	th := s.AddThinking("a\nb\nc", 0)
	if th.N != 1 || th.Line != "⋯ #1 thinking 3 lines" {
		t.Fatal(th.Line)
	}
	ok := s.AddTool(llm.ToolCall{Name: "edit"}, tools.Result{Summary: "main.go [+3 −1]", Detail: "DIFF", Content: "c"}, 0)
	if ok.Line != "▸ #2 edit main.go [+3 −1]" || ok.Body != "DIFF" {
		t.Fatal(ok)
	}
	bad := s.AddTool(llm.ToolCall{Name: "read"}, tools.Result{IsError: true, Content: "no such file\nmore"}, 0)
	if bad.Line != "✗ #3 read no such file" || bad.Body != "no such file\nmore" {
		t.Fatal(bad)
	}
	if last, _ := s.Last(); last.N != 3 {
		t.Fatal("last")
	}
	if got, ok := s.Get(2); !ok || got.Kind != "tool" {
		t.Fatal("get")
	}
	if _, ok := s.Get(9); ok {
		t.Fatal("missing")
	}
	pct := s.AddTool(llm.ToolCall{Name: "shell"}, tools.Result{Summary: "echo 100% [exit 0]"}, 0)
	if pct.Line != "▸ #4 shell echo 100% [exit 0]" {
		t.Fatal("summaries are never format strings:", pct.Line)
	}
	// A streamed thinking block carries its duration; a zero one omits it.
	if d := s.AddThinking("x", 12*time.Second); d.Line != "⋯ #5 thinking 1 line · 12s" {
		t.Fatal(d.Line)
	}
	if d := s.AddThinking("x", 500*time.Millisecond); d.Line != "⋯ #6 thinking 1 line · <1s" {
		t.Fatal(d.Line)
	}
}

// A summary that already names its tool prints one name, not two: the
// rejected-program fallback is the live shape ("codemode: syntax" over an
// empty record), and the stopped fallback takes the same row.
func TestToolItemDoesNotRepeatTheName(t *testing.T) {
	var s Items
	bad := s.AddTool(codemodeCall(), tools.Result{IsError: true, Summary: "codemode: syntax", Content: `{"status":"failed"}`}, 0)
	if bad.Line != "✗ #1 codemode syntax" {
		t.Fatalf("line = %q", bad.Line)
	}
	ok := s.AddTool(codemodeCall(), tools.Result{Summary: "codemode: stopped (steer)"}, 0)
	if ok.Line != "▸ #2 codemode stopped (steer)" {
		t.Fatalf("line = %q", ok.Line)
	}
	// A summary that does not lead with the tool's own name is untouched.
	plain := s.AddTool(llm.ToolCall{Name: "read"}, tools.Result{Summary: "a/b.go 1-10/40"}, 0)
	if plain.Line != "▸ #3 read a/b.go 1-10/40" {
		t.Fatalf("line = %q", plain.Line)
	}
}

func TestLastOfKind(t *testing.T) {
	var s Items
	if _, ok := s.LastOfKind("thinking"); ok {
		t.Fatal("empty")
	}
	s.AddThinking("one", 0)
	s.AddTool(llm.ToolCall{Name: "ls"}, tools.Result{Summary: "x"}, 0)
	th, ok := s.LastOfKind("thinking")
	if !ok || th.N != 1 {
		t.Fatalf("last thinking: %+v", th)
	}
	if tl, _ := s.LastOfKind("tool"); tl.N != 2 {
		t.Fatalf("last tool: %+v", tl)
	}
}

// codemodeCall is the outer call the render tests use; the display views read
// the record, never the call's input.
func codemodeCall() llm.ToolCall {
	return llm.ToolCall{Name: "codemode", Input: []byte(`{"program":"return 1","lane":"live"}`)}
}

func msRec(n int) time.Duration { return time.Duration(n) * time.Millisecond }
func exitCode(n int) *int       { return &n }

// rowOf renders one record through the path the TUI takes (Items.AddTool) at
// an unbounded width and returns the whole item line.
func rowOf(rec *tools.CodemodeDisplay, width int) Item {
	var s Items
	return s.AddTool(codemodeCall(), tools.Result{CodemodeDisplay: rec}, width)
}

// The design table, row by row: headline priority, singular/plural, dispatch
// order and the outer elapsed. The stored item is the returned one (V3-4), and
// the model-facing Summary is never the row.
func TestCodemodeRowDesignTable(t *testing.T) {
	cases := []struct {
		name string
		rec  *tools.CodemodeDisplay
		fail bool
		want string
	}{
		{
			name: "two shell invocations",
			rec: &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(4840), Ops: []tools.DisplayOp{
				{Kind: "shell", Command: "rtk grep -n TODO internal", Outcome: "completed", Exit: exitCode(1), Output: "internal/a.go:1:// TODO"},
				{Kind: "shell", Command: "ls -la docs", Outcome: "completed", Exit: exitCode(0)},
			}},
			want: "▸ #1 codemode ran 2 commands (rtk grep -n TODO internal; ls -la docs) (4840ms)",
		},
		{
			name: "read then a confirmed two-file apply",
			rec: &tools.CodemodeDisplay{Lane: "stage", Elapsed: msRec(28), Ops: []tools.DisplayOp{
				{Kind: "read", Target: "go.mod", Outcome: "completed"},
			}, Files: []tools.DisplayFile{
				{Op: "replace", Path: "config.go", Status: "applied", Bytes: 100, Diff: "--- a/config.go\n+++ b/config.go\n"},
				{Op: "create", Path: "config_test.go", Status: "applied", Created: true, Bytes: 120},
			}},
			want: "▸ #1 codemode applied 2 files (config.go; config_test.go) (28ms)",
		},
		{
			name: "only local inspections",
			rec: &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(6), Ops: []tools.DisplayOp{
				{Kind: "read", Target: "go.mod", Outcome: "completed"},
				{Kind: "ls", Target: "internal", Outcome: "completed"},
			}},
			want: "▸ #1 codemode inspected 2 items (read go.mod; ls internal) (6ms)",
		},
		{
			name: "pure JS",
			rec:  &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(3)},
			want: "▸ #1 codemode computed locally (0 host calls) (3ms)",
		},
		{
			name: "refused and not caught",
			fail: true,
			rec: &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(18), Ops: []tools.DisplayOp{
				{Kind: "shell", Command: "ls docs", Outcome: "completed", Exit: exitCode(0)},
				{Kind: "shell", Command: "rm -rf /", Outcome: "refused", Cause: "host", Reply: "denied by policy"},
			}},
			want: "✗ #1 codemode refused · ran 1 command (ls docs) (18ms)",
		},
		{
			name: "mixed: one apply, one command, one read",
			rec: &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(147), Ops: []tools.DisplayOp{
				{Kind: "shell", Command: "echo hi", Outcome: "completed"},
				{Kind: "read", Target: "go.mod", Outcome: "completed"},
			}, Files: []tools.DisplayFile{{Op: "edit", Path: "note.txt", Status: "applied", Bytes: 5}}},
			want: "▸ #1 codemode applied 1 file · ran 1 command (note.txt) (147ms)",
		},
		{
			name: "one command",
			rec: &tools.CodemodeDisplay{Elapsed: msRec(9), Ops: []tools.DisplayOp{
				{Kind: "shell", Command: "ls -la docs", Outcome: "completed"},
			}},
			want: "▸ #1 codemode ran 1 command (ls -la docs) (9ms)",
		},
		{
			name: "one inspection",
			rec: &tools.CodemodeDisplay{Elapsed: msRec(4), Ops: []tools.DisplayOp{
				{Kind: "mcp", Target: "gh/issues", Outcome: "completed"},
			}},
			want: "▸ #1 codemode inspected 1 item (mcp gh/issues) (4ms)",
		},
		{
			// The outer IsError alone owns the mark: a caught refusal is shown
			// and labelled, with the success mark.
			name: "caught refusal still reads refused",
			rec: &tools.CodemodeDisplay{Elapsed: msRec(18), Ops: []tools.DisplayOp{
				{Kind: "shell", Command: "ls docs", Outcome: "completed"},
				{Kind: "shell", Command: "rm -rf /", Outcome: "refused", Cause: "host", Reply: "denied by policy"},
			}},
			want: "▸ #1 codemode refused · ran 1 command (ls docs) (18ms)",
		},
		{
			// A started command with an uncertain settle never reads success.
			name: "uncertain settle",
			rec: &tools.CodemodeDisplay{Elapsed: msRec(1200), Ops: []tools.DisplayOp{
				{Kind: "shell", Command: "sleep 100", Outcome: "outcome_unknown"},
			}},
			want: "▸ #1 codemode started · outcome unknown · ran 1 command (sleep 100) (1200ms)",
		},
		{
			name: "stopped run",
			fail: true,
			rec: &tools.CodemodeDisplay{Stop: "steer", Elapsed: msRec(12), Ops: []tools.DisplayOp{
				{Kind: "shell", Command: "ls docs", Outcome: "completed"},
			}},
			want: "✗ #1 codemode stopped · ran 1 command (ls docs) (12ms)",
		},
		{
			// A stop before any dispatch observed nothing: the row leads with
			// the stop and its cause, and never claims a computation the host
			// did not see.
			name: "stopped before any dispatch",
			fail: true,
			rec:  &tools.CodemodeDisplay{Stop: "steer", Elapsed: msRec(12)},
			want: "✗ #1 codemode stopped (steer) (12ms)",
		},
		{
			name: "partial batch",
			fail: true,
			rec: &tools.CodemodeDisplay{Elapsed: msRec(30), Files: []tools.DisplayFile{
				{Op: "replace", Path: "a.go", Status: "applied", Bytes: 10},
				{Op: "replace", Path: "b.go", Status: "not_started", Bytes: 20},
			}},
			want: "✗ #1 codemode partial · applied 1 file (a.go) (30ms)",
		},
		{
			name: "discarded proposal",
			fail: true,
			rec: &tools.CodemodeDisplay{Elapsed: msRec(30), Files: []tools.DisplayFile{
				{Op: "create", Path: "b.go", Status: "not_started", Created: true, Bytes: 20},
			}},
			want: "✗ #1 codemode not run · no files applied (30ms)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s Items
			// A misleading Summary proves the row never reads it.
			it := s.AddTool(codemodeCall(), tools.Result{IsError: c.fail, Summary: "codemode: program ok (99 calls, 99ms)", CodemodeDisplay: c.rec}, 0)
			if it.Line != c.want {
				t.Fatalf("row:\n got %q\nwant %q", it.Line, c.want)
			}
			stored, ok := s.Get(1)
			if !ok || stored.Display != c.rec || stored.Line != c.want {
				t.Fatalf("the stored item carries the record (V3-4): %+v", stored)
			}
		})
	}
}

// The 128-grapheme budget is counted, not measured in cells: the ellipsis sits
// inside it, a wide cluster counts once, and a combining mark does not split a
// grapheme (V3-6).
func TestCodemodeRowGraphemeBudget(t *testing.T) {
	row := func(cmd string) string {
		return rowOf(&tools.CodemodeDisplay{Ops: []tools.DisplayOp{
			{Kind: "shell", Command: cmd, Outcome: "completed"},
		}}, 0).Line
	}
	for _, n := range []int{127, 128} {
		cmd := strings.Repeat("a", n)
		if got := row(cmd); !strings.Contains(got, "("+cmd+")") {
			t.Errorf("%d clusters must be kept whole: %q", n, got)
		}
	}
	got := row(strings.Repeat("a", 129))
	if !strings.Contains(got, "("+strings.Repeat("a", 127)+"…)") {
		t.Errorf("129 clusters keep the first 127 and the ellipsis: %q", got)
	}
	// 128 CJK graphemes are 256 cells: a cell cut would keep 64, the counted
	// budget keeps all 128.
	wide := strings.Repeat("你", 128)
	if got := row(wide); !strings.Contains(got, "("+wide+")") {
		t.Errorf("a wide cluster counts once: %q", got)
	}
	if got := row(strings.Repeat("你", 129)); !strings.Contains(got, "("+strings.Repeat("你", 127)+"…)") {
		t.Errorf("129 wide clusters: %q", got)
	}
	// A combining mark is part of its base's cluster (two runes, one cluster).
	if got := row(strings.Repeat("e\u0301", 129)); !strings.Contains(got, "("+strings.Repeat("e\u0301", 127)+"…)") {
		t.Errorf("combining marks are one grapheme: %q", got)
	}
}

// The cell fit is applied once, inside add, against the width minus the
// "mark #n " prefix every item line carries (V4-1).
func TestCodemodeRowFitsTheTerminalWidth(t *testing.T) {
	rec := &tools.CodemodeDisplay{Elapsed: msRec(147), Files: []tools.DisplayFile{
		{Op: "edit", Path: "note.txt", Status: "applied", Bytes: 5},
	}, Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "rtk grep -n TODO internal", Outcome: "completed"},
		{Kind: "read", Target: "go.mod", Outcome: "completed"},
	}}
	const full = "▸ #1 codemode applied 1 file · ran 1 command (note.txt) (147ms)"
	for _, width := range []int{20, 40, 80, 120} {
		it := rowOf(rec, width)
		if w := lipgloss.Width(it.Line); w > width {
			t.Errorf("width %d: line is %d cells: %q", width, w, it.Line)
		}
		if strings.Contains(it.Line, "\n") {
			t.Errorf("width %d: the row must never wrap: %q", width, it.Line)
		}
		if !strings.HasPrefix(it.Line, "▸ #1 codemode ") {
			t.Errorf("width %d: prefix + name survive: %q", width, it.Line)
		}
		if width >= 80 && it.Line != full {
			t.Errorf("width %d: the whole row fits:\n got %q\nwant %q", width, it.Line, full)
		}
		if width < 80 && strings.Count(it.Line, "…") != 1 {
			t.Errorf("width %d: one clamp only: %q", width, it.Line)
		}
	}
	// Never wider than the width allows, including a row that has just the
	// prefix's room. (Below the prefix's own 5 cells no item line can fit;
	// printItem's clamp owns that degenerate case.)
	for _, width := range []int{6, 7, 12} {
		if it := rowOf(rec, width); lipgloss.Width(it.Line) > width {
			t.Errorf("width %d: %q", width, it.Line)
		}
	}
}

// Operands reach the one-line form with newlines and tabs visible, quoted
// spaces and `rtk` kept, and every control byte sanitized before styling.
func TestCodemodeRowSingleLinesAndSanitizesOperands(t *testing.T) {
	it := rowOf(&tools.CodemodeDisplay{Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "printf 'a	b'\necho \x1b[31mred", Outcome: "completed"},
	}}, 0)
	for _, bad := range []string{"\n", "	", "\x1b"} {
		if strings.Contains(it.Line, bad) {
			t.Fatalf("control byte %q survived: %q", bad, it.Line)
		}
	}
	for _, want := range []string{"a⇥b", "⏎echo", "^[[31mred"} {
		if !strings.Contains(it.Line, want) {
			t.Errorf("row lacks %q: %q", want, it.Line)
		}
	}
	if !strings.Contains(it.Line, "printf 'a⇥b'⏎echo ^[[31mred") {
		t.Errorf("the submitted quoting is kept: %q", it.Line)
	}
}

// codemodePagerRecord exercises every body section: a completed shell with its
// captured output (and the runner's omission marker), a refused shell, a
// non-shell answer, a refused stage call, one applied file with a diff and one
// unapplied file. Its derived row and pager title are pinned elsewhere
// ("partial"), so tests that need further branches extend it locally.
func codemodePagerRecord() *tools.CodemodeDisplay {
	return &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(28), Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "go test ./... 2>&1 | tail -5", Cwd: "/home/u/proj", Timeout: 30 * time.Second,
			Outcome: "completed", Exit: exitCode(1), Output: "FAIL\n[… 12 bytes omitted]\n", Elapsed: msRec(1200)},
		{Kind: "shell", Command: "rm -rf /", Cwd: "/home/u/proj", Timeout: 30 * time.Second,
			Outcome: "refused", Cause: "host", Reply: "denied by policy", Elapsed: msRec(2)},
		{Kind: "read", Target: "go.mod", Outcome: "completed", Args: []byte(`{"path":"go.mod"}`),
			Reply: `{"content":"module x"}`, Elapsed: time.Millisecond},
		{Kind: "stage", Target: "config.go", Outcome: "refused", Cause: "host",
			Reply: "stage refused: no tracked read", Args: []byte(`{"path":"config.go"}`), Elapsed: 0},
	}, Files: []tools.DisplayFile{
		{Op: "replace", Path: "config.go", Status: "applied", Bytes: 1234,
			Diff: "--- a/config.go\n+++ b/config.go\n@@ -1 +1 @@\n-old\n+new\n"},
		{Op: "create", Path: "new.go", Status: "not_started", Created: true, Bytes: 10},
	}}
}

// The pager body holds one numbered block per host operation in dispatch
// order, the file outcomes from the record's pre-rendered diffs, and nothing
// built from the row. The record's own four ops and two files are extended
// locally with the branches only the body renders: a shell whose settle is
// unknown (it started, so it keeps its exit code), an unserved capability's
// block (an empty kind renders as "operation", never a bare word), an
// applied edit and a status-less row that must read "unknown", never "".
func TestCodemodeBodyRendersBlocksInOrder(t *testing.T) {
	rec := codemodePagerRecord()
	rec.Ops = append(rec.Ops, []tools.DisplayOp{
		{Kind: "shell", Command: "make test", Cwd: "/home/u/proj", Timeout: 30 * time.Second,
			Outcome: "outcome_unknown", Exit: exitCode(0), Elapsed: msRec(9)},
		{Kind: "", Target: "tools.batchRead", Outcome: "refused", Cause: "host",
			Reply: "not served in this build", Elapsed: time.Millisecond},
	}...)
	rec.Files = append(rec.Files, []tools.DisplayFile{
		{Op: "edit", Path: "x.go", Status: "applied", Bytes: 20,
			Diff: "--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n"},
		{Op: "replace", Path: "y.go", Status: "", Bytes: 8},
	}...)
	body := codemodeBody(rec)
	marks := []string{
		"#1 · shell · completed · 1200ms",
		"command: go test ./... 2>&1 | tail -5",
		"cwd: /home/u/proj",
		"timeout: 30s",
		"exit: 1",
		"FAIL",
		"[… 12 bytes omitted]",
		"#2 · shell · not run — refused · 2ms",
		"reason: denied by policy",
		"#3 · read · completed · 1ms",
		`args: {"path":"go.mod"}`,
		`reply:`,
		`{"content":"module x"}`,
		"#4 · stage · not run — refused",
		"reason: stage refused: no tracked read",
		"#5 · shell · started · outcome unknown · 9ms",
		"exit: 0",
		"#6 · operation · not run — refused · 1ms",
		"reason: not served in this build",
		"files:",
		"replaced config.go · applied · 1234 bytes",
		"+new",
		"created new.go · not_started · 10 bytes",
		"edited x.go · applied · 20 bytes",
		"+b",
		"replaced y.go · unknown · 8 bytes",
	}
	last := -1
	for _, want := range marks {
		i := strings.Index(body, want)
		if i < 0 {
			t.Fatalf("body lacks %q:\n%s", want, body)
		}
		if i < last {
			t.Fatalf("%q is out of dispatch order:\n%s", want, body)
		}
		last = i
	}
	// A refused block carries no exit code.
	refused := body[strings.Index(body, "#2 ·"):strings.Index(body, "#3 ·")]
	if strings.Contains(refused, "exit:") {
		t.Fatalf("a refused block must carry no exit code:\n%s", refused)
	}
	// The preview is never the body's source.
	if strings.Contains(body, "codemode ran") {
		t.Fatalf("the body is not the row:\n%s", body)
	}
}

// envelopeJSON builds a receipt fixture the current envelope version
// accepts: the version rides tools.CodemodeEnvelopeVersion, so a
// producer-side bump fails these fixtures loudly instead of quietly reading
// every receipt as "details unavailable". An empty rest is the bare envelope.
func envelopeJSON(rest string) string {
	if rest == "" {
		return fmt.Sprintf(`{"version":%d}`, tools.CodemodeEnvelopeVersion)
	}
	return fmt.Sprintf(`{"version":%d,%s`, tools.CodemodeEnvelopeVersion, rest)
}

// The guest's return is data under distinct labels, not operation rows, and
// the whole body is sanitized before it reaches the viewport (V4-10).
func TestCodemodeBodyProgramReturn(t *testing.T) {
	content := envelopeJSON(`"value":{"n":1},"text":["done"],"log":["l1"],"calls":2,"ms":28}`)
	sec := tools.CodemodeProgramReturn(content)
	for _, want := range []string{"program return:", "text:", "done", "log:", "l1", `value: {"n":1}`} {
		if !strings.Contains(sec, want) {
			t.Fatalf("return section lacks %q: %q", want, sec)
		}
	}
	if sec := tools.CodemodeProgramReturn("not an envelope"); sec != "" {
		t.Fatalf("a non-envelope adds no section: %q", sec)
	}
}

// The TUI accepts exactly the envelope version the tools package stamps:
// tools.CodemodeEnvelopeVersion is the one constant the producer and both
// display surfaces read, so a producer-side bump cannot silently drop the live
// program-return section or turn every replay receipt into "details
// unavailable". An older receipt still says so instead of borrowing facts.
func TestCodemodeEnvelopeVersionPin(t *testing.T) {
	current := fmt.Sprintf(`{"version":%d,"value":{"n":1},"text":["done"],"calls":2,"ms":28}`, tools.CodemodeEnvelopeVersion)
	if sec := tools.CodemodeProgramReturn(current); !strings.Contains(sec, "program return:") {
		t.Fatalf("the current envelope version must keep the live program-return section: %q", sec)
	}
	older := fmt.Sprintf(`{"version":%d,"status":"failed","message":"boom","calls":0,"ms":1}`, tools.CodemodeEnvelopeVersion-1)
	if _, ok := tools.ParseCodemodeEnvelope(older); ok {
		t.Fatalf("an older envelope must not be read as current: %q", older)
	}
	if body := codemodeReceiptBody(older); body != "details unavailable" {
		t.Fatalf("an older receipt says so: %q", body)
	}
	if row := codemodeReceiptRow(older); row != "· receipt only (details unavailable)" {
		t.Fatalf("an older receipt's row says so: %q", row)
	}
}

// /show and ctrl+o open the identical body: both resolve a codemode item's
// record on open, sanitize it once and page it, and the search reaches an
// argument.
func TestCodemodePagerBodyFromShowAndCtrlO(t *testing.T) {
	m := newTestModel()
	m.width = 120
	env := envelopeJSON(`"value":null,"text":["done"],"log":["l1"],"calls":2,"ms":28}`)
	m.items.AddTool(codemodeCall(), tools.Result{CodemodeDisplay: codemodePagerRecord(), Content: env}, m.width)
	m.Update(key("ctrl+o"))
	if m.pager == nil {
		t.Fatal("ctrl+o opens the last item")
	}
	ctrlBody := m.pager.vp.GetContent()
	if !strings.HasPrefix(m.pager.title, "#1 · codemode · live · ") {
		t.Fatalf("header: %q", m.pager.title)
	}
	if !strings.Contains(ctrlBody, "files:") || !strings.Contains(ctrlBody, "program return:") {
		t.Fatalf("body sections:\n%s", ctrlBody)
	}
	m.Update(key("/"))
	typeText(m, "2>&1")
	m.Update(key("enter"))
	if m.pager.hits != 1 {
		t.Fatalf("search reaches the arguments: hits=%d", m.pager.hits)
	}
	m.pager = nil
	m.input.SetBuffer("/show 1")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	simulate(m, cmd)
	if m.pager == nil {
		t.Fatal("/show 1 opens the item")
	}
	if got := m.pager.vp.GetContent(); got != ctrlBody {
		t.Fatalf("/show and ctrl+o must page the identical body:\nctrl+o:\n%s\n/show:\n%s", ctrlBody, got)
	}
}

// codemodeRow is also usable on its own: no record, no row.
func TestCodemodeRowWithoutRecord(t *testing.T) {
	if text, ok := codemodeRow(nil, 0); ok || text != "" {
		t.Fatalf("nil record: %q %v", text, ok)
	}
	if text, ok := codemodeRow(&tools.CodemodeDisplay{}, 0); !ok || text != "codemode computed locally (0 host calls) (0ms)" {
		t.Fatalf("empty record: %q %v", text, ok)
	}
}

// A codemode call without a record — capture off, a recovery result, a
// rejected program, a replay of a non-envelope — keeps the ordinary summary
// row byte for byte.
func TestCodemodeWithoutRecordKeepsTheOrdinaryRow(t *testing.T) {
	var s Items
	it := s.AddTool(codemodeCall(), tools.Result{IsError: true, Content: "boom\nmore"}, 40)
	if it.Line != "✗ #1 codemode boom" || it.Body != "boom\nmore" || it.Display != nil {
		t.Fatalf("fallback row: %+v", it)
	}
}

// A program rejected before dispatch carries a non-nil but empty record:
// Registry.Run attaches the collector on every return path, so the shape says
// nothing about whether the program ran. The outer error is the only evidence,
// and it must not be swallowed: the row says why (the class, from Summary) and
// the pager must not read success over an empty receipt (v5:100).
func TestCodemodeRejectedProgramSaysWhy(t *testing.T) {
	env := envelopeJSON(`"status":"failed","class":"syntax","message":"expecting ';'","line":1,"calls":0,"ms":588,"discarded":0,"unknown":0}`)
	var s Items
	it := s.AddTool(codemodeCall(), tools.Result{
		IsError:         true,
		Summary:         "codemode: syntax",
		Content:         env,
		CodemodeDisplay: &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(588)},
	}, 120)
	if !strings.Contains(it.Line, "✗") || !strings.Contains(it.Line, "syntax") {
		t.Fatalf("a rejected program must say why: %q", it.Line)
	}
	if strings.Contains(it.Line, "computed locally") {
		t.Fatalf("a program that never ran cannot say it computed locally: %q", it.Line)
	}
	if it.Display != nil {
		t.Fatalf("an empty record on a failed call must not own the item: %+v", it)
	}
	if stored, ok := s.Get(1); !ok || stored.Display != nil || stored.Line != it.Line {
		t.Fatalf("the stored item is the fallback item: %+v", stored)
	}

	p := newPager(it, 120, 40, "#00ff00")
	if strings.Contains(p.title, "· ok ·") {
		t.Fatalf("a failed call must not page a success header: %q", p.title)
	}
	if p.body == "" {
		t.Fatal("a failed call must page its receipt, not an empty body")
	}
	for _, want := range []string{`"status":"failed"`, `"class":"syntax"`, "expecting ';'"} {
		if !strings.Contains(p.body, want) {
			t.Fatalf("the pager keeps the envelope facts (%q missing):\n%s", want, p.body)
		}
	}
}

// A failed call that still dispatched operations keeps the record's row — the
// host did observe them — but the pager must not read success. The outer
// result status rides the item (the record cannot express it): the header says
// failed and the body carries the envelope's status/class/message ahead of the
// op blocks, so the outer failure reaches the same pager as the record.
func TestCodemodeFailedWithOpsPagesFailed(t *testing.T) {
	env := envelopeJSON(`"status":"failed","class":"host","message":"ls docs: the host call failed","calls":1,"ms":18,"discarded":0,"unknown":0}`)
	rec := &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(18), Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "ls docs", Outcome: "completed", Exit: exitCode(0)},
	}}
	var s Items
	it := s.AddTool(codemodeCall(), tools.Result{
		IsError:         true,
		Summary:         "codemode: host",
		Content:         env,
		CodemodeDisplay: rec,
	}, 120)
	if !it.Failed || it.Display != rec {
		t.Fatalf("a failed call with ops carries the record and its outer status: %+v", it)
	}
	stored, ok := s.Get(1)
	if !ok || !stored.Failed || stored.Display != rec {
		t.Fatalf("the stored item carries both (V3-4): %+v", stored)
	}
	if it.Line != "✗ #1 codemode ran 1 command (ls docs) (18ms)" {
		t.Fatalf("the record still owns the row: %q", it.Line)
	}

	p := newPager(stored, 120, 40, "#00ff00")
	if p.title != "#1 · codemode · live · failed · 18ms" {
		t.Fatalf("a failed call pages failed, never ok: %q", p.title)
	}
	for _, want := range []string{
		"status: failed",
		"class: host",
		"message: ls docs: the host call failed",
		"#1 · shell · completed · 0ms",
		"command: ls docs",
	} {
		if !strings.Contains(p.body, want) {
			t.Fatalf("the failed pager body lacks %q:\n%s", want, p.body)
		}
	}
	// The reason leads: the failure facts come before the operations they
	// explain.
	if strings.Index(p.body, "class: host") > strings.Index(p.body, "command: ls docs") {
		t.Fatalf("the failure section leads the op blocks:\n%s", p.body)
	}
}

// The outer call's other failure status — a return JSON cannot carry — pages
// the same way and carries no class (it is a completion status, not a class).
func TestCodemodeUnserializableWithOpsPagesFailed(t *testing.T) {
	env := envelopeJSON(`"status":"unserializable","message":"the program's return has no JSON representation","calls":1,"ms":7}`)
	rec := &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(7), Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "ls docs", Outcome: "completed"},
	}}
	var s Items
	it := s.AddTool(codemodeCall(), tools.Result{IsError: true, Content: env, CodemodeDisplay: rec}, 120)
	p := newPager(it, 120, 40, "#00ff00")
	if p.title != "#1 · codemode · live · failed · 7ms" {
		t.Fatalf("an unserializable return is a failure: %q", p.title)
	}
	for _, want := range []string{"status: unserializable", "the program's return has no JSON representation"} {
		if !strings.Contains(p.body, want) {
			t.Fatalf("the failure section lacks %q:\n%s", want, p.body)
		}
	}
	if strings.Contains(p.body, "class:") {
		t.Fatalf("an unserializable return carries no class:\n%s", p.body)
	}
}

// The neighbour: a successful call with ops still pages ok, and its success
// envelope adds no failure section. Item.Failed is the outer status only.
func TestCodemodeSuccessWithOpsStillPagesOK(t *testing.T) {
	env := envelopeJSON(`"value":null,"text":["done"],"calls":2,"ms":28}`)
	rec := &tools.CodemodeDisplay{Lane: "live", Elapsed: msRec(28), Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "ls docs", Outcome: "completed", Exit: exitCode(0)},
	}}
	var s Items
	it := s.AddTool(codemodeCall(), tools.Result{CodemodeDisplay: rec, Content: env}, 120)
	if it.Failed {
		t.Fatalf("a successful call's item is not failed: %+v", it)
	}
	p := newPager(it, 120, 40, "#00ff00")
	if !strings.HasPrefix(p.title, "#1 · codemode · live · ok · ") {
		t.Fatalf("a successful call still pages ok: %q", p.title)
	}
	if strings.Contains(p.body, "failure:") || strings.Contains(p.body, "status: failed") {
		t.Fatalf("a success envelope adds no failure facts:\n%s", p.body)
	}
}

// A stop that observed nothing keeps its own honest word: the outer failure
// never overwrites a record-derived status that is not ok.
func TestCodemodeStoppedKeepsItsWord(t *testing.T) {
	env := envelopeJSON(`"status":"stopped","class":"cancelled","message":"the run was stopped","calls":0,"ms":12}`)
	var s Items
	it := s.AddTool(codemodeCall(), tools.Result{
		IsError:         true,
		Content:         env,
		CodemodeDisplay: &tools.CodemodeDisplay{Lane: "live", Stop: "steer", Elapsed: msRec(12)},
	}, 120)
	p := newPager(it, 120, 40, "#00ff00")
	if !strings.HasPrefix(p.title, "#1 · codemode · live · stopped (steer) · ") {
		t.Fatalf("the record's stop word keeps its precedence: %q", p.title)
	}
}

// Item.Failed is the live record's companion: a thinking block, an ordinary
// failed tool and the rejected-program fallback (a failed call whose record
// saw nothing) all carry false, so no other rendering can read it.
func TestCodemodeFailedIsRecordOnly(t *testing.T) {
	var s Items
	th := s.AddThinking("x", 0)
	ordinary := s.AddTool(llm.ToolCall{Name: "read"}, tools.Result{IsError: true, Content: "boom\nmore"}, 0)
	fallback := s.AddTool(codemodeCall(), tools.Result{
		IsError:         true,
		Summary:         "codemode: syntax",
		Content:         envelopeJSON(`"status":"failed","class":"syntax","message":"x"}`),
		CodemodeDisplay: &tools.CodemodeDisplay{Lane: "live"},
	}, 120)
	if fallback.Display != nil {
		t.Fatalf("the rejected-program fallback keeps its ordinary item: %+v", fallback)
	}
	for _, it := range []Item{th, ordinary, fallback} {
		if it.Failed {
			t.Fatalf("only a record-backed codemode item carries the outer status: %+v", it)
		}
	}
}

// The record is stored, not a copy: mutating the returned item's record leaks
// into the stored item (they are the same value — V3-4's failure mode was the
// opposite, a returned copy that left the stored item empty).
func TestCodemodeItemStoresTheRecord(t *testing.T) {
	rec := codemodePagerRecord()
	var s Items
	it := s.AddTool(codemodeCall(), tools.Result{CodemodeDisplay: rec, Content: envelopeJSON("")}, 0)
	if it.Display != rec {
		t.Fatal("the returned item carries the record")
	}
	if stored, ok := s.Get(1); !ok || stored.Display != rec || stored.Body != envelopeJSON("") {
		t.Fatalf("the stored item carries the record: %+v", stored)
	}
	// The aliasing is the pin, not just the identity: the returned item's
	// record IS the stored one, so a mutation through either reaches both
	// (V3-4's failure mode was the opposite — a returned copy that left the
	// stored item empty).
	it.Display.Stop = "steer"
	if stored, ok := s.Get(1); !ok || stored.Display.Stop != "steer" {
		t.Fatalf("mutating the returned record must reach the stored item: %+v", stored)
	}
}
