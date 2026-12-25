package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustApply(t *testing.T, in, old, new string, all bool) string {
	t.Helper()
	out, _, err := applyEdit([]byte(in), old, new, all)
	if err != nil {
		t.Fatalf("applyEdit: %v", err)
	}
	return string(out)
}

func applyErr(t *testing.T, in, old, new string, all bool) string {
	t.Helper()
	_, _, err := applyEdit([]byte(in), old, new, all)
	if err == nil {
		t.Fatal("want error")
	}
	return err.Error()
}

func TestEditLadder(t *testing.T) {
	t.Run("exact unique", func(t *testing.T) {
		if got := mustApply(t, "a\nb\nc\n", "b\n", "B\n", false); got != "a\nB\nc\n" {
			t.Fatal(got)
		}
	})
	t.Run("exact ambiguous lists lines", func(t *testing.T) {
		e := applyErr(t, "x\ny\nx\n", "x", "z", false)
		if !strings.Contains(e, "2 matches") || !strings.Contains(e, "lines 1, 3") || !strings.Contains(e, "replace_all") {
			t.Fatal(e)
		}
	})
	t.Run("replace_all n hits", func(t *testing.T) {
		out, hunks, err := applyEdit([]byte("x\ny\nx\nx\n"), "x", "z", true)
		if err != nil || string(out) != "z\ny\nz\nz\n" || len(hunks) != 3 {
			t.Fatal(string(out), len(hunks), err)
		}
	})
	t.Run("replace_all never uses fallback", func(t *testing.T) {
		applyErr(t, "\tx := 1\n", "    x := 1", "y", true)
	})
	t.Run("fallback deeper indent", func(t *testing.T) {
		in := "func f() {\n\t\tif a {\n\t\t\tb()\n\t\t}\n}\n"
		got := mustApply(t, in, "if a {\n\tb()\n}", "if a {\n\tc()\n\td()\n}", false)
		if got != "func f() {\n\t\tif a {\n\t\t\tc()\n\t\t\td()\n\t\t}\n}\n" {
			t.Fatalf("%q", got)
		}
	})
	t.Run("fallback shallower indent", func(t *testing.T) {
		in := "class A:\n    def f(self):\n        return 1\n"
		got := mustApply(t, in, "        def f(self):\n            return 1", "        def f(self):\n            return 2", false)
		if got != "class A:\n    def f(self):\n        return 2\n" {
			t.Fatalf("%q", got)
		}
	})
	t.Run("fallback ambiguous", func(t *testing.T) {
		e := applyErr(t, "  a\n  b\n    a\n    b\n", "a\nb", "c", false)
		if !strings.Contains(e, "whitespace-insensitive") {
			t.Fatal(e)
		}
	})
	t.Run("no match", func(t *testing.T) {
		e := applyErr(t, "a\n", "zzz", "y", false)
		if !strings.Contains(e, "not found") || !strings.Contains(e, "re-read") {
			t.Fatal(e)
		}
	})
	t.Run("no match with line-number prefixes", func(t *testing.T) {
		e := applyErr(t, "a\nb\n", "1|a\n2|b", "c", false)
		if !strings.Contains(e, "N|") {
			t.Fatalf("must explain read prefixes: %s", e)
		}
	})
	t.Run("no match with line-number prefixes and replace_all", func(t *testing.T) {
		e := applyErr(t, "a\nb\n", "1|a\n2|b", "c", true)
		if !strings.Contains(e, "N|") {
			t.Fatalf("replace_all must explain read prefixes too: %s", e)
		}
	})
	t.Run("no-op", func(t *testing.T) {
		if e := applyErr(t, "a\n", "a", "a", false); !strings.Contains(e, "identical") {
			t.Fatal(e)
		}
	})
	t.Run("empty old_string", func(t *testing.T) {
		if e := applyErr(t, "a\n", "", "b", false); !strings.Contains(e, "write") {
			t.Fatal(e)
		}
	})
	t.Run("CRLF stays CRLF", func(t *testing.T) {
		got := mustApply(t, "a\r\nb\r\nc\r\n", "b\nc", "B\nC", false)
		if got != "a\r\nB\r\nC\r\n" {
			t.Fatalf("%q", got)
		}
	})
	t.Run("BOM preserved and unmatchable", func(t *testing.T) {
		got := mustApply(t, "\ufeffa\nb\n", "a", "A", false)
		if got != "\ufeffA\nb\n" {
			t.Fatalf("%q", got)
		}
		applyErr(t, "\ufeffa\n", "\ufeffa", "b", false)
	})
	t.Run("unicode", func(t *testing.T) {
		if got := mustApply(t, "naïve → 日本\n", "→ 日本", "← 中文", false); got != "naïve ← 中文\n" {
			t.Fatal(got)
		}
	})
	t.Run("50-line span", func(t *testing.T) {
		var in, old, nw strings.Builder
		in.WriteString("head\n")
		for i := range 50 {
			line := strings.Repeat("x", i%7) + "\n"
			in.WriteString(line)
			old.WriteString(line)
			nw.WriteString("y" + line)
		}
		in.WriteString("tail\n")
		got := mustApply(t, in.String(), old.String(), nw.String(), false)
		if !strings.HasPrefix(got, "head\ny") || !strings.HasSuffix(got, "tail\n") {
			t.Fatal(got[:20])
		}
	})
	t.Run("missing trailing newline preserved", func(t *testing.T) {
		if got := mustApply(t, "a\nb", "b", "c", false); got != "a\nc" {
			t.Fatalf("%q", got)
		}
	})
	t.Run("non-UTF-8 refused", func(t *testing.T) {
		if e := applyErr(t, "a\xff\n", "a", "b", false); !strings.Contains(e, "UTF-8") {
			t.Fatal(e)
		}
	})
}

func TestFormatDiff(t *testing.T) {
	orig := "1\n2\n3\n4\n5\n6\n7\n8\n"
	out, hunks, _ := applyEdit([]byte(orig), "5\n", "five\n", false)
	d := formatDiff("f", splitLines(orig), splitLines(string(out)), hunks)
	want := "--- f\n+++ f\n@@ -3,5 +3,5 @@\n 3\n 4\n-5\n+five\n 6\n 7\n"
	if d != want {
		t.Fatalf("got\n%s\nwant\n%s", d, want)
	}
}

// TestEditTrailingBlankPastEOFNoPanic: an old_string with a trailing blank
// line the file does not have (the file ends right after it) matched through
// the whitespace fallback and crashed formatDiff with a slice past EOF —
// a panic that killed the whole agent (eval feature#3).
func TestEditTrailingBlankPastEOFNoPanic(t *testing.T) {
	env, root := testEnv(t)
	src := "package main\n\nimport (\n\t\"strings\"\n\t\"testing\"\n)\n\nfunc TestRenderTotal(t *testing.T) {\n\tout := Render(Items)\n\tif !strings.Contains(out, \"TOTAL\") {\n\t\tt.Fatalf(\"bad:\\n%s\", out)\n\t}\n}\n"
	os.WriteFile(filepath.Join(root, "r_test.go"), []byte(src), 0o644)
	run(t, readTool{}, env, map[string]any{"path": "r_test.go"})
	old := "func TestRenderTotal(t *testing.T) {\n\tout := Render(Items)\n\tif !strings.Contains(out, \"TOTAL\") {\n\t\tt.Fatalf(\"bad:\\n%s\", out)\n\t}\n}\n\n"
	r := run(t, editTool{}, env, map[string]any{"path": "r_test.go", "old_string": old, "new_string": old + "func TestX(t *testing.T) {}\n"})
	if r.IsError {
		t.Fatalf("edit: %s", r.Content)
	}
	b, _ := os.ReadFile(filepath.Join(root, "r_test.go"))
	if !strings.Contains(string(b), "func TestX(t *testing.T) {}") || !strings.HasPrefix(string(b), "package main\n") {
		t.Fatalf("result:\n%s", b)
	}
}

// Regression tests for H-14: exact EOF edits and fuzzy empty-file edits must
// never panic in formatDiff after mutating disk.
func TestEditExactEOFNoPanic(t *testing.T) {
	cases := []struct {
		name string
		old  string
		new  string
		want string
	}{
		{"append blank line", "b\n", "b\n\n", "a\nb\n\n"},
		{"append line without trailing nl", "b\n", "b\nc", "a\nb\nc"},
		{"delete final line", "b\n", "", "a\n"},
		{"strip final newline", "b\n", "b", "a\nb"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, root := testEnv(t)
			p := filepath.Join(root, "eof.txt")
			os.WriteFile(p, []byte("a\nb\n"), 0o644)
			run(t, readTool{}, env, map[string]any{"path": "eof.txt"})
			r := run(t, editTool{}, env, map[string]any{"path": "eof.txt", "old_string": tc.old, "new_string": tc.new})
			if r.IsError {
				t.Fatalf("edit failed: %s", r.Content)
			}
			got, _ := os.ReadFile(p)
			if string(got) != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEditFuzzyEmptyFileNoPanic(t *testing.T) {
	env, root := testEnv(t)
	p := filepath.Join(root, "empty.txt")
	os.WriteFile(p, nil, 0o644)
	run(t, readTool{}, env, map[string]any{"path": "empty.txt"})
	r := run(t, editTool{}, env, map[string]any{"path": "empty.txt", "old_string": "  ", "new_string": "hello"})
	if !r.IsError || !strings.Contains(r.Content, "not found") {
		t.Fatalf("expected not-found error on empty file, got %+v", r)
	}
	if b, _ := os.ReadFile(p); len(b) != 0 {
		t.Fatalf("empty file must stay untouched, got %q", b)
	}
}

func TestFormatDiffClampsPastEOF(t *testing.T) {
	// Even a malformed hunk referencing past len(orig) must never panic.
	d := formatDiff("f", []string{"a", "b"}, []string{"a", "b", "c"}, []hunk{
		{Line: 2, Old: []string{"b", "", "extra"}, New: []string{"b", "c"}},
	})
	if !strings.Contains(d, "--- f\n+++ f\n") {
		t.Fatalf("unexpected diff: %q", d)
	}
}

// TestEditCapsLargeDiff: a bulk edit must not inject its whole diff into the
// model-facing result; the cut carries the spill pointer instead.
func TestEditCapsLargeDiff(t *testing.T) {
	env, root := testEnv(t)
	env.SpillDir = t.TempDir()
	p := filepath.Join(root, "big.json")
	if err := os.WriteFile(p, []byte("{\"k\":\"old\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, readTool{}, env, map[string]any{"path": "big.json"})
	big := strings.Repeat("x", 100_000)
	r := run(t, editTool{}, env, map[string]any{
		"path": "big.json", "old_string": "\"old\"", "new_string": "\"" + big + "\"",
	})
	if r.IsError {
		t.Fatalf("edit failed: %s", r.Content)
	}
	if len(r.Content) > editMaxOutput {
		t.Fatalf("model-facing edit content is %d bytes, want <= %d", len(r.Content), editMaxOutput)
	}
	if !strings.Contains(r.Content, "changed lines ") {
		t.Fatalf("content lost the changed-lines summary: %q", r.Content[:min(len(r.Content), 200)])
	}
	files, err := filepath.Glob(filepath.Join(env.SpillDir, "edit-*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatalf("spill files = %v (err %v), want one edit-*.txt", files, err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), big) {
		t.Fatalf("spill file does not contain the full diff (%d bytes)", len(b))
	}
}

// Regression test for L-5: replace_all with multiple matches on one line (or
// overlapping line spans) must emit a single merged hunk with accurate counts.
func TestEditReplaceAllSameLineMergesHunk(t *testing.T) {
	env, root := testEnv(t)
	p := filepath.Join(root, "multi.txt")
	os.WriteFile(p, []byte("foo bar foo\nbaz\n"), 0o644)
	run(t, readTool{}, env, map[string]any{"path": "multi.txt"})
	r := run(t, editTool{}, env, map[string]any{
		"path": "multi.txt", "old_string": "foo", "new_string": "qux", "replace_all": true,
	})
	if r.IsError {
		t.Fatalf("edit failed: %s", r.Content)
	}
	if r.Summary != "multi.txt [+1 −1]" {
		t.Fatalf("summary = %q, want [+1 −1]", r.Summary)
	}
	if strings.Count(r.Detail, "@@") != 2 { // one hunk header = two @@ delimiters
		t.Fatalf("expected 1 merged hunk, got diff:\n%s", r.Detail)
	}
	if !strings.Contains(r.Detail, "-foo bar foo\n+qux bar qux\n") {
		t.Fatalf("unexpected diff:\n%s", r.Detail)
	}
	if !strings.Contains(r.Content, "changed lines 1-1;") {
		t.Fatalf("unexpected range in content:\n%s", r.Content)
	}
}

// TestEditFuzzyTabSpaceReindent: fuzzy matching between a spaces-written
// old_string and a tab-indented file (and the reverse) keeps the file's own
// indent style instead of emitting a mixed "\t    " prefix.
func TestEditFuzzyTabSpaceReindent(t *testing.T) {
	tabsIn := "func f() {\n\tif a {\n\t\tb()\n\t}\n}\n"
	got := mustApply(t, tabsIn, "    if a {\n        b()\n    }", "    if a {\n        c()\n        d()\n    }", false)
	want := "func f() {\n\tif a {\n\t\tc()\n\t\td()\n\t}\n}\n"
	if got != want {
		t.Fatalf("spaces old_string in tab file:\n got %q\nwant %q", got, want)
	}
	spacesIn := "class A:\n    def f(self):\n        return 1\n"
	got = mustApply(t, spacesIn, "\tdef f(self):\n\t\treturn 1", "\tdef f(self):\n\t\treturn 2", false)
	want = "class A:\n    def f(self):\n        return 2\n"
	if got != want {
		t.Fatalf("tab old_string in space file:\n got %q\nwant %q", got, want)
	}
}

// TestEditFuzzyReindentUnits: fuzzy re-indentation translates levels using
// each side's inferred indent unit (2-space old in a tab file, tab old in a
// 2-space file) and does not let a stray tab-prefixed raw-string line flip a
// space-indented file to tabs.
func TestEditFuzzyReindentUnits(t *testing.T) {
	t.Run("2-space old_string in tab file", func(t *testing.T) {
		file := "func f() {\n\tif a {\n\t\tb()\n\t}\n}\n"
		got := mustApply(t, file, "  if a {\n    b()\n  }", "  if a {\n    c()\n  }", false)
		want := "func f() {\n\tif a {\n\t\tc()\n\t}\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	t.Run("tab old_string in 2-space file", func(t *testing.T) {
		file := "func f() {\n  if a {\n    b()\n  }\n}\n"
		got := mustApply(t, file, "\tif a {\n\t\tb()\n\t}", "\tif a {\n\t\tc()\n\t}", false)
		want := "func f() {\n  if a {\n    c()\n  }\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	t.Run("stray tab line in space file", func(t *testing.T) {
		file := "const s = `\n\traw tabbed line\n`\nfunc f() {\n  if a {\n    b()\n  }\n}\n"
		got := mustApply(t, file, "  if a {\n    b()\n  }", "  if a {\n    c()\n  }", false)
		want := "const s = `\n\traw tabbed line\n`\nfunc f() {\n  if a {\n    c()\n  }\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	// A block comment's 1-space `*` alignment must not collapse the inferred
	// unit to 1 and multiply tabs (or emit 3-space indents in a 2-space file).
	t.Run("block comment in 4-space old in tab file", func(t *testing.T) {
		file := "func f() {\n\tif a {\n\t\t/*\n\t\t * doc\n\t\t */\n\t\tb()\n\t}\n}\n"
		got := mustApply(t, file,
			"    if a {\n        /*\n         * doc\n         */\n        b()\n    }",
			"    if a {\n        /*\n         * doc\n         */\n        c()\n    }", false)
		want := "func f() {\n\tif a {\n\t\t/*\n\t\t * doc\n\t\t */\n\t\tc()\n\t}\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	t.Run("JSDoc block in tab old in 2-space file", func(t *testing.T) {
		file := "/**\n * doc\n */\nfunction f() {\n  if (a) {\n    /**\n     * doc\n     */\n    b()\n  }\n}\n"
		got := mustApply(t, file,
			"\tif (a) {\n\t\t/**\n\t\t * doc\n\t\t */\n\t\tb()\n\t}",
			"\tif (a) {\n\t\t/**\n\t\t * doc\n\t\t */\n\t\tc()\n\t}", false)
		want := "/**\n * doc\n */\nfunction f() {\n  if (a) {\n    /**\n     * doc\n     */\n    c()\n  }\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	t.Run("uniform 6-space block in 2-space file", func(t *testing.T) {
		file := "function f() {\n  if (a) {\n    if (b) {\n      doOne();\n      doTwo();\n    }\n  }\n}\n"
		got := mustApply(t, file, "doOne();\ndoTwo();", "if (c) {\n  doOne();\n  doTwo();\n}", false)
		want := "function f() {\n  if (a) {\n    if (b) {\n      if (c) {\n        doOne();\n        doTwo();\n      }\n    }\n  }\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	t.Run("uniform 8-space block in 4-space file", func(t *testing.T) {
		file := "class A:\n    def f(self):\n        doOne()\n        doTwo()\n"
		got := mustApply(t, file, "doOne()\ndoTwo()", "if ok:\n    doOne()\n    doTwo()", false)
		want := "class A:\n    def f(self):\n        if ok:\n            doOne()\n            doTwo()\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	t.Run("aligned block comment in tab file", func(t *testing.T) {
		file := "func f() {\n\t/*\n\t * old\n\t * keep\n\t */\n}\n"
		got := mustApply(t, file,
			"     * old\n     * keep\n    */",
			"     * new\n     * keep\n    */", false)
		want := "func f() {\n\t/*\n\t * new\n\t * keep\n\t*/\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
	t.Run("aligned block comment dedent in tab file", func(t *testing.T) {
		file := "func f() {\n\t/*\n\t * old\n\t * keep\n\t */\n}\n"
		got := mustApply(t, file,
			"     * old\n     * keep\n    */",
			"     * new\n     * keep\n*/", false)
		want := "func f() {\n\t/*\n\t * new\n\t * keep\n*/\n}\n"
		if got != want {
			t.Fatalf("got %q\nwant %q", got, want)
		}
	})
}

// TestEditNearestLineHint: a missed old_string names the closest matching
// line and a targeted re-read offset; four or more candidate lines give no
// hint instead of a wrong one.
func TestEditNearestLineHint(t *testing.T) {
	in := "package x\n\nfunc Totals() int {\n\treturn 1\n}\n"
	e := applyErr(t, in, "func Totals() int {\n\treturn 2\n}", "x", false)
	if !strings.Contains(e, "closest line match near line(s) 3") || !strings.Contains(e, "offset=1") {
		t.Fatalf("nearest-line hint missing: %s", e)
	}
	many := ""
	for range 4 {
		many += "value = compute()\n"
	}
	e = applyErr(t, many, "value = compute()\nmissing = 1\n", "x", false)
	if strings.Contains(e, "closest line match") {
		t.Fatalf("four matches must not produce a hint: %s", e)
	}
	// A drifted first line falls through to a later candidate and offsets
	// the hint by that candidate's own index inside old_string.
	var lines []string
	for range 50 {
		lines = append(lines, "// filler")
	}
	lines[39] = "return value"
	e = applyErr(t, strings.Join(lines, "\n")+"\n",
		"missing header line\nmissing middle line\nreturn value", "x", false)
	if !strings.Contains(e, "closest line match near line(s) 40") || !strings.Contains(e, "offset=35") {
		t.Fatalf("drifted first line must fall through to a later candidate: %s", e)
	}
}

// formatDiffWithContext narrows context and clips long unchanged context
// lines only; changed (-/+) lines always stay whole. formatDiff keeps the
// 2-line / unclipped default.
func TestFormatDiffWithContext(t *testing.T) {
	longBefore := strings.Repeat("p", 200)
	longOld := strings.Repeat("o", 200)
	longNew := strings.Repeat("n", 200)
	longAfter := strings.Repeat("q", 200)
	orig := []string{"top", longBefore, longOld, longAfter, "bottom"}
	h := []hunk{{Line: 3, Old: []string{longOld}, New: []string{longNew}}}

	full := formatDiff("f.go", orig, nil, h)
	if !strings.Contains(full, " "+longBefore) || !strings.Contains(full, " "+longAfter) {
		t.Fatalf("default diff must keep full 2-line context:\n%s", full)
	}

	compact := formatDiffWithContext("f.go", orig, nil, h, 1, 160)
	if strings.Contains(compact, longBefore) || strings.Contains(compact, longAfter) {
		t.Fatalf("1-line context must drop the 2nd context lines:\n%s", compact)
	}
	// With 1 line of context the before/after are the long lines themselves;
	// they are clipped with an ellipsis.
	if !strings.Contains(compact, " "+strings.Repeat("p", 160)+"…") || !strings.Contains(compact, " "+strings.Repeat("q", 160)+"…") {
		t.Fatalf("long context lines must be clipped at 160 runes:\n%s", compact)
	}
	if !strings.Contains(compact, "-"+longOld) || !strings.Contains(compact, "+"+longNew) {
		t.Fatalf("changed lines must never be clipped:\n%s", compact)
	}
	if strings.Contains(compact, " "+longBefore) || strings.Contains(compact, " "+longAfter) {
		t.Fatalf("plain context kept beyond the cap:\n%s", compact)
	}
	// Header line counts match the clipped render: no phantom byte changes.
	if !strings.HasPrefix(compact, "--- f.go\n+++ f.go\n@@ -2,3 +2,3 @@\n") {
		t.Fatalf("compact header:\n%s", compact)
	}
}
