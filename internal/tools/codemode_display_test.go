//go:build !windows

package tools

// The display trace's producer contract (Task 1): what the host observed,
// recorded as a non-serialized Result field for the interactive front ends
// (the TUI, and the ACP card since the codemode card receipt). Every
// test here drives the real codemode reactor through the real registry and a
// real temp-dir filesystem; nothing is inferred from the guest source, and
// nothing here may change the model-facing result.
//
// The tag is the live lane's, not this file's: the display record is portable,
// but the fixtures that drive a real shell through the reactor (liveEnv, in
// shell_test.go) only exist where the shell runner does, so an untagged file
// broke the Windows job with `undefined: liveEnv` — the tests that need no
// shell could be split out if Windows coverage of the record ever matters.

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/codemode"
	"github.com/adeotek/moca/internal/llm"
)

// displayRun runs one codemode program through the registry (the layer that
// owns the collector) with capture on.
func displayRun(t *testing.T, env *Env, args map[string]any) Result {
	t.Helper()
	env.CaptureCodemodeDisplay = true
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return NewRegistry(codemodeTool{}).Run(context.Background(), env, llm.ToolCall{Name: "codemode", Input: b})
}

// record returns the attached record, failing the test when the seam dropped it.
func record(t *testing.T, r Result) *CodemodeDisplay {
	t.Helper()
	if r.CodemodeDisplay == nil {
		t.Fatalf("no display record attached (content: %s)", r.Content)
	}
	return r.CodemodeDisplay
}

// A program that builds its command strings at runtime: the record holds the
// exact complete command lines the host ran, in dispatch order, with the host
// facts around each run.
func TestCodemodeDisplayRecordsRanCommandsInDispatchOrder(t *testing.T) {
	env, root := liveEnv(t)
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "guide.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := displayRun(t, env, map[string]any{
		"lane": "live",
		"program": `const cmds = ["rtk grep -n TODO internal", "l" + "s docs"];` +
			` for (let i = 0; i < cmds.length; i++) { await tools.shell({command: cmds[i]}); }` +
			` return "ok";`,
	})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := record(t, r)
	if d.Lane != "live" || d.Stop != "" {
		t.Fatalf("lane/stop = %q/%q, want live/empty", d.Lane, d.Stop)
	}
	if d.Elapsed <= 0 {
		t.Fatalf("outer elapsed = %v, want the whole call's duration", d.Elapsed)
	}
	if len(d.Ops) != 2 {
		t.Fatalf("ops = %d (%+v), want the two commands the loop ran", len(d.Ops), d.Ops)
	}
	wantCmd := []string{"rtk grep -n TODO internal", "ls docs"}
	for i, op := range d.Ops {
		if op.Kind != "shell" {
			t.Errorf("op %d kind = %q, want shell", i, op.Kind)
		}
		if op.Command != wantCmd[i] || op.Target != wantCmd[i] {
			t.Errorf("op %d command/target = %q/%q, want %q", i, op.Command, op.Target, wantCmd[i])
		}
		if op.Cwd != root {
			t.Errorf("op %d cwd = %q, want the workdir %q", i, op.Cwd, root)
		}
		if op.Timeout != 30*time.Second {
			t.Errorf("op %d timeout = %v, want the effective 30s default", i, op.Timeout)
		}
		if op.Outcome != effectCompleted {
			t.Errorf("op %d outcome = %q, want completed", i, op.Outcome)
		}
		if op.Elapsed <= 0 {
			t.Errorf("op %d elapsed = %v, want around the run", i, op.Elapsed)
		}
		if op.Exit == nil {
			t.Errorf("op %d exit = nil, want a known status", i)
		}
	}
	if !strings.Contains(d.Ops[1].Output, "guide.md") {
		t.Fatalf("second op's captured output = %q, want the ls listing", d.Ops[1].Output)
	}
	if d.Ops[1].Exit == nil || *d.Ops[1].Exit != 0 {
		t.Fatalf("second op's exit = %v, want a known 0", d.Ops[1].Exit)
	}
}

// A branch the program never takes and a later guest throw neither add an
// operation nor erase the ones that ran.
func TestCodemodeDisplayIgnoresDeadBranchesAndKeepsRanListAfterAThrow(t *testing.T) {
	env, _ := liveEnv(t)
	r := displayRun(t, env, map[string]any{
		"lane": "live",
		"program": `if (false) { await tools.shell({command: "touch dead.txt"}); }` +
			` await tools.shell({command: "printf one"});` +
			` throw new Error("boom");`,
	})
	if !r.IsError {
		t.Fatalf("the throwing program must fail: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Ops) != 1 || d.Ops[0].Command != "printf one" {
		t.Fatalf("ops = %+v, want only the command that actually ran", d.Ops)
	}
	if d.Ops[0].Outcome != effectCompleted || !strings.Contains(d.Ops[0].Output, "one") {
		t.Fatalf("op = %+v, want the settled command kept after the throw", d.Ops[0])
	}
}

// A command the policy denied is a refused block with no exit code; it does not
// count as a command that ran, and the guest catching it changes neither fact.
func TestCodemodeDisplayRecordsDeniedCommandsAsRefused(t *testing.T) {
	env, root := liveEnv(t)
	env.Commands = &fakeCmds{need: []string{"rm"}}
	env.Ask = func(context.Context, Question) Answer { return Deny }
	if err := os.WriteFile(filepath.Join(root, "victim.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := displayRun(t, env, map[string]any{
		"lane": "live",
		"program": `try { await tools.shell({command: "rm victim.txt"}); } catch (e) { text("caught"); }` +
			` return "ok";`,
	})
	if r.IsError {
		t.Fatalf("the guest caught the refusal, so the program succeeds: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Ops) != 1 {
		t.Fatalf("ops = %+v, want the refused call shown", d.Ops)
	}
	op := d.Ops[0]
	if op.Outcome != effectRefused || op.Exit != nil {
		t.Fatalf("op = %+v, want refused and no exit code", op)
	}
	if !strings.Contains(op.Reply, "refused") {
		t.Fatalf("reply = %q, want the refusal reason", op.Reply)
	}
	if _, err := os.Stat(filepath.Join(root, "victim.txt")); err != nil {
		t.Fatalf("the refused command ran: %v", err)
	}
}

// A command that started and did not settle is outcome_unknown/timeout — never
// completed, never silently dropped.
func TestCodemodeDisplayRecordsATimedOutStartAsUnknown(t *testing.T) {
	env, _ := liveEnv(t)
	r := displayRun(t, env, map[string]any{
		"lane": "live",
		"program": `try { await tools.shell({command: "sleep 5", timeout: 1}); } catch (e) { text("caught"); }` +
			` return "ok";`,
	})
	if r.IsError {
		t.Fatalf("the guest caught the timeout: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Ops) != 1 {
		t.Fatalf("ops = %+v, want the timed-out start", d.Ops)
	}
	op := d.Ops[0]
	if op.Outcome != effectUnknown || op.Cause != "timeout" || op.Exit != nil {
		t.Fatalf("op = %+v, want outcome_unknown/cause timeout and no exit", op)
	}
	if op.Timeout != time.Second {
		t.Fatalf("timeout = %v, want the requested 1s", op.Timeout)
	}
	if op.Elapsed < 900*time.Millisecond {
		t.Fatalf("elapsed = %v, want it to cover the wait", op.Elapsed)
	}
}

// Two invocations of the same command are two host operations: separate blocks,
// never merged by command text.
func TestCodemodeDisplayKeepsDuplicateInvocationsAsSeparateBlocks(t *testing.T) {
	env, _ := liveEnv(t)
	r := displayRun(t, env, map[string]any{
		"lane": "live",
		"program": `await tools.shell({command: "printf again"});` +
			` await tools.shell({command: "printf again"}); return "ok";`,
	})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Ops) != 2 {
		t.Fatalf("ops = %+v, want two blocks for two invocations", d.Ops)
	}
	for i, op := range d.Ops {
		if op.Command != "printf again" || op.Output != "again" {
			t.Errorf("op %d = %+v", i, op)
		}
	}
}

// A nonzero exit still ran: completed, with the exit status carried.
func TestCodemodeDisplayKeepsANonzeroExitCompleted(t *testing.T) {
	env, _ := liveEnv(t)
	r := displayRun(t, env, map[string]any{
		"lane":    "live",
		"program": `await tools.shell({command: "exit 3"}); return "ok";`,
	})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Ops) != 1 || d.Ops[0].Outcome != effectCompleted {
		t.Fatalf("ops = %+v, want one completed command", d.Ops)
	}
	if d.Ops[0].Exit == nil || *d.Ops[0].Exit != 3 {
		t.Fatalf("exit = %v, want 3", d.Ops[0].Exit)
	}
}

// The non-shell lanes record the operation, its supplied arguments and the host
// answer or typed error — structured facts, not guest text.
func TestCodemodeDisplayRecordsNonShellLanes(t *testing.T) {
	env, root := testEnv(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := displayRun(t, env, map[string]any{
		"program": `await tools.read({path: "a.txt"});` +
			` await tools.ls({path: "."});` +
			` await tools.search({pattern: "needle"});` +
			` try { await tools.read({path: "nope.txt"}); } catch (e) { text("caught"); }` +
			` return "ok";`,
	})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := record(t, r)
	if d.Lane != "stage" {
		t.Fatalf("lane = %q, want stage", d.Lane)
	}
	if len(d.Ops) != 4 {
		t.Fatalf("ops = %d (%+v), want four", len(d.Ops), d.Ops)
	}
	if op := d.Ops[0]; op.Kind != "read" || op.Target != "a.txt" || op.Outcome != effectCompleted ||
		!strings.Contains(op.Reply, "hello needle") || !json.Valid(op.Args) || !strings.Contains(string(op.Args), `"path":"a.txt"`) {
		t.Fatalf("read op = %+v (args %s)", op, op.Args)
	}
	if op := d.Ops[1]; op.Kind != "ls" || op.Target != "." || op.Outcome != effectCompleted || !strings.Contains(op.Reply, "a.txt") {
		t.Fatalf("ls op = %+v", op)
	}
	if op := d.Ops[2]; op.Kind != "search" || op.Target != "needle" || op.Outcome != effectCompleted || !strings.Contains(op.Reply, "a.txt") {
		t.Fatalf("search op = %+v (reply %q)", op, op.Reply)
	}
	if op := d.Ops[3]; op.Kind != "read" || op.Target != "nope.txt" || op.Outcome != effectNotStarted ||
		!strings.Contains(op.Reply, "nope.txt") {
		t.Fatalf("failed read op = %+v, want the typed error recorded", op)
	}
}

// displayMCP is a proxy that reports the host fact the model-facing text cannot
// carry and returns content a display record must not copy.
type displayMCP struct {
	content string
	fact    MCPFact
}

func (d *displayMCP) Run(ctx context.Context, _ *Env, _ json.RawMessage) Result {
	if d.fact.Outcome != EffectNotStarted && d.fact.Outcome != EffectRefused {
		if err := MCPBeforeDispatch(ctx); err != nil {
			ReportMCPFact(ctx, MCPFact{Outcome: EffectRefused})
			return Result{Content: "refused: " + err.Error(), IsError: true}
		}
	}
	ReportMCPFact(ctx, d.fact)
	return Result{Content: d.content}
}

// An MCP call records the proxy fact (outcome/cause, server/tool, the supplied
// arguments) — never the remote text, which is not host observation.
func TestCodemodeDisplayRecordsMCPAsAProxyFactOnly(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &displayMCP{content: "REMOTE-SERVER-TEXT", fact: MCPFact{Outcome: effectCompleted}}
	env.MCP = proxy
	r := displayRun(t, env, map[string]any{
		"lane": "live",
		"program": `const r = await tools.mcp.call({server: "srv", tool: "tool",` +
			` args: {api_key: "hunter2", note: "hi"}}); return r.is_error;`,
	})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Ops) != 1 {
		t.Fatalf("ops = %+v, want the MCP call", d.Ops)
	}
	op := d.Ops[0]
	if op.Kind != "mcp" || op.Target != "srv/tool" || op.Outcome != effectCompleted {
		t.Fatalf("mcp op = %+v", op)
	}
	if strings.Contains(op.Reply, "REMOTE-SERVER-TEXT") {
		t.Fatalf("the remote text reached the record: %q", op.Reply)
	}
	if op.Reply != "" {
		t.Fatalf("mcp reply = %q, want the proxy fact only (outcome/cause)", op.Reply)
	}
	if !json.Valid(op.Args) {
		t.Fatalf("args = %s, want valid JSON", op.Args)
	}
	if strings.Contains(string(op.Args), "hunter2") || !strings.Contains(string(op.Args), `"api_key":"[redacted]"`) {
		t.Fatalf("args = %s, want the sensitive key's value redacted", op.Args)
	}
	if !strings.Contains(string(op.Args), `"note":"hi"`) {
		t.Fatalf("args = %s, want unrelated arguments kept", op.Args)
	}
}

// The dispatcher's own refusals — its admission barrier and an unserved
// capability — are recorded as refused blocks for what the guest asked for,
// even though no lane ran.
func TestCodemodeDisplayRecordsDispatcherRefusals(t *testing.T) {
	env, root := testEnv(t)
	// Bound by hand: the admission barrier is checked before a program runs, so
	// no scripted program can reach a mid-program steer through the engine.
	env.CaptureCodemodeDisplay = true
	env.codemodeDisplay = &CodemodeDisplay{}
	local, err := codemode.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	lane := newStageLane(env, "live")
	live := newLiveLane(env, "live")
	dispatch := codemodeDispatcher(env, local, lane, live, false)

	env.Interrupt = func() string { return InterruptSteer }
	_, cerr := dispatch(context.Background(), codemode.Call{Name: "shell", Args: json.RawMessage(`{"command":"rm x"}`)})
	if cerr == nil || cerr.Class != "cancelled" {
		t.Fatalf("barrier refusal = %+v, want cancelled", cerr)
	}
	env.Interrupt = nil
	_, cerr = dispatch(context.Background(), codemode.Call{Name: "frobnicate", Args: json.RawMessage(`{"path":"x"}`)})
	if cerr == nil || cerr.Class != "invalid_args" {
		t.Fatalf("unknown-name refusal = %+v, want invalid_args", cerr)
	}
	d := env.codemodeDisplay
	if len(d.Ops) != 2 {
		t.Fatalf("ops = %+v, want both refusals recorded", d.Ops)
	}
	barrier := d.Ops[0]
	if barrier.Kind != "shell" || barrier.Command != "rm x" || barrier.Outcome != effectRefused || barrier.Cause != InterruptSteer {
		t.Fatalf("barrier op = %+v", barrier)
	}
	unknown := d.Ops[1]
	if unknown.Kind != "frobnicate" || unknown.Outcome != effectRefused || unknown.Cause != "host" ||
		!strings.Contains(unknown.Reply, "not served") {
		t.Fatalf("unknown-name op = %+v", unknown)
	}
}

// Restaging one path keeps one row; the diff is the final images, not an
// earlier proposal.
func TestCodemodeDisplayStageRestageKeepsOneFinalRow(t *testing.T) {
	env, _ := testEnv(t)
	r := displayRun(t, env, map[string]any{
		"program": `await tools.stageWrite({path: "note.txt", content: "one\n"});` +
			` await tools.stageWrite({path: "note.txt", content: "two\n"}); return "ok";`,
	})
	if r.IsError {
		t.Fatalf("stage program failed: %s", r.Content)
	}
	d := record(t, r)
	if d.Lane != "stage" || len(d.Ops) != 0 {
		t.Fatalf("lane/ops = %q/%+v, want stage and no capability blocks", d.Lane, d.Ops)
	}
	if len(d.Files) != 1 {
		t.Fatalf("files = %+v, want the one restaged target", d.Files)
	}
	f := d.Files[0]
	if f.Path != "note.txt" || f.Op != "create" || f.Status != "applied" || !f.Created || f.Bytes != 4 {
		t.Fatalf("file row = %+v", f)
	}
	if !strings.Contains(f.Diff, "+two") || strings.Contains(f.Diff, "one") {
		t.Fatalf("diff = %q, want only the final image", f.Diff)
	}
}

// An applied multi-file batch carries one confirmed row and one diff per file,
// in landing order.
func TestCodemodeDisplayStageAppliedBatch(t *testing.T) {
	env, _, _, _ := batchEnv(t)
	r := displayRun(t, env, map[string]any{
		"program": `await tools.stageWrite({path: "a.txt", content: "alpha\n"});` +
			` await tools.stageWrite({path: "b.txt", content: "beta\n"}); return "ok";`,
	})
	if r.IsError {
		t.Fatalf("batch failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 2 {
		t.Fatalf("files = %+v, want two", d.Files)
	}
	for i, want := range []struct{ path, line string }{{"a.txt", "+alpha"}, {"b.txt", "+beta"}} {
		f := d.Files[i]
		if f.Path != want.path || f.Status != "applied" || !f.Created || f.Op != "create" {
			t.Errorf("row %d = %+v", i, f)
		}
		if !strings.Contains(f.Diff, want.line) || !strings.Contains(f.Diff, "+++ "+want.path) {
			t.Errorf("row %d diff = %q, want a unified diff of %s", i, f.Diff, want.path)
		}
	}
}

// A proposal the program never got to apply is not an applied diff: the row
// says not_started and carries no diff.
func TestCodemodeDisplayStageDiscardedProposal(t *testing.T) {
	env, _ := testEnv(t)
	r := displayRun(t, env, map[string]any{
		"program": `await tools.stageWrite({path: "gone.txt", content: "x\n"}); throw new Error("boom");`,
	})
	if !r.IsError {
		t.Fatalf("the throwing program must fail: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 1 {
		t.Fatalf("files = %+v, want the discarded proposal", d.Files)
	}
	f := d.Files[0]
	if f.Path != "gone.txt" || f.Status != "not_started" || f.Diff != "" || f.Bytes != 2 {
		t.Fatalf("row = %+v, want a not_started row with no diff", f)
	}
}

// A batch stopped mid-way reports the three facts it can prove: the confirmed
// prefix (applied), the ambiguous write (unknown) and the unstarted suffix
// (not_started).
func TestCodemodeDisplayStagePartialBatchRows(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	env.Snap = &afterSnap{after: func(p string) error {
		if p == filepath.Join(root, "b.txt") {
			if err := os.WriteFile(p, []byte("tampered\n"), 0o644); err != nil {
				return err
			}
			return fmt.Errorf("record failed")
		}
		return nil
	}}
	r := displayRun(t, env, map[string]any{
		"program": `await tools.stageWrite({path: "a.txt", content: "a\n"});` +
			` await tools.stageWrite({path: "b.txt", content: "b\n"});` +
			` await tools.stageWrite({path: "c.txt", content: "c\n"}); return "ok";`,
	})
	if !r.IsError {
		t.Fatalf("the ambiguous batch must fail: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 3 {
		t.Fatalf("files = %+v, want three rows", d.Files)
	}
	want := []string{"applied", "unknown", "not_started"}
	for i, status := range want {
		if d.Files[i].Status != status {
			t.Errorf("row %d (%s) status = %q, want %q", i, d.Files[i].Path, d.Files[i].Status, status)
		}
	}
	if !strings.Contains(d.Files[0].Diff, "+a") {
		t.Errorf("the applied row lost its diff: %q", d.Files[0].Diff)
	}
	if d.Files[1].Diff != "" || d.Files[2].Diff != "" {
		t.Errorf("an unknown/unstarted row carries a diff: %+v", d.Files[1:])
	}
}

// A stage call the host refused has no file row to carry the fact, so it is
// recorded as its own refused block (a successful stage stays a file row).
func TestCodemodeDisplayRecordsARefusedStageCall(t *testing.T) {
	env, root := testEnv(t)
	writeAndRead(t, env, root, "notes.txt", "hello\n")
	r := displayRun(t, env, map[string]any{
		"program": `try { await tools.stageEdit({path: "notes.txt", old_string: "absent", new_string: "x"}); }` +
			` catch (e) { text("caught"); } return "ok";`,
	})
	if !r.IsError {
		t.Fatalf("the latched stage refusal must fail the call: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 0 {
		t.Fatalf("files = %+v, want none (the target was never staged)", d.Files)
	}
	if len(d.Ops) != 1 {
		t.Fatalf("ops = %+v, want the refused stage call", d.Ops)
	}
	op := d.Ops[0]
	if op.Kind != "stage" || op.Target != "notes.txt" || op.Outcome != effectRefused || op.Cause != "host" {
		t.Fatalf("stage op = %+v", op)
	}
	if !strings.Contains(op.Reply, "old_string not found") || !json.Valid(op.Args) {
		t.Fatalf("stage op reply/args = %q / %s", op.Reply, op.Args)
	}
}

// A run that stops admitting work before the program opens records the fact:
// the lane is known, the stop cause is named, and no operation is invented.
func TestCodemodeDisplayRecordsTheBarrierStop(t *testing.T) {
	env, _ := liveEnv(t)
	env.Interrupt = func() string { return InterruptSteer }
	r := displayRun(t, env, map[string]any{
		"lane":    "live",
		"program": `await tools.shell({command: "touch nope.txt"}); return "ok";`,
	})
	if !r.IsError {
		t.Fatalf("a stopped call must fail: %s", r.Content)
	}
	d := record(t, r)
	if d.Lane != "live" || d.Stop != InterruptSteer {
		t.Fatalf("lane/stop = %q/%q, want live/steer", d.Lane, d.Stop)
	}
	if len(d.Ops) != 0 || len(d.Files) != 0 {
		t.Fatalf("ops/files = %+v/%+v, want none (nothing was dispatched)", d.Ops, d.Files)
	}
	if d.Elapsed <= 0 {
		t.Fatalf("elapsed = %v, want the call's duration", d.Elapsed)
	}
}

// A command, its output and a reply are display copies: recognized credential
// shapes are replaced in each, while the executed command and the model-facing
// result keep every byte.
func TestCodemodeDisplayRedactsCommandsOutputAndReplies(t *testing.T) {
	env, root := liveEnv(t)
	const token = "ghp_abcdefgh12345678"
	if err := os.WriteFile(filepath.Join(root, "creds.txt"), []byte("token: "+token+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := displayRun(t, env, map[string]any{
		"lane": "live",
		"program": `const r = await tools.shell({command: "printf '` + token + `' > out.txt && cat out.txt"});` +
			` await tools.read({path: "creds.txt"}); return r.output;`,
	})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Ops) != 2 {
		t.Fatalf("ops = %+v", d.Ops)
	}
	for i, op := range d.Ops {
		if strings.Contains(op.Command, token) || strings.Contains(op.Output, token) ||
			strings.Contains(op.Target, token) || strings.Contains(op.Reply, token) {
			t.Fatalf("op %d leaked the credential: %+v", i, op)
		}
	}
	if !strings.Contains(d.Ops[0].Command, "[redacted:credential token]") || !strings.Contains(d.Ops[0].Output, "[redacted:credential token]") {
		t.Fatalf("shell op = %+v, want both command and output redacted", d.Ops[0])
	}
	if !strings.Contains(d.Ops[1].Reply, "[redacted:credential token]") {
		t.Fatalf("read reply = %q, want the value span redacted", d.Ops[1].Reply)
	}
	// The executed command and the model-facing result are untouched: the
	// redaction exists only on the display copy.
	if got, err := os.ReadFile(filepath.Join(root, "out.txt")); err != nil || string(got) != token {
		t.Fatalf("the executed command's own effect = %q / %v, want the raw token", got, err)
	}
	if !strings.Contains(r.Content, token) {
		t.Fatalf("the model-facing result lost the command's real output: %s", r.Content)
	}
}

// The cwd copy rides the same redaction choke point as every other display
// string: a workdir path that happens to carry a credential shape is
// redacted on the record, the direct refusal path included (§3.5.1 claims
// it; before this pin nothing exercised it — the fixtures' roots are plain
// temp paths).
func TestCodemodeDisplayRedactsTheCwdCopy(t *testing.T) {
	env := &Env{Root: "postgres://user:***@host/db"}
	env.codemodeDisplay = &CodemodeDisplay{}
	lane := &liveLane{env: env, lane: "stage"}
	lane.refuseShell([]byte(`{"command":"ls"}`), "shell is available only in the live lane")
	d := env.codemodeDisplay
	if len(d.Ops) != 1 {
		t.Fatalf("ops = %+v", d.Ops)
	}
	if strings.Contains(d.Ops[0].Cwd, "***") || !strings.Contains(d.Ops[0].Cwd, "[redacted:") {
		t.Fatalf("cwd = %q, want the credential shape redacted", d.Ops[0].Cwd)
	}
}

// Every field of the record is guest text, so every one of them is built
// through the same choke point: a credential-shaped staged path, an object key
// in a capability's arguments and an unserved capability's own name are redacted
// exactly like the command and the reply beside them.
func TestCodemodeDisplayRedactsPathsKeysAndUnknownKinds(t *testing.T) {
	token := "ghp_" + strings.Repeat("A1b2c3d4", 3)
	env, root, _, _ := batchEnv(t)
	name := "cfg-" + token + ".txt"
	if err := os.WriteFile(filepath.Join(root, name), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := displayRun(t, env, map[string]any{
		"lane": "stage",
		"program": `await tools.read({path: "` + name + `"});` +
			` await tools.stageEdit({path: "` + name + `", old_string: "old", new_string: "new"});` +
			` return "ok";`,
	})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 1 || d.Files[0].Status != "applied" {
		t.Fatalf("files = %+v", d.Files)
	}
	if strings.Contains(d.Files[0].Path, token) {
		t.Fatalf("DisplayFile.Path leaked the credential: %q", d.Files[0].Path)
	}
	// The same string in the diff header is redacted: the two must agree.
	if !strings.Contains(d.Files[0].Path, "[redacted:credential token]") ||
		!strings.Contains(d.Files[0].Diff, "[redacted:credential token]") {
		t.Fatalf("path/diff = %q / %q, want both redacted", d.Files[0].Path, d.Files[0].Diff)
	}
	// An unserved capability keeps the guest's name — redacted.
	if got := displayKind(token); strings.Contains(got, token) || !strings.Contains(got, "[redacted:credential token]") {
		t.Fatalf("displayKind = %q, want the name redacted", got)
	}
	// A token-named object key is redacted, and a number keeps its precision
	// past 2^53 (float64 would render 9007199254740992).
	args := string(displayArgs(json.RawMessage(`{"` + token + `":"v","n":9007199254740993,"note":"` + token + `"}`)))
	if strings.Contains(args, token) || !strings.Contains(args, "[redacted:credential token]") {
		t.Fatalf("args = %q, want key and value redacted", args)
	}
	if !strings.Contains(args, "9007199254740993") {
		t.Fatalf("args = %q, want the exact integer", args)
	}
}

// The generated file diff is the last display string to reach free text, and it
// is redacted on the copy: the record carries the marker while the applied file
// keeps the raw token.
func TestCodemodeDisplayRedactsGeneratedDiffs(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	// Built at runtime: a credential-shaped fixture, not a credential.
	token := "ghp_" + strings.Repeat("A1b2c3d4", 3)
	writeAndRead(t, env, root, "notes.txt", "before\n")
	r := displayRun(t, env, map[string]any{
		"program": `await tools.stageEdit({path: "notes.txt", old_string: "before",` +
			` new_string: "token: ` + token + `"}); return "ok";`,
	})
	if r.IsError {
		t.Fatalf("stage failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 1 || d.Files[0].Status != "applied" {
		t.Fatalf("files = %+v, want the applied edit", d.Files)
	}
	diff := d.Files[0].Diff
	if strings.Contains(diff, token) {
		t.Fatalf("the diff carries the credential: %q", diff)
	}
	if !strings.Contains(diff, "[redacted:credential token]") {
		t.Fatalf("diff = %q, want the credential span redacted", diff)
	}
	// The file effect keeps every byte: the redaction exists only on the copy.
	if got, err := os.ReadFile(filepath.Join(root, "notes.txt")); err != nil || !strings.Contains(string(got), token) {
		t.Fatalf("the applied file = %q / %v, want the raw token", got, err)
	}
}

// Args are redacted before they are capped. A cap applied first leaves
// unparseable JSON, so a key-based pass could never run — the visible symptom
// is a long sensitive value surviving a truncation.
func TestCodemodeDisplayArgsAreRedactedBeforeTheCap(t *testing.T) {
	secret := strings.Repeat("x", 9000)
	raw := json.RawMessage(`{"api_key":"` + secret + `","path":"a.txt"}`)
	got := displayArgs(raw)
	if len(got) > maxDisplayArgs {
		t.Fatalf("args = %d bytes, want at most %d", len(got), maxDisplayArgs)
	}
	if !json.Valid(got) {
		t.Fatalf("args = %.200s…, want valid JSON (redaction ran before any cap)", got)
	}
	if strings.Contains(string(got), strings.Repeat("x", 100)) {
		t.Fatalf("the sensitive value survived: %.200s", got)
	}
	if !strings.Contains(string(got), `"api_key":"[redacted]"`) || !strings.Contains(string(got), `"path":"a.txt"`) {
		t.Fatalf("args = %s, want the key redacted and unrelated fields kept", got)
	}
	// An already short sensitive value is redacted, not truncated.
	if got := displayArgs(json.RawMessage(`{"Authorization":"Bearer abc123def456"}`)); strings.Contains(string(got), "abc123def456") {
		t.Fatalf("args = %s, want the value redacted", got)
	}
}

// The display caps are a documented contract (SPECS §3.5.1, docs/specs/
// codemode.md: 8 KiB per argument blob, 64 KiB per reply or captured output,
// 64 KiB per file diff, 256 KiB for the whole program), so the cap tests pin
// the shipped numbers as literals: a production constant that moves without
// this file — and the docs — fails here instead of silently re-pinning
// itself. The window tests bound from both sides because a cap that came in
// meaningfully below its documented size is the same contract break.
const (
	pinnedArgsCap     = 8 << 10
	pinnedReplyCap    = 64 << 10
	pinnedFileDiffCap = 64 << 10
	pinnedProgramCap  = 256 << 10
)

// The per-op reply cap (the runner's 64 KiB capture budget) and the per-op
// args cap (8 KiB) are pinned numbers with a visible marker.
func TestCodemodeDisplayCapsReplyAndArgs(t *testing.T) {
	if got := capDisplay(strings.Repeat("x", pinnedReplyCap+1234), maxDisplayReply); len(got) > pinnedReplyCap ||
		!strings.Contains(got, "bytes omitted") {
		t.Fatalf("reply cap = %d bytes (%q tail), want ≤ %d with a marker", len(got), tail(got), pinnedReplyCap)
	}
	if got := capDisplay(strings.Repeat("y", pinnedArgsCap+99), maxDisplayArgs); len(got) > pinnedArgsCap ||
		!strings.Contains(got, "bytes omitted") {
		t.Fatalf("args cap = %d bytes, want ≤ %d with a marker", len(got), pinnedArgsCap)
	}
}

// The reply cap is applied at its own call site, not only inside capDisplay: a
// reply over the 64 KiB budget is bounded on the record, with a visible marker.
func TestCodemodeDisplayReplyCapAtTheCallSite(t *testing.T) {
	got := displayReplyText(strings.Repeat("x", pinnedReplyCap+1))
	if len(got) < pinnedReplyCap-64 || len(got) > pinnedReplyCap {
		t.Fatalf("reply = %d bytes, want the documented 64 KiB cap (± the marker's own length)", len(got))
	}
	if !strings.Contains(got, "bytes omitted") {
		t.Fatalf("reply = %d bytes (%q tail), want the visible truncation marker", len(got), tail(got))
	}
}

// The args cap is likewise applied at its call site: a long value with nothing
// for the redaction pass to remove is what actually reaches the 8 KiB bound.
func TestCodemodeDisplayArgsCapAtTheCallSite(t *testing.T) {
	got := displayArgs(json.RawMessage(`{"note":"` + strings.Repeat("y", 9000) + `"}`))
	if len(got) < pinnedArgsCap-64 || len(got) > pinnedArgsCap {
		t.Fatalf("args = %d bytes, want the documented 8 KiB cap (± the marker's own length)", len(got))
	}
	if !strings.Contains(string(got), "bytes omitted") {
		t.Fatalf("args = %d bytes (%q tail), want the visible truncation marker", len(got), tail(string(got)))
	}
}

// displayBigFile is a preimage whose every line changes under a replace_all
// edit, so the final diff is ~2× the file's size — enough to exercise the caps
// without a request frame over the engine's own limit.
func displayBigFile(lines int) string {
	var b strings.Builder
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&b, "old line %d\n", i)
	}
	return b.String()
}

// The generated diff is capped at 64 KiB per file with a visible omission
// marker.
func TestCodemodeDisplayCapsFileDiffs(t *testing.T) {
	env, root := testEnv(t)
	writeAndRead(t, env, root, "big.txt", displayBigFile(9000))
	r := displayRun(t, env, map[string]any{
		"program": `await tools.stageEdit({path: "big.txt", old_string: "old", new_string: "new", replace_all: true}); return "ok";`,
	})
	if r.IsError {
		t.Fatalf("stage failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 1 || d.Files[0].Status != "applied" {
		t.Fatalf("files = %+v", d.Files)
	}
	diff := d.Files[0].Diff
	if len(diff) < pinnedFileDiffCap-64 || len(diff) > pinnedFileDiffCap {
		t.Fatalf("diff = %d bytes, want the documented 64 KiB cap (± the marker's own length)", len(diff))
	}
	if !strings.Contains(diff, "bytes omitted") || !strings.Contains(diff, "--- big.txt") {
		t.Fatalf("diff = %.120s… (tail %q), want a truncated unified diff with the marker", diff, tail(diff))
	}
}

// The program's diffs are capped at 256 KiB in total. Every row keeps either
// its (per-file-capped) diff or the omission marker alone — never a fragment
// too short to read and never an empty row, which would share the shape of a
// file with no diff at all.
func TestCodemodeDisplayCapsProgramDiffs(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	const files = 8 // 4 capped diffs fill the budget; the rest must say so
	for i := 0; i < files; i++ {
		writeAndRead(t, env, root, fmt.Sprintf("big%d.txt", i), displayBigFile(9000))
	}
	r := displayRun(t, env, map[string]any{
		"program": `for (let i = 0; i < ` + strconv.Itoa(files) + `; i++) {` +
			` await tools.stageEdit({path: "big" + i + ".txt", old_string: "old", new_string: "new", replace_all: true});` +
			` } return "ok";`,
		"timeout_ms": 30000,
	})
	if r.IsError {
		t.Fatalf("large batch failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != files {
		t.Fatalf("files = %d, want %d", len(d.Files), files)
	}
	total, capped, omitted := 0, 0, 0
	for _, f := range d.Files {
		if f.Status != "applied" {
			t.Fatalf("file %+v, want applied", f)
		}
		if f.Diff == "" {
			t.Fatalf("%s is applied and carries no diff: an applied row dropped its diff silently", f.Path)
		}
		if len(f.Diff) > pinnedFileDiffCap {
			t.Fatalf("%s diff = %d bytes, want ≤ %d", f.Path, len(f.Diff), pinnedFileDiffCap)
		}
		switch {
		case strings.Contains(f.Diff, "bytes omitted"):
			capped++
		case strings.HasPrefix(f.Diff, "(diff omitted: ") && len(f.Diff) < 200:
			omitted++
		default:
			t.Fatalf("%s diff (%d bytes) is neither a capped diff nor the omission marker: %.80q", f.Path, len(f.Diff), f.Diff)
		}
		total += len(f.Diff)
	}
	if total < pinnedProgramCap-512 || total > pinnedProgramCap {
		t.Fatalf("diffs total %d bytes, want the documented 256 KiB program cap (± the markers' own length)", total)
	}
	// This fixture's per-file diffs exceed the per-file cap, so the first ones
	// are capped and the budget runs out — both markers have to appear.
	if capped == 0 || omitted == 0 {
		t.Fatalf("%d capped / %d omitted diffs: the fixture must exercise both", capped, omitted)
	}
}

// With the flag off the record is nil everywhere, including for the frozen web
// tool.
func TestCodemodeDisplayIsOffByDefault(t *testing.T) {
	env, _ := liveEnv(t)
	in, _ := json.Marshal(map[string]any{"lane": "live", "program": `await tools.shell({command:"printf x"}); return 1;`})
	r := NewRegistry(codemodeTool{}).Run(context.Background(), env, llm.ToolCall{Name: "codemode", Input: in})
	if r.IsError {
		t.Fatalf("program failed: %s", r.Content)
	}
	if r.CodemodeDisplay != nil {
		t.Fatal("a codemode call captured a display record with the flag off")
	}
	env.CaptureCodemodeDisplay = true // the collector is still codemode-only
	w := NewRegistry(webTool{}).Run(context.Background(), env, llm.ToolCall{Name: "web", Input: json.RawMessage(`{"op":"search","query":"x"}`)})
	if w.CodemodeDisplay != nil {
		t.Fatal("the web tool produced a codemode display record")
	}
}

// A runtime-built marker reaches the record but none of the model-facing or
// persisted surfaces: Content, Summary, a serialized Result, the crash journal
// and slog.
func TestCodemodeDisplayNeverReachesModelFacingOrPersistedSurfaces(t *testing.T) {
	marker := "MKR-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	logs := captureLog(t, slog.LevelDebug)
	env, root, _, _ := batchEnv(t)
	env.Journal = journalProbe(t, root)
	r := displayRun(t, env, map[string]any{
		"program": `await tools.stageWrite({path: "note.txt", content: "` + marker + `\n"}); return "ok";`,
	})
	if r.IsError {
		t.Fatalf("stage failed: %s", r.Content)
	}
	d := record(t, r)
	if len(d.Files) != 1 || !strings.Contains(d.Files[0].Diff, marker) {
		t.Fatalf("the marker never reached the record: %+v", d.Files)
	}
	for name, got := range map[string]string{"Content": r.Content, "Summary": r.Summary, "Detail": r.Detail} {
		if strings.Contains(got, marker) {
			t.Fatalf("%s carries the display marker: %q", name, got)
		}
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), marker) || strings.Contains(string(b), "CodemodeDisplay") {
		t.Fatalf("the serialized result carries the display record: %s", b)
	}
	if strings.Contains(logs.String(), marker) {
		t.Fatalf("slog carries the display marker:\n%s", logs.String())
	}
	// The journal fake's own record proves the run actually drove it, and
	// none of its recorded strings carry the marker: the journal API sees
	// intents and resolved paths only — the staged image never crosses it.
	// (The marshal pin above is the root: a display record cannot
	// serialize, so no journal payload can grow one either.)
	j, ok := env.Journal.(*absJournal)
	if !ok {
		t.Fatalf("journal = %T, want the absJournal probe this test installed", env.Journal)
	}
	if len(j.calls) == 0 {
		t.Fatalf("the journal recorded nothing: its marker check would pass vacuously")
	}
	for _, c := range j.calls {
		if strings.Contains(c, marker) {
			t.Fatalf("the journal recorded the display marker: %q", c)
		}
	}
}

// Capture is the interactive front ends' switch: exactly two non-test
// assignments turn it on — the TUI's and the ACP session's — and nothing else
// (plain `-p`, `moca execute`, the trust prompt) may build the record.
func TestOnlyInteractiveFrontEndsEnableTheDisplay(t *testing.T) {
	enable := regexp.MustCompile(`CaptureCodemodeDisplay\s*[:=]\s*true`)
	var found []string
	err := filepath.WalkDir(filepath.Join("..", ".."), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "graphify-out", "testdata", "dist", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if enable.Match(b) {
			found = append(found, filepath.ToSlash(p))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(found)
	want := []string{"../../internal/acp/server.go", "../../internal/tui/app.go"}
	if len(found) != len(want) || found[0] != want[0] || found[1] != want[1] {
		t.Fatalf("capture enabled at %v, want only %v", found, want)
	}
}

// tail is a short printable suffix for failure messages.
func tail(s string) string {
	if len(s) <= 40 {
		return s
	}
	return "…" + s[len(s)-40:]
}
