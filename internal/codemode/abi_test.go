package codemode

import (
	"slices"
	"strings"
	"testing"
)

// The contract is data, and a contradiction in it must fail here rather than in
// a user's session: the exports, the allowlist split, the frame and the limits.
func TestABIContract(t *testing.T) {
	if err := TheABI.validate(); err != nil {
		t.Fatalf("abi.json is self-contradictory: %v", err)
	}
	want := map[string]bool{"memory": true, "qjs_init": true, "qjs_run": true, "qjs_destroy": true, "moca_alloc": true, "moca_free": true}
	for _, e := range TheABI.Exports {
		if !want[e] {
			t.Fatalf("abi.json exports %q, which the engine does not know", e)
		}
		delete(want, e)
	}
	if len(want) != 0 {
		t.Fatalf("abi.json is missing exports: %v", want)
	}
	if TheABI.Limits.LinearMemoryPages*65536 != 32<<20 {
		t.Fatalf("linear memory = %d pages, want 512 (32 MiB)", TheABI.Limits.LinearMemoryPages)
	}
	if TheABI.Limits.JSHeapBytes != 12<<20 || TheABI.Limits.JSStackBytes != 1<<20 {
		t.Fatalf("guest limits = %d/%d, want 12 MiB heap / 1 MiB stack", TheABI.Limits.JSHeapBytes, TheABI.Limits.JSStackBytes)
	}
	// The forbidden list is the security property: the guest has no filesystem
	// and no sockets, so these imports must never be allowed.
	allowed := map[string]bool{}
	for _, i := range TheABI.AllowedImports {
		allowed[i] = true
	}
	for _, bad := range TheABI.ForbiddenImports {
		if allowed[bad] {
			t.Fatalf("forbidden import %q is allowlisted", bad)
		}
	}
	for _, prefix := range []string{"path_", "sock_", "poll_oneoff", "fd_prestat_"} {
		found := false
		for _, f := range TheABI.ForbiddenImports {
			if strings.Contains(f, prefix) {
				found = true
			}
		}
		if !found {
			t.Fatalf("abi.json does not forbid the %s* imports", prefix)
		}
	}
	if !slices.Equal(TheABI.Frame.Fields, []string{"id", "op", "name", "args"}) {
		t.Fatalf("frame fields = %v, want id,op,name,args", TheABI.Frame.Fields)
	}
	if !slices.Equal(TheABI.Frame.Ops, []string{"call", "text", "log"}) {
		t.Fatalf("frame ops = %v", TheABI.Frame.Ops)
	}
}

// The guest surface of this slice is a deliberate, small set: the tool
// methods the build serves, including the live lane's tools.shell,
// tools.mcp.search, tools.mcp.describe and tools.mcp.call. Growing it is a
// contract change, so the pin fails rather than drifting.
func TestGuestSurfaceIsPinned(t *testing.T) {
	want := []string{"tools.batchRead", "tools.ls", "tools.mcp.call", "tools.mcp.describe", "tools.mcp.search", "tools.read", "tools.search", "tools.shell", "tools.stageEdit", "tools.stageWrite", "tools.web.fetch", "tools.web.search"}
	if got := GuestNames(); !slices.Equal(got, want) {
		t.Fatalf("guest surface = %v, want %v", got, want)
	}
	for _, name := range want {
		if op := guestByMethod[name]; op.Frame == "" || op.Op != "call" {
			t.Fatalf("%s: frame/op = %q/%q", name, op.Frame, op.Op)
		}
	}
	if guestByFrame["batch.read"].Frame == "" {
		t.Fatal("batch.read is not addressable by frame name")
	}
	if !strings.Contains(TheABI.Guest["tools.search"].Returns, "shown") {
		t.Fatalf("tools.search returns = %q, want shown field documented", TheABI.Guest["tools.search"].Returns)
	}
}

// A contract that contradicts itself must be rejected, not carried into the
// engine: a page count that cannot hold the memory, an export the host does not
// call, an empty guest entry.
func TestABIValidateRejectsContradictions(t *testing.T) {
	broken := func(mutate func(*ABI)) error {
		// Deep copy: the guest table is a map and the slices share backing
		// arrays, so a mutation must not reach TheABI.
		a := TheABI
		a.Exports = slices.Clone(a.Exports)
		a.AllowedImports = slices.Clone(a.AllowedImports)
		a.ForbiddenImports = slices.Clone(a.ForbiddenImports)
		a.Frame.Fields = slices.Clone(a.Frame.Fields)
		a.Frame.Ops = slices.Clone(a.Frame.Ops)
		a.Guest = make(map[string]GuestOp, len(TheABI.Guest))
		for k, v := range TheABI.Guest {
			v.Args = slices.Clone(v.Args)
			a.Guest[k] = v
		}
		mutate(&a)
		return a.validate()
	}
	cases := map[string]func(*ABI){
		"missing export":     func(a *ABI) { a.Exports = []string{"memory", "qjs_run"} },
		"page/byte mismatch": func(a *ABI) { a.Limits.LinearMemoryPages = 64 },
		"allowed+forbidden":  func(a *ABI) { a.ForbiddenImports = append(a.ForbiddenImports, a.AllowedImports[0]) },
		"empty frame":        func(a *ABI) { a.Frame.Fields = nil },
		"wrong frame":        func(a *ABI) { a.Frame.Fields = []string{"op", "id", "name", "args"} },
		"no guest":           func(a *ABI) { a.Guest = nil },
		"guest outside tools": func(a *ABI) {
			g := a.Guest["tools.read"]
			delete(a.Guest, "tools.read")
			a.Guest["read"] = g
		},
		"unknown op": func(a *ABI) {
			g := a.Guest["tools.read"]
			g.Op = "exec"
			a.Guest["tools.read"] = g
		},
		"duplicate frame": func(a *ABI) {
			g := a.Guest["tools.read"]
			g.Frame = "ls"
			a.Guest["tools.read"] = g
		},
		"no arguments": func(a *ABI) {
			g := a.Guest["tools.read"]
			g.Args = nil
			a.Guest["tools.read"] = g
		},
	}
	for name, mutate := range cases {
		if err := broken(mutate); err == nil {
			t.Fatalf("%s: a contradictory contract was accepted", name)
		}
	}
}

// The prelude is generated from the contract, so the catalog and the surface
// cannot disagree: every declared method is in the rendered source, and no
// placeholder survives.
func TestPreludeRendersTheCatalog(t *testing.T) {
	src := PreludeSource()
	for _, p := range placeholders {
		if strings.Contains(src, p) {
			t.Fatalf("placeholder %s survived rendering", p)
		}
	}
	for _, name := range GuestNames() {
		if !strings.Contains(src, `"`+name+`":`) {
			t.Fatalf("the rendered prelude does not declare %s", name)
		}
	}
	// The five raw globals appear only in the capture block.
	end := strings.Index(src, captureEndMarker)
	if end < 0 {
		t.Fatal("the capture block is missing")
	}
	if strings.Contains(src[end+len(captureEndMarker):], "__moca_") {
		t.Fatal("the rendered prelude names a raw reactor global after the capture block")
	}
}

// The abi.json ↔ prelude ↔ Go-struct triangle is the frame-shape gate: a
// prelude whose literal, marker or capture block no longer matches the contract
// must be refused, and so must a contract that no longer matches the struct.
func TestABIRejectsPreludeFrameMismatch(t *testing.T) {
	good := PreludeSource()
	if err := VerifyPrelude(good); err != nil {
		t.Fatalf("the shipped prelude does not verify: %v", err)
	}
	cases := []struct {
		name string
		mut  func(string) string
	}{
		{"marker reordered", func(s string) string {
			return strings.Replace(s, "/* __FRAME_FIELDS__ id,op,name,args */", "/* __FRAME_FIELDS__ op,id,name,args */", 1)
		}},
		{"marker removed", func(s string) string {
			return strings.Replace(s, "/* __FRAME_FIELDS__ id,op,name,args */", "", 1)
		}},
		{"literal reordered", func(s string) string {
			return strings.Replace(s, "var frame = { id: next, op: op,", "var frame = { op: op, id: next,", 1)
		}},
		{"literal loses a field", func(s string) string {
			return strings.Replace(s, "name: name, ", "", 1)
		}},
		{"global leaked after the capture block", func(s string) string {
			return s + "\n  globalThis.__moca_alloc = __alloc;\n"
		}},
		{"captured alias leaked after the capture block", func(s string) string {
			return s + "\n  globalThis.leakedAlloc = __alloc;\n"
		}},
		{"capture without a delete", func(s string) string {
			return strings.Replace(s, "delete globalThis.__moca_alloc;", "", 1)
		}},
		{"placeholder survives", func(s string) string {
			return s + "\nvar leak = __REQ_MAX__;\n"
		}},
	}
	for _, tc := range cases {
		if err := VerifyPrelude(tc.mut(good)); err == nil {
			t.Fatalf("%s: the prelude was accepted", tc.name)
		}
	}
	// A contract whose frame fields no longer match the prelude (or the struct)
	// is refused even though the source itself is untouched.
	doc := TheABI
	doc.Frame.Fields = []string{"op", "id", "name", "args"}
	if err := verifyPrelude(doc, good); err == nil {
		t.Fatal("a contract with reordered frame fields was accepted")
	}
}

// Host classes are host facts: the four the donor collapsed must survive as
// themselves, and only a class outside the vocabulary decays.
func TestHostClassIsFaithful(t *testing.T) {
	faithful := []string{"mismatch", "budget", "timeout", "limit", "refused", "invalid_args",
		"not_found", "not_regular", "outside", "denied", "changed", "busy", "host",
		"outcome_unknown", "cancelled", "script", "network_disabled"}
	for _, class := range faithful {
		if got := hostClass(class); got != class {
			t.Fatalf("host class %q became %q", class, got)
		}
	}
	for _, junk := range []string{"", "steered", "elapsed", "whatever"} {
		if got := hostClass(junk); got != "script" {
			t.Fatalf("unknown host class %q became %q, want script", junk, got)
		}
	}
}

// A guest may raise only the classes this prelude raises for its own checks;
// everything else it throws — including host-shaped names — is `script`.
func TestGuestClassAllowlist(t *testing.T) {
	keep := []string{"invalid_args", "limit", "mismatch"}
	for _, class := range keep {
		if got := classOf(class); got != class {
			t.Fatalf("guest class %q became %q", class, got)
		}
	}
	for _, forged := range []string{"", "script", "timeout", "budget", "not_found", "denied",
		"busy", "host", "cancelled", "outcome_unknown", "steered", "syntax", "oom", "crash",
		"refused", "network_disabled"} {
		if got := classOf(forged); got != "script" {
			t.Fatalf("guest class %q became %q, want script", forged, got)
		}
	}
}
