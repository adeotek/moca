package applog

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func keepDefault(t *testing.T) {
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
}

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]Level{"": LevelInfo, "info": LevelInfo, "DEBUG": LevelDebug, " off ": LevelOff} {
		if got, err := ParseLevel(in); err != nil || got != want {
			t.Fatalf("%q: %v %v", in, got, err)
		}
	}
	if _, err := ParseLevel("trace"); err == nil || !strings.Contains(err.Error(), "want info|debug|off") {
		t.Fatalf("invalid level: %v", err)
	}
}

func TestSegments(t *testing.T) {
	cases := map[string][]string{
		"api_key":       {"api", "key"},
		"oauthToken":    {"oauth", "token"},
		"APIKey":        {"api", "key"},
		"APIToken":      {"api", "token"},
		"IDToken":       {"id", "token"},
		"JWTToken":      {"jwt", "token"},
		"SSHKey":        {"ssh", "key"},
		"TLSKey":        {"tls", "key"},
		"OAuthAPIKey":   {"o", "auth", "api", "key"},
		"apikey":        {"apikey"},
		"tokens_before": {"tokens", "before"},
		"usage.in":      {"usage", "in"},
		"x-api-key":     {"x", "api", "key"},
	}
	for in, want := range cases {
		if got := segments(in); !slices.Equal(got, want) {
			t.Errorf("segments(%q) = %v, want %v", in, got, want)
		}
	}
}

// M-28: string URL attributes, *url.Error / secret-bearing errors, and
// uppercase acronym secret keys (APIToken, IDToken, JWTToken, SSHKey, TLSKey,
// OAuthAPIKey) must all be scrubbed before reaching the log file.
func TestRedactionStringURLsErrorsAndAcronyms(t *testing.T) {
	var b bytes.Buffer
	l := slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: replaceAttr}))
	uerr := &url.Error{
		Op:  "Get",
		URL: "https://alice:topsecret@api.example.com/v1/models?api_key=leakquery#frag",
		Err: errors.New("connection refused"),
	}
	l.Info("discover",
		"url", "https://bob:pw123@gw.example.com/v1?token=qsecret#h",
		"wrapped_err", fmt.Errorf("fetch: %w", uerr),
		"err", errors.New("upstream rejected Bearer sk-ant-api03-verysecretvalue1234"),
		"APIToken", "v1",
		"IDToken", "v2",
		"JWTToken", "v3",
		"SSHKey", "v4",
		"TLSKey", "v5",
		"OAuthAPIKey", "v6",
		"safe_url", "https://api.example.com/v1/models",
	)
	out := b.String()
	for _, leak := range []string{
		"alice", "topsecret", "leakquery", "#frag",
		"bob", "pw123", "qsecret", "#h",
		"sk-ant-api03-verysecretvalue1234",
		"=v1", "=v2", "=v3", "=v4", "=v5", "=v6",
	} {
		if strings.Contains(out, leak) {
			t.Errorf("leaked %q in log output:\n%s", leak, out)
		}
	}
	for _, keep := range []string{
		"url=https://gw.example.com/v1",
		"https://api.example.com/v1/models",
		"APIToken=[redacted]",
		"IDToken=[redacted]",
		"JWTToken=[redacted]",
		"SSHKey=[redacted]",
		"TLSKey=[redacted]",
		"OAuthAPIKey=[redacted]",
		"[redacted:credential token]",
	} {
		if !strings.Contains(out, keep) {
			t.Errorf("missing %q in log output:\n%s", keep, out)
		}
	}
}

func TestRedaction(t *testing.T) {
	var b bytes.Buffer
	l := slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: replaceAttr}))
	u, _ := url.Parse("https://user:pw@api.example.com/v1/x?token=abc#frag")
	l.Info("m", "api_key", "s1", "Authorization", "s2", "oauthToken", "s3", slog.Group("apikey", "v", "s4"),
		"x-api-key", "s5", "tokens_before", 1234, slog.Group("usage", "in", 5), "keyed", true,
		"url", u, "err", errors.New(strings.Repeat("e", 900)))
	out := b.String()
	for _, leak := range []string{"=s1", "=s2", "=s3", "=s4", "=s5", "user", "pw", "token=abc", "frag"} {
		if strings.Contains(out, leak) {
			t.Errorf("leaked %q: %s", leak, out)
		}
	}
	for _, keep := range []string{"tokens_before=1234", "usage.in=5", "keyed=true", "url=https://api.example.com/v1/x", "[redacted]"} {
		if !strings.Contains(out, keep) {
			t.Errorf("missing %q: %s", keep, out)
		}
	}
	if strings.Contains(out, strings.Repeat("e", errMax+1)) || !strings.Contains(out, strings.Repeat("e", errMax)) {
		t.Errorf("error text not cut to %d bytes", errMax)
	}
}

// wc is an in-memory WriteCloser that counts writes and can fail them.
type wc struct {
	bytes.Buffer
	writes int
	fail   bool
}

func (w *wc) Write(p []byte) (int, error) {
	w.writes++
	if w.fail {
		return 0, errors.New("disk full")
	}
	return w.Buffer.Write(p)
}
func (w *wc) Close() error { return nil }

func TestCappedWriterRecordAndFileCaps(t *testing.T) {
	old := recordMax
	recordMax = 32
	t.Cleanup(func() { recordMax = old })
	w := &wc{}
	c := &cappedWriter{w: w, max: 100}
	if n, err := c.Write([]byte(strings.Repeat("é", 40) + "\n")); n != 81 || err != nil {
		t.Fatalf("Write must report the full length and no error: %d %v", n, err)
	}
	first := w.String()
	if len(first) > 32 || !strings.HasSuffix(first, "\n") || !strings.Contains(first, "[cut]") {
		t.Fatalf("record cap: %q", first)
	}
	for range 10 {
		c.Write([]byte("0123456789012345678901234\n"))
	}
	out := w.String()
	if strings.Count(out, "log truncated: size cap reached") != 1 {
		t.Fatalf("want exactly one truncation line: %q", out)
	}
	if !strings.HasSuffix(out, "size cap reached\"\n") {
		t.Fatalf("nothing may follow the truncation line: %q", out)
	}
}

func TestCappedWriterWriteErrorTurnsOff(t *testing.T) {
	w := &wc{fail: true}
	c := &cappedWriter{w: w, max: 1 << 20}
	for range 3 {
		if n, err := c.Write([]byte("x\n")); n != 2 || err != nil {
			t.Fatalf("errors must never reach slog: %d %v", n, err)
		}
	}
	if w.writes != 1 {
		t.Fatalf("a write error turns logging off: %d writes", w.writes)
	}
}

func TestOpenWritesAtLevel(t *testing.T) {
	keepDefault(t)
	dir := filepath.Join(t.TempDir(), "logs")
	c, path, err := Open(dir, LevelInfo, 30)
	if err != nil {
		t.Fatal(err)
	}
	slog.Info("hello", "n", 1)
	slog.Debug("hidden")
	c.Close()
	slog.Info("after close") // dropped, no panic
	want := time.Now().Format("2006-01-02") + "-"
	if filepath.Dir(path) != dir || !strings.HasPrefix(filepath.Base(path), want) || filepath.Ext(path) != ".log" {
		t.Fatalf("path %q", path)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "msg=hello n=1") || strings.Contains(string(b), "hidden") || strings.Contains(string(b), "after close") {
		t.Fatalf("content: %s", b)
	}

	c, path, err = Open(dir, LevelDebug, 30)
	if err != nil {
		t.Fatal(err)
	}
	slog.Debug("shown")
	c.Close()
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "msg=shown") {
		t.Fatalf("debug level: %s", b)
	}
}

func TestOpenOffTouchesNothing(t *testing.T) {
	keepDefault(t)
	dir := filepath.Join(t.TempDir(), "logs")
	c, path, err := Open(dir, LevelOff, 30)
	if err != nil || path != "" || c == nil {
		t.Fatalf("%v %q %v", c, path, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("off must not create the directory")
	}
}

func TestOpenUnwritableKeepsDefault(t *testing.T) {
	keepDefault(t)
	Discard()
	before := slog.Default().Handler()
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, nil, 0o600)
	if _, _, err := Open(filepath.Join(f, "logs"), LevelInfo, 30); err == nil {
		t.Fatal("a dir under a regular file cannot be created")
	}
	if slog.Default().Handler() != before {
		t.Fatal("a failed Open must leave the default handler alone")
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := now.AddDate(0, 0, -40)
	for name, mt := range map[string]time.Time{"old.log": old, "fresh.log": now, "old.txt": old} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, nil, 0o600)
		os.Chtimes(p, mt, mt)
	}
	prune(dir, 0, now)
	if _, err := os.Stat(filepath.Join(dir, "old.log")); err != nil {
		t.Fatal("days<=0 keeps everything")
	}
	prune(dir, 30, now)
	for name, gone := range map[string]bool{"old.log": true, "fresh.log": false, "old.txt": false} {
		_, err := os.Stat(filepath.Join(dir, name))
		if gone != os.IsNotExist(err) {
			t.Errorf("%s: gone=%v err=%v", name, gone, err)
		}
	}
}

// A URL the parser refuses (IPv6 literal before the query was excluded from the
// token; invalid percent escape rejects url.Parse) must still have credentials,
// query and fragment scrubbed from a logged string.
func TestScrubTextUnparseableURLsLeakNothing(t *testing.T) {
	cases := []struct {
		in, keep string
		leaks    []string
	}{
		{`GET http://[::1]:8080/v1?token=querysecret`, `http://[::1]:8080/v1`, []string{"querysecret"}},
		{`see (https://host/path(a)?token=querysecret)`, `https://host/path%28a%29`, []string{"querysecret"}},
		{`bad https://user:pass123@host/a%zz?token=querysecret#fragsecret`, `https://host/a%zz`, []string{"user", "pass123", "querysecret", "fragsecret"}},
		{`bad https://literaluserinfo@host/x%zz`, `https://host/x%zz`, []string{"literaluserinfo"}},
		{`bad https://alice:pa#ss@api.example.com/v1`, `https://[redacted]`, []string{"alice", "pa#ss", "pa"}},
		{`bad https://alice:pa?ss@api.example.com/v1`, `https://[redacted]`, []string{"alice", "pa?ss"}},
		{`bad https://alice:p/w@api.example.com/v1`, `https://[redacted]`, []string{"alice", "p/w"}},
	}
	for _, c := range cases {
		got := scrubText(c.in)
		for _, leak := range c.leaks {
			if strings.Contains(got, leak) {
				t.Errorf("scrubText(%q) = %q, leaked %q", c.in, got, leak)
			}
		}
		if !strings.Contains(got, c.keep) {
			t.Errorf("scrubText(%q) = %q, want to keep %q", c.in, got, c.keep)
		}
	}
	if got := scrubText(`see (https://host/path(a)?token=querysecret)`); !strings.HasSuffix(got, ")") {
		t.Errorf("parenthesised URL must keep its closing paren: %q", got)
	}
	// Typed-nil error must not panic in replaceAttr; *url.URL path secrets and
	// []byte values must be scrubbed.
	var nilURLErr *url.Error
	gotNil := replaceAttr(nil, slog.Any("err", nilURLErr))
	if gotNil.Value.String() != "<nil>" {
		t.Errorf("typed-nil error attr = %v, want <nil>", gotNil)
	}
	webhookURL, _ := url.Parse("https://hooks.slack.com/services/T11111111/B22222222/secretSecretToken123")
	gotURL := replaceAttr(nil, slog.Any("endpoint", webhookURL)).Value.String()
	if strings.Contains(gotURL, "secretSecretToken123") {
		t.Errorf("*url.URL path secret leaked: %q", gotURL)
	}
	gotBytes := replaceAttr(nil, slog.Any("body", []byte("hdr: sk-ant-api03-verysecret1234"))).Value.String()
	if strings.Contains(gotBytes, "verysecret1234") {
		t.Errorf("[]byte secret leaked: %q", gotBytes)
	}
}
