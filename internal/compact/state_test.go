package compact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func stateUse(id, name, in string) Entry {
	return Entry{ID: "u" + id, Kind: KindToolUse, Call: &llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(in)}}
}

func stateRes(id, content string, isErr bool) Entry {
	return Entry{ID: "r" + id, Kind: KindToolResult, Result: &llm.ToolResult{CallID: id, Content: content, IsError: isErr}}
}

func TestBuildStateExtractsAndFormats(t *testing.T) {
	es := []Entry{
		{ID: "u0", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}},
		stateUse("1", "read", `{"path":"./a.go","offset":10,"limit":50}`), stateRes("1", "x\n[lines 10-59 of 100]", false),
		stateUse("2", "write", `{"path":"b.go","content":"x"}`), stateRes("2", "wrote b.go", false),
		stateUse("3", "shell", `{"command":"go test ./..."}`), stateRes("3", "ok\n[exit 0]", false),
		stateUse("4", "shell", `{"command":"make build"}`),
		stateRes("4", "boom\n"+strings.Repeat("e", 400)+"\n[output saved to /spill/err.txt — read it]", true),
	}
	st := BuildState(es, State{})
	if len(st.Reads) != 1 || st.Reads[0] != (ReadWindow{Path: "a.go", Offset: 10, Limit: 50}) {
		t.Fatalf("reads = %+v", st.Reads)
	}
	if len(st.ReadFiles) != 1 || st.ReadFiles[0] != "a.go" {
		t.Fatalf("read files = %v", st.ReadFiles)
	}
	if len(st.ModifiedFiles) != 1 || st.ModifiedFiles[0] != "b.go" {
		t.Fatalf("modified files = %v", st.ModifiedFiles)
	}
	if len(st.Commands) != 2 || !st.Commands[0].Verified || st.Commands[1].Verified || st.Commands[1].Exit != 1 {
		t.Fatalf("commands = %+v", st.Commands)
	}
	if len(st.Errors) != 1 || st.Errors[0].Tool != "shell" || !strings.HasPrefix(st.Errors[0].Text, "boom") ||
		len([]rune(st.Errors[0].Text)) > stateErrorTextMax+1 || st.Errors[0].Artifact != "/spill/err.txt" {
		t.Fatalf("errors = %+v", st.Errors)
	}
	if len(st.Artifacts) != 1 || st.Artifacts[0] != "/spill/err.txt" {
		t.Fatalf("artifacts = %v", st.Artifacts)
	}
	out := FormatState(st)
	for _, want := range []string{"<session-state>", "<read-files>\na.go\n</read-files>", "<modified-files>\nb.go\n</modified-files>",
		"reads: a.go@10+50", "`go test ./...` (exit 0, verified)", "errors: shell: boom", "artifacts: /spill/err.txt"} {
		if !strings.Contains(out, want) {
			t.Fatalf("FormatState missing %q:\n%s", want, out)
		}
	}
}

// A shell command's later success clears its earlier unresolved error.
func TestBuildStateClearsErrorOnCommandSuccess(t *testing.T) {
	es := []Entry{
		{ID: "u0", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}},
		stateUse("1", "shell", `{"command":"go test ./..."}`), stateRes("1", "FAIL\n[exit 1]", true),
		stateUse("2", "shell", `{"command":"go test ./..."}`), stateRes("2", "ok\n[exit 0]", false),
	}
	st := BuildState(es, State{})
	if len(st.Errors) != 0 {
		t.Fatalf("same command's success must clear its error: %+v", st.Errors)
	}
	if len(st.Commands) != 1 || !st.Commands[0].Verified || st.Commands[0].Exit != 0 {
		t.Fatalf("command state = %+v", st.Commands)
	}
}

// Caps: reads 20, commands 10, errors 5, artifacts 10; latest win in order.
func TestBuildStateCapsAndCarries(t *testing.T) {
	var es []Entry
	es = append(es, Entry{ID: "u0", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}})
	for i := 0; i < 25; i++ {
		id := string(rune('a' + i))
		es = append(es, stateUse(id, "read", `{"path":"f`+id+`.go"}`), stateRes(id, "x", false))
		es = append(es, stateUse("c"+id, "shell", `{"command":"run `+id+`"}`), stateRes("c"+id, "ok\n[exit 0]", false))
	}
	st := BuildState(es, State{})
	if len(st.Reads) != stateReadsCap || len(st.Commands) != stateCommandsCap {
		t.Fatalf("caps not applied: reads=%d commands=%d", len(st.Reads), len(st.Commands))
	}
	if st.Reads[len(st.Reads)-1].Path != "fy.go" || st.Omitted == 0 {
		t.Fatalf("latest reads must survive capped: %+v omitted=%d", st.Reads, st.Omitted)
	}
	// A carried state's facts survive a later span that never saw them.
	prev := State{ReadFiles: []string{"a.go"}, ModifiedFiles: []string{"x.go"},
		Commands: []CommandState{{Command: "go test ./...", Exit: 0, Verified: true}},
		Reads:    []ReadWindow{{Path: "a.go", Offset: 1, Limit: 400}}}
	es2 := []Entry{{ID: "u1", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}},
		stateUse("9", "edit", `{"path":"y.go","old_string":"a","new_string":"b"}`), stateRes("9", "diff", false)}
	got := BuildState(es2, prev)
	if len(got.ModifiedFiles) != 2 || len(got.ReadFiles) != 1 || len(got.Commands) != 1 {
		t.Fatalf("carried state decayed: %+v", got)
	}
	if out := FormatState(got); !strings.Contains(out, "reads: a.go@1+400") {
		t.Fatalf("carried reads missing: %s", out)
	}
}

// L-3: state extraction uses the last [exit N] (the footer the tool appends,
// not an [exit N] inside command stdout) and extracts spill paths containing
// spaces.
func TestBuildStateExitLastMatchAndSpillPathSpaces(t *testing.T) {
	es := []Entry{
		{ID: "u0", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}},
		stateUse("1", "shell", `{"command":"noisy"}`),
		stateRes("1", "log line [exit 1]\n[exit 0]", false), // footer wins -> verified
		stateUse("2", "shell", `{"command":"fails after a marker"}`),
		stateRes("2", "text [exit 0]\n[exit 3]", true), // footer 3, not the earlier 0
		stateUse("3", "shell", `{"command":"readme mentions exit"}`),
		stateRes("3", "README says nothing about exit codes\nboom", true), // no marker: error fallback
	}
	st := BuildState(es, State{})
	if len(st.Commands) != 3 {
		t.Fatalf("commands = %+v", st.Commands)
	}
	if st.Commands[0].Exit != 0 || !st.Commands[0].Verified {
		t.Fatalf("command 1 = %+v, want exit 0 verified (footer marker wins)", st.Commands[0])
	}
	if st.Commands[1].Exit != 3 || st.Commands[1].Verified {
		t.Fatalf("command 2 = %+v, want exit 3 unverified", st.Commands[1])
	}
	if st.Commands[2].Exit != 1 || st.Commands[2].Verified {
		t.Fatalf("command 3 = %+v, want exit 1 fallback", st.Commands[2])
	}
	for in, want := range map[string]string{
		"[output saved to /tmp/my dir/out.txt — read it]": "/tmp/my dir/out.txt",
		"full output saved to C:\\Users\\a b\\out.txt …]": "C:\\Users\\a b\\out.txt",
		"no pointer": "",
	} {
		if got := spillArtifact(in); got != want {
			t.Fatalf("spillArtifact(%q) = %q, want %q", in, got, want)
		}
	}
}

// M-3: a carried shell error records its command, so a later successful run of
// the same command clears it across chained compactions.
func TestBuildStateChainedCompactionClearsCarriedShellError(t *testing.T) {
	st1 := BuildState([]Entry{
		{ID: "u0", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}},
		stateUse("1", "shell", `{"command":"go test ./..."}`),
		stateRes("1", "FAIL\n[exit 1]", true),
	}, State{})
	if len(st1.Errors) != 1 || st1.Errors[0].Command != "go test ./..." {
		t.Fatalf("first compaction error state = %+v", st1.Errors)
	}
	st2 := BuildState([]Entry{
		{ID: "u1", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}},
		stateUse("2", "shell", `{"command":"go test ./..."}`),
		stateRes("2", "ok\n[exit 0]", false),
	}, st1)
	if len(st2.Errors) != 0 {
		t.Fatalf("carried shell error must clear on a later successful run of the same command: %+v", st2.Errors)
	}
	if len(st2.Commands) != 1 || !st2.Commands[0].Verified {
		t.Fatalf("commands = %+v", st2.Commands)
	}
}

// M-5: spillArtifact anchors on moca's own spill-note prefixes and rejects
// format strings, so prose or Go source containing "saved to " is not
// harvested as a fake artifact.
func TestBuildStateSpillArtifactAnchorsOwnNotes(t *testing.T) {
	es := []Entry{
		{ID: "u0", Kind: KindUser, Msg: &llm.Message{Role: llm.RoleUser}},
		stateUse("1", "read", `{"path":"a.go"}`), stateRes("1", "Report saved to out.csv", false),
		stateUse("2", "read", `{"path":"b.go"}`), stateRes("2", "fmt.Sprintf(\"[output saved to %s — read it]\")", false),
		stateUse("3", "read", `{"path":"c.go"}`), stateRes("3", "log\n[output saved to /tmp/my dir/real.txt — read it with offset/limit]", false),
		stateUse("4", "shell", `{"command":"go test"}`), stateRes("4", "head\n[… 4000 bytes of passing command output omitted; full output saved to /tmp/shell out.txt …]\ntail", false),
		stateUse("5", "read", `{"path":"e.go"}`), stateRes("5", "[prompt trimmed to fit the context; full text saved to /tmp/trimmed.txt — read it with offset/limit]", false),
	}
	st := BuildState(es, State{})
	want := []string{"/tmp/my dir/real.txt", "/tmp/shell out.txt", "/tmp/trimmed.txt"}
	if strings.Join(st.Artifacts, ",") != strings.Join(want, ",") {
		t.Fatalf("artifacts = %v, want %v", st.Artifacts, want)
	}
	for _, fake := range []string{"Report saved to out.csv", "fmt.Sprintf(\"[output saved to %s — read it]\")", "full output saved to %s …]"} {
		if got := spillArtifact(fake); got != "" {
			t.Fatalf("spillArtifact(%q) = %q, want empty", fake, got)
		}
	}
}
