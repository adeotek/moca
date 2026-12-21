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
		"tools.read({path,offset?,limit?}); tools.search({pattern,path?,glob?}); tools.ls({path}); tools.batchRead runs 1-64 serially; " +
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

// The mixed surface's ninth tool is its own frozen declaration: the builtin
// eight-tool golden stays untouched and this literal is the pin — name, the
// description's bytes (700 cap), the exact schema with no lane field, and the
// contract clauses the plan names.
func TestMixedCodemodeSpecFrozen(t *testing.T) {
	const wantName = "codemode"
	const wantDescription = "Use for bulk/repetitive file edits >5 files; direct tools for lookups/small edits/shell/web/mcp. " +
		"Run JS in the stage-only reactor; JSON return is the result. " +
		"API: tools.read({path,offset?,limit?}) (r.content); tools.search({pattern,path?,glob?,files_only?})->{hits:[{path,line,text}]}; tools.ls({path?,hidden?})->{entries:[{name,type}]}; " +
		"tools.batchRead({requests:[{tool,args}]}) 1-64 serially; tools.stageWrite({path,content}); " +
		"tools.stageEdit({path,old_string,new_string,replace_all?}); text(), log(). " +
		"Await every host call (never Promise.all); max 256 calls / 128 staged files. " +
		"Files land only after a successful return; one applies, several ask once and apply in order, no cross-file rollback."
	const wantSchema = `{"type":"object","properties":{` +
		`"program":{"type":"string","description":"JavaScript program body for bulk file reads, filtering, or staged edits"},` +
		`"timeout_ms":{"type":"integer","description":"optional active deadline in milliseconds (1-30000, default 10000)"}},` +
		`"required":["program"],"additionalProperties":false}`

	spec := codemodeTool{stageOnly: true}.Spec()
	if spec.Name != wantName {
		t.Fatalf("name = %q, want %q", spec.Name, wantName)
	}
	if spec.Description != wantDescription {
		t.Fatalf("the mixed codemode description changed; its bytes are frozen:\n got %q\nwant %q", spec.Description, wantDescription)
	}
	if n := len(spec.Description); n > 700 {
		t.Fatalf("the mixed codemode description is %d bytes; the cap is 700", n)
	}
	if string(spec.Schema) != wantSchema {
		t.Fatalf("the mixed codemode schema changed:\n got %s\nwant %s", spec.Schema, wantSchema)
	}
	if !json.Valid(spec.Schema) {
		t.Fatalf("the mixed codemode schema is not valid JSON: %s", spec.Schema)
	}
	if strings.Contains(string(spec.Schema), `"lane"`) || strings.Contains(string(spec.Schema), "lane") {
		t.Fatal("the mixed schema must not declare a lane property")
	}
	for _, clause := range []string{">5 files", "direct tools", "stage-only",
		"Await every host call", "tools.batchRead", "never Promise.all", "1-64 serially",
		"{path", "{requests", "r.content", "->{hits:[{path,line,text}]}", "->{entries:[{name,type}]}", "256", "128",
		"tools.read", "tools.search", "tools.ls", "tools.stageWrite", "tools.stageEdit", "text()", "log()",
		"land only after a successful return", "several ask once and apply in order", "no cross-file rollback"} {
		if !strings.Contains(spec.Description, clause) {
			t.Errorf("the mixed description does not state %q", clause)
		}
	}
	for _, liveCap := range []string{"tools.shell", "tools.mcp", "tools.web", "filtering/aggregation"} {
		if strings.Contains(spec.Description, liveCap) {
			t.Errorf("the mixed description advertises a capability outside its routing boundary: %q", liveCap)
		}
	}
	// The zero value stays the mode-on declaration, byte for byte.
	if on := (codemodeTool{}).Spec(); on.Description != codemodeDescription || string(on.Schema) != codemodeSchema {
		t.Fatal("the zero value codemodeTool must stay the mode-on declaration")
	}
}

// The mixed surface is the eight frozen builtins in their own order, then the
// stage-only codemode tool as the ninth — nothing else moved.
func TestMixedSurfaceHasNineToolsInOrder(t *testing.T) {
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp", "codemode"}
	mixed := NewRegistry(MixedSurface()...).Specs()
	if len(mixed) != len(want) {
		t.Fatalf("mixed surface has %d tools, want %d", len(mixed), len(want))
	}
	for i, name := range want {
		if mixed[i].Name != name {
			t.Fatalf("mixed[%d] = %q, want %q", i, mixed[i].Name, name)
		}
	}
	builtin := NewRegistry(Builtins()...).Specs()
	if len(builtin) != 8 {
		t.Fatalf("Builtins() has %d tools, want 8", len(builtin))
	}
	for i := range builtin {
		if mixed[i].Name != builtin[i].Name || mixed[i].Description != builtin[i].Description || string(mixed[i].Schema) != string(builtin[i].Schema) {
			t.Fatalf("mixed[%d] %q is not byte-identical to the builtin", i, mixed[i].Name)
		}
	}
	if mixed[8].Description != codemodeMixedDescription || string(mixed[8].Schema) != codemodeMixedSchema {
		t.Fatalf("the ninth tool is not the stage-only declaration: %s", mixed[8].Schema)
	}
	if again := MixedSurface(); len(again) != 9 || len(Builtins()) != 8 {
		t.Fatalf("MixedSurface = %d tools, Builtins = %d tools; want 9 and 8", len(again), len(Builtins()))
	}
}

// StageOnlyCodemode is the single ninth-tool declaration: MixedSurface
// appends exactly it and the /codemode toggle registers the same bytes, so
// the two paths to the stage-only tool cannot drift.
func TestStageOnlyCodemodeIsTheMixedNinth(t *testing.T) {
	ninth := StageOnlyCodemode().Spec()
	mixed := MixedSurface()[8].Spec()
	if ninth.Name != "codemode" || ninth.Description != mixed.Description || string(ninth.Schema) != string(mixed.Schema) {
		t.Fatalf("StageOnlyCodemode differs from MixedSurface()[8]: %+v vs %+v", ninth, mixed)
	}
	if !strings.Contains(ninth.Description, ">5 files") {
		t.Fatalf("not the stage-only description: %.100s", ninth.Description)
	}
}

// Unregister removes a tool's order slot too: toggling codemode off returns
// the exact eight-tool off surface, and dispatching the removed name is the
// ordinary unknown-tool error.
func TestRegistryUnregisterRestoresTheOffSurface(t *testing.T) {
	r := NewRegistry(Builtins()...)
	r.Register(StageOnlyCodemode())
	if got := r.Specs(); len(got) != 9 || got[8].Name != "codemode" {
		t.Fatalf("registered stage-only tool: %d specs", len(got))
	}
	r.Unregister("codemode")
	got := r.Specs()
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp"}
	if len(got) != len(want) {
		t.Fatalf("after Unregister: %d tools, want %d", len(got), len(want))
	}
	for i, n := range want {
		if got[i].Name != n {
			t.Fatalf("after Unregister [%d] = %q, want %q", i, got[i].Name, n)
		}
	}
	res := r.Run(context.Background(), &Env{}, llm.ToolCall{Name: "codemode", Input: json.RawMessage(`{"program":"return 1"}`)})
	if !res.IsError || !strings.Contains(res.Content, `unknown tool "codemode"`) {
		t.Fatalf("removed tool still dispatches: %+v", res)
	}
	r.Unregister("nope") // unknown name: a no-op
	// Re-registering after Unregister appends at the end again (the order slot
	// is not remembered).
	r.Register(StageOnlyCodemode())
	if specs := r.Specs(); len(specs) != 9 || specs[8].Name != "codemode" {
		t.Fatalf("re-registered tool order: %v", specs)
	}
}

// Mixed mode's stage-only tool: `lane` is an unknown property, every live
// capability refuses before any lane runs (naming the direct tool and leaving
// a refused display block), and the stage-only API works and advances the
// investigation state.
func TestMixedCodemodeRefusesLaneAndLiveCapabilities(t *testing.T) {
	mixed := codemodeTool{stageOnly: true}
	env, root := testEnv(t)
	env.CaptureCodemodeDisplay = true
	reg := NewRegistry(mixed)
	runMixed := func(program string) Result {
		t.Helper()
		in, err := json.Marshal(map[string]any{"program": program})
		if err != nil {
			t.Fatal(err)
		}
		return reg.Run(context.Background(), env, llm.ToolCall{Name: "codemode", Input: in})
	}

	// Passing a lane fails the strict decode: the property does not exist.
	res := reg.Run(context.Background(), env, llm.ToolCall{Name: "codemode",
		Input: json.RawMessage(`{"program":"return 1","lane":"live"}`)})
	if !res.IsError || !strings.Contains(res.Content, "invalid arguments") || !strings.Contains(res.Content, `unknown field "lane"`) {
		t.Fatalf("a lane property must be refused as an unknown field: %s", res.Content)
	}

	// Every live capability refuses with a typed refusal naming the direct
	// tool, before any lane ran; the display receipt records the refusal.
	for _, tc := range []struct{ name, program, direct string }{
		{"tools.shell", `return await tools.shell({command:"echo hi"});`, "use the direct shell tool instead"},
		{"tools.mcp.call", `return await tools.mcp.call({server:"s",tool:"t",args:{}});`, "use the direct mcp tool instead"},
		{"tools.mcp.search", `return await tools.mcp.search({server:"s",query:"q"});`, "use the direct mcp tool instead"},
		{"tools.mcp.describe", `return await tools.mcp.describe({server:"s",tool:"t"});`, "use the direct mcp tool instead"},
		{"tools.web.fetch", `return await tools.web.fetch({url:"https://example.com/x"});`, "use the direct web tool instead"},
		{"tools.web.search", `return await tools.web.search({query:"q"});`, "use the direct web tool instead"},
	} {
		res := runMixed(tc.program)
		if !res.IsError || !strings.Contains(res.Content, `"class":"refused"`) {
			t.Fatalf("%s: want a typed refused class: %s", tc.name, res.Content)
		}
		if !strings.Contains(res.Content, tc.name+" is disabled in mixed mode") || !strings.Contains(res.Content, tc.direct) {
			t.Fatalf("%s: the refusal must name the capability and the direct tool: %s", tc.name, res.Content)
		}
		d := res.CodemodeDisplay
		if d == nil || len(d.Ops) != 1 {
			t.Fatalf("%s: display record = %+v, want one refused block", tc.name, d)
		}
		if d.Ops[0].Outcome != effectRefused || !strings.Contains(d.Ops[0].Reply, tc.direct) {
			t.Fatalf("%s: display op = %+v, want refused with the direct-tool reason", tc.name, d.Ops[0])
		}
	}
	if len(env.Executed) != 0 {
		t.Fatalf("a refused shell recorded executed evidence: %v", env.Executed)
	}

	// The stage-only API works: nested reads and search advance the
	// investigation state, and staged edits and writes land after the return.
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\nconst x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a_test.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = runMixed(`const r = await tools.read({path:"a_test.go"});` +
		` await tools.search({pattern:"package"});` +
		` const b = await tools.batchRead([{tool:"read",args:{path:"a.go"}},{tool:"ls",args:{path:"."}}]);` +
		` await tools.stageEdit({path:"a.go", old_string:"const x = 1", new_string:"const x = 2"});` +
		` return {lines: r.lines.length, batch: b.results.length};`)
	if res.IsError {
		t.Fatalf("the stage-only edit must work in mixed mode: %s", res.Content)
	}
	out := decodeStageResult(t, res)
	if out.Version != 1 || len(out.Applied) != 1 {
		t.Fatalf("applied = %+v, want the staged edit", out.Applied)
	}
	if b, err := os.ReadFile(filepath.Join(root, "a.go")); err != nil || string(b) != "package a\nconst x = 2\n" {
		t.Fatalf("a.go = %q / %v, want the staged edit", b, err)
	}
	if res := runMixed(`return await tools.stageWrite({path:"new.txt", content:"hi\n"});`); res.IsError {
		t.Fatalf("the stage-only write must work in mixed mode: %s", res.Content)
	}
	if b, err := os.ReadFile(filepath.Join(root, "new.txt")); err != nil || string(b) != "hi\n" {
		t.Fatalf("new.txt = %q / %v, want the staged write", b, err)
	}
	if !env.TestSeen || !env.Searched {
		t.Fatalf("investigation state = TestSeen:%v Searched:%v, want both true", env.TestSeen, env.Searched)
	}
	if err := env.Reads.Check(filepath.Join(root, "a.go")); err != nil {
		t.Fatalf("the nested read was not recorded as a tracked read: %v", err)
	}
}
