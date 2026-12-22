package tools

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

type ignoreRule struct {
	base    string // slash path of the dir holding the ignore file, "" = root
	re      *regexp.Regexp
	neg     bool
	dirOnly bool
}

// parseIgnore implements the gitignore subset rg honours: comments, blank
// lines, ! negation, trailing / (dirs only), leading or inner / (anchored to
// base), * ? [..] and ** globs, and \ escapes for a leading # or !. Braces
// are literal characters, as in gitignore.
func parseIgnore(base string, data []byte) []ignoreRule {
	var rules []ignoreRule
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, " ")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r := ignoreRule{base: base}
		if strings.HasPrefix(line, "!") {
			r.neg, line = true, line[1:]
		} else if strings.HasPrefix(line, `\`) {
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			r.dirOnly, line = true, strings.TrimSuffix(line, "/")
		}
		anchored := strings.Contains(line, "/")
		line = strings.TrimPrefix(line, "/")
		expr := globToRegexp(line)
		if !anchored {
			expr = `(?:.*/)?` + expr
		}
		re, err := regexp.Compile("^" + expr + "$")
		if err != nil {
			continue
		}
		r.re = re
		rules = append(rules, r)
	}
	return rules
}

// globToRegexp translates a gitignore-style glob to RE2 syntax: ** crosses
// directories, * and ? stay within one path segment, [...] is a class, and
// braces are literal characters (gitignore semantics; search uses
// searchGlobToRegexp for {a,b} alternation).
func globToRegexp(g string) string {
	expr, _ := globRegexp(g, false)
	return expr
}

// searchGlobToRegexp is globToRegexp plus single-level brace alternation
// ("*.{ts,tsx}"), returning an error for malformed globs instead of silently
// compiling to a literal or truncated pattern.
func searchGlobToRegexp(g string) (string, error) {
	return globRegexp(g, true)
}

func globRegexp(g string, braces bool) (string, error) {
	var sb strings.Builder
	for i := 0; i < len(g); i++ {
		c := g[i]
		switch {
		case strings.HasPrefix(g[i:], "**/"):
			sb.WriteString(`(?:.*/)?`)
			i += 2
		case strings.HasPrefix(g[i:], "/**") && i+3 == len(g):
			sb.WriteString(`/.*`)
			i += 2
		case strings.HasPrefix(g[i:], "**"):
			sb.WriteString(`.*`)
			i++
		case c == '*':
			sb.WriteString(`[^/]*`)
		case c == '?':
			sb.WriteString(`[^/]`)
		case c == '[':
			end := strings.IndexByte(g[i:], ']')
			if end < 0 {
				if braces {
					return "", fmt.Errorf("unclosed character class in glob %q", g)
				}
				sb.WriteString(`\[`)
				continue
			}
			cls := g[i+1 : i+end]
			if strings.HasPrefix(cls, "!") {
				cls = "^" + cls[1:]
			}
			sb.WriteString("[" + cls + "]")
			i += end
		case c == '{' && braces:
			// Scan the alternation once: `[...]` character classes and
			// backslash escapes hide their commas and braces, so only a
			// top-level comma splits alternatives and only a top-level
			// `}` closes the brace.
			end := -1
			nested := false
			inClass := false
			var commas []int
			for j := i + 1; j < len(g); j++ {
				switch g[j] {
				case '\\':
					j++
				case '[':
					if !inClass {
						inClass = true
					}
				case ']':
					if inClass {
						inClass = false
					}
				case '{':
					if !inClass {
						nested = true
					}
				case '}':
					if !inClass {
						end = j
					}
				case ',':
					if !inClass && !nested {
						commas = append(commas, j)
					}
				}
				if end >= 0 {
					break
				}
			}
			if nested {
				return "", fmt.Errorf("nested brace alternation in glob %q", g)
			}
			if end < 0 {
				return "", fmt.Errorf("unclosed brace alternation in glob %q", g)
			}
			alts := make([]string, 0, len(commas)+1)
			start := i + 1
			for _, at := range commas {
				alts = append(alts, g[start:at])
				start = at + 1
			}
			alts = append(alts, g[start:end])
			if len(alts) < 2 {
				sb.WriteString(`\{`)
				continue
			}
			sb.WriteString("(?:")
			for k, alt := range alts {
				if k > 0 {
					sb.WriteString("|")
				}
				a, err := globRegexp(alt, true)
				if err != nil {
					return "", err
				}
				sb.WriteString(a)
			}
			sb.WriteString(")")
			i = end
		case c == '\\' && i+1 < len(g):
			i++
			sb.WriteString(regexp.QuoteMeta(string(g[i])))
		default:
			sb.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return sb.String(), nil
}

func ignored(rules []ignoreRule, rel string, isDir bool) bool {
	out := false
	for _, r := range rules {
		sub := rel
		if r.base != "" {
			if !strings.HasPrefix(rel, r.base+"/") {
				continue
			}
			sub = rel[len(r.base)+1:]
		}
		if r.dirOnly && !isDir {
			continue
		}
		if r.re.MatchString(sub) {
			out = !r.neg
		}
	}
	return out
}

func joinRel(dir, name string) string {
	if dir == "" || dir == "." {
		return name
	}
	return path.Join(dir, name)
}
