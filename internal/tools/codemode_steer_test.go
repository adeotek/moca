//go:build !windows

package tools

// This suite's live lane runs real POSIX shell commands (`rm`, `touch`,
// `sleep`), so the file is POSIX-shaped; cross-vetting on windows needs it
// out.
//
// The admission barrier inside a codemode program (§4.2, P3b-2): a queued
// steering message or a cancellation stops every nested admission — before the
// next capability call, before a command's dispatch once its question is
// answered, before the aggregate file question, after that answer, and before
// each file commit — and the result is one factual stop carrying the effects
// that already happened and the batch rows that did not. Hermetic: the real
// reactor, real files under t.TempDir, no network.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/llm"
)

// barrier is a test-owned admission barrier: closed(cause) makes every later
// Interrupted call report that cause, which is exactly the shape the agent's
// steering queue presents to a running program.
type barrier struct {
	mu    sync.Mutex
	cause string
}

func (b *barrier) get() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cause
}

func (b *barrier) close(cause string) {
	b.mu.Lock()
	b.cause = cause
	b.mu.Unlock()
}

// stageRunCtx is stageRun with the caller's context (a cancelled run).
func stageRunCtx(t *testing.T, ctx context.Context, env *Env, program string) Result {
	t.Helper()
	b, err := json.Marshal(map[string]any{"program": program})
	if err != nil {
		t.Fatal(err)
	}
	return codemodeTool{}.Run(ctx, env, b)
}

// barrierResult is the stop envelope's fields these tests assert.
type barrierResult struct {
	Version   int             `json:"version"`
	Status    string          `json:"status"`
	Class     string          `json:"class"`
	Message   string          `json:"message"`
	Stop      string          `json:"stop"`
	Value     json.RawMessage `json:"value"`
	Text      []string        `json:"text"`
	Discarded int             `json:"discarded"`
	Effects   []effectRow     `json:"effects"`
	Batch     *stageBatch     `json:"batch"`
}

func decodeBarrier(t *testing.T, r Result) barrierResult {
	t.Helper()
	var out barrierResult
	if err := json.Unmarshal([]byte(r.Content), &out); err != nil {
		t.Fatalf("result is not the documented JSON: %v (%s)", err, r.Content)
	}
	return out
}

// A steer queued while a command's permission question was open stops the
// command before it starts — an answer does not outlive the run it was asked
// for — and the row says refused, never completed.
func TestSteerDuringACommandQuestionStopsItBeforeItStarts(t *testing.T) {
	env, root := liveEnv(t)
	b := &barrier{}
	env.Interrupt = b.get
	env.Commands = &fakeCmds{need: []string{"rm"}}
	var asked int
	env.Ask = func(ctx context.Context, q Question) Answer {
		asked++
		b.close(InterruptSteer) // the user types while the question is open
		return AllowOnce
	}
	if err := os.WriteFile(filepath.Join(root, "victim.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := liveRun(t, env, `await tools.shell({command:"rm victim.txt"}); return "ran";`)
	if !r.IsError {
		t.Fatalf("a stopped program must fail the call: %s", r.Content)
	}
	out := decodeBarrier(t, r)
	if out.Status != "stopped" || out.Class != "cancelled" || out.Stop != InterruptSteer {
		t.Fatalf("envelope = %+v, want status stopped / class cancelled / stop steer", out)
	}
	if asked != 1 {
		t.Fatalf("questions = %d, want the one ordinary question", asked)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectRefused || out.Effects[0].Cause != InterruptSteer {
		t.Fatalf("effects = %+v, want one refused row with cause steer", out.Effects)
	}
	if _, err := os.Stat(filepath.Join(root, "victim.txt")); err != nil {
		t.Fatalf("a command refused after the steer ran: %v", err)
	}
	if len(env.Executed) != 0 {
		t.Fatalf("a command that never ran became evidence: %v", env.Executed)
	}
	if !strings.Contains(out.Message, "user sent a message") {
		t.Fatalf("the stop must name the cause: %q", out.Message)
	}
}

// A steer that arrives while a command is already running settles that command
// (its row is completed, the file it wrote stays) and stops the next call — an
// admitted effect is never un-run, and the program's result reports both facts.
func TestSteerAfterASettledEffectKeepsItsRowAndStopsTheNextCall(t *testing.T) {
	env, root := liveEnv(t)
	b := &barrier{}
	env.Interrupt = b.get
	env.Commands = &fakeCmds{}
	go func() {
		for i := 0; i < 400; i++ {
			if _, err := os.Stat(filepath.Join(root, "started")); err == nil {
				b.close(InterruptSteer)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	r := liveRun(t, env, `await tools.shell({command:"touch started && sleep 0.4"});`+
		` await tools.shell({command:"echo nope > two.txt"}); return "unreachable";`)
	if !r.IsError {
		t.Fatalf("a stopped program must fail the call: %s", r.Content)
	}
	out := decodeBarrier(t, r)
	if out.Stop != InterruptSteer || out.Status != "stopped" {
		t.Fatalf("envelope = %+v", out)
	}
	if len(out.Effects) != 1 || out.Effects[0].Outcome != effectCompleted {
		t.Fatalf("effects = %+v, want the settled command completed and the refused call unlisted", out.Effects)
	}
	if _, err := os.Stat(filepath.Join(root, "started")); err != nil {
		t.Fatalf("the settled command's file effect was undone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "two.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a call refused by the barrier ran: %v", err)
	}
	if len(env.Executed) == 0 || !strings.Contains(strings.Join(env.Executed, " "), "touch started") {
		t.Fatalf("executed evidence = %v, want the command that ran", env.Executed)
	}
	for _, e := range env.Executed {
		if strings.Contains(e, "echo nope") {
			t.Fatalf("a refused call became executed evidence: %v", env.Executed)
		}
	}
}

// The barrier is checked before the aggregate file question: a run that was
// already steered asks nobody, and every staged row stays not_started.
func TestSteerBeforeTheAggregateQuestionAsksNothing(t *testing.T) {
	env, root, rec, _ := batchEnv(t)
	lane := stageLaneFor(env)
	for _, name := range []string{"a.txt", "b.txt"} {
		if v, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": name, "content": name + "\n"})); cerr != nil {
			t.Fatalf("stage %s: %s", name, cerr.Message)
		} else if v == nil {
			t.Fatalf("stage %s returned no value", name)
		}
	}
	b := &barrier{cause: InterruptSteer}
	env.Interrupt = b.get
	applied, batch, cerr := lane.apply(context.Background())
	if cerr == nil || cerr.Class != "cancelled" {
		t.Fatalf("apply must refuse with cancelled: %+v", cerr)
	}
	if applied != nil {
		t.Fatalf("applied = %+v, want none", applied)
	}
	if rec.n != 0 {
		t.Fatalf("questions = %d, want none after the barrier closed", rec.n)
	}
	if batch == nil || batch.Outcome != batchDiscarded || batch.Staged != 2 || batch.Discarded != 2 {
		t.Fatalf("batch = %+v, want discarded 2 of 2", batch)
	}
	for _, row := range batch.Targets {
		if row.Status != rowNotStarted {
			t.Fatalf("row %s = %s, want not_started", row.Path, row.Status)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a steered batch wrote a.txt: %v", err)
	}
	if !strings.Contains(cerr.Message, "user sent a message") || !strings.Contains(cerr.Message, "nothing was written") {
		t.Fatalf("message = %q", cerr.Message)
	}
}

// A message that arrives while the question is open does not outlive the
// answer: the whole set is re-checked and nothing is written, through the
// tool's own envelope so the model sees the stop and the real rows.
func TestSteerDuringTheAnswerCommitsNothing(t *testing.T) {
	env, root, rec, _ := batchEnv(t)
	b := &barrier{}
	env.Interrupt = b.get
	rec.onAsk = func() { b.close(InterruptSteer) }
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});`+
			` await tools.stageWrite({path:"c.txt", content:"gamma\n"}); return "staged";`)
	if !r.IsError {
		t.Fatalf("a steered batch must fail the call: %s", r.Content)
	}
	out := decodeBarrier(t, r)
	if out.Status != "stopped" || out.Class != "cancelled" || out.Stop != InterruptSteer {
		t.Fatalf("envelope = %+v", out)
	}
	if rec.n != 1 {
		t.Fatalf("questions = %d, want the single aggregate question", rec.n)
	}
	if out.Batch == nil || out.Batch.Outcome != batchDiscarded || out.Discarded != 3 {
		t.Fatalf("batch = %+v discarded=%d, want all three discarded", out.Batch, out.Discarded)
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s landed after the steer: %v", name, err)
		}
	}
	// The answer was given (one question) and the barrier was read after it:
	// the batch reports nothing applied rather than the manifest it approved.
	if !strings.Contains(out.Message, "no staged file was applied") {
		t.Fatalf("message = %q, want it to say nothing was applied", out.Message)
	}
}

// The barrier is re-read immediately before each file commit: a message that
// arrives after the first target landed stops the suffix, and the result says
// which prefix is on disk — never that nothing happened.
func TestSteerBeforeEachFileCommitKeepsTheConfirmedPrefix(t *testing.T) {
	env, root, rec, _ := batchEnv(t)
	b := &barrier{}
	env.Interrupt = b.get
	env.Snap = &hookSnap{onGuard: func(string) { b.close(InterruptSteer) }}
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});`+
			` await tools.stageWrite({path:"c.txt", content:"gamma\n"}); return "staged";`)
	if !r.IsError {
		t.Fatalf("a steered batch must fail the call: %s", r.Content)
	}
	out := decodeBarrier(t, r)
	if out.Stop != InterruptSteer || out.Status != "stopped" {
		t.Fatalf("envelope = %+v", out)
	}
	if rec.n != 1 {
		t.Fatalf("questions = %d, want one", rec.n)
	}
	if out.Batch == nil || out.Batch.Outcome != batchPartial || out.Batch.Applied != 1 || out.Batch.Staged != 3 {
		t.Fatalf("batch = %+v, want partial with one confirmed", out.Batch)
	}
	if out.Batch.Targets[0].Status != rowConfirmed || out.Batch.Targets[1].Status != rowNotStarted || out.Batch.Targets[2].Status != rowNotStarted {
		t.Fatalf("rows = %+v", out.Batch.Targets)
	}
	if got, err := os.ReadFile(filepath.Join(root, "a.txt")); err != nil || string(got) != "alpha\n" {
		t.Fatalf("a.txt = %q / %v, want the confirmed prefix on disk", got, err)
	}
	for _, name := range []string{"b.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s landed after the stop: %v", name, err)
		}
	}
	if !strings.Contains(out.Message, "1 of 3 staged files had already landed") {
		t.Fatalf("message = %q, want the confirmed prefix named", out.Message)
	}
}

// The singleton path has the same barrier: a staged single file is not applied
// after the run was steered, and the result says so instead of landing it.
func TestSteerStopsASingletonCommit(t *testing.T) {
	env, root, rec, snap := batchEnv(t)
	lane := stageLaneFor(env)
	if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "one.txt", "content": "one\n"})); cerr != nil {
		t.Fatalf("stage: %s", cerr.Message)
	}
	b := &barrier{cause: InterruptSteer}
	env.Interrupt = b.get
	applied, batch, cerr := lane.apply(context.Background())
	if cerr == nil || cerr.Class != "cancelled" || applied != nil || batch != nil {
		t.Fatalf("apply = %+v / %+v / %+v, want a cancelled refusal and no batch", applied, batch, cerr)
	}
	if rec.n != 0 || len(snap.paths) != 0 {
		t.Fatalf("a steered singleton asked %d times and snapshotted %v", rec.n, snap.paths)
	}
	if _, err := os.Stat(filepath.Join(root, "one.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the singleton landed after the steer: %v", err)
	}
}

// A cancellation while the aggregate question is open is the same refusal: one
// question was asked, nothing is written, and the cause is the cancel.
func TestCancelDuringTheConsentWaitCommitsNothing(t *testing.T) {
	env, root, rec, _ := batchEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec.onAsk = cancel
	r := stageRunCtx(t, ctx, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"}); return "staged";`)
	if !r.IsError {
		t.Fatalf("a cancelled batch must fail the call: %s", r.Content)
	}
	out := decodeBarrier(t, r)
	if out.Stop != InterruptCancel || out.Class != "cancelled" {
		t.Fatalf("envelope = %+v", out)
	}
	if rec.n != 1 {
		t.Fatalf("questions = %d, want one", rec.n)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s landed after the cancel: %v", name, err)
		}
	}
}

// A cancel that lands while a command is running stops the guest, keeps the
// earlier effect's completed row, reports the live one as an unknown outcome
// with the cancelled cause, and still returns one result.
func TestCancelDuringALiveShellStopsWithTheRows(t *testing.T) {
	env, root := liveEnv(t)
	env.Commands = &fakeCmds{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		marker := filepath.Join(root, "started")
		for i := 0; i < 200; i++ {
			if _, err := os.Stat(marker); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	in := map[string]any{
		"program": `await tools.shell({command:"echo early > early.txt"});` +
			` await tools.shell({command:"touch started && sleep 5"}); return 1;`,
		"lane": "live",
	}
	b, _ := json.Marshal(in)
	r := NewRegistry(codemodeTool{}).Run(ctx, env, llm.ToolCall{Name: "codemode", Input: b})
	if !r.IsError {
		t.Fatalf("a cancelled program must fail the call: %s", r.Content)
	}
	out := decodeBarrier(t, r)
	if out.Stop != InterruptCancel || out.Class != "cancelled" || out.Status != "stopped" {
		t.Fatalf("envelope = %+v", out)
	}
	if len(out.Effects) != 2 || out.Effects[0].Outcome != effectCompleted ||
		out.Effects[1].Outcome != effectUnknown || out.Effects[1].Cause != "cancelled" {
		t.Fatalf("effects = %+v, want completed then outcome_unknown/cancelled", out.Effects)
	}
	if got, err := os.ReadFile(filepath.Join(root, "early.txt")); err != nil || string(got) != "early\n" {
		t.Fatalf("the cancel un-ran the earlier effect: %q / %v", got, err)
	}
}

// askingMCP is a proxy that asks its own approval question like the real one,
// and reports the same host fact: a Deny means the call never reached the
// server.
type askingMCP struct {
	reached bool
}

func (a *askingMCP) Run(ctx context.Context, env *Env, input json.RawMessage) Result {
	if env.Ask == nil || !env.Ask(ctx, Question{Kind: "mcp", Subject: "srv/tool", Detail: string(input)}).Allows() {
		ReportMCPFact(ctx, MCPFact{Outcome: effectRefused})
		return Result{Content: "refused: mcp: srv/tool", IsError: true}
	}
	if err := MCPBeforeDispatch(ctx); err != nil {
		ReportMCPFact(ctx, MCPFact{Outcome: effectRefused})
		return Result{Content: "refused: " + err.Error(), IsError: true}
	}
	a.reached = true
	ReportMCPFact(ctx, MCPFact{Outcome: effectCompleted})
	return Result{Content: "done"}
}

// A steer that lands while the MCP proxy's approval question is open turns the
// answer into a denial: the call never reaches the server, its row says refused
// with cause steer, and the program is stopped.
func TestSteerDuringTheMCPQuestionRefusesTheCall(t *testing.T) {
	env, _ := liveEnv(t)
	b := &barrier{}
	env.Interrupt = b.get
	proxy := &askingMCP{}
	env.MCP = proxy
	env.Ask = func(ctx context.Context, q Question) Answer {
		if q.Kind == "mcp" {
			b.close(InterruptSteer)
		}
		return AllowOnce
	}
	r := liveRun(t, env, `const r = await tools.mcp.call({server:"srv", tool:"tool"}); return r.content;`)
	if !r.IsError {
		t.Fatalf("a stopped program must fail the call: %s", r.Content)
	}
	out := decodeBarrier(t, r)
	if out.Stop != InterruptSteer || out.Status != "stopped" {
		t.Fatalf("envelope = %+v", out)
	}
	if proxy.reached {
		t.Fatal("the MCP call reached the server after the answer was invalidated by the steer")
	}
	if len(out.Effects) != 1 || out.Effects[0].Op != "mcp" || out.Effects[0].Outcome != effectRefused || out.Effects[0].Cause != InterruptSteer {
		t.Fatalf("effects = %+v, want one refused mcp row with cause steer", out.Effects)
	}
}
