package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(body), 0o644)
}

func TestSearch(t *testing.T) {
	env, root := testEnv(t)
	write(t, root, "a.go", "package a\nfunc Foo() {}\n")
	write(t, root, "sub/b.go", "// Foo here\nfunc Bar() {}\n")
	write(t, root, "sub/c.txt", "Foo text\n")
	write(t, root, ".hidden/d.go", "Foo\n")
	write(t, root, "vendor/e.go", "Foo\n")
	write(t, root, ".gitignore", "vendor/\n")
	write(t, root, "bin.dat", "Foo\x00\x01")

	r := run(t, searchTool{}, env, map[string]any{"pattern": `Foo`})
	want := "a.go:2:func Foo() {}\nsub/b.go:1:// Foo here\nsub/c.txt:1:Foo text"
	if r.Content != want {
		t.Fatalf("got\n%s\nwant\n%s", r.Content, want)
	}
	r = run(t, searchTool{}, env, map[string]any{"pattern": `Foo`, "glob": "*.go", "files_only": true})
	if r.Content != "a.go\nsub/b.go" {
		t.Fatalf("%q", r.Content)
	}
	r = run(t, searchTool{}, env, map[string]any{"pattern": `Foo`, "path": "sub", "glob": "sub/*.txt"})
	if r.Content != "sub/c.txt:1:Foo text" {
		t.Fatalf("%q", r.Content)
	}
	if r := run(t, searchTool{}, env, map[string]any{"pattern": `(?<=x)y`}); !r.IsError || !strings.Contains(r.Content, "RE2") {
		t.Fatalf("lookbehind must explain RE2: %q", r.Content)
	}
	if r := run(t, searchTool{}, env, map[string]any{"pattern": `nomatch_zzz`}); r.Content != "[no matches]" {
		t.Fatalf("%q", r.Content)
	}
}

func TestSearchCap(t *testing.T) {
	env, root := testEnv(t)
	var sb strings.Builder
	for i := range 300 {
		fmt.Fprintf(&sb, "hit %d\n", i)
	}
	write(t, root, "many.txt", sb.String())
	r := run(t, searchTool{}, env, map[string]any{"pattern": `hit`})
	if strings.Count(r.Content, "\n") != 100 || !strings.Contains(r.Content, "100 of 300 hits shown") {
		t.Fatalf("cap: %d lines\n%s", strings.Count(r.Content, "\n"), r.Content)
	}
	// With a spill dir the full list is saved and named.
	env.SpillDir, env.SpillPrefix = t.TempDir(), "s1-"
	r = run(t, searchTool{}, env, map[string]any{"pattern": `hit`})
	p := spilledPath(t, r.Content)
	if b, err := os.ReadFile(p); err != nil || strings.Count(string(b), "\n") != 300 {
		t.Fatalf("spilled list: %v %d", err, strings.Count(string(b), "\n"))
	}
}

func TestSearchAppliesAncestorIgnores(t *testing.T) {
	env, root := testEnv(t)
	write(t, root, ".gitignore", "ignored.txt\n")
	write(t, root, "sub/ignored.txt", "needle\n")
	write(t, root, "sub/kept.txt", "needle\n")

	r := run(t, searchTool{}, env, map[string]any{"pattern": "needle", "path": "sub"})
	if r.Content != "sub/kept.txt:1:needle" {
		t.Fatalf("workdir .gitignore must apply to a sub-path search: %q", r.Content)
	}
	r = run(t, searchTool{}, env, map[string]any{"pattern": "needle"})
	if r.Content != "sub/kept.txt:1:needle" {
		t.Fatalf("%q", r.Content)
	}
}

func TestSearchSkipsHugeFiles(t *testing.T) {
	env, root := testEnv(t)
	write(t, root, "small.txt", "needle\n")
	write(t, root, "big.txt", "needle\n"+strings.Repeat("filler line\n", (searchMaxFileSize/12)+2))
	r := run(t, searchTool{}, env, map[string]any{"pattern": "needle"})
	if !strings.Contains(r.Content, "small.txt:1:needle") || !strings.Contains(r.Content, "larger than 4 MB skipped]") {
		t.Fatalf("%q", r.Content)
	}
	if strings.Contains(r.Content, "big.txt:1:needle") {
		t.Fatal("huge file must be skipped, not read")
	}
}

// Regression test for L-9: search line truncation must stay UTF-8 valid.
func TestSearchLongMultibyteLineValidUTF8(t *testing.T) {
	env, root := testEnv(t)
	// "needle" + 150 3-byte runes ("日" = 3 bytes -> 450 bytes > 300).
	write(t, root, "utf8.txt", "needle"+strings.Repeat("日", 150)+"\n")
	r := run(t, searchTool{}, env, map[string]any{"pattern": "needle"})
	if r.IsError {
		t.Fatalf("search: %s", r.Content)
	}
	if !utf8.ValidString(r.Content) {
		t.Fatalf("search truncation split a UTF-8 rune: %q", r.Content)
	}
	if !strings.HasSuffix(r.Content, "…") {
		t.Fatalf("expected ellipsis on truncated line: %q", r.Content)
	}
}

// TestSearchGlobPatterns: the glob goes through searchGlobToRegexp, so **
// crosses directories and {a,b} alternates; malformed patterns error
// explicitly; the RE2 lookaround error carries the workaround hint.
func TestSearchGlobPatterns(t *testing.T) {
	env, root := testEnv(t)
	write(t, root, "a.go", "needle\n")
	write(t, root, "md.txt", "needle\n")
	write(t, root, "src/b.ts", "needle\n")
	write(t, root, "src/c.tsx", "needle\n")
	write(t, root, "src/deep/d.ts", "needle\n")
	write(t, root, "src/e.md", "needle\n")
	write(t, root, "z/inner.txt", "needle\n")
	search := func(glob string) string {
		t.Helper()
		r := run(t, searchTool{}, env, map[string]any{"pattern": "needle", "glob": glob, "files_only": true})
		if r.IsError {
			t.Fatalf("search glob %q: %s", glob, r.Content)
		}
		return r.Content
	}
	if got := search("**/*.go"); got != "a.go" {
		t.Fatalf("**/*.go = %q", got)
	}
	if got := search("src/**/*.ts"); got != "src/b.ts\nsrc/deep/d.ts" {
		t.Fatalf("src/**/*.ts = %q", got)
	}
	if got := search("src/*.{ts,tsx}"); got != "src/b.ts\nsrc/c.tsx" {
		t.Fatalf("src/*.{ts,tsx} = %q", got)
	}
	if got := search("*.{go,md}"); got != "a.go\nsrc/e.md" {
		t.Fatalf("*.{go,md} = %q", got)
	}
	// A ** without "/" must match against the relative path, not the basename.
	if got := search("z**inner.txt"); got != "z/inner.txt" {
		t.Fatalf("z**inner.txt = %q", got)
	}
	for _, glob := range []string{"[unclosed", "*.{go,ts", "*.{a,{b,c}}"} {
		r := run(t, searchTool{}, env, map[string]any{"pattern": "needle", "glob": glob})
		if !r.IsError || !strings.Contains(r.Content, "invalid glob") {
			t.Fatalf("malformed glob %q must error explicitly: %+v", glob, r)
		}
	}
	r := run(t, searchTool{}, env, map[string]any{"pattern": `(?=needle)`})
	if !r.IsError || !strings.Contains(r.Content, "RE2") || !strings.Contains(r.Content, "outer/positive pattern") {
		t.Fatalf("lookaround error must carry the RE2 hint: %q", r.Content)
	}
}
