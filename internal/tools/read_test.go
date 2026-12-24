package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rootChecker: minimal PathChecker for tool tests (the real jail is tested in permissions).
type rootChecker struct{ root string }

func (c rootChecker) Resolve(p string, _ bool) (string, error) {
	if !filepath.IsAbs(p) {
		p = filepath.Join(c.root, p)
	}
	if !strings.HasPrefix(p, c.root) {
		return "", fmt.Errorf("%s is outside the workdir", p)
	}
	return filepath.Clean(p), nil
}

func testEnv(t *testing.T) (*Env, string) {
	t.Helper()
	root := t.TempDir()
	return &Env{Root: root, Paths: rootChecker{root}, Reads: NewReadTracker()}, root
}

func run(t *testing.T, tool Tool, env *Env, args any) Result {
	t.Helper()
	b, _ := json.Marshal(args)
	return tool.Run(context.Background(), env, b)
}

func TestReadWindowAndFooter(t *testing.T) {
	env, root := testEnv(t)
	var sb strings.Builder
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&sb, "line%d\n", i)
	}
	os.WriteFile(filepath.Join(root, "f.txt"), []byte(sb.String()), 0o644)
	r := run(t, readTool{}, env, map[string]any{"path": "f.txt", "offset": 3, "limit": 2})
	if r.IsError || r.Content != "3|line3\n4|line4\n[lines 3-4 of 10 — use offset=5 to continue, or search for what you need]" {
		t.Fatalf("%q", r.Content)
	}
	r = run(t, readTool{}, env, map[string]any{"path": "f.txt", "offset": 9})
	if !strings.HasSuffix(r.Content, "[lines 9-10 of 10]") {
		t.Fatalf("%q", r.Content)
	}
}

func TestReadCaps(t *testing.T) {
	env, root := testEnv(t)
	os.WriteFile(filepath.Join(root, "long.txt"), []byte(strings.Repeat("x\n", 2500)), 0o644)
	r := run(t, readTool{}, env, map[string]any{"path": "long.txt"})
	if !strings.Contains(r.Content, "[lines 1-400 of 2500 — use offset=401") {
		t.Fatalf("400-line default window: %q", r.Content[len(r.Content)-80:])
	}
	r = run(t, readTool{}, env, map[string]any{"path": "long.txt", "limit": 5000})
	if !strings.Contains(r.Content, "[lines 1-2000 of 2500") {
		t.Fatal("2000-line cap")
	}
	os.WriteFile(filepath.Join(root, "wide.txt"), []byte(strings.Repeat("y", 5000)+"\n"), 0o644)
	r = run(t, readTool{}, env, map[string]any{"path": "wide.txt"})
	if !strings.Contains(r.Content, "[… line truncated]") || len(r.Content) > 2200 {
		t.Fatal("per-line cap")
	}
	os.WriteFile(filepath.Join(root, "chars.txt"), []byte(strings.Repeat(strings.Repeat("z", 1000)+"\n", 100)), 0o644)
	r = run(t, readTool{}, env, map[string]any{"path": "chars.txt", "limit": 2000})
	if len(r.Content) > 50_000+200 || !strings.Contains(r.Content, "use offset=") {
		t.Fatalf("50K char cap: %d", len(r.Content))
	}
}

func TestReadBinaryAndDirAndMissing(t *testing.T) {
	env, root := testEnv(t)
	os.WriteFile(filepath.Join(root, "b.png"), append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0), 0o644)
	r := run(t, readTool{}, env, map[string]any{"path": "b.png"})
	if !r.IsError || !strings.Contains(r.Content, "binary") || !strings.Contains(r.Content, "image/png") {
		t.Fatalf("%q", r.Content)
	}
	os.Mkdir(filepath.Join(root, "d"), 0o755)
	if r := run(t, readTool{}, env, map[string]any{"path": "d"}); !r.IsError || !strings.Contains(r.Content, "ls") {
		t.Fatalf("dir → suggest ls: %q", r.Content)
	}
	if r := run(t, readTool{}, env, map[string]any{"path": "nope"}); !r.IsError {
		t.Fatal("missing file")
	}
	if r := run(t, readTool{}, env, map[string]any{"path": "f", "offset": 0}); !r.IsError {
		t.Fatal("offset must be >= 1")
	}
}

func TestReadTracker(t *testing.T) {
	env, root := testEnv(t)
	p := filepath.Join(root, "t.txt")
	os.WriteFile(p, []byte("a\n"), 0o644)
	if err := env.Reads.Check(p); err == nil {
		t.Fatal("unread existing file must fail Check")
	}
	run(t, readTool{}, env, map[string]any{"path": "t.txt"})
	if err := env.Reads.Check(p); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte("b\n"), 0o644)
	if err := env.Reads.Check(p); err == nil || !strings.Contains(err.Error(), "re-read") {
		t.Fatalf("changed on disk: %v", err)
	}
	if err := env.Reads.Check(filepath.Join(root, "new.txt")); err != nil {
		t.Fatal("non-existent file needs no read")
	}
}

func TestReadRefusesHugeFile(t *testing.T) {
	env, root := testEnv(t)
	p := filepath.Join(root, "huge.txt")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(readMaxFileSize + 1); err != nil { // sparse, no disk cost
		t.Fatal(err)
	}
	f.Close()
	r := run(t, readTool{}, env, map[string]any{"path": "huge.txt"})
	if !r.IsError || !strings.Contains(r.Content, "too large") {
		t.Fatalf("%q", r.Content)
	}
}

// Regression test for H-15: once a line overflows readMaxBytes, no later
// shorter line may sneak into the page and skip the overflowing line.
func TestReadStopsAtFirstOverflowLine(t *testing.T) {
	env, root := testEnv(t)
	var sb strings.Builder
	// 49 lines of ~1000 bytes each = ~49,200 bytes.
	for i := 1; i <= 49; i++ {
		sb.WriteString(strings.Repeat("a", 996) + "\n")
	}
	// Line 50 is 1500 bytes — overflows 50_000 bytes.
	sb.WriteString("OVERFLOW_" + strings.Repeat("b", 1490) + "\n")
	// Line 51 is tiny — must NOT be emitted after line 50 overflowed.
	sb.WriteString("TINY_LINE_51\n")
	os.WriteFile(filepath.Join(root, "page.txt"), []byte(sb.String()), 0o644)

	r := run(t, readTool{}, env, map[string]any{"path": "page.txt", "limit": 2000})
	if r.IsError {
		t.Fatalf("read: %s", r.Content)
	}
	if strings.Contains(r.Content, "TINY_LINE_51") {
		t.Fatalf("line 51 leaked past overflowing line 50:\n%s", r.Content[len(r.Content)-200:])
	}
	if !strings.Contains(r.Content, "[lines 1-49 of 51 — use offset=50 to continue") {
		t.Fatalf("footer must resume at overflowing line 50, got:\n%s", r.Content[len(r.Content)-200:])
	}
}

// Regression test for M-13: a failed read (offset past EOF) must not record a
// ReadTracker stamp or mark TestSeen / clear FailingTest.
func TestReadOutOfRangeOffsetDoesNotRecordStampOrTestSeen(t *testing.T) {
	env, root := testEnv(t)
	p := filepath.Join(root, "foo_test.go")
	os.WriteFile(p, []byte("package foo\n"), 0o644)
	env.TestFailed = true
	env.FailingTest = "foo_test.go"

	r := run(t, readTool{}, env, map[string]any{"path": "foo_test.go", "offset": 99999})
	if !r.IsError || !strings.Contains(r.Content, "past the end") {
		t.Fatalf("expected offset error, got %+v", r)
	}
	if env.TestSeen || env.FailingTest != "foo_test.go" {
		t.Fatalf("failed read mutated test state: TestSeen=%v FailingTest=%q", env.TestSeen, env.FailingTest)
	}
	if err := env.Reads.Check(p); err == nil || !strings.Contains(err.Error(), "read it first") {
		t.Fatalf("failed read must not unlock ReadTracker: %v", err)
	}

	// A valid read succeeds, records the descriptor stamp, and updates TestSeen.
	r = run(t, readTool{}, env, map[string]any{"path": "foo_test.go"})
	if r.IsError {
		t.Fatalf("valid read failed: %s", r.Content)
	}
	if !env.TestSeen || env.FailingTest != "" {
		t.Fatalf("valid read did not update test state: TestSeen=%v FailingTest=%q", env.TestSeen, env.FailingTest)
	}
	if err := env.Reads.Check(p); err != nil {
		t.Fatalf("valid read must record matching stamp: %v", err)
	}
}

// The compact profile's window-scaled caps: a lower default line window and a
// tighter byte budget stop the read earlier than the tool's built-in 400/50K.
func TestReadEnvScaledCaps(t *testing.T) {
	env, root := testEnv(t)
	env.ReadDefaultLines = 150
	env.MaxResultBytes = 16_000
	var sb strings.Builder
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&sb, "%03d|%s\n", i, strings.Repeat("x", 120))
	}
	os.WriteFile(filepath.Join(root, "big.txt"), []byte(sb.String()), 0o644)
	r := run(t, readTool{}, env, map[string]any{"path": "big.txt"})
	if r.IsError {
		t.Fatalf("read failed: %s", r.Content)
	}
	if len(r.Content) > 17_000 {
		t.Fatalf("byte budget not applied: %d bytes", len(r.Content))
	}
	if !strings.Contains(r.Content, "use offset=") {
		t.Fatalf("capped read must carry a continuation footer: %q", r.Content[len(r.Content)-80:])
	}
	if strings.Contains(r.Content, "150|") {
		t.Fatalf("byte cap should have stopped the read before line 150: %q", r.Content[len(r.Content)-120:])
	}
	// Without the byte budget the 150-line window applies.
	env.MaxResultBytes = 0
	r = run(t, readTool{}, env, map[string]any{"path": "big.txt"})
	if !strings.Contains(r.Content, "[lines 1-150 of 400 — use offset=151") {
		t.Fatalf("ReadDefaultLines override: %q", r.Content[len(r.Content)-90:])
	}
}
