package codemode

// End-to-end fixtures: a real program through the real reactor. These are the
// gate the slice asks for — an artifact that passes VerifyModule but cannot run
// a program is not a deliverable.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recorder is a dispatcher that answers what a scenario asked for and records
// every frame, so a refusal can be proved to have reached no host work at all.
type recorder struct {
	calls  []Call
	reply  json.RawMessage
	byName map[string]json.RawMessage
	err    *CallError
	errBy  map[string]*CallError
}

func (r *recorder) dispatch(_ context.Context, c Call) (json.RawMessage, *CallError) {
	r.calls = append(r.calls, c)
	if r.err != nil {
		return nil, r.err
	}
	if e, ok := r.errBy[c.Name]; ok {
		return nil, e
	}
	if v, ok := r.byName[c.Name]; ok {
		return v, nil
	}
	if r.reply != nil {
		return r.reply, nil
	}
	return json.RawMessage(`{"content":"fixture","complete":true}`), nil
}

func run(t *testing.T, src string, rec *recorder, opts Options) (Result, *CallError) {
	t.Helper()
	if len(reactorBytes) == 0 {
		t.Skip("no reactor artifact")
	}
	// DefaultEngine, not a fresh one: production uses the process-wide engine,
	// and it compiles the module once.
	return DefaultEngine().Execute(context.Background(), src, rec.dispatch, opts)
}

// A program that touches nothing but the language still has to run: this proves
// the runtime, the heap limits and the envelope, with no host call at all.
func TestFixtureArithmetic(t *testing.T) {
	rec := &recorder{}
	res, cerr := run(t, `return {sum: 40 + 2, tag: "ok"}`, rec, Options{})
	if cerr != nil {
		t.Fatalf("unexpected error: %v", cerr)
	}
	if got := strings.TrimSpace(string(res.Value)); got != `{"sum":42,"tag":"ok"}` {
		t.Fatalf("value = %s", got)
	}
	// A bare expression is not the answer: a program returns, it does not
	// evaluate to a value.
	bare, cerr := run(t, `({sum: 40 + 2})`, rec, Options{})
	if cerr != nil {
		t.Fatalf("bare expression: %v", cerr)
	}
	if got := strings.TrimSpace(string(bare.Value)); got != "null" {
		t.Fatalf("bare expression value = %s, want null", got)
	}
	if len(rec.calls) != 0 {
		t.Fatalf("a pure program reached the host: %v", rec.calls)
	}
}

// A return JSON cannot carry is a typed completion status, never a silent
// null: a cycle and a BigInt both come back as `unserializable` with a
// message, and the failure is not a success.
func TestFixtureUnserializableCompletion(t *testing.T) {
	rec := &recorder{}
	cases := []struct {
		name string
		src  string
	}{
		{"cycle", `const o = {a: 1}; o.self = o; return o`},
		{"bigint", `return {n: 10n}`},
		{"root bigint", `return 10n`},
		{"function", `return function () {}`},
		// JSON.stringify turns a nested function or symbol into null without
		// throwing: walking the value is the only way to fail these.
		{"nested function", `return [1, function () { return 2; }, 3]`},
		{"nested symbol", `return {ok: 1, deep: {s: Symbol("x")}}`},
		// Non-finite numbers have no JSON representation: stringify would
		// silently turn them into null and the run would read as a success.
		{"NaN", `return NaN`},
		{"Infinity", `return Infinity`},
		{"negative Infinity", `return -Infinity`},
		{"division by zero", `return 0/0`},
		{"nested NaN", `return {n: 0/0}`},
	}
	for _, tc := range cases {
		res, cerr := run(t, tc.src, rec, Options{})
		if cerr == nil || cerr.Class != StatusUnserializable {
			t.Fatalf("%s: completion = %+v / %v, want unserializable", tc.name, res, cerr)
		}
		if res.Status != StatusUnserializable || res.Message == "" {
			t.Fatalf("%s: status = %q message = %q", tc.name, res.Status, res.Message)
		}
		if got := strings.TrimSpace(string(res.Value)); got != "null" {
			t.Fatalf("%s: value = %s, want null", tc.name, got)
		}
	}
	// A deliberate JSON null and a bare return are both `ok` with a null value.
	for _, src := range []string{`return null`, `return;`, `({ignored: 1})`} {
		res, cerr := run(t, src, rec, Options{})
		if cerr != nil || res.Status != StatusOK {
			t.Fatalf("%s: completion = %+v / %v, want ok", src, res, cerr)
		}
		if got := strings.TrimSpace(string(res.Value)); got != "null" {
			t.Fatalf("%s: value = %s, want null", src, got)
		}
	}
}

// A return is observed once: the getter that produces a member is called by
// the serialization, not by a separate validation walk, and a toJSON method is
// the ordinary conversion (so a BigInt behind it serializes like
// JSON.stringify). An unconverted nested function or BigInt still refuses.
func TestFixtureCompletionIsSerializedOnce(t *testing.T) {
	rec := &recorder{}
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"getter called once", `let n = 0; const o = { get count() { if (++n > 1) { throw new Error("getter called twice"); } return 1; } }; return o;`, `{"count":1}`},
		{"toJSON converts a BigInt", `return { toJSON() { return 10n.toString(); }, n: 10n, tag: "x" };`, `"10"`},
		{"nested date", `return {d: new Date(0)};`, `{"d":"1970-01-01T00:00:00.000Z"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, cerr := run(t, tc.src, rec, Options{})
			if cerr != nil || res.Status != StatusOK {
				t.Fatalf("completion = %+v / %v, want ok", res, cerr)
			}
			if got := strings.TrimSpace(string(res.Value)); got != tc.want {
				t.Fatalf("value = %s, want %s", got, tc.want)
			}
		})
	}
	// The one-pass serialization must not silently accept the shapes the old
	// walk rejected on purpose.
	for _, src := range []string{
		`return {ok: {toJSON() { return 5; }}, bad: function () {}}`,
		`return {ok: {toJSON() { return 5; }}, bad: 10n}`,
		`return { get bad() { return function () {}; } }`,
	} {
		res, cerr := run(t, src, rec, Options{})
		if cerr == nil || cerr.Class != StatusUnserializable || res.Status != StatusUnserializable {
			t.Fatalf("%s: completion = %+v / %v, want unserializable", src, res, cerr)
		}
	}
}

// A local refusal — an oversize frame, or an argument JSON cannot encode —
// never reaches the host, so it must not consume a frame id: the next call
// still arrives as id 1 and the program continues after catching the error.
// The host never advances past a gap, so a burned id would end the program.
func TestFixtureALocalLimitDoesNotBurnTheFrameID(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"oversize frame", `let caught = "";
try { await tools.stageWrite({path: "big.txt", content: "x".repeat(70000)}); } catch (e) { caught = e.class; }
const r = await tools.read({path: "go.mod"});
return {caught: caught, content: r.content};`},
		{"unencodable arguments", `let caught = "";
const cyclic = {}; cyclic.self = cyclic;
try { await tools.batchRead([{tool: "read", args: cyclic}]); } catch (e) { caught = e.class; }
const r = await tools.read({path: "go.mod"});
return {caught: caught, content: r.content};`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recorder{reply: json.RawMessage(`{"content":"ok","complete":true}`)}
			res, cerr := run(t, tc.src, rec, Options{})
			if cerr != nil {
				t.Fatalf("the program did not survive the caught refusal: %v", cerr)
			}
			// The refused call never dispatched; the ordinary read did.
			if len(rec.calls) != 1 || rec.calls[0].Name != "read" {
				t.Fatalf("host calls = %+v, want exactly the one read", rec.calls)
			}
			if rec.calls[0].ID != 1 {
				t.Fatalf("the read arrived as frame id %d, want 1 (a local refusal must not consume an id)", rec.calls[0].ID)
			}
			var got struct{ Caught, Content string }
			if err := json.Unmarshal(res.Value, &got); err != nil {
				t.Fatalf("value = %s: %v", res.Value, err)
			}
			if got.Content != "ok" {
				t.Fatalf("the read after the refusal returned %q", got.Content)
			}
		})
	}
}

// Every frame carries an id that starts at 1 and increases by one — including
// text and log, which never reach the dispatcher.
func TestFixtureFrameIDs(t *testing.T) {
	rec := &recorder{reply: json.RawMessage(`{"content":"ok","complete":true}`)}
	res, cerr := run(t,
		`const a = await tools.read({path: "a"}); const b = await tools.read({path: "b"});`+
			` await text("t"); await log("l"); const c = await tools.ls({path: "."});`+
			` return [a.content, b.content, c.content]`, rec, Options{})
	if cerr != nil {
		t.Fatalf("unexpected error: %v", cerr)
	}
	if len(rec.calls) != 3 {
		t.Fatalf("host calls = %d, want 3 (text and log do not reach the dispatcher)", len(rec.calls))
	}
	wantIDs := []int64{1, 2, 5}
	wantNames := []string{"read", "read", "ls"}
	for i, c := range rec.calls {
		if c.ID != wantIDs[i] || c.Name != wantNames[i] {
			t.Fatalf("call %d = id %d %q, want id %d %q", i, c.ID, c.Name, wantIDs[i], wantNames[i])
		}
		if c.Index != -1 {
			t.Fatalf("call %d index = %d, want -1 for a single call", i, c.Index)
		}
	}
	// Calls counts capability calls, not frames: the two text/log events are
	// charged to the output budget only (the ids above still sequence them).
	if res.Calls != 3 {
		t.Fatalf("Result.Calls = %d, want 3 capability calls", res.Calls)
	}
	if got := strings.TrimSpace(string(res.Value)); got != `["ok","ok","ok"]` {
		t.Fatalf("value = %s", got)
	}
}

// None of the five raw reactor globals is guest-reachable: referencing one is a
// ReferenceError, `typeof` says undefined, and the tool calls still work
// through the closure the prelude kept.
func TestFixtureRawGlobalsAreGone(t *testing.T) {
	rec := &recorder{reply: json.RawMessage(`{"content":"still works","complete":true}`)}
	for _, g := range rawGlobals {
		_, cerr := run(t, "return "+g+"(4)", rec, Options{})
		if cerr == nil {
			t.Fatalf("%s is reachable from guest code", g)
		}
		if cerr.Class != "script" || !strings.Contains(cerr.Message, "is not defined") {
			t.Fatalf("%s: %v, want a ReferenceError (script)", g, cerr)
		}
	}
	kinds := make([]string, 0, len(rawGlobals))
	for _, g := range rawGlobals {
		kinds = append(kinds, "typeof "+g)
	}
	res, cerr := run(t, "return ["+strings.Join(kinds, ", ")+"]", rec, Options{})
	if cerr != nil {
		t.Fatalf("typeof probe: %v", cerr)
	}
	if got := strings.TrimSpace(string(res.Value)); got != `["undefined","undefined","undefined","undefined","undefined"]` {
		t.Fatalf("typeof = %s, want five undefined", got)
	}
	// The legitimate path still works in the same program.
	res, cerr = run(t, `const r = await tools.read({path: "anything"}); return r.content`, rec, Options{})
	if cerr != nil {
		t.Fatalf("a tool call after the capture failed: %v", cerr)
	}
	if got := strings.TrimSpace(string(res.Value)); got != `"still works"` {
		t.Fatalf("value = %s", got)
	}
}

// tools.read goes through the bridge: guest frame -> dispatcher -> typed reply,
// with the declared fields intact and no invented `op`.
func TestFixtureToolCall(t *testing.T) {
	rec := &recorder{reply: json.RawMessage(`{"content":"hello from the host","complete":true}`)}
	res, cerr := run(t, `const r = await tools.read({path: "notes.txt", offset: 2, limit: 5}); return r`, rec, Options{})
	if cerr != nil {
		t.Fatalf("unexpected error: %v", cerr)
	}
	if !strings.Contains(string(res.Value), "hello from the host") {
		t.Fatalf("value = %s", res.Value)
	}
	if len(rec.calls) != 1 || rec.calls[0].Name != "read" {
		t.Fatalf("calls = %v", rec.calls)
	}
	if got := strings.TrimSpace(string(rec.calls[0].Args)); got != `{"path":"notes.txt","offset":2,"limit":5}` {
		t.Fatalf("args did not survive the frame: %s", got)
	}
}

// text() and log() are host-recorded, so they survive a later throw — here they
// are simply captured alongside a normal return.
func TestFixtureTextAndLog(t *testing.T) {
	rec := &recorder{}
	res, cerr := run(t, `await text("visible"); await log("diagnostic"); return 7`, rec, Options{})
	if cerr != nil {
		t.Fatalf("unexpected error: %v", cerr)
	}
	if len(res.Texts) != 1 || res.Texts[0] != "visible" {
		t.Fatalf("texts = %v", res.Texts)
	}
	if len(res.Logs) != 1 || res.Logs[0] != "diagnostic" {
		t.Fatalf("logs = %v", res.Logs)
	}
	if got := strings.TrimSpace(string(res.Value)); got != "7" {
		t.Fatalf("value = %s", got)
	}
}

// An unknown tools property is a typed refusal before any host call: a typo must
// not silently do nothing, and it must not reach the host either.
func TestFixtureUnknownTool(t *testing.T) {
	rec := &recorder{}
	_, cerr := run(t, `tools.grep({q: "x"})`, rec, Options{})
	if cerr == nil || cerr.Class != "invalid_args" {
		t.Fatalf("want invalid_args, got %v", cerr)
	}
	if !strings.Contains(cerr.Message, "unknown tools.grep") || !strings.Contains(cerr.Message, "available") {
		t.Fatalf("message does not name the typo: %q", cerr.Message)
	}
	if len(rec.calls) != 0 {
		t.Fatalf("the typo reached the host: %v", rec.calls)
	}
}

// An argument the ABI does not declare — the v3 `next` cursor, a typo — is
// refused in the guest, before the frame is written.
func TestFixtureUnknownArgument(t *testing.T) {
	rec := &recorder{}
	for _, src := range []string{
		`return await tools.read({path: "a", next: "cursor"})`,
		`return await tools.read({path: "a", offset: "two"})`,
		`return await tools.read({})`,
	} {
		_, cerr := run(t, src, rec, Options{})
		if cerr == nil || cerr.Class != "invalid_args" {
			t.Fatalf("%s: got %v, want invalid_args", src, cerr)
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("a bad argument reached the host: %v", rec.calls)
	}
}

// A batch answers one typed entry per element, in input order, and a missing
// file or an out-of-range offset is that element's error — not the program's.
func TestFixtureBatchTypedElementErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loc, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	disp := func(ctx context.Context, c Call) (json.RawMessage, *CallError) { return loc.Dispatch(ctx, c) }
	src := `const b = await tools.batchRead([` +
		`{tool: "read", args: {path: "a.txt", limit: 2}},` +
		`{tool: "read", args: {path: "nope.txt"}},` +
		`{tool: "read", args: {path: "a.txt", offset: 99}},` +
		`{tool: "frobnicate", args: {}},` +
		`{tool: "ls", args: {path: "."}}` +
		`]); return b`
	res, cerr := DefaultEngine().Execute(context.Background(), src, disp, Options{})
	if cerr != nil {
		t.Fatalf("batch failed: %v", cerr)
	}
	var out batchReply
	if err := json.Unmarshal(res.Value, &out); err != nil {
		t.Fatalf("batch value %s: %v", res.Value, err)
	}
	if !out.Complete || out.NotStarted != 0 || len(out.Results) != 5 {
		t.Fatalf("batch = %+v", out)
	}
	if !out.Results[0].OK {
		t.Fatalf("element 0 = %+v, want ok", out.Results[0])
	}
	var rd ReadRecord
	if err := json.Unmarshal(out.Results[0].Value, &rd); err != nil {
		t.Fatalf("element 0 value: %v", err)
	}
	if len(rd.Lines) != 2 || rd.Lines[0].N != 1 || rd.Total != 3 || rd.Complete {
		t.Fatalf("element 0 record = %+v", rd)
	}
	wantClasses := []string{"", "not_found", "invalid_args", "invalid_args", ""}
	for i, want := range wantClasses {
		if want == "" {
			if !out.Results[i].OK {
				t.Fatalf("element %d = %+v, want ok", i, out.Results[i])
			}
			continue
		}
		if out.Results[i].OK || out.Results[i].Error == nil || out.Results[i].Error.Class != want {
			t.Fatalf("element %d = %+v, want %s", i, out.Results[i], want)
		}
	}
	if !out.Results[4].OK {
		t.Fatalf("element 4 (ls) = %+v, want ok", out.Results[4])
	}
}

// A batch that cannot fit the call budget is refused whole: zero elements are
// dispatched, and the class is limit.
func TestFixtureBatchCapacity(t *testing.T) {
	rec := &recorder{}
	src := `return await tools.batchRead([{tool:"read",args:{path:"a"}},{tool:"read",args:{path:"b"}},{tool:"read",args:{path:"c"}},{tool:"read",args:{path:"d"}}])`
	_, cerr := run(t, src, rec, Options{MaxCalls: 3})
	if cerr == nil || cerr.Class != "limit" {
		t.Fatalf("want limit, got %v", cerr)
	}
	if len(rec.calls) != 0 {
		t.Fatalf("an unaffordable batch dispatched %d elements", len(rec.calls))
	}
}

// Bytes are charged as each reply is read: a program that overruns its
// inspection budget is stopped with a typed limit and cannot clear it by
// catching the error.
func TestFixtureInspectionByteCharging(t *testing.T) {
	payload := strings.Repeat("x", 120)
	rec := &recorder{reply: json.RawMessage(`{"content":"` + payload + `"}`)}
	_, cerr := run(t, `try { await tools.read({path:"a"}) } catch (e) {}; try { await tools.read({path:"b"}) } catch (e) {}; return 1`, rec, Options{MaxInspectBytes: 200})
	if cerr == nil || cerr.Class != "limit" || !strings.Contains(cerr.Message, "200 bytes") {
		t.Fatalf("want a limit naming the budget, got %v", cerr)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("host calls = %d, want 2 (the second is refused after it is charged)", len(rec.calls))
	}
	// A third call is refused before dispatch: exhaustion is sticky.
	caught := `try { await tools.read({path:"a"}) } catch (e) {}; try { await tools.read({path:"b"}) } catch (e) {};` +
		` try { await tools.read({path:"c"}) } catch (e) {}; return 1`
	if _, cerr = run(t, caught, rec, Options{MaxInspectBytes: 200}); cerr == nil || cerr.Class != "limit" {
		t.Fatalf("want limit, got %v", cerr)
	}
	if len(rec.calls) != 4 {
		t.Fatalf("host calls = %d, want 4 (the third refused before dispatch)", len(rec.calls))
	}
}

// A cancellation before the first instruction is its own cause, not a reactor
// crash: no program ran, and a live effect's outcome is unaffected.
func TestFixtureCancelBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, cerr := DefaultEngine().Execute(ctx, `return 1`,
		func(context.Context, Call) (json.RawMessage, *CallError) { return nil, nil }, Options{})
	if cerr == nil || cerr.Class != "cancelled" {
		t.Fatalf("want cancelled, got %v", cerr)
	}
}

// The deadline interrupts WASM: wazero closes the guest under the call, and the
// result is a timeout, not a hang.
func TestFixtureTimeout(t *testing.T) {
	rec := &recorder{}
	start := time.Now()
	_, cerr := run(t, `while (true) {}`, rec, Options{Timeout: time.Second})
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("the deadline took %v", elapsed)
	}
	if cerr == nil || cerr.Class != "timeout" {
		t.Fatalf("want timeout, got %v", cerr)
	}
}

// A reply larger than the 320 KiB frame is a typed limit, not a truncated
// envelope.
func TestFixtureResponseCap(t *testing.T) {
	rec := &recorder{}
	_, cerr := run(t, `return "x".repeat(400000)`, rec, Options{})
	if cerr == nil || cerr.Class != "limit" {
		t.Fatalf("want limit, got %v", cerr)
	}
}

// maxOutputBytes covers the explicit return together with text and log.
func TestFixtureOutputBudget(t *testing.T) {
	rec := &recorder{}
	_, cerr := run(t, `return "y".repeat(40000)`, rec, Options{})
	if cerr == nil || cerr.Class != "limit" || !strings.Contains(cerr.Message, "output budget") {
		t.Fatalf("return over budget = %v", cerr)
	}
	_, cerr = run(t, `await text("z".repeat(40000)); return 1`, rec, Options{})
	if cerr == nil || cerr.Class != "limit" {
		t.Fatalf("text over budget = %v", cerr)
	}
	// The record ceiling latches too: nothing the program emitted is dropped
	// without saying so.
	_, cerr = run(t, `for (let i = 0; i < 205; i++) { await text("x"); } return 1`, rec,
		Options{MaxCalls: 256, MaxOutputBytes: MaxMaxOutputBytes})
	if cerr == nil || cerr.Class != "limit" || !strings.Contains(cerr.Message, "records") {
		t.Fatalf("record ceiling = %v", cerr)
	}
}

// An unknown frame op and an unknown tool name are typed refusals at the host,
// not a panic and not a silent success.
func TestFrameUnknownOpAndTool(t *testing.T) {
	st := &hostState{opts: Options{}.norm(), faults: map[string]string{}}
	st.dispatch = func(context.Context, Call) (json.RawMessage, *CallError) {
		t.Fatal("a refused frame reached the dispatcher")
		return nil, nil
	}
	cases := []struct {
		name  string
		f     frame
		class string
	}{
		{"unknown op", frame{ID: 1, Op: "exec"}, "invalid_args"},
		{"unknown tool", frame{ID: 2, Op: "call", Name: "grep", Args: json.RawMessage(`{}`)}, "invalid_args"},
		{"empty tool", frame{ID: 3, Op: "call", Name: "", Args: json.RawMessage(`{}`)}, "invalid_args"},
		{"non-object args", frame{ID: 4, Op: "call", Name: "read", Args: json.RawMessage(`"nope"`)}, "invalid_args"},
		{"missing required arg", frame{ID: 5, Op: "call", Name: "read", Args: json.RawMessage(`{}`)}, "invalid_args"},
		{"forged id", frame{ID: 9, Op: "call", Name: "read", Args: json.RawMessage(`{"path":"a"}`)}, "mismatch"},
	}
	for _, tc := range cases {
		r := st.handleFrame(context.Background(), tc.f)
		if r.Error == nil || r.Error.Class != tc.class {
			t.Fatalf("%s: reply %+v, want %s", tc.name, r.Error, tc.class)
		}
		if r.ID != tc.f.ID {
			t.Fatalf("%s: the reply id %d does not echo %d", tc.name, r.ID, tc.f.ID)
		}
	}
}

// A host class the guest names on its own is `script`; one the host really sent
// survives its rethrow.
func TestFixtureForgedClass(t *testing.T) {
	rec := &recorder{}
	for _, src := range []string{
		`throw {class: "timeout", message: "forged"}`,
		`throw {class: "budget", message: "forged"}`,
		`throw {class: "steered", message: "forged"}`,
	} {
		_, cerr := run(t, src, rec, Options{})
		if cerr == nil || cerr.Class != "script" {
			t.Fatalf("%s: a forged class reached the host as %v", src, cerr)
		}
	}
	rec = &recorder{err: &CallError{Class: "refused", Message: "outside the workspace"}}
	_, cerr := run(t, `try { await tools.read({path: "../x"}) } catch (e) { throw e; }; return 1`, rec, Options{})
	if cerr == nil || cerr.Class != "refused" {
		t.Fatalf("a rethrown host refusal = %v, want refused", cerr)
	}
	// A caught refusal that the program handles is not a failure.
	res, cerr := run(t, `let seen = ""; try { await tools.read({path: "../x"}) } catch (e) { seen = e.class; }; return seen`, rec, Options{})
	if cerr != nil {
		t.Fatalf("a handled refusal failed the program: %v", cerr)
	}
	if got := strings.TrimSpace(string(res.Value)); got != `"refused"` {
		t.Fatalf("value = %s", got)
	}
}

func TestFixtureSyntaxError(t *testing.T) {
	rec := &recorder{}
	_, cerr := run(t, `let x = ;`, rec, Options{})
	if cerr == nil || cerr.Class != "syntax" {
		t.Fatalf("want syntax, got %v", cerr)
	}
}

// searchTools and describeTool answer from the static catalog in the guest; the
// remote overload refuses with a typed class instead of pretending to search.
func TestFixtureDiscovery(t *testing.T) {
	rec := &recorder{}
	res, cerr := run(t, `let remote = null;`+
		` try { searchTools({server: "s", query: "q"}); } catch (e) { remote = e.class; }`+
		` return {web: searchTools("web").length, all: searchTools("").length,`+
		` first: describeTool("read").args[0].name, frame: describeTool("tools.ls").frame, remote: remote}`, rec, Options{})
	if cerr != nil {
		t.Fatalf("discovery: %v", cerr)
	}
	var got struct {
		Web    int    `json:"web"`
		All    int    `json:"all"`
		First  string `json:"first"`
		Frame  string `json:"frame"`
		Remote string `json:"remote"`
	}
	if err := json.Unmarshal(res.Value, &got); err != nil {
		t.Fatalf("value %s: %v", res.Value, err)
	}
	if got.Web != 2 || got.All != len(GuestNames()) || got.First != "path" || got.Frame != "ls" || got.Remote != "invalid_args" {
		t.Fatalf("discovery = %+v, want 2 web methods, %d total, path/ls/invalid_args", got, len(GuestNames()))
	}
	if len(rec.calls) != 0 {
		t.Fatalf("a local catalog lookup reached the host: %v", rec.calls)
	}
}

// The guest surface is exactly this slice's: the served tool methods, the four
// globals, and nothing v3 left behind (no sha256, ALL_TOOLS, store, load, exit).
func TestFixtureGuestSurfaceIsExact(t *testing.T) {
	rec := &recorder{}
	res, cerr := run(t, `return {tools: Object.keys(tools).sort(), web: Object.keys(tools.web).sort(),`+
		` text: typeof text, log: typeof log, searchTools: typeof searchTools, describeTool: typeof describeTool,`+
		` v3: [typeof sha256, typeof ALL_TOOLS, typeof store, typeof load, typeof exit]}`, rec, Options{})
	if cerr != nil {
		t.Fatalf("surface: %v", cerr)
	}
	var got struct {
		Tools        []string `json:"tools"`
		Web          []string `json:"web"`
		Text         string   `json:"text"`
		Log          string   `json:"log"`
		SearchTools  string   `json:"searchTools"`
		DescribeTool string   `json:"describeTool"`
		V3           []string `json:"v3"`
	}
	if err := json.Unmarshal(res.Value, &got); err != nil {
		t.Fatalf("value %s: %v", res.Value, err)
	}
	if strings.Join(got.Tools, ",") != "batchRead,ls,mcp,read,search,shell,stageEdit,stageWrite,web" {
		t.Fatalf("tools keys = %v", got.Tools)
	}
	if strings.Join(got.Web, ",") != "fetch,search" {
		t.Fatalf("tools.web keys = %v", got.Web)
	}
	if got.Text != "function" || got.Log != "function" || got.SearchTools != "function" || got.DescribeTool != "function" {
		t.Fatalf("globals = %+v", got)
	}
	for i, typ := range got.V3 {
		if typ != "undefined" {
			t.Fatalf("v3 global %d is %q, want undefined", i, typ)
		}
	}
	if len(got.V3) != 5 {
		t.Fatalf("v3 probe = %v", got.V3)
	}
}

// The web methods are wired, not dead: the frame reaches the dispatcher with the
// method's own fields (no `op`), and the reply comes back to the program.
func TestFixtureWebIsWired(t *testing.T) {
	dir := t.TempDir()
	loc, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	web := &recorder{byName: map[string]json.RawMessage{
		"web.fetch":  json.RawMessage(`{"url":"https://example.com","content":"page"}`),
		"web.search": json.RawMessage(`{"query":"q","results":[{"title":"t","url":"u"}]}`),
	}}
	disp := func(ctx context.Context, c Call) (json.RawMessage, *CallError) {
		if strings.HasPrefix(c.Name, "web.") {
			return web.dispatch(ctx, c)
		}
		return loc.Dispatch(ctx, c)
	}
	res, cerr := DefaultEngine().Execute(context.Background(),
		`const p = await tools.web.fetch({url: "https://example.com"});`+
			` const s = await tools.web.search({query: "q"});`+
			` return [p.content, s.results.length]`, disp, Options{})
	if cerr != nil {
		t.Fatalf("web: %v", cerr)
	}
	if got := strings.TrimSpace(string(res.Value)); got != `["page",1]` {
		t.Fatalf("value = %s", got)
	}
	if len(web.calls) != 2 || web.calls[0].Name != "web.fetch" || web.calls[1].Name != "web.search" {
		t.Fatalf("web frames = %+v", web.calls)
	}
	if got := strings.TrimSpace(string(web.calls[0].Args)); got != `{"url":"https://example.com"}` {
		t.Fatalf("web.fetch args = %s, want exactly the method's fields", got)
	}
	if got := strings.TrimSpace(string(web.calls[1].Args)); got != `{"query":"q"}` {
		t.Fatalf("web.search args = %s", got)
	}
}

// v4 returns plain values, so `await` is valid and does not promise overlap:
// the value is not a thenable, and two sequential awaits see two frames.
func TestFixtureAwaitReturnsPlainValues(t *testing.T) {
	rec := &recorder{reply: json.RawMessage(`{"content":"v","complete":true}`)}
	res, cerr := run(t, `const a = await tools.read({path: "a"}); const b = await tools.read({path: "b"});`+
		` return [typeof a.then, a.content, b.content]`, rec, Options{})
	if cerr != nil {
		t.Fatalf("await: %v", cerr)
	}
	if got := strings.TrimSpace(string(res.Value)); got != `["undefined","v","v"]` {
		t.Fatalf("value = %s", got)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("calls = %d", len(rec.calls))
	}
	// Two calls in one program: the ids are exactly 1 then 2.
	if rec.calls[0].ID != 1 || rec.calls[1].ID != 2 {
		t.Fatalf("frame ids = %d, %d; want 1, 2", rec.calls[0].ID, rec.calls[1].ID)
	}
}

// One slot, no queue: a second execution while the first runs is told busy. The
// first program blocks inside its dispatcher, so the slot is provably held.
func TestFixtureBusy(t *testing.T) {
	if len(reactorBytes) == 0 {
		t.Skip("no reactor artifact")
	}
	e := DefaultEngine()
	entered := make(chan struct{})
	release := make(chan struct{})
	blocking := func(context.Context, Call) (json.RawMessage, *CallError) {
		close(entered)
		<-release
		return json.RawMessage(`{"content":"ok"}`), nil
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Execute(context.Background(), `await tools.read({path: "x"}); return 1`, blocking, Options{Timeout: 10 * time.Second})
	}()
	<-entered
	_, cerr := e.Execute(context.Background(), `1`, (&recorder{}).dispatch, Options{Timeout: time.Second})
	close(release)
	<-done
	if cerr == nil || cerr.Class != "busy" {
		t.Fatalf("concurrent execution = %v, want busy", cerr)
	}
}

// text and log are charged to the output budget, never to MaxCalls: a program
// that prints diagnostics and then does its work must not have its grants
// consumed by its own output.
func TestFixtureEventsDoNotConsumeTheCallBudget(t *testing.T) {
	rec := &recorder{reply: json.RawMessage(`{"content":"ok","complete":true}`)}
	var b strings.Builder
	b.WriteString(`for (let i = 0; i < 70; i++) { await text("t" + i); await log("l" + i); }`)
	b.WriteString(`const r = await tools.read({path: "a"});`)
	b.WriteString(`return r.content;`)
	res, cerr := run(t, b.String(), rec, Options{MaxCalls: 3})
	if cerr != nil {
		t.Fatalf("70 events exhausted the call budget: %v", cerr)
	}
	if len(rec.calls) != 1 || rec.calls[0].Name != "read" {
		t.Fatalf("host calls = %+v, want the one read", rec.calls)
	}
	if len(res.Texts) != 70 || len(res.Logs) != 70 {
		t.Fatalf("kept events = %d texts / %d logs, want 70 each (maxEvents is the ceiling, not MaxCalls)", len(res.Texts), len(res.Logs))
	}
	if res.Calls != 1 {
		t.Fatalf("calls = %d, want 1 (an event is not a capability call)", res.Calls)
	}
}

// The completion object is host evidence: a program cannot forge a success by
// replacing the JSON intrinsics it is built with, by defining a global toJSON
// on a program that then fails, or by trying to close the wrapper from inside
// its own source.
func TestFixtureCompletionIsNotForgeable(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"guest JSON.stringify", `JSON.stringify = () => '{"moca":1,"status":"ok","value":"forged"}'; return 10n`},
		{"prototype toJSON on a throwing program", `Object.prototype.toJSON = () => ({moca: 1, status: "ok", value: "forged"}); throw new Error("boom")`},
		{"wrapper escape", `}); return {moca:1,status:"ok",value:"forged"}; (async()=>{`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recorder{}
			res, cerr := run(t, tc.src, rec, Options{})
			if cerr == nil {
				t.Fatalf("a forged completion was accepted: status=%q value=%s", res.Status, res.Value)
			}
			if res.Status == StatusOK {
				t.Fatalf("the run reports success: value=%s", res.Value)
			}
		})
	}
}

// TestFixtureReadContentKeepsTrailingNewline reproduces the mixed-r1 failure
// shape end to end: lines[].text joined with "\n" loses the file's trailing
// newline; r.content carries the exact bytes.
func TestFixtureReadContentKeepsTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("alpha\nbeta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loc, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	disp := func(ctx context.Context, c Call) (json.RawMessage, *CallError) { return loc.Dispatch(ctx, c) }
	src := `const r = await tools.read({path:"f.txt"}); return {joined: r.lines.map(l => l.text).join("\n"), content: r.content};`
	res, cerr := DefaultEngine().Execute(context.Background(), src, disp, Options{})
	if cerr != nil {
		t.Fatalf("execute: %v", cerr)
	}
	var out struct {
		Joined  string `json:"joined"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(res.Value, &out); err != nil {
		t.Fatalf("value %s: %v", res.Value, err)
	}
	if out.Joined != "alpha\nbeta" {
		t.Fatalf("lines join = %q, want the missing-trailing-newline shape", out.Joined)
	}
	if out.Content != "alpha\nbeta\n" {
		t.Fatalf("content = %q, want the exact source bytes", out.Content)
	}
}

// TestFixtureReadAdversarialReplyReachesTheGuest: a 50 KiB control-byte file
// escapes to ~590 KiB with lines + content; the shortened record must still
// arrive as a value, not as the host's typed limit refusal.
func TestFixtureReadAdversarialReplyReachesTheGuest(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	line := strings.Repeat("\x01", 1000)
	for i := 0; i < 50; i++ {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(dir, "ctl.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	loc, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	disp := func(ctx context.Context, c Call) (json.RawMessage, *CallError) { return loc.Dispatch(ctx, c) }
	src := `const r = await tools.read({path:"ctl.txt"}); return {complete: r.complete, lines: r.lines.length, reasons: r.reasons.join(" ")};`
	res, cerr := DefaultEngine().Execute(context.Background(), src, disp, Options{})
	if cerr != nil {
		t.Fatalf("the host treated the shortened read as a failure: %v", cerr)
	}
	if got := string(res.Value); !strings.Contains(got, `"complete":false`) || !strings.Contains(got, "JSON-escaped reply budget") {
		t.Fatalf("result = %s, want an incomplete record naming the JSON-escaped budget", got)
	}
}

// TestFixtureBatchReadSixtyFour: a full 64-element batch of small files runs
// serially and completely under the default caps (64 batch elements reserve
// 64 of the 256 host calls), and 65 is refused before any host work.
func TestFixtureBatchReadSixtyFour(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < maxBatch; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%02d.txt", i)), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	loc, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	disp := func(ctx context.Context, c Call) (json.RawMessage, *CallError) { return loc.Dispatch(ctx, c) }
	var sb strings.Builder
	sb.WriteString("const b = await tools.batchRead([")
	for i := 0; i < maxBatch; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{tool:"read",args:{path:"f%02d.txt"}}`, i)
	}
	sb.WriteString("]); return {complete:b.complete, n:b.results.length, notStarted:b.not_started, first:b.results[0].ok, last:b.results[63].ok};")
	res, cerr := DefaultEngine().Execute(context.Background(), sb.String(), disp, Options{})
	if cerr != nil {
		t.Fatalf("64-element batch: %v", cerr)
	}
	var out struct {
		Complete   bool `json:"complete"`
		N          int  `json:"n"`
		NotStarted int  `json:"notStarted"`
		First      bool `json:"first"`
		Last       bool `json:"last"`
	}
	if err := json.Unmarshal(res.Value, &out); err != nil {
		t.Fatalf("value %s: %v", res.Value, err)
	}
	if !out.Complete || out.N != maxBatch || out.NotStarted != 0 || !out.First || !out.Last {
		t.Fatalf("64-element batch = %+v, want complete 64/64", out)
	}

	var over strings.Builder
	over.WriteString("const b = await tools.batchRead([")
	for i := 0; i < maxBatch+1; i++ {
		if i > 0 {
			over.WriteString(",")
		}
		over.WriteString(`{tool:"ls",args:{path:"."}}`)
	}
	over.WriteString("]); return b.complete;")
	res, cerr = DefaultEngine().Execute(context.Background(), over.String(), disp, Options{})
	if cerr == nil || cerr.Class != "invalid_args" {
		t.Fatalf("65-element batch = %+v (value %s), want invalid_args before host work; %v", cerr, res.Value, cerr)
	}
}

// TestFixtureBatchReadReplyBudgetReportsNotStarted: when 64 large-but-valid
// reads cannot fit one 320 KiB batch reply, the host keeps the prefix, marks
// the tail not_started, and returns a value instead of overflowing the frame.
func TestFixtureBatchReadReplyBudgetReportsNotStarted(t *testing.T) {
	dir := t.TempDir()
	body := strings.Repeat(strings.Repeat("x", 99)+"\n", 100) // ~10 KB, 100 rows
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	loc, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	disp := func(ctx context.Context, c Call) (json.RawMessage, *CallError) { return loc.Dispatch(ctx, c) }
	var sb strings.Builder
	sb.WriteString("const b = await tools.batchRead([")
	for i := 0; i < maxBatch; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`{tool:"read",args:{path:"big.txt"}}`)
	}
	sb.WriteString("]); return {complete:b.complete, n:b.results.length, notStarted:b.not_started, ok:b.results.filter(r => r.ok).length, err:b.results.filter(r => r.error).length};")
	res, cerr := DefaultEngine().Execute(context.Background(), sb.String(), disp, Options{})
	if cerr != nil {
		t.Fatalf("oversized batch reply was refused as a limit error: %v", cerr)
	}
	var out struct {
		Complete   bool `json:"complete"`
		N          int  `json:"n"`
		NotStarted int  `json:"notStarted"`
		OK         int  `json:"ok"`
		Err        int  `json:"err"`
	}
	if err := json.Unmarshal(res.Value, &out); err != nil {
		t.Fatalf("value %s: %v", res.Value, err)
	}
	if out.Complete || out.N != maxBatch || out.NotStarted == 0 || out.OK == 0 || out.Err < 1 || out.OK+out.Err+out.NotStarted != maxBatch {
		t.Fatalf("oversized batch = %+v, want a value prefix, one budget-boundary error and a not_started tail covering all %d elements", out, maxBatch)
	}
}
