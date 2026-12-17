package permissions

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

// Word is one argv word of a simple command as the analyser sees it:
// Literal=false when its runtime value cannot be known (expansions, globs).
type Word struct {
	Text    string
	Literal bool
}

// Rule is one permissions pattern (SPECS §11): words separated by spaces; a
// standalone * matches zero or more words, a * inside a word any run of
// characters in that word. One word without * is a command-name rule
// (`rtk` ≡ `rtk *`).
type Rule struct {
	Src   string
	words []string
}

func ParseRule(s string) (Rule, error) {
	raw := strings.Fields(s)
	if len(raw) == 0 {
		return Rule{}, errors.New("empty permissions rule")
	}
	// Consecutive standalone * words are equivalent to one; collapsing them
	// bounds the backtracking in matchWords.
	ws := make([]string, 0, len(raw))
	for _, w := range raw {
		if w == "*" && len(ws) > 0 && ws[len(ws)-1] == "*" {
			continue
		}
		ws = append(ws, w)
	}
	if len(ws) == 1 && ws[0] != "*" {
		ws = append(ws, "*")
	}
	return Rule{Src: s, words: ws}, nil
}

// baseName is the command name of a head word: the last path element, with
// both separators honoured so a Windows-style path is handled on any host.
func baseName(s string) string {
	return filepath.Base(strings.ReplaceAll(s, `\`, "/"))
}

// match reports whether the rule covers cmd. conservative (deny/ask) compares
// the command name case-insensitively after stripping any directory from both
// the head word and the rule's first word, and treats non-literal words as
// possibly matching. Allow compares the head text exactly (so /tmp/x/git does
// not satisfy `git *`) and matches non-literal words only with a standalone *.
// fold relaxes every literal word comparison to case-insensitive (deny, ask and
// allow alike, SPECS §11.0): Windows resolves a cmdlet name case-insensitively, so
// a rule written in either casing matches every spelling.
// `Get-ChildItem` must cover `get-childitem` there (and only there — the fold is
// set from the shell's GOOS, never globally, because Linux paths are exact).
func (r Rule) match(cmd []Word, conservative, fold bool) bool {
	if len(cmd) == 0 {
		return false
	}
	head := cmd[0]
	first := r.words[0]
	if conservative {
		head.Text = strings.ToLower(baseName(head.Text))
		first = strings.ToLower(baseName(first))
	} else if fold {
		head.Text = strings.ToLower(head.Text)
		first = strings.ToLower(first)
	}
	return matchWords(append([]string{first}, r.words[1:]...), append([]Word{head}, cmd[1:]...), conservative, fold)
}

// matchWords matches pattern words against command words. A standalone *
// matches zero or more command words. In conservative mode a non-literal
// command word may expand to zero or more words, so it may be skipped or may
// be matched against a pattern word while staying available for more.
func matchWords(pat []string, ws []Word, conservative, fold bool) bool {
	m := &matcher{pat: pat, ws: ws, conservative: conservative, fold: fold}
	m.memo = make([]uint8, (len(pat)+1)*(len(ws)+1))
	return m.match(0, 0)
}

// matcher memoises matchWords on (pattern index, command-word index). Every
// call leaves the same state space, so each state is evaluated at most once
// and matching is polynomial in len(pat)*len(ws)^2 instead of exponential in
// the number of stars and non-literal words.
type matcher struct {
	pat          []string
	ws           []Word
	conservative bool
	fold         bool    // allow arm on Windows: literal words compare case-insensitively
	memo         []uint8 // 0 unknown, 1 false, 2 true
}

func (m *matcher) match(pi, wi int) bool {
	idx := pi*(len(m.ws)+1) + wi
	if v := m.memo[idx]; v != 0 {
		return v == 2
	}
	res := m.step(pi, wi)
	if res {
		m.memo[idx] = 2
	} else {
		m.memo[idx] = 1
	}
	return res
}

func (m *matcher) step(pi, wi int) bool {
	pat, ws := m.pat[pi:], m.ws[wi:]
	if len(pat) == 0 {
		if len(ws) == 0 {
			return true
		}
		// Only a possibly-empty expansion can remain past an exhausted pattern.
		return m.conservative && !ws[0].Literal && m.match(pi, wi+1)
	}
	if pat[0] == "*" {
		for i := 0; i <= len(ws); i++ {
			if m.match(pi+1, wi+i) {
				return true
			}
		}
		return false
	}
	if len(ws) == 0 {
		return false
	}
	if ws[0].Literal {
		// A word the user quoted is also its value: `git "push" origin` must
		// match a `git push *` rule, and the deny direction matters more than
		// the allow one. Both spellings are tried against the same remainder,
		// each folded when the shell is Windows.
		p := pat[0]
		if m.fold {
			p = strings.ToLower(p)
		}
		for _, t := range textForms(ws[0].Text) {
			if m.fold {
				t = strings.ToLower(t)
			}
			if globWord(p, t) && m.match(pi+1, wi+1) {
				return true
			}
		}
		return false
	}
	if !m.conservative {
		return false
	}
	// Expands to nothing, or its first expanded word matches pat[0] and it may
	// expand to further words.
	return m.match(pi, wi+1) || m.match(pi+1, wi)
}

// globWord matches one word against a pattern where only * is special.
func globWord(p, s string) bool {
	parts := strings.Split(p, "*")
	if len(parts) == 1 {
		return p == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for _, mid := range parts[1 : len(parts)-1] {
		i := strings.Index(s, mid)
		if i < 0 {
			return false
		}
		s = s[i+len(mid):]
	}
	return strings.HasSuffix(s, parts[len(parts)-1])
}

type Decision int

const (
	NoMatch Decision = iota
	Allow
	Ask
	Deny
)

type RuleSet struct {
	Name             string
	Allow, Ask, Deny []Rule
}

func ParseRuleSet(name string, allow, ask, deny []string) (RuleSet, error) {
	rs := RuleSet{Name: name}
	for _, l := range []struct {
		src []string
		dst *[]Rule
		key string
	}{{allow, &rs.Allow, "allow"}, {ask, &rs.Ask, "ask"}, {deny, &rs.Deny, "deny"}} {
		for _, s := range l.src {
			r, err := ParseRule(s)
			if err != nil {
				return RuleSet{}, fmt.Errorf("permissions.%s: %w", l.key, err)
			}
			*l.dst = append(*l.dst, r)
		}
	}
	return rs, nil
}

func (rs RuleSet) decide(ws []Word, fold bool) (Decision, string) {
	for _, r := range rs.Deny {
		if r.match(ws, true, fold) {
			return Deny, r.Src
		}
	}
	for _, r := range rs.Ask {
		if r.match(ws, true, fold) {
			return Ask, r.Src
		}
	}
	for _, r := range rs.Allow {
		if r.match(ws, false, fold) {
			return Allow, r.Src
		}
	}
	return NoMatch, ""
}

// AllowsNamed reports whether the allow rule that decided this command named
// more than the tool itself (`make bootstrap` covers a recipe; a bare `make`
// entry does not). §11's generic-runner check uses it: a bare-name rule covers
// a tool's common forms, not arbitrary code its arguments pick out of the
// repository, and a rule's author who wrote the extra words chose that code
// deliberately.
func (r *Rules) AllowsNamed(ws []Word) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.layers {
		d, _ := l.decide(ws, r.foldAllow)
		if d == NoMatch {
			continue
		}
		if d != Allow {
			return false
		}
		for _, rule := range l.Allow {
			if rule.namesArgs() && rule.match(ws, false, r.foldAllow) {
				return true
			}
		}
		return false
	}
	return false
}

// namesArgs reports whether the rule names words past the command: `make
// bootstrap` does, while `make` and `make *` (the same rule — ParseRule makes
// a one-word rule `make *`) name only the tool.
func (r Rule) namesArgs() bool {
	for _, w := range r.words[1:] {
		if w != "*" {
			return true
		}
	}
	return false
}

// Rules is the layered rule store shared by every Shell view of a session:
// the first layer that matches decides (project before user).
type Rules struct {
	mu     sync.Mutex
	layers []RuleSet
	// foldAllow makes the ALLOW arm compare case-insensitively. It is set once
	// by NewShell from the shell's GOOS (Windows only) — before any Decide.
	foldAllow bool
}

func NewRules(layers ...RuleSet) *Rules {
	if len(layers) == 0 {
		layers = []RuleSet{{Name: "user"}}
	}
	return &Rules{layers: layers}
}

func (r *Rules) Decide(ws []Word) (Decision, string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.layers {
		if d, src := l.decide(ws, r.foldAllow); d != NoMatch {
			return d, l.Name, src
		}
	}
	return NoMatch, "", ""
}

// Learn records an allow-always answer for name in the user layer. name is
// one literal command word; anything else (empty, whitespace, a wildcard) is
// ignored rather than widened into a broader rule.
// SetFoldAllow makes allow rules compare case-insensitively. Called once by
// NewShell when the shell's GOOS is windows; a no-op call afterwards would be a
// bug, so it takes the mutex like every other writer.
func (r *Rules) SetFoldAllow(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.foldAllow = on
}

func (r *Rules) Learn(name string) {
	if name == "" || strings.Contains(name, "*") || strings.IndexFunc(name, unicode.IsSpace) >= 0 {
		return
	}
	rule, err := ParseRule(name)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	last := &r.layers[len(r.layers)-1]
	last.Allow = append(last.Allow, rule)
}

// textForms is a word's spellings as written and with one layer of quotes
// removed: the analyser keeps the quotes in Text (so a quoted `-Path` is not
// read as a parameter) but a rule matches the value, which is what the shell
// passes to the command.
func textForms(t string) []string {
	if u := strings.Trim(t, `"'`); u != t {
		return []string{t, u}
	}
	return []string{t}
}
