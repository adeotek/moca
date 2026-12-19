package acp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

// exitPtr is one observed exit code for a codemode display fixture.
func exitPtr(n int) *int { return &n }

func call(name, input string) llm.ToolCall {
	return llm.ToolCall{ID: "call_0", Name: name, Input: json.RawMessage(input)}
}

func TestStartUpdateTable(t *testing.T) {
	cases := []struct {
		name, input, title, kind, loc string
	}{
		{"read", `{"path":"a.go"}`, "read a.go", "read", "/w/a.go"},
		{"write", `{"path":"/abs/b.go","content":"x"}`, "write /abs/b.go", "edit", "/abs/b.go"},
		{"edit", `{"path":"a.go","old_string":"a","new_string":"b"}`, "edit a.go", "edit", "/w/a.go"},
		{"shell", `{"command":"go test ./...\necho hi"}`, "go test ./...", "execute", ""},
		{"search", `{"pattern":"TODO","path":"internal"}`, "search TODO", "search", "/w/internal"},
		{"ls", `{}`, "ls .", "search", ""},
		{"web", `{"op":"search","query":"acp spec"}`, "search acp spec", "fetch", ""},
		{"web", `{"op":"fetch","url":"https://x.dev"}`, "fetch https://x.dev", "fetch", ""},
		{"mcp", `{"action":"call","server":"gh","tool":"issues"}`, "mcp gh/issues", "other", ""},
		{"mcp", `{"action":"search","query":"pr"}`, "mcp search pr", "other", ""},
		{"read", `{"path":`, "read", "read", ""}, // cut-off input: name only, no rawInput
	}
	for _, c := range cases {
		u := startUpdate("1-call_0", "/w", call(c.name, c.input))
		if u.SessionUpdate != updToolCall || u.Status != statusInProgress || u.Title != c.title || u.Kind != c.kind {
			t.Errorf("%s %s: got %+v", c.name, c.input, u)
		}
		if u.Name != c.name {
			t.Errorf("%s: tool name %q, want %q", c.name, u.Name, c.name)
		}
		if c.loc == "" && len(u.Locations) != 0 || c.loc != "" && (len(u.Locations) != 1 || u.Locations[0].Path != c.loc) {
			t.Errorf("%s: locations %+v, want %q", c.name, u.Locations, c.loc)
		}
		if json.Valid([]byte(c.input)) != (u.RawInput != nil) {
			t.Errorf("%s: rawInput %s", c.name, u.RawInput)
		}
		conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: u})
	}
}

func TestShellTitleCappedAt80(t *testing.T) {
	u := startUpdate("1", "/w", call("shell", `{"command":"`+strings.Repeat("é", 100)+`"}`))
	if utf8.RuneCountInString(u.Title) != 80 || !utf8.ValidString(u.Title) {
		t.Fatalf("title %q", u.Title)
	}
}

func TestEndUpdateContent(t *testing.T) {
	u := endUpdate("1", "/w", call("edit", `{"path":"a.go","old_string":"bug","new_string":"fix"}`), tools.Result{Summary: "a.go [+1 −1]"})
	if u.Status != statusCompleted || len(u.Content) != 1 || u.Content[0].Type != "diff" ||
		u.Content[0].Path != "/w/a.go" || *u.Content[0].OldText != "bug" || *u.Content[0].NewText != "fix" {
		t.Errorf("edit: %+v", u)
	}
	u = endUpdate("1", "/w", call("write", `{"path":"n.go","content":""}`), tools.Result{})
	if c := u.Content[0]; c.Type != "diff" || c.OldText != nil || c.NewText == nil || *c.NewText != "" {
		t.Errorf("write: %+v", u.Content)
	}
	u = endUpdate("1", "/w", call("read", `{"path":"a.go"}`), tools.Result{Content: "1|SECRET BODY", Summary: "a.go 1 line"})
	if b, _ := json.Marshal(u); strings.Contains(string(b), "SECRET BODY") || !strings.Contains(string(b), "a.go 1 line") {
		t.Errorf("read leaked its body or lost its summary: %s", b)
	}
	u = endUpdate("1", "/w", call("shell", `{"command":"false"}`), tools.Result{Content: "exit 1", IsError: true})
	if u.Status != statusFailed || u.Content[0].Content.Text != "exit 1" {
		t.Errorf("failed shell: %+v", u)
	}
	u = endUpdate("1", "/w", call("shell", `{"command":"yes"}`), tools.Result{Content: strings.Repeat("a", outputCap) + "TAIL"})
	if txt := u.Content[0].Content.Text; !strings.HasSuffix(txt, "TAIL") || len(txt) > outputCap+64 {
		t.Errorf("shell output not tail-capped: len %d", len(txt))
	}
	u = endUpdate("1", "/w", call("search", `{"pattern":"x"}`), tools.Result{Content: "HEAD" + strings.Repeat("a", outputCap)})
	if txt := u.Content[0].Content.Text; !strings.HasPrefix(txt, "HEAD") || len(txt) > outputCap+64 {
		t.Errorf("search output not head-capped: len %d", len(txt))
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: u})
}

func TestCapKeepsUTF8(t *testing.T) {
	s := strings.Repeat("é", outputCap) // 2 bytes per rune: the cap lands mid-rune
	for _, got := range []string{capHead(s, outputCap), capTail(s, outputCap)} {
		if !utf8.ValidString(got) {
			t.Fatal("cap split a rune")
		}
	}
	if capHead("short", outputCap) != "short" || capTail("short", outputCap) != "short" {
		t.Fatal("short strings must pass unchanged")
	}
}

// The codemode card is the host-observed receipt, not the model-facing result
// JSON: every operation's command comes before any output, so a long output
// cannot push a later command past the head cap, and the JSON envelope (which
// carries no command for a `return r` shell program) is not the card text.
func TestEndUpdateCodemodeReceiptCommandsFirst(t *testing.T) {
	env := `{"version":1,"text":["done"],"calls":2,"ms":28,"effects":[],"value":{"exit_code":0,"output":"big"}}`
	rec := &tools.CodemodeDisplay{Lane: "live", Elapsed: 1205 * time.Millisecond, Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "go test ./... 2>&1 | tail -5", Cwd: "/w", Timeout: 30 * time.Second,
			Outcome: "completed", Exit: exitPtr(1), Output: "FAIL\n", Elapsed: 1200 * time.Millisecond},
		{Kind: "shell", Command: "git status --short", Cwd: "/w", Timeout: 30 * time.Second,
			Outcome: "completed", Exit: exitPtr(0), Output: "M a.go\n", Elapsed: 5 * time.Millisecond},
		{Kind: "read", Target: "go.mod", Outcome: "completed", Args: json.RawMessage(`{"path":"go.mod"}`),
			Reply: `{"content":"module x"}`, Elapsed: time.Millisecond},
	}, Files: []tools.DisplayFile{
		{Op: "edit", Path: "a.go", Status: "applied", Bytes: 12, Diff: "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-a\n+b"},
	}}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…","lane":"live"}`), tools.Result{Content: env, CodemodeDisplay: rec})
	if u.Status != statusCompleted || len(u.Content) != 1 || u.Content[0].Type != "content" {
		t.Fatalf("codemode update: %+v", u)
	}
	txt := u.Content[0].Content.Text
	marks := []string{
		"#1 · shell · completed · 1200ms",
		"command: go test ./... 2>&1 | tail -5",
		"exit: 1",
		"#2 · shell · completed · 5ms",
		"command: git status --short",
		"#3 · read · completed · 1ms",
		`args: {"path":"go.mod"}`,
		"files:",
		"edited a.go · applied · 12 bytes",
		"output #1:\nFAIL",
		"output #2:\nM a.go",
		`reply #3:`,
		`{"content":"module x"}`,
		"diff a.go:",
		"--- a/a.go\n+++ b/a.go",
		"+b",
		"program return:",
		"text:\ndone",
		`value: {"exit_code":0,"output":"big"}`,
	}
	last := -1
	for _, want := range marks {
		i := strings.Index(txt, want)
		if i < 0 {
			t.Fatalf("receipt lacks %q:\n%s", want, txt)
		}
		if i < last {
			t.Fatalf("%q is out of order in the receipt:\n%s", want, txt)
		}
		last = i
	}
	if strings.Contains(txt, `"version":1`) {
		t.Fatalf("the card must be the receipt, not the result JSON:\n%s", txt)
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: u})
}

// The receipt is head-capped like every ACP content: with op #1's output
// filling the cap, every command still survives and the cut lands in the
// output — what the raw JSON envelope could not keep, because its value came
// before the metadata.
func TestEndUpdateCodemodeReceiptCapsAfterCommands(t *testing.T) {
	env := `{"version":1,"text":[],"calls":2,"ms":28,"value":{"exit_code":0,"output":"` + strings.Repeat("x", outputCap) + `"}}`
	rec := &tools.CodemodeDisplay{Lane: "live", Elapsed: 1205 * time.Millisecond, Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "go test ./...", Outcome: "completed", Output: strings.Repeat("x", outputCap), Elapsed: 1200 * time.Millisecond},
		{Kind: "shell", Command: "git status --short", Outcome: "completed", Output: "M a.go\n", Elapsed: 5 * time.Millisecond},
	}}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…","lane":"live"}`), tools.Result{Content: env, CodemodeDisplay: rec})
	txt := u.Content[0].Content.Text
	if len(txt) > outputCap+64 {
		t.Fatalf("receipt not head-capped: %d bytes", len(txt))
	}
	for _, want := range []string{"command: go test ./...", "command: git status --short", "output #1:"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("the capped receipt lost %q:\n%s", want, txt)
		}
	}
	if strings.Index(txt, "command: git status --short") > strings.Index(txt, "output #1:") {
		t.Fatalf("a command was pushed behind the outputs:\n%s", txt)
	}
}

// A failed codemode call leads with the envelope's own failure facts and still
// carries the host-observed operations; an unserializable return takes the
// same path with its own status and no class.
func TestEndUpdateCodemodeFailedLeadsWithFacts(t *testing.T) {
	env := `{"version":1,"status":"failed","class":"host","message":"ls docs: the host call failed","calls":1,"ms":18}`
	rec := &tools.CodemodeDisplay{Lane: "live", Elapsed: 18 * time.Millisecond, Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "ls docs", Outcome: "completed"},
	}}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…"}`), tools.Result{IsError: true, Content: env, CodemodeDisplay: rec})
	if u.Status != statusFailed || len(u.Content) != 1 {
		t.Fatalf("failed codemode update: %+v", u)
	}
	txt := u.Content[0].Content.Text
	for _, want := range []string{"failure:", "status: failed", "class: host", "message: ls docs: the host call failed", "command: ls docs"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("failed receipt lacks %q:\n%s", want, txt)
		}
	}
	if strings.Index(txt, "status: failed") > strings.Index(txt, "command: ls docs") {
		t.Fatalf("the failure facts must lead the operations:\n%s", txt)
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: u})

	un := `{"version":1,"status":"unserializable","message":"the program's return has no JSON representation","calls":1,"ms":7}`
	u = endUpdate("2", "/w", call("codemode", `{"program":"…"}`), tools.Result{IsError: true, Content: un,
		CodemodeDisplay: &tools.CodemodeDisplay{Lane: "live", Ops: rec.Ops}})
	txt = u.Content[0].Content.Text
	for _, want := range []string{"status: unserializable", "the program's return has no JSON representation"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("unserializable receipt lacks %q:\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "class:") {
		t.Fatalf("an unserializable return carries no class:\n%s", txt)
	}
}

// A stopped program says so on the card too: the TUI names the stop in the
// pager title, so the ACP card text has to carry the stop and its cause.
func TestEndUpdateCodemodeStoppedSaysSo(t *testing.T) {
	env := `{"version":1,"status":"stopped","class":"cancelled","message":"the user sent a message while this program ran, so no new work was started","stop":"steer","calls":1,"ms":12}`
	rec := &tools.CodemodeDisplay{Lane: "live", Stop: "steer", Elapsed: 12 * time.Millisecond, Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "sleep 5", Outcome: "refused", Cause: "steer", Reply: "the command was not run", Elapsed: time.Millisecond},
	}}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…","lane":"live"}`), tools.Result{IsError: true, Content: env, CodemodeDisplay: rec})
	if u.Status != statusFailed {
		t.Fatalf("stopped codemode status: %q", u.Status)
	}
	txt := u.Content[0].Content.Text
	for _, want := range []string{"stopped (steer):", "class: cancelled", "command: sleep 5", "reason: the command was not run"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("stopped receipt lacks %q:\n%s", want, txt)
		}
	}
}

// A codemode call with no display record — a replayed session (history.go
// builds a Result from the stored content alone), or a result the collector
// never saw — keeps the raw envelope JSON, byte for byte when it fits.
func TestEndUpdateCodemodeWithoutRecordKeepsTheJSON(t *testing.T) {
	env := `{"version":1,"text":[],"calls":1,"ms":5,"value":{"exit_code":0,"output":"hi"}}`
	u := endUpdate("1", "/w", call("codemode", `{"program":"…"}`), tools.Result{Content: env})
	if len(u.Content) != 1 || u.Content[0].Content.Text != env {
		t.Fatalf("recordless codemode must keep its JSON content, got %+v", u.Content)
	}
}

// A timed-out shell op's captured output goes to the outputs block as a
// partial output and only its status line stays inline: the next op's
// command must survive the 8 KiB cap.
func TestEndUpdateCodemodePartialOutputDoesNotHideNextCommand(t *testing.T) {
	env := `{"version":1,"text":[],"calls":2,"ms":30,"value":null}`
	big := strings.Repeat("z", 10<<10)
	rec := &tools.CodemodeDisplay{Lane: "live", Ops: []tools.DisplayOp{
		{Kind: "shell", Command: "sleep 100", Cwd: "/w", Timeout: 30 * time.Second,
			Outcome: "outcome_unknown", Cause: "timeout", Output: big,
			Reply: big + "\n[timed out after 30s — process group killed]", Elapsed: 30 * time.Second},
		{Kind: "shell", Command: "git status --short", Outcome: "completed", Output: "M a.go\n", Elapsed: time.Millisecond},
	}}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…","lane":"live"}`), tools.Result{Content: env, CodemodeDisplay: rec})
	txt := u.Content[0].Content.Text
	if len(txt) > outputCap+64 {
		t.Fatalf("receipt not head-capped: %d bytes", len(txt))
	}
	for _, want := range []string{
		"command: sleep 100",
		"reason: [timed out after 30s — process group killed]",
		"command: git status --short",
		"output #1 (partial):",
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("capped receipt lost %q:\n%s", want, capHead(txt, 2000))
		}
	}
	if strings.Index(txt, "command: git status --short") > strings.Index(txt, "output #1 (partial):") {
		t.Fatalf("the second command was pushed behind the partial output:\n%s", capHead(txt, 2000))
	}
}

// A refused stage op carrying 8 KiB of arguments shows a compact preview
// inline and defers the full copy to outputs: the next op's command survives.
func TestEndUpdateCodemodeLargeArgsDoNotHideNextCommand(t *testing.T) {
	env := `{"version":1,"text":[],"calls":2,"ms":30,"value":null}`
	args, err := json.Marshal(map[string]string{"path": "big.txt", "content": strings.Repeat("y", 8<<10)})
	if err != nil {
		t.Fatal(err)
	}
	rec := &tools.CodemodeDisplay{Lane: "stage", Ops: []tools.DisplayOp{
		{Kind: "stage", Target: "big.txt", Outcome: "refused", Cause: "host", Args: args,
			Reply: "refused: writes outside the workdir need an approval", Elapsed: time.Millisecond},
		{Kind: "shell", Command: "git status --short", Outcome: "completed", Output: "M a.go\n", Elapsed: time.Millisecond},
	}}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…"}`), tools.Result{Content: env, CodemodeDisplay: rec})
	txt := u.Content[0].Content.Text
	if len(txt) > outputCap+64 {
		t.Fatalf("receipt not head-capped: %d bytes", len(txt))
	}
	for _, want := range []string{"command: git status --short", "args: {\"content\":\"yyyy", "args #1:"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("capped receipt lost %q:\n%s", want, capHead(txt, 2000))
		}
	}
	if strings.Index(txt, "command: git status --short") > strings.Index(txt, "args #1:") {
		t.Fatalf("the second command was pushed behind the full arguments:\n%s", capHead(txt, 2000))
	}
}

// A large tools.read reply in a stage-lane program must not hide the staged
// file outcome: the files rows precede the outputs, and the diff follows.
func TestEndUpdateCodemodeFilesSurviveLargeReadReply(t *testing.T) {
	env := `{"version":1,"text":[],"calls":2,"ms":40,"applied":[{"op":"edit","path":"note.txt","status":"applied","bytes":9}],"value":3}`
	reply := `{"lines":[{"text":"` + strings.Repeat("r", 8<<10) + `"}]}`
	rec := &tools.CodemodeDisplay{Lane: "stage", Ops: []tools.DisplayOp{
		{Kind: "read", Target: "huge.txt", Outcome: "completed", Args: json.RawMessage(`{"path":"huge.txt"}`),
			Reply: reply, Elapsed: time.Millisecond},
	}, Files: []tools.DisplayFile{
		{Op: "edit", Path: "note.txt", Status: "applied", Bytes: 9,
			Diff: "--- a/note.txt\n+++ b/note.txt\n@@ -1 +1 @@\n-old\n+new"},
	}}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…"}`), tools.Result{Content: env, CodemodeDisplay: rec})
	txt := u.Content[0].Content.Text
	for _, want := range []string{"files:", "edited note.txt · applied · 9 bytes"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("capped receipt lost the staged outcome %q:\n%s", want, capHead(txt, 2000))
		}
	}
	if strings.Index(txt, "edited note.txt · applied · 9 bytes") > strings.Index(txt, "reply #1:") {
		t.Fatalf("the files rows must precede the read reply:\n%s", capHead(txt, 2000))
	}
	full := codemodeReceipt(rec, env, false)
	if strings.Index(full, "reply #1:") > strings.Index(full, "diff note.txt:") {
		t.Fatalf("the diff must follow the outputs:\n%s", full)
	}
}

// A non-envelope failure (a recovered panic, a marshal error) still leads
// with the outer message even when operations were recorded, and a
// record-only stop still says its cause.
func TestEndUpdateCodemodeNonEnvelopeFailureLeadsWithFacts(t *testing.T) {
	ops := []tools.DisplayOp{
		{Kind: "shell", Command: "git status --short", Outcome: "completed", Output: "M a.go\n"},
	}
	u := endUpdate("1", "/w", call("codemode", `{"program":"…"}`),
		tools.Result{IsError: true, Content: "internal error in codemode: boom — this is a moca bug", CodemodeDisplay: &tools.CodemodeDisplay{Lane: "live", Ops: ops}})
	if u.Status != statusFailed {
		t.Fatalf("status = %q, want failed", u.Status)
	}
	txt := u.Content[0].Content.Text
	if !strings.Contains(txt, "failure:") || !strings.Contains(txt, "message: internal error in codemode: boom") {
		t.Fatalf("the outer failure text was dropped:\n%s", txt)
	}
	if strings.Index(txt, "message: internal error") > strings.Index(txt, "command: git status --short") {
		t.Fatalf("the failure facts must lead the operations:\n%s", txt)
	}

	u = endUpdate("2", "/w", call("codemode", `{"program":"…"}`),
		tools.Result{IsError: true, Content: "plain text result", CodemodeDisplay: &tools.CodemodeDisplay{Stop: "cancel", Ops: ops}})
	txt = u.Content[0].Content.Text
	if !strings.Contains(txt, "stopped (cancel):") {
		t.Fatalf("a record-only stop lost its cause:\n%s", txt)
	}
	if strings.Index(txt, "stopped (cancel):") > strings.Index(txt, "command: git status --short") {
		t.Fatalf("the stop facts must lead the operations:\n%s", txt)
	}
}

// A pure-local live call that dispatched nothing and returned null still gets
// a receipt line, not the raw envelope JSON.
func TestEndUpdateCodemodePureLocalNull(t *testing.T) {
	env := `{"version":1,"text":[],"calls":0,"ms":1,"value":null}`
	u := endUpdate("1", "/w", call("codemode", `{"program":"const x = 1;"}`),
		tools.Result{Content: env, CodemodeDisplay: &tools.CodemodeDisplay{Lane: "live"}})
	if got := u.Content[0].Content.Text; got != "computed locally (0 host calls)" {
		t.Fatalf("pure-local null receipt = %q", got)
	}
}
