package codemode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// TestReactorPin is the artifact pin the plan names: 990,808 bytes, the
// recorded digest, a linear memory declared min=max 512 pages and the qjs_run
// export. The file on disk and the embedded bytes must be the same artifact.
func TestReactorPin(t *testing.T) {
	const (
		wantBytes = 990808
		wantSHA   = "4e010d826bb174b03a4f6e39660ef403e6e3e13b09aa4517d493bcfceeed05d4"
	)
	onDisk, err := os.ReadFile("reactor/qjs-moca-reactor.wasm")
	if err != nil {
		t.Fatalf("read the committed artifact: %v", err)
	}
	if len(reactorBytes) != wantBytes {
		t.Fatalf("the embedded reactor is %d bytes, the pin is %d", len(reactorBytes), wantBytes)
	}
	sum := sha256.Sum256(reactorBytes)
	if got := hex.EncodeToString(sum[:]); got != wantSHA {
		t.Fatalf("the embedded reactor sha256 is %s, the pin is %s", got, wantSHA)
	}
	if diskSum := sha256.Sum256(onDisk); diskSum != sum {
		t.Fatalf("reactor/qjs-moca-reactor.wasm and the embedded bytes differ")
	}

	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(uint32(TheABI.Limits.LinearMemoryPages)))
	defer rt.Close(ctx)
	compiled, err := rt.CompileModule(ctx, reactorBytes)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	defer compiled.Close(ctx)
	if _, ok := compiled.ExportedFunctions()["qjs_run"]; !ok {
		t.Fatal("the reactor does not export qjs_run")
	}
	mem := compiled.ExportedMemories()["memory"]
	if mem == nil {
		t.Fatal("the reactor exports no memory")
	}
	max, bounded := mem.Max()
	if mem.Min() != 512 || !bounded || max != 512 {
		t.Fatalf("memory is min=%d max=%d (bounded %v), want min=max=512 pages", mem.Min(), max, bounded)
	}
	if err := VerifyModule(reactorBytes); err != nil {
		t.Fatalf("the embedded reactor violates abi.json: %v", err)
	}
}

// The deadline is clamped at start, not trusted from the caller: a non-positive
// value is the documented default, and anything outside the band is pulled back
// into it.
func TestTimeoutClamps(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want time.Duration
	}{
		{0, DefaultTimeout},
		{-5 * time.Second, DefaultTimeout},
		{500 * time.Millisecond, MinTimeout},
		{1 * time.Second, MinTimeout},
		{7 * time.Second, 7 * time.Second},
		{30 * time.Second, MaxTimeout},
		{10 * time.Minute, MaxTimeout},
	}
	for _, tc := range cases {
		if got := clampTimeout(tc.in); got != tc.want {
			t.Fatalf("%v: clamped to %v, want %v", tc.in, got, tc.want)
		}
	}
}

// A pause is a real suspension, not a longer budget: the clock stays live
// past its budget while paused and expires only after the remaining time runs
// once the resume lands. The parent's own context is untouched either way.
func TestActiveClockPauseSuspendsTheBudget(t *testing.T) {
	clk := newActiveClock(context.Background(), 60*time.Millisecond)
	defer clk.stop()
	if _, ok := ClockFrom(clk.ctx); ok {
		t.Fatal("the raw clock context carries no hook until Execute attaches it")
	}
	resume := clk.Pause()
	if clk.Expired() {
		t.Fatal("a pause at time 0 expired the budget")
	}
	time.Sleep(120 * time.Millisecond)
	if clk.ctx.Err() != nil || clk.Expired() {
		t.Fatalf("the budget ran down while paused: err=%v expired=%v", clk.ctx.Err(), clk.Expired())
	}
	start := time.Now()
	resume()
	select {
	case <-clk.ctx.Done():
		if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
			t.Fatalf("the budget expired after only %v of its remaining time", elapsed)
		}
		if cause := context.Cause(clk.ctx); !errors.Is(cause, errBudgetExhausted) {
			t.Fatalf("cause = %v, want the budget's own", cause)
		}
	case <-time.After(time.Second):
		t.Fatal("the resumed budget never expired")
	}
	// A second resume is a no-op, and a pause after expiry cannot resurrect it.
	resume()
	if r := clk.Pause(); r != nil {
		r()
	}
	if !clk.Expired() {
		t.Fatal("an expired clock stopped reading as expired")
	}
}

// A zero Options field is the default; an explicit one is clamped, never
// widened by the caller.
func TestOptionsNorm(t *testing.T) {
	got := Options{}.norm()
	if got.Timeout != DefaultTimeout || got.MaxCalls != DefaultMaxCalls ||
		got.MaxOutputBytes != DefaultMaxOutputBytes || got.MaxInspectBytes != DefaultMaxInspectBytes {
		t.Fatalf("zero options = %+v, want the documented defaults", got)
	}
	got = Options{Timeout: time.Minute, MaxCalls: 10_000, MaxOutputBytes: 1 << 20, MaxInspectBytes: 1}.norm()
	if got.Timeout != MaxTimeout || got.MaxCalls != MaxMaxCalls || got.MaxOutputBytes != MaxMaxOutputBytes {
		t.Fatalf("oversized options = %+v, want the ceilings", got)
	}
	got = Options{Timeout: time.Millisecond, MaxCalls: -1, MaxOutputBytes: -1}.norm()
	if got.Timeout != MinTimeout || got.MaxCalls != DefaultMaxCalls || got.MaxOutputBytes != DefaultMaxOutputBytes {
		t.Fatalf("undersized options = %+v", got)
	}
}

func TestStatusClass(t *testing.T) {
	want := map[int32]string{1: "syntax", 2: "script", 3: "oom", 4: "limit", 5: "limit", 6: "crash", 99: "crash"}
	for status, class := range want {
		if got := statusClass(status); got != class {
			t.Fatalf("status %d = %q, want %q", status, got, class)
		}
	}
}

// A host refusal keeps its own class through the guest's rethrow — but only
// because the host really sent that class and message. A pair the host never
// sent is a forged class and reads as `script`.
func TestDecodeEnvelope(t *testing.T) {
	fresh := func() *hostState { return &hostState{faults: map[string]string{}} }

	out, cerr := decodeEnvelope(fresh(), 0, []byte(`{"value":{"moca":1,"status":"ok","value":{"complete":true},"message":""},"error":null}`))
	if cerr != nil || string(out.Value) != `{"complete":true}` || out.Status != StatusOK {
		t.Fatalf("ok envelope = %+v / %v", out, cerr)
	}

	// The completion object is strictly validated: a missing one, an unknown
	// version, an unknown status or a smuggle-through status are all crashes,
	// never a successful null.
	bad := []struct {
		name string
		raw  string
	}{
		{"no object", `{"value":null,"error":null}`},
		{"not an object", `{"value":7,"error":null}`},
		{"version", `{"value":{"moca":2,"status":"ok","value":1,"message":""},"error":null}`},
		{"status", `{"value":{"moca":1,"status":"maybe","value":1,"message":""},"error":null}`},
		{"ok with message", `{"value":{"moca":1,"status":"ok","value":1,"message":"x"},"error":null}`},
		{"unserializable without message", `{"value":{"moca":1,"status":"unserializable","value":null,"message":""},"error":null}`},
		{"unknown field", `{"value":{"moca":1,"status":"ok","value":1,"message":"","extra":true},"error":null}`},
	}
	for _, tc := range bad {
		if _, cerr := decodeEnvelope(fresh(), 0, []byte(tc.raw)); cerr == nil || cerr.Class != "crash" {
			t.Fatalf("%s: envelope = %s, want crash, got %v", tc.name, tc.raw, cerr)
		}
	}
	out, cerr = decodeEnvelope(fresh(), 0, []byte(`{"value":{"moca":1,"status":"unserializable","value":null,"message":"cycle"},"error":null}`))
	if cerr == nil || cerr.Class != StatusUnserializable || out.Status != StatusUnserializable || out.Message != "cycle" {
		t.Fatalf("unserializable completion = %+v / %v", out, cerr)
	}

	st := fresh()
	st.recordFault(&CallError{Class: "refused", Message: "outside the workspace"})
	out, cerr = decodeEnvelope(st, 2, []byte(`{"value":null,"error":{"class":"refused","message":"outside the workspace","line":3}}`))
	if cerr == nil || cerr.Class != "refused" || cerr.Line != 3 {
		t.Fatalf("a host refusal must keep its class: %v", cerr)
	}
	if !strings.Contains(cerr.Error(), "line 3") {
		t.Fatalf("the line must be in the message: %q", cerr.Error())
	}

	_, cerr = decodeEnvelope(fresh(), 2, []byte(`{"value":null,"error":{"class":"refused","message":"outside the workspace"}}`))
	if cerr == nil || cerr.Class != "script" {
		t.Fatalf("a refused class the host never sent must read as script, got %v", cerr)
	}
	for _, forged := range []string{"timeout", "budget", "steered", "cancelled", "busy", "host"} {
		_, cerr = decodeEnvelope(fresh(), 2, []byte(`{"value":null,"error":{"class":"`+forged+`","message":"forged"}}`))
		if cerr == nil || cerr.Class != "script" {
			t.Fatalf("forged %q survived as %v", forged, cerr)
		}
	}
	if _, cerr = decodeEnvelope(fresh(), 1, nil); cerr == nil || cerr.Class != "syntax" {
		t.Fatalf("status without an envelope = %v", cerr)
	}
	if _, cerr = decodeEnvelope(fresh(), 0, nil); cerr == nil || cerr.Class != "crash" {
		t.Fatalf("status 0 without an envelope must fail, got %v", cerr)
	}
	if _, cerr = decodeEnvelope(fresh(), 0, []byte("not json")); cerr == nil || cerr.Class != "crash" {
		t.Fatalf("a malformed envelope must fail, got %v", cerr)
	}
	if _, cerr = decodeEnvelope(fresh(), 3, []byte(`{"value":null,"error":null}`)); cerr == nil || cerr.Class != "oom" {
		t.Fatalf("status 3 with no error object = %v", cerr)
	}
}

// Without the artifact the engine refuses loudly and leaves the slot free: a
// second call must not be told busy because the first one failed.
func TestExecuteWithoutReactor(t *testing.T) {
	saved := reactorBytes
	reactorBytes = nil
	defer func() { reactorBytes = saved }()

	e := &Engine{}
	dispatch := func(ctx context.Context, call Call) (json.RawMessage, *CallError) {
		return json.RawMessage(`null`), nil
	}
	_, cerr := e.Execute(context.Background(), "1+1", dispatch, Options{})
	if cerr == nil || cerr.Class != "crash" || !strings.Contains(cerr.Message, "reactor") {
		t.Fatalf("want a crash naming the missing reactor, got %v", cerr)
	}
	if _, cerr = e.Execute(context.Background(), "1+1", dispatch, Options{}); cerr != nil && cerr.Class == "busy" {
		t.Fatal("a failed execution left the slot busy")
	}
}

// VerifyModule is the artifact gate: garbage is refused, and the contract it
// checks is the one in abi.json.
func TestVerifyModuleRejectsGarbage(t *testing.T) {
	if err := VerifyModule([]byte("not wasm")); err == nil {
		t.Fatal("garbage was accepted as a reactor")
	}
	if err := VerifyModule(nil); err == nil {
		t.Fatal("an empty module was accepted")
	}
}

// The leaf rule: this package is stdlib + wazero only. A dependency on any
// internal/... package would make the reactor's contract depend on the agent and
// destroy the layering the next slice relies on — including through a test.
func TestPackageIsALeaf(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "github.com/adeotek/moca/internal/"
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(p, prefix) {
				t.Fatalf("%s imports %s — internal/codemode must stay a leaf", name, p)
			}
		}
	}
}

type stubNullAllocFn struct{ api.Function }

func (stubNullAllocFn) Call(context.Context, ...uint64) ([]uint64, error) {
	return []uint64{0}, nil
}

type stubNullAllocMod struct{ api.Module }

func (stubNullAllocMod) Memory() api.Memory { return nil }

func (stubNullAllocMod) ExportedFunction(name string) api.Function {
	switch name {
	case "qjs_run", "moca_alloc", "moca_free", "qjs_init", "qjs_destroy":
		return stubNullAllocFn{}
	}
	return nil
}

// Regression test for L-8: a 0 (NULL) return from moca_alloc must report clean
// `oom` instead of writing to linear address 0 (both in instance.alloc and
// instance.init), and the prelude must guard null returns from __alloc.
func TestAllocNullReturnsOOM(t *testing.T) {
	in := &instance{allocFn: stubNullAllocFn{}}
	if ptr, cerr := in.alloc(context.Background(), 64); cerr == nil || cerr.Class != "oom" || ptr != 0 {
		t.Fatalf("alloc(null) = (%d, %+v), want (0, Class:oom)", ptr, cerr)
	}
	in2 := &instance{mod: stubNullAllocMod{}, allocFn: stubNullAllocFn{}}
	if cerr := in2.init(context.Background()); cerr == nil || cerr.Class != "oom" {
		t.Fatalf("init(null alloc) = %+v, want Class:oom", cerr)
	}
	src := PreludeSource()
	if !strings.Contains(src, "if (!resPtr)") || !strings.Contains(src, "if (!reqPtr)") {
		t.Fatal("rendered prelude is missing null-pointer guards on __alloc")
	}
}
