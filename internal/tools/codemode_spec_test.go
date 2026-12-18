package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

// The mode-on declaration is its own frozen surface: the eight-tool golden
// (TestSchemasFrozen) stays untouched because the codemode spec cannot join it
// without making the golden mode-aware (§2). This literal is that pin — name,
// the description's bytes and the exact input schema — and a change here is a
// product-surface decision, not a refactor.
func TestCodemodeSpecFrozen(t *testing.T) {
	const wantName = "codemode"
	const wantDescription = "Run JavaScript in a sandboxed QuickJS reactor; the JSON return is the result, text() emits text. " +
		"Await every host call: calls run in order, never overlap; batch reads: one tools.batchRead, never Promise.all. API: " +
		"tools.read({path,offset?,limit?}); tools.search({pattern,path?,glob?}); tools.ls({path}); tools.batchRead runs 1-16 serially; " +
		"tools.stageWrite/tools.stageEdit stage in the stage lane (one applies, several ask once and apply in order, no cross-file rollback); " +
		"tools.shell({command,timeout?}) runs one command in the live lane under the shell policy; " +
		"tools.mcp.search/describe find a tool (live lane, no approval), then tools.mcp.call({server,tool,args?}) calls it under its approvals. " +
		"tools.web.search/fetch use the web authority. log(s) is diagnostics."
	const wantSchema = `{"type":"object","properties":{` +
		`"program":{"type":"string","description":"the whole JavaScript program body"},` +
		`"lane":{"type":"string","enum":["stage","live"],"description":"optional lane (default stage): stage reads and stages files, live runs shell serially and refuses staging"},` +
		`"timeout_ms":{"type":"integer","description":"optional active deadline in milliseconds (1-30000, default 10000)"}},` +
		`"required":["program"],"additionalProperties":false}`

	spec := codemodeTool{}.Spec()
	if spec.Name != wantName {
		t.Fatalf("name = %q, want %q", spec.Name, wantName)
	}
	if spec.Description != wantDescription {
		t.Fatalf("the codemode description changed; it is frozen per SPECS §2 (a schema or description change is a surface decision):\n got %q\nwant %q", spec.Description, wantDescription)
	}
	if n := len(spec.Description); n > 768 {
		t.Fatalf("the codemode description is %d bytes; the cap is 768", n)
	}
	if string(spec.Schema) != wantSchema {
		t.Fatalf("the codemode schema changed; it is frozen per SPECS §2:\n got %s\nwant %s", spec.Schema, wantSchema)
	}
	if !json.Valid(spec.Schema) {
		t.Fatalf("the codemode schema is not valid JSON: %s", spec.Schema)
	}
	// The description must carry the contract clauses the plan names, or the
	// model invents overlap and looks for tools this build does not declare.
	for _, clause := range []string{"sandboxed", "Await every host call", "tools.batchRead", "tools.stageWrite", "tools.stageEdit",
		"several ask once and apply in order", "no cross-file rollback", "tools.shell", "live lane", "tools.web.search/fetch",
		"text()", "log(s)", "tools.mcp.call", "tools.mcp.search/describe", "no approval"} {
		if !strings.Contains(spec.Description, clause) {
			t.Errorf("the description does not state %q", clause)
		}
	}
	if strings.Contains(spec.Description, "Promise.all") && !strings.Contains(spec.Description, "never Promise.all") {
		t.Error("the description mentions Promise.all without denying overlap")
	}
}

// The mode-on registry is exactly [codemode, web], in that order: the outer
// declaration and the dispatch allowlist are the same pair (§2).
func TestCodemodeSurfaceIsTheTwoToolPair(t *testing.T) {
	specs := NewRegistry(CodemodeSurface()...).Specs()
	if len(specs) != 2 || specs[0].Name != "codemode" || specs[1].Name != "web" {
		t.Fatalf("mode-on surface = %v, want exactly [codemode web]", specs)
	}
	if specs[1].Description != (webTool{}).Spec().Description || string(specs[1].Schema) != string((webTool{}).Spec().Schema) {
		t.Fatal("the mode-on web tool must be the frozen direct web tool, byte for byte")
	}
}

func TestCodemodeShellPausesActiveClock(t *testing.T) {
	// A live-lane shell awaited by the script is wall time the script is not
	// spending: the 150 ms active budget must not kill a 250 ms command with a
	// 5 s shell timeout.
	cmd := "sleep 0.25"
	if runtime.GOOS == "windows" {
		cmd = "Start-Sleep -Milliseconds 250"
	}
	env, _ := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	env.Journal = &liveJournal{}
	env.Effect = EffectIdentity{Session: "session-header", Entry: "use-1", Ordinal: 2}
	program := fmt.Sprintf(`const r = await tools.shell({command:%q, timeout:5}); return 7;`, cmd)
	in, err := json.Marshal(map[string]any{"program": program, "lane": "live", "timeout_ms": 150})
	if err != nil {
		t.Fatal(err)
	}
	res := NewRegistry(codemodeTool{}).Run(context.Background(), env, llm.ToolCall{Name: "codemode", Input: in})
	if res.IsError {
		t.Fatalf("the shell call overran the program's active clock: %s (%s)", res.Content, res.Summary)
	}
	var out struct {
		Value int `json:"value"`
	}
	if err := json.Unmarshal([]byte(res.Content), &out); err != nil || out.Value != 7 {
		t.Fatalf("live result = %q / %v, want value 7", res.Content, err)
	}
}

func TestCodemodeRunServesReadsBatchAndRefusesWebPrompts(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello from the workdir\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := &Env{Root: dir}
	run := func(program string) Result {
		in, err := json.Marshal(map[string]string{"program": program})
		if err != nil {
			t.Fatal(err)
		}
		return codemodeTool{}.Run(context.Background(), env, in)
	}
	res := run(`return (await tools.read({path:"a.txt"})).lines[0].text;`)
	if res.IsError {
		t.Fatalf("read program failed: %s (%s)", res.Content, res.Summary)
	}
	var out struct {
		Value string   `json:"value"`
		Text  []string `json:"text"`
		Calls int      `json:"calls"`
		MS    int64    `json:"ms"`
	}
	if err := json.Unmarshal([]byte(res.Content), &out); err != nil {
		t.Fatalf("result is not the documented JSON: %v (%s)", err, res.Content)
	}
	if out.Value != "hello from the workdir" || out.Calls < 1 || out.Text == nil {
		t.Fatalf("read result = %+v (%s)", out, res.Content)
	}
	res = run(`const b = await tools.batchRead([{tool:"read",args:{path:"a.txt"}},{tool:"ls",args:{path:"."}}]); return {n: b.results.length, complete: b.complete, bytes: b.bytes > 0};`)
	if res.IsError {
		t.Fatalf("batch program failed: %s (%s)", res.Content, res.Summary)
	}
	if !strings.Contains(res.Content, `"value":{"n":2,"complete":true,"bytes":true}`) {
		t.Fatalf("batch result lost its shape: %s", res.Content)
	}
	res = run(`return await tools.web.fetch({url:"http://127.0.0.1:9/x"});`)
	if !res.IsError || !strings.Contains(res.Content, `"class":"refused"`) {
		t.Fatalf("a script-originated private fetch must be refused by the fail-closed asker: %s", res.Content)
	}
	res = run(`return nothingAtAll;`)
	if !res.IsError || !strings.Contains(res.Content, `"class":"script"`) {
		t.Fatalf("a guest failure must carry its class: %s", res.Content)
	}
}
