// Package codemode runs model-authored JavaScript in a QuickJS-NG reactor
// compiled to WASM and executed by wazero (SPECS §2). It is a leaf: stdlib and
// wazero only, never an internal/... import — the bridge to the agent lives in
// the next slice, which supplies a DispatchFunc.
//
// This package is the engine half of codemode v4 (plan v10, §3 and §6): one
// embedded reactor, one import (`moca.invoke`), an ID-bearing frame per guest
// call, the v4 guest API rendered from abi.json, and the faithful host error
// classes. It deliberately carries no policy: what a call may touch is the
// dispatcher's decision. The stage frames (stageWrite/stageEdit), their
// overlay/budgets/apply and the freshness rule live in the coordinator; the
// engine transports those frames and validates the private completion object.
// store/load, exit, sha256 and ALL_TOOLS are not part of this slice.
package codemode

// ABI pinned in abi.json and verified against the built reactor. The reactor
// is a shipped artifact, not a runtime download: the build recipe lives in
// reactor/BUILD.md and every fact it depends on is data here, so a rebuild that
// changes an export, an import, a frame field or a limit fails a test instead
// of failing at runtime in front of a user.

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/tetratelabs/wazero"
)

//go:embed abi.json
var abiJSON []byte

// ABI is the parsed contract. Import names are `<module>.<name>`.
type ABI struct {
	Exports          []string           `json:"exports"`
	RequiredImports  []string           `json:"required_imports"`
	AllowedImports   []string           `json:"allowed_imports"`
	ForbiddenImports []string           `json:"forbidden_imports"`
	Limits           Limits             `json:"limits"`
	RunStatus        map[string]string  `json:"run_status"`
	Frame            FrameSpec          `json:"frame"`
	Guest            map[string]GuestOp `json:"guest"`
}

// Limits are the byte budgets the guest is created with. The linear-memory
// page count is the wazero runtime knob and the artifact's own min=max limit;
// the rest are passed to qjs_init or enforced on a frame.
type Limits struct {
	LinearMemoryBytes int `json:"linear_memory_bytes"`
	LinearMemoryPages int `json:"linear_memory_pages"`
	JSHeapBytes       int `json:"js_heap_bytes"`
	LinearStackBytes  int `json:"linear_stack_bytes"`
	JSStackBytes      int `json:"js_stack_bytes"`
	RequestBytes      int `json:"request_bytes"`
	ResponseBytes     int `json:"response_bytes"`
}

// FrameSpec is the guest→host frame: its fields, in order, and the ops the host
// answers. The prelude's frame literal, these fields and the frame struct must
// all agree (verifyPrelude), and the host refuses an op outside Ops.
type FrameSpec struct {
	Comment string   `json:"comment"`
	Fields  []string `json:"fields"`
	Ops     []string `json:"ops"`
}

// GuestOp is one method of the guest API: the frame name it dispatches, the op
// that carries it and the argument shape the ABI declares. The prelude is
// rendered from these entries, so a method cannot exist without a declaration
// and a declaration cannot stay unwired (§3, V7-02).
type GuestOp struct {
	Frame   string     `json:"frame"`
	Op      string     `json:"op"`
	Summary string     `json:"summary"`
	Args    []GuestArg `json:"args"`
	Returns string     `json:"returns"`
	Example string     `json:"example"`
}

// GuestArg is one declared argument. An argument not listed here is rejected —
// which is how v4 refuses a `next` cursor (§3: "There is no opaque cursor").
type GuestArg struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Doc      string `json:"doc"`
}

// TheABI is the contract every build is measured against.
var TheABI = mustABI()

// guestByMethod and guestByFrame index TheABI.Guest; guestNames is the sorted
// method list searchTools and describeTool answer from.
var (
	guestByMethod = map[string]GuestOp{}
	guestByFrame  = map[string]GuestOp{}
	guestNames    []string
)

func init() {
	for name, op := range TheABI.Guest {
		guestByMethod[name] = op
		guestByFrame[op.Frame] = op
		guestNames = append(guestNames, name)
	}
	sort.Strings(guestNames)
}

// GuestNames returns the guest methods in sorted order: exactly what the
// prelude defines and searchTools can find.
func GuestNames() []string { return slices.Clone(guestNames) }

func mustABI() ABI {
	var a ABI
	if err := json.Unmarshal(abiJSON, &a); err != nil {
		panic("codemode: abi.json: " + err.Error())
	}
	if err := a.validate(); err != nil {
		panic("codemode: abi.json: " + err.Error())
	}
	return a
}

// validate rejects a contract that contradicts itself: an import both allowed
// and forbidden, an export set without the calls the engine makes, limits where
// the declared page count cannot hold the declared linear memory, a frame with
// no fields or an op the host does not answer, or a guest method with an
// incomplete argument shape.
func (a ABI) validate() error {
	need := []string{"memory", "qjs_init", "qjs_run", "qjs_destroy", "moca_alloc", "moca_free"}
	have := map[string]bool{}
	for _, e := range a.Exports {
		have[e] = true
	}
	for _, e := range need {
		if !have[e] {
			return fmt.Errorf("export %q is missing (the engine calls it)", e)
		}
	}
	allowed := map[string]bool{}
	for _, i := range a.AllowedImports {
		allowed[i] = true
	}
	for _, i := range a.ForbiddenImports {
		if allowed[i] {
			return fmt.Errorf("import %q is both allowed and forbidden", i)
		}
	}
	for _, i := range a.RequiredImports {
		if !allowed[i] && !strings.HasPrefix(i, "moca.") {
			return fmt.Errorf("required import %q is not in the allowlist", i)
		}
	}
	if got := a.Limits.LinearMemoryPages * 65536; got != a.Limits.LinearMemoryBytes {
		return fmt.Errorf("limits: %d pages is %d bytes, not the declared %d",
			a.Limits.LinearMemoryPages, got, a.Limits.LinearMemoryBytes)
	}
	if a.Limits.ResponseBytes <= a.Limits.RequestBytes {
		return fmt.Errorf("limits: response (%d) must exceed request (%d)", a.Limits.ResponseBytes, a.Limits.RequestBytes)
	}
	if len(a.Frame.Fields) == 0 || len(a.Frame.Ops) == 0 {
		return fmt.Errorf("frame: fields and ops are both required")
	}
	if !slices.Equal(a.Frame.Fields, frameStructFields()) {
		return fmt.Errorf("frame.fields = %v, the Go frame struct carries %v", a.Frame.Fields, frameStructFields())
	}
	if len(a.Guest) == 0 {
		return fmt.Errorf("guest: the API surface is empty")
	}
	frames := map[string]string{}
	for name, op := range a.Guest {
		if !strings.HasPrefix(name, "tools.") {
			return fmt.Errorf("guest %q: every method lives under tools.", name)
		}
		if op.Frame == "" {
			return fmt.Errorf("guest %q: no frame name", name)
		}
		if !slices.Contains(a.Frame.Ops, op.Op) {
			return fmt.Errorf("guest %q: op %q is not in frame.ops %v", name, op.Op, a.Frame.Ops)
		}
		if other, dup := frames[op.Frame]; dup {
			return fmt.Errorf("guest %q and %q both dispatch frame %q", name, other, op.Frame)
		}
		frames[op.Frame] = name
		if len(op.Args) == 0 {
			return fmt.Errorf("guest %q: no declared arguments", name)
		}
		seen := map[string]bool{}
		for _, arg := range op.Args {
			if arg.Name == "" || arg.Type == "" {
				return fmt.Errorf("guest %q: an argument needs a name and a type", name)
			}
			if seen[arg.Name] {
				return fmt.Errorf("guest %q: argument %q is declared twice", name, arg.Name)
			}
			seen[arg.Name] = true
		}
		if op.Summary == "" || op.Returns == "" || op.Example == "" {
			return fmt.Errorf("guest %q: summary, returns and example are all required (describeTool renders them)", name)
		}
	}
	return nil
}

// VerifyModule checks a built reactor against the ABI: refusing a missing
// export, a memory that is not the pinned 512-page min=max window, an import
// outside the allowlist, and any import the contract explicitly forbids. It
// decodes the module rather than instantiating it, so it costs one parse and
// needs no runtime.
//
// This is the artifact gate: `path_*`, `fd_prestat_*`, `sock_*` and
// `poll_oneoff` must never appear, because the guest has no filesystem and no
// sockets — the bridge is the only authority.
func VerifyModule(wasm []byte) error {
	ctx := context.Background()
	cfg := wazero.NewRuntimeConfig().WithMemoryLimitPages(uint32(TheABI.Limits.LinearMemoryPages))
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	defer rt.Close(ctx)

	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return fmt.Errorf("reactor: %w", err)
	}
	defer compiled.Close(ctx)

	exports := map[string]bool{}
	for _, f := range compiled.ExportedFunctions() {
		for _, name := range f.ExportNames() {
			exports[name] = true
		}
	}
	for name := range compiled.ExportedMemories() {
		exports[name] = true
	}
	var missing []string
	for _, want := range TheABI.Exports {
		if !exports[want] {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("reactor is missing export(s): %s", strings.Join(missing, ", "))
	}

	// The linear memory is the guest's whole address space, and the pinned
	// artifact declares min=max 512 pages: an artifact that can grow past the
	// runtime's page limit would fail at instantiation instead of at the gate.
	mem := compiled.ExportedMemories()["memory"]
	if mem == nil {
		return fmt.Errorf("reactor exports no memory")
	}
	pages := uint32(TheABI.Limits.LinearMemoryPages)
	min, max, hasMax := mem.Min(), uint32(0), false
	if m, ok := mem.Max(); ok {
		max, hasMax = m, true
	}
	if min != pages || !hasMax || max != pages {
		return fmt.Errorf("reactor memory is min=%d max=%d (bounded %v), want min=max=%d pages",
			min, max, hasMax, pages)
	}

	imports, err := wasmImports(wasm)
	if err != nil {
		return fmt.Errorf("reactor: %w", err)
	}
	allowed := map[string]bool{}
	for _, i := range TheABI.AllowedImports {
		allowed[i] = true
	}
	for _, i := range TheABI.RequiredImports {
		allowed[i] = true
	}
	seen := map[string]bool{}
	for _, imp := range imports {
		name := imp.Module + "." + imp.Name
		seen[name] = true
		if !allowed[name] {
			return fmt.Errorf("reactor imports %q, which is not in abi.json's allowlist", name)
		}
	}
	for _, req := range TheABI.RequiredImports {
		if !seen[req] {
			return fmt.Errorf("reactor does not import %q — the guest could not reach the host", req)
		}
	}
	return nil
}

// rawGlobals are the five functions moca_host.c installs on the guest's global
// object. All five are memory or invoke primitives: the prelude captures them
// into a closure and deletes them, so guest code can neither forge a frame nor
// touch linear memory (§6, V6-14).
var rawGlobals = []string{"__moca_alloc", "__moca_free", "__moca_store", "__moca_slice", "__moca_invoke"}

// preludeLeakRe matches a global assignment whose statement carries one of the
// captured reactor aliases: the shape a leak takes when an edit hands a raw
// helper to the guest without naming a `__moca_` global.
var preludeLeakRe = regexp.MustCompile(`globalThis\.[A-Za-z_$][\w$]*\s*=\s*[^;\n]*\b(__alloc|__free|__store|__slice|__invoke)\b`)

const (
	frameFieldsMarker = "/* __FRAME_FIELDS__ "
	frameFieldsClose  = " */"
	captureEndMarker  = "delete globalThis.__moca_invoke;"
)

// placeholders are the render-time slots prelude.go substitutes; one surviving
// is a syntax error inside the guest.
var placeholders = []string{"__API__", "__REQ_MAX__", "__RES_MAX__", "__BATCH_MAX__"}

// frameStructFields is the Go frame's field list, read from its json tags.
func frameStructFields() []string {
	t := reflect.TypeOf(frame{})
	out := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name == "" || name == "-" {
			continue
		}
		out = append(out, name)
	}
	return out
}

// VerifyPrelude checks a rendered prelude against the ABI: the frame literal
// must declare abi.json's fields in order, no placeholder may survive, and all
// five raw reactor globals must be captured and deleted before any other code
// runs — with nothing naming them afterwards.
func VerifyPrelude(src string) error { return verifyPrelude(TheABI, src) }

func verifyPrelude(a ABI, src string) error {
	for _, p := range placeholders {
		if strings.Contains(src, p) {
			return fmt.Errorf("prelude: placeholder %s survived rendering", p)
		}
	}

	fields, err := markerFields(src)
	if err != nil {
		return err
	}
	if !slices.Equal(fields, a.Frame.Fields) {
		return fmt.Errorf("prelude: the frame literal declares %v, abi.json declares %v", fields, a.Frame.Fields)
	}
	if !slices.Equal(a.Frame.Fields, frameStructFields()) {
		return fmt.Errorf("prelude: abi.json frame fields %v, the Go frame struct carries %v", a.Frame.Fields, frameStructFields())
	}
	lit, err := frameLiteral(src)
	if err != nil {
		return err
	}
	if !slices.Equal(lit, a.Frame.Fields) {
		return fmt.Errorf("prelude: the frame object %v does not match abi.json's %v", lit, a.Frame.Fields)
	}

	end := strings.Index(src, captureEndMarker)
	if end < 0 {
		return fmt.Errorf("prelude: the capture block does not delete globalThis.__moca_invoke")
	}
	head, tail := src[:end+len(captureEndMarker)], src[end+len(captureEndMarker):]
	if strings.Contains(tail, "__moca_") {
		return fmt.Errorf("prelude: a raw reactor global is named after the capture block — guest code could reach linear memory")
	}
	// The captured aliases themselves must not be handed to the guest either:
	// `globalThis.leakedAlloc = __alloc` names no raw global and would sail
	// past the check above. The cheap gate is a direct global assignment whose
	// statement carries a captured alias; an indirect two-step leak is a
	// deliberate edit this text check cannot see.
	if m := preludeLeakRe.FindString(tail); m != "" {
		return fmt.Errorf("prelude: %q exposes a captured reactor helper on the global object — guest code could reach linear memory", strings.TrimSpace(m))
	}
	for _, g := range rawGlobals {
		if strings.Count(head, "globalThis."+g) != 2 {
			return fmt.Errorf("prelude: %s must be read from globalThis and deleted exactly once", g)
		}
		if !strings.Contains(head, "delete globalThis."+g+";") {
			return fmt.Errorf("prelude: %s is captured but never deleted", g)
		}
	}
	return nil
}

// markerFields reads the prelude's own declaration of its frame literal.
func markerFields(src string) ([]string, error) {
	start := strings.Index(src, frameFieldsMarker)
	if start < 0 {
		return nil, fmt.Errorf("prelude: no %q marker", strings.TrimSpace(frameFieldsMarker))
	}
	rest := src[start+len(frameFieldsMarker):]
	stop := strings.Index(rest, frameFieldsClose)
	if stop < 0 {
		return nil, fmt.Errorf("prelude: the frame marker is not closed")
	}
	raw := strings.Split(rest[:stop], ",")
	out := make([]string, 0, len(raw))
	for _, f := range raw {
		out = append(out, strings.TrimSpace(f))
	}
	return out, nil
}

var frameKeyRe = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*):\s`)

// frameLiteral returns the keys of the prelude's `var frame = {…}` object.
func frameLiteral(src string) ([]string, error) {
	const open = "var frame = {"
	start := strings.Index(src, open)
	if start < 0 {
		return nil, fmt.Errorf("prelude: no frame literal")
	}
	rest := src[start+len(open):]
	stop := strings.Index(rest, "};")
	if stop < 0 {
		return nil, fmt.Errorf("prelude: the frame literal is not closed")
	}
	var keys []string
	for _, m := range frameKeyRe.FindAllStringSubmatch(rest[:stop], -1) {
		keys = append(keys, m[1])
	}
	return keys, nil
}
