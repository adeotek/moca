package tools

// The codemode tool: one JavaScript program, run in the sandboxed QuickJS
// reactor, whose host calls are served through the session's own root. It is
// declared only in mode "on" (§2, SPECS §4/§10) — the eight frozen builtins and
// their golden are untouched.
//
// The engine (internal/codemode) owns the guest ABI, the call budget, the
// output budget, the batch and the completion object; this file owns the
// capability table: read/search/ls through codemode.Local rooted at Env.Root,
// the stage lane (stageWrite/stageEdit, §4.1), the live lane's serial shell
// (P3a) and MCP call (P3b-1, §4.2) and the two web operations through the
// existing web tool with the SAME env but a fail-closed asker — a
// script-originated fetch that would need a prompt is refused, never answered
// silently.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/codemode"
	"github.com/adeotek/moca/internal/llm"
)

// codemodeVersion is the outer result envelope's version (§3.2). It is the
// tool-result shape, separate from the guest completion object the engine
// validates: {value,text,calls,ms} stay for compatible runs and a program whose
// return cannot cross the bridge reports status "unserializable" instead of a
// silent null.
const codemodeVersion = 1

// codemodeDescription is frozen by internal/tools/codemode_spec_test.go and
// must stay under 768 UTF-8 bytes (§2). It states the synchronous contract and
// the whole guest surface this build wires, so the model neither invents
// Promise.all overlap nor looks for an MCP search/describe method this build
// does not declare.
const codemodeDescription = "Run JavaScript in a sandboxed QuickJS reactor: the JSON return becomes this result; text() emits text. " +
	"Await every host call: calls run in order, never overlap; batch reads: one tools.batchRead (never Promise.all). API: " +
	"tools.read({path,offset?,limit?}); tools.search({pattern,path?,glob?}); tools.ls({path}); " +
	"tools.batchRead({requests:[{tool,args}]}) runs 1-16 serially; tools.stageWrite/tools.stageEdit stage in the " +
	"stage lane (one applies directly, several ask once and apply in order, no cross-file rollback); " +
	"tools.shell({command,timeout?}) runs one command in the live lane under the shell policy; " +
	"tools.mcp.call({server,tool,args?}) calls an MCP tool in the live lane under its approvals. " +
	"tools.web.search/fetch use the web authority. log(s) is diagnostics."

// codemodeSchema is the outer tool's input: the whole program, its lane and an
// optional deadline. No other field exists — the engine's ABI rejects what it
// does not know, and this schema says so to the model on the wire.
const codemodeSchema = `{"type":"object","properties":{` +
	`"program":{"type":"string","description":"the whole JavaScript program body"},` +
	`"lane":{"type":"string","enum":["stage","live"],"description":"optional lane (default stage): stage reads and stages files, live runs shell serially and refuses staging"},` +
	`"timeout_ms":{"type":"integer","description":"optional active deadline in milliseconds (1-30000, default 10000)"}},` +
	`"required":["program"],"additionalProperties":false}`

type codemodeTool struct{}

// CodemodeSurface is the mode-on declaration, in order: the codemode tool
// first, then the frozen web tool. Nothing else is declared in mode "on" —
// no builtin, no MCP proxy — so the outer dispatch allowlist is exactly this
// pair (§2).
func CodemodeSurface() []Tool { return []Tool{codemodeTool{}, webTool{}} }

func (codemodeTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: "codemode", Description: codemodeDescription, Schema: json.RawMessage(codemodeSchema)}
}

// codemodeOutput is the successful result envelope.
type codemodeOutput struct {
	Version int             `json:"version"`
	Value   json.RawMessage `json:"value"`
	Text    []string        `json:"text"`
	Log     []string        `json:"log,omitempty"`
	Calls   int             `json:"calls"`
	MS      int64           `json:"ms"`
	Applied []stageOutcome  `json:"applied,omitempty"`
	Batch   *stageBatch     `json:"batch,omitempty"`
	// Effects is the live program's per-call host ledger (§4.2, P3a): one row
	// per admitted shell effect with its typed outcome and, for an unknown
	// outcome, the cause. It is content-free — no command, arguments or output.
	Effects []effectRow `json:"effects,omitempty"`
}

// codemodeError is the failed result envelope: a typed status, never a null
// value, the count of staged images this result knows did not land, and — for a
// multi-target batch — the same aggregate (outcome, counts, manifest, rows) the
// success envelope carries, so a partial or ambiguous batch is never summarized
// away.
type codemodeError struct {
	Version   int         `json:"version"`
	Status    string      `json:"status"`
	Class     string      `json:"class"`
	Message   string      `json:"message"`
	Line      int         `json:"line,omitempty"`
	Calls     int         `json:"calls"`
	MS        int64       `json:"ms"`
	Discarded int         `json:"discarded,omitempty"`
	Batch     *stageBatch `json:"batch,omitempty"`
	Effects   []effectRow `json:"effects,omitempty"`
}

func (codemodeTool) Run(ctx context.Context, env *Env, input json.RawMessage) Result {
	var a struct {
		Program   string `json:"program"`
		Lane      string `json:"lane"`
		TimeoutMS *int   `json:"timeout_ms"`
	}
	if r := decode(input, &a); r != nil {
		return *r
	}
	if strings.TrimSpace(a.Program) == "" {
		return errorf("invalid arguments: program is required and holds the whole script")
	}
	if a.Lane == "" {
		a.Lane = "stage"
	}
	if a.Lane != "stage" && a.Lane != "live" {
		return errorf("invalid arguments: lane must be \"stage\" or \"live\", not %q", a.Lane)
	}
	local, err := codemode.NewLocal(env.Root)
	if err != nil {
		return errorf("codemode: %v", err)
	}
	// A nested disk read is a real read: the coordinator records its stamp, so
	// staging the same file afterwards has the tracked read §4.1 #1 demands.
	if env.Reads != nil {
		local.Reads = func(st codemode.ReadStamp) { env.Reads.RecordStamp(st.Abs, st.Mod, st.Size, st.Sum) }
	}
	opts := codemode.Options{}
	if a.TimeoutMS != nil {
		opts.Timeout = time.Duration(*a.TimeoutMS) * time.Millisecond
	}
	lane := newStageLane(env, a.Lane)
	live := newLiveLane(env, a.Lane)
	// A real interactive permission answer is the first of §3's two waits that
	// suspend the active budget: the question is a human's turn, not the
	// program's work. The stage lane's aggregate question runs after the
	// program returns (no clock), and a headless refusal has no asker at all,
	// so neither pauses.
	if live.lane == "live" && env.Ask != nil {
		ask := env.Ask
		env.Ask = func(ctx context.Context, q Question) Answer {
			resume := PauseActiveClock(ctx)
			defer resume()
			return ask(ctx, q)
		}
		defer func() { env.Ask = ask }()
	}
	start := time.Now()
	res, cerr := codemode.DefaultEngine().Execute(ctx, a.Program, codemodeDispatcher(env, local, lane, live), opts)
	ms := time.Since(start).Milliseconds()
	if cerr != nil {
		return codemodeFailed(cerr, res, lane, live, ms)
	}
	// The program returned successfully: this is the only path that can land
	// staged bytes, and it lands them through the ordinary guarded write path.
	applied, batch, aerr := lane.apply(ctx)
	if aerr != nil {
		return codemodeFailed(aerr, res, lane, live, ms)
	}
	value := res.Value
	if len(value) == 0 {
		value = json.RawMessage("null")
	}
	texts := res.Texts
	if texts == nil {
		texts = []string{}
	}
	b, err := json.Marshal(codemodeOutput{
		Version: codemodeVersion, Value: value, Text: texts, Log: res.Logs,
		Calls: res.Calls, MS: ms, Applied: applied, Batch: batch, Effects: live.effects(),
	})
	if err != nil {
		return errorf("codemode: the result could not be encoded: %v", err)
	}
	summary := fmt.Sprintf("codemode: program ok (%d calls, %dms)", res.Calls, ms)
	switch {
	case batch != nil:
		summary = fmt.Sprintf("codemode: applied %d of %d files (%d calls, %dms)", batch.Applied, batch.Staged, res.Calls, ms)
	case len(applied) == 1:
		summary = fmt.Sprintf("codemode: applied %s (%d calls, %dms)", applied[0].Path, res.Calls, ms)
	}
	return Result{Content: string(b), Summary: summary}
}

// codemodeFailed renders a failed run: a typed status (unserializable is its
// own), the class and message, and how many staged images were discarded —
// nothing is ever written on an error path.
func codemodeFailed(cerr *codemode.CallError, res codemode.Result, lane *stageLane, live *liveLane, ms int64) Result {
	status := "failed"
	if cerr.Class == codemode.StatusUnserializable {
		status = codemode.StatusUnserializable
	}
	discarded := 0
	var batch *stageBatch
	if lane != nil {
		discarded = len(lane.targets)
		batch = lane.batch
		if batch == nil && len(lane.targets) > 1 {
			// A program that failed before apply never had a question; the
			// result still carries the batch's manifest and counts, with every
			// row not_started.
			batch = lane.newBatch()
			batch.sync()
		}
		if batch != nil {
			discarded = batch.Discarded
		}
	}
	b, err := json.Marshal(codemodeError{
		Version: codemodeVersion, Status: status, Class: cerr.Class, Message: cerr.Message,
		Line: cerr.Line, Calls: res.Calls, MS: ms, Discarded: discarded, Batch: batch, Effects: live.effects(),
	})
	if err != nil {
		return errorf("codemode: %s: %s", cerr.Class, cerr.Message)
	}
	return Result{Content: string(b), IsError: true, Summary: "codemode: " + cerr.Class}
}

// codemodeDeny is the asker a script-originated capability call sees: it
// refuses every question. A program may reach the same host as the direct web
// tool, but a prompt belongs to the interactive turn that started it, not to a
// nested call — so a fetch that would ask is refused instead of answered.
func codemodeDeny(context.Context, Question) Answer { return Deny }

// codemodeDispatcher is the capability table the engine's frames resolve
// against. read/search/ls are the local backend — except that a read of a path
// the stage lane has staged sees the overlay, not the disk. stage.write and
// stage.edit are the stage lane; batch elements arrive here one at a time
// (op=call, Index >= 0) because the harness runs the batch serially in order.
// web.fetch/web.search reuse the direct web tool's implementation and env, with
// the fail-closed asker above.
func codemodeDispatcher(env *Env, local *codemode.Local, lane *stageLane, live *liveLane) codemode.DispatchFunc {
	return func(ctx context.Context, call codemode.Call) (json.RawMessage, *codemode.CallError) {
		// The engine's active budget becomes a structural hook here: a nested
		// capability that owns one of the two waits §3 names (the MCP cold
		// start handshake) suspends it through PauseActiveClock, and no host
		// package needs to import codemode.
		if clk, ok := codemode.ClockFrom(ctx); ok {
			ctx = WithActiveClock(ctx, clk)
		}
		switch call.Name {
		case "read":
			if v, ok, cerr := lane.overlayRead(call.Args); ok {
				return v, cerr
			}
			return local.Dispatch(ctx, call)
		case "search", "ls":
			return local.Dispatch(ctx, call)
		case "stage.write":
			return lane.stageWrite(call.Args)
		case "stage.edit":
			return lane.stageEdit(call.Args)
		case "shell":
			return live.shell(ctx, call.Args)
		case "mcp.call":
			return live.mcpCall(ctx, call.Args)
		case "web.fetch":
			return codemodeWebFetch(ctx, env, call.Args)
		case "web.search":
			return codemodeWebSearch(ctx, env, call.Args)
		}
		return nil, &codemode.CallError{Class: "invalid_args", Message: fmt.Sprintf(
			"%q is not served in this build; the script API is tools.read, tools.search, tools.ls, tools.batchRead, tools.stageWrite, tools.stageEdit, tools.shell, tools.mcp.call, tools.web.search and tools.web.fetch", call.Name)}
	}
}

// The live lane's effect outcomes (§4.2, P3a). timeout and cancelled are
// CAUSES of an outcome_unknown, never outcomes themselves and never evidence
// that a command did not run.
const (
	effectNotStarted = "not_started"
	effectRefused    = "refused"
	effectCompleted  = "completed"
	effectUnknown    = "outcome_unknown"
)

// effectRow is one admitted live effect's host fact. It carries the identity
// the host bound for it (session header entry, persisted outer tool_use entry,
// ordinal, increasing inner sequence) and never the command, its arguments or
// its output.
type effectRow struct {
	Session string `json:"session,omitempty"`
	Entry   string `json:"entry,omitempty"`
	Ordinal int    `json:"ordinal"`
	Seq     int    `json:"seq"`
	Op      string `json:"op"`
	Outcome string `json:"outcome"`
	Cause   string `json:"cause,omitempty"`
}

// liveLane is one live program's effect ledger. A program executes its host
// calls synchronously in order, so the ledger is serial too: every shell call
// runs to completion before the next frame is dispatched.
type liveLane struct {
	env          *Env
	lane         string
	rows         []effectRow
	journalBegun bool
}

func newLiveLane(env *Env, lane string) *liveLane {
	if lane == "" {
		lane = "stage"
	}
	return &liveLane{env: env, lane: lane}
}

// effects is the result envelope's per-call ledger (a copy: the envelope must
// not alias the lane's growing slice).
func (l *liveLane) effects() []effectRow {
	if l == nil || len(l.rows) == 0 {
		return nil
	}
	return append([]effectRow(nil), l.rows...)
}

// beginJournal syncs the live begin record before the first effect's intent. A
// live effect is never dispatched without a journal it can be recovered from:
// no journal means no dispatch, not an unlocked attempt. what names the
// effect in the refusal ("command", "MCP call").
func (l *liveLane) beginJournal(what string) error {
	if l.journalBegun {
		return nil
	}
	if l.env.Journal == nil {
		return fmt.Errorf("the crash journal could not be opened (verified exclusive ownership was not available); the %s was not run", what)
	}
	if err := l.env.Journal.BeginLive(); err != nil {
		return fmt.Errorf("the crash journal could not record this program before its first effect (%v); the %s was not run", err, what)
	}
	l.journalBegun = true
	return nil
}

// shell runs one guest command through the FULL ordinary shell tool — the same
// code path, policy tuple, classifier, question ladder, guards, stripped
// environment, deadline and verification accounting as a direct call — and
// settles one effect row from the host's facts, journaling a content-free
// intent before dispatch and the outcome after the join. Nothing is retried.
func (l *liveLane) shell(ctx context.Context, raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	if l.lane != "live" {
		return nil, &codemode.CallError{Class: "refused", Message: "shell is available only in the live lane; run the command in a separate live program"}
	}
	id, ok := l.env.nextEffect()
	if !ok {
		return nil, &codemode.CallError{Class: "refused", Message: "this call has no persistence identity (no journal-anchored outer tool_use entry), so a live command is refused rather than run unrecorded"}
	}
	l.rows = append(l.rows, effectRow{Session: id.Session, Entry: id.Entry, Ordinal: id.Ordinal,
		Seq: id.Seq, Op: "shell", Outcome: effectNotStarted})
	idx := len(l.rows) - 1
	barrier := false
	rep := (shellTool{}).run(ctx, l.env, raw, func() error {
		if err := l.beginJournal("command"); err != nil {
			barrier = true
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
			return err
		}
		if err := l.env.Journal.EffectIntent(JournalEffect{Seq: id.Seq, Op: "shell"}); err != nil {
			barrier = true
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
			return fmt.Errorf("the crash journal could not record this command's intent (%v); the command was not run", err)
		}
		return nil
	})
	if barrier {
		return nil, &codemode.CallError{Class: "refused", Message: rep.Content}
	}
	outcome, cause := settleShell(ctx, rep)
	l.rows[idx].Outcome, l.rows[idx].Cause = outcome, cause
	l.recordOutcome(id, "shell", outcome, cause)
	if rep.Started {
		// A command that actually started is this run's own evidence for the
		// command-claim rule; a refusal or a failed fork never reaches here.
		recordExecuted(l.env, llm.ToolCall{Name: "shell", Input: raw})
	}
	switch outcome {
	case effectCompleted:
		return codemodeJSON(shellReply{ExitCode: rep.ExitCode, Output: Truncate(rep.Output, shellMaxOutput), TimedOut: rep.TimedOut})
	case effectUnknown:
		return nil, &codemode.CallError{Class: unknownClass(cause), Message: fmt.Sprintf(
			"shell effect %d started and its outcome is unknown (cause %s): it may have run — check its effects and do not retry it: %s",
			id.Seq, cause, rep.Content)}
	case effectRefused:
		return nil, &codemode.CallError{Class: "refused", Message: rep.Content}
	default:
		if rep.Class == "invalid_args" {
			return nil, &codemode.CallError{Class: "invalid_args", Message: rep.Content}
		}
		return nil, &codemode.CallError{Class: "host", Message: fmt.Sprintf("shell effect %d did not start: %s", id.Seq, rep.Content)}
	}
}

// recordOutcome syncs the settled fact. A journal failure is logged, never
// allowed to rewrite the fact the host observed: a resume then sees an intent
// with no outcome and reports it unknown, which is the conservative reading.
func (l *liveLane) recordOutcome(id EffectIdentity, op, outcome, cause string) {
	if !l.journalBegun || l.env.Journal == nil {
		return
	}
	if err := l.env.Journal.EffectOutcome(JournalEffect{Seq: id.Seq, Op: op}, outcome, cause); err != nil {
		slog.Debug("live effect: outcome could not be journaled; a resume will report it unknown", "seq", id.Seq, "op", op, "err", err)
	}
}

// settleShell maps the shell tool's host facts to an effect outcome. A
// nonzero exit still COMPLETED: the command ran, and the ordinary result says
// its exit status. Only an effect that started and did not settle is unknown.
func settleShell(ctx context.Context, rep shellRun) (outcome, cause string) {
	switch {
	case rep.Started:
		if rep.Err == nil && !rep.TimedOut {
			return effectCompleted, ""
		}
		switch {
		case rep.TimedOut || errors.Is(rep.CtxErr, context.DeadlineExceeded) || ActiveClockExpired(ctx):
			// The program's own active budget cancels the nested command's
			// context as a cancellation, but for the effect the cause is the
			// budget: a timeout.
			return effectUnknown, "timeout"
		case errors.Is(rep.CtxErr, context.Canceled):
			return effectUnknown, "cancelled"
		default:
			return effectUnknown, "host"
		}
	case rep.Class == "refused":
		return effectRefused, ""
	default:
		return effectNotStarted, ""
	}
}

// unknownClass maps a cause to the typed error a guest can catch. The cause
// stays in the row; the class says the effect's outcome is unknown.
func unknownClass(cause string) string {
	switch cause {
	case "timeout":
		return "timeout"
	case "cancelled":
		return "cancelled"
	default:
		return "outcome_unknown"
	}
}

// mcpCall runs one guest MCP call through the SAME proxy the off-mode `mcp`
// tool exposes — its read-only/destructive annotations, its approve list and
// session answers, its question, and its manager, including the manager's own
// single safe retry for a request that never left or a replay-safe read-only
// call. The live lane adds no retry of its own and never replays an ambiguous
// result; it only records what the proxy's host facts say happened.
func (l *liveLane) mcpCall(ctx context.Context, raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	if l.lane != "live" {
		return nil, &codemode.CallError{Class: "refused", Message: "tools.mcp.call is available only in the live lane; run the call in a separate live program"}
	}
	var a struct {
		Server string          `json:"server"`
		Tool   string          `json:"tool"`
		Args   json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.mcp.call: " + err.Error()}
	}
	if a.Server == "" || a.Tool == "" {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.mcp.call needs server and tool"}
	}
	if l.env.MCP == nil {
		return nil, &codemode.CallError{Class: "refused", Message: "no MCP servers are configured for this session, so there is nothing to call"}
	}
	// An MCP call is an external, unverifiable effect: it gets the same host
	// identity and crash-journal intent a live command gets.
	id, ok := l.env.nextEffect()
	if !ok {
		return nil, &codemode.CallError{Class: "refused", Message: "this call has no persistence identity (no journal-anchored outer tool_use entry), so a live MCP call is refused rather than run unrecorded"}
	}
	l.rows = append(l.rows, effectRow{Session: id.Session, Entry: id.Entry, Ordinal: id.Ordinal,
		Seq: id.Seq, Op: "mcp", Outcome: effectNotStarted})
	idx := len(l.rows) - 1
	if err := l.beginJournal("MCP call"); err != nil {
		l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
		return nil, &codemode.CallError{Class: "refused", Message: err.Error()}
	}
	if err := l.env.Journal.EffectIntent(JournalEffect{Seq: id.Seq, Op: "mcp"}); err != nil {
		l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
		return nil, &codemode.CallError{Class: "refused", Message: fmt.Sprintf(
			"the crash journal could not record this MCP call's intent (%v); it was not made", err)}
	}
	input, err := json.Marshal(map[string]any{"action": "call", "server": a.Server, "tool": a.Tool, "args": a.Args})
	if err != nil {
		l.rows[idx].Outcome = effectNotStarted
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.mcp.call: " + err.Error()}
	}
	// The proxy reports the host fact the model-facing text cannot carry:
	// whether the invocation reached the server at all.
	var fact MCPFact
	res := l.env.MCP.Run(WithMCPFact(ctx, func(f MCPFact) { fact = f }), l.env, input)
	outcome, cause := settleMCP(ctx, fact)
	l.rows[idx].Outcome, l.rows[idx].Cause = outcome, cause
	l.recordOutcome(id, "mcp", outcome, cause)
	switch outcome {
	case effectCompleted:
		// A server-side isError is still a completed call: the invocation
		// reached the server and produced an answer, and the program decides.
		return codemodeJSON(mcpReply{Server: a.Server, Tool: a.Tool, Content: res.Content, IsError: res.IsError})
	case effectUnknown:
		return nil, &codemode.CallError{Class: unknownClass(cause), Message: fmt.Sprintf(
			"mcp effect %d started and its outcome is unknown (cause %s): the %s/%s call may have run — check its effects and do not retry it: %s",
			id.Seq, cause, a.Server, a.Tool, res.Content)}
	case effectRefused:
		return nil, &codemode.CallError{Class: "refused", Message: res.Content}
	default:
		if c := mcpCancelCause(ctx); c != "" {
			return nil, &codemode.CallError{Class: unknownClass(c), Message: fmt.Sprintf(
				"the %s/%s call was %s before it reached the server: %s", a.Server, a.Tool, c, res.Content)}
		}
		if res.IsError && strings.HasPrefix(res.Content, "invalid arguments:") {
			return nil, &codemode.CallError{Class: "invalid_args", Message: res.Content}
		}
		return nil, &codemode.CallError{Class: "host", Message: fmt.Sprintf(
			"the %s/%s call did not reach the server: %s", a.Server, a.Tool, res.Content)}
	}
}

// mcpReply is the guest-facing MCP result: the proxy's model-facing content
// and the server's own isError flag. A remote server error is data here, not
// a capability failure (its effect row is completed).
type mcpReply struct {
	Server  string `json:"server"`
	Tool    string `json:"tool"`
	Content string `json:"content"`
	IsError bool   `json:"is_error"`
}

// settleMCP maps the proxy's host fact to an effect outcome. A fact-less
// return is not_started, never completed: a proxy that cannot say what it did
// is not evidence that a remote tool ran. A cancellation or budget expiry
// during a call that DID start leaves the outcome unknown, with the cause.
func settleMCP(ctx context.Context, fact MCPFact) (outcome, cause string) {
	switch fact.Outcome {
	case effectCompleted, effectRefused:
		return fact.Outcome, fact.Cause
	case effectUnknown:
		cause = fact.Cause
		if clk, ok := ActiveClockFrom(ctx); ok && clk.Expired() {
			cause = "timeout"
		}
		if cause == "" {
			cause = mcpCancelCause(ctx)
		}
		if cause == "" {
			cause = "host"
		}
		return effectUnknown, cause
	}
	if c := mcpCancelCause(ctx); c != "" {
		return effectNotStarted, c
	}
	return effectNotStarted, ""
}

// mcpCancelCause names why the call's context is done, when it is: the active
// budget's own expiry is a timeout, a caller deadline is a timeout, and a
// cancellation is cancelled. An empty string means the context is alive.
func mcpCancelCause(ctx context.Context) string {
	if ctx.Err() == nil {
		return ""
	}
	if clk, ok := ActiveClockFrom(ctx); ok && clk.Expired() {
		return "timeout"
	}
	if errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		return "timeout"
	}
	return "cancelled"
}

// shellReply is the guest-facing shell result declared by abi.json. The output
// is the command's captured bytes, clipped to the direct tool's model-facing
// window; a nonzero exit is part of the value, not a capability failure.
type shellReply struct {
	ExitCode int    `json:"exit_code"`
	Output   string `json:"output"`
	TimedOut bool   `json:"timed_out"`
}

// codemodeWebDoc is the guest-facing fetch result declared by the ABI
// (abi.json's tools.web.fetch.returns).
type codemodeWebDoc struct {
	URL       string `json:"url"`
	Format    string `json:"format"`
	Content   string `json:"content"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated"`
}

func codemodeWebFetch(ctx context.Context, env *Env, raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	var a struct {
		URL     string `json:"url"`
		Format  string `json:"format"`
		Timeout *int   `json:"timeout"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.web.fetch: " + err.Error()}
	}
	format := a.Format
	if format == "" {
		format = "markdown"
	}
	req, _ := json.Marshal(map[string]any{"op": "fetch", "url": a.URL, "format": format, "timeout": a.Timeout})
	res := webTool{}.Run(ctx, codemodeEnv(env), req)
	if res.IsError {
		return nil, codemodeWebError(res)
	}
	doc := codemodeWebDoc{URL: a.URL, Format: format, Content: res.Content, Bytes: len(res.Content),
		Truncated: strings.Contains(res.Content, "[… truncated:") || strings.Contains(res.Content, "read cap")}
	return codemodeJSON(doc)
}

func codemodeWebSearch(ctx context.Context, env *Env, raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	var a struct {
		Query      string `json:"query"`
		MaxResults *int   `json:"maxResults"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.web.search: " + err.Error()}
	}
	results, bad := webSearchResults(ctx, codemodeEnv(env), a.Query, a.MaxResults)
	if bad != nil {
		return nil, codemodeWebError(*bad)
	}
	return codemodeJSON(struct {
		Query   string      `json:"query"`
		Results []webResult `json:"results"`
	}{Query: strings.TrimSpace(a.Query), Results: results})
}

// codemodeEnv is the same session env with the fail-closed asker: authority
// (jail, read tracker, spill dir, web provider and key) is shared, the answer
// channel is not.
func codemodeEnv(env *Env) *Env {
	cp := *env
	cp.Ask = codemodeDeny
	return &cp
}

// codemodeWebError turns the web tool's model-facing error into a typed host
// error: a refusal keeps its class, anything else is the host's.
func codemodeWebError(res Result) *codemode.CallError {
	class := "host"
	switch {
	case strings.HasPrefix(res.Content, "refused:"):
		class = "refused"
	case strings.HasPrefix(res.Content, "invalid arguments:"):
		class = "invalid_args"
	}
	return &codemode.CallError{Class: class, Message: res.Content}
}

// codemodeJSON encodes one guest-facing value; a value that cannot be encoded
// is a typed host error, never a nil reply the engine would read as null.
func codemodeJSON(v any) (json.RawMessage, *codemode.CallError) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, &codemode.CallError{Class: "host", Message: err.Error()}
	}
	return b, nil
}
