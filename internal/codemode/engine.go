package codemode

// The engine: a process-wide wazero runtime and compiled reactor, a fresh guest
// instance and one execution slot per program (§3, §6). WASM initialization is
// lazy: creating an Engine compiles nothing and touches no file.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// ErrNoReactor means this build has no reactor artifact. The shipped binary
// embeds reactor/qjs-moca-reactor.wasm (reactor/BUILD.md); a build without it
// must fail loudly instead of pretending to run a program.
var ErrNoReactor = errors.New("codemode: the reactor WASM is not embedded in this build (see internal/codemode/reactor/BUILD.md)")

// The deadline band. A non-positive request falls back to the default, and
// clampTimeout pulls every request back into the band before the program
// starts: no caller-supplied value can extend the configured bound.
const (
	DefaultTimeout = 10 * time.Second
	MinTimeout     = 1 * time.Second
	MaxTimeout     = 30 * time.Second
)

// The per-program budgets of §3.1's settings table, with the slice's ceilings.
const (
	DefaultMaxCalls        = 64
	MinMaxCalls            = 1
	MaxMaxCalls            = 256
	DefaultMaxOutputBytes  = 32768
	MinMaxOutputBytes      = 1
	MaxMaxOutputBytes      = 65536
	DefaultMaxInspectBytes = 256 << 20
)

// Options are one program's per-execution limits. A zero field means the
// default above; explicit values are clamped into the documented band.
//
//	Timeout         active wall-clock allowance for the whole program
//	MaxCalls        attempted host calls (invalid, refused and batch items count)
//	MaxOutputBytes  combined explicit return, text and log bytes
//	MaxInspectBytes cumulative reply bytes one program may read
type Options struct {
	Timeout         time.Duration
	MaxCalls        int
	MaxOutputBytes  int
	MaxInspectBytes int64
	// Admit is the run's admission barrier (§4.2): "" admits a capability
	// frame, any other value names why the run must stop admitting new work —
	// a queued steering message ("steer") or a pending cancel ("cancel"). It
	// is consulted before every capability frame and before every batch
	// element, and the first cause latches: a program that catches the
	// refusal cannot start more work, and the stop is reported even when the
	// guest returns normally. A nil Admit admits everything (every engine use
	// that is not inside an agent run).
	Admit func() string
}

func (o Options) norm() Options {
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	o.Timeout = min(max(o.Timeout, MinTimeout), MaxTimeout)
	if o.MaxCalls <= 0 {
		o.MaxCalls = DefaultMaxCalls
	}
	o.MaxCalls = min(max(o.MaxCalls, MinMaxCalls), MaxMaxCalls)
	if o.MaxOutputBytes <= 0 {
		o.MaxOutputBytes = DefaultMaxOutputBytes
	}
	o.MaxOutputBytes = min(max(o.MaxOutputBytes, MinMaxOutputBytes), MaxMaxOutputBytes)
	if o.MaxInspectBytes <= 0 {
		o.MaxInspectBytes = DefaultMaxInspectBytes
	}
	return o
}

// CallError is a classified guest failure. Class is one of the §Failure ABI
// classes; Line is the guest line when the runtime reported one — the reactor
// reads `lineNumber` from the exception, which QuickJS does not define on error
// objects, so in practice Line is 0 today. The field and the wire key stay: the
// ABI carries it, and a guest can raise `{class, message, lineNumber}` itself.
// A real line needs the reactor's envelope to carry the stack (a reactor
// change), not a Go-side guess.
type CallError struct {
	Class   string `json:"class"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

func (e *CallError) Error() string {
	if e == nil {
		return ""
	}
	if e.Line > 0 {
		return fmt.Sprintf("%s (line %d): %s", e.Class, e.Line, e.Message)
	}
	return e.Class + ": " + e.Message
}

// Result is the accepted output of one program. Texts and Logs are host-owned
// copies taken as the program ran, so a later trap loses only the epilogue.
// Calls and Bytes are the host's own accounting, never the program's claim.
//
// Status and Message come from the private completion object §3.2 requires:
// "ok" when the program returned a value JSON can carry, "unserializable"
// when it did not (a cycle, a BigInt, a function). A value that cannot cross
// the bridge is a typed status, never a silent null.
type Result struct {
	Value   json.RawMessage
	Texts   []string
	Logs    []string
	Calls   int
	Bytes   int64
	Status  string
	Message string
	// Stop is the admission cause that stopped the program ("" when it ran to
	// its own end). The engine reports it as a `cancelled` call error too: a
	// stop is the program's cause, never a guest-named class.
	Stop string
}

// The completion statuses. CompletionVersion is the private object's version;
// Go refuses any other, so a future wrapper cannot be mistaken for this one.
const (
	CompletionVersion    = 1
	StatusOK             = "ok"
	StatusUnserializable = "unserializable"
)

// Engine owns the process-wide runtime, the compiled module and the slot.
// Creating it compiles nothing and opens no workspace root.
type Engine struct {
	mu       sync.Mutex
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	busy     bool
}

var (
	defaultOnce   sync.Once
	defaultEngine *Engine
)

// DefaultEngine returns the process-wide handle. WASM initialization stays
// lazy: the first Execute compiles the module.
func DefaultEngine() *Engine {
	defaultOnce.Do(func() { defaultEngine = &Engine{} })
	return defaultEngine
}

// reactorBytes is the embedded artifact: quickjs-ng v0.9.0 plus moca_host.c,
// built by reactor/build.sh (wasi-sdk 29.0). VerifyModule checks it against
// abi.json at first use and in the pin test.
//
//go:embed reactor/qjs-moca-reactor.wasm
var reactorBytes []byte

// clampTimeout clamps a requested program timeout into the documented band.
func clampTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return DefaultTimeout
	}
	return min(max(timeout, MinTimeout), MaxTimeout)
}

// stopMessage is the model-facing fact of a latched admission stop: what
// happened, and that nothing was applied. The cause string is the run's own
// (tools.InterruptSteer / tools.InterruptCancel), carried verbatim so the tool
// layer can report which one it was.
func stopMessage(cause string) string {
	switch cause {
	case "steer":
		return "the user sent a message while this program ran, so no new work was started; admitted effects are reported in this result and no staged file was applied"
	case "cancel":
		return "the run was cancelled, so no new work was started; admitted effects are reported in this result and no staged file was applied"
	}
	return "the run stopped admitting new work (" + cause + "); no staged file was applied"
}

// errBudgetExhausted is the active-work budget's own cancel cause: it is how
// the engine tells "the program ran too long" from "the caller cancelled",
// which context.Canceled alone cannot.
var errBudgetExhausted = errors.New("codemode: the active work budget is exhausted")

// Clock is one program's active-work budget as a host callback sees it (§3).
// Pause suspends the budget for a scoped wait and returns the resume, which
// the caller must run on every path. Exactly two waits may suspend it — a
// real interactive permission answer and the MCP manager's cold start
// handshake — and everything else (a warm cache hit, lock contention, model
// classification, the remote invocation itself) runs on it.
type Clock interface {
	Pause() func()
	Expired() bool
}

type clockKey struct{}

// ClockFrom returns the active clock the engine attached to this execution's
// context. It is absent outside a running program, so a caller can treat it
// as an optional seam.
func ClockFrom(ctx context.Context) (Clock, bool) {
	c, ok := ctx.Value(clockKey{}).(Clock)
	return c, ok
}

// activeClock is a cancellable budget instead of a context deadline: a
// deadline inherited by the Wasm call cannot be re-armed, so the two waits
// the contract names would run down the guest's clock. The timer is stopped
// while paused and re-armed with what remains; the parent's own deadline is
// never extended.
type activeClock struct {
	mu        sync.Mutex
	ctx       context.Context
	cancel    context.CancelCauseFunc
	remaining time.Duration
	armedAt   time.Time
	timer     *time.Timer
	paused    int
	expired   bool
	stopped   bool
}

func newActiveClock(parent context.Context, budget time.Duration) *activeClock {
	if budget <= 0 {
		budget = DefaultTimeout
	}
	ctx, cancel := context.WithCancelCause(parent)
	c := &activeClock{ctx: ctx, cancel: cancel, remaining: budget, armedAt: time.Now()}
	c.timer = time.AfterFunc(c.remaining, c.fire)
	return c
}

// fire expires the budget. A timer that fires while a pause is held — or
// after the clock stopped — changes nothing: the elapsed time before the
// pause was already charged by Pause, and the resume re-arms what is left.
func (c *activeClock) fire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || c.expired || c.paused > 0 {
		return
	}
	c.remaining = 0
	c.expired = true
	c.cancel(errBudgetExhausted)
}

func (c *activeClock) Pause() func() {
	c.mu.Lock()
	if c.stopped || c.expired {
		c.mu.Unlock()
		return func() {}
	}
	c.paused++
	if c.paused == 1 {
		if c.timer != nil {
			c.timer.Stop()
		}
		c.remaining -= time.Since(c.armedAt)
		if c.remaining <= 0 {
			c.remaining = 0
			c.expired = true
			c.cancel(errBudgetExhausted)
		}
	}
	c.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.paused == 0 {
				return
			}
			c.paused--
			if c.paused == 0 && !c.stopped && !c.expired {
				c.armedAt = time.Now()
				c.timer = time.AfterFunc(c.remaining, c.fire)
			}
		})
	}
}

func (c *activeClock) Expired() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.expired
}

// stop ends the program's clock and releases its context. It is not an
// expiry: the run already returned, and cancelling with a private cause keeps
// a post-run host callback from reading it as the program's timeout.
func (c *activeClock) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return
	}
	c.stopped = true
	if c.timer != nil {
		c.timer.Stop()
	}
	c.cancel(errClockStopped)
}

var errClockStopped = errors.New("codemode: the program's clock stopped")

// Execute runs one program. The slot is non-blocking: a second caller gets
// `busy` rather than a queue, because a program that waits is indistinguishable
// from one that hangs.
func (e *Engine) Execute(ctx context.Context, src string, dispatch DispatchFunc, opts Options) (Result, *CallError) {
	if len(reactorBytes) == 0 {
		return Result{}, &CallError{Class: "crash", Message: ErrNoReactor.Error()}
	}
	if dispatch == nil {
		return Result{}, &CallError{Class: "script", Message: "no dispatcher"}
	}
	opts = opts.norm()

	e.mu.Lock()
	if e.busy {
		e.mu.Unlock()
		return Result{}, &CallError{Class: "busy", Message: "another program is running"}
	}
	e.busy = true
	e.mu.Unlock()
	// Release the slot only after all host work has unwound: a dispatch already
	// in flight may still return, and a second program must not see the process
	// mid-call.
	defer func() {
		e.mu.Lock()
		e.busy = false
		e.mu.Unlock()
	}()

	// Compile and instantiate under the CALLER's context, not the program's
	// deadline: the first execution in a process pays for the module compile,
	// and charging that to a 1 s budget would fail a program that runs in
	// milliseconds.
	inst, cerr := e.instance(ctx)
	if cerr != nil {
		// Cancellation during the first compile/instantiation is not a reactor
		// crash: no program ran, and the caller's cancellation is its own cause.
		if ctx.Err() != nil {
			return Result{}, &CallError{Class: "cancelled", Message: "the program was cancelled before it started"}
		}
		return Result{}, cerr
	}
	defer inst.close(context.Background())

	// The active budget starts when the program does, after the compile and
	// instance work that runs on the caller's context. A host callback may
	// suspend it through ClockFrom for the two waits §3 names.
	clk := newActiveClock(ctx, opts.Timeout)
	defer clk.stop()
	cctx := context.WithValue(clk.ctx, clockKey{}, clk)
	return inst.run(cctx, src, dispatch, opts)
}

// instance compiles the module once and creates one guest for this program.
func (e *Engine) instance(ctx context.Context) (*instance, *CallError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rt == nil {
		// Both gates run before the runtime exists: a reactor that violates the
		// ABI, or a prelude that drifted from it, must fail here and not inside
		// a user's session.
		if err := VerifyModule(reactorBytes); err != nil {
			return nil, &CallError{Class: "crash", Message: err.Error()}
		}
		if err := VerifyPrelude(renderedPrelude); err != nil {
			return nil, &CallError{Class: "crash", Message: err.Error()}
		}
		rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
			WithMemoryLimitPages(uint32(TheABI.Limits.LinearMemoryPages)).
			WithCloseOnContextDone(true))
		// WASI is instantiated for the handful of calls the reactor imports
		// (clock, fd_write for its own diagnostics, random). Its stdio is
		// discarded: a program's output reaches the model through the bridge,
		// never through our stdout.
		if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
			rt.Close(ctx)
			return nil, &CallError{Class: "crash", Message: "instantiate wasi: " + err.Error()}
		}
		if err := registerHost(ctx, rt); err != nil {
			rt.Close(ctx)
			return nil, &CallError{Class: "crash", Message: err.Error()}
		}
		compiled, err := rt.CompileModule(ctx, reactorBytes)
		if err != nil {
			rt.Close(ctx)
			return nil, &CallError{Class: "crash", Message: "compile reactor: " + err.Error()}
		}
		e.rt, e.compiled = rt, compiled
	}
	// A reactor is initialized, never started: _initialize runs, _start must not.
	mod, err := e.rt.InstantiateModule(ctx, e.compiled, wazero.NewModuleConfig().
		WithStartFunctions("_initialize").
		WithStdout(io.Discard).WithStderr(io.Discard))
	if err != nil {
		return nil, &CallError{Class: "crash", Message: "instantiate reactor: " + err.Error()}
	}
	inst := &instance{mod: mod}
	if cerr := inst.init(ctx); cerr != nil {
		inst.close(ctx)
		return nil, cerr
	}
	return inst, nil
}

// instance is one guest: its exports plus the scratch buffer qjs_run writes the
// envelope into.
type instance struct {
	mod     api.Module
	mem     api.Memory
	qjsRun  api.Function
	allocFn api.Function
	freeFn  api.Function
	outPtr  uint32
	outCap  uint32
}

func (in *instance) init(ctx context.Context) *CallError {
	in.mem = in.mod.Memory()
	in.qjsRun = in.mod.ExportedFunction("qjs_run")
	in.allocFn = in.mod.ExportedFunction("moca_alloc")
	in.freeFn = in.mod.ExportedFunction("moca_free")
	initFn := in.mod.ExportedFunction("qjs_init")
	for name, fn := range map[string]api.Function{
		"qjs_run": in.qjsRun, "moca_alloc": in.allocFn, "qjs_init": initFn,
		"qjs_destroy": in.mod.ExportedFunction("qjs_destroy"),
	} {
		if fn == nil {
			return &CallError{Class: "crash", Message: "reactor has no " + name}
		}
	}
	results, err := initFn.Call(ctx, uint64(TheABI.Limits.JSHeapBytes), uint64(TheABI.Limits.JSStackBytes))
	if err != nil {
		return &CallError{Class: "crash", Message: "qjs_init: " + err.Error()}
	}
	if len(results) != 1 || int32(results[0]) != 0 {
		return &CallError{Class: "crash", Message: "qjs_init refused the heap/stack limits"}
	}
	capacity := uint64(TheABI.Limits.ResponseBytes)
	res, err := in.allocFn.Call(ctx, capacity)
	if err != nil || len(res) != 1 {
		return &CallError{Class: "crash", Message: "moca_alloc for the result buffer failed"}
	}
	in.outPtr, in.outCap = uint32(res[0]), uint32(capacity)
	return nil
}

func (in *instance) close(ctx context.Context) {
	if in.mod != nil {
		_ = in.mod.Close(ctx)
	}
}

// completionHead opens the program's own async function inside the trusted
// completion wrapper. The model source is not spliced into the wrapper: it is
// passed as a JSON string literal (encoded by Go) and compiled separately with
// the AsyncFunction constructor, which runs in the global scope. A `});` in
// the program therefore cannot close the wrapper, and the wrapper's bindings —
// __done, __str, __v — are not reachable from model code.
//
// __done captures the intrinsics it uses before any model source runs, and
// builds the completion object on a null prototype: a program cannot forge a
// successful completion by replacing JSON.stringify or defining
// Object.prototype.toJSON.
const completionHead = `;return (async () => {` +
	` const __str = JSON.stringify, __par = JSON.parse, __create = Object.create, __String = String;` +
	` const __AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;` +
	` const __bad = (v, seen) => {` +
	`  const t = typeof v;` +
	`  if (t === "function" || t === "symbol" || t === "bigint") { return t; }` +
	`  if (v === null || t !== "object") { return ""; }` +
	`  if (seen.has(v)) { return "a circular reference"; }` +
	`  seen.add(v); let r = "";` +
	`  if (Array.isArray(v)) { for (let i = 0; i < v.length; i++) { r = __bad(v[i], seen); if (r) { return r; } } }` +
	`  else { const ks = Object.keys(v); for (let i = 0; i < ks.length && !r; i++) { if (ks[i] !== "toJSON") { r = __bad(v[ks[i]], seen); } } }` +
	`  seen.delete(v); return r;` +
	` };` +
	` const __done = (v) => {` +
	` let status = "ok", value = null, message = "";` +
	` if (v === undefined) { v = null; }` +
	// JSON.stringify silently turns a nested function, symbol or BigInt into
	// null (or throws on a cycle): walk the value first so a return is never
	// reported as ok with a member the caller cannot see. A toJSON key is
	// skipped — JSON.stringify calls it, so its function is not a value in the
	// result (a Date must stay serializable).
	` let bad = ""; try { bad = __bad(v, new Set()); } catch (e) { bad = "an unreadable value"; }` +
	` if (bad) { status = "unserializable"; message = "the program returned a value JSON cannot carry (" + bad + ")"; }` +
	` else { try { const s = __str(v);` +
	` if (s === undefined) { status = "unserializable"; message = "the program returned a function or symbol, which JSON cannot carry"; }` +
	` else { value = __par(s); }` +
	` } catch (e) { status = "unserializable"; message = "the program returned a value JSON cannot carry: " + (e && e.message ? e.message : __String(e)); } }` +
	` const o = __create(null); o.moca = 1; o.status = status; o.value = value; o.message = message; return o;` +
	` }; const __src = `

// completionTail closes the wrapper: compile the program from its string,
// await it and settle with the trusted completion object.
const completionTail = `; const __v = await __AsyncFunction(__src)(); return __done(__v); })()`

// run copies the source in, calls qjs_run and decodes the envelope. The host
// keeps the accepted events, so a trap still returns what the program already
// printed (§Failure ABI).
func (in *instance) run(ctx context.Context, src string, dispatch DispatchFunc, opts Options) (Result, *CallError) {
	if len(src) > TheABI.Limits.RequestBytes {
		return Result{}, &CallError{Class: "limit", Message: "the program is larger than 64 KiB"}
	}
	cctx, st := withHost(ctx, dispatch, opts)
	cctx = withMemory(cctx, in.mem)

	// The prelude is prepended on the Go side, and the program is compiled by
	// the trusted wrapper from a JSON string, so its text cannot escape the
	// wrapper's syntax or reach its bindings (§3.2).
	programLit, jerr := json.Marshal(src)
	if jerr != nil {
		return Result{}, &CallError{Class: "invalid_args", Message: "the program could not be encoded: " + jerr.Error()}
	}
	full := renderedPrelude + completionHead + string(programLit) + completionTail
	srcPtr, cerr := in.write(cctx, []byte(full))
	if cerr != nil {
		return Result{}, cerr
	}
	defer in.free(cctx, srcPtr)
	lenPtr, cerr := in.alloc(cctx, 4)
	if cerr != nil {
		return Result{}, cerr
	}
	defer in.free(cctx, lenPtr)

	res, err := in.qjsRun.Call(cctx, uint64(srcPtr), uint64(len(full)),
		uint64(in.outPtr), uint64(in.outCap), uint64(lenPtr))
	out := Result{Texts: st.snapshotTexts(), Logs: st.snapshotLogs(), Calls: st.snapshotCalls(), Bytes: st.snapshotBytes()}
	if err != nil {
		// A stop that latched before the trap is the program's cause.
		if stop := st.stop(); stop != "" {
			out.Stop = stop
			return out, &CallError{Class: "cancelled", Message: stopMessage(stop)}
		}
		// A trap or a deadline: wasm is gone, but the host already owns what
		// the program emitted.
		if cctx.Err() != nil {
			// The active budget's expiry and the caller's own deadline are
			// both timeouts; a caller/steering cancellation is its own cause.
			// A live effect's outcome is unknown either way.
			if cause := context.Cause(cctx); errors.Is(cause, errBudgetExhausted) ||
				errors.Is(cause, context.DeadlineExceeded) {
				return out, &CallError{Class: "timeout", Message: "the program exceeded its deadline"}
			}
			return out, &CallError{Class: "cancelled", Message: "the program was cancelled"}
		}
		if latched := st.latched(); latched != "" {
			return out, &CallError{Class: "limit", Message: latched}
		}
		return out, &CallError{Class: "crash", Message: err.Error()}
	}
	status := int32(res[0])
	n := readU32(in, lenPtr)
	if int(n) > TheABI.Limits.ResponseBytes {
		return out, &CallError{Class: "crash", Message: "the reactor reported an oversized envelope"}
	}
	var raw []byte
	if n > 0 {
		var ok bool
		if raw, ok = in.mem.Read(in.outPtr, n); !ok {
			return out, &CallError{Class: "crash", Message: "the reactor returned an unreadable envelope"}
		}
	}
	decoded, cerr := decodeEnvelope(st, status, raw)
	decoded.Texts, decoded.Logs = out.Texts, out.Logs
	decoded.Calls, decoded.Bytes = out.Calls, out.Bytes
	if cerr != nil {
		return decoded, cerr
	}
	// A latched host fact is not cleared by a successful return: the program
	// overran a resource even if it caught the refusal.
	if latched := st.latched(); latched != "" {
		return decoded, &CallError{Class: "limit", Message: latched}
	}
	// A latched admission stop is a host fact the guest cannot clear by
	// catching the refusal (§4.2): it is the program's cause, reported with
	// the output the program had already produced.
	if stop := st.stop(); stop != "" {
		decoded.Stop = stop
		return decoded, &CallError{Class: "cancelled", Message: stopMessage(stop)}
	}
	// maxOutputBytes covers the explicit return together with text and log.
	if emitted := st.outputBytes(); len(decoded.Value)+emitted > opts.MaxOutputBytes {
		return decoded, &CallError{Class: "limit", Message: fmt.Sprintf(
			"the program returned %d bytes after emitting %d; the output budget is %d",
			len(decoded.Value), emitted, opts.MaxOutputBytes)}
	}
	return decoded, nil
}

// write copies b into guest memory through moca_alloc, so the guest owns the
// copy before it can observe it change.
func (in *instance) write(ctx context.Context, b []byte) (uint32, *CallError) {
	if len(b) == 0 {
		b = []byte{0} // a zero-length allocation is not a pointer the guest can use
	}
	ptr, cerr := in.alloc(ctx, uint64(len(b)))
	if cerr != nil {
		return 0, cerr
	}
	if !in.mem.Write(ptr, b) {
		return 0, &CallError{Class: "crash", Message: "the program buffer is outside guest memory"}
	}
	return ptr, nil
}

func (in *instance) alloc(ctx context.Context, n uint64) (uint32, *CallError) {
	res, err := in.allocFn.Call(ctx, n)
	if err != nil || len(res) != 1 {
		return 0, &CallError{Class: "oom", Message: "moca_alloc failed"}
	}
	return uint32(res[0]), nil
}

func (in *instance) free(ctx context.Context, ptr uint32) {
	if in.freeFn != nil {
		_, _ = in.freeFn.Call(ctx, uint64(ptr))
	}
}

func readU32(in *instance, ptr uint32) uint32 {
	b, ok := in.mem.Read(ptr, 4)
	if !ok {
		return 0
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// envelope is the reactor's epilogue: the program's value and a classified
// error, as the guest wrote them. Texts and logs come from the host, not from
// here — the reactor does not own them.
type envelope struct {
	Value json.RawMessage `json:"value"`
	Error *guestError     `json:"error"`
}

type guestError struct {
	Class   string `json:"class"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

// classFromStatus settles the class of a guest failure. The STATUS decides the
// classes only the host can know (syntax, oom, limit); the guest-named class is
// consulted last and always through the allowlist, so a script that throws
// {class:"syntax"} on a runtime error still reads as `script`.
func classFromStatus(status int32, guestNamed string) string {
	switch status {
	case 1:
		return "syntax"
	case 3:
		return "oom"
	case 4, 5:
		return "limit"
	}
	return classOf(guestNamed)
}

// decodeEnvelope turns qjs_run's status and buffer into the Go result. A status
// 0 with no usable envelope is a failure, not a successful null (§3.2).
func decodeEnvelope(st *hostState, status int32, raw []byte) (Result, *CallError) {
	var out Result
	if len(raw) == 0 {
		if status == 0 {
			return out, &CallError{Class: "crash", Message: "the reactor reported success without an envelope"}
		}
		return out, &CallError{Class: statusClass(status), Message: "the program failed"}
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return out, &CallError{Class: "crash", Message: "the reactor returned a malformed envelope"}
	}
	if env.Error != nil {
		class := classFromStatus(status, env.Error.Class)
		if class == "script" {
			// A host refusal keeps its class through the guest's rethrow, but
			// only when the host really sent that class and message.
			if c, ok := st.faultClass(env.Error.Class, env.Error.Message); ok {
				class = c
			}
		}
		return out, &CallError{Class: class, Message: env.Error.Message, Line: env.Error.Line}
	}
	if status != 0 {
		return out, &CallError{Class: statusClass(status), Message: "the program failed"}
	}
	completion, cerr := decodeCompletion(env.Value)
	if cerr != nil {
		return out, cerr
	}
	out.Value, out.Status, out.Message = completion.Value, completion.Status, completion.Message
	if out.Value == nil {
		out.Value = json.RawMessage("null")
	}
	if out.Status == StatusUnserializable {
		// A non-JSON result is failure, not a successful null (§3.2).
		return out, &CallError{Class: StatusUnserializable, Message: out.Message}
	}
	return out, nil
}

// completion is the private object the trusted wrapper settles with. Only its
// value slot ever reaches the model; the status and message are host facts.
type completion struct {
	Version int             `json:"moca"`
	Status  string          `json:"status"`
	Value   json.RawMessage `json:"value"`
	Message string          `json:"message"`
}

// decodeCompletion strictly validates the completion object: a missing object,
// an unknown version, an unknown status or a missing field is a crash — never
// a successful null and never a value guessed from a malformed envelope.
func decodeCompletion(raw json.RawMessage) (completion, *CallError) {
	var c completion
	if len(raw) == 0 || string(raw) == "null" {
		return c, &CallError{Class: "crash", Message: "the reactor returned no completion object"}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, &CallError{Class: "crash", Message: "the reactor returned a malformed completion object"}
	}
	if c.Version != CompletionVersion {
		return c, &CallError{Class: "crash", Message: fmt.Sprintf(
			"the completion object is version %d; this build speaks version %d", c.Version, CompletionVersion)}
	}
	switch c.Status {
	case StatusOK:
		if c.Message != "" {
			return c, &CallError{Class: "crash", Message: "a successful completion carries a message"}
		}
	case StatusUnserializable:
		if c.Message == "" {
			return c, &CallError{Class: "crash", Message: "an unserializable completion carries no message"}
		}
	default:
		return c, &CallError{Class: "crash", Message: fmt.Sprintf("unknown completion status %q", c.Status)}
	}
	return c, nil
}

// statusClass maps qjs_run's status codes. 4 (job limit) and 5 (output too
// large) are both `limit`; anything unknown is `crash`, never a silent success.
func statusClass(status int32) string {
	switch status {
	case 1:
		return "syntax"
	case 2:
		return "script"
	case 3:
		return "oom"
	case 4, 5:
		return "limit"
	default:
		return "crash"
	}
}

// registerHost installs the single import the reactor is allowed: moca.invoke.
// The dispatcher is taken from the CALL context, never from a process global,
// because the host module is registered once per runtime while executions
// differ.
func registerHost(ctx context.Context, rt wazero.Runtime) error {
	_, err := rt.NewHostModuleBuilder("moca").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, reqPtr, reqLen, resPtr, resCap uint32) int32 {
			return hostInvoke(ctx, reqPtr, reqLen, resPtr, resCap)
		}).
		Export("invoke").
		Instantiate(ctx)
	return err
}
