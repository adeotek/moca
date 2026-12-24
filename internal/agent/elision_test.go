package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

func TestStaleResults(t *testing.T) {
	use := func(id, name, in string) compact.Entry {
		return compact.Entry{ID: "u" + id, Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(in)}}
	}
	res := func(id, content string, isErr bool) compact.Entry {
		return compact.Entry{ID: "r" + id, Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: id, Content: content, IsError: isErr}}
	}
	big := strings.Repeat("x", 4000)
	live := []compact.Entry{
		{ID: "unil", Kind: compact.KindToolUse},                   // nil Call must not panic or match
		use("1", "read", `{"path":"a.go"}`), res("1", big, false), // superseded by 3 (same call)
		use("2", "read", `{"path":"b.go"}`), res("2", big, false), // superseded by the write of ./b.go
		use("3", "read", `{"path": "a.go"}`), res("3", big, false), // newest: kept
		use("4", "write", `{"path":"./b.go","content":"x"}`), res("4", "ok", false),
		use("5", "read", `{"path":"c.go"}`), res("5", big, false), // a failed write does not supersede
		use("6", "write", `{"path":"c.go","content":"x"}`), res("6", "refused", true),
		use("7", "shell", `{"command":"go test ./..."}`), res("7", big, true),
		use("8", "shell", `{"command":"go test ./..."}`), res("8", "ok", false),
		use("9", "read", `{"path":"d.go"}`), res("9", big, false), // a later errored repeat is not a replacement
		use("10", "read", `{"path":"d.go"}`), res("10", "boom", true),
		res("97", big, false), // orphan results: their call left the window — they match nothing
		res("98", big, false),
	}
	ids, saved := staleResults(live)
	// r7 is an errored result and stays live (errors are evidence, never a
	// stale view); r1, r2 are superseded by the same call / whole-file write.
	if strings.Join(ids, ",") != "r1,r2" || saved < 1900 {
		t.Fatalf("ids=%v saved=%d", ids, saved)
	}
}

// TestStaleResultsSupersession: the wider read, the edit-then-reread and the
// three-edits rules — plus the no-false-elision cases (disjoint windows stay
// live, the newest edit diff stays live, an errored edit supersedes nothing).
func TestStaleResultsSupersession(t *testing.T) {
	use := func(id, name, in string) compact.Entry {
		return compact.Entry{ID: "u" + id, Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(in)}}
	}
	res := func(id, content string, isErr bool) compact.Entry {
		return compact.Entry{ID: "r" + id, Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: id, Content: content, IsError: isErr}}
	}
	big := strings.Repeat("x", 4000)
	// (a) wide re-read covers a narrow earlier read; a disjoint earlier read stays live.
	live := []compact.Entry{
		use("1", "read", `{"path":"a.go","offset":1,"limit":50}`), res("1", big+"\n[lines 1-50 of 1000]", false),
		use("2", "read", `{"path":"a.go","limit":400}`), res("2", big+"\n[lines 1-400 of 1000]", false), // covers [1,400]
		use("3", "read", `{"path":"b.go","offset":1,"limit":20}`), res("3", big+"\n[lines 1-20 of 1000]", false),
		use("4", "read", `{"path":"b.go","offset":100,"limit":20}`), res("4", big+"\n[lines 100-119 of 1000]", false), // disjoint: 3 stays
	}
	if ids, _ := staleResults(live); strings.Join(ids, ",") != "r1" {
		t.Fatalf("covering read: ids=%v, want r1 (r3 disjoint must stay)", ids)
	}
	// (b) a read before an edit is stale once a later read shows the new file;
	// without the re-read it stays live.
	withoutReRead := []compact.Entry{
		use("1", "read", `{"path":"a.go"}`), res("1", big+"\n[lines 1-400 of 1000]", false),
		use("2", "edit", `{"path":"a.go","old_string":"x","new_string":"y"}`), res("2", "diff", false),
	}
	if ids, _ := staleResults(withoutReRead); len(ids) != 0 {
		t.Fatalf("read then edit without re-read must stay live: ids=%v", ids)
	}
	withReRead := append(append([]compact.Entry{}, withoutReRead...),
		use("3", "read", `{"path":"a.go"}`), res("3", big+"\n[lines 1-1000 of 1000]", false))
	if ids, _ := staleResults(withReRead); strings.Join(ids, ",") != "r1" {
		t.Fatalf("edit then re-read: ids=%v, want r1", ids)
	}
	// (c) an edit diff is superseded by a later whole-file write, and by three
	// later edits (the latest diff stays live); an errored edit counts for nothing.
	edits := []compact.Entry{
		use("1", "edit", `{"path":"c.go","old_string":"a","new_string":"b"}`), res("1", "d1", false),
		use("2", "edit", `{"path":"c.go","old_string":"b","new_string":"c"}`), res("2", "d2", false),
		use("3", "edit", `{"path":"c.go","old_string":"c","new_string":"d"}`), res("3", "d3", false),
		use("4", "edit", `{"path":"c.go","old_string":"d","new_string":"e"}`), res("4", "d4", false),
	}
	if ids, _ := staleResults(edits); strings.Join(ids, ",") != "r1" {
		t.Fatalf("four edits: ids=%v, want only r1 (latest three stay live)", ids)
	}
	three := edits[:6]
	writeAfter := []compact.Entry{
		use("1", "edit", `{"path":"e.go","old_string":"a","new_string":"b"}`), res("1", "d1", false),
		use("2", "write", `{"path":"e.go","content":"whole"}`), res("2", "d2", false),
	}
	if ids, _ := staleResults(writeAfter); strings.Join(ids, ",") != "r1" {
		t.Fatalf("edit then write: ids=%v, want r1", ids)
	}
	failedEdit := []compact.Entry{
		use("1", "edit", `{"path":"f.go","old_string":"a","new_string":"b"}`), res("1", "d1", false),
		use("2", "edit", `{"path":"f.go","old_string":"x","new_string":"y"}`), res("2", "boom", true),
	}
	if ids, _ := staleResults(failedEdit); len(ids) != 0 {
		t.Fatalf("a failed edit must not supersede: ids=%v", ids)
	}
	// three edits total (two later) keep the first diff live
	if ids, _ := staleResults(three); len(ids) != 0 {
		t.Fatalf("three edits in total: the first diff has only two later edits and stays live: ids=%v", ids)
	}
}

// TestStaleResultsReadRanges pins H-2: coverage is judged from the returned
// range in read's footer (not the requested offset/limit), an edit does not
// wipe disjoint windows, a missing footer assumes nothing, and string-encoded
// read arguments do not disable path matching.
func TestStaleResultsReadRanges(t *testing.T) {
	use := func(id, name, in string) compact.Entry {
		return compact.Entry{ID: "u" + id, Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(in)}}
	}
	res := func(id, content string, isErr bool) compact.Entry {
		return compact.Entry{ID: "r" + id, Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: id, Content: content, IsError: isErr}}
	}
	big := strings.Repeat("x", 4000)
	t.Run("disjoint window after edit stays live", func(t *testing.T) {
		live := []compact.Entry{
			use("1", "read", `{"path":"a.go","offset":1,"limit":400}`), res("1", big+"\n[lines 1-400 of 2000]", false),
			use("2", "edit", `{"path":"a.go","old_string":"x","new_string":"y"}`), res("2", "diff", false),
			use("3", "read", `{"path":"a.go","offset":1190,"limit":30}`), res("3", big+"\n[lines 1190-1219 of 2000]", false),
		}
		if ids, _ := staleResults(live); len(ids) != 0 {
			t.Fatalf("read(1-400) must stay live after edit + read(1190-1219): ids=%v", ids)
		}
	})
	t.Run("byte-capped wide read does not cover", func(t *testing.T) {
		live := []compact.Entry{
			use("1", "read", `{"path":"a.go","offset":200,"limit":100}`), res("1", big+"\n[lines 200-299 of 500]", false),
			use("2", "read", `{"path":"a.go","offset":1,"limit":400}`), res("2", big+"\n[lines 1-60 of 500 — use offset=61 to continue, or search for what you need]", false),
		}
		if ids, _ := staleResults(live); len(ids) != 0 {
			t.Fatalf("requested 1-400 that returned 1-60 must not elide read(200-299): ids=%v", ids)
		}
	})
	t.Run("missing footer assumes no coverage", func(t *testing.T) {
		live := []compact.Entry{
			use("1", "read", `{"path":"a.go","offset":1,"limit":10}`), res("1", big, false),
			use("2", "read", `{"path":"a.go","offset":1,"limit":400}`), res("2", big+"\n[lines 1-400 of 1000]", false),
		}
		if ids, _ := staleResults(live); len(ids) != 0 {
			t.Fatalf("a read with no parseable footer must not be assumed covered: ids=%v", ids)
		}
	})
	t.Run("coerced offset still matches path", func(t *testing.T) {
		live := []compact.Entry{
			use("1", "read", `{"path":"a.go","offset":"10","limit":"5"}`), res("1", big+"\n[lines 10-14 of 100]", false),
			use("2", "write", `{"path":"a.go","content":"x"}`), res("2", "ok", false),
		}
		if ids, _ := staleResults(live); strings.Join(ids, ",") != "r1" {
			t.Fatalf("string-encoded offset/limit must keep path elision: ids=%v, want r1", ids)
		}
	})
	t.Run("edit growth does not let a capped re-read elide an earlier full read", func(t *testing.T) {
		live := []compact.Entry{
			use("1", "read", `{"path":"a.go"}`), res("1", big+"\n[lines 1-120 of 120]", false),
			use("2", "edit", `{"path":"a.go","old_string":"x","new_string":"y"}`), res("2", "diff", false),
			use("3", "read", `{"path":"a.go","offset":1,"limit":120}`), res("3", big+"\n[lines 1-120 of 150]", false),
		}
		if ids, _ := staleResults(live); len(ids) != 0 {
			t.Fatalf("capped re-read of a grown file must not elide the earlier full read: ids=%v", ids)
		}
	})
	t.Run("edit growth keeps a shifted mid-file window live unless it spans the shift", func(t *testing.T) {
		live := []compact.Entry{
			use("1", "read", `{"path":"a.go","offset":50,"limit":51}`), res("1", big+"\n[lines 50-100 of 200]", false),
			use("2", "edit", `{"path":"a.go","old_string":"x","new_string":"y"}`), res("2", "diff", false),
			use("3", "read", `{"path":"a.go","offset":50,"limit":52}`), res("3", big+"\n[lines 50-100 of 260]", false),
		}
		if ids, _ := staleResults(live); len(ids) != 0 {
			t.Fatalf("shifted mid-file window must stay live: ids=%v", ids)
		}
		wide := append(append([]compact.Entry{}, live[:4]...),
			use("3", "read", `{"path":"a.go","offset":50,"limit":111}`), res("3", big+"\n[lines 50-160 of 260]", false))
		if ids, _ := staleResults(wide); strings.Join(ids, ",") != "r1" {
			t.Fatalf("a re-read spanning the worst-case shift must supersede: ids=%v, want r1", ids)
		}
	})
}

// TestElisionStubsRepeatedReadsInRequests: once the stale volume crosses
// the threshold, the next request carries the stub for the superseded result
// and the newest result in full; an elision entry records it.
func TestElisionStubsRepeatedReadsInRequests(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"read", `{"path":"big.txt","limit":2000}`}),
		toolTurn([2]string{"read", `{"path":"big.txt","limit":2000}`}),
		textTurn("done"),
	)
	a, work, _ := startTest(t, s, 40)
	a.opts.Config.Context.Profile = "full" // the 400-line read must fit the 50K cap
	a.syncToolCaps()
	writeFile(t, work, "big.txt", strings.Repeat(strings.Repeat("y", 99)+"\n", 400)) // ≈ 10k tokens per read
	if _, err := a.Run(context.Background(), "read twice"); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s.bodies[2]["messages"])
	body := string(b)
	if strings.Count(body, "superseded: this call ran again") != 1 || strings.Count(body, strings.Repeat("y", 99)) != 400 {
		t.Fatalf("third request: stubs=%d", strings.Count(body, "superseded"))
	}
	n := 0
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("elision entries: %d", n)
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestOverflowIsPerSession: each session spills into its own directory and
// its jail can read only that one — another session's (or project's) saved
// tool output in the shared overflow area, which may hold secrets, stays out
// of reach.
func TestOverflowIsPerSession(t *testing.T) {
	a, _, _ := startTest(t, newScript(t), 40)
	own := filepath.Join(a.opts.Env.SpillDir, "shell-1.txt")
	os.MkdirAll(a.opts.Env.SpillDir, 0o700)
	writeFile(t, a.opts.Env.SpillDir, "shell-1.txt", "mine\n")
	if _, err := a.opts.Env.Paths.Resolve(own, false); err != nil {
		t.Fatalf("own spill file must be readable: %v", err)
	}
	area := filepath.Join(config.DataDir(), "overflow")
	for _, other := range []string{filepath.Join(area, "deadbeef-shell-1.txt"), filepath.Join(area, "0123456789abcdef", "shell-1.txt")} {
		os.MkdirAll(filepath.Dir(other), 0o700)
		os.WriteFile(other, []byte("TOKEN=secret\n"), 0o600)
		if _, err := a.opts.Env.Paths.Resolve(other, false); err == nil {
			t.Fatalf("another session's spill file %s must be outside the jail", other)
		}
	}
	// The path a real tools.Spill note names resolves in the same jail.
	note, err := tools.Spill(a.opts.Env, "shell", "full text\n")
	if err != nil {
		t.Fatal(err)
	}
	i, j := strings.Index(note, "saved to "), strings.LastIndex(note, " — read it")
	if i < 0 || j < i {
		t.Fatalf("spill note shape: %q", note)
	}
	p := note[i+len("saved to ") : j]
	if !strings.HasPrefix(p, a.opts.Env.SpillDir) {
		t.Fatalf("spill path %s not under %s", p, a.opts.Env.SpillDir)
	}
	if _, err := a.opts.Env.Paths.Resolve(p, false); err != nil {
		t.Fatalf("spilled file must resolve in the jail: %v", err)
	}
}

// TestShouldElide (B1.2): the elision decision — forced elisions need some
// savings, a history-bound route never elides in place even when forced, and
// every other route needs the threshold.
func TestShouldElide(t *testing.T) {
	for _, tc := range []struct {
		saved  int
		force  bool
		bound  bool
		expect bool
	}{
		{9000, false, false, true},
		{100, false, false, false},
		{9000, false, true, false}, // history-bound: never rewrite in place
		{1, true, true, false},     // a force flag never overrides prefix binding
		{0, true, false, false},    // nothing stale: no entry
		{6000, false, false, true}, // the threshold itself counts
	} {
		if got := shouldElide(tc.saved, 6000, tc.force, tc.bound); got != tc.expect {
			t.Errorf("shouldElide(%d, 6000, %v, %v) = %v, want %v", tc.saved, tc.force, tc.bound, got, tc.expect)
		}
	}
}

// TestHistoryBoundFollowsActiveModel (B1.2): the guard reads the model at
// elide time, so a /model switch takes effect on the next run.
func TestHistoryBoundFollowsActiveModel(t *testing.T) {
	big := strings.Repeat("x", 40000) // ~10k tokens: over the 8000 threshold
	stage := func(t *testing.T, thinking string) bool {
		a, _, _ := startTest(t, newScript(t), 40)
		a.model.ThinkingMode = thinking
		call := func(id string) session.Entry {
			return session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
				Call: llm.ToolCall{ID: id, Name: "read", Input: json.RawMessage(`{"path":"a.go"}`)}}}
		}
		for _, id := range []string{"c1", "c2"} { // the same call twice: the first result is stale
			if _, err := a.append(call(id)); err != nil {
				t.Fatal(err)
			}
			if _, err := a.append(session.Entry{Type: session.TypeToolResult,
				ToolResult: &llm.ToolResult{CallID: id, Content: big}}); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.elide(false); err != nil {
			t.Fatal(err)
		}
		for _, e := range a.entries {
			if e.Type == session.TypeElision {
				return true
			}
		}
		return false
	}
	if stage(t, "adaptive") {
		t.Fatal("a history-bound model must not elide unforced")
	}
	if !stage(t, "openai") {
		t.Fatal("a non-bound model elides past the threshold")
	}
}

func TestAgedPruneSpillsAndStubs(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", minWindowModel)
	appendMsg := func(text string) {
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(text)}); err != nil {
			t.Fatal(err)
		}
	}
	appendMsg("first turn")
	appendPairs := func() {
		for i := 0; i < 3; i++ {
			id := fmt.Sprintf("c%d", len(a.entries))
			if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
				MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"build %s"}`, id))},
			}}); err != nil {
				t.Fatal(err)
			}
			if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
				CallID: id, Content: strings.Repeat(string(rune('a'+i)), 50_000),
			}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	appendPairs()
	appendMsg("second turn")
	appendPairs()
	appendMsg("third turn")
	before := a.ContextTokens()
	if err := a.elide(true); err != nil {
		t.Fatal(err)
	}
	if after := a.ContextTokens(); after >= before {
		t.Fatalf("aged prune must reduce the estimate: %d -> %d", before, after)
	}
	stubs := session.ElidedStubs(a.entries)
	if len(stubs) == 0 {
		t.Fatal("aged prune must persist spill-pointer stubs")
	}
	for id, stub := range stubs {
		if !strings.Contains(stub, "pruned ") || !strings.Contains(stub, "saved to") {
			t.Fatalf("stub %s: %q", id, stub)
		}
	}
}

// H-20: already-pruned results must not be re-spilled or have their spill
// pointers overwritten on subsequent forced elisions; stale and aged sets must
// not overlap; unforced elide on HistoryBound models must not spill orphan
// files to disk; and agedResults must track latest[path] across the protected
// suffix with sequential call pairing.
func TestElideDoesNotRePruneAlreadyPrunedStubs(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", minWindowModel)
	appendMsg := func(text string) {
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(text)}); err != nil {
			t.Fatal(err)
		}
	}
	appendMsg("turn 1")
	for i := 0; i < 4; i++ {
		id := fmt.Sprintf("c%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"cmd %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat(fmt.Sprintf("payload-%d-", i), 5_000),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	appendMsg("turn 2")
	for i := 4; i < 7; i++ {
		id := fmt.Sprintf("c%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"cmd %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat("y", 50_000),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	appendMsg("turn 3")

	if err := a.elide(true); err != nil {
		t.Fatal(err)
	}
	stubs1 := session.ElidedStubs(a.entries)
	if len(stubs1) == 0 {
		t.Fatal("first forced elide must prune aged results")
	}
	elisions1 := 0
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			elisions1++
		}
	}
	if err := a.elide(true); err != nil {
		t.Fatal(err)
	}
	elisions2 := 0
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			elisions2++
		}
	}
	if elisions2 != elisions1 {
		t.Fatalf("second forced elide re-pruned already-pruned entries: %d -> %d", elisions1, elisions2)
	}
	stubs2 := session.ElidedStubs(a.entries)
	for id, want := range stubs1 {
		if got := stubs2[id]; got != want {
			t.Fatalf("spill pointer for %s corrupted: %q -> %q", id, want, got)
		}
	}
}

func TestElideDeduplicatesStaleAndAged(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", minWindowModel)
	appendMsg := func(text string) {
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(text)}); err != nil {
			t.Fatal(err)
		}
	}
	appendMsg("turn 1")
	// Old identical shell call that will be superseded by turn 2's call.
	a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: llm.ToolCall{ID: "c1", Name: "shell", Input: json.RawMessage(`{"command":"go test"}`)},
	}})
	r1, _ := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c1", Content: strings.Repeat("a", 50_000),
	}})
	appendMsg("turn 2")
	// Large filler so r1 sits beyond the 20K protected suffix.
	a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: llm.ToolCall{ID: "c2", Name: "shell", Input: json.RawMessage(`{"command":"go test"}`)},
	}})
	a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c2", Content: strings.Repeat("b", 90_000),
	}})
	appendMsg("turn 3")

	if err := a.elide(true); err != nil {
		t.Fatal(err)
	}
	var el *session.Elision
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			el = e.Elision
		}
	}
	if el == nil {
		t.Fatal("expected an elision entry")
	}
	count := 0
	for _, id := range el.IDs {
		if id == r1.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("stale result %s appeared %d times in elision IDs (want 1): %v", r1.ID, count, el.IDs)
	}
	if _, spilled := el.Stubs[r1.ID]; spilled {
		t.Fatalf("superseded result %s must get plain stale stub, not be spilled as aged", r1.ID)
	}
	if ents, err := os.ReadDir(a.opts.Env.SpillDir); err == nil && len(ents) != 0 {
		t.Fatalf("superseded result must not create spill files: %d", len(ents))
	}
}

func TestElideUnforcedOnHistoryBoundDoesNotSpillToDisk(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", minWindowModel)
	a.model.ThinkingMode = "adaptive" // HistoryBound() == true
	appendMsg := func(text string) {
		a.append(session.Entry{Type: session.TypeMessage, Message: userText(text)})
	}
	appendMsg("turn 1")
	for i := 0; i < 4; i++ {
		id := fmt.Sprintf("u%d", i)
		a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"step %d"}`, i))},
		}})
		a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat("x", 60_000),
		}})
	}
	appendMsg("turn 2")
	a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
		MessageID: "m", Call: llm.ToolCall{ID: "u99", Name: "shell", Input: json.RawMessage(`{"command":"recent"}`)},
	}})
	a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "u99", Content: strings.Repeat("y", 90_000),
	}})
	appendMsg("turn 3")

	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatal("HistoryBound model must not elide unforced")
		}
	}
	if ents, err := os.ReadDir(a.opts.Env.SpillDir); err == nil && len(ents) != 0 {
		t.Fatalf("unforced elide on HistoryBound model leaked %d orphan spill file(s)", len(ents))
	}
}

func TestAgedResultsFiresInSingleUserPromptRun(t *testing.T) {
	var live []compact.Entry
	live = append(live, compact.Entry{ID: "u0", Kind: compact.KindUser, Msg: userText("one prompt")})
	big := strings.Repeat("x", 12_000) // ≈3000 tokens per result
	for i := 0; i < 10; i++ {
		cid := fmt.Sprintf("c%d", i)
		live = append(live,
			compact.Entry{ID: "use" + cid, Kind: compact.KindToolUse,
				Call: &llm.ToolCall{ID: cid, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"go test ./... #%d"}`, i))}},
			compact.Entry{ID: "res" + cid, Kind: compact.KindToolResult,
				Result: &llm.ToolResult{CallID: cid, Content: big}},
		)
	}
	cands, saved := agedResults(live, compact.ResolvePolicy("full", 200_000, 0.1, 4096, 0, 150_000))
	if len(cands) == 0 || saved < 9000 {
		t.Fatalf("single-prompt aged results = %d cands, %d saved; want the oldest batches eligible", len(cands), saved)
	}
	var oldest bool
	for _, c := range cands {
		if c.id == "resc0" {
			oldest = true
			if c.name != "shell" || !strings.Contains(string(c.input), "go test") {
				t.Fatalf("aged cand lost call metadata: %+v", c)
			}
		}
	}
	if !oldest {
		t.Fatalf("oldest batch resc0 missing from %v", cands)
	}
}

func TestFormatPrunedStubIncludesCommandAndExit(t *testing.T) {
	note := "[output saved to /tmp/p.txt — read it]"
	shell := formatPrunedStub("shell", json.RawMessage(`{"command":"go test ./..."}`),
		"ok\nFAIL TestLimit\n[exit 1]\n", note)
	for _, want := range []string{"[pruned shell:", "`go test ./...`", "[exit 1]", "2 lines", "last: FAIL TestLimit", note} {
		if !strings.Contains(shell, want) {
			t.Fatalf("shell stub %q missing %q", shell, want)
		}
	}
	timeout := formatPrunedStub("shell", json.RawMessage(`{"command":"sleep 99"}`),
		"started\n[timed out after 30s — process group killed]\n", note)
	for _, want := range []string{"sleep 99", "[timed out after 30s", "started"} {
		if !strings.Contains(timeout, want) {
			t.Fatalf("timeout stub %q missing %q", timeout, want)
		}
	}
	search := formatPrunedStub("search", json.RawMessage(`{"pattern":"TODO","path":"src"}`), "a\nb\nc\n", note)
	for _, want := range []string{"[pruned search:", "'TODO' in src", "3 lines", note} {
		if !strings.Contains(search, want) {
			t.Fatalf("search stub %q missing %q", search, want)
		}
	}
	read := formatPrunedStub("read", json.RawMessage(`{"path":"internal/a.go"}`), "l1\nl2", note)
	if !strings.Contains(read, "[pruned read: internal/a.go (2 lines)") || !strings.Contains(read, note) {
		t.Fatalf("read stub %q", read)
	}
	web := formatPrunedStub("web", json.RawMessage(`{"url":"https://example.com"}`), "x\n", note)
	if !strings.Contains(web, "[pruned web: https://example.com (1 lines)") || !strings.Contains(web, note) {
		t.Fatalf("web stub %q", web)
	}
}

// H-4: trailing harness notices ([meter: …], [subdir instructions: …],
// [hint: …]) must not hide the shell's own [exit N] / timeout line.
func TestFormatPrunedStubStripsHarnessNotices(t *testing.T) {
	note := "[output saved to /tmp/p.txt — read it]"
	in := json.RawMessage(`{"command":"go test ./..."}`)
	ok := "ok  pkg\nPASS\n[exit 0]\n[subdir instructions: sub/AGENTS.md]\nSUB RULE\n[meter: batch 1/40 · ctx 1.0K/64.0K 2% · 0.1 min]"
	stub := formatPrunedStub("shell", in, ok, note)
	if !strings.Contains(stub, "-> [exit 0], 2 lines |") {
		t.Fatalf("succeeded shell stub = %q", stub)
	}
	if strings.Contains(stub, "last:") || strings.Contains(stub, "SUB RULE") || strings.Contains(stub, "meter") {
		t.Fatalf("stub leaked a notice: %q", stub)
	}
	fail := "bad\nFAIL\n[exit 1]\n[subdir instructions: sub/AGENTS.md]\nSUB RULE\n[meter: batch 1/40]"
	stub = formatPrunedStub("shell", in, fail, note)
	if !strings.Contains(stub, "-> [exit 1], 2 lines, last: FAIL |") {
		t.Fatalf("failing shell stub = %q", stub)
	}
	timeout := "slow\n[timed out after 30s — process group killed]\n[meter: batch 2/40]"
	stub = formatPrunedStub("shell", in, timeout, note)
	if !strings.Contains(stub, "[timed out after 30s — process group killed], 1 lines") {
		t.Fatalf("timeout stub = %q", stub)
	}
	hinted := "ok\n[exit 0]\n[hint: record what this just proved]"
	stub = formatPrunedStub("shell", in, hinted, note)
	if !strings.Contains(stub, "-> [exit 0], 1 lines |") {
		t.Fatalf("hinted shell stub = %q", stub)
	}
}

// M-1: a command's stdout line matching [subdir instructions: …] above
// [exit N] is output, not a trailing notice — the exit line must survive.
func TestFormatPrunedStubKeepsExitAboveSubdirLikeStdout(t *testing.T) {
	note := "[output saved to /tmp/p.txt — read it]"
	in := json.RawMessage(`{"command":"cat AGENTS.md"}`)
	content := "before\n[subdir instructions: sub/AGENTS.md]\nrule body\n[exit 0]\n[meter: batch 1/10]"
	stub := formatPrunedStub("shell", in, content, note)
	if !strings.Contains(stub, "-> [exit 0], 3 lines |") {
		t.Fatalf("shell stub lost its exit line to stdout: %q", stub)
	}
	if strings.Contains(stub, "last:") || strings.Contains(stub, "meter") {
		t.Fatalf("stub reported a failure or leaked a notice: %q", stub)
	}
	// A real trailing notice after the status line still strips, and search /
	// read stubs count lines without the notice (L-3).
	hinted := "a\nb\n[exit 0]\n[subdir instructions: sub/AGENTS.md]\nSUB RULE\n[meter: batch 1/10]"
	stub = formatPrunedStub("shell", in, hinted, note)
	if !strings.Contains(stub, "-> [exit 0], 2 lines |") || strings.Contains(stub, "SUB RULE") {
		t.Fatalf("trailing notice not stripped: %q", stub)
	}
	search := formatPrunedStub("search", json.RawMessage(`{"pattern":"TODO"}`),
		"a\nb\n[meter: batch 1/10]\n[subdir instructions: sub/AGENTS.md]\nRULE\n", note)
	if !strings.Contains(search, "2 lines") {
		t.Fatalf("search stub counted trailing notices: %q", search)
	}
}

// L-1: search pattern and default target are capped like the shell command.
func TestFormatPrunedStubCapsSearchAndTarget(t *testing.T) {
	long := strings.Repeat("p", 200)
	note := "[spill]"
	search := formatPrunedStub("search", json.RawMessage(`{"pattern":"`+long+`","path":"`+long+`"}`), "a\n", note)
	if strings.Contains(search, long) || len(search) > 300 {
		t.Fatalf("uncapped search stub (%d bytes): %q", len(search), search)
	}
	web := formatPrunedStub("web", json.RawMessage(`{"url":"https://example.com/?q=`+long+`"}`), "a\n", note)
	if strings.Contains(web, long) || len(web) > 300 {
		t.Fatalf("uncapped web stub (%d bytes): %q", len(web), web)
	}
}

// L-1: a resumed session seeds lastTurnAt from its last assistant turn.
func TestLastPriorTurnAt(t *testing.T) {
	t0 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	prior := []session.Entry{
		{Type: session.TypeSession, Time: t0},
		{Type: session.TypeMessage, Time: t0.Add(time.Minute), Message: &llm.Message{Role: llm.RoleAssistant}},
		{Type: session.TypeToolResult, Time: t0.Add(2 * time.Minute), ToolResult: &llm.ToolResult{}},
		{Type: session.TypeMessage, Time: t0.Add(3 * time.Minute), Message: &llm.Message{Role: llm.RoleAssistant}},
		{Type: session.TypeMessage, Time: t0.Add(4 * time.Minute), Message: &llm.Message{Role: llm.RoleUser}},
	}
	if got := lastPriorTurnAt(prior); !got.Equal(t0.Add(3 * time.Minute)) {
		t.Fatalf("lastPriorTurnAt = %v, want %v", got, t0.Add(3*time.Minute))
	}
	if got := lastPriorTurnAt(nil); !got.IsZero() {
		t.Fatalf("lastPriorTurnAt(nil) = %v", got)
	}
}

func TestColdCachePrunesAtLowerGate(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", minWindowModel)
	// Pin the full profile: this test asserts the legacy gates (25K/25% warm,
	// 16K cold) that the auto profile no longer applies to a 16K window.
	a.opts.Config.Context.Profile = "full"
	a.syncToolCaps()
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText("go")}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 14; i++ {
		id := fmt.Sprintf("c%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"cmd %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat(string(rune('a'+i%26)), 12_000),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	live, _ := a.liveEntries()
	pol := a.Policy()
	_, agedSaved := agedResults(live, pol)
	if agedSaved < pol.AgedGateCold || agedSaved >= pol.AgedGateWarmAt(a.ContextTokens()) {
		t.Fatalf("agedSaved = %d, want between the cold gate %d and the warm gate %d", agedSaved, pol.AgedGateCold, pol.AgedGateWarmAt(a.ContextTokens()))
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-1 * time.Minute)
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	hasElision := func() bool {
		for _, e := range a.entries {
			if e.Type == session.TypeElision {
				return true
			}
		}
		return false
	}
	if hasElision() {
		t.Fatal("a warm cache must keep the normal warm gate")
	}
	now = now.Add(5 * time.Minute)
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if !hasElision() {
		t.Fatal("a cold cache (6 min since the last turn) must prune at the policy's cold gate")
	}
}

func TestAgedResultsTracksLatestPathAcrossSuffixAndReusedCallIDs(t *testing.T) {
	use := func(entryID, callID, name, in string) compact.Entry {
		return compact.Entry{ID: entryID, Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: callID, Name: name, Input: json.RawMessage(in)}}
	}
	res := func(entryID, callID, content string) compact.Entry {
		return compact.Entry{ID: entryID, Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: callID, Content: content}}
	}
	usr := func(id string) compact.Entry {
		return compact.Entry{ID: id, Kind: compact.KindUser, Msg: userText(id)}
	}
	live := []compact.Entry{
		usr("t1"),
		use("u1", "call_0", "read", `{"path":"a.go","offset":1}`),
		res("r1", "call_0", strings.Repeat("a", 50_000)),
		use("u2", "call_1", "read", `{"path":"b.go"}`),
		res("r2", "call_1", strings.Repeat("b", 50_000)),
		usr("t2"),
		// Reuses call_0 for a newer read of a.go inside the protected suffix,
		// plus a large shell output so r1/r2 sit past the 20K protect window.
		use("u3", "call_0", "read", `{"path":"a.go","offset":100}`),
		res("r3", "call_0", strings.Repeat("c", 4_000)),
		use("u4", "call_2", "shell", `{"command":"go test"}`),
		res("r4", "call_2", strings.Repeat("d", 90_000)),
		usr("t3"),
	}
	cands, _ := agedResults(live, compact.ResolvePolicy("full", 200_000, 0.1, 4096, 0, 150_000))
	got := map[string]bool{}
	for _, c := range cands {
		got[c.id] = true
	}
	if !got["r1"] {
		t.Fatalf("older read of a.go (r1) must be prunable once a newer read of a.go (r3) sits in the suffix; got=%v", got)
	}
	if got["r2"] {
		t.Fatalf("latest read of b.go (r2) must stay protected; got=%v", got)
	}
	// Already-pruned stub (marked Elided out-of-band) must be skipped by
	// staleResults, while genuine non-elided output starting with "[pruned:"
	// remains eligible for elision.
	elidedRes := res("r1", "c1", "[pruned: saved to /tmp/p.txt — read it]")
	elidedRes.Elided = true
	prunedLive := []compact.Entry{
		use("u1", "c1", "read", `{"path":"a.go"}`),
		elidedRes,
		use("u2", "c2", "read", `{"path":"a.go"}`),
		res("r2", "c2", strings.Repeat("z", 4000)),
	}
	if ids, _ := staleResults(prunedLive); len(ids) != 0 {
		t.Fatalf("staleResults must skip already-pruned stubs, got %v", ids)
	}
	literalPrunedLive := []compact.Entry{
		use("u1", "c1", "read", `{"path":"a.go"}`),
		res("r1", "c1", "[pruned: literal log line from file]"),
		use("u2", "c2", "read", `{"path":"a.go"}`),
		res("r2", "c2", strings.Repeat("z", 4000)),
	}
	if ids, _ := staleResults(literalPrunedLive); len(ids) != 1 || ids[0] != "r1" {
		t.Fatalf("staleResults must still elide genuine tool output starting with [pruned:, got %v", ids)
	}
}

// Compact profile on a 32K window: the window-scaled caps and the low aged
// gate let pruning fire well below the 24K compaction trigger.
func TestCompactProfilePrunesBeforeTrigger(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, `"model":"fake/m2"`, `"m2":{"contextWindow":32768,"maxOutputTokens":4096}`)
	a.opts.Env.Commands = allowAll{}
	pol := a.Policy()
	if pol.Name != "compact" {
		t.Fatalf("auto profile for a 32K window = %q, want compact", pol.Name)
	}
	if a.opts.Env.MaxResultBytes != pol.MaxToolResultBytes || a.opts.Env.ReadDefaultLines != pol.ReadDefaultLines {
		t.Fatalf("tool caps not synced from policy: env bytes=%d lines=%d, policy bytes=%d lines=%d",
			a.opts.Env.MaxResultBytes, a.opts.Env.ReadDefaultLines, pol.MaxToolResultBytes, pol.ReadDefaultLines)
	}
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("c%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"build %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat("x", 12_000) + "\n[exit 0]",
		}}); err != nil {
			t.Fatal(err)
		}
	}
	est := a.ContextTokens()
	if trig := a.Budget().Trigger(); est >= trig {
		t.Fatalf("setup: estimate %d must stay below the %d trigger", est, trig)
	}
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	var elided bool
	for _, e := range a.entries {
		if e.Type == session.TypeElision && len(e.Elision.IDs) > 0 {
			elided = true
		}
	}
	if !elided {
		t.Fatalf("compact profile must prune aged results before the compaction trigger (est %d < trigger %d)", est, a.Budget().Trigger())
	}
}

// The bounded latest[path] LRU pins modified paths first, then the most
// recently read paths, and evicts older read-only paths so they can prune.
func TestAgedResultsBoundedLatestPathLRU(t *testing.T) {
	live := []compact.Entry{{ID: "t0", Kind: compact.KindUser, Msg: userText("go")}}
	add := func(id, name, in, content string) {
		live = append(live,
			compact.Entry{ID: "u" + id, Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(in)}},
			compact.Entry{ID: "r" + id, Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: id, Content: content}},
		)
	}
	big := strings.Repeat("x", 20_000)
	add("a", "read", `{"path":"a.go"}`, big)
	add("b", "read", `{"path":"b.go"}`, big)
	add("c", "read", `{"path":"c.go"}`, big)
	add("d", "read", `{"path":"d.go"}`, big)
	add("e", "write", `{"path":"e.go","content":"x"}`, "ok")
	pol := compact.ResolvePolicy("compact", 32_000, 0, 8192, 0, 24_000) // LatestPathLRU 3
	cands, _ := agedResults(live, pol)
	got := map[string]bool{}
	for _, c := range cands {
		got[c.id] = true
	}
	if !got["ra"] || !got["rb"] {
		t.Fatalf("evicted read-only paths must be prunable: got %v", got)
	}
	for _, pinned := range []string{"rc", "rd", "re"} {
		if got[pinned] {
			t.Fatalf("pinned path result %s must stay: got %v", pinned, got)
		}
	}
	// The modified path e.go stays pinned even though its result is older than
	// the reads: modified paths get the LRU slots first.
	live2 := append(append([]compact.Entry{}, live...), compact.Entry{ID: "t1", Kind: compact.KindUser, Msg: userText("more")})
	add("f", "read", `{"path":"f.go"}`, big)
	add("g", "read", `{"path":"g.go"}`, big)
	cands2, _ := agedResults(live2, pol)
	for _, c := range cands2 {
		if c.id == "re" {
			t.Fatalf("modified path e.go must stay pinned: %v", cands2)
		}
	}
}

// M-2: a resumed session's first request is cold even when its stored last
// turn sits inside the 5-minute cold-cache TTL, so the warm cooldown must not
// suppress the cold-cache sweep.
func TestResumedColdElisionSkipsWarmCooldown(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", "")
	if a.Policy().WarmCooldownBatches == 0 {
		t.Fatalf("setup: policy %q has no warm cooldown", a.Policy().Name)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-time.Minute)
	appendUser(t, a, "go")
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("c%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"cmd %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat("x", 12_000),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	hasElision := func() bool {
		for _, e := range a.entries {
			if e.Type == session.TypeElision && e.Elision != nil && len(e.Elision.IDs) > 0 {
				return true
			}
		}
		return false
	}
	a.batchesSinceWarmElide = 0
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if hasElision() {
		t.Fatal("setup: a warm cache without cooldown batches elapsed must suppress the sweep")
	}
	a.resumed, a.turnsThisProcess = true, 0
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if !hasElision() {
		t.Fatal("a resumed session's first request is cold: aged pruning must fire at the cold gate despite the warm cooldown")
	}
}

// L-2: the unforced sweep gate counts stale and aged savings together: aged
// candidates below the gate alone can still fire when combined with stale
// savings that are themselves below ElideMinTokens.
func TestWarmGateCountsStaleAndAgedSavings(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t),
		`"model":"fake/m2"`,
		`"m2":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":1,"output":3,"cacheRead":0.1,"cacheWrite":0}}`)
	if a.Policy().Name != "balanced" {
		t.Fatalf("setup: policy %q, want balanced", a.Policy().Name)
	}
	appendUser(t, a, "go")
	r1 := appendToolResult(t, a, "old", strings.Repeat("a", 8800)+"\n[exit 0]", "")
	appendToolResult(t, a, "repeat", strings.Repeat("b", 21_000)+"\n[exit 0]", "")
	appendToolResult(t, a, "repeat", strings.Repeat("c", 21_000)+"\n[exit 0]", "")
	appendToolResult(t, a, "filler", strings.Repeat("d", 40_000)+"\n[exit 0]", "")
	live, _ := a.liveEntries()
	pol := a.Policy()
	ids, saved := staleResults(live)
	if len(ids) == 0 {
		t.Fatal("setup: no stale results")
	}
	stale := map[string]bool{}
	for _, id := range ids {
		stale[id] = true
	}
	raw, _ := agedResults(live, pol)
	agedSaved := 0
	for _, c := range raw {
		if !stale[c.id] {
			agedSaved += max(0, c.tokens-80)
		}
	}
	if saved >= pol.ElideMinTokens {
		t.Fatalf("setup: stale saved %d must be below ElideMinTokens %d", saved, pol.ElideMinTokens)
	}
	if agedSaved >= pol.AgedGateCold || saved+agedSaved < pol.AgedGateCold {
		t.Fatalf("setup: saved %d + aged %d vs cold gate %d", saved, agedSaved, pol.AgedGateCold)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-10 * time.Minute) // cold cache: AgedGateCold applies
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if _, ok := session.ElidedStubs(a.entries)[r1.ID]; !ok {
		t.Fatalf("combined savings %d (stale %d + aged %d) must cross the cold gate %d and prune the aged result",
			saved+agedSaved, saved, agedSaved, pol.AgedGateCold)
	}
}

// L-5: a failed write/edit result must not mark its path as modified for the
// latest[path] LRU — the path is still a plain read and can be evicted.
func TestAgedResultsFailedWriteDoesNotModifyPath(t *testing.T) {
	live := []compact.Entry{{ID: "t0", Kind: compact.KindUser, Msg: userText("go")}}
	add := func(id, name, in, content string, isErr bool) {
		live = append(live,
			compact.Entry{ID: "u" + id, Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(in)}},
			compact.Entry{ID: "r" + id, Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: id, Content: content, IsError: isErr}},
		)
	}
	big := strings.Repeat("x", 20_000)
	add("e", "read", `{"path":"e.go"}`, big, false)
	add("w", "write", `{"path":"e.go","content":"x"}`, "refused", true)
	add("a", "read", `{"path":"a.go"}`, big, false)
	add("b", "read", `{"path":"b.go"}`, big, false)
	add("c", "read", `{"path":"c.go"}`, big, false)
	pol := compact.ResolvePolicy("compact", 32_000, 0, 8192, 0, 24_000) // LatestPathLRU 3
	cands, _ := agedResults(live, pol)
	got := map[string]bool{}
	for _, c := range cands {
		got[c.id] = true
	}
	if !got["re"] {
		t.Fatalf("a failed write must not pin e.go as modified; the older read of e.go must stay prunable: got %v", got)
	}
}

// M-4: paths whose newest result is already elided must not consume
// LatestPathLRU slots, or folded turns starve live reads of their pin.
func TestAgedResultsElidedPathsDoNotConsumeLatestPathLRU(t *testing.T) {
	pol := compact.ResolvePolicy("compact", 32_000, 0, 8192, 0, 24_000)
	if pol.LatestPathLRU != 3 {
		t.Fatalf("setup: LatestPathLRU = %d, want 3", pol.LatestPathLRU)
	}
	big := strings.Repeat("x", 20_000)
	build := func(extraRead bool) []compact.Entry {
		var live []compact.Entry
		live = append(live, compact.Entry{ID: "t0", Kind: compact.KindUser, Msg: userText("go")})
		add := func(id, name, in, content string, elided bool) {
			live = append(live,
				compact.Entry{ID: "u" + id, Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(in)}},
				compact.Entry{ID: "r" + id, Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: id, Content: content}, Elided: elided},
			)
		}
		// Three edited files from an earlier folded turn: their newest results
		// are already elided.
		add("m1", "edit", `{"path":"a.go","old_string":"a","new_string":"b"}`, "diff a", true)
		add("m2", "edit", `{"path":"b.go","old_string":"a","new_string":"b"}`, "diff b", true)
		add("m3", "edit", `{"path":"c.go","old_string":"a","new_string":"b"}`, "diff c", true)
		add("d", "read", `{"path":"d.go"}`, big, false)
		add("e", "read", `{"path":"e.go"}`, big, false)
		add("f", "read", `{"path":"f.go"}`, big, false)
		if extraRead {
			add("g", "read", `{"path":"g.go"}`, big, false)
		}
		// Newer batches push the reads past the half-life and protected suffix.
		for i := 0; i < 4; i++ {
			id := fmt.Sprintf("s%d", i)
			add(id, "shell", fmt.Sprintf(`{"command":"echo %d"}`, i), "ok\n[exit 0]", false)
		}
		return live
	}
	cands, _ := agedResults(build(false), pol)
	if len(cands) != 0 {
		ids := make([]string, 0, len(cands))
		for _, c := range cands {
			ids = append(ids, c.id)
		}
		t.Fatalf("live reads of d/e/f must stay pinned; elided paths consumed the LRU slots: %v", ids)
	}
	// A fourth live read evicts the oldest read, proving the reads were
	// otherwise eligible candidates.
	cands, _ = agedResults(build(true), pol)
	if len(cands) != 1 || cands[0].id != "rd" {
		ids := make([]string, 0, len(cands))
		for _, c := range cands {
			ids = append(ids, c.id)
		}
		t.Fatalf("candidates = %v, want only the evicted oldest read rd", ids)
	}
}

// L-5: the last-resort prune never rewrites history on a HistoryBound route:
// prepareRequest fails cleanly with errContextCannotFit instead of emitting an
// invalid prefix-binding request.
func TestPruneProtectedRefusesHistoryBoundRoute(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", smallModel)
	a.opts.Env.Commands = allowAll{}
	a.model.ThinkingMode = "adaptive"
	if !a.model.HistoryBound() {
		t.Fatal("setup: adaptive thinking must be HistoryBound")
	}
	appendUser(t, a, "go")
	appendToolResult(t, a, "big", strings.Repeat("x", 120_000), "")
	if err := a.pruneProtected(); err != nil {
		t.Fatal(err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatalf("pruneProtected on HistoryBound wrote an elision: %+v", e.Elision)
		}
	}
	if err := a.prepareRequest(context.Background(), false); !errors.Is(err, errContextCannotFit) {
		t.Fatalf("prepareRequest = %v, want errContextCannotFit", err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeElision {
			t.Fatalf("prepareRequest on HistoryBound wrote an elision: %+v", e.Elision)
		}
	}
}
