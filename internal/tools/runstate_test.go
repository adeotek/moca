package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func TestVerifies(t *testing.T) {
	yes := []string{"go test ./...", "make vet && make test", "cd sub && go build ./...", "rtk test -- go test ./...",
		"GOFLAGS=-mod=mod go vet ./...", "npm run lint", "go run . -to f 100", "git status && cargo check", "./bin/tool --help"}
	no := []string{"cat a.go", "git diff", "ls -la | head", "grep -n foo *.go", "cd x && git status", "sed -n 1,5p a.go"}
	for _, c := range yes {
		if !verifies(c) {
			t.Errorf("verifies(%q) = false", c)
		}
	}
	for _, c := range no {
		if verifies(c) {
			t.Errorf("verifies(%q) = true", c)
		}
	}
}

// failTool always fails with the same output.
type failTool struct{}

func (failTool) Spec() llm.ToolSpec { return llm.ToolSpec{Name: "fail"} }
func (failTool) Run(context.Context, *Env, json.RawMessage) Result {
	return errorf("no such file")
}

func TestRepeatedFailureHintAndReset(t *testing.T) {
	reg := NewRegistry(failTool{})
	env := &Env{}
	call := func(in string) Result {
		return reg.Run(context.Background(), env, llm.ToolCall{Name: "fail", Input: json.RawMessage(in)})
	}
	call(`{"a": 1}`)
	if r := call(`{"a":1}`); strings.Contains(r.Content, "[hint: this exact call") {
		t.Fatalf("2nd identical failure must not hint yet: %q", r.Content)
	}
	if r := call(`{"a":1}`); !strings.Contains(r.Content, "failed 3 times") || env.MaxRepeat != 3 {
		t.Fatalf("3rd identical failure (whitespace-normalized input) must hint: %q max=%d", r.Content, env.MaxRepeat)
	}
	if r := call(`{"a":2}`); strings.Contains(r.Content, "[hint") {
		t.Fatal("a different input is a different call")
	}
	noteChange(env, "/x/a.go") // a change resets the repeat history
	if r := call(`{"a":1}`); strings.Contains(r.Content, "[hint") {
		t.Fatal("a change must reset the counts")
	}
	env.BeginRun()
	if env.MaxRepeat != 0 || env.failures != nil {
		t.Fatal("BeginRun resets")
	}
}

type panicTool struct{}

func (panicTool) Spec() llm.ToolSpec { return llm.ToolSpec{Name: "boom"} }
func (panicTool) Run(context.Context, *Env, json.RawMessage) Result {
	var s []int
	_ = s[3]
	return Result{}
}

// TestRegistryRecoversToolPanic: a bug inside one tool becomes an error
// result for that call, not a crash of the whole session (eval feature#3).
func TestRegistryRecoversToolPanic(t *testing.T) {
	r := NewRegistry(panicTool{}).Run(context.Background(), &Env{}, llm.ToolCall{Name: "boom", Input: json.RawMessage(`{}`)})
	if !r.IsError || !strings.Contains(r.Content, "internal error in boom") || !strings.Contains(r.Content, "index out of range") {
		t.Fatalf("%+v", r)
	}
}

// spillFailTool fails with output over a cap: every call spills to a fresh
// overflow file, so the result names a different path each time.
type spillFailTool struct{}

func (spillFailTool) Spec() llm.ToolSpec { return llm.ToolSpec{Name: "spillfail"} }
func (spillFailTool) Run(_ context.Context, env *Env, _ json.RawMessage) Result {
	note, _ := Spill(env, "shell", strings.Repeat("error line\n", 50))
	return errorf("build failed\n%s", note)
}

// TestRepeatedFailureIgnoresSpillPath: the overflow file name is random per
// call; the same failing call with a big output is still a repeat.
func TestRepeatedFailureIgnoresSpillPath(t *testing.T) {
	reg := NewRegistry(spillFailTool{})
	env := &Env{SpillDir: t.TempDir(), SpillPrefix: "s-"}
	var r Result
	for range 3 {
		r = reg.Run(context.Background(), env, llm.ToolCall{Name: "spillfail", Input: json.RawMessage(`{}`)})
	}
	if !strings.Contains(r.Content, "saved to ") || !strings.Contains(r.Content, "failed 3 times") || env.MaxRepeat != 3 {
		t.Fatalf("3rd identical spilling failure must hint: %q max=%d", r.Content, env.MaxRepeat)
	}
}

// scriptedTool answers every call with the configured Result; each registered
// name lets a test drive the registry's real hint path without a real tool.
type scriptedTool struct {
	name string
	run  func() Result
}

func (t scriptedTool) Spec() llm.ToolSpec                                { return llm.ToolSpec{Name: t.name} }
func (t scriptedTool) Run(context.Context, *Env, json.RawMessage) Result { return t.run() }

func spinRegistry() *Registry {
	ok := func() Result { return Result{Content: "ok"} }
	return NewRegistry(
		scriptedTool{name: "shell", run: ok},
		scriptedTool{name: "edit", run: ok},
		scriptedTool{name: "write", run: ok},
		scriptedTool{name: "read", run: ok},
		scriptedTool{name: "search", run: ok},
	)
}

func TestSpinHintInlineScriptChurn(t *testing.T) {
	env := &Env{}
	reg := NewRegistry(scriptedTool{name: "shell", run: func() Result { return Result{Content: "ok"} }})
	args := json.RawMessage(`{"command":"python3 -c \"` + strings.Repeat("x", 220) + `\""}`)
	run := func() Result {
		return reg.Run(context.Background(), env, llm.ToolCall{Name: "shell", Input: args})
	}
	for i := 0; i < 4; i++ {
		if strings.Contains(run().Content, "consecutive inline shell scripts") {
			t.Fatalf("hint fired at call %d, want at call 5", i+1)
		}
	}
	if r := run(); !strings.Contains(r.Content, spinInlineHint) {
		t.Fatalf("5th inline script must hint: %q", r.Content)
	}
	for i := 0; i < 6; i++ { // calls 6..11: the 6-call cooldown
		if got := run(); strings.Contains(got.Content, "consecutive inline shell scripts") {
			t.Fatalf("cooldown call %d repeated the hint: %q", i+6, got.Content)
		}
	}
	if r := run(); !strings.Contains(r.Content, spinInlineHint) {
		t.Fatalf("call 12 must hint again after the cooldown: %q", r.Content)
	}
	for i := 0; i < 10; i++ { // budget spent (max 2 per run)
		if got := run(); strings.Contains(got.Content, "consecutive inline shell scripts") {
			t.Fatalf("call %d emitted a third spin hint: %q", i+13, got.Content)
		}
	}
	env.BeginRun()
	if env.spinHints != 0 || len(env.callTrace) != 0 {
		t.Fatalf("BeginRun resets the spin state: hints=%d trace=%d", env.spinHints, len(env.callTrace))
	}
}

func TestSpinHintSameTargetFailureLoop(t *testing.T) {
	env := &Env{}
	reg := NewRegistry(scriptedTool{name: "edit", run: func() Result { return errorf("edit failed: not found") }})
	var last Result
	for i := 0; i < 4; i++ {
		in := json.RawMessage(`{"path":"a.go","old_string":"x` + string(rune('a'+i)) + `","new_string":"y"}`)
		last = reg.Run(context.Background(), env, llm.ToolCall{Name: "edit", Input: in})
		if i < 3 && strings.Contains(last.Content, "consecutive failing calls") {
			t.Fatalf("hint fired at call %d, want 4", i+1)
		}
	}
	if !strings.Contains(last.Content, spinErrorHint) {
		t.Fatalf("4th same-target failure must hint: %q", last.Content)
	}
	if strings.Contains(last.Content, "this exact call has failed") {
		t.Fatalf("the varied calls must not trip trackFailure: %q", last.Content)
	}
	if env.SkillHintArmed {
		t.Fatal("a spin hint must never arm SkillHintArmed")
	}
}

func TestSpinHintShellFailureLoop(t *testing.T) {
	env := &Env{}
	reg := NewRegistry(scriptedTool{name: "shell", run: func() Result { return errorf("exit 1") }})
	var last Result
	for i := 0; i < 4; i++ {
		in := json.RawMessage(`{"command":"false ` + string(rune('a'+i)) + `"}`)
		last = reg.Run(context.Background(), env, llm.ToolCall{Name: "shell", Input: in})
	}
	if !strings.Contains(last.Content, spinErrorHint) {
		t.Fatalf("4 shell failures with varying args must hint: %q", last.Content)
	}
}

func TestSpinHintSuppressedBesideRepeatHint(t *testing.T) {
	env := &Env{}
	reg := NewRegistry(scriptedTool{name: "edit", run: func() Result { return errorf("edit failed") }})
	in := json.RawMessage(`{"path":"a.go","old_string":"x","new_string":"y"}`)
	var last Result
	for i := 0; i < 4; i++ {
		last = reg.Run(context.Background(), env, llm.ToolCall{Name: "edit", Input: in})
	}
	if !strings.Contains(last.Content, "failed 4 times") {
		t.Fatalf("setup: the identical repeat must still fire: %q", last.Content)
	}
	if strings.Contains(last.Content, "consecutive failing calls") {
		t.Fatalf("spin hint double-nagged on the trackFailure call: %q", last.Content)
	}
}

func TestSpinHintReadBreaksTheErrorWindow(t *testing.T) {
	env := &Env{}
	reg := NewRegistry(
		scriptedTool{name: "edit", run: func() Result { return errorf("edit failed") }},
		scriptedTool{name: "read", run: func() Result { return Result{Content: "ok"} }},
	)
	for i := 0; i < 3; i++ {
		in := json.RawMessage(`{"path":"a.go","old_string":"x` + string(rune('a'+i)) + `","new_string":"y"}`)
		if r := reg.Run(context.Background(), env, llm.ToolCall{Name: "edit", Input: in}); strings.Contains(r.Content, "consecutive failing calls") {
			t.Fatalf("hint fired before 4 failures: %q", r.Content)
		}
	}
	reg.Run(context.Background(), env, llm.ToolCall{Name: "read", Input: json.RawMessage(`{"path":"a.go"}`)})
	if r := reg.Run(context.Background(), env, llm.ToolCall{Name: "edit", Input: json.RawMessage(`{"path":"a.go","old_string":"z","new_string":"y"}`)}); strings.Contains(r.Content, "consecutive failing calls") {
		t.Fatalf("a read interposed in the window must prevent the failure hint: %q", r.Content)
	}
}

func TestSpinHintEditTargetSuppressedInPlan(t *testing.T) {
	env := &Env{Plan: true}
	reg := NewRegistry(scriptedTool{name: "edit", run: func() Result { return errorf("edit failed") }})
	for i := 0; i < 4; i++ {
		in := json.RawMessage(`{"path":"docs/plans/a.md","old_string":"x` + string(rune('a'+i)) + `","new_string":"y"}`)
		r := reg.Run(context.Background(), env, llm.ToolCall{Name: "edit", Input: in})
		if strings.Contains(r.Content, "consecutive failing calls") {
			t.Fatalf("edit-target spin hint must not fire in plan mode: %q", r.Content)
		}
	}
}

func TestInlineShellScriptDetection(t *testing.T) {
	long := strings.Repeat("x", 220)
	for _, c := range []string{
		`python3 -c "` + long + `"`,
		`node -e "` + long + `"`,
		`perl -e '` + long + `'`,
		`ruby -e "` + long + `"`,
		`bash -c "` + long + `"`,
		`bash -lc "` + long + `"`,
		`bash -ec "` + long + `"`,
		`bash -o pipefail -c "` + long + `"`,
		`python3 -u -c "` + long + `"`,
		`python3 -W ignore -c "` + long + `"`,
		`env -u VAR python3 -c "` + long + `"`,
		`python3 -uc "` + long + `"`,
		"perl -ne 'print \"" + long + "\"'",
		`node -pe "` + long + `"`,
		"ruby -ne 'puts \"" + long + "\"'",
		`pwsh -enc ` + long,
		`pwsh -NoProfile -EncodedCommand ` + long,
		"python3 - <<'PY'\n" + long + "\nPY\n",
	} {
		if !inlineShellScript(c) {
			t.Errorf("inlineShellScript(%q…) = false, want true", c[:24])
		}
	}
	for _, c := range []string{
		`python3 -c "short"`,
		`go test ./...`,
		`python3 script.py --long-arg ` + long,
		// L-1: a reusable script invocation whose own arguments include -c/-e
		// is not an inline interpreter run (the script path stops the scan).
		`python3 scripts/bench.py --output /really/long/path/to/results.json -c configs/prod.yaml ` + long,
		`bash scripts/deploy.sh --region us-east-1 -e staging --verbose ` + long,
		`python3 -m pytest -q tests/ ` + long,
		// python -m runs a module: a module flag like pytest's -c is not python -c.
		`python3 -m pytest -c pyproject.toml ` + long,
		`perl -I/usr/local/lib/e 'print 1' ` + long,
		`pwsh -File script.ps1 ` + long,
		`make build ` + long,
	} {
		if inlineShellScript(c) {
			t.Errorf("inlineShellScript(%q…) = true, want false", c[:24])
		}
	}
}

// L-3: an interpreter word inside an unrelated heredoc/commit message is not
// an inline script; the AST command head must be the interpreter.
func TestInlineShellScriptIgnoresUnrelatedHeredoc(t *testing.T) {
	long := strings.Repeat("x", 220)
	cmd := "git commit -m \"$(cat <<'EOF'\nfix python parser bug\n" + long + "\nEOF\n)\""
	if inlineShellScript(cmd) {
		t.Fatal("git commit with a heredoc mentioning python must not be classified as an inline script")
	}
	if !inlineShellScript(`env FOO=1 python3 -c "` + long + `"`) {
		t.Fatal("env-wrapped python3 -c is an inline script")
	}
	if !inlineShellScript(`sudo -u toor bash -c "` + long + `"`) {
		t.Fatal("sudo-wrapped bash -c is an inline script")
	}
}
