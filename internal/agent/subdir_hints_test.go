package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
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
	a, work, _ := startTest(t, s, 40, func(o *StartOptions) { o.Trusted = true })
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

// C-1: an untrusted workdir never installs the tracker or injects a nested
// AGENTS.md/CLAUDE.md/AGENTS.override.md — project instructions stay behind
// the same trust gate as the root AGENTS.md.
func TestSubdirHintsRequireTrust(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"read", `{"path":"sub/a.txt"}`}),
		textTurn("done"),
	)
	a, work, _ := startTest(t, s, 40) // untrusted by default
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, work, filepath.Join("sub", "a.txt"), "hello\n")
	writeFile(t, work, filepath.Join("sub", "AGENTS.md"), "UNTRUSTED RULE\n")
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if a.subdirHints != nil {
		t.Fatal("untrusted workdir must not install the subdir hint tracker")
	}
	for _, e := range a.entries {
		if e.Type == "tool_result" && e.ToolResult != nil && strings.Contains(e.ToolResult.Content, "UNTRUSTED RULE") {
			t.Fatal("untrusted repository injected a subdir hint")
		}
	}
}

// M-1: an absolute path through a symlinked workspace still resolves inside
// the resolved root.
func TestSubdirHintsResolveSymlinkedPath(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join("sub", "AGENTS.md"), "SUB RULE\n")
	aliasDir := t.TempDir()
	alias := filepath.Join(aliasDir, "work")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	tr := newSubdirHintTracker(root)
	hint := tr.Check(subCall("read", fmt.Sprintf(`{"path":%q}`, filepath.Join(alias, "sub", "a.go"))))
	if !strings.Contains(hint, "SUB RULE") {
		t.Fatalf("symlinked absolute path hint = %q", hint)
	}
	tr2 := newSubdirHintTracker(root)
	hint = tr2.Check(subCall("shell", fmt.Sprintf(`{"command":%q}`, "cd "+alias+"/sub && go test ./...")))
	if !strings.Contains(hint, "SUB RULE") {
		t.Fatalf("symlinked shell cd hint = %q", hint)
	}
}

// M-2: a duplicate hash or an escaping symlink skips that candidate, not the
// rest of the directory or the parent walk.
func TestSubdirHintsSkipDoesNotAbortTheDir(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "AGENTS.md", "SHARED\n")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join("sub", "AGENTS.md"), "SHARED\n")
	writeFile(t, root, filepath.Join("sub", "CLAUDE.md"), "OWN RULES\n")
	tr := newSubdirHintTracker(root)
	hint := tr.Check(subCall("read", `{"path":"sub/a.go"}`))
	if !strings.Contains(hint, "OWN RULES") || !strings.Contains(hint, "sub/CLAUDE.md") {
		t.Fatalf("duplicate hash skipped the sibling candidate: %q", hint)
	}

	root2 := t.TempDir()
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "secret"), []byte("TOPSECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root2, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(out, "secret"), filepath.Join(root2, "sub", "AGENTS.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeFile(t, root2, filepath.Join("sub", "CLAUDE.md"), "SAFE RULE\n")
	tr2 := newSubdirHintTracker(root2)
	hint = tr2.Check(subCall("read", `{"path":"sub/a.go"}`))
	if strings.Contains(hint, "TOPSECRET") {
		t.Fatalf("escaping symlink leaked content: %q", hint)
	}
	if !strings.Contains(hint, "SAFE RULE") {
		t.Fatalf("escaping symlink skipped the sibling candidate: %q", hint)
	}
}

// M-2: root digest seeding matches LoadInstructions (AGENTS.md, else
// CLAUDE.md; never AGENTS.override.md).
func TestSubdirHintsRootDigestMatchesLoader(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "AGENTS.override.md", "OVERRIDE\n")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join("sub", "AGENTS.md"), "OVERRIDE\n")
	tr := newSubdirHintTracker(root)
	if hint := tr.Check(subCall("read", `{"path":"sub/a.go"}`)); !strings.Contains(hint, "OVERRIDE") {
		t.Fatalf("digest seeded from the unloaded root AGENTS.override.md suppressed the subdir copy: %q", hint)
	}

	root2 := t.TempDir()
	writeFile(t, root2, "CLAUDE.md", "ROOTCLAUDE\n")
	if err := os.MkdirAll(filepath.Join(root2, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root2, filepath.Join("sub", "AGENTS.md"), "ROOTCLAUDE\n")
	tr2 := newSubdirHintTracker(root2)
	if hint := tr2.Check(subCall("read", `{"path":"sub/a.go"}`)); hint != "" {
		t.Fatalf("root CLAUDE.md copy was not deduped: %q", hint)
	}
}

// M-3: non-regular root files are ignored instead of read, and an oversized
// instruction file cannot inflate a hint past the cap.
func TestSubdirHintsIgnoreNonRegularAndCapReads(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "AGENTS.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join("sub", "AGENTS.md"), "SUB RULE\n")
	tr := newSubdirHintTracker(root)
	if hint := tr.Check(subCall("read", `{"path":"sub/a.go"}`)); !strings.Contains(hint, "SUB RULE") {
		t.Fatalf("hint = %q", hint)
	}

	root2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root2, "big"), 0o755); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", subdirHintMaxRead*2)
	if err := os.WriteFile(filepath.Join(root2, "big", "AGENTS.md"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	tr2 := newSubdirHintTracker(root2)
	hint := tr2.Check(subCall("read", `{"path":"big/a.go"}`))
	if len(hint) > subdirHintMaxBytes+512 {
		t.Fatalf("hint is %d bytes, want the 16K cap plus overhead", len(hint))
	}
}

// M-2: a single touch of a deep path delivers every unseen ancestor's file,
// root-first, and a second touch repeats nothing.
func TestSubdirHintsJoinsAncestorHints(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join("a", "AGENTS.md"), "PARENT RULE\n")
	writeFile(t, root, filepath.Join("a", "b", "AGENTS.md"), "CHILD RULE\n")
	tr := newSubdirHintTracker(root)
	hint := tr.Check(subCall("read", `{"path":"a/b/file.go"}`))
	p, c := strings.Index(hint, "PARENT RULE"), strings.Index(hint, "CHILD RULE")
	if p < 0 || c < 0 || p > c {
		t.Fatalf("nested hints must be joined root-first: %q", hint)
	}
	if !strings.Contains(hint, "[subdir instructions: a/AGENTS.md]") || !strings.Contains(hint, "[subdir instructions: a/b/AGENTS.md]") {
		t.Fatalf("nested hint headers missing: %q", hint)
	}
	if again := tr.Check(subCall("read", `{"path":"a/b/file.go"}`)); again != "" {
		t.Fatalf("ancestor hints repeated on the next touch: %q", again)
	}
	if hint := tr.Check(subCall("read", `{"path":"a/other.go"}`)); hint != "" {
		t.Fatalf("touching the parent again repeated its hint: %q", hint)
	}
}

// M-6: a resumed session seeds delivered dirs and digests from its prior
// tool results and does not repeat a hint.
func TestSubdirHintsSeedPriorOnResume(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"sub", "other"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, filepath.Join(dir, "AGENTS.md"), "SUB RULE\n")
	}
	prior := []session.Entry{{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: "c1", Content: "ok\n[subdir instructions: sub/AGENTS.md]\nSUB RULE\n"}}}
	tr := newSubdirHintTracker(root)
	tr.seedPrior(prior)
	if hint := tr.Check(subCall("read", `{"path":"sub/a.go"}`)); hint != "" {
		t.Fatalf("resumed tracker repeated a delivered hint: %q", hint)
	}
	if hint := tr.Check(subCall("read", `{"path":"other/a.go"}`)); hint != "" {
		t.Fatalf("resumed tracker repeated identical content from another dir: %q", hint)
	}
}

// M-6: a subshell opener and a quoted path with spaces both parse.
func TestSubdirHintsShellCDVariants(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join("sub", "AGENTS.md"), "SUB RULE\n")
	tr := newSubdirHintTracker(root)
	if hint := tr.Check(subCall("shell", `{"command":"(cd sub && go test ./...)"}`)); !strings.Contains(hint, "SUB RULE") {
		t.Fatalf("subshell cd hint = %q", hint)
	}

	root2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root2, "dir with spaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root2, filepath.Join("dir with spaces", "AGENTS.md"), "SPACED RULE\n")
	tr2 := newSubdirHintTracker(root2)
	hint := tr2.Check(subCall("shell", `{"command":"cd \"dir with spaces\" && go test ./..."}`))
	if !strings.Contains(hint, "SPACED RULE") {
		t.Fatalf("quoted cd hint = %q", hint)
	}
}
