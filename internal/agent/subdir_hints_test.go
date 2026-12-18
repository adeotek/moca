package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func subCall(name, input string) llm.ToolCall {
	return llm.ToolCall{Name: name, Input: json.RawMessage(input)}
}

func TestSubdirHintsLoadsOncePerDir(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "AGENTS.md"), []byte("SUB RULE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := newSubdirHintTracker(root)
	call := subCall("read", `{"path":"sub/a.go"}`)
	hint := tr.Check(call)
	if !strings.Contains(hint, "[subdir instructions: sub/AGENTS.md]") || !strings.Contains(hint, "SUB RULE") {
		t.Fatalf("first hint = %q", hint)
	}
	if again := tr.Check(call); again != "" {
		t.Fatalf("second touch repeated the hint: %q", again)
	}
}

func TestSubdirHintsDedupsByContentHash(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("SAME RULES\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"one", "two"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "AGENTS.md"), []byte("SAME RULES\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tr := newSubdirHintTracker(root)
	if hint := tr.Check(subCall("read", `{"path":"one/a.go"}`)); hint != "" {
		t.Fatalf("root-copy content must be deduped: %q", hint)
	}
	if hint := tr.Check(subCall("read", `{"path":"two/a.go"}`)); hint != "" {
		t.Fatalf("second copy must be deduped: %q", hint)
	}
}

func TestSubdirHintsRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	out := t.TempDir()
	secret := filepath.Join(out, "credentials")
	if err := os.WriteFile(secret, []byte("TOPSECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "sub", "AGENTS.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	tr := newSubdirHintTracker(root)
	if hint := tr.Check(subCall("read", `{"path":"sub/a.go"}`)); hint != "" {
		t.Fatalf("symlink escape leaked a hint: %q", hint)
	}
}

func TestSubdirHintsDisabledAtHomeDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sub", "AGENTS.md"), []byte("HOME RULE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := newSubdirHintTracker(home)
	if !tr.disabled {
		t.Fatal("the home directory must disable subdir hints")
	}
	if hint := tr.Check(subCall("read", `{"path":"sub/a.go"}`)); hint != "" {
		t.Fatalf("disabled tracker returned %q", hint)
	}
}

func TestSubdirHintsTruncatesOversizedFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		b.WriteString("a rule line that is somewhat long to exceed the cap\n")
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "AGENTS.md"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := newSubdirHintTracker(root)
	hint := tr.Check(subCall("read", `{"path":"sub/a.go"}`))
	if !strings.Contains(hint, "omitted") {
		t.Fatalf("oversized hint was not truncated: %.200s", hint)
	}
	if !strings.Contains(hint, "[full file: sub/AGENTS.md]") {
		t.Fatalf("omitted hint lacks the path pointer: %.200s", hint)
	}
	if len(hint) > subdirHintMaxBytes+512 {
		t.Fatalf("hint is %d bytes, want the 16K cap plus overhead", len(hint))
	}
}

func TestSubdirHintsDoesNotTouchSystemPrompt(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"read", `{"path":"sub/a.txt"}`}),
		textTurn("done"),
	)
	a, work, _ := startTestWith(t, s, "", "")
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "AGENTS.md"), []byte("SUB RULE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := a.opts.System
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if a.opts.System != before {
		t.Fatal("subdir hints must not modify the built system prompt")
	}
	var hintSeen bool
	for _, e := range a.entries {
		if e.Type == "tool_result" && e.ToolResult != nil && strings.Contains(e.ToolResult.Content, "SUB RULE") {
			hintSeen = true
		}
	}
	if !hintSeen {
		t.Fatal("the tool result did not carry the subdir hint")
	}
	bodies := snapshotBodies(s)
	if len(bodies) == 0 {
		t.Fatal("no requests captured")
	}
	sys, _ := json.Marshal(bodies[0]["messages"])
	if strings.Contains(string(sys), "SUB RULE") {
		t.Fatal("the subdir hint leaked into the request messages on the first batch")
	}
}
