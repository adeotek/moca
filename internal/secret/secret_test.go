package secret

import (
	"strings"
	"testing"
)

func TestTokenish(t *testing.T) {
	yes := []string{
		"sk-abc123xyz", "ghp_abcdefgh", "github_pat_abcdefgh", "glpat-abcdefgh",
		"xoxb-abcdefgh", "AKIAabcdefgh", "Bearer abcdefgh", "Basic abcdefgh",
		"run with «redacted:ghp_abcdefgh» now",
		"Bearer $GITHUB_TOKEN", // pinned false positive: a scheme value matches
	}
	for _, s := range yes {
		if !Tokenish(s) {
			t.Errorf("Tokenish(%q) = false, want true", s)
		}
	}
	no := []string{"sk-1", "monkey", "-race", "https://example.com/x"}
	for _, s := range no {
		if Tokenish(s) {
			t.Errorf("Tokenish(%q) = true, want false", s)
		}
	}
}

func TestValue(t *testing.T) {
	yes := []string{"sk-abc123xyz", "Bearer abcdefgh", "sk-1"}
	for _, s := range yes {
		if !Value(s) {
			t.Errorf("Value(%q) = false, want true", s)
		}
	}
	no := []string{"prefix sk-abc123xyz", "-race"}
	for _, s := range no {
		if Value(s) {
			t.Errorf("Value(%q) = true, want false", s)
		}
	}
}

func TestKey(t *testing.T) {
	yes := []string{"API_KEY", "authorization", "monkey"} // "monkey" is pinned broadness
	for _, s := range yes {
		if !Key(s) {
			t.Errorf("Key(%q) = false, want true", s)
		}
	}
	no := []string{"model", "path"}
	for _, s := range no {
		if Key(s) {
			t.Errorf("Key(%q) = true, want false", s)
		}
	}
}

func TestUserinfo(t *testing.T) {
	if !Userinfo("postgres://user:pass@host") {
		t.Error("Userinfo missed URL credentials")
	}
	if Userinfo("https://example.com/x") {
		t.Error("Userinfo matched a plain URL")
	}
}

func TestEmbedded(t *testing.T) {
	yes := []string{"postgres://user:pass@host", "password=hunter2", "ghp_abcdefgh"}
	for _, s := range yes {
		if !Embedded(s) {
			t.Errorf("Embedded(%q) = false, want true", s)
		}
	}
	no := []string{"https://example.com/x", "-race", "sk-1"}
	for _, s := range no {
		if Embedded(s) {
			t.Errorf("Embedded(%q) = true, want false", s)
		}
	}
}

func TestMatch(t *testing.T) {
	rows := []struct {
		in, class string
	}{
		{"postgres://user:pass@host", "URL credentials"},
		{"ghp_abcdefgh", "credential token"},
		{"password=hunter2", "password"},
		{"-----BEGIN RSA PRIVATE KEY-----", "private key"},
		{"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "JWT"},
		{"sk_live_abcdefgh1234", "Stripe key"},
		{"rk_live_abcdefgh1234", "Stripe key"},
		{"AIzaSyA1234567890abcdefghijklmnopqrstu", "Google API key"},
		{"npm_abcdefghijklmnopqrstuvwxyz", "npm token"},
		{"pypi-abcdefghijklmnopqrstuvwxyz", "PyPI token"},
		{"xoxe-1234567890-abcdef", "Slack token"},
		{"https://hooks.slack.com/services/T000/B000/XXXX", "Slack webhook"},
	}
	for _, r := range rows {
		class, ok := Match(r.in)
		if !ok {
			t.Errorf("Match(%q) = no match, want %q", r.in, r.class)
			continue
		}
		if class != r.class {
			t.Errorf("Match(%q) class = %q, want %q", r.in, class, r.class)
		}
	}
	if class, ok := Match("-race"); ok {
		t.Errorf("Match(-race) = %q, want no match", class)
	}
	// A token prefix inside a longer word is prose, not a credential.
	for _, s := range []string{"run the task-scheduler suite", "the risk-assessment job", "make desk-integration"} {
		if class, ok := Match(s); ok {
			t.Errorf("Match(%q) = %q, want no match (a prefix inside a word)", s, class)
		}
	}
	if class, ok := Match("token: sk-abc123xyz42"); !ok || class != "credential token" {
		t.Errorf("Match(sk-…) at a word start = %q/%v, want credential token", class, ok)
	}
}

func TestMatchIgnoresEnvReferences(t *testing.T) {
	for _, s := range []string{"password=$DB_PASSWORD", "Bearer ${TOKEN}", "env:API_KEY", "%API_KEY%", "$env:API_KEY", "Bearer `env:API_KEY`"} {
		if class, ok := Match(s); ok {
			t.Errorf("Match(%q) = %q, want no match (variable reference)", s, class)
		}
	}
	if class, ok := Match("password=hunter2"); !ok || class != "password" {
		t.Errorf("Match(password=hunter2) = %q/%v, want password/true", class, ok)
	}
	// The user part cannot hold a ':' — the first one after :// splits it, so
	// a $env:VAR password is still a reference.
	for _, s := range []string{"DATABASE_URL=postgres://app:${PGPASSWORD}@localhost/db", "DSN=postgres://app:$env:PGPASS@db/x"} {
		if class, ok := Match(s); ok {
			t.Errorf("Match(%q): URL userinfo naming a variable = %q, want no match", s, class)
		}
	}
	if class, ok := Match("postgres://app:hunter2@localhost/db"); !ok || class != "URL credentials" {
		t.Errorf("URL userinfo with a literal password = %q/%v, want URL credentials", class, ok)
	}
}

// RedactSpans replaces every recognised credential span with the class marker
// and reports how many spans it replaced. The count is the number the display
// tests assert on, so it must count replacements, not bytes or matches per
// class (an overlapping recognition is one replacement).
func TestRedactSpansReplacesEveryRecognisedSpan(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		want  string
		count int
	}{
		{"token and password", "use ghp_abcdefgh then password=hunter2", "use [redacted:credential token] then [redacted:password]", 2},
		{"twice in one string", "A=sk-aaaaaaaa B=sk-aaaaaaaa", "A=[redacted:credential token] B=[redacted:credential token]", 2},
		{"url credentials", "dsn postgres://user:***@host/db", "dsn postgres[redacted:URL credentials]host/db", 1},
		{"overlapping classes are one span", "postgres://user:***@host", "postgres[redacted:URL credentials]host", 1},
		{"private key", "-----BEGIN RSA PRIVATE KEY-----", "[redacted:private key]", 1},
		{"jwt", "eyJhbGciOi.eyJzdWIiOi.sflKxwRJ", "[redacted:JWT]", 1},
		{"slack webhook", "https://hooks.slack.com/services/T0/B0/X0", "https://[redacted:Slack webhook]", 1},
		{"none", "run the task-scheduler suite with make test", "run the task-scheduler suite with make test", 0},
		{"empty", "", "", 0},
	}
	for _, c := range cases {
		got, n := RedactSpans(c.in)
		if got != c.want || n != c.count {
			t.Errorf("%s: RedactSpans(%q) = %q, %d; want %q, %d", c.name, c.in, got, n, c.want, c.count)
		}
	}
}

// The redactor keeps what the recognizer deliberately leaves alone: variable
// references, option names, paths and unrelated arguments stay visible — a
// display copy must not hide the command it is describing.
func TestRedactSpansKeepsReferencesAndHarmlessText(t *testing.T) {
	keep := []string{
		"password=$DB_PASSWORD",
		"Bearer ${TOKEN}",
		"env:API_KEY",
		"curl --retry 3 -H 'X-Trace: abc' https://example.com/x",
		"git grep -n TODO ./internal/tools",
		"make desk-integration",
	}
	for _, s := range keep {
		if got, n := RedactSpans(s); got != s || n != 0 {
			t.Errorf("RedactSpans(%q) = %q, %d; want it untouched", s, got, n)
		}
	}
}

// Redaction is idempotent: a second pass over an already-redacted string
// replaces nothing (the marker is not itself credential-shaped).
func TestRedactSpansIsIdempotent(t *testing.T) {
	once, n := RedactSpans("token: ghp_abcdefgh")
	if n != 1 {
		t.Fatalf("first pass replaced %d spans, want 1 (%q)", n, once)
	}
	twice, m := RedactSpans(once)
	if twice != once || m != 0 {
		t.Fatalf("second pass = %q, %d; want the same text and 0", twice, m)
	}
}

// A Bearer/Basic scheme followed by an ordinary word is prose; a base64 or
// random-looking value is still a credential.
func TestMatchSchemeProse(t *testing.T) {
	for _, s := range []string{
		"- **ci**: Basic validation runs in make check (×1, 2026-10-19)",
		"send Bearer authentication-free requests to the mock",
		"Basic Configuration lives in config.yaml",
	} {
		if class, ok := Match(s); ok {
			t.Errorf("Match(%q) = %q, want no match (prose)", s, class)
		}
	}
	// The scheme match swallows a prefix token after it (matches do not
	// overlap): "Bearer sk-…" must still be refused, digits or not.
	for _, s := range []string{"Authorization: Basic dXNlcjpwYXNz", "Bearer abc123def456", "Bearer eyJhbGciOi.x",
		"Authorization: Bearer sk-abcdefghijklmnop", "Bearer glpat-abcdefghijkl", "Bearer xoxb-abcdefghijkl"} {
		if class, ok := Match(s); !ok || class != "credential token" {
			t.Errorf("Match(%q) = %q/%v, want credential token", s, class, ok)
		}
	}
}

func TestRedactSpansFullPEMAndPGPBlocks(t *testing.T) {
	pem := "before\n-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA1234567890\nabcdefghijklmnopqrstuvwxyz\n-----END RSA PRIVATE KEY-----\nafter"
	got, n := RedactSpans(pem)
	if n != 1 || got != "before\n[redacted:private key]\nafter" {
		t.Fatalf("RedactSpans(PEM) = %q, %d; want full block redacted", got, n)
	}
	pgp := "key:\n-----BEGIN PGP PRIVATE KEY BLOCK-----\nlQOYBG...\n-----END PGP PRIVATE KEY BLOCK-----\ndone"
	got, n = RedactSpans(pgp)
	if n != 1 || got != "key:\n[redacted:private key]\ndone" {
		t.Fatalf("RedactSpans(PGP) = %q, %d; want full PGP block redacted", got, n)
	}
	if class, ok := Match(pgp); !ok || class != "private key" {
		t.Fatalf("Match(PGP) = %q/%v, want private key/true", class, ok)
	}
	// Two separate PEM blocks keep the text between them.
	two := "-----BEGIN PRIVATE KEY-----\nAAA\n-----END PRIVATE KEY-----\nkeep\n-----BEGIN EC PRIVATE KEY-----\nBBB\n-----END EC PRIVATE KEY-----"
	got, n = RedactSpans(two)
	if n != 2 || got != "[redacted:private key]\nkeep\n[redacted:private key]" {
		t.Fatalf("RedactSpans(two PEMs) = %q, %d", got, n)
	}
	// Truncated PEM block without END footer still redacts its base64 body.
	trunc := "before\n-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nMIIEpAIBAAKCAQEA1234567890\nabcdefghijklmnopqrstuvwxyz==\nplain trailing sentence"
	got, n = RedactSpans(trunc)
	if n != 1 || strings.Contains(got, "MIIEpAIBAAKCAQEA") || strings.Contains(got, "abcdefghijklmnopqrstuvwxyz") || !strings.Contains(got, "plain trailing sentence") {
		t.Fatalf("RedactSpans(truncated PEM) = %q, %d", got, n)
	}
}

func TestRedactSpansMergesPartialOverlaps(t *testing.T) {
	in := "password=Bearer REAL_SECRET_TOKEN_12345"
	got, n := RedactSpans(in)
	if n != 1 || got != "[redacted:password]" {
		t.Fatalf("RedactSpans(%q) = %q, %d; want %q, 1", in, got, n, "[redacted:password]")
	}
}

func TestOnlyVarRefDoesNotStripEqualsOutsidePasswordKV(t *testing.T) {
	cases := []string{
		"Authorization: Bearer real_secret_token=$FOO",
		"Authorization: Basic real_creds=$BAR",
		"postgres://app:real=$FOO@localhost/db",
		"password=real=$FOO",
	}
	for _, s := range cases {
		if _, ok := Match(s); !ok {
			t.Errorf("Match(%q) = false, want true", s)
		}
		got, n := RedactSpans(s)
		if n == 0 || got == s {
			t.Errorf("RedactSpans(%q) = %q, %d; want redaction", s, got, n)
		}
	}
}

func TestCaseInsensitiveSchemesAndExtendedPrefixes(t *testing.T) {
	tokens := []string{
		"bearer abc123def456",
		"BASIC dXNlcjpwYXNz",
		"ASIA1234567890ABCDEF",
		"ghu_abcdefgh1234",
		"ghs_abcdefgh1234",
		"ghr_abcdefgh1234",
		"xoxr-1234567890",
		"xoxs-1234567890",
	}
	for _, tok := range tokens {
		if !Value(tok) {
			t.Errorf("Value(%q) = false, want true", tok)
		}
		if !Tokenish(tok) {
			t.Errorf("Tokenish(%q) = false, want true", tok)
		}
		if class, ok := Match(tok); !ok || class != "credential token" {
			t.Errorf("Match(%q) = %q/%v, want credential token/true", tok, class, ok)
		}
		if got, n := RedactSpans("hdr: " + tok); n != 1 || got != "hdr: [redacted:credential token]" {
			t.Errorf("RedactSpans(%q) = %q, %d", tok, got, n)
		}
	}
	// Lowercase scheme prose stays ignored.
	for _, prose := range []string{"basic validation runs here", "bearer authentication-free mode"} {
		if class, ok := Match(prose); ok {
			t.Errorf("Match(%q) = %q, want no match (prose)", prose, class)
		}
	}
	// Word-internal "bearer"/"basic" must never swallow a following prefixed token.
	for _, s := range []string{
		"nonbasic ghp_abcdefgh1234",
		"cupbearer AKIA1234567890AB",
		"authBearer sk-ant-api03-verysecret1234",
	} {
		if _, ok := Match(s); !ok {
			t.Errorf("Match(%q) = false, want true", s)
		}
		if got, n := RedactSpans(s); n == 0 || got == s {
			t.Errorf("RedactSpans(%q) = %q, %d; want redaction", s, got, n)
		}
	}
	// Digitless uppercase/underscore/dotted Bearer/Basic credentials must not be treated as prose.
	for _, s := range []string{
		"Bearer MY_SECRET_API_KEY",
		"Basic ABCDEFGHIJKLMNOP",
		"Bearer secret_api_token",
		"Bearer abcdefgh.ijklmnop",
	} {
		if _, ok := Match(s); !ok {
			t.Errorf("Match(%q) = false, want true", s)
		}
		if got, n := RedactSpans(s); n != 1 || got != "[redacted:credential token]" {
			t.Errorf("RedactSpans(%q) = %q, %d; want redacted", s, got, n)
		}
	}
}

// Truncated PEM blocks with non-standard layouts must not leak key material:
// a body on the same line as the header, and a short final base64 fragment.
func TestRedactSpansTruncatedPEMEdgeForms(t *testing.T) {
	hdr := "-----BEGIN " + "RSA PRIVATE KEY-----"
	sameLine := "before\n" + hdr + "MIIEpAIBAAKCAQEA1234567890\nplain trailing sentence"
	got, n := RedactSpans(sameLine)
	if n != 1 || strings.Contains(got, "MIIEpAIBAAKCAQEA") || !strings.Contains(got, "plain trailing sentence") {
		t.Fatalf("RedactSpans(same-line PEM body) = %q, %d", got, n)
	}
	shortTail := "before\n" + hdr + "\nMIIEpAIBAAKCAQEA1234567890\nabc"
	got, n = RedactSpans(shortTail)
	if n != 1 || strings.Contains(got, "MIIEpAIBAAKCAQEA") || strings.Contains(got, "abc") {
		t.Fatalf("RedactSpans(short tail PEM) = %q, %d", got, n)
	}
}
