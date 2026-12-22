package tools

import (
	"regexp"
	"testing"
)

func TestIgnore(t *testing.T) {
	rules := parseIgnore("", []byte("# comment\n*.log\n/build\nnode_modules/\n!keep.log\ndocs/**/*.tmp\n\\#hash\n{a,b}.ts\n"))
	sub := parseIgnore("pkg", []byte("gen.go\n"))
	all := append(rules, sub...)
	cases := []struct {
		rel  string
		dir  bool
		want bool
	}{
		{"a.log", false, true}, {"x/y/a.log", false, true}, {"keep.log", false, false},
		{"build", true, true}, {"x/build", true, false},
		{"node_modules", true, true}, {"a/node_modules", true, true}, {"node_modules", false, false},
		{"docs/a/b/c.tmp", false, true}, {"docs/c.tmp", false, true}, {"other/c.tmp", false, false},
		{"#hash", false, true},
		// gitignore braces are literal, not alternation.
		{"{a,b}.ts", false, true}, {"a.ts", false, false}, {"b.ts", false, false},
		{"pkg/gen.go", false, true}, {"pkg/deep/gen.go", false, true}, {"gen.go", false, false},
	}
	for _, c := range cases {
		if got := ignored(all, c.rel, c.dir); got != c.want {
			t.Errorf("ignored(%q, dir=%v) = %v, want %v", c.rel, c.dir, got, c.want)
		}
	}
}

// TestSearchGlobBracesWithClassesAndEscapes: brace alternation splits only
// on top-level commas — a comma or brace inside a character class and an
// escaped comma or brace in an alternative stay within that alternative.
func TestSearchGlobBracesWithClassesAndEscapes(t *testing.T) {
	cases := []struct {
		glob  string
		match []string
		miss  []string
	}{
		{`*.{[a,b],c}`, []string{"x.a", "x.b", "x.,", "x.c"}, []string{"x.d"}},
		{`{[}],a}`, []string{"}", "a"}, []string{"b"}},
		{`{[a{b],c}`, []string{"{", "c"}, []string{"x"}},
		{`{a\,b,c}`, []string{"a,b", "c"}, []string{"a\\b", "ab"}},
		{`{a\}b,c}`, []string{"a}b", "c"}, []string{"a"}},
	}
	for _, c := range cases {
		expr, err := searchGlobToRegexp(c.glob)
		if err != nil {
			t.Fatalf("searchGlobToRegexp(%q): %v", c.glob, err)
		}
		re, err := regexp.Compile("^" + expr + "$")
		if err != nil {
			t.Fatalf("compile(%q) = %q: %v", c.glob, expr, err)
		}
		for _, s := range c.match {
			if !re.MatchString(s) {
				t.Errorf("%q -> %q must match %q", c.glob, expr, s)
			}
		}
		for _, s := range c.miss {
			if re.MatchString(s) {
				t.Errorf("%q -> %q must not match %q", c.glob, expr, s)
			}
		}
	}
}
