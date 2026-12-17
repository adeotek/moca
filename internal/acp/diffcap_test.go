package acp

// Pin for F-7: an edit or write update carries the file's text to the editor as
// a diff. Uncapped, a 1 MB file became a 1 MB JSON-RPC frame per tool call — the
// editor parses it, and the session's update queue holds it.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

func TestEditUpdateCapsBothDiffSides(t *testing.T) {
	big := strings.Repeat("x", 100<<10)
	call := llm.ToolCall{ID: "1", Name: "write", Input: []byte(`{"path":"big.txt","content":"` + big + `"}`)}
	u := endUpdate("1", "/w", call, tools.Result{})

	if len(u.Content) != 1 || u.Content[0].NewText == nil {
		t.Fatalf("want one diff update, got %+v", u.Content)
	}
	if n := len(*u.Content[0].NewText); n > (8<<10)+64 {
		t.Fatalf("NewText is %d bytes; the update must be bounded", n)
	}
	if !strings.Contains(*u.Content[0].NewText, "more bytes not shown") {
		t.Fatal("a truncated diff must say so")
	}
	b, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 32<<10 {
		t.Fatalf("marshalled update is %d bytes", len(b))
	}

	// Control: a small write is untouched.
	small := llm.ToolCall{ID: "2", Name: "write", Input: []byte(`{"path":"s.txt","content":"hello"}`)}
	su := endUpdate("2", "/w", small, tools.Result{})
	if su.Content[0].NewText == nil || *su.Content[0].NewText != "hello" {
		t.Fatalf("small content must pass through: %+v", su.Content)
	}
}

// M-34: startUpdate must bound RawInput to outputCap so oversized write/edit
// calls do not emit megabyte JSON-RPC frames live or on session/load replay.
func TestStartUpdateCapsOversizedRawInput(t *testing.T) {
	big := strings.Repeat("x", 100<<10)
	writeCall := llm.ToolCall{ID: "1", Name: "write", Input: []byte(`{"path":"big.txt","content":"` + big + `"}`)}
	u := startUpdate("1", "/w", writeCall)
	b, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 32<<10 {
		t.Fatalf("marshalled startUpdate is %d bytes; RawInput must be bounded", len(b))
	}
	if !strings.Contains(string(u.RawInput), "more bytes not shown") {
		t.Fatalf("truncated RawInput should carry truncation marker: %s", u.RawInput)
	}
	if !strings.Contains(string(u.RawInput), `"path":"big.txt"`) {
		t.Fatalf("small fields like path must survive truncation: %s", u.RawInput)
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: u})

	// Pathological multi-key object exceeding 2*outputCap even after string capping
	// must be omitted rather than emitted unbounded.
	many := map[string]string{}
	for i := 0; i < 500; i++ {
		many[strings.Repeat("k", 20)+string(rune('A'+i%26))+strings.Repeat("0", i%10)+string(rune('a'+(i/26)%26))] = strings.Repeat("v", 100)
	}
	rawMany, _ := json.Marshal(many)
	u2 := startUpdate("2", "/w", llm.ToolCall{ID: "2", Name: "mcp", Input: rawMany})
	b2, err := json.Marshal(u2)
	if err != nil {
		t.Fatal(err)
	}
	if len(b2) > 32<<10 {
		t.Fatalf("multi-key startUpdate is %d bytes", len(b2))
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: u2})

	// Control: small inputs pass through verbatim.
	small := llm.ToolCall{ID: "3", Name: "write", Input: []byte(`{"path":"s.txt","content":"hello"}`)}
	su := startUpdate("3", "/w", small)
	if string(su.RawInput) != string(small.Input) {
		t.Fatalf("small RawInput altered: %s", su.RawInput)
	}

	// Large edit with HTML/code characters (<, >, &) must keep truncated RawInput
	// rather than dropping it due to \u003c escaping expansion.
	htmlChunk := strings.Repeat("if a < b && c > d { return }\n", 500)
	editRaw, _ := json.Marshal(map[string]any{"path": "code.go", "old_string": htmlChunk, "new_string": htmlChunk + "// edit"})
	eu := startUpdate("4", "/w", llm.ToolCall{ID: "4", Name: "edit", Input: editRaw})
	if len(eu.RawInput) == 0 || !strings.Contains(string(eu.RawInput), `"path":"code.go"`) {
		t.Fatalf("large edit with HTML chars dropped RawInput: %s", eu.RawInput)
	}

	// Escape-heavy strings (control bytes become six-byte \u00XX sequences)
	// must shrink the per-string cap until the encoded result fits, not drop
	// RawInput just because the first capped encoding exceeded the budget.
	ctrl := strings.Repeat("\x01", 100<<10)
	ctrlRaw, _ := json.Marshal(map[string]any{"path": "ctrl.go", "old_string": ctrl, "new_string": ctrl})
	cu := startUpdate("5", "/w", llm.ToolCall{ID: "5", Name: "edit", Input: ctrlRaw})
	if len(cu.RawInput) == 0 || !strings.Contains(string(cu.RawInput), `"path":"ctrl.go"`) {
		t.Fatalf("large edit with control-byte strings dropped RawInput")
	}
	if len(cu.RawInput) > 3*outputCap+512 {
		t.Fatalf("RawInput is %d bytes, want bounded", len(cu.RawInput))
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: cu})
}

// A huge meta string (path/pattern/url) must not reach Title, Locations or a
// diff Path uncapped: RawInput alone being bounded leaves those derived fields
// carrying the megabyte value into the frame.
func TestUpdateMetaFieldsAreCapped(t *testing.T) {
	huge := strings.Repeat("p", 200<<10)
	call := llm.ToolCall{ID: "1", Name: "write", Input: []byte(`{"path":"` + huge + `","content":"x"}`)}
	su := startUpdate("1", "/w", call)
	if len(su.Title) > outputCap+256 {
		t.Fatalf("Title is %d bytes, want capped", len(su.Title))
	}
	for _, l := range su.Locations {
		if len(l.Path) > outputCap+512 {
			t.Fatalf("Locations.Path is %d bytes, want capped", len(l.Path))
		}
	}
	b, err := json.Marshal(su)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 64<<10 {
		t.Fatalf("marshalled startUpdate is %d bytes; meta fields must be bounded", len(b))
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: su})

	eu := endUpdate("1", "/w", call, tools.Result{})
	be, err := json.Marshal(eu)
	if err != nil {
		t.Fatal(err)
	}
	if len(be) > 64<<10 {
		t.Fatalf("marshalled endUpdate is %d bytes; diff Path must be bounded", len(be))
	}
	if len(eu.Content) != 1 || len(eu.Content[0].Path) > outputCap+512 {
		t.Fatalf("diff Path is %d bytes, want capped", len(eu.Content[0].Path))
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: "abcd1234", Update: eu})
}
