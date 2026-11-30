package codemode

// The host half of the bridge: one import (`moca.invoke`), the ID-bearing frame
// decoder, the serial batch runner, the faithful class table and the bounded
// reply encoder. The dispatcher and the accepted-event collector travel in the
// call context, never in a process global — the host module is registered once
// per runtime while executions differ.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/tetratelabs/wazero/api"
)

// Call is one capability request as the host sees it. ID is the guest frame id
// (1, 2, 3 … within one program), Index is the batch element position (-1 for a
// single call). Both are provenance the dispatcher may record; neither grants
// nor withholds anything.
type Call struct {
	ID    int64
	Op    string
	Name  string
	Args  json.RawMessage
	Index int
}

// DispatchFunc answers one capability frame. The implementation decides what
// exists and what is permitted; the engine never maps a guest name onto a tool
// itself, so the capability table lives in one place.
type DispatchFunc func(ctx context.Context, call Call) (json.RawMessage, *CallError)

// frame is the guest→host message the prelude writes. Its fields are pinned by
// abi.json's `frame` section and by VerifyPrelude.
type frame struct {
	ID   int64           `json:"id"`
	Op   string          `json:"op"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// reply is what the host sends back. The id is echoed so the guest can refuse a
// reply that belongs to another frame; it carries no authority.
type reply struct {
	ID    int64           `json:"id"`
	Value json.RawMessage `json:"value"`
	Error *CallError      `json:"error,omitempty"`
}

// hostState is one execution's bridge state.
type hostState struct {
	dispatch DispatchFunc
	opts     Options

	mu       sync.Mutex
	nextID   int64
	calls    int64
	charged  int64
	faults   map[string]string // class + "\x00" + message → the class the host sent
	texts    []string
	logs     []string
	outBytes int
	overflow string // latched output-budget message
	exhaust  string // latched resource message (call cap or inspection bytes)
	stopped  string // latched admission cause (steer/cancel, §4.2)
}

type hostKey struct{}

// withHost attaches the bridge state to the execution context.
func withHost(ctx context.Context, dispatch DispatchFunc, opts Options) (context.Context, *hostState) {
	st := &hostState{dispatch: dispatch, opts: opts, faults: map[string]string{}}
	return context.WithValue(ctx, hostKey{}, st), st
}

func hostOf(ctx context.Context) *hostState {
	st, _ := ctx.Value(hostKey{}).(*hostState)
	return st
}

// hostClass normalises a dispatcher-raised class. The host is trusted code, so
// its class survives as itself — `budget`, `limit`, `mismatch`, `refused`,
// `timeout` and `invalid_args` are host facts the model must be able to tell
// apart (§4, §5; the donor collapsed three of them into `script`). Only a class
// outside the v4 vocabulary decays, and it decays to `script`, never to a
// capability claim.
func hostClass(class string) string {
	switch class {
	case "invalid_args", "not_found", "not_regular", "outside", "denied",
		"changed", "limit", "budget", "timeout", "mismatch", "refused",
		"script", "busy", "host", "outcome_unknown", "cancelled",
		"network_disabled":
		return class
	default:
		return "script"
	}
}

// classOf maps a class a GUEST named onto a CallError class. It is the fixed
// allowlist: only the classes this prelude raises for its own checks survive;
// every other thrown object — including one shaped like a host error — is
// `script`. A host error's own class is resolved by faultClass against the
// replies the host actually sent, never by trusting the guest's copy.
func classOf(class string) string {
	switch class {
	case "invalid_args", "limit", "mismatch":
		return class
	default:
		return "script"
	}
}

// fatalClasses stop admission of the remaining batch elements: a policy
// refusal, a lost slot, a cancellation or an exhausted resource is not an item
// diagnostic, and marking the suffix as if it had run would invent outcomes.
var fatalClasses = map[string]bool{
	"refused": true, "busy": true, "timeout": true, "budget": true,
	"cancelled": true, "outcome_unknown": true,
}

// memoryKey carries the guest's linear memory for the duration of one call, so
// the import body can reach it without a global.
type memoryKey struct{}

func withMemory(ctx context.Context, mem api.Memory) context.Context {
	return context.WithValue(ctx, memoryKey{}, mem)
}

func memoryOf(ctx context.Context) api.Memory {
	m, _ := ctx.Value(memoryKey{}).(api.Memory)
	return m
}

// hostInvoke is the `moca.invoke` import body. It returns the encoded reply's
// length, -1 when even a refusal cannot fit the guest's buffer, or -2 on a host
// error — the three results the ABI documents.
func hostInvoke(ctx context.Context, reqPtr, reqLen, resPtr, resCap uint32) int32 {
	st := hostOf(ctx)
	mem := memoryOf(ctx)
	if st == nil || st.dispatch == nil || mem == nil {
		return -2
	}
	if reqLen == 0 || int(reqLen) > TheABI.Limits.RequestBytes ||
		int(resCap) < 1 || int(resCap) > TheABI.Limits.ResponseBytes {
		return -2
	}
	raw, ok := mem.Read(reqPtr, reqLen)
	if !ok {
		return -2
	}
	// The guest's buffer can change under us; copy before decoding.
	var f frame
	if err := json.Unmarshal(append([]byte(nil), raw...), &f); err != nil {
		return -2
	}
	out := st.handleFrame(ctx, f)
	enc, err := encodeReply(out, int(resCap))
	if err != nil {
		if errors.Is(err, errReplyTooLarge) {
			return -1
		}
		return -2
	}
	if !mem.Write(resPtr, enc) {
		return -2
	}
	return int32(len(enc))
}

// errReplyTooLarge means the frame cannot carry even a typed refusal.
var errReplyTooLarge = errors.New("codemode: reply does not fit the frame")

// encodeReply bounds the reply: a value that does not fit is replaced by a
// typed `limit`, never truncated into an unparsable frame.
func encodeReply(r reply, capacity int) ([]byte, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if len(b) <= capacity {
		return b, nil
	}
	lim := reply{ID: r.ID, Value: json.RawMessage("null"), Error: &CallError{
		Class:   "limit",
		Message: fmt.Sprintf("the reply is %d bytes; a frame carries at most %d", len(b), capacity),
	}}
	b, err = json.Marshal(lim)
	if err != nil {
		return nil, err
	}
	if len(b) > capacity {
		return nil, errReplyTooLarge
	}
	return b, nil
}

// admit consults the run's admission barrier and latches its first cause: once
// a steering message or a cancel is queued, no later capability frame or batch
// element starts. The latch is the barrier's memory — a guest that catches the
// refusal and asks again is refused again, and the program's result reports the
// stop even if it later returns a value (§4.2).
func (st *hostState) admit() string {
	if st.stopped != "" {
		return st.stopped
	}
	if st.opts.Admit != nil {
		if cause := st.opts.Admit(); cause != "" {
			st.stopped = cause
		}
	}
	return st.stopped
}

// stop is the latched cause, read without consulting the barrier again. It
// locks st.mu, so it is only called from the run's own goroutine between
// frames — never from inside handleFrame.
func (st *hostState) stop() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.stopped
}

// handleFrame is the frame's whole host half: id integrity, op dispatch,
// admission accounting and the faithful class of every refusal.
func (st *hostState) handleFrame(ctx context.Context, f frame) reply {
	st.mu.Lock()
	defer st.mu.Unlock()

	if f.ID != st.nextID+1 {
		return st.refuse(f.ID, "mismatch", fmt.Sprintf("frame id %d arrived where %d was due (ids start at 1 and increase by one)", f.ID, st.nextID+1))
	}
	st.nextID = f.ID

	switch f.Op {
	case "call":
		return st.handleCall(ctx, f)
	case "text", "log":
		return st.handleEvent(f)
	default:
		return st.refuse(f.ID, "invalid_args", fmt.Sprintf("unknown frame op %q (ops: call, text, log)", f.Op))
	}
}

// handleCall admits one capability frame: the catalogue, the argument shape,
// the per-program call budget and the inspection-byte budget all gate it before
// the dispatcher sees it.
func (st *hostState) handleCall(ctx context.Context, f frame) reply {
	st.calls++
	if st.calls > int64(st.opts.MaxCalls) {
		st.exhaust = fmt.Sprintf("the program asked for more than %d host calls", st.opts.MaxCalls)
		return st.refuse(f.ID, "limit", st.exhaust)
	}
	// The admission barrier precedes the catalogue: a stopped run starts no
	// work at all, not even a call that would have been refused anyway.
	if cause := st.admit(); cause != "" {
		return st.refuse(f.ID, "cancelled", stopMessage(cause))
	}
	op, known := guestByFrame[f.Name]
	if !known || op.Op != "call" {
		return st.refuse(f.ID, "invalid_args", fmt.Sprintf("unknown tool %q (the catalog lists: %s)", f.Name, catalogFrames()))
	}
	if st.exhaust != "" {
		return st.refuse(f.ID, "limit", st.exhaust)
	}
	args := f.Args
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if cerr := checkGuestArgs(f.Name, op, args); cerr != nil {
		return st.fail(f.ID, cerr)
	}
	if op.Frame == "batch.read" {
		return st.handleBatch(ctx, f, args)
	}
	value, cerr := st.dispatch(ctx, Call{ID: f.ID, Op: "call", Name: f.Name, Args: args, Index: -1})
	if cerr != nil {
		return st.fail(f.ID, cerr)
	}
	return st.ok(f.ID, value)
}

// handleEvent admits one text or log frame. Both are host-recorded: they survive
// a later throw, and both are charged against maxOutputBytes before being kept.
func (st *hostState) handleEvent(f frame) reply {
	st.calls++
	if st.calls > int64(st.opts.MaxCalls) {
		st.exhaust = fmt.Sprintf("the program asked for more than %d host calls", st.opts.MaxCalls)
		return st.refuse(f.ID, "limit", st.exhaust)
	}
	var s string
	if err := json.Unmarshal(f.Args, &s); err != nil {
		return st.refuse(f.ID, "invalid_args", "text and log take a JSON string")
	}
	if _, ok := st.acceptEvent(f.Op, s); !ok {
		return st.refuse(f.ID, "limit", st.overflow)
	}
	return reply{ID: f.ID, Value: json.RawMessage("null")}
}

// maxEvents bounds how many text/log records one program keeps; the byte budget
// is the real cap, this is only the slice's own ceiling.
const maxEvents = 200

// acceptEvent charges and keeps one output event. A record that would cross the
// budget is clipped on a UTF-8 boundary, kept, and the run is latched as `limit`
// — the output is never silently dropped, and never reported as complete.
func (st *hostState) acceptEvent(kind, s string) (string, bool) {
	remaining := st.opts.MaxOutputBytes - st.outBytes
	if remaining < 0 {
		remaining = 0
	}
	fits := len(s) <= remaining
	if !fits {
		s = clipUTF8(s, remaining)
		if st.overflow == "" {
			st.overflow = fmt.Sprintf("the program's explicit output exceeded %d bytes", st.opts.MaxOutputBytes)
		}
	}
	st.outBytes += len(s)
	if !st.appendEvent(kind, s) {
		if st.overflow == "" {
			st.overflow = fmt.Sprintf("the program emitted more than %d text/log records", maxEvents)
		}
		return s, false
	}
	return s, fits
}

// appendEvent keeps one record, reporting false when the count ceiling is
// reached so the run is latched as `limit` instead of dropping it silently.
func (st *hostState) appendEvent(kind, s string) bool {
	if kind == "log" {
		if len(st.logs) >= maxEvents {
			return false
		}
		st.logs = append(st.logs, s)
		return true
	}
	if len(st.texts) >= maxEvents {
		return false
	}
	st.texts = append(st.texts, s)
	return true
}

// ok encodes a successful value and charges its bytes before the next call is
// admitted. A value larger than a frame carries is a typed `limit`.
func (st *hostState) ok(id int64, value json.RawMessage) reply {
	if len(value) == 0 {
		value = json.RawMessage("null")
	}
	if len(value) > TheABI.Limits.ResponseBytes {
		return st.refuse(id, "limit", fmt.Sprintf("the result is %d bytes; a frame carries at most %d", len(value), TheABI.Limits.ResponseBytes))
	}
	if !st.charge(len(value)) {
		return st.refuse(id, "limit", st.exhaust)
	}
	return reply{ID: id, Value: value}
}

// fail reports a dispatcher error: the class is normalised, remembered so a
// prelude rethrow of THIS reply keeps it, and charged.
func (st *hostState) fail(id int64, cerr *CallError) reply {
	e := &CallError{Class: hostClass(cerr.Class), Message: cerr.Message, Line: cerr.Line}
	st.recordFault(e)
	st.charged += int64(len(e.Message))
	return reply{ID: id, Value: json.RawMessage("null"), Error: e}
}

// refuse is fail for a refusal the host itself raised.
func (st *hostState) refuse(id int64, class, message string) reply {
	return st.fail(id, &CallError{Class: class, Message: message})
}

func (st *hostState) recordFault(e *CallError) {
	if len(st.faults) >= 512 {
		return
	}
	st.faults[e.Class+"\x00"+e.Message] = e.Class
}

// faultClass resolves a thrown class+message against the replies this execution
// actually sent. It is how a host refusal keeps its class through the guest's
// rethrow without letting a script name its own: a forged pair that was never
// sent is not in the table.
func (st *hostState) faultClass(class, message string) (string, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	c, ok := st.faults[class+"\x00"+message]
	return c, ok
}

// charge books n bytes against the per-program inspection budget.
func (st *hostState) charge(n int) bool {
	st.charged += int64(n)
	if st.charged > st.opts.MaxInspectBytes {
		if st.exhaust == "" {
			st.exhaust = fmt.Sprintf("the program inspected more than %d bytes", st.opts.MaxInspectBytes)
		}
		return false
	}
	return true
}

// outputBytes is the output the model will see, for the output-budget check on
// the program's own return value.
func (st *hostState) outputBytes() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.outBytes
}

// The snapshot accessors read the host's own accounting after qjs_run returns.
func (st *hostState) snapshotTexts() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.texts...)
}

func (st *hostState) snapshotLogs() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.logs...)
}

func (st *hostState) snapshotCalls() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return int(st.calls)
}

func (st *hostState) snapshotBytes() int64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.charged
}

func (st *hostState) latched() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.overflow != "" {
		return st.overflow
	}
	return st.exhaust
}

// ---- the batch -----------------------------------------------------------

// batchReplyReserve is room kept for the wrapper object and the per-element
// metadata, so a full batch always has space to say what happened.
const batchReplyReserve = 4096

// minElementRoom is the smallest budget a further element may start with.
const minElementRoom = 256

// localTools are the element tools a batch may carry: reads, searches and
// listings, all local. Nothing that writes, runs or reaches the network (§3).
var localTools = map[string]bool{"read": true, "search": true, "ls": true}

type batchEnvelope struct {
	Requests []json.RawMessage `json:"requests"`
}

type batchRequest struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

type batchResult struct {
	OK         bool            `json:"ok"`
	Value      json.RawMessage `json:"value,omitempty"`
	Error      *CallError      `json:"error,omitempty"`
	NotStarted bool            `json:"not_started,omitempty"`
	Reason     string          `json:"reason,omitempty"`
}

type batchReply struct {
	Results    []batchResult `json:"results"`
	Complete   bool          `json:"complete"`
	NotStarted int           `json:"not_started"`
	Bytes      int64         `json:"bytes"`
}

// handleBatch runs 1–16 local requests in ONE host call, serially and in input
// order. Every element occupies its own slot — success, typed error, or
// not_started with a reason — so a missing file or a bad offset is an item
// diagnostic, not a program abort, and a refusal stops admission without
// inventing the suffix's outcomes.
func (st *hostState) handleBatch(ctx context.Context, f frame, args json.RawMessage) reply {
	var env batchEnvelope
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		return st.refuse(f.ID, "invalid_args", "tools.batchRead takes {requests:[{tool,args}]}: "+err.Error())
	}
	if n := len(env.Requests); n < 1 || n > maxBatch {
		return st.refuse(f.ID, "invalid_args", fmt.Sprintf("tools.batchRead takes 1-%d requests, not %d", maxBatch, n))
	}
	// Reserve one call per element before dispatching any: a batch that cannot
	// finish is refused whole, not half-run.
	if st.calls+int64(len(env.Requests)) > int64(st.opts.MaxCalls) {
		msg := fmt.Sprintf("a batch of %d would need %d more host calls and the program has %d of %d left",
			len(env.Requests), len(env.Requests), int64(st.opts.MaxCalls)-st.calls, st.opts.MaxCalls)
		st.exhaust = msg
		return st.refuse(f.ID, "limit", msg)
	}

	out := batchReply{Results: make([]batchResult, 0, len(env.Requests))}
	budget := int64(TheABI.Limits.ResponseBytes) - batchReplyReserve
	var used int64
	stop := ""
	for i, rawElem := range env.Requests {
		st.calls++
		if stop != "" {
			out.Results = append(out.Results, batchResult{NotStarted: true, Reason: stop})
			continue
		}
		// Each element is its own admission: a steering message or a cancel
		// queued while the batch runs stops the suffix, which is reported
		// not_started with a reason rather than invented.
		if cause := st.admit(); cause != "" {
			stop = fmt.Sprintf("request %d was not started: %s", i, stopMessage(cause))
			out.Results = append(out.Results, batchResult{NotStarted: true, Reason: stop})
			continue
		}
		if budget-used < minElementRoom {
			stop = "the batch reply budget is exhausted"
			out.Results = append(out.Results, batchResult{NotStarted: true, Reason: stop})
			continue
		}
		var req batchRequest
		ed := json.NewDecoder(bytes.NewReader(rawElem))
		ed.DisallowUnknownFields()
		if err := ed.Decode(&req); err != nil {
			out.Results = append(out.Results, batchResult{Error: &CallError{
				Class: "invalid_args", Message: fmt.Sprintf("request %d: %v", i, err),
			}})
			continue
		}
		if !localTools[req.Tool] {
			out.Results = append(out.Results, batchResult{Error: &CallError{
				Class:   "invalid_args",
				Message: fmt.Sprintf("request %d: %q is not a local read/search/ls tool", i, req.Tool),
			}})
			continue
		}
		elemArgs := req.Args
		if len(elemArgs) == 0 || string(elemArgs) == "null" {
			elemArgs = json.RawMessage("{}")
		}
		if cerr := checkGuestArgs(req.Tool, guestByFrame[req.Tool], elemArgs); cerr != nil {
			cerr.Message = fmt.Sprintf("request %d: %s", i, cerr.Message)
			out.Results = append(out.Results, batchResult{Error: cerr})
			continue
		}
		value, cerr := st.dispatch(ctx, Call{ID: f.ID, Op: "call", Name: req.Tool, Args: elemArgs, Index: i})
		if cerr != nil {
			e := &CallError{Class: hostClass(cerr.Class), Message: cerr.Message, Line: cerr.Line}
			st.recordFault(e)
			st.charged += int64(len(e.Message))
			if fatalClasses[e.Class] {
				stop = fmt.Sprintf("request %d failed with %s; the rest were not started", i, e.Class)
			}
			out.Results = append(out.Results, batchResult{Error: e})
			continue
		}
		if !st.charge(len(value)) {
			stop = st.exhaust
			out.Results = append(out.Results, batchResult{Error: &CallError{Class: "limit", Message: st.exhaust}})
			continue
		}
		enc, err := json.Marshal(batchResult{OK: true, Value: value})
		if err != nil {
			out.Results = append(out.Results, batchResult{Error: &CallError{
				Class: "host", Message: fmt.Sprintf("request %d: %v", i, err),
			}})
			continue
		}
		if used+int64(len(enc)) > budget-minElementRoom {
			stop = "the batch reply budget is exhausted"
			out.Results = append(out.Results, batchResult{Error: &CallError{
				Class:   "limit",
				Message: fmt.Sprintf("request %d ran, but its result does not fit the batch reply budget", i),
			}})
			continue
		}
		used += int64(len(enc))
		out.Results = append(out.Results, batchResult{OK: true, Value: value})
	}
	// After the batch: a cause that arrived while the last element ran latches
	// here, so the program's next admission — or its return — is a stop. The
	// reply still reports the batch it actually ran.
	st.admit()
	out.Bytes = st.charged
	for _, r := range out.Results {
		if r.NotStarted {
			out.NotStarted++
		}
	}
	out.Complete = out.NotStarted == 0
	val, err := json.Marshal(out)
	if err != nil {
		return st.refuse(f.ID, "host", "the batch reply could not be encoded")
	}
	if len(val) > TheABI.Limits.ResponseBytes {
		return st.refuse(f.ID, "limit", fmt.Sprintf("the batch reply is %d bytes; a frame carries at most %d", len(val), TheABI.Limits.ResponseBytes))
	}
	return reply{ID: f.ID, Value: val}
}

// ---- the guest argument schema ------------------------------------------

// checkGuestArgs enforces the ABI's declared argument shape host-side: a field
// that is not declared is refused (that is how a `next` cursor stays out of v4),
// and a required field must be present. It runs before the dispatcher, so an
// unknown argument is never charged against policy.
func checkGuestArgs(name string, op GuestOp, args json.RawMessage) *CallError {
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	var m map[string]json.RawMessage
	if err := dec.Decode(&m); err != nil {
		return &CallError{Class: "invalid_args", Message: fmt.Sprintf("%s takes a JSON object of named fields: %v", name, err)}
	}
	if m == nil {
		return &CallError{Class: "invalid_args", Message: fmt.Sprintf("%s takes a JSON object of named fields", name)}
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return &CallError{Class: "invalid_args", Message: fmt.Sprintf("%s takes exactly one JSON object", name)}
	}
	declared := map[string]bool{}
	for _, a := range op.Args {
		declared[a.Name] = true
	}
	for k := range m {
		if !declared[k] {
			return &CallError{Class: "invalid_args", Message: fmt.Sprintf("%s does not accept %q (fields: %s)", name, k, argNames(op))}
		}
	}
	for _, a := range op.Args {
		raw, ok := m[a.Name]
		if a.Required && (!ok || string(raw) == "null") {
			return &CallError{Class: "invalid_args", Message: fmt.Sprintf("%s requires %q", name, a.Name)}
		}
	}
	return nil
}

func argNames(op GuestOp) string {
	names := make([]string, 0, len(op.Args))
	for _, a := range op.Args {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}

// catalogFrames lists the frame names an unknown call could have meant.
func catalogFrames() string {
	frames := make([]string, 0, len(guestByFrame))
	for name := range guestByFrame {
		frames = append(frames, name)
	}
	sort.Strings(frames)
	return strings.Join(frames, ", ")
}

// ClipUTF8 truncates s to at most n bytes without splitting a rune. A clipped
// record is JSON a program will parse, so it must stay valid UTF-8; the stage
// lane reuses it for the proposed-image window.
func ClipUTF8(s string, n int) string { return clipUTF8(s, n) }

func clipUTF8(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n && utf8.ValidString(s) {
		return s
	}
	if len(s) > n {
		// Back off to the start of the rune the cut would split.
		for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	// The byte cap itself can leave a partial rune at the tail; drop it.
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
