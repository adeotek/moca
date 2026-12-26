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

func TestShellTimeoutErrorNamesUnits(t *testing.T) {
	env, _ := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	for _, bad := range []int{0, 301, 12345} {
		r := run(t, shellTool{}, env, map[string]any{"command": "true", "timeout": bad})
		if !r.IsError {
			t.Fatalf("timeout %d was accepted", bad)
		}
		want := fmt.Sprintf("got %d", bad)
		if !strings.Contains(r.Content, "timeout must be 1..300 seconds") || !strings.Contains(r.Content, want) || !strings.Contains(r.Content, "milliseconds") {
			t.Fatalf("timeout %d error = %q, want range, got and unit advisory", bad, r.Content)
		}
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
		{"python -m pytest -q", true},
		{"python3 -m pytest", true},
		{"python -m unittest discover", true},
		{"python3 -m unittest", true},
		{"uv run pytest", true},
		{"pnpm test", true},
		{"bun test", true},
		{"python3 script.py", false},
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
		{"FAILED tests/test_calc.py::test_add - assert 3 == 4", "tests/test_calc.py"},
		{"test_calc.py:12: AssertionError", "test_calc.py"},
		{"at src/app.test.ts:12:5", "src/app.test.ts"},
		{"CalculatorTest.java:12: error: cannot find symbol", "CalculatorTest.java"},
		{"CalculatorTests.cs(12,5): error CS1002", "CalculatorTests.cs"},
		{"spec/calc_spec.rb:4: failure", "spec/calc_spec.rb"},
		{"--> tests/integration.rs:12:5", "tests/integration.rs"},
		{"src/main.go:12: undefined: x", ""},
		{"FAILED tests\\calc.rs:12", "tests\\calc.rs"},
		{"src\\pkg\\calc_test.go:17: boom", "src\\pkg\\calc_test.go"},
		{"src\\__tests__\\util.js:4: Expected true", "src\\__tests__\\util.js"},
		{"tests\\helper.py:9: AssertionError", "tests\\helper.py"},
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
			"\n[hint: tests failed: (1) read the failing test file (calc_test.go) with the read tool, (2) read the file you are about to change or locate the cause with the search tool, (3) only then edit]"},
		{"read but no search", Env{TestFailed: true, TestSeen: true},
			"\n[hint: read the file you are about to change or locate the cause with the search tool before editing]"},
		{"read and searched", Env{TestFailed: true, TestSeen: true, Searched: true}, ""},
		{"read test and target file", Env{TestFailed: true, TestSeen: true, TargetRead: true}, ""},
		{"edited", Env{TestFailed: true, TestSeen: true, Edited: true}, ""},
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
		abs  string
		want string
	}{
		{"unread failing test", Env{TestFailed: true, FailingTest: "calc_test.go"}, "",
			"refused: tests are failing — read the failing test file (calc_test.go) with the read tool, then read the file you are about to change or locate the cause with the search tool before editing"},
		{"unread failing test, unnamed", Env{TestFailed: true}, "",
			"refused: tests are failing — read the failing test file (the failing test file) with the read tool, then read the file you are about to change or locate the cause with the search tool before editing"},
		{"read but no search and target unread", Env{TestFailed: true, TestSeen: true}, "/w/unread.go",
			"refused: tests are failing — read the file you are about to change or locate the cause with the search tool before editing"},
		{"read and searched", Env{TestFailed: true, TestSeen: true, Searched: true}, "", ""},
		{"read test and read the target file", Env{TestFailed: true, TestSeen: true, Reads: func() *ReadTracker {
			t := NewReadTracker()
			t.RecordStamp("/w/a.go", time.Time{}, 1, [32]byte{})
			return t
		}()}, "/w/a.go", ""},
		{"no failing run", Env{}, "", ""},
	}
	for _, c := range cases {
		if got := investigationRefusal(&c.env, c.abs); got != c.want {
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
	// A completed investigation needs the failing test AND the source (or a
	// search): f.go was already read above, so reading the failing test is
	// enough — the dummy post-read search the old gate demanded is gone.
	env.TestSeen = true
	r = run(t, editTool{}, env, map[string]any{"path": "f.go", "old_string": "var V = 1", "new_string": "var V = 2"})
	if r.IsError {
		t.Fatalf("edit must pass once the failing test and the target file were read: %q", r.Content)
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
	// 3. reading the test moves the banner to the target/search step
	r = runReg(t, reg, env, "read", map[string]any{"path": "x_test.go"})
	if !env.TestSeen || env.FailingTest != "" || !strings.Contains(r.Content, "[hint: read the file you are about to change or locate the cause with the search tool before editing]") {
		t.Fatalf("test read must advance the banner: %q seen=%v file=%q", r.Content, env.TestSeen, env.FailingTest)
	}
	// 3b. reading the target file satisfies the gate and stops the banner.
	r = runReg(t, reg, env, "read", map[string]any{"path": "y.go"})
	if !env.TargetRead || strings.Contains(r.Content, "[hint:") {
		t.Fatalf("target read must suppress the banner: %q target=%v", r.Content, env.TargetRead)
	}
	// 4. the search clears the state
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
	if env.TestFailed || env.FailingTest != "" || investigationRefusal(env, "") != "" {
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

// The display records the runner's pre-truncation capture, its effective
// timeout and its per-op elapsed around the whole invocation — the host facts
// the model-facing 12 000-byte window hides.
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

func TestIsTestPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"calc_test.go", true},
		{"pkg/deep/foo_test.go", true},
		{"test_calc.py", true},
		{"calc_test.py", true},
		{"tests/test_calc.py", true},
		{"src/app.test.ts", true},
		{"src/app.spec.tsx", true},
		{"app.test.mjs", true},
		{"app.test.cjs", true},
		{"app.spec.mjs", true},
		{"app.spec.cjs", true},
		{"spec/calc_spec.rb", true},
		{"src/CalculatorTest.java", true},
		{"CalcTests.cs", true},
		{"CalcTest.php", true},
		{"tests/integration.rs", true},
		{"__tests__/sum.js", true},
		{"Tests/Calculator.cs", true},
		{"src/CalcTest.cs", true},
		{"src/CalculatorTests.java", true},
		{"spec/calc_test.rb", true},
		{"__TESTS__/sum.js", true},
		{"src/main.go", false},
		{"src/calc.py", false},
		{"src/app.ts", false},
		{"contest.go", false},
		{"docs/testing.md", false},
	}
	for _, c := range cases {
		if got := isTestPath(c.path); got != c.want {
			t.Errorf("isTestPath(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

// TestMultiLanguageFailingTestGate: a pytest-shaped failure arms FailingTest
// with the Python test path; reading that test and the source unlocks edit
// without the dummy search the old gate demanded.
func TestMultiLanguageFailingTestGate(t *testing.T) {
	env, root := testEnv(t)
	env.Commands = &fakeCmds{}
	env.ShellEnv = os.Environ()
	write(t, root, "test_calc.py", "def test_add():\n    assert add(1, 2) == 4\n")
	write(t, root, "calc.py", "def add(a, b):\n    return a + b\n")
	run(t, shellTool{}, env, map[string]any{"command": "echo pytest && echo 'FAILED test_calc.py::test_add - assert 3 == 4' && exit 1"})
	if !env.TestFailed || env.FailingTest != "test_calc.py" {
		t.Fatalf("pytest-shaped failure must arm the state: failed=%v file=%q", env.TestFailed, env.FailingTest)
	}
	run(t, readTool{}, env, map[string]any{"path": "test_calc.py"})
	if !env.TestSeen || env.FailingTest != "" {
		t.Fatalf("reading a Python test file must set TestSeen and clear FailingTest: seen=%v file=%q", env.TestSeen, env.FailingTest)
	}
	run(t, readTool{}, env, map[string]any{"path": "calc.py"})
	r := run(t, editTool{}, env, map[string]any{"path": "calc.py", "old_string": "return a + b", "new_string": "return a + b + 1"})
	if r.IsError {
		t.Fatalf("edit must pass after the failing test and the source were read: %q", r.Content)
	}
}

// TestWriteRespectsInvestigationGate: overwriting an existing non-test file is
// gated like edit; creating a new file stays open; reading the failing test and
// the target unlocks it.
func TestWriteRespectsInvestigationGate(t *testing.T) {
	env, root := testEnv(t)
	write(t, root, "src.py", "def add(a, b):\n    return a + b\n")
	write(t, root, "test_src.py", "def test_add():\n    assert add(1, 2) == 4\n")
	env.TestFailed, env.FailingTest = true, "test_src.py"
	r := run(t, writeTool{}, env, map[string]any{"path": "src.py", "content": "def add(a, b):\n    return a + b + 1\n"})
	if !r.IsError || !strings.Contains(r.Content, "read the failing test file") {
		t.Fatalf("write over a non-test file before reading the failing test must refuse: %q", r.Content)
	}
	if r := run(t, writeTool{}, env, map[string]any{"path": "new.py", "content": "x = 1\n"}); r.IsError {
		t.Fatalf("creating a new file must not be gated: %q", r.Content)
	}
	run(t, readTool{}, env, map[string]any{"path": "test_src.py"})
	run(t, readTool{}, env, map[string]any{"path": "src.py"})
	if r := run(t, writeTool{}, env, map[string]any{"path": "src.py", "content": "def add(a, b):\n    return a + b + 1\n"}); r.IsError {
		t.Fatalf("write must pass after the failing test and the target were read: %q", r.Content)
	}
}

// TestReadAncestorTestsDirIsNotTestPath: a repository living under a parent
// directory named tests/__tests__ must not mark a normal source read as
// TestSeen; the test predicate sees the workdir-relative path (matching write).
func TestReadAncestorTestsDirIsNotTestPath(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "tests", "myrepo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	env := &Env{Root: root, Paths: rootChecker{root}, Reads: NewReadTracker()}
	p := filepath.Join(root, "main.go")
	if err := os.WriteFile(p, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, readTool{}, env, map[string]any{"path": p})
	if r.IsError {
		t.Fatalf("read: %s", r.Content)
	}
	if env.TestSeen {
		t.Fatalf("a source file under an ancestor named tests/ must not set TestSeen (path %s)", p)
	}
}

// TestEditNilReadTrackerDoesNotPanic: a hand-built Env with no ReadTracker
// skips the freshness check instead of panicking inside edit.
func TestEditNilReadTrackerDoesNotPanic(t *testing.T) {
	root := t.TempDir()
	env := &Env{Root: root, Paths: rootChecker{root}}
	p := filepath.Join(root, "m.go")
	if err := os.WriteFile(p, []byte("package m\n\nvar V = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, editTool{}, env, map[string]any{"path": "m.go", "old_string": "var V = 1", "new_string": "var V = 2"})
	if r.IsError {
		t.Fatalf("edit without a ReadTracker: %q", r.Content)
	}
}

// TestEditGateOrderAndTestExemption: the failing-test gate answers before the
// read-freshness refusal, and a test file is exempt exactly as in write (so a
// second run's TestSeen reset does not lock an already-read test file).
func TestEditGateOrderAndTestExemption(t *testing.T) {
	env, root := testEnv(t)
	if err := os.WriteFile(filepath.Join(root, "src.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.TestFailed, env.FailingTest = true, "x_test.go"
	r := run(t, editTool{}, env, map[string]any{"path": "src.go", "old_string": "package x", "new_string": "package y"})
	if !r.IsError || !strings.Contains(r.Content, "tests are failing — read the failing test file") || strings.Contains(r.Content, "has not been read") {
		t.Fatalf("investigation gate must run before the freshness check: %q", r.Content)
	}

	env2, root2 := testEnv(t)
	tpath := filepath.Join(root2, "x_test.go")
	if err := os.WriteFile(tpath, []byte("package x\n\nvar W = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, readTool{}, env2, map[string]any{"path": "x_test.go"}); r.IsError {
		t.Fatal(r.Content)
	}
	env2.BeginRun() // run 2: TestSeen resets, the read stamp persists
	env2.TestFailed, env2.FailingTest = true, "x_test.go"
	r = run(t, editTool{}, env2, map[string]any{"path": "x_test.go", "old_string": "var W = 1", "new_string": "var W = 2"})
	if r.IsError {
		t.Fatalf("a test file must stay editable across runs (write lets it): %q", r.Content)
	}
}

// TestTmpBinaryHintResolvesSymlinksAndWindowsPaths: a temp root's resolved
// form matches (macOS /tmp → /private/tmp), a drive-letter path is absolute,
// and Windows compares case-insensitively.
func TestTmpBinaryHintResolvesSymlinksAndWindowsPaths(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "private-tmp")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "tmp-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", link)
	dirs := tmpBinDirs()
	want := filepath.ToSlash(real)
	found := false
	for _, d := range dirs {
		if d == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("tmpBinDirs must include the symlink-resolved temp root %q: %v", want, dirs)
	}

	// A Windows drive-letter temp path is absolute and matches even on a
	// non-folding host; comparison folds case when the filesystem does.
	t.Setenv("TMPDIR", `C:\Users\Me\AppData\Local\Temp`)
	if got := tmpBinaryRefusalHint([]string{`C:\Users\Me\AppData\Local\Temp\moca.exe`}); got == "" {
		t.Fatal("Windows drive-letter temp path must be recognized as absolute")
	}
	old := caseInsensitiveFS
	caseInsensitiveFS = true
	t.Cleanup(func() { caseInsensitiveFS = old })
	if got := tmpBinaryRefusalHint([]string{`c:\users\me\appdata\local\temp\moca.exe`}); got == "" {
		t.Fatal("Windows temp matching must fold case")
	}
	if got := tmpBinaryRefusalHint([]string{`C:\Users\Me\moca.exe`}); got != "" {
		t.Fatalf("a non-temp Windows path must not get the hint: %q", got)
	}
}

// TestTmpBinaryRefusalHint: an unallowlisted binary under a temp dir carries
// the project-runner hint; an ordinary unallowlisted name does not.
func TestTmpBinaryRefusalHint(t *testing.T) {
	env, _ := testEnv(t)
	env.Commands = &fakeCmds{need: []string{"/tmp/moca-bin"}}
	r := run(t, shellTool{}, env, map[string]any{"command": "/tmp/moca-bin"})
	if !r.IsError || !strings.Contains(r.Content, "go run . / go test") || !strings.Contains(r.Content, "compiled binary under /tmp") {
		t.Fatalf("tmp binary refusal must carry the runner hint: %q", r.Content)
	}
	env.Commands = &fakeCmds{need: []string{"python"}}
	r = run(t, shellTool{}, env, map[string]any{"command": "python x"})
	if !r.IsError || strings.Contains(r.Content, "compiled binary under /tmp") {
		t.Fatalf("hint must not fire on a non-temp name: %q", r.Content)
	}
	// A `..` segment that escapes /tmp must not still pass the prefix check
	// and earn the misleading runner hint.
	for _, cmd := range []string{"/tmp/../usr/bin/foo", "/tmp/sub/../../usr/bin/foo"} {
		env.Commands = &fakeCmds{need: []string{cmd}}
		r = run(t, shellTool{}, env, map[string]any{"command": cmd})
		if !r.IsError || strings.Contains(r.Content, "compiled binary under /tmp") {
			t.Fatalf("%q escapes /tmp and must not get the /tmp hint: %q", cmd, r.Content)
		}
	}
}

func TestIsNoisyRunnerFinalCmd(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want bool
	}{
		{"go test ./...", true},
		{"go test -v ./...", true},
		{"go build ./...", true},
		{"go vet ./...", true},
		{"cargo build --release", true},
		{"npm install", true},
		{"pnpm install", true},
		{"uv sync", true},
		{"docker build .", true},
		{"make", true},
		{"make build", true},
		{"env GOFLAGS=-mod=mod go test ./...", true},
		{"time go test ./...", true},
		{"nice -n 5 go build ./...", true},
		{"timeout 60 go test ./...", true},
		{"command go test ./...", true},
		{"rtk test ./...", false},
		{"go test ./... && git diff", false},
		{"git diff", false},
		{"go test ./... | tee out.txt", false},
		{"go run main.go", false},
		{"ls", false},
		{"go test `echo ./...`", false},
		{"bash -c 'go test ./...'", false},
		{"echo 'unterminated", false},
		{"cd dir && go test ./...", true},
		{"export FOO=1; go test ./...", true},
		{"FOO=1 go test ./...", true},
		{"cd a && export FOO=1 && go build ./...", true},
		{"git diff && go test ./...", false},
		{"cat report.txt; go test ./...", false},
		{"go test ./... && go build ./...", false},
		{"echo hi && go test ./...", false},
	} {
		if got := isNoisyRunnerFinalCmd(tc.cmd); got != tc.want {
			t.Errorf("isNoisyRunnerFinalCmd(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}
}

// stub-BIN helper: writes executable sh scripts into a temp dir and prepends
// it to the env's PATH.
func stubPath(t *testing.T, env *Env, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PATH=") {
			out = append(out, kv)
		}
	}
	env.ShellEnv = append(out, "PATH="+dir+":"+os.Getenv("PATH"))
}

func noisyStub(extra string) string {
	return `i=1; while [ $i -le 400 ]; do echo "compile pkg/file$i.go"; i=$((i+1)); done` + "\n" + extra
}

func shellNoisyEnv(t *testing.T) (*Env, *fakeCmds) {
	t.Helper()
	env, _ := testEnv(t)
	env.Commands = &fakeCmds{}
	env.SpillDir = t.TempDir()
	env.SpillPrefix = "t-"
	env.ShellEnv = os.Environ()
	return env, env.Commands.(*fakeCmds)
}

func TestShellCleanPassNoisyRunnerCompression(t *testing.T) {
	env, _ := shellNoisyEnv(t)
	stubPath(t, env, map[string]string{"go": noisyStub("exit 0")})
	r := run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
	if r.IsError {
		t.Fatalf("passing go test errored: %s", r.Content)
	}
	if !strings.Contains(r.Content, "bytes of passing command output omitted; full output saved to") {
		t.Fatalf("clean-pass output not compressed: %q", r.Content[:min(len(r.Content), 200)])
	}
	if !strings.Contains(r.Content, "compile pkg/file1.go") || !strings.Contains(r.Content, "compile pkg/file400.go") {
		t.Fatal("compressed output must keep head and tail")
	}
	if strings.Contains(r.Content, "compile pkg/file200.go") {
		t.Fatal("compressed output must omit the middle")
	}
	if !strings.Contains(r.Detail, "compile pkg/file200.go") {
		t.Fatal("the TUI detail must keep the pre-truncation output intact")
	}
	ents, err := os.ReadDir(env.SpillDir)
	if err != nil || len(ents) != 1 {
		t.Fatalf("full output must spill once: %v (%v)", ents, err)
	}
	full, _ := os.ReadFile(filepath.Join(env.SpillDir, ents[0].Name()))
	if !strings.Contains(string(full), "compile pkg/file200.go") {
		t.Fatal("the spill file must carry the full output")
	}
}

func TestShellNoisyRunnerNotCompressedOnFailureSignals(t *testing.T) {
	t.Run("failing go test", func(t *testing.T) {
		env, _ := shellNoisyEnv(t)
		stubPath(t, env, map[string]string{"go": noisyStub("exit 1")})
		r := run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
		if !r.IsError || strings.Contains(r.Content, "omitted") || !strings.Contains(r.Content, "compile pkg/file200.go") {
			t.Fatalf("failing test output must stay full: err=%v %q", r.IsError, r.Content[:min(len(r.Content), 160)])
		}
	})
	t.Run("piped test with FAIL and exit 0", func(t *testing.T) {
		env, _ := shellNoisyEnv(t)
		stubPath(t, env, map[string]string{"go": noisyStub("echo FAIL TestX; exit 0")})
		r := run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
		if strings.Contains(r.Content, "omitted") || !strings.Contains(r.Content, "compile pkg/file200.go") {
			t.Fatalf("a FAIL marker must suppress compression: %q", r.Content[:min(len(r.Content), 160)])
		}
	})
	t.Run("go test && git diff", func(t *testing.T) {
		env, _ := shellNoisyEnv(t)
		stubPath(t, env, map[string]string{"go": noisyStub("exit 0"), "git": noisyStub("exit 0")})
		r := run(t, shellTool{}, env, map[string]any{"command": "go test ./... && git diff"})
		if strings.Contains(r.Content, "passing command output omitted") {
			t.Fatalf("a command whose final program is git diff must not compress: %q", r.Content[:min(len(r.Content), 160)])
		}
		if !strings.Contains(r.Content, "compile pkg/file1.go") {
			t.Fatal("uncompressed command output must keep its head")
		}
	})
	t.Run("rtk test not double-compressed", func(t *testing.T) {
		env, _ := shellNoisyEnv(t)
		stubPath(t, env, map[string]string{"rtk": noisyStub("exit 0")})
		r := run(t, shellTool{}, env, map[string]any{"command": "rtk test ./..."})
		if strings.Contains(r.Content, "omitted") || !strings.Contains(r.Content, "compile pkg/file200.go") {
			t.Fatalf("rtk output must not be re-compressed: %q", r.Content[:min(len(r.Content), 160)])
		}
	})
	t.Run("git diff not compressed", func(t *testing.T) {
		env, _ := shellNoisyEnv(t)
		stubPath(t, env, map[string]string{"git": noisyStub("exit 0")})
		r := run(t, shellTool{}, env, map[string]any{"command": "git diff"})
		if strings.Contains(r.Content, "omitted") || !strings.Contains(r.Content, "compile pkg/file200.go") {
			t.Fatalf("git diff must not be compressed: %q", r.Content[:min(len(r.Content), 160)])
		}
	})
	t.Run("build error marker suppresses compression", func(t *testing.T) {
		env, _ := shellNoisyEnv(t)
		stubPath(t, env, map[string]string{"cargo": noisyStub("echo 'error[E0308]: mismatched types'; exit 0")})
		r := run(t, shellTool{}, env, map[string]any{"command": "cargo build"})
		if strings.Contains(r.Content, "omitted") {
			t.Fatalf("an error marker must suppress compression: %q", r.Content[:min(len(r.Content), 160)])
		}
	})
}

// M-5: a passing build whose very first line is FAIL is a failure marker too
// (`FAIL` alone / at line start, not only after a newline).
func TestShellNoisyRunnerLineOneFailSuppressesCompression(t *testing.T) {
	env, _ := shellNoisyEnv(t)
	stubPath(t, env, map[string]string{"make": "echo FAIL\n" + noisyStub("exit 0")})
	r := run(t, shellTool{}, env, map[string]any{"command": "make build"})
	if strings.Contains(r.Content, "omitted") {
		t.Fatalf("a FAIL on line 1 must suppress compression: %q", r.Content[:min(len(r.Content), 160)])
	}
	if !strings.Contains(r.Content, "compile pkg/file200.go") {
		t.Fatal("uncompressed output must keep its full middle")
	}
}

// M-5: the compressed head+tail must fit a scaled-down Env.ResultCap — the
// tail shrinks to leave room for the head and the spill notice.
func TestShellCompressedOutputRespectsSmallCap(t *testing.T) {
	env, _ := shellNoisyEnv(t)
	env.MaxResultBytes = 4096
	stubPath(t, env, map[string]string{"go": noisyStub("exit 0")})
	r := run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
	if !strings.Contains(r.Content, "bytes of passing command output omitted; full output saved to") {
		t.Fatalf("output was not compressed: %q", r.Content[:min(len(r.Content), 200)])
	}
	if len(r.Content) > env.MaxResultBytes+16 {
		t.Fatalf("compressed result is %d bytes, over the %d-byte cap: %q", len(r.Content), env.MaxResultBytes, r.Content[:min(len(r.Content), 200)])
	}
}

// L-4: the notice length is part of the savings and cap math — a slightly
// over-threshold output never expands, and a deep spill dir fits a reduced
// Env.ResultCap.
func TestCompressNoisyRunnerNeverExpandsOrExceedsCap(t *testing.T) {
	env, _ := shellNoisyEnv(t)
	env.SpillDir = filepath.Join(t.TempDir(), strings.Repeat("d", 120), strings.Repeat("e", 120))
	env.MaxResultBytes = 4096
	for _, n := range []int{4001, 4032, 4050, 4200, 5000, 9000} {
		output := strings.Repeat("line of passing output\n", n/22+1)[:n]
		comp, ok := compressNoisyRunner(env, "go test ./...", output, 0, false)
		if !ok {
			continue
		}
		if len(comp) >= len(output) {
			t.Fatalf("output of %d bytes compressed to %d bytes (expanded)", len(output), len(comp))
		}
		if len(comp) > env.MaxResultBytes {
			t.Fatalf("output of %d bytes compressed to %d bytes, over the %d-byte cap", len(output), len(comp), env.MaxResultBytes)
		}
		if !strings.Contains(comp, "full output saved to ") {
			t.Fatalf("compressed output lost its spill notice: %q", comp[:min(len(comp), 120)])
		}
	}
}

// L-4: a deep spill dir makes the notice longer than the old fixed reserve;
// the shell result still fits a scaled-down Env.ResultCap.
func TestShellCompressedOutputRespectsSmallCapWithDeepSpillDir(t *testing.T) {
	env, _ := shellNoisyEnv(t)
	env.SpillDir = filepath.Join(t.TempDir(), strings.Repeat("d", 120), strings.Repeat("e", 120))
	env.MaxResultBytes = 4096
	stubPath(t, env, map[string]string{"go": noisyStub("exit 0")})
	r := run(t, shellTool{}, env, map[string]any{"command": "go test ./..."})
	if !strings.Contains(r.Content, "bytes of passing command output omitted; full output saved to") {
		t.Fatalf("output was not compressed: %q", r.Content[:min(len(r.Content), 200)])
	}
	if len(r.Content) > env.MaxResultBytes+16 {
		t.Fatalf("compressed result is %d bytes, over the %d-byte cap", len(r.Content), env.MaxResultBytes)
	}
}

func TestShellTimeoutHints(t *testing.T) {
	// The default-30s hint fires when the call omitted timeout; with an
	// explicit timeout only a long blind sleep gets the sleep-loop hint.
	one := 1
	if got := shellTimeoutHint(nil, "go test ./..."); !strings.Contains(got, "timed out at the default 30s") {
		t.Errorf("default hint = %q", got)
	}
	if got := shellTimeoutHint(&one, "sleep 45"); !strings.Contains(got, "avoid blind long sleep loops") {
		t.Errorf("long-sleep hint = %q", got)
	}
	if got := shellTimeoutHint(&one, "make test"); got != "" {
		t.Errorf("explicit timeout without long sleep = %q, want empty", got)
	}
	for cmd, want := range map[string]bool{
		"sleep 45":                        true,
		"cd /tmp && sleep 30":             true,
		"time sleep 45":                   true,
		"nice -n 5 sleep 45":              true,
		"sleep 1m":                        true,
		"sleep 29":                        false,
		"sleep 0.5":                       false,
		"echo sleep 60":                   false,
		"sleep $N":                        false,
		"sleep 45ms":                      false,
		"go test ./... -timeout":          false,
		"sleep 10 && echo done":           false,
		"FOO=1 nice sleep 60":             true,
		"env -u FOO sleep 45":             true,
		"timeout 5 sleep 45":              false,
		"echo hi; nice sleep 3":           false,
		"if true; then sleep 60; fi":      true,
		"an unrelated string 30m":         false,
		"/usr/bin/time -p sleep 45":       true,
		"time.exe sleep 45":               true,
		"Start-Sleep -Seconds 45":         true,
		"Start-Sleep -Milliseconds 500":   false,
		"Start-Sleep -Milliseconds 45000": true,
		"Start-Sleep -ms 500":             false,
		"Start-Sleep -Duration 45s":       true,
		"sudo sleep 45":                   true,
		"sudo -u root sleep 45":           true,
		"start-sleep 25":                  false,
	} {
		if got := hasLongSleep(cmd); got != want {
			t.Errorf("hasLongSleep(%q) = %v, want %v", cmd, got, want)
		}
	}
}

// End-to-end: a timed-out explicit call with a long sleep carries the hint,
// while an explicit short timeout without one stays hint-free.
func TestShellTimeoutHintWired(t *testing.T) {
	env, _ := testEnv(t)
	env.ShellEnv = os.Environ()
	env.Commands = &fakeCmds{}
	r := run(t, shellTool{}, env, map[string]any{"command": "sleep 45", "timeout": 1})
	if !r.IsError || !strings.Contains(r.Content, "timed out after 1s") || !strings.Contains(r.Content, "avoid blind long sleep loops") {
		t.Fatalf("explicit timeout + long sleep: %q", r.Content)
	}
	r = run(t, shellTool{}, env, map[string]any{"command": "sleep 5", "timeout": 1})
	if !r.IsError || strings.Contains(r.Content, "hint:") {
		t.Fatalf("short sleep under explicit timeout must not hint: %q", r.Content)
	}
}
