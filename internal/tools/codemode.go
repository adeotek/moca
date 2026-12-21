package tools

// The codemode tool: one JavaScript program, run in the sandboxed QuickJS
// reactor, whose host calls are served through the session's own root. It is
// declared in mode "on" as one of the two-tool exclusive surface — and in
// mode "mixed" as a stage-only ninth tool on the ordinary eight-tool surface
// (§2, SPECS §4/§10); stageOnly selects that variant, and its zero value is
// the mode-on tool unchanged. The eight frozen builtins and their golden are
// untouched.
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
	"unicode/utf8"

	"github.com/adeotek/moca/internal/codemode"
	"github.com/adeotek/moca/internal/llm"
)

// CodemodeEnvelopeVersion is the outer result envelope's version (§3.2). It
// is the tool-result shape, separate from the guest completion object the
// engine validates: {value,text,calls,ms} stay for compatible runs and a
// program whose return cannot cross the bridge reports status
// "unserializable" instead of a silent null. It is exported because the
// interactive front ends read the same envelope through the shared reader in
// codemode_receipt.go (the TUI pager and the ACP card): a live return section
// and a replay receipt must accept exactly the version this package stamps.
const CodemodeEnvelopeVersion = 1

// codemodeDescription is frozen by internal/tools/codemode_spec_test.go and
// must stay under 768 UTF-8 bytes (§2). It states the synchronous contract and
// the whole guest surface this build wires, so the model neither invents
// Promise.all overlap nor guesses an MCP tool's name instead of searching for
// it with tools.mcp.search/describe.
const codemodeDescription = "Run JavaScript in a sandboxed QuickJS reactor; the JSON return is the result, text() emits text. " +
	"Await every host call: calls run in order, never overlap; batch reads: one tools.batchRead, never Promise.all. API: " +
	"tools.read({path,offset?,limit?}); tools.search({pattern,path?,glob?}); tools.ls({path}); tools.batchRead runs 1-64 serially; " +
	"tools.stageWrite/tools.stageEdit stage in the stage lane (one applies, several ask once and apply in order, no cross-file rollback); " +
	"tools.shell({command,timeout?}) runs one command in the live lane under the shell policy; " +
	"tools.mcp.search/describe find a tool (live lane, no approval), then tools.mcp.call({server,tool,args?}) calls it under its approvals. " +
	"tools.web.search/fetch use the web authority. log(s) is diagnostics."

// codemodeSchema is the outer tool's input: the whole program, its lane and an
// optional deadline. No other field exists — the engine's ABI rejects what it
// does not know, and this schema says so to the model on the wire.
const codemodeSchema = `{"type":"object","properties":{` +
	`"program":{"type":"string","description":"the whole JavaScript program body"},` +
	`"lane":{"type":"string","enum":["stage","live"],"description":"optional lane (default stage): stage reads and stages files, live runs shell serially and refuses staging"},` +
	`"timeout_ms":{"type":"integer","description":"optional active deadline in milliseconds (1-30000, default 10000)"}},` +
	`"required":["program"],"additionalProperties":false}`

// codemodeMixedDescription is frozen by TestMixedCodemodeSpecFrozen and must
// stay under 700 UTF-8 bytes (§2): the mixed surface exposes a stage-only
// ninth tool and pays for it on every turn of every session, so the text names
// the routing boundary (bulk file edits use it, direct tools own the rest) and
// the whole stage-only guest API, and names none of the live capabilities.
const codemodeMixedDescription = "Use for bulk/repetitive file edits >5 files only; direct tools for lookups/searches, small edits, shell, web, mcp. " +
	"Run JavaScript in the stage-only QuickJS reactor; JSON return is the result, text() emits text. " +
	"API: tools.read({path,offset?,limit?}) (r.content); tools.search({pattern,path?,glob?,files_only?}); tools.ls({path?,hidden?}); " +
	"tools.batchRead({requests:[{tool,args}]}) 1-64 serially; tools.stageWrite({path,content}); " +
	"tools.stageEdit({path,old_string,new_string,replace_all?}); log(). " +
	"Await every host call serially (never Promise.all); max 256 calls / 128 staged files. " +
	"Files land only after a successful return; one applies, several ask once and apply in order, no cross-file rollback."

// codemodeMixedSchema is the mixed-mode input: no lane field exists, so the
// schema itself says lane cannot be requested (additionalProperties:false) and
// the strict decode in Run refuses one like any other unknown property.
const codemodeMixedSchema = `{"type":"object","properties":{` +
	`"program":{"type":"string","description":"JavaScript program body for bulk file reads, filtering, or staged edits"},` +
	`"timeout_ms":{"type":"integer","description":"optional active deadline in milliseconds (1-30000, default 10000)"}},` +
	`"required":["program"],"additionalProperties":false}`

// codemodeTool is the outer codemode declaration. The zero value is the
// mode-on tool (stage and live lanes); stageOnly is the mixed-mode ninth
// tool: stage lane only, no live-only capability served.
type codemodeTool struct{ stageOnly bool }

// CodemodeSurface is the mode-on declaration, in order: the codemode tool
// first, then the frozen web tool. Nothing else is declared in mode "on" —
// no builtin, no MCP proxy — so the outer dispatch allowlist is exactly this
// pair (§2).
func CodemodeSurface() []Tool { return []Tool{codemodeTool{}, webTool{}} }

// MixedSurface is the mixed-mode declaration: the eight frozen builtins in
// their own order, then the stage-only codemode tool as the ninth (§2).
func MixedSurface() []Tool {
	return append(Builtins(), StageOnlyCodemode())
}

// StageOnlyCodemode is the ninth tool MixedSurface appends and the runtime
// /codemode toggle registers on an otherwise off registry: the stage-only
// codemode declaration, byte-identical to MixedSurface()[8].
func StageOnlyCodemode() Tool { return codemodeTool{stageOnly: true} }

func (t codemodeTool) Spec() llm.ToolSpec {
	if t.stageOnly {
		return llm.ToolSpec{Name: "codemode", Description: codemodeMixedDescription, Schema: json.RawMessage(codemodeMixedSchema)}
	}
	return llm.ToolSpec{Name: "codemode", Description: codemodeDescription, Schema: json.RawMessage(codemodeSchema)}
}

// codemodeOutput is the successful result envelope. Value is deliberately the
// last field: a display that head-caps the JSON (the ACP content cap is 8 KiB)
// keeps the metadata, the guest text, the applied rows and the content-free
// effects ledger before the value — and the output it usually carries — is
// where the cut lands.
type codemodeOutput struct {
	Version int            `json:"version"`
	Text    []string       `json:"text"`
	Log     []string       `json:"log,omitempty"`
	Calls   int            `json:"calls"`
	MS      int64          `json:"ms"`
	Applied []stageOutcome `json:"applied,omitempty"`
	Batch   *stageBatch    `json:"batch,omitempty"`
	// Effects is the live program's per-call host ledger (§4.2, P3a): one row
	// per admitted shell effect with its typed outcome and, for an unknown
	// outcome, the cause. It is content-free — no command, arguments or output.
	Effects []effectRow     `json:"effects,omitempty"`
	Value   json.RawMessage `json:"value"`
}

// codemodeError is the failed result envelope: a typed status, never a null
// value, the count of staged images this result knows did not land, and — for a
// multi-target batch — the same aggregate (outcome, counts, manifest, rows) the
// success envelope carries, so a partial or ambiguous batch is never summarized
// away.
type codemodeError struct {
	Version   int    `json:"version"`
	Status    string `json:"status"`
	Class     string `json:"class,omitempty"`
	Message   string `json:"message"`
	Line      int    `json:"line,omitempty"`
	Calls     int    `json:"calls"`
	MS        int64  `json:"ms"`
	Discarded int    `json:"discarded,omitempty"`
	// Unknown counts staged files whose effect is ambiguous (may have landed).
	// It is separate from Discarded on purpose: "not applied" and "we cannot
	// tell" are different facts, and a singleton derives both from its one
	// recorded outcome.
	Unknown int `json:"unknown,omitempty"`
	// Landed names the staged files whose bytes are on disk and verified. A
	// failed receipt that names one of them must not also count it discarded:
	// the disk and the journal are the facts, the count is derived from them.
	Landed  []string    `json:"landed,omitempty"`
	Batch   *stageBatch `json:"batch,omitempty"`
	Effects []effectRow `json:"effects,omitempty"`
	// Stop names the run's admission cause when it is what ended the program:
	// "steer" (a queued user message) or "cancel" (a cancelled run). It is
	// absent for an ordinary failure, and it is never inferred from guest
	// text — the agent's queue and the engine's latch decide it.
	Stop string `json:"stop,omitempty"`
	// Text and Log carry what the program had already produced when it was
	// stopped, so a steer does not throw away a computation the user can
	// still use. They are never present on an ordinary failure.
	Text []string `json:"text,omitempty"`
	// Log carries the diagnostics the program emitted before it failed or was
	// stopped: the output is kept even when the run does not complete, which
	// is exactly when it is most useful.
	Log []string `json:"log,omitempty"`
	// Value is the envelope's last field, as on codemodeOutput: a display
	// that head-caps the JSON keeps the failure facts, the text and the log
	// before a large partial value is where the cut lands.
	Value json.RawMessage `json:"value,omitempty"`
}

func (t codemodeTool) Run(ctx context.Context, env *Env, input json.RawMessage) Result {
	var a struct {
		Program   string `json:"program"`
		Lane      string `json:"lane"`
		TimeoutMS *int   `json:"timeout_ms"`
	}
	if t.stageOnly {
		// Mixed mode has no lane: a struct without the field makes `lane` an
		// unknown property, the same refusal the schema promises.
		var m struct {
			Program   string `json:"program"`
			TimeoutMS *int   `json:"timeout_ms"`
		}
		if r := decode(input, &m); r != nil {
			return *r
		}
		a.Program, a.TimeoutMS, a.Lane = m.Program, m.TimeoutMS, "stage"
	} else if r := decode(input, &a); r != nil {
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
	if d := env.displayOf(); d != nil {
		d.Lane = a.Lane
	}
	// One program cannot start after the run stopped admitting work (§4.2):
	// the barrier is checked before anything is opened, so a steered or
	// cancelled run dispatches no host call at all.
	if cause := Interrupted(ctx, env); cause != "" {
		env.noteDisplayStop(cause)
		return codemodeStopped(cause, codemode.Result{}, nil, nil, 0)
	}
	local, err := codemode.NewLocal(env.Root)
	if err != nil {
		return errorf("codemode: %v", err)
	}
	// The prompt's skills roster names built-in and global skill paths: the
	// guest read backend gets the session's read-only roots so those reads
	// answer. Writes stay workdir-only (the stage lane resolves through the
	// write policy).
	if env.Paths != nil {
		if rr, ok := env.Paths.(ReadRoots); ok {
			local.ExtraRoots = rr.ReadRoots()
		}
	}
	// A nested disk read is a real read: the coordinator records its stamp, so
	// staging the same file afterwards has the tracked read §4.1 #1 demands.
	if env.Reads != nil {
		local.Reads = func(st codemode.ReadStamp) { env.Reads.RecordStamp(st.Abs, st.Mod, st.Size, st.Sum) }
	}
	opts := codemode.Options{Admit: func() string { return Interrupted(ctx, env) }}
	if a.TimeoutMS != nil {
		opts.Timeout = time.Duration(*a.TimeoutMS) * time.Millisecond
	}
	lane := newStageLane(env, a.Lane)
	live := newLiveLane(env, a.Lane)
	if d := env.displayOf(); d != nil {
		// Stage finalize runs on every return path: the lane's own facts (rows,
		// landed list, single status) are the only source, and the retained
		// pre/post images supply one final diff per applied path.
		defer func() { d.Files = lane.displayFiles() }()
	}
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
	res, cerr := codemode.DefaultEngine().Execute(ctx, a.Program, codemodeDispatcher(env, local, lane, live, t.stageOnly), opts)
	ms := time.Since(start).Milliseconds()
	// A stopped program reports the stop as its cause: the engine latched it
	// mid-program (res.Stop), or the run was cancelled and the engine's own
	// cancellation is what ended the guest. A genuine script or host failure
	// outranks an unlatched stop — it happened first, and nothing is applied
	// on either path.
	stop := res.Stop
	if stop == "" && (cerr == nil || cerr.Class == "cancelled") {
		stop = Interrupted(ctx, env)
	}
	if stop != "" {
		env.noteDisplayStop(stop)
		return codemodeStopped(stop, res, lane, live, ms)
	}
	if cerr != nil {
		return codemodeFailed(cerr, res, lane, live, ms)
	}
	// The program returned successfully: this is the only path that can land
	// staged bytes, and it lands them through the ordinary guarded write path.
	applied, batch, aerr := lane.apply(ctx)
	if aerr != nil {
		// The barrier can close between the program's return and the commit
		// boundary (a steer in that window): the apply refuses and the result
		// is the stop, with the batch rows it actually reached.
		if cause := Interrupted(ctx, env); cause != "" {
			env.noteDisplayStop(cause)
			return codemodeStopped(cause, res, lane, live, ms)
		}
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
		Version: CodemodeEnvelopeVersion, Value: value, Text: texts, Log: res.Logs,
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

// stoppedText is the model-facing fact of an admission stop (§4.2).
func stoppedText(cause string) string {
	if cause == InterruptSteer {
		return "the user sent a message while this program ran, so no new work was started"
	}
	return "the run was cancelled, so no new work was started"
}

// codemodeStopped renders a run the admission barrier stopped: the cause, what
// the program had already produced, every admitted effect's host fact and the
// staged batch with its real rows — nothing applied, nothing retried, and no
// earlier effect un-run. The outer call still owes exactly one result, and the
// queued user text follows it (§4.2).
func codemodeStopped(cause string, res codemode.Result, lane *stageLane, live *liveLane, ms int64) Result {
	msg := stoppedText(cause)
	discarded, unknown := 0, 0
	var batch *stageBatch
	if lane != nil {
		batch = lane.batch
		if batch == nil && len(lane.targets) > 1 {
			// Stopped before the apply built the batch: the rows still say
			// not_started, never silence.
			batch = lane.newBatch()
		}
		if batch != nil {
			batch.sync()
			discarded, unknown = batch.Discarded, batch.Unknown
			switch batch.Outcome {
			case batchPartial:
				msg += fmt.Sprintf("; %d of %d staged files had already landed and stay in place (no rollback, no retry)", batch.Applied, batch.Staged)
			case batchApplied:
				msg += fmt.Sprintf("; all %d staged files had already landed (no rollback, no retry)", batch.Applied)
			case batchUnknown:
				msg += fmt.Sprintf("; %d of %d staged files landed and %d may have landed (outcome unknown — check the disk; no rollback, no retry)", batch.Applied, batch.Staged, batch.Unknown)
			default:
				msg += "; no staged file was applied"
			}
		} else if len(lane.targets) == 1 {
			switch lane.singleStatus {
			case rowConfirmed:
				msg += "; the staged file had already landed (its postimage verifies; no rollback, no retry)"
			case rowUnknown:
				msg += "; the staged file's outcome is unknown — it may have been written; check the disk (no retry)"
				unknown = 1
			default:
				msg += "; the staged file was not applied"
			}
			discarded = len(lane.targets) - len(lane.landed) - unknown
			if discarded < 0 {
				discarded = 0
			}
		}
	}
	if cause == InterruptSteer {
		msg += "; a queued user message follows this result"
	}
	out := codemodeError{
		Version: CodemodeEnvelopeVersion, Status: "stopped", Class: "cancelled", Message: msg,
		Calls: res.Calls, MS: ms, Discarded: discarded, Unknown: unknown, Landed: landedPaths(lane), Batch: batch, Effects: live.effects(), Stop: cause,
	}
	if v := res.Value; len(v) > 0 && string(v) != "null" {
		out.Value = v
	}
	if len(res.Texts) > 0 {
		out.Text = res.Texts
	}
	if len(res.Logs) > 0 {
		out.Log = res.Logs
	}
	b, err := json.Marshal(out)
	if err != nil {
		return errorf("codemode: stopped (%s): the result could not be encoded: %v", cause, err)
	}
	return Result{Content: string(b), IsError: true, Summary: "codemode: stopped (" + cause + ")"}
}

// landedPaths is the failed/stopped receipt's landed list: the staged files
// whose bytes are on disk and verified.
func landedPaths(lane *stageLane) []string {
	if lane == nil || len(lane.landed) == 0 {
		return nil
	}
	out := make([]string, 0, len(lane.landed))
	for _, o := range lane.landed {
		out = append(out, o.Path)
	}
	return out
}

// codemodeFailed renders a failed run: a typed status (unserializable is its
// own), the class and message, and how many staged images were discarded —
// nothing is ever written on an error path.
func codemodeFailed(cerr *codemode.CallError, res codemode.Result, lane *stageLane, live *liveLane, ms int64) Result {
	status := "failed"
	class := cerr.Class
	if class == codemode.StatusUnserializable {
		// unserializable is a completion status, not a failure class (§4): the
		// receipt says status:"unserializable" and carries no class.
		status = codemode.StatusUnserializable
		class = ""
	}
	discarded, unknown := 0, 0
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
			discarded, unknown = batch.Discarded, batch.Unknown
		} else {
			// A singleton derives its count from the one recorded outcome: a
			// landed file is not discarded, and an ambiguous one is unknown,
			// never claimed discarded.
			switch lane.singleStatus {
			case rowConfirmed:
				discarded = 0
			case rowUnknown:
				discarded, unknown = 0, 1
			default:
				discarded = len(lane.targets) - len(lane.landed)
			}
			if discarded < 0 {
				discarded = 0
			}
		}
	}
	b, err := json.Marshal(codemodeError{
		Version: CodemodeEnvelopeVersion, Status: status, Class: class, Message: cerr.Message,
		Line: cerr.Line, Calls: res.Calls, MS: ms, Discarded: discarded, Unknown: unknown, Landed: landedPaths(lane),
		Batch: batch, Effects: live.effects(),
		Text: res.Texts, Log: res.Logs,
	})
	if err != nil {
		return errorf("codemode: %s: %s", cerr.Class, cerr.Message)
	}
	return Result{Content: string(b), IsError: true, Summary: "codemode: " + cerr.Class}
}

// guestPathArg reads the guest's `path` argument without validating it: the
// nested read's typed error is the host's business, this is only the
// investigation bookkeeping.
func guestPathArg(args json.RawMessage) string {
	var a struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(args, &a)
	return a.Path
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
// mcp.search/mcp.describe read the proxy's index and mcp.call runs a remote
// tool — all three live lane only. web.fetch/web.search reuse the direct web
// tool's implementation and env, with the fail-closed asker above.
func codemodeDispatcher(env *Env, local *codemode.Local, lane *stageLane, live *liveLane, stageOnly bool) codemode.DispatchFunc {
	return func(ctx context.Context, call codemode.Call) (json.RawMessage, *codemode.CallError) {
		// The display record's clock starts with the dispatch decision: a
		// refusal that never reaches a lane still gets a block with its cost.
		began := time.Now()
		// Every nested admission passes the run's barrier first (§4.2): a
		// staging call, a command, a read — nothing starts after a queued
		// message or a cancel, even when the guest catches the refusal and
		// asks again (the engine latches the same cause).
		if cause := Interrupted(ctx, env); cause != "" {
			// The barrier returns before any lane, so the reason is recorded
			// here: a refused inner call is shown even when the guest caught it.
			env.recordDispatchRefusal(call, effectCause(cause), stoppedText(cause), time.Since(began))
			return nil, &codemode.CallError{Class: "cancelled", Message: stoppedText(cause)}
		}
		// The engine's active budget becomes a structural hook here: a nested
		// capability that owns one of the two waits §3 names (the MCP cold
		// start handshake) suspends it through PauseActiveClock, and no host
		// package needs to import codemode.
		if clk, ok := codemode.ClockFrom(ctx); ok {
			ctx = WithActiveClock(ctx, clk)
		}
		// Mixed mode is the stage-only surface: a live capability is refused
		// before any lane runs, naming the direct tool that serves it.
		if stageOnly {
			if msg, ok := mixedDisabled(call.Name); ok {
				env.recordDispatchRefusal(call, "host", msg, time.Since(began))
				return nil, &codemode.CallError{Class: "refused", Message: msg}
			}
		}
		switch call.Name {
		case "read":
			var v json.RawMessage
			var cerr *codemode.CallError
			if ov, ok, oc := lane.overlayRead(call.Args); ok {
				v, cerr = ov, oc
			} else {
				v, cerr = local.Dispatch(ctx, call)
			}
			if cerr == nil {
				// A nested read is a real read: the failing-test
				// investigation state the direct read tool sets must advance
				// here too, or the edit gate stays closed over steps the
				// model already took inside its program.
				if strings.HasSuffix(guestPathArg(call.Args), "_test.go") {
					env.TestSeen = true
					env.FailingTest = ""
				}
			}
			env.recordDispatchAnswer("read", call, v, cerr, time.Since(began))
			return v, cerr
		case "search":
			v, cerr := local.Dispatch(ctx, call)
			if cerr == nil {
				// A valid, dispatched search is the "locate the cause" step,
				// exactly as the direct tool counts it.
				env.Searched = true
			}
			env.recordDispatchAnswer("search", call, v, cerr, time.Since(began))
			return v, cerr
		case "ls":
			v, cerr := local.Dispatch(ctx, call)
			env.recordDispatchAnswer("ls", call, v, cerr, time.Since(began))
			return v, cerr
		case "stage.write":
			v, cerr := lane.stageWrite(call.Args)
			env.recordStageFailure(call, cerr, time.Since(began))
			return v, cerr
		case "stage.edit":
			v, cerr := lane.stageEdit(call.Args)
			env.recordStageFailure(call, cerr, time.Since(began))
			return v, cerr
		case "shell":
			return live.shell(ctx, call.Args)
		case "mcp.call":
			return live.mcpCall(ctx, call.Args)
		case "mcp.search":
			return live.mcpSearch(ctx, call.Args)
		case "mcp.describe":
			return live.mcpDescribe(ctx, call.Args)
		case "web.fetch":
			v, cerr := codemodeWebFetch(ctx, env, call.Args)
			env.recordDispatchAnswer("web", call, v, cerr, time.Since(began))
			return v, cerr
		case "web.search":
			v, cerr := codemodeWebSearch(ctx, env, call.Args)
			env.recordDispatchAnswer("web", call, v, cerr, time.Since(began))
			return v, cerr
		}
		api := "tools.read, tools.search, tools.ls, tools.batchRead, tools.stageWrite, tools.stageEdit, tools.shell, tools.mcp.search, tools.mcp.describe, tools.mcp.call, tools.web.search and tools.web.fetch"
		if stageOnly {
			api = "tools.read, tools.search, tools.ls, tools.stageWrite, tools.stageEdit, tools.batchRead, text() and log()"
		}
		cerr := &codemode.CallError{Class: "invalid_args", Message: fmt.Sprintf(
			"%q is not served in this build; the script API is %s", call.Name, api)}
		// The unknown-name refusal also happens before any lane; the block
		// names the capability the guest asked for and keeps the reason.
		env.recordDispatchRefusal(call, "host", cerr.Message, time.Since(began))
		return nil, cerr
	}
}

// mixedDisabled maps a live-only capability to the refusal the stage-only
// mixed surface returns for it: the message names the direct tool that serves
// the need, because in mixed mode that tool is declared right beside codemode.
func mixedDisabled(name string) (string, bool) {
	switch name {
	case "shell":
		return "tools.shell is disabled in mixed mode; use the direct shell tool instead", true
	case "mcp.call", "mcp.search", "mcp.describe":
		return "tools." + name + " is disabled in mixed mode; use the direct mcp tool instead", true
	case "web.fetch", "web.search":
		return "tools." + name + " is disabled in mixed mode; use the direct web tool instead", true
	}
	return "", false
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
	// journalBroken latches the state after Abort failed the journal over an
	// intent that never landed: the journal is started-but-terminal, so a later
	// effect must be refused before calling BeginLive again (the real journal
	// answers "begin already recorded" and the batch stays dead).
	journalBroken bool
	// intentSeqs marks the effect sequences whose content-free intent
	// actually reached the journal. An outcome record for any other
	// sequence (a refused shell whose before-hook never ran, after an
	// earlier effect opened the journal) has no intent to match and reads
	// on resume as a journal mismatch — the session would refuse to open.
	intentSeqs map[int]bool
}

func newLiveLane(env *Env, lane string) *liveLane {
	if lane == "" {
		lane = "stage"
	}
	return &liveLane{env: env, lane: lane, intentSeqs: map[int]bool{}}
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
	if l.journalBroken {
		return fmt.Errorf("the crash journal is no longer usable after an intent failure; the %s was not run (%s)", what, JournalRemedy)
	}
	if l.journalBegun {
		return nil
	}
	if l.env.Journal == nil {
		return fmt.Errorf("the crash journal could not be opened (verified exclusive ownership was not available); the %s was not run (%s)", what, JournalRemedy)
	}
	if err := l.env.Journal.BeginLive(); err != nil {
		return fmt.Errorf("the crash journal could not record this program before its first effect (%v); the %s was not run (%s)", err, what, journalRefusalRemedy(err))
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
		msg := "shell is available only in the live lane; run the command in a separate live program"
		l.refuseShell(raw, msg)
		return nil, &codemode.CallError{Class: "refused", Message: msg}
	}
	id, ok := l.env.nextEffect()
	if !ok {
		msg := "this call has no persistence identity (no journal-anchored outer tool_use entry), so a live command is refused rather than run unrecorded"
		l.refuseShell(raw, msg)
		return nil, &codemode.CallError{Class: "refused", Message: msg}
	}
	l.rows = append(l.rows, effectRow{Session: id.Session, Entry: id.Entry, Ordinal: id.Ordinal,
		Seq: id.Seq, Op: "shell", Outcome: effectNotStarted})
	idx := len(l.rows) - 1
	// The display block is this host operation's own facts: the submitted
	// command line, the effective cwd/timeout, the settle outcome, the exit
	// when known, the runner's pre-truncation output, and the elapsed time
	// around the whole invocation (approval included).
	var (
		displayOn     = l.env.displayOf() != nil
		displayCmd    string
		displayExit   *int
		displayOutput string
		displayReply  string
		displayBegan  time.Time
	)
	if displayOn {
		displayCmd = displayShellCommand(raw)
		displayBegan = time.Now()
		defer func() {
			l.env.recordDisplay(DisplayOp{
				Kind: "shell", Target: displayCmd, Command: displayCmd, Cwd: displayText(l.env.Root),
				Timeout: displayShellTimeout(raw), Outcome: l.rows[idx].Outcome, Cause: l.rows[idx].Cause,
				Exit: displayExit, Output: displayOutput, Reply: displayReply, Elapsed: time.Since(displayBegan),
			})
		}()
	}
	barrier, barrierCause := false, ""
	rep := (shellTool{}).run(ctx, l.env, raw, func() error {
		// The last admission: the command's approval question may have been
		// open when the user typed, and an answer does not outlive the run it
		// was asked for — so the barrier is read again here, before the
		// process exists (§4.2). The row is already this command's, and it
		// settles as refused.
		if cause := Interrupted(ctx, l.env); cause != "" {
			barrier, barrierCause = true, cause
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, effectCause(cause)
			return fmt.Errorf("%s; the command was not run", stoppedText(cause))
		}
		if err := l.beginJournal("command"); err != nil {
			barrier = true
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
			return err
		}
		if err := l.env.Journal.EffectIntent(JournalEffect{Seq: id.Seq, Op: "shell"}); err != nil {
			if len(l.intentSeqs) == 0 && l.env.Journal != nil {
				_ = l.env.Journal.Abort("intent failed")
				l.journalBroken = true
			}
			barrier = true
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
			return fmt.Errorf("the crash journal could not record this command's intent (%v); the command was not run", err)
		}
		l.intentSeqs[id.Seq] = true
		return nil
	})
	if displayOn {
		displayOutput = displayText(rep.Output)
	}
	if barrier {
		class := "refused"
		if barrierCause != "" {
			class = "cancelled"
		}
		if displayOn {
			displayReply = displayReplyText(rep.Content)
		}
		return nil, &codemode.CallError{Class: class, Message: rep.Content}
	}
	outcome, cause := settleShell(ctx, rep)
	l.rows[idx].Outcome, l.rows[idx].Cause = outcome, cause
	l.recordOutcome(id, "shell", outcome, cause)
	if rep.Started {
		// A command that actually started is this run's own evidence for the
		// command-claim rule; a refusal or a failed fork never reaches here.
		recordExecuted(l.env, llm.ToolCall{Name: "shell", Input: raw})
	}
	if displayOn {
		if outcome == effectCompleted && rep.Started {
			code := rep.ExitCode
			displayExit = &code
		} else {
			displayReply = displayReplyText(rep.Content)
		}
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
//
// It writes only for a sequence whose intent actually landed: an outcome with
// no matching intent is evidence the next resume cannot join, and it refuses
// the whole session instead of reporting the batch.
func (l *liveLane) recordOutcome(id EffectIdentity, op, outcome, cause string) {
	if !l.journalBegun || l.env.Journal == nil || !l.intentSeqs[id.Seq] {
		return
	}
	if err := l.env.Journal.EffectOutcome(JournalEffect{Seq: id.Seq, Op: op}, outcome, cause); err != nil {
		slog.Debug("live effect: outcome could not be journaled; a resume will report it unknown", "seq", id.Seq, "op", op, "err", err)
	}
}

// effectCause maps an admission cause to the effect ledger's own cause
// vocabulary (timeout|cancelled|transport|host, plus steer): a cancelled run
// reads as "cancelled" in a row, never as the barrier's short word, while a
// steer is its own cause — it is not a timeout and not a denial.
func effectCause(cause string) string {
	if cause == InterruptCancel {
		return "cancelled"
	}
	return cause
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
		msg := "tools.mcp.call is available only in the live lane; run the call in a separate live program"
		l.refuseMCP(raw, msg)
		return nil, &codemode.CallError{Class: "refused", Message: msg}
	}
	var a struct {
		Server string          `json:"server"`
		Tool   string          `json:"tool"`
		Args   json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		msg := "tools.mcp.call: " + err.Error()
		l.refuseMCP(raw, msg)
		return nil, &codemode.CallError{Class: "invalid_args", Message: msg}
	}
	if a.Server == "" || a.Tool == "" {
		msg := "tools.mcp.call needs server and tool"
		l.refuseMCP(raw, msg)
		return nil, &codemode.CallError{Class: "invalid_args", Message: msg}
	}
	if l.env.MCP == nil {
		msg := "no MCP servers are configured for this session, so there is nothing to call"
		l.refuseMCP(raw, msg)
		return nil, &codemode.CallError{Class: "refused", Message: msg}
	}
	// An MCP call is an external, unverifiable effect: it gets the same host
	// identity and crash-journal intent a live command gets.
	id, ok := l.env.nextEffect()
	if !ok {
		msg := "this call has no persistence identity (no journal-anchored outer tool_use entry), so a live MCP call is refused rather than run unrecorded"
		l.refuseMCP(raw, msg)
		return nil, &codemode.CallError{Class: "refused", Message: msg}
	}
	l.rows = append(l.rows, effectRow{Session: id.Session, Entry: id.Entry, Ordinal: id.Ordinal,
		Seq: id.Seq, Op: "mcp", Outcome: effectNotStarted})
	idx := len(l.rows) - 1
	// The display block records the proxy fact (outcome/cause) and the supplied
	// arguments — never the remote text, which is the server's answer, not host
	// observation.
	if l.env.displayOf() != nil {
		began := time.Now()
		target := displayText(a.Server) + "/" + displayText(a.Tool)
		args := displayArgs(raw)
		defer func() {
			l.env.recordDisplay(DisplayOp{Kind: "mcp", Target: target, Args: args,
				Outcome: l.rows[idx].Outcome, Cause: l.rows[idx].Cause, Elapsed: time.Since(began)})
		}()
	}
	input, err := json.Marshal(map[string]any{"action": "call", "server": a.Server, "tool": a.Tool, "args": a.Args})
	if err != nil {
		l.rows[idx].Outcome = effectNotStarted
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.mcp.call: " + err.Error()}
	}
	// The admission check before entering the proxy: a message queued before
	// dispatch stops the call without touching the journal (§4.2).
	if cause := Interrupted(ctx, l.env); cause != "" {
		l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, effectCause(cause)
		return nil, &codemode.CallError{Class: "cancelled", Message: stoppedText(cause) + "; the MCP call was not made"}
	}
	// The proxy's own approval question is the last consent point: a message
	// that arrived while it was open turns the answer into a denial, so the
	// call is refused before it reaches the server (§4.2) — the same
	// after-the-answer rule the shell's question gets.
	env := *l.env
	// The live lane journals this effect itself via WithMCPBeforeDispatch: the
	// proxy must not journal a second time inside it (P6b's direct path).
	env.Journal, env.JournalRequired = nil, false
	invalidated := ""
	if ask := env.Ask; ask != nil {
		env.Ask = func(ctx context.Context, q Question) Answer {
			a := ask(ctx, q)
			if b := Interrupted(ctx, &env); b != "" {
				invalidated = b
				return Deny
			}
			return a
		}
	}
	// The pre-dispatch barrier runs inside the proxy after validation,
	// server startup, and user approval, immediately before tools/call leaves
	// the process — so a crash during an approval prompt or a denied/invalid
	// call leaves no orphan EffectIntent in the crash journal (L-7).
	var barrier bool
	var barrierCause string
	var barrierErr error
	beforeDispatch := func() error {
		if cause := Interrupted(ctx, l.env); cause != "" {
			barrier, barrierCause = true, cause
			barrierErr = fmt.Errorf("%s; the MCP call was not made", stoppedText(cause))
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, effectCause(cause)
			return barrierErr
		}
		if err := l.beginJournal("MCP call"); err != nil {
			barrier = true
			barrierErr = err
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
			return err
		}
		if err := l.env.Journal.EffectIntent(JournalEffect{Seq: id.Seq, Op: "mcp"}); err != nil {
			if len(l.intentSeqs) == 0 && l.env.Journal != nil {
				_ = l.env.Journal.Abort("intent failed")
				l.journalBroken = true
			}
			barrier = true
			barrierErr = fmt.Errorf("the crash journal could not record this MCP call's intent (%v); it was not made", err)
			l.rows[idx].Outcome, l.rows[idx].Cause = effectRefused, "journal"
			return barrierErr
		}
		l.intentSeqs[id.Seq] = true
		return nil
	}
	// The proxy reports the host fact the model-facing text cannot carry:
	// whether the invocation reached the server at all.
	var fact MCPFact
	callCtx := WithMCPFact(ctx, func(f MCPFact) { fact = f })
	callCtx = WithMCPBeforeDispatch(callCtx, beforeDispatch)
	res := env.MCP.Run(callCtx, &env, input)
	if barrier {
		class := "refused"
		if barrierCause != "" {
			class = "cancelled"
		}
		return nil, &codemode.CallError{Class: class, Message: barrierErr.Error()}
	}
	outcome, cause := settleMCP(ctx, fact)
	if invalidated != "" && (outcome == effectRefused || outcome == effectNotStarted) {
		b := invalidated
		// The proxy's answer was invalidated by the barrier (or the request
		// never left because the run stopped admitting work): the row's cause
		// is the stop, not an unexplained denial, and the guest sees a stop.
		l.rows[idx].Outcome, l.rows[idx].Cause = outcome, effectCause(b)
		l.recordOutcome(id, "mcp", outcome, effectCause(b))
		return nil, &codemode.CallError{Class: "cancelled", Message: stoppedText(b) + "; the MCP call was not made"}
	}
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

// mcpIndex is the proxy's read-only index surface for the guest's discovery
// methods. A hand-built Env or a proxy from an older build may carry only
// MCPProxy; that is a host fact, not a guest argument error.
func (l *liveLane) mcpIndex(what string) (MCPIndex, *codemode.CallError) {
	if l.env.MCP == nil {
		return nil, &codemode.CallError{Class: "refused", Message: "no MCP servers are configured for this session, so there is nothing to " + what}
	}
	idx, ok := l.env.MCP.(MCPIndex)
	if !ok {
		return nil, &codemode.CallError{Class: "host", Message: "the MCP proxy in this build does not expose its tool index"}
	}
	return idx, nil
}

// mcpSearch reads the proxy's MCP tool index. An index read asks no approval
// question, and a cold start is the manager's own ensure→start handshake,
// which pauses the active clock itself — the live lane adds no second pause
// and no journal row (nothing was invoked, so there is no effect to reconcile).
func (l *liveLane) mcpSearch(ctx context.Context, raw json.RawMessage) (v json.RawMessage, cerr *codemode.CallError) {
	displayOn := l.env.displayOf() != nil
	var began time.Time
	if displayOn {
		began = time.Now()
		defer func() {
			l.recordMCPAnswer("mcp.search", raw, v, cerr, began)
		}()
	}
	if l.lane != "live" {
		return nil, &codemode.CallError{Class: "refused", Message: "tools.mcp.search is available only in the live lane; run the search in a separate live program"}
	}
	var a struct {
		Server string `json:"server"`
		Query  string `json:"query"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.mcp.search: " + err.Error()}
	}
	query := strings.TrimSpace(a.Query)
	if n := utf8.RuneCountInString(query); n < 2 {
		return nil, &codemode.CallError{Class: "invalid_args", Message: fmt.Sprintf(
			"tools.mcp.search needs a query of at least 2 characters, not %d", n)}
	}
	idx, cerr := l.mcpIndex("search")
	if cerr != nil {
		return nil, cerr
	}
	hits, err := idx.SearchIndex(ctx, a.Server, query)
	if err != nil {
		return nil, mcpIndexCallError(ctx, err)
	}
	if len(hits) > maxMCPHits {
		hits = hits[:maxMCPHits]
	}
	out := make([]MCPHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, MCPHit{Server: h.Server, Tool: h.Tool, Description: clipMCPDescription(h.Description)})
	}
	// The ABI (and docs/specs/codemode.md) declare {hits:[…]}: the reply is an
	// object, so a program written to the catalog reads s.hits, not s[0].
	return codemodeJSON(struct {
		Hits []MCPHit `json:"hits"`
	}{Hits: out})
}

// mcpDescribe reads one tool's description and input schema from the same
// index operation the proxy's action=describe uses. No approval question is
// asked and no effect is journaled.
func (l *liveLane) mcpDescribe(ctx context.Context, raw json.RawMessage) (v json.RawMessage, cerr *codemode.CallError) {
	displayOn := l.env.displayOf() != nil
	var began time.Time
	if displayOn {
		began = time.Now()
		defer func() {
			l.recordMCPAnswer("mcp.describe", raw, v, cerr, began)
		}()
	}
	if l.lane != "live" {
		return nil, &codemode.CallError{Class: "refused", Message: "tools.mcp.describe is available only in the live lane; run the describe in a separate live program"}
	}
	var a struct {
		Server string `json:"server"`
		Tool   string `json:"tool"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.mcp.describe: " + err.Error()}
	}
	if a.Server == "" || a.Tool == "" {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.mcp.describe needs server and tool"}
	}
	idx, cerr := l.mcpIndex("describe")
	if cerr != nil {
		return nil, cerr
	}
	info, err := idx.DescribeIndex(ctx, a.Server, a.Tool)
	if err != nil {
		return nil, mcpIndexCallError(ctx, err)
	}
	if info.Server == "" {
		info.Server = a.Server
	}
	if info.Tool == "" {
		info.Tool = a.Tool
	}
	return codemodeJSON(info)
}

// The guest search bounds: at most 20 hits, each description within 240 bytes.
// The frame carries 320 KB, so a search reply is never near the reply cap even
// when every server's index is large.
const (
	maxMCPHits          = 20
	mcpDescriptionBytes = 240
)

// clipMCPDescription keeps a hit's description inside the declared bound on a
// UTF-8 boundary: a clipped record is still JSON a program will parse.
func clipMCPDescription(s string) string {
	if len(s) <= mcpDescriptionBytes {
		return s
	}
	return codemode.ClipUTF8(s, mcpDescriptionBytes)
}

// mcpIndexCallError carries the proxy's typed index failure to the guest. The
// manager's text is unchanged, so an unknown server still lists the configured
// names and an unknown tool still says `use action=search`.
func mcpIndexCallError(ctx context.Context, err error) *codemode.CallError {
	var ie *MCPIndexError
	if errors.As(err, &ie) {
		class := ie.Class
		if class == "" {
			class = "host"
		}
		if class == "cancelled" && ActiveClockExpired(ctx) {
			// The program's own budget, not the user, stopped the read.
			class = "timeout"
		}
		return &codemode.CallError{Class: class, Message: ie.Message}
	}
	if c := mcpCancelCause(ctx); c != "" {
		return &codemode.CallError{Class: unknownClass(c), Message: err.Error()}
	}
	return &codemode.CallError{Class: "host", Message: err.Error()}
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
	// The guest reply carries the same bounded snippets the direct renderer
	// shows: one line, capped at webSnippetMax, never the provider's whole text.
	mapped := make([]webResult, 0, len(results))
	for _, r := range results {
		mapped = append(mapped, webResult{Title: r.Title, URL: r.URL, Snippet: cutWeb(webOneLine(r.Snippet), webSnippetMax)})
	}
	return codemodeJSON(struct {
		Query   string      `json:"query"`
		Results []webResult `json:"results"`
	}{Query: strings.TrimSpace(a.Query), Results: mapped})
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
