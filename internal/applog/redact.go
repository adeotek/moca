package applog

import (
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/secret"
)

// errMax caps error text (vendor errors can echo request details).
const errMax = 500

var secretWords = map[string]bool{"key": true, "apikey": true, "token": true, "secret": true,
	"password": true, "authorization": true, "cookie": true}

// urlTokenRe finds scheme://... URLs embedded in log strings or error messages
// (including *url.Error) so userinfo, query parameters and fragments can be
// stripped even when the caller logged a plain string or an error. Closing
// brackets/parentheses are part of the match: an IPv6 literal (`[::1]`) and a
// parenthesised path must not cut the match before a query string.
var urlTokenRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)

// replaceAttr is the handler's safety net. The policy is metadata-only call
// sites; this catches mistakes: secret-named attributes, URLs carrying
// credentials or queries (whether *url.URL, string, or inside errors),
// embedded credentials, and unbounded error text.
func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if isSecretKey(groups, a.Key) {
		return slog.String(a.Key, "[redacted]")
	}
	switch a.Value.Kind() {
	case slog.KindString:
		s := a.Value.String()
		if cleaned := scrubText(s); cleaned != s {
			return slog.String(a.Key, cleaned)
		}
		return a
	case slog.KindAny:
		switch v := a.Value.Any().(type) {
		case *url.URL:
			if v != nil {
				return slog.String(a.Key, safeURL(v))
			}
		case url.URL:
			return slog.String(a.Key, safeURL(&v))
		case error:
			return slog.String(a.Key, cutString(scrubText(v.Error()), errMax))
		}
	}
	return a
}

// isSecretKey matches whole segments of the key and its groups, so
// "tokens_before" stays readable while "api_key", "oauthToken" and "APIToken"
// do not.
func isSecretKey(groups []string, key string) bool {
	for _, part := range append(slices.Clone(groups), key) {
		for _, seg := range segments(part) {
			if secretWords[seg] {
				return true
			}
		}
	}
	return false
}

// segments splits a key on '_', '-', '.', lower/digit→upper, and
// upper→upper+lower acronym boundaries, lower-cased:
// "oauthToken" → oauth, token; "APIKey" → api, key; "OAuthAPIKey" → o, auth, api, key.
func segments(s string) []string {
	rs := []rune(s)
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for i, r := range rs {
		if r == '_' || r == '-' || r == '.' {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := rs[i-1]
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

// scrubText strips userinfo, queries and fragments from embedded URLs and
// redacts recognised credential spans.
func scrubText(s string) string {
	if strings.Contains(s, "://") {
		s = urlTokenRe.ReplaceAllStringFunc(s, func(raw string) string {
			trimmed := raw
			for {
				next := strings.TrimRight(trimmed, ".,;:")
				for strings.HasSuffix(next, ")") && strings.Count(next, ")") > strings.Count(next, "(") {
					next = next[:len(next)-1]
				}
				if next == trimmed {
					break
				}
				trimmed = next
			}
			suffix := raw[len(trimmed):]
			if u, err := url.Parse(trimmed); err == nil && u.Scheme != "" && u.Host != "" {
				return safeURL(u) + suffix
			}
			// A URL url.Parse refuses (invalid percent escape, odd IPv6 form)
			// still must not log its credentials or query: scrub it textually.
			return scrubRawURL(trimmed) + suffix
		})
	}
	s, _ = secret.RedactSpans(s)
	return s
}

// scrubRawURL is the fail-closed scrub for a URL the parser refused: keep
// scheme://host and a queryless/fragmentless path, but drop any userinfo and
// everything from the first '?' or '#'.
func scrubRawURL(raw string) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	i := strings.Index(raw, "://")
	if i < 0 {
		return "[redacted:url]"
	}
	scheme, rest := raw[:i], raw[i+3:]
	end := strings.IndexByte(rest, '/')
	if end < 0 {
		end = len(rest)
	}
	authority, path := rest[:end], rest[end:]
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		authority = authority[at+1:]
	}
	if authority == "" {
		authority = "[redacted]"
	}
	return scheme + "://" + authority + path
}

// safeURL keeps scheme, host and path: no userinfo, query or fragment.
func safeURL(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}

// cutString trims s to at most max bytes on a rune boundary.
func cutString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
