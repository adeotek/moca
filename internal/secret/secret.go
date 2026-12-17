// Package secret recognises credential-shaped strings. It is a leaf: it
// imports nothing internal, so the MCP importer and the skill write guard
// share one table (SPECS §2/§11).
package secret

import (
	"regexp"
	"sort"
	"strings"
)

var (
	// secretKey is the key-name table: a config/env/header key that usually
	// carries a credential.
	secretKey = regexp.MustCompile(`(?i)key|token|secret|password|auth`)
	// secretValue anchors a whole value that is a credential.
	secretValue = regexp.MustCompile(`^(?:(?i:Bearer|Basic)[ \t]+\S+|(?:sk-|gh[pousr]_|github_pat_|glpat-|xox[abprs]-|AKIA|ASIA)\S+)`)
	// userinfo matches URL credentials like https://user:token@host/mcp.
	userinfo = regexp.MustCompile(`://[^/@\s:]+:[^/@\s]+@`)
	// passwordKV matches key=value connection-string secrets ("password=…").
	passwordKV = regexp.MustCompile(`(?i)\b(?:password|passwd|pwd)\s*=\s*\S+`)
	// prefixToken and schemeToken split tokenish so a word ending in
	// "bearer"/"basic" (e.g. "nonbasic ghp_...") can never swallow a following
	// prefixed token and get discarded by wordStart.
	prefixToken = regexp.MustCompile(`(?:sk-|gh[pousr]_|github_pat_|glpat-|xox[abprs]-|AKIA|ASIA)[A-Za-z0-9_-]{8,}`)
	schemeToken = regexp.MustCompile(`(?i)\b(?:Bearer|Basic)[ \t]+\S{8,}`)
	// tokenish matches credential-shaped tokens anywhere in a value, with a
	// length floor so benign strings ("sk-1") do not trip it: the same
	// prefixes as secretValue plus scheme-style header values.
	tokenish = regexp.MustCompile(`(?:(?:sk-|gh[pousr]_|github_pat_|glpat-|xox[abprs]-|AKIA|ASIA)[A-Za-z0-9_-]{8,}|(?i)\b(?:Bearer|Basic)[ \t]+\S{8,})`)
)

// Match's skill-only patterns: shapes the importer never needed to know.
var (
	pemKey   = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	pemEndRe = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	jwtRe    = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{6,}\.eyJ[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}`)
	stripeRe = regexp.MustCompile(`(?:sk|rk)_live_[A-Za-z0-9]{8,}`)
	googleRe = regexp.MustCompile(`AIza[A-Za-z0-9_-]{20,}`)
	npmRe    = regexp.MustCompile(`npm_[A-Za-z0-9]{20,}`)
	pypiRe   = regexp.MustCompile(`pypi-[A-Za-z0-9_-]{20,}`)
	slackRe  = regexp.MustCompile(`xoxe-[A-Za-z0-9-]{8,}`)
	webhook  = regexp.MustCompile(`hooks\.slack\.com/services/[A-Za-z0-9/]+`)
)

// varName matches a bare environment-variable name.
var varName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Value reports whether s is a credential value — a whole-string anchor:
// the importer's `secretValue` regex, moved verbatim. No length floor:
// Value("sk-1") is true (the importer only applies it to env/header values).
func Value(s string) bool { return secretValue.MatchString(s) }

// Tokenish reports whether s contains a credential-shaped token anywhere —
// the importer's `tokenish`, moved verbatim (its 8-char floor keeps "sk-1" out).
func Tokenish(s string) bool { return tokenish.MatchString(s) }

// Key reports whether a config/env key name is credential-bearing — the
// importer's `secretKey`, moved verbatim. Deliberately broad: "authorization"
// is (correctly) true, and so is "monkey" (a known, pinned false positive).
func Key(name string) bool { return secretKey.MatchString(name) }

// Userinfo reports URL credentials (scheme://user:secret@host) — the
// importer's `userinfo`, moved verbatim.
func Userinfo(s string) bool { return userinfo.MatchString(s) }

// Embedded reports a credential inside free text: Userinfo, Tokenish, or a
// password=… pair (`passwordKV`, moved verbatim) — the importer's
// `embeddedSecret`, moved here whole.
func Embedded(s string) bool {
	return userinfo.MatchString(s) || tokenish.MatchString(s) || passwordKV.MatchString(s)
}

// Match is the skill guard's scanner: Embedded's three classes plus
// skill-only patterns — PEM private-key blocks, JWTs (three eyJ segments),
// Stripe sk_live_/rk_live_, Google AIza…, npm npm_…, PyPI pypi-…, Slack
// xoxe-… and hooks.slack.com/services/… — with one exclusion the importer
// must never learn: a matched value that is only a variable reference
// (`${VAR}`, `$VAR`, `env:VAR`, `$env:VAR`, `%VAR%`, optionally closed by a
// quote or backtick) is not a credential (H10) — nor is URL userinfo whose
// password part is such a reference, nor a Bearer/Basic match whose value is
// a plain word (schemeProse). ok is false for none.
// The token classes are prefix-shaped (sk-, ghp_, AIza, npm_, …) and must
// start a word: unanchored, `sk-` matches inside prose — "task-scheduler",
// "risk-assessment" — and a skill naming a hyphenated target would be refused
// as a credential. The importer's Tokenish stays unanchored (moved verbatim).
// The refusal quotes the class.
func Match(s string) (class string, ok bool) {
	for _, c := range matchClasses {
		for _, loc := range c.re.FindAllStringIndex(s, -1) {
			if c.wordStart && loc[0] > 0 && wordChar(s[loc[0]-1]) {
				continue // the prefix sits inside a longer word
			}
			m := s[loc[0]:loc[1]]
			if onlyVarRefFor(c.re, m) {
				continue
			}
			if c.re == userinfo && onlyVarRefFor(nil, userinfoSecret(m)) {
				continue // scheme://user:${PASS}@host names the variable, not the secret
			}
			if c.re == schemeToken && schemeProse(m) {
				continue // "Basic validation …" is prose, not a scheme credential
			}
			return c.name, true
		}
	}
	return "", false
}

// RedactSpans replaces every recognised credential span in text with
// "[redacted:<class>]" and reports how many spans it replaced. It is the
// display trace's value-span policy: the same recognition classes and the same
// exclusions as Match (variable references, prose schemes, prefixes inside a
// word), but it walks the whole string instead of stopping at the first hit and
// returns offsets rather than a class name.
//
// A span that overlaps one already replaced is one replacement, not two: the
// earlier (and, at the same start, wider) span wins, so "://user:pw@" and a
// token inside it never produce two markers for one secret.
func RedactSpans(text string) (string, int) {
	if text == "" {
		return text, 0
	}
	type span struct {
		start, end int
		class      string
	}
	var spans []span
	for _, c := range matchClasses {
		for _, loc := range c.re.FindAllStringIndex(text, -1) {
			if c.wordStart && loc[0] > 0 && wordChar(text[loc[0]-1]) {
				continue // the prefix sits inside a longer word
			}
			m := text[loc[0]:loc[1]]
			if onlyVarRefFor(c.re, m) {
				continue
			}
			if c.re == userinfo && onlyVarRefFor(nil, userinfoSecret(m)) {
				continue
			}
			if c.re == schemeToken && schemeProse(m) {
				continue
			}
			end := loc[1]
			if c.re == pemKey {
				end = extendPEMSpan(text, loc[0], end)
			}
			spans = append(spans, span{loc[0], end, c.name})
		}
	}
	if len(spans) == 0 {
		return text, 0
	}
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end > spans[j].end
	})
	merged := spans[:0]
	for _, s := range spans {
		if len(merged) > 0 && s.start < merged[len(merged)-1].end {
			if s.end > merged[len(merged)-1].end {
				merged[len(merged)-1].end = s.end
			}
			continue
		}
		merged = append(merged, s)
	}
	var b strings.Builder
	pos := 0
	for _, s := range merged {
		b.WriteString(text[pos:s.start])
		b.WriteString("[redacted:")
		b.WriteString(s.class)
		b.WriteString("]")
		pos = s.end
	}
	b.WriteString(text[pos:])
	return b.String(), len(merged)
}

// matchClasses is Match's table, built once.
var matchClasses = []struct {
	name      string
	re        *regexp.Regexp
	wordStart bool // the match must not continue a word (prefix-shaped tokens)
}{
	{"URL credentials", userinfo, false},
	{"credential token", prefixToken, true},
	{"credential token", schemeToken, false},
	{"password", passwordKV, false},
	{"private key", pemKey, false},
	{"JWT", jwtRe, true},
	{"Stripe key", stripeRe, true},
	{"Google API key", googleRe, true},
	{"npm token", npmRe, true},
	{"PyPI token", pypiRe, true},
	{"Slack token", slackRe, true},
	{"Slack webhook", webhook, false},
}

// userinfoSecret is the secret part of a userinfo match ("://user:pw@" → "pw").
// The user part cannot hold a ':' (userinfo excludes it), so the first one
// splits — the secret may itself contain one ($env:PASS).
func userinfoSecret(m string) string {
	_, pw, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(m, "://"), "@"), ":")
	return pw
}

// schemeProse reports a Bearer/Basic match whose value is an ordinary word
// ("Basic validation", "Bearer authentication-free"): a real scheme credential
// is base64 or a random token — it carries a digit, non-word/non-hyphen symbol
// (+, /, =, _, ., :, etc.), mixed case past its first letter, or all-uppercase
// key characters. A prefix token after the scheme ("Bearer sk-…") is never prose.
func schemeProse(m string) bool {
	f := strings.Fields(m)
	if len(f) != 2 || (!strings.EqualFold(f[0], "Bearer") && !strings.EqualFold(f[0], "Basic")) || prefixToken.MatchString(f[1]) {
		return false
	}
	tok := strings.TrimRight(f[1], ".,;:!?)")
	if tok == "" {
		return true
	}
	upper, lower, allUpper := false, false, true
	for i, c := range tok {
		switch {
		case c >= 'A' && c <= 'Z':
			upper = upper || i > 0
		case c >= 'a' && c <= 'z':
			lower = true
			allUpper = false
		case c == '-':
			allUpper = false
		default:
			// Digits, +/=, underscores, dots, colons, etc.: credential, not prose.
			return false
		}
	}
	if allUpper {
		return false // all-uppercase token (e.g. Bearer ABCDEFGHIJKLMNOP)
	}
	return !(upper && lower)
}

// extendPEMSpan extends a matched -----BEGIN ... PRIVATE KEY----- header
// through its matching -----END ...----- footer when present before any next
// BEGIN header, or — for truncated/unclosed PEM/PGP blocks — through all
// subsequent armor header and base64 body lines so key material never leaks.
func extendPEMSpan(s string, _, hdrEnd int) int {
	rest := s[hdrEnd:]
	nextBegin := len(rest)
	if loc := pemKey.FindStringIndex(rest); loc != nil {
		nextBegin = loc[0]
	}
	if loc := pemEndRe.FindStringIndex(rest[:nextBegin]); loc != nil {
		return hdrEnd + loc[1]
	}
	// Truncated block without END footer: consume subsequent armor header lines
	// and base64-shaped lines (supporting both real newlines and literal `\n`).
	pos := hdrEnd
	// A non-standard/truncated PEM can put its first body line immediately after
	// the header without a separator; consume the remainder of that line too.
	if pos < len(s) && s[pos] != '\n' && s[pos] != '\r' && !strings.HasPrefix(s[pos:], `\n`) {
		for pos < len(s) && s[pos] != '\n' && s[pos] != '\r' && !strings.HasPrefix(s[pos:], `\n`) {
			pos++
		}
		if pos == len(s) {
			return pos
		}
	}
	for pos < len(s) {
		var sepLen int
		switch {
		case strings.HasPrefix(s[pos:], "\r\n"):
			sepLen = 2
		case s[pos] == '\n':
			sepLen = 1
		case strings.HasPrefix(s[pos:], `\n`):
			sepLen = 2
		default:
			return pos
		}
		lineStart := pos + sepLen
		lineEnd := lineStart
		for lineEnd < len(s) {
			if s[lineEnd] == '\n' || s[lineEnd] == '\r' || strings.HasPrefix(s[lineEnd:], `\n`) {
				break
			}
			lineEnd++
		}
		line := strings.TrimSpace(s[lineStart:lineEnd])
		if line == "" {
			// Blank line (e.g. PGP armor separator) — only consume if another
			// PEM/base64 line follows.
			pos = lineEnd
			continue
		}
		if isPEMBodyLine(line) || (isPEMBase64(line) && pemOnlySeparators(s[lineEnd:])) {
			pos = lineEnd
			continue
		}
		break
	}
	return pos
}

// pemOnlySeparators reports whether rest contains only line separators and
// whitespace: a short base64 fragment at the very end of an unclosed PEM is
// still key material, while a short word followed by prose is not.
func pemOnlySeparators(rest string) bool {
	for len(rest) > 0 {
		switch {
		case strings.HasPrefix(rest, "\r\n"):
			rest = rest[2:]
		case rest[0] == '\n' || rest[0] == '\r':
			rest = rest[1:]
		case strings.HasPrefix(rest, `\n`):
			rest = rest[2:]
		default:
			return strings.TrimSpace(rest) == ""
		}
	}
	return true
}

func isPEMBase64(line string) bool {
	if line == "" {
		return false
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		ok := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '+' || c == '/' || c == '=' || c == '.' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func isPEMBodyLine(line string) bool {
	if strings.HasPrefix(line, "-----BEGIN ") {
		return false
	}
	// PEM/PGP armor headers like "Proc-Type: 4,ENCRYPTED", "Version: GnuPG".
	for _, hdr := range []string{"Proc-Type:", "DEK-Info:", "Version:", "Comment:", "Hash:", "Charset:"} {
		if strings.HasPrefix(line, hdr) {
			return true
		}
	}
	// Base64 / PGP armor body line: no whitespace, only base64 chars (or PGP checksum `=...`).
	if len(line) < 4 {
		return false
	}
	return isPEMBase64(line)
}

// wordChar is an ASCII letter or digit: what a token prefix must not follow.
func wordChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// onlyVarRefFor reports whether a matched value is nothing but an environment
// variable reference — a skill may name the variable a secret lives in. Only
// passwordKV splits on '=' (verifying the key name) so a literal credential
// containing '=' before a variable name (e.g. "Bearer real_secret=$FOO") is
// never mistaken for a pure variable reference.
func onlyVarRefFor(re *regexp.Regexp, m string) bool {
	s := strings.TrimSpace(m)
	s = strings.Trim(s, "\"'`")
	if re == schemeToken || re == tokenish {
		if f := strings.Fields(s); len(f) == 2 && (strings.EqualFold(f[0], "bearer") || strings.EqualFold(f[0], "basic")) {
			s = f[1]
		}
	} else if re == passwordKV {
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return false
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if k != "password" && k != "passwd" && k != "pwd" {
			return false
		}
		s = strings.TrimSpace(v)
	}
	s = strings.Trim(s, "\"'`")
	var name string
	switch {
	case strings.HasPrefix(s, "${") && strings.HasSuffix(s, "}"):
		name = s[2 : len(s)-1]
	case strings.HasPrefix(s, "$env:"):
		name = strings.TrimPrefix(s, "$env:")
	case strings.HasPrefix(s, "env:"):
		name = strings.TrimPrefix(s, "env:")
	case len(s) >= 3 && strings.HasPrefix(s, "%") && strings.HasSuffix(s, "%"):
		name = s[1 : len(s)-1]
	case strings.HasPrefix(s, "$"):
		name = s[1:]
	default:
		// A bare word is a value, not a reference ("password=hunter2").
		return false
	}
	return varName.MatchString(name)
}
