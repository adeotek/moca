//go:build !windows

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/llm"
)

func TestShellToolApprovals(t *testing.T) {
	env, _ := testEnv(t)
	env.ShellEnv = os.Environ()
	cmds := &fakeCmds{need: []string{"python"}}
	env.Commands = cmds
	var asked []Question
	env.Ask = func(_ context.Context, q Question) Answer { asked = append(asked, q); return AllowAlways }
	r := run(t, shellTool{}, env, map[string]any{"command": "echo hi"})
	if r.IsError || !strings.Contains(r.Content, "hi") || !strings.Contains(r.Content, "[exit 0]") {
		t.Fatal(r.Content)
	}
	if len(asked) != 1 || !asked[0].CanAlways || len(cmds.allowed) != 1 {
		t.Fatalf("asked %+v allowed %v", asked, cmds.allowed)
	}
	cmds.need, cmds.every = nil, []string{"rm"}
	env.Ask = func(context.Context, Question) Answer { return Deny }
	r = run(t, shellTool{}, env, map[string]any{"command": "rm x"})
	if !r.IsError || !strings.Contains(r.Content, "rm") || !strings.Contains(r.Content, "refused") {
		t.Fatal(r.Content)
	}
	env.Ask = nil
	if r := run(t, shellTool{}, env, map[string]any{"command": "rm x"}); !r.IsError {
		t.Fatal("no asker = deny (one-shot mode)")
	}
	if r := run(t, shellTool{}, env, map[string]any{"command": "x", "timeout": 301}); !r.IsError {
		t.Fatal("timeout max 300")
	}
}

func TestShellToolRunsAtRoot(t *testing.T) {
	env, root := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	os.Mkdir(root+"/sub", 0o755)
	run(t, shellTool{}, env, map[string]any{"command": "cd sub"})
	r := run(t, shellTool{}, env, map[string]any{"command": "pwd -P"})
	if !strings.HasPrefix(strings.TrimSpace(r.Content), root+"\n") && !strings.Contains(r.Content, root+"\n[exit") {
		t.Fatalf("stateless: every call starts at the root, got %q", r.Content)
	}
}

func TestTestRunFailed(t *testing.T) {
	cases := []struct {
		name, cmd, out string
		exit           int
		timed          bool
		want           bool
	}{
		{"go test fails", "go test ./...", "--- FAIL: TestX\nFAIL", 1, false, true},
		{"piped run masks the exit code", "rtk test -- go test ./... 2>&1 | head -50", "[FAIL] FAILURES:\n  --- FAIL: TestTotals", 0, false, true},
		{"passing run", "go test ./...", "ok  	example.com/x	0.002s", 0, false, false},
		{"pytest fails", "pytest -q", "1 failed, 2 passed", 1, false, true},
		{"empty output failure", "go test ./...", "", 1, false, true},
		{"non-test failure", "make build", "error: boom", 1, false, false},
		{"timeout", "go test ./...", "partial", 0, true, false},
	}
	for _, c := range cases {
		if got := testRunFailed(c.cmd, c.out, c.exit, c.timed); got != c.want {
			t.Errorf("%s: failed=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestTestRunCommand(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
	}{
		{"go test ./...", true},
		{"rtk test -- go test ./... 2>&1 | tail -30", true},
		{"pytest -q", true},
		{"ls calc && rtk test -- go test ./calc -v", true},
		{"make build", false},
		{"cat calc/calc.go", false},
	}
	for _, c := range cases {
		if got := testRunCommand(c.cmd); got != c.want {
			t.Errorf("testRunCommand(%q) = %v, want %v", c.cmd, got, c.want)
		}
	}
}

func TestFindTestFile(t *testing.T) {
	cases := []struct{ out, want string }{
		{"--- FAIL: TestTotals (0.00s)\n    calc_test.go:17: Sum([1 2 3]) = 5, want 6\nFAIL", "calc_test.go"},
		{"[FAIL] FAILURES:\n  --- FAIL: TestTotals (0.00s)", ""},
		{"ok  	example.com/x	0.002s", ""},
		{"pkg/deep/foo_test.go:1: boom\nother_test.go:2: x", "pkg/deep/foo_test.go"},
	}
	for _, c := range cases {
		if got := findTestFile(c.out); got != c.want {
			t.Errorf("findTestFile(%q) = %q, want %q", c.out, got, c.want)
		}
	}
}

func TestInvestigationHint(t *testing.T) {
	cases := []struct {
		name string
		env  Env
		want string
	}{
		{"unread failing test", Env{TestFailed: true, FailingTest: "calc_test.go"},
			"\n[hint: tests failed: (1) read the failing test file (calc_test.go) with the read tool, (2) locate the cause with the search tool, (3) only then edit]"},
		{"read but no search", Env{TestFailed: true, TestSeen: true},
			"\n[hint: locate the cause with the search tool before editing]"},
		{"read and searched", Env{TestFailed: true, TestSeen: true, Searched: true}, ""},
		{"no failing run", Env{}, ""},
		{"green cleared", Env{TestSeen: true}, ""},
	}
	for _, c := range cases {
		if got := investigationHint(&c.env); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestShellToolArmsAndClearsInvestigationState(t *testing.T) {
	env, root := testEnv(t)
	env.Commands = &fakeCmds{}
	env.ShellEnv = os.Environ()
	os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(root, "x_test.go"),
		[]byte("package x\n\nimport \"testing\"\n\nfunc TestFail(t *testing.T) { t.Fatal(\"boom\") }\n"), 0o644)
	run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
	if !env.TestFailed || env.FailingTest != "x_test.go" {
		t.Fatalf("failing run must arm the state: failed=%v file=%q", env.TestFailed, env.FailingTest)
	}
	run(t, shellTool{}, env, map[string]any{"command": "echo hi"})
	if !env.TestFailed || env.FailingTest != "x_test.go" {
		t.Fatalf("a non-test command must not touch the state: failed=%v file=%q", env.TestFailed, env.FailingTest)
	}
	os.WriteFile(filepath.Join(root, "x_test.go"),
		[]byte("package x\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n"), 0o644)
	run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
	if env.TestFailed || env.FailingTest != "" {
		t.Fatalf("a green run must clear the state: failed=%v file=%q", env.TestFailed, env.FailingTest)
	}
}

func TestInvestigationRefusal(t *testing.T) {
	cases := []struct {
		name string
		env  Env
		want string
	}{
		{"unread failing test", Env{TestFailed: true, FailingTest: "calc_test.go"},
			"refused: tests are failing — read the failing test file (calc_test.go) with the read tool and locate the cause with the search tool before editing"},
		{"read but no search", Env{TestFailed: true, TestSeen: true},
			"refused: tests are failing — locate the cause with the search tool before editing"},
		{"complete", Env{TestFailed: true, TestSeen: true, Searched: true}, ""},
		{"no failing run", Env{}, ""},
	}
	for _, c := range cases {
		if got := investigationRefusal(&c.env); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestEditRefusesIncompleteInvestigation(t *testing.T) {
	env, root := testEnv(t)
	os.WriteFile(filepath.Join(root, "f.go"), []byte("package x\n\nvar V = 1\n"), 0o644)
	run(t, readTool{}, env, map[string]any{"path": "f.go"})
	env.TestFailed, env.FailingTest = true, "x_test.go"
	r := run(t, editTool{}, env, map[string]any{"path": "f.go", "old_string": "var V = 1", "new_string": "var V = 2"})
	if !r.IsError || !strings.Contains(r.Content, "refused") || !strings.Contains(r.Content, "read the failing test file (x_test.go)") {
		t.Fatalf("edit must be refused while the failing test is unread: %q", r.Content)
	}
	env.TestSeen = true
	r = run(t, editTool{}, env, map[string]any{"path": "f.go", "old_string": "var V = 1", "new_string": "var V = 2"})
	if !r.IsError || !strings.Contains(r.Content, "locate the cause with the search tool") {
		t.Fatalf("edit must be refused while the search is missing: %q", r.Content)
	}
	env.Searched = true
	r = run(t, editTool{}, env, map[string]any{"path": "f.go", "old_string": "var V = 1", "new_string": "var V = 2"})
	if r.IsError {
		t.Fatalf("edit must pass once the protocol is done: %q", r.Content)
	}
}

func runReg(t *testing.T, reg *Registry, env *Env, name string, args any) Result {
	t.Helper()
	b, _ := json.Marshal(args)
	return reg.Run(context.Background(), env, llm.ToolCall{Name: name, Input: b})
}

func TestRegistryInvestigationBanner(t *testing.T) {
	env, root := testEnv(t)
	env.Commands = &fakeCmds{}
	env.ShellEnv = os.Environ()
	reg := NewRegistry(shellTool{}, readTool{}, searchTool{})
	os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(root, "y.go"), []byte("package x\n\nfunc Y() {}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "x_test.go"),
		[]byte("package x\n\nimport \"testing\"\n\nfunc TestFail(t *testing.T) { t.Fatal(\"boom\") }\n"), 0o644)
	// 1. the failing run result carries the banner naming the file
	r := runReg(t, reg, env, "shell", map[string]any{"command": "go test ./..."})
	if !strings.Contains(r.Content, "[hint: tests failed: (1) read the failing test file (x_test.go) with the read tool") {
		t.Fatalf("failing run must carry the banner: %q", r.Content)
	}
	// 2. shell-outs (cat/sed) repeat it — no tool path escapes the protocol
	r = runReg(t, reg, env, "shell", map[string]any{"command": "cat y.go"})
	if !strings.Contains(r.Content, "[hint: tests failed: (1) read the failing test file (x_test.go)") {
		t.Fatalf("shell-out results must repeat the banner: %q", r.Content)
	}
	// 3. reading the test moves the banner to the search step
	r = runReg(t, reg, env, "read", map[string]any{"path": "x_test.go"})
	if !env.TestSeen || env.FailingTest != "" || !strings.Contains(r.Content, "[hint: locate the cause with the search tool before editing]") {
		t.Fatalf("test read must advance the banner: %q seen=%v file=%q", r.Content, env.TestSeen, env.FailingTest)
	}
	// 4. the search clears it
	r = runReg(t, reg, env, "search", map[string]any{"pattern": "func Y"})
	if r.IsError || !env.Searched || strings.Contains(r.Content, "[hint:") {
		t.Fatalf("search must clear the banner: %q", r.Content)
	}
	// 5. later reads stay silent
	r = runReg(t, reg, env, "read", map[string]any{"path": "y.go"})
	if strings.Contains(r.Content, "[hint:") {
		t.Fatalf("banner must stop once the steps are done: %q", r.Content)
	}
	// 6. a green run clears the failing state
	os.WriteFile(filepath.Join(root, "x_test.go"),
		[]byte("package x\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n"), 0o644)
	r = runReg(t, reg, env, "shell", map[string]any{"command": "go test ./..."})
	if r.IsError || env.TestFailed || strings.Contains(r.Content, "[hint:") {
		t.Fatalf("green run must clear the state: %q failed=%v", r.Content, env.TestFailed)
	}
}

// TestShellOverflowSpills: output past the 12K cap keeps head and tail for
// the model and saves the whole output to a readable overflow file.
func TestShellOverflowSpills(t *testing.T) {
	env, _ := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	env.SpillDir, env.SpillPrefix = t.TempDir(), "s-"
	r := run(t, shellTool{}, env, map[string]any{"command": "seq 1 20000"})
	if len(r.Content) > shellMaxOutput+600 || !strings.Contains(r.Content, "lines omitted") || !strings.HasSuffix(r.Content, "[exit 0]") {
		t.Fatalf("cut output: %d chars, tail %q", len(r.Content), r.Content[len(r.Content)-200:])
	}
	b, err := os.ReadFile(spilledPath(t, r.Content))
	if err != nil || !strings.HasPrefix(string(b), "1\n2\n") || !strings.HasSuffix(string(b), "19999\n20000\n") {
		t.Fatalf("spilled: %v %d bytes", err, len(b))
	}
	// Small output: no spill.
	r = run(t, shellTool{}, env, map[string]any{"command": "echo hi"})
	if strings.Contains(r.Content, "saved to") {
		t.Fatalf("small output spilled: %q", r.Content)
	}
}

// TestShellOwnBreakageDoesNotArmInvestigation: the failing-test protocol is
// for failures the run found, not for the run's own work in progress — once
// the run has changed files, a red test run must not arm the edit refusal
// (baseline evals: a self-inflicted build break locked edit out for 4 calls).
func TestShellOwnBreakageDoesNotArmInvestigation(t *testing.T) {
	env, root := testEnv(t)
	env.Commands = &fakeCmds{}
	env.ShellEnv = os.Environ()
	os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(root, "x_test.go"),
		[]byte("package x\n\nimport \"testing\"\n\nfunc TestFail(t *testing.T) { t.Fatal(\"boom\") }\n"), 0o644)
	env.Edited = true
	run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
	if env.TestFailed || env.FailingTest != "" || investigationRefusal(env) != "" {
		t.Fatalf("own breakage armed the protocol: failed=%v file=%q", env.TestFailed, env.FailingTest)
	}
	env.BeginRun()
	if env.Edited {
		t.Fatal("BeginRun must reset Edited")
	}
	run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
	if !env.TestFailed {
		t.Fatal("a failure found before any change must arm the protocol")
	}
}

// ---- the live lane's shell path (P3a) --------------------------------------

// liveJournal is the tools.Journal double for a live program: it records the
// phases and can run a probe at the pre-dispatch intent and after the outcome,
// so ordering is checked against disk, not just against call order.
type liveJournal struct {
	calls     []string
	ops       []string
	fail      string
	onIntent  func()
	onOutcome func()
	// intents is the sequences whose intent was written; an outcome for any
	// other sequence is the mismatch a real journal refuses on resume.
	intents    map[int]bool
	violations []string
}

func (j *liveJournal) err(step string) error {
	if j.fail == step {
		return errors.New("injected journal failure")
	}
	return nil
}

func (j *liveJournal) Begin(JournalBatch) error {
	j.calls = append(j.calls, "batch-begin")
	return j.err("begin")
}
func (j *liveJournal) Intent(JournalTarget) error {
	j.calls = append(j.calls, "target-intent")
	return j.err("intent")
}
func (j *liveJournal) Landed(JournalTarget) error {
	j.calls = append(j.calls, "target-landed")
	return j.err("landed")
}
func (j *liveJournal) Abort(string) error {
	j.calls = append(j.calls, "abort")
	return nil
}
func (j *liveJournal) BeginLive() error {
	j.calls = append(j.calls, "live-begin")
	return j.err("live-begin")
}
func (j *liveJournal) EffectIntent(e JournalEffect) error {
	j.ops = append(j.ops, e.Op)
	j.calls = append(j.calls, fmt.Sprintf("intent:%d", e.Seq))
	if err := j.err("intent"); err != nil {
		return err
	}
	if j.intents == nil {
		j.intents = map[int]bool{}
	}
	j.intents[e.Seq] = true
	if j.onIntent != nil {
		j.onIntent()
	}
	return nil
}
func (j *liveJournal) EffectOutcome(e JournalEffect, outcome, cause string) error {
	j.ops = append(j.ops, e.Op)
	j.calls = append(j.calls, fmt.Sprintf("outcome:%d:%s:%s", e.Seq, outcome, cause))
	if !j.intents[e.Seq] {
		// The real journal refuses a session whose outcome names no intent;
		// record it so a test can assert the fake's own contract held.
		j.violations = append(j.violations, fmt.Sprintf("outcome for effect %d has no intent", e.Seq))
	}
	if err := j.err("outcome"); err != nil {
		return err
	}
	if j.onOutcome != nil {
		j.onOutcome()
	}
	return nil
}

// The display records the runner's pre-truncation capture, its effective
// timeout and its per-op elapsed around the whole invocation — the host facts
// the model-facing 12 000-byte window hides.
func TestLiveShellDisplayKeepsThePreTruncationCapture(t *testing.T) {
	env, _ := liveEnv(t)
	env.CaptureCodemodeDisplay = true
	r := liveRun(t, env, `await tools.shell({command: "seq 1 5000"}); return "ok";`)
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := r.CodemodeDisplay
	if d == nil || len(d.Ops) != 1 {
		t.Fatalf("display = %+v, want one shell block", d)
	}
	op := d.Ops[0]
	if len(op.Output) <= shellMaxOutput {
		t.Fatalf("captured display output = %d bytes, want the pre-truncation capture above %d", len(op.Output), shellMaxOutput)
	}
	if !strings.Contains(op.Output, "5000") {
		t.Fatal("the captured display output lost its tail")
	}
	if op.Timeout != 30*time.Second {
		t.Fatalf("timeout = %v, want the effective 30s default", op.Timeout)
	}
	if op.Elapsed <= 0 {
		t.Fatalf("elapsed = %v, want the per-op duration", op.Elapsed)
	}
}

func liveEnv(t *testing.T) (*Env, string) {
	t.Helper()
	env, root := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	env.Journal = &liveJournal{}
	env.Effect = EffectIdentity{Session: "session-header", Entry: "use-1", Ordinal: 2}
	return env, root
}

func liveRun(t *testing.T, env *Env, program string, extra ...map[string]any) Result {
	t.Helper()
	return liveRunCtx(t, context.Background(), env, program, extra...)
}

func liveRunCtx(t *testing.T, ctx context.Context, env *Env, program string, extra ...map[string]any) Result {
	t.Helper()
	in := runArgs(map[string]any{"program": program, "lane": "live"}, extra...)
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return NewRegistry(codemodeTool{}).Run(ctx, env, llm.ToolCall{Name: "codemode", Input: b})
}

type liveResult struct {
	Version int             `json:"version"`
	Value   json.RawMessage `json:"value"`
	Status  string          `json:"status"`
	Class   string          `json:"class"`
	Message string          `json:"message"`
	Effects []effectRow     `json:"effects"`
}

func decodeLive(t *testing.T, r Result) liveResult {
	t.Helper()
	var out liveResult
	if err := json.Unmarshal([]byte(r.Content), &out); err != nil {
		t.Fatalf("result is not the documented JSON: %v (%s)", err, r.Content)
	}
	return out
}

// A live shell call runs through the same policy path as the direct tool: an
// allowlisted command runs, the program receives its output, and the result
// carries one completed row with the identity Registry.Run bound.
func TestLiveShellRunsThroughTheOrdinaryTool(t *testing.T) {
	env, _ := liveEnv(t)
	j := env.Journal.(*liveJournal)
	r := liveRun(t, env, `const r = await tools.shell({command:"printf 'live-one\\n'"}); return r.output;`)
	if r.IsError {
		t.Fatalf("live shell: %s", r.Content)
	}
	out := decodeLive(t, r)
	if len(out.Effects) != 1 {
		t.Fatalf("effects = %+v, want one row", out.Effects)
	}
	e := out.Effects[0]
	if e.Op != "shell" || e.Outcome != effectCompleted || e.Seq != 1 || e.Cause != "" {
		t.Fatalf("row = %+v", e)
	}
	if e.Session != "session-header" || e.Entry != "use-1" || e.Ordinal != 2 {
		t.Fatalf("row identity = %+v", e)
	}
	if !strings.Contains(string(out.Value), "live-one") {
		t.Fatalf("the program did not receive the output: %s", out.Value)
	}
	if got, want := strings.Join(j.calls, ","), "live-begin,intent:1,outcome:1:completed:"; got != want {
		t.Fatalf("journal phases = %s, want %s", got, want)
	}
	if len(env.Executed) != 1 || !strings.Contains(env.Executed[0], "live-one") {
		t.Fatalf("executed evidence = %#v", env.Executed)
	}
}

// A call that never reached policy is not_started: the guest gets the
// ordinary argument error, the row says the command was not dispatched, and no
// journal begin exists for an effect that never existed.
func TestLiveShellInvalidArgsIsNotStarted(t *testing.T) {
	env, _ := liveEnv(t)
	j := env.Journal.(*liveJournal)
	r := liveRun(t, env, `let c=""; try { await tools.shell({command:""}); } catch(e) { c=e.class; } return c;`)
	if r.IsError {
		t.Fatalf("the program caught the argument error: %s", r.Content)
	}
	out := decodeLive(t, r)
	if string(out.Value) != `"invalid_args"` {
		t.Fatalf("guest class = %s", out.Value)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectNotStarted {
		t.Fatalf("row = %+v, want not_started", out.Effects)
	}
	if len(j.calls) != 0 {
		t.Fatalf("a non-dispatched call must not journal: %v", j.calls)
	}
}

// The rules' refusal is the direct tool's refusal: class preserved, nothing
// dispatched, and no journal begin (there was no effect to record).
func TestLiveShellRefusedByTheRules(t *testing.T) {
	env, root := liveEnv(t)
	env.Commands = &fakeCmds{need: []string{"echo"}}
	j := env.Journal.(*liveJournal)
	r := liveRun(t, env, `let c=""; try { await tools.shell({command:"echo nope > nope.txt"}); } catch(e) { c=e.class; } return c;`)
	if r.IsError {
		t.Fatalf("a caught refusal must not fail the program: %s", r.Content)
	}
	out := decodeLive(t, r)
	if string(out.Value) != `"refused"` {
		t.Fatalf("guest class = %s, want refused", out.Value)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectRefused {
		t.Fatalf("row = %+v, want refused", out.Effects)
	}
	if len(j.calls) != 0 {
		t.Fatalf("a refused command must not be journaled as an effect: %v", j.calls)
	}
	if _, err := os.Stat(filepath.Join(root, "nope.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused command ran: %v", err)
	}
	if len(env.Executed) != 0 {
		t.Fatalf("a refusal must not become executed evidence: %#v", env.Executed)
	}
}

// The ordinary question ladder still applies: one shell question, allow-once,
// and the command runs.
func TestLiveShellAsksOneOrdinaryQuestion(t *testing.T) {
	env, root := liveEnv(t)
	env.Commands = &fakeCmds{need: []string{"echo"}}
	var asked []Question
	env.Ask = func(_ context.Context, q Question) Answer { asked = append(asked, q); return AllowOnce }
	r := liveRun(t, env, `const r = await tools.shell({command:"echo allowed > allowed.txt"}); return r.exit_code;`)
	if r.IsError {
		t.Fatalf("live shell: %s", r.Content)
	}
	if len(asked) != 1 || asked[0].Kind != "shell" || !strings.Contains(asked[0].Detail, "echo allowed") {
		t.Fatalf("questions = %+v", asked)
	}
	if b, err := os.ReadFile(filepath.Join(root, "allowed.txt")); err != nil || string(b) != "allowed\n" {
		t.Fatalf("allowed.txt = %q / %v", b, err)
	}
}

// A real interactive approval suspends the active budget (the first of the
// plan's two waits): a human decision that takes longer than the program's
// whole budget must not time the program out.
func TestLiveApprovalPausesTheActiveClock(t *testing.T) {
	env, root := liveEnv(t)
	env.Commands = &fakeCmds{need: []string{"echo"}}
	env.Ask = func(context.Context, Question) Answer {
		time.Sleep(1200 * time.Millisecond) // longer than the 1 s minimum budget
		return AllowOnce
	}
	r := liveRun(t, env, `const r = await tools.shell({command:"echo approved > approved.txt"}); return r.exit_code;`, map[string]any{"timeout_ms": 1000})
	if r.IsError {
		t.Fatalf("the answered approval still tripped the budget: %s", r.Content)
	}
	out := decodeLive(t, r)
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectCompleted {
		t.Fatalf("row = %+v", out.Effects)
	}
	if b, err := os.ReadFile(filepath.Join(root, "approved.txt")); err != nil || string(b) != "approved\n" {
		t.Fatalf("approved.txt = %q / %v", b, err)
	}
}

// learningCmds is a checker that honours Allow(name), so a session answer's
// effect is observable: the second live program must not ask again.
type learningCmds struct {
	need   []string
	allows map[string]bool
}

func (c *learningCmds) Check(string) ([]string, []string, []string, error) {
	if c.allows["echo"] {
		return nil, nil, nil, nil
	}
	return c.need, nil, nil, nil
}
func (c *learningCmds) Allow(n string) {
	if c.allows == nil {
		c.allows = map[string]bool{}
	}
	c.allows[n] = true
}

// The session answer is the ordinary one: allow-for-this-session teaches the
// checker, so a second live program's same command is not asked again.
func TestLiveShellSessionAnswerIsHonoured(t *testing.T) {
	env, _ := liveEnv(t)
	cmds := &learningCmds{need: []string{"echo"}}
	env.Commands = cmds
	asked := 0
	env.Ask = func(context.Context, Question) Answer { asked++; return AllowSession }
	for i := 0; i < 2; i++ {
		if r := liveRun(t, env, `await tools.shell({command:"echo session"}); return 1;`); r.IsError {
			t.Fatalf("run %d: %s", i, r.Content)
		}
	}
	if asked != 1 {
		t.Fatalf("questions = %d, want one session answer for both programs", asked)
	}
	if !cmds.allows["echo"] {
		t.Fatalf("the session answer did not reach the checker: %+v", cmds.allows)
	}
}

// Calls execute serially in program order: three appends land in that order,
// and the rows' sequences increase by one.
func TestLiveShellCallsAreSerial(t *testing.T) {
	env, root := liveEnv(t)
	r := liveRun(t, env, `await tools.shell({command:"printf '1\\n' >> order.txt"});`+
		` await tools.shell({command:"printf '2\\n' >> order.txt"});`+
		` await tools.shell({command:"printf '3\\n' >> order.txt"}); return "done";`)
	if r.IsError {
		t.Fatalf("live shell: %s", r.Content)
	}
	out := decodeLive(t, r)
	if len(out.Effects) != 3 {
		t.Fatalf("rows = %+v", out.Effects)
	}
	for i, e := range out.Effects {
		if e.Seq != i+1 || e.Outcome != effectCompleted {
			t.Fatalf("row %d = %+v", i, e)
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "order.txt")); err != nil || string(b) != "1\n2\n3\n" {
		t.Fatalf("order.txt = %q / %v", b, err)
	}
}

// A denial of a LATER call never un-runs an earlier one: the first command
// stays completed and its effect stays on disk.
func TestLiveShellLaterDenialKeepsTheEarlierEffect(t *testing.T) {
	env, root := liveEnv(t)
	j, _ := env.Journal.(*liveJournal)
	env.Commands = &fakeCmds{need: []string{"echo"}}
	n := 0
	env.Ask = func(context.Context, Question) Answer {
		n++
		if n == 1 {
			return AllowOnce
		}
		return Deny
	}
	r := liveRun(t, env, `const a = await tools.shell({command:"echo one > one.txt"});`+
		` let c=""; try { await tools.shell({command:"echo two > two.txt"}); } catch(e) { c=e.class; }`+
		` return {code:a.exit_code, cls:c};`)
	if r.IsError {
		t.Fatalf("live shell: %s", r.Content)
	}
	out := decodeLive(t, r)
	if len(out.Effects) != 2 || out.Effects[0].Outcome != effectCompleted || out.Effects[1].Outcome != effectRefused {
		t.Fatalf("rows = %+v", out.Effects)
	}
	if b, err := os.ReadFile(filepath.Join(root, "one.txt")); err != nil || string(b) != "one\n" {
		t.Fatalf("the earlier effect was undone: %q / %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(root, "two.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the denied command ran: %v", err)
	}
	// The denial is settled but its intent was never written (the policy
	// question refuses it before the before-hook), so no outcome may be
	// journaled for it: a real journal would refuse the session on resume.
	if len(j.violations) != 0 {
		t.Fatalf("the journal received an outcome with no intent: %v", j.violations)
	}
	for _, c := range j.calls {
		if strings.HasPrefix(c, "outcome:2:") {
			t.Fatalf("the denied command wrote a journal outcome: %v", j.calls)
		}
	}
}

// A command killed on its deadline may have run: the row is outcome_unknown
// with cause timeout, never "did not run", and the guest sees the cause class.
func TestLiveShellTimeoutIsACauseNotEvidence(t *testing.T) {
	env, _ := liveEnv(t)
	r := liveRun(t, env, `let c="", m=""; try { await tools.shell({command:"sleep 2", timeout:1}); } catch(e) { c=e.class; m=e.message; } return {cls:c, msg:m};`)
	if r.IsError {
		t.Fatalf("the program caught the timeout: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"cls":"timeout"`) || !strings.Contains(string(out.Value), "outcome is unknown") {
		t.Fatalf("guest value = %s", out.Value)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectUnknown || out.Effects[0].Cause != "timeout" {
		t.Fatalf("row = %+v, want outcome_unknown + cause timeout", out.Effects)
	}
	// It started, so it is still evidence that the session ran the command —
	// an unknown outcome is not a claim that it never executed.
	if len(env.Executed) != 1 || !strings.Contains(env.Executed[0], "sleep 2") {
		t.Fatalf("executed evidence = %#v", env.Executed)
	}
}

// The program's own deadline is the same fact: the engine reports timeout and
// the effect row still says outcome_unknown, because the command had started.
func TestLiveShellProgramDeadlineLeavesOutcomeUnknown(t *testing.T) {
	env, root := liveEnv(t)
	r := liveRun(t, env, `await tools.shell({command:"echo early > early.txt"}); await tools.shell({command:"sleep 5"}); return 1;`,
		map[string]any{"timeout_ms": 1000})
	if !r.IsError {
		t.Fatalf("a program deadline must fail the call: %s", r.Content)
	}
	out := decodeLive(t, r)
	if out.Class != "timeout" {
		t.Fatalf("class = %q, want timeout", out.Class)
	}
	if len(out.Effects) != 2 || out.Effects[0].Outcome != effectCompleted ||
		out.Effects[1].Outcome != effectUnknown || out.Effects[1].Cause != "timeout" {
		t.Fatalf("rows = %+v", out.Effects)
	}
	if b, err := os.ReadFile(filepath.Join(root, "early.txt")); err != nil || string(b) != "early\n" {
		t.Fatalf("the deadline un-ran the earlier command: %q / %v", b, err)
	}
}

// A parent cancellation is its own cause: the command may have run, so the
// row is outcome_unknown with cause cancelled, and earlier effects stand.
func TestLiveShellCancellationLeavesOutcomeUnknown(t *testing.T) {
	env, _ := liveEnv(t)
	// Warm the process-wide reactor: the first execution pays the compile, and
	// a cancellation during that would be a different fact (nothing started).
	if r := (codemodeTool{}).Run(context.Background(), env, json.RawMessage(`{"program":"return 1"}`)); r.IsError {
		t.Fatalf("warm-up: %s", r.Content)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(400 * time.Millisecond)
		cancel()
	}()
	in, _ := json.Marshal(map[string]any{
		"program": `await tools.shell({command:"echo early > early.txt"}); await tools.shell({command:"sleep 5"}); return 1;`,
		"lane":    "live",
	})
	r := NewRegistry(codemodeTool{}).Run(ctx, env, llm.ToolCall{Name: "codemode", Input: in})
	if !r.IsError {
		t.Fatalf("a cancelled program must fail the call: %s", r.Content)
	}
	out := decodeLive(t, r)
	if out.Class != "cancelled" {
		t.Fatalf("class = %q, want cancelled (%s)", out.Class, r.Content)
	}
	if len(out.Effects) != 2 || out.Effects[0].Outcome != effectCompleted ||
		out.Effects[1].Outcome != effectUnknown || out.Effects[1].Cause != "cancelled" {
		t.Fatalf("rows = %+v", out.Effects)
	}
	if b, err := os.ReadFile(filepath.Join(env.Root, "early.txt")); err != nil || string(b) != "early\n" {
		t.Fatalf("cancellation un-ran the earlier command: %q / %v", b, err)
	}
}

// Shell belongs to the live lane: a stage program refuses it before execution
// and nothing runs.
func TestStageLaneRefusesShell(t *testing.T) {
	env, root := liveEnv(t)
	r := stageRunLane(t, env, "stage", `await tools.shell({command:"echo x > x.txt"}); return 1;`)
	if !r.IsError {
		t.Fatalf("stage lane ran a shell command: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "refused" || !strings.Contains(out.Message, "live lane") {
		t.Fatalf("result = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused shell command ran: %v", err)
	}
}

// File staging is the stage lane's alone: both staging methods refuse in live
// before anything is opened or staged, and the latch makes the program's
// success unable to commit anything.
func TestLiveLaneRefusesStagingBeforeAnythingIsStaged(t *testing.T) {
	env, root := liveEnv(t)
	r := liveRun(t, env, `let a="", b="", w="", ma="", mb="";`+
		` try { await tools.stageWrite({path:"live.txt", content:"x"}); } catch(e) { a=e.class; ma=e.message; }`+
		` try { await tools.stageEdit({path:"live.txt", old_string:"x", new_string:"y"}); } catch(e) { b=e.class; mb=e.message; }`+
		` try { await tools.write({path:"live.txt", content:"x"}); } catch(e) { w=e.class; }`+
		` return {a:a, b:b, w:w, ma:ma, mb:mb};`)
	if r.IsError {
		t.Fatalf("both staging attempts were caught, so the program itself succeeded: %s", r.Content)
	}
	out := decodeLive(t, r)
	v := string(out.Value)
	if !strings.Contains(v, `"a":"refused"`) || !strings.Contains(v, `"b":"refused"`) ||
		!strings.Contains(v, "stage lane") {
		t.Fatalf("guest value = %s", v)
	}
	// tools.write/tools.edit are not guest methods in this build at all: the
	// frozen proxy refuses the name before any host call, so the live lane
	// never even sees it.
	if !strings.Contains(v, `"w":"invalid_args"`) {
		t.Fatalf("tools.write must be refused by the proxy: %s", v)
	}
	if len(out.Effects) != 0 {
		t.Fatalf("staging attempts are not live shell effects: %+v", out.Effects)
	}
	if _, err := os.Stat(filepath.Join(root, "live.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused stage left a file: %v", err)
	}
}

// fakeMCP is the live lane's proxy in these tests: it reports the same host
// fact the real proxy reports and can hold (or consume) the active clock the
// way a cold start handshake does. runs counts proxy invocations — the lane
// must make exactly one per guest call — and pauses counts suspensions.
type fakeMCP struct {
	mu        sync.Mutex
	runs      int
	pauses    int
	inputs    []string
	handshake func(ctx context.Context)
	fact      MCPFact
	content   string
	isError   bool
}

func (f *fakeMCP) Run(ctx context.Context, _ *Env, input json.RawMessage) Result {
	f.mu.Lock()
	f.runs++
	f.inputs = append(f.inputs, string(input))
	f.mu.Unlock()
	if f.handshake != nil {
		f.handshake(ctx)
	}
	f.mu.Lock()
	fact := f.fact
	f.mu.Unlock()
	if fact.Outcome != EffectNotStarted && fact.Outcome != EffectRefused {
		if err := MCPBeforeDispatch(ctx); err != nil {
			ReportMCPFact(ctx, MCPFact{Outcome: EffectRefused})
			return Result{Content: "refused: " + err.Error(), IsError: true}
		}
	}
	ReportMCPFact(ctx, fact)
	return Result{Content: f.content, IsError: f.isError}
}

func (f *fakeMCP) counts() (runs, pauses int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs, f.pauses
}

func (f *fakeMCP) pause() {
	f.mu.Lock()
	f.pauses++
	f.mu.Unlock()
}

// mcpCall is one guest MCP call that catches and returns its typed failure.
func mcpCall(args string) string {
	return `let c="", m="", v=null; try { v = await tools.mcp.call(` + args + `); } catch(e) { c=e.class; m=e.message; } return {cls:c, msg:m, value:v};`
}

// The stage lane has no remote effects: tools.mcp.call refuses before the
// proxy is touched and no effect row or journal record is invented.
func TestStageLaneRefusesMCPCall(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCP{fact: MCPFact{Outcome: EffectCompleted}, content: "ran"}
	env.MCP = proxy
	j := env.Journal.(*liveJournal)
	r := stageRunLane(t, env, "stage", `let c=""; try { await tools.mcp.call({server:"s", tool:"t"}); } catch(e) { c=e.class; } return c;`)
	if r.IsError {
		t.Fatalf("the program caught the refusal: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if string(out.Value) != `"refused"` {
		t.Fatalf("guest class = %s", out.Value)
	}
	if runs, _ := proxy.counts(); runs != 0 {
		t.Fatalf("the stage lane reached the proxy %d times", runs)
	}
	if len(j.calls) != 0 {
		t.Fatalf("a refused stage-lane call journaled: %v", j.calls)
	}
}

// With no server configured the live lane refuses before any effect exists:
// there is no proxy to delegate to and nothing is journaled.
func TestLiveMCPCallWithoutAServerRefuses(t *testing.T) {
	env, _ := liveEnv(t)
	j := env.Journal.(*liveJournal)
	r := liveRun(t, env, mcpCall(`{server:"s", tool:"t"}`))
	if r.IsError {
		t.Fatalf("the program caught the refusal: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"cls":"refused"`) || !strings.Contains(string(out.Value), "no MCP servers are configured") {
		t.Fatalf("guest value = %s", out.Value)
	}
	if len(out.Effects) != 0 || len(j.calls) != 0 {
		t.Fatalf("an unconfigured MCP call produced effects %+v / journal %v", out.Effects, j.calls)
	}
}

// A warm call inside a program is one proxy invocation: the proxy's action=call
// input is the direct one, the value reaches the program, the effect row is
// completed, and the journal records an mcp intent/outcome pair.
func TestLiveMCPWarmCallReturnsTheValue(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCP{fact: MCPFact{Outcome: EffectCompleted}, content: "read_doc(map[lib:go])"}
	env.MCP = proxy
	j := env.Journal.(*liveJournal)
	r := liveRun(t, env, `const r = await tools.mcp.call({server:"docs", tool:"read_doc", args:{lib:"go"}}); return {c:r.content, e:r.is_error};`)
	if r.IsError {
		t.Fatalf("live mcp: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"c":"read_doc(map[lib:go])"`) || !strings.Contains(string(out.Value), `"e":false`) {
		t.Fatalf("the program did not receive the proxy's value: %s", out.Value)
	}
	if len(out.Effects) != 1 {
		t.Fatalf("effects = %+v, want one row", out.Effects)
	}
	e := out.Effects[0]
	if e.Op != "mcp" || e.Outcome != effectCompleted || e.Seq != 1 || e.Cause != "" {
		t.Fatalf("row = %+v", e)
	}
	if e.Session != "session-header" || e.Entry != "use-1" || e.Ordinal != 2 {
		t.Fatalf("row identity = %+v", e)
	}
	if runs, pauses := proxy.counts(); runs != 1 || pauses != 0 {
		t.Fatalf("runs/pauses = %d/%d, want 1/0 (a warm call never pauses)", runs, pauses)
	}
	if len(proxy.inputs) != 1 || !strings.Contains(proxy.inputs[0], `"action":"call"`) ||
		!strings.Contains(proxy.inputs[0], `"server":"docs"`) || !strings.Contains(proxy.inputs[0], `"tool":"read_doc"`) ||
		!strings.Contains(proxy.inputs[0], `"args":{"lib":"go"}`) {
		t.Fatalf("proxy input = %v", proxy.inputs)
	}
	if got, want := strings.Join(j.calls, ","), "live-begin,intent:1,outcome:1:completed:"; got != want {
		t.Fatalf("journal phases = %s, want %s", got, want)
	}
	if got, want := strings.Join(j.ops, ","), "mcp,mcp"; got != want {
		t.Fatalf("journal ops = %s, want %s", got, want)
	}
}

// A cold start handshake suspends the program's active budget: the handshake
// outlasts the whole budget and the program still succeeds, because the clock
// is stopped for exactly that window and resumed after it.
func TestLiveMCPColdStartPausesTheActiveClock(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCP{fact: MCPFact{Outcome: EffectCompleted}, content: "cold value"}
	proxy.handshake = func(ctx context.Context) {
		resume := PauseActiveClock(ctx)
		proxy.pause()
		time.Sleep(1200 * time.Millisecond) // longer than the 1 s minimum budget
		resume()
	}
	env.MCP = proxy
	r := liveRun(t, env, `const r = await tools.mcp.call({server:"docs", tool:"read_doc"}); return r.content;`, map[string]any{"timeout_ms": 1000})
	if r.IsError {
		t.Fatalf("the paused handshake still tripped the budget: %s", r.Content)
	}
	out := decodeLive(t, r)
	if string(out.Value) != `"cold value"` {
		t.Fatalf("value = %s", out.Value)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectCompleted {
		t.Fatalf("row = %+v", out.Effects)
	}
	if runs, pauses := proxy.counts(); runs != 1 || pauses != 1 {
		t.Fatalf("runs/pauses = %d/%d, want 1/1", runs, pauses)
	}
}

// The control: the same wait WITHOUT a pause is the program's own timeout, and
// the effect never started.
func TestLiveMCPColdStartWithoutAPauseTimesOut(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCP{fact: MCPFact{Outcome: EffectCompleted}, content: "late"}
	proxy.handshake = func(context.Context) {
		time.Sleep(1200 * time.Millisecond)
	}
	env.MCP = proxy
	r := liveRun(t, env, `await tools.mcp.call({server:"docs", tool:"read_doc"}); return 1;`, map[string]any{"timeout_ms": 1000})
	if !r.IsError {
		t.Fatalf("an unpaused wait must trip the budget: %s", r.Content)
	}
	out := decodeLive(t, r)
	if out.Class != "timeout" {
		t.Fatalf("class = %q, want timeout (%s)", out.Class, r.Content)
	}
	// The proxy did return a completed fact from the past-deadline call, but
	// the run aborted: the guest never received it. The row is what the host
	// observed, so it stays completed — a fact the model must not re-run.
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectCompleted {
		t.Fatalf("row = %+v", out.Effects)
	}
}

// A parent cancellation during the cold start handshake is `cancelled`, the
// invocation never started, and nothing is retried: the proxy is invoked once.
func TestLiveMCPColdStartCancelledByTheParent(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCP{fact: MCPFact{Outcome: EffectNotStarted}, content: "handshake abandoned"}
	started := make(chan struct{})
	proxy.handshake = func(ctx context.Context) {
		resume := PauseActiveClock(ctx)
		proxy.pause()
		defer resume()
		close(started)
		<-ctx.Done()
	}
	env.MCP = proxy
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	r := liveRunCtx(t, ctx, env, `await tools.mcp.call({server:"docs", tool:"read_doc"}); return 1;`)
	if !r.IsError {
		t.Fatalf("a cancelled program must fail: %s", r.Content)
	}
	out := decodeLive(t, r)
	if out.Class != "cancelled" {
		t.Fatalf("class = %q, want cancelled (%s)", out.Class, r.Content)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectNotStarted || out.Effects[0].Cause != "cancelled" {
		t.Fatalf("row = %+v, want not_started + cause cancelled", out.Effects)
	}
	if runs, pauses := proxy.counts(); runs != 1 || pauses != 1 {
		t.Fatalf("runs/pauses = %d/%d, want 1/1 (no retry)", runs, pauses)
	}
}

// A nested call that outlasts the active budget trips the program's timeout,
// and the effect row is outcome_unknown with cause timeout: the invocation may
// have reached the server.
func TestLiveMCPCallOverrunsTheActiveBudget(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCP{}
	proxy.handshake = func(ctx context.Context) {
		<-ctx.Done() // no pause: this call runs on the active clock
		proxy.mu.Lock()
		proxy.fact = MCPFact{Outcome: EffectUnknown, Cause: "cancelled"}
		proxy.mu.Unlock()
	}
	env.MCP = proxy
	r := liveRun(t, env, `await tools.mcp.call({server:"docs", tool:"slow"}); return 1;`, map[string]any{"timeout_ms": 1000})
	if !r.IsError {
		t.Fatalf("the overrun must fail the program: %s", r.Content)
	}
	out := decodeLive(t, r)
	if out.Class != "timeout" {
		t.Fatalf("class = %q, want timeout (%s)", out.Class, r.Content)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectUnknown || out.Effects[0].Cause != "timeout" {
		t.Fatalf("row = %+v, want outcome_unknown + cause timeout", out.Effects)
	}
	if runs, _ := proxy.counts(); runs != 1 {
		t.Fatalf("runs = %d, want 1 (no replay)", runs)
	}
}

// A lost result is outcome_unknown, not a completed call and not a refusal:
// the program sees the class, the row names the transport as the cause, and
// the program's own later call is a second invocation — never a replay.
func TestLiveMCPLostResultIsOutcomeUnknown(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCP{fact: MCPFact{Outcome: EffectUnknown, Cause: "transport"},
		content: "MCP transport is dead: the call may have executed", isError: true}
	env.MCP = proxy
	r := liveRun(t, env, `let c1="", m1="", c2="";`+
		` try { await tools.mcp.call({server:"docs", tool:"create_issue"}); } catch(e) { c1=e.class; m1=e.message; }`+
		` try { await tools.mcp.call({server:"docs", tool:"create_issue"}); } catch(e) { c2=e.class; }`+
		` return {first:c1, msg:m1, second:c2};`)
	if r.IsError {
		t.Fatalf("the program caught both failures: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"first":"outcome_unknown"`) ||
		!strings.Contains(string(out.Value), "may have run") ||
		!strings.Contains(string(out.Value), `"second":"outcome_unknown"`) {
		t.Fatalf("guest value = %s", out.Value)
	}
	if len(out.Effects) != 2 {
		t.Fatalf("rows = %+v, want two", out.Effects)
	}
	for i, e := range out.Effects {
		if e.Outcome != effectUnknown || e.Cause != "transport" || e.Seq != i+1 {
			t.Fatalf("row %d = %+v, want outcome_unknown + cause transport", i, e)
		}
	}
	if runs, _ := proxy.counts(); runs != 2 {
		t.Fatalf("proxy runs = %d, want exactly one per guest call (2)", runs)
	}
}

// The intent is on disk before the command starts and the outcome after it
// settles: the probe checks the effect file, not just call order.
func TestLiveEffectJournalOrdersIntentBeforeOutcome(t *testing.T) {
	env, root := liveEnv(t)
	j := env.Journal.(*liveJournal)
	probe := filepath.Join(root, "probe.txt")
	j.onIntent = func() {
		if _, err := os.Stat(probe); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the command ran before its journal intent: %v", err)
		}
	}
	j.onOutcome = func() {
		if b, err := os.ReadFile(probe); err != nil || string(b) != "journaled\n" {
			t.Errorf("the outcome was recorded before the effect landed: %q / %v", b, err)
		}
	}
	r := liveRun(t, env, `await tools.shell({command:"echo journaled > probe.txt"}); return 1;`)
	if r.IsError {
		t.Fatalf("live shell: %s", r.Content)
	}
	if got, want := strings.Join(j.calls, ","), "live-begin,intent:1,outcome:1:completed:"; got != want {
		t.Fatalf("journal phases = %s, want %s", got, want)
	}
}

// A failed first effect intent aborts the journal; the lane latches that state
// so a guest catching the refusal and trying another effect is refused cleanly
// without calling BeginLive a second time (which the real journal rejects with
// "begin already recorded", obscuring the original journal failure).
func TestLiveIntentFailureLatchesBrokenJournal(t *testing.T) {
	env, root := liveEnv(t)
	j := env.Journal.(*liveJournal)
	j.fail = "intent"
	r := liveRun(t, env, `const out=[]; for (let i=0;i<2;i++){`+
		` try { await tools.shell({command:"printf x > p.txt"}); }`+
		` catch(e){ out.push({cls:e.class, msg:e.message}); } } return out;`)
	if r.IsError {
		t.Fatalf("guest caught both refusals, program failed: %s", r.Content)
	}
	out := decodeLive(t, r)
	if len(out.Effects) != 2 || out.Effects[0].Outcome != effectRefused || out.Effects[1].Outcome != effectRefused {
		t.Fatalf("rows = %+v, want two refused rows", out.Effects)
	}
	if got := strings.Join(j.calls, ","); got != "live-begin,intent:1,abort" {
		t.Fatalf("journal phases = %s, want live-begin,intent:1,abort", got)
	}
	if strings.Contains(string(out.Value), "begin already recorded") {
		t.Fatalf("second effect reached BeginLive after the abort: %s", out.Value)
	}
	if !strings.Contains(string(out.Value), "no longer usable") {
		t.Fatalf("second refusal did not explain the broken journal: %s", out.Value)
	}
	if _, err := os.Stat(filepath.Join(root, "p.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused command ran: %v", err)
	}
}

// A live command is never run without a journal it can be recovered from.
func TestLiveShellRefusesWithoutAJournal(t *testing.T) {
	env, root := liveEnv(t)
	env.Journal = nil
	r := liveRun(t, env, `await tools.shell({command:"echo x > x.txt"}); return 1;`)
	if !r.IsError {
		t.Fatalf("a live command ran unjournaled: %s", r.Content)
	}
	out := decodeLive(t, r)
	if out.Class != "refused" || !strings.Contains(out.Message, "crash journal could not be opened") {
		t.Fatalf("result = %+v", out)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectRefused || out.Effects[0].Cause != "journal" {
		t.Fatalf("row = %+v", out.Effects)
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the command ran without a journal: %v", err)
	}
}

// A caught guest error never hides the host's outcome: the successful shell
// row stays completed in the failed envelope.
func TestLiveCaughtGuestErrorKeepsTheCompletedRow(t *testing.T) {
	env, root := liveEnv(t)
	r := liveRun(t, env, `await tools.shell({command:"echo ok > ok.txt"}); throw new Error("boom");`)
	if !r.IsError {
		t.Fatalf("a throw must fail the program: %s", r.Content)
	}
	out := decodeLive(t, r)
	if out.Class != "script" {
		t.Fatalf("class = %q, want script", out.Class)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectCompleted {
		t.Fatalf("row = %+v, want the completed effect", out.Effects)
	}
	if b, err := os.ReadFile(filepath.Join(root, "ok.txt")); err != nil || string(b) != "ok\n" {
		t.Fatalf("the earlier effect was undone: %q / %v", b, err)
	}
}

// The identity is bound per outer call: two calls get their own entry and
// ordinal, and the inner sequence restarts at 1 for each.
func TestLiveEffectIdentityIsBoundPerCall(t *testing.T) {
	env, _ := liveEnv(t)
	env.Effect = EffectIdentity{Session: "s", Entry: "use-a", Ordinal: 0}
	rawA := liveRun(t, env, `await tools.shell({command:"printf a"}); return 1;`)
	a := decodeLive(t, rawA)
	if !strings.Contains(rawA.Content, `"ordinal":0`) {
		t.Fatalf("ordinal 0 must be carried, not omitted: %s", rawA.Content)
	}
	env.Effect = EffectIdentity{Session: "s", Entry: "use-b", Ordinal: 5}
	b := decodeLive(t, liveRun(t, env, `await tools.shell({command:"printf b"}); return 1;`))
	if len(a.Effects) != 1 || a.Effects[0].Entry != "use-a" || a.Effects[0].Ordinal != 0 || a.Effects[0].Seq != 1 {
		t.Fatalf("first call row = %+v", a.Effects)
	}
	if len(b.Effects) != 1 || b.Effects[0].Entry != "use-b" || b.Effects[0].Ordinal != 5 || b.Effects[0].Seq != 1 {
		t.Fatalf("second call row = %+v", b.Effects)
	}
}

// Without a host-bound identity a live effect is refused, never run
// unrecorded: a direct tool invocation has no journal-anchored occurrence.
func TestLiveShellRefusesWithoutAHostIdentity(t *testing.T) {
	env, _ := liveEnv(t)
	env.Effect = EffectIdentity{}
	in, _ := json.Marshal(map[string]any{"program": `await tools.shell({command:"echo x"}); return 1;`, "lane": "live"})
	r := codemodeTool{}.Run(context.Background(), env, in)
	if !r.IsError || !strings.Contains(r.Content, "no persistence identity") {
		t.Fatalf("result = %s", r.Content)
	}
}

// A direct shell call is journaled in every mode (P6b): a content-free live
// begin + effect intent after every policy decision and before the process
// exists, and the host's outcome after it settles. A refused call never
// reaches the journal (it ran nothing).
func TestDirectShellJournalsTheEffectAroundDispatch(t *testing.T) {
	env, root := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	env.Effect = EffectIdentity{Session: "s", Entry: "use-1", Ordinal: 0}
	env.bindEffectCall()
	j := &recordingJournal{}
	env.Journal = j
	env.JournalRequired = true
	r := run(t, shellTool{}, env, map[string]any{"command": "printf hi > out.txt"})
	if r.IsError {
		t.Fatalf("shell: %s", r.Content)
	}
	if j.live != 1 {
		t.Fatalf("live begins = %d, want 1", j.live)
	}
	if got, want := strings.Join(j.effects, ","), "intent:1:shell,outcome:1:shell:completed:"; got != want {
		t.Fatalf("effect phases = %q, want %q", got, want)
	}
	if b, err := os.ReadFile(filepath.Join(root, "out.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("the command did not run: %q / %v", b, err)
	}

	// A policy refusal writes no journal record at all: nothing was admitted.
	env2, _ := testEnv(t)
	env2.ShellEnv = os.Environ()
	env2.Commands = &fakeCmds{need: []string{"python"}}
	env2.Effect = EffectIdentity{Session: "s", Entry: "use-2", Ordinal: 1}
	env2.bindEffectCall()
	j2 := &recordingJournal{}
	env2.Journal = j2
	env2.JournalRequired = true
	if r := run(t, shellTool{}, env2, map[string]any{"command": "python x"}); !r.IsError {
		t.Fatal("an unapproved command must refuse")
	}
	if j2.live != 0 || len(j2.effects) != 0 {
		t.Fatalf("a refused command was journaled: %+v", j2)
	}
}

// A required journal that is absent refuses the command before dispatch.
func TestDirectShellRefusesWithoutARequiredJournal(t *testing.T) {
	env, root := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	env.Effect = EffectIdentity{Session: "s", Entry: "use-1", Ordinal: 0}
	env.bindEffectCall()
	env.JournalRequired = true
	r := run(t, shellTool{}, env, map[string]any{"command": "printf hi > out.txt"})
	if !r.IsError || !strings.Contains(r.Content, "crash journal could not be opened") {
		t.Fatalf("result = %q, want the fail-closed journal refusal", r.Content)
	}
	if _, err := os.Stat(filepath.Join(root, "out.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the command ran unjournaled: %v", err)
	}
}

// Regression test for L-7: liveLane.mcpCall journals BeginLive/EffectIntent
// inside MCPBeforeDispatch (after user approval, right before dispatch), so a
// denied call writes no journal records and a journal failure stops dispatch.
func TestLiveMCPBeforeDispatchJournalsOnlyAfterApproval(t *testing.T) {
	t.Run("denied writes nothing to journal", func(t *testing.T) {
		env, _ := liveEnv(t)
		j := env.Journal.(*liveJournal)
		proxy := &askingMCP{}
		env.MCP = proxy
		env.Ask = func(context.Context, Question) Answer { return Deny }
		r := liveRun(t, env, mcpCall(`{server:"srv", tool:"tool"}`))
		if r.IsError {
			t.Fatalf("program caught refusal: %s", r.Content)
		}
		if proxy.reached {
			t.Fatal("denied MCP call reached server")
		}
		if len(j.calls) != 0 {
			t.Fatalf("denied MCP call must not journal BeginLive/EffectIntent: %v", j.calls)
		}
	})

	t.Run("approved journals after ask and before dispatch", func(t *testing.T) {
		env, _ := liveEnv(t)
		j := env.Journal.(*liveJournal)
		proxy := &askingMCP{}
		env.MCP = proxy
		var order []string
		env.Ask = func(context.Context, Question) Answer {
			order = append(order, "ask")
			if len(j.calls) != 0 {
				t.Errorf("journal called before ask completed: %v", j.calls)
			}
			return AllowOnce
		}
		j.onIntent = func() {
			order = append(order, "intent")
			if proxy.reached {
				t.Errorf("MCP call dispatched before journal intent")
			}
		}
		j.onOutcome = func() { order = append(order, "outcome") }
		r := liveRun(t, env, `const r = await tools.mcp.call({server:"srv", tool:"tool"}); return r.content;`)
		if r.IsError {
			t.Fatalf("approved MCP call failed: %s", r.Content)
		}
		if !proxy.reached {
			t.Fatal("approved MCP call did not reach server")
		}
		if got, want := strings.Join(order, ","), "ask,intent,outcome"; got != want {
			t.Fatalf("order = %q, want %q", got, want)
		}
		if got, want := strings.Join(j.calls, ","), "live-begin,intent:1,outcome:1:completed:"; got != want {
			t.Fatalf("journal calls = %q, want %q", got, want)
		}
	})

	t.Run("journal failure inside before-dispatch stops call", func(t *testing.T) {
		env, _ := liveEnv(t)
		env.Journal = nil // missing journal must fail inside MCPBeforeDispatch
		proxy := &askingMCP{}
		env.MCP = proxy
		env.Ask = func(context.Context, Question) Answer { return AllowOnce }
		r := liveRun(t, env, mcpCall(`{server:"srv", tool:"tool"}`))
		if r.IsError {
			t.Fatalf("program caught refusal: %s", r.Content)
		}
		if proxy.reached {
			t.Fatal("MCP call dispatched despite missing journal")
		}
		out := decodeLive(t, r)
		if len(out.Effects) != 1 || out.Effects[0].Outcome != effectRefused || out.Effects[0].Cause != "journal" {
			t.Fatalf("effects = %+v, want refused/journal", out.Effects)
		}
	})
}

// Regression test for L-9: shell summary truncation must stay valid UTF-8.
func TestShellSummaryMultibyteValidUTF8(t *testing.T) {
	env, _ := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	cmd := "echo " + strings.Repeat("日", 30) // 95 bytes > 60
	r := run(t, shellTool{}, env, map[string]any{"command": cmd})
	if r.IsError {
		t.Fatalf("shell: %s", r.Content)
	}
	if !utf8.ValidString(r.Summary) {
		t.Fatalf("shell summary split a UTF-8 rune: %q", r.Summary)
	}
	if !strings.Contains(r.Summary, "...") {
		t.Fatalf("expected truncated summary, got %q", r.Summary)
	}
}
