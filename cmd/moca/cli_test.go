// cmd/moca/cli_test.go
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
)

func TestParseArgs(t *testing.T) {
	yoloCfg := config.Config{Permissions: config.PermissionsConfig{DefaultMode: "yolo"}} // v0.7.11 removed the legacy top-level flag
	o, err := parseArgs([]string{"-p", "hi", "--model", "openai/x", "--effort", "high", "--no-approve"}, nil)
	if err != nil || !o.OneShot || o.Prompt != "hi" || o.Model != "openai/x" || o.Effort != "high" || o.Approve == nil || *o.Approve {
		t.Fatalf("%+v %v", o, err)
	}
	o, _ = parseArgs([]string{"-p", "-"}, strings.NewReader("from stdin\n"))
	if o.Prompt != "from stdin" {
		t.Fatalf("stdin prompt %q", o.Prompt)
	}
	if _, err := parseArgs([]string{"--approve", "--no-approve", "-p", "x"}, nil); err == nil {
		t.Fatal("approve flags are exclusive")
	}
	// The retired mode flags are not registered at all (breaking change).
	for _, flag := range []string{"--plan", "--yolo", "--no-yolo"} {
		if _, err := parseArgs([]string{flag, "-p", "x"}, nil); err == nil {
			t.Fatalf("%s must be refused", flag)
		}
	}
	if _, err := parseArgs([]string{"--resume", "last", "--continue", "-p", "x"}, nil); err == nil {
		t.Fatal("resume/continue are exclusive")
	}
	// --mode ask replaces --no-yolo: it suppresses a configured yolo. The
	// legacy spelling `default` is the same mode and still parses.
	o, _ = parseArgs([]string{"--mode", "ask", "-p", "x"}, nil)
	if m, plan := o.ResolveMode(config.Config{Permissions: config.PermissionsConfig{DefaultMode: "yolo"}}); m != "ask" || plan {
		t.Fatal("--mode ask overrides a configured yolo")
	}
	o, _ = parseArgs([]string{"--mode", "default", "-p", "x"}, nil)
	if m, _ := o.ResolveMode(yoloCfg); m != "ask" {
		t.Fatalf("--mode default must still parse as ask, got %q", m)
	}
	o, _ = parseArgs([]string{"--mode", "plan", "-p", "x"}, nil)
	if o.Mode == nil || *o.Mode != "plan" || !o.OneShot {
		t.Fatalf("--mode plan: %+v", o)
	}
	if mode, plan := o.ResolveMode(config.Config{}); mode != "ask" || !plan {
		t.Fatal("--mode plan resolves to ask + the plan scope")
	}
	o, _ = parseArgs([]string{"-p", "x"}, nil)
	if mode, plan := o.ResolveMode(config.Config{}); mode != "auto" || plan {
		t.Fatal("no flag → auto without plan")
	}
	if m, _ := o.ResolveMode(yoloCfg); m != "yolo" {
		t.Fatal("no flag → config yolo decides")
	}
	if _, err := parseArgs([]string{"--no-such-flag", "-p", "x"}, nil); err == nil {
		t.Fatal("an unknown flag is a usage error")
	}
	if _, err := parseArgs([]string{"--effort", "med", "-p", "x"}, nil); err == nil {
		t.Fatal("bad effort is a usage error")
	}
	o, _ = parseArgs([]string{"mcp", "import"}, nil)
	if strings.Join(o.Sub, " ") != "mcp import" {
		t.Fatal(o.Sub)
	}
}

func TestHelpListsSurface(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		var out, errb bytes.Buffer
		code := run(context.Background(), []string{arg}, nil, &out, &errb)
		if code != 0 {
			t.Fatalf("%s: exit %d stderr %q", arg, code, errb.String())
		}
		for _, want := range []string{"moca -p", "--model", "--effort", "--approve", "--mode", "ask | auto | yolo | plan", "--no-web", "--resume", "--continue",
			"moca login", "moca logout", "moca update", "moca acp", "moca mcp import", "moca mcp index", "moca prune", "--empty-sessions", "moca --version", "MOCA_LOG"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s: usage missing %q", arg, want)
			}
		}
		// The consolidated flag surface: no retired flags.
		for _, gone := range []string{"--plan", "--yolo", "--no-yolo"} {
			if strings.Contains(out.String(), gone) {
				t.Errorf("%s: usage still documents %q", arg, gone)
			}
		}
	}
}

// --no-web disables the web tool for the whole process (SPECS §3): it parses
// on the root flags, after `execute <plan.md>`, and on the acp subcommand
// (directly or inherited from the top level), and overrides web.enabled: true
// in the config for every front end.
func TestNoWebFlagParsing(t *testing.T) {
	on := true
	for _, args := range [][]string{{"--no-web", "-p", "x"}, {"execute", "plan.md", "--no-web"}} {
		o, err := parseArgs(args, nil)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !o.NoWeb {
			t.Fatalf("%v: --no-web not parsed", args)
		}
		cfg := config.Config{Web: config.WebConfig{Enabled: &on}}
		applyNoWeb(&cfg, o.NoWeb)
		if cfg.Web.IsEnabled() {
			t.Fatalf("%v: --no-web must override web.enabled: true", args)
		}
	}
	o, err := parseArgs([]string{"-p", "x"}, nil)
	if err != nil || o.NoWeb {
		t.Fatalf("--no-web must default off: %+v %v", o, err)
	}
	// moca acp --no-web, and the inherited top-level spelling: the acp flag
	// defaults to the root value, the config loses web before startLog, and
	// the debug config line reports it.
	t.Setenv("MOCA_LOG", "debug")
	isolate(t)
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	cfg := writeCfg(t, strings.Replace(acpCfg, `"model":"loc/m"`, `"model":"loc/m","web":{"enabled":true}`, 1))
	t.Setenv("MOCA_T_KEY", "k")
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1}}` + "\n"
	for _, args := range [][]string{
		{"--config", cfg, "acp", "--no-web"},
		{"--no-web", "--config", cfg, "acp"},
	} {
		state := t.TempDir()
		t.Setenv("XDG_STATE_HOME", state)
		var out, errb bytes.Buffer
		if code := run(context.Background(), args, strings.NewReader(initReq), &out, &errb); code != exitOK {
			t.Fatalf("%v: exit %d stderr %q", args, code, errb.String())
		}
		if log := readLog(t, state); !strings.Contains(log, "web=disabled") {
			t.Fatalf("%v: debug config line must report web=disabled:\n%s", args, log)
		}
	}
	// The one-shot front end, end to end: run() applies the flag to the loaded
	// config before the run starts, so a config whose enabled web search names
	// an unset env: key fails without it and starts without the web tool when
	// it is passed (SPECS §3, §4). Deleting the applyNoWeb call from run()
	// leaves every assertion above green — this is the call-site pin.
	t.Setenv("MOCA_T_WEB_UNSET_KEY", "")
	bodies := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies <- string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	webCfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}},"web":{"enabled":true,"search":{"provider":"exa","apiKey":"env:MOCA_T_WEB_UNSET_KEY"}}}`)
	var o2, e2 bytes.Buffer
	if code := run(context.Background(), []string{"--config", webCfg, "-p", "x"}, nil, &o2, &e2); code != exitUsage || !strings.Contains(e2.String(), "web.search.apiKey") {
		t.Fatalf("without --no-web: exit %d stderr %q — want the unset web search key error", code, e2.String())
	}
	o2.Reset()
	e2.Reset()
	if code := run(context.Background(), []string{"--config", webCfg, "--no-web", "-p", "x"}, nil, &o2, &e2); code != exitOK || !strings.Contains(o2.String(), "hello") {
		t.Fatalf("with --no-web: exit %d stdout %q stderr %q", code, o2.String(), e2.String())
	}
	first := <-bodies
	if strings.Contains(first, `"name":"web"`) || !strings.Contains(first, `"name":"read"`) {
		t.Fatalf("the --no-web request must offer the other tools and no web: %.300s", first)
	}
}

func writeCfg(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.jsonc")
	os.WriteFile(p, []byte(body), 0o600)
	return p
}

// isolate keeps -p runs from writing sessions into the real data dir.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

// TestMCPImportCLI drives `moca mcp import` end to end: discovery, secret
// rewriting, the confirm prompt, and the written config.
func TestMCPImportCLI(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.WriteFile(filepath.Join(home, ".claude.json"),
		[]byte(`{"mcpServers":{"github":{"command":"npx","env":{"GITHUB_TOKEN":"ghp_secret","LOG":"info"}}}}`), 0o600)
	providers := `"providers":{"loc":{"baseUrl":"http://127.0.0.1:1","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY"}}`

	cfg := writeCfg(t, `{"model":"loc/m",`+providers+`}`)
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"--config", cfg, "mcp", "import"}, strings.NewReader("n\n"), &out, &errb)
	if code != 0 || !strings.Contains(out.String(), "aborted") {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
	if b, _ := os.ReadFile(cfg); strings.Contains(string(b), "mcp") {
		t.Fatalf("declined import must not write: %s", b)
	}

	out.Reset()
	errb.Reset()
	code = run(context.Background(), []string{"--config", cfg, "mcp", "import", "--yes"}, strings.NewReader(""), &out, &errb)
	if code != 0 {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
	b, _ := os.ReadFile(cfg)
	if strings.Contains(string(b), "ghp_secret") {
		t.Fatal("secret copied into the config")
	}
	c, err := config.Parse(b)
	if err != nil || c.MCP.Servers["github"].Command != "npx" {
		t.Fatalf("%v\n%s", err, b)
	}
	if c.MCP.Servers["github"].Env["GITHUB_TOKEN"] != "env:MOCA_MCP_GITHUB_GITHUB_TOKEN" || c.MCP.Servers["github"].Env["LOG"] != "info" {
		t.Fatal(c.MCP.Servers["github"].Env)
	}
	if !strings.Contains(out.String(), "export MOCA_MCP_GITHUB_GITHUB_TOKEN=<value of GITHUB_TOKEN from the claude-code config>") {
		t.Fatalf("export hint: %q", out.String())
	}

	// index with no servers configured is a no-op; a bad subcommand is usage.
	empty := writeCfg(t, `{"model":"loc/m",`+providers+`}`)
	out.Reset()
	if code := run(context.Background(), []string{"--config", empty, "mcp", "index"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "no MCP servers configured") {
		t.Fatalf("code %d out %q", code, out.String())
	}
	if code := run(context.Background(), []string{"--config", empty, "mcp", "nope"}, nil, &out, &errb); code != exitUsage {
		t.Fatalf("unknown subcommand: code %d", code)
	}
}

func fakeCompletions(t *testing.T, status int, body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
}

func TestOneShotStreamsToStdout(t *testing.T) {
	isolate(t)
	// Two turns: a tool call (so the run acts — a -p run that answers with
	// text alone gets the action nudge, which would add a third request),
	// then the answer.
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"ls\",\"arguments\":\"{}\"}}]}}]}\n\n"+
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n"+
				"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n"+
			"data: {\"choices\":[{\"delta\":{\"content\":\"lo\"},\"finish_reason\":\"stop\"}]}\n\n"+
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions",
		"auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"--config", cfg, "-p", "hi"}, nil, &out, &errb)
	if code != 0 || out.String() != "hello\n" {
		t.Fatalf("code %d stdout %q stderr %q", code, out.String(), errb.String())
	}
	if !strings.Contains(errb.String(), "tokens 6/4") || !strings.Contains(errb.String(), "$") {
		t.Fatalf("exit summary missing: %q", errb.String())
	}
}

func TestOneShotDiscardsStdoutOnReset(t *testing.T) {
	isolate(t)
	// A clean mid-stream EOF triggers reset-and-retry. stdout already holds the
	// first attempt's text, so a pipe would see "The answer isThe answer is 42".
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"The answer is\"}}]}\n\n")
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"The answer is 42\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "x"}, nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d stderr %q", code, errb.String())
	}
	if out.String() != "The answer is 42\n" {
		t.Fatalf("stdout %q: first attempt's text must be discarded on reset", out.String())
	}
}

func TestOneShotNonCompletionStopsExitNonZero(t *testing.T) {
	isolate(t)
	for reason, want := range map[string]string{"length": "truncated", "content_filter": "refused"} {
		srv := fakeCompletions(t, 200, "data: {\"choices\":[{\"delta\":{\"content\":\"part\"},\"finish_reason\":\""+reason+"\"}]}\n\ndata: [DONE]\n\n")
		t.Setenv("MOCA_T_KEY", "k")
		cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
		var out, errb bytes.Buffer
		code := run(context.Background(), []string{"--config", cfg, "-p", "x"}, nil, &out, &errb)
		srv.Close()
		if code != 1 || !strings.Contains(errb.String(), want) {
			t.Errorf("%s: exit %d stderr %q — want exit 1 mentioning %q", reason, code, errb.String(), want)
		}
		if !strings.Contains(out.String(), "part") {
			t.Errorf("%s: partial text must still be printed, got %q", reason, out.String())
		}
	}
}

func TestExitCodes(t *testing.T) {
	isolate(t)
	t.Setenv("MOCA_T_KEY", "")
	cases := []struct {
		name string
		cfg  string
		args []string
		want int
	}{
		{"bare model", `{}`, []string{"-p", "x", "--model", "glm"}, 2},
		{"unknown provider", `{}`, []string{"-p", "x", "--model", "foo/bar"}, 2},
		{"bad config", `{"model": }`, []string{"-p", "x"}, 2},
		{"missing key", `{"model":"loc/m","providers":{"loc":{"baseUrl":"http://127.0.0.1:1","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`, []string{"-p", "x"}, 2},
		{"no model at all", `{}`, []string{"-p", "x"}, 2},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if got := run(context.Background(), append([]string{"--config", writeCfg(t, c.cfg)}, c.args...), nil, &out, &errb); got != c.want {
			t.Errorf("%s: exit %d want %d (stderr %q)", c.name, got, c.want, errb.String())
		}
	}
}

func TestSubcommandBeforeConfig(t *testing.T) {
	// Subcommand stubs must not trip the "no model configured" check on a
	// fresh install; anthropic has no OAuth flow, so `login` falls to the
	// API-key path and stops at the missing stdin.
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"--config", filepath.Join(t.TempDir(), "none.jsonc"), "login", "anthropic"}, nil, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "needs stdin") {
		t.Fatalf("code %d stderr %q", code, errb.String())
	}
}

func TestLoginLogoutCLI(t *testing.T) {
	isolate(t)
	cfg := writeCfg(t, `{}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "login"}, nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "usage: moca login") {
		t.Fatalf("login without provider: %d %q", code, errb.String())
	}
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "login", "nosuch"}, nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "unknown provider") {
		t.Fatalf("unknown provider: %d %q", code, errb.String())
	}
	// A provider without an OAuth flow stores an API key instead; piped
	// stdin is read silently (no prompt) and the key lands in auth.json in
	// the config dir.
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "login", "opencode-go"}, strings.NewReader("sk-ocg-1\n"), &out, &errb); code != 0 {
		t.Fatalf("store API key: %d %q", code, out.String()+errb.String())
	}
	if !strings.Contains(out.String(), "stored API key for opencode-go in "+config.AuthFile()) {
		t.Fatalf("stdout %q", out.String())
	}
	store := provider.NewDefaultStore()
	if k, ok, _ := store.GetAPIKey("opencode-go"); !ok || k != "sk-ocg-1" {
		t.Fatalf("stored key %q %v", k, ok)
	}
	// anthropic is api_key-only by policy: the recorded reason is printed,
	// then the key prompt runs.
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "login", "anthropic"}, strings.NewReader("sk-ant-1\n"), &out, &errb); code != 0 || !strings.Contains(out.String(), "cannot use subscription OAuth") {
		t.Fatalf("anthropic login: %d %q", code, out.String()+errb.String())
	}
	if k, ok, _ := store.GetAPIKey("anthropic"); !ok || k != "sk-ant-1" {
		t.Fatalf("anthropic key %q %v", k, ok)
	}
	// No stdin: a usage error pointing at /login and the config key.
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "login", "opencode-go"}, nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "needs stdin") {
		t.Fatalf("login without stdin: %d %q", code, errb.String())
	}
	// --api-key forces the key path even for an OAuth-capable provider.
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "login", "openai", "--api-key"}, strings.NewReader("sk-oa-1\n"), &out, &errb); code != 0 {
		t.Fatalf("openai --api-key: %d %q", code, out.String()+errb.String())
	}
	if k, ok, _ := store.GetAPIKey("openai"); !ok || k != "sk-oa-1" {
		t.Fatalf("openai key %q %v", k, ok)
	}
	// logout clears a stored API key too.
	out.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "logout", "opencode-go"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "logged out of opencode-go") {
		t.Fatalf("logout api key: %d %q", code, out.String()+errb.String())
	}
	if _, ok, _ := store.GetAPIKey("opencode-go"); ok {
		t.Fatal("stored API key must be cleared by logout")
	}
	// logout is idempotent and offline-safe: no stored token → nothing to
	// revoke, still exit 0.
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "logout", "openai"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "logged out of openai") {
		t.Fatalf("logout: %d %q", code, out.String()+errb.String())
	}
	// A stored registration without a refresh token is cleared without any
	// network call (revocation needs a refresh token).
	if err := store.Put("openai", provider.Token{Access: "a", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "logout", "openai"}, nil, &out, &errb); code != 0 {
		t.Fatalf("logout with token: %d %q", code, errb.String())
	}
	if _, ok, _ := store.Get("openai"); ok {
		t.Fatal("token must be deleted")
	}
	// A corrupt store must not block logout (its error message says so).
	if err := os.WriteFile(config.AuthFile(), []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "logout", "openai"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "logged out") {
		t.Fatalf("logout corrupt: %d %q", code, out.String()+errb.String())
	}
}

func TestProviderErrorExit1(t *testing.T) {
	isolate(t)
	srv := fakeCompletions(t, 401, `{"error":{"message":"bad key"}}`)
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "x"}, nil, &out, &errb); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errb.String(), "bad key") {
		t.Fatal(errb.String())
	}
}

func TestInterruptedExit130(t *testing.T) {
	isolate(t)
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-block
	}))
	defer srv.Close()
	defer close(block)
	t.Setenv("MOCA_T_KEY", "k")
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { cancel() }()
	var out, errb bytes.Buffer
	if code := run(ctx, []string{"--config", cfg, "-p", "x"}, nil, &out, &errb); code != 130 {
		t.Fatalf("exit %d", code)
	}
}

func TestStartFailureExit1(t *testing.T) {
	isolate(t)
	blocked := filepath.Join(t.TempDir(), "blocked")
	os.WriteFile(blocked, []byte("x"), 0o644)
	t.Setenv("XDG_DATA_HOME", blocked) // MkdirAll for the data dir fails
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"http://127.0.0.1:1","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "x"}, nil, &out, &errb); code != 1 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.Contains(errb.String(), "moca:") {
		t.Fatalf("stderr %q", errb.String())
	}
}

func TestOneShotToolLoopContract(t *testing.T) {
	turns := []string{
		"data: {\"choices\":[{\"delta\":{\"content\":\"checking\",\"tool_calls\":[{\"index\":0,\"id\":\"c\",\"function\":{\"name\":\"ls\",\"arguments\":\"{}\"}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"All good.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
	}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, turns[min(n, len(turns)-1)])
		n++
	}))
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"--config", cfg, "-p", "check"}, nil, &out, &errb)
	if code != 0 || out.String() != "All good.\n" {
		t.Fatalf("code %d stdout %q", code, out.String())
	}
	if !strings.Contains(errb.String(), "▸ ls") || !strings.Contains(errb.String(), "checking") || !strings.Contains(errb.String(), "tokens ") {
		t.Fatalf("stderr %q", errb.String())
	}
}

// The one-shot tool line owns the tool name; a summary that already carries it
// ("shell: program ok (…)") prints the name once.
func TestToolLineDoesNotRepeatTheName(t *testing.T) {
	cases := []struct{ name, summary, want string }{
		{"shell", "shell: program ok (3 calls, 42ms)", "program ok (3 calls, 42ms)"},
		{"shell", "shell: applied main.go (1 calls, 8ms)", "applied main.go (1 calls, 8ms)"},
		{"ls", "internal (12)", "internal (12)"},
	}
	for _, c := range cases {
		if got := trimToolName(c.name, c.summary); got != c.want {
			t.Errorf("%s/%q: %q want %q", c.name, c.summary, got, c.want)
		}
	}
}

func TestOneShotMaxStepsExit3(t *testing.T) {
	tool := "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c\",\"function\":{\"name\":\"ls\",\"arguments\":\"{}\"}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n"
	final := "data: {\"choices\":[{\"delta\":{\"content\":\"stopped\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n < 1 {
			io.WriteString(w, tool)
		} else {
			io.WriteString(w, final)
		}
		n++
	}))
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := writeCfg(t, `{"model":"loc/m","context":{"maxSteps":1},"providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "x"}, nil, &out, &errb); code != 3 || out.String() != "stopped\n" {
		t.Fatalf("code %d out %q", code, out.String())
	}
}

func TestOneShotBudgetExit3(t *testing.T) {
	tool := "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c\",\"function\":{\"name\":\"ls\",\"arguments\":\"{}\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":0}}\n\ndata: [DONE]\n\n"
	final := "data: {\"choices\":[{\"delta\":{\"content\":\"stopped\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n < 1 {
			io.WriteString(w, tool)
		} else {
			io.WriteString(w, final)
		}
		n++
	}))
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := writeCfg(t, `{"model":"loc/m","context":{"maxInputTokens":50},"providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "x"}, nil, &out, &errb); code != 3 || out.String() != "stopped\n" {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
}

func TestNoApproveSkipsProjectInstructions(t *testing.T) {
	var sawRules bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sawRules = strings.Contains(string(b), "PROJECT-RULE-XYZ")
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	work := t.TempDir()
	os.WriteFile(filepath.Join(work, "AGENTS.md"), []byte("PROJECT-RULE-XYZ"), 0o644)
	t.Chdir(work)
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	run(context.Background(), []string{"--config", cfg, "-p", "x"}, nil, &out, &errb)
	if sawRules {
		t.Fatal("default -p must not load project AGENTS.md")
	}
	run(context.Background(), []string{"--config", cfg, "--approve", "-p", "x"}, nil, &out, &errb)
	if !sawRules {
		t.Fatal("--approve loads it")
	}
	sawRules = false
	errb.Reset()
	run(context.Background(), []string{"--config", cfg, "--mode", "yolo", "-p", "x"}, nil, &out, &errb)
	if !sawRules || !strings.HasPrefix(errb.String(), "yolo mode: all permission checks are off") {
		t.Fatal("yolo trusts project resources and warns on stderr")
	}
	sawRules = true
	run(context.Background(), []string{"--config", cfg, "--mode", "yolo", "--no-approve", "-p", "x"}, nil, &out, &errb)
	if sawRules {
		t.Fatal("explicit --no-approve wins over yolo")
	}
}

func TestResumeAndContinueOneShot(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		answer := "first"
		if n > 0 && strings.Contains(string(b), "remember 42") {
			answer = "you said 42"
		}
		n++
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", answer)
	}))
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	run(context.Background(), []string{"--config", cfg, "-p", "remember 42"}, nil, &out, &errb)
	out.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "--continue", "-p", "what did I say?"}, nil, &out, &errb); code != 0 || out.String() != "you said 42\n" {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
	if code := run(context.Background(), []string{"--config", cfg, "--resume", "zzzzzzzz", "-p", "x"}, nil, &out, &errb); code != 2 {
		t.Fatal("bad id → exit 2")
	}
	if code := run(context.Background(), []string{"--config", cfg, "--resume", "last", "--continue", "-p", "x"}, nil, &out, &errb); code != 2 {
		t.Fatal("exclusive flags")
	}
}

func TestResumeUnsetKeyFailsAtFirstRequest(t *testing.T) {
	isolate(t)
	t.Chdir(t.TempDir())
	// A session created while the key existed...
	t.Setenv("MOCA_T_KEY", "k")
	srv := fakeCompletions(t, 200, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "hello"}, nil, &out, &errb); code != 0 {
		t.Fatalf("seed run: %d %q", code, errb.String())
	}
	// ...and resumed after the key went away: resume itself succeeds, the
	// first request fails with the env-var error (exit 2).
	t.Setenv("MOCA_T_KEY", "")
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "--resume", "last", "-p", "again"}, nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "MOCA_T_KEY") {
		t.Fatalf("code %d stderr %q", code, errb.String())
	}
}

// Review Focus 3's "`--model` can override": resume a session whose stored
// model's key is gone, overriding to a provider that has one.
func TestResumeModelOverride(t *testing.T) {
	isolate(t)
	t.Chdir(t.TempDir())
	srv := fakeCompletions(t, 200, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	t.Setenv("MOCA_T_KEY", "k")
	t.Setenv("MOCA_T_KEY2", "k2")
	cfg := writeCfg(t, `{"model":"loc/m","providers":{`+
		`"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}},`+
		`"loc2":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY2","models":{"m2":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "hello"}, nil, &out, &errb); code != 0 {
		t.Fatalf("seed run: %d %q", code, errb.String())
	}
	t.Setenv("MOCA_T_KEY", "") // the stored model's key goes away
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "--resume", "last", "--model", "loc2/m2", "-p", "again"}, nil, &out, &errb); code != 0 || out.String() != "ok\n" {
		t.Fatalf("override resume: code %d out %q err %q", code, out.String(), errb.String())
	}
	// The override is recorded as the newest model_change.
	dir := filepath.Join(os.Getenv("XDG_DATA_HOME"), "moca", "sessions")
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var sess string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			sess = filepath.Join(dir, e.Name())
		}
	}
	entries, err := session.ReadFile(sess)
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for _, en := range entries {
		if en.Type == session.TypeModelChange {
			last = en.ModelChange.Model
		}
	}
	if last != "loc2/m2" {
		t.Fatalf("model_change %q, want loc2/m2", last)
	}
}

// The OAuth sentinels are a usage error (the user fixes them with
// `moca login`), not a runtime failure: a revoked ChatGPT session must exit
// 2, and a cancelled context must still win over the sentinels.
func TestExitForOAuthSentinels(t *testing.T) {
	ctx := context.Background()
	if got := exitFor(ctx, fmt.Errorf("session expired: %w", provider.ErrInvalidGrant)); got != exitUsage {
		t.Fatalf("invalid_grant exit %d, want %d", got, exitUsage)
	}
	if got := exitFor(ctx, fmt.Errorf("registration rejected: %w", provider.ErrInvalidClient)); got != exitUsage {
		t.Fatalf("invalid_client exit %d, want %d", got, exitUsage)
	}
	if got := exitFor(ctx, errors.New("boom")); got != exitRuntime {
		t.Fatalf("plain error exit %d, want %d", got, exitRuntime)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if got := exitFor(cctx, context.Canceled); got != exitInterrupted {
		t.Fatalf("cancelled exit %d, want %d", got, exitInterrupted)
	}
}

// `execute` needs its plan path first; a flag-like token, a stray extra
// argument and the removed --do all fail as usage errors, and -h after the
// plan still prints the usage (exit 0) like -h anywhere else.
func TestParseArgsExecuteUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"execute"},
		{"execute", "--mode", "auto", "x.md"},
		{"execute", "x.md", "extra"},
		{"--do", "x.md"},
	} {
		_, err := parseArgs(args, nil)
		var ue usageError
		if !errors.As(err, &ue) {
			t.Errorf("%v: want a usage error, got %v", args, err)
		}
	}
	if _, err := parseArgs([]string{"execute", "x.md", "-h"}, nil); !errors.Is(err, errHelp) {
		t.Fatalf("-h after the plan: want errHelp, got %v", err)
	}
	if o, err := parseArgs([]string{"--mode", "auto", "execute", "x.md"}, nil); err != nil || o.Execute != "x.md" || o.Mode == nil || *o.Mode != "auto" {
		t.Fatalf("flags before execute: %+v %v", o, err)
	}
}

func TestParseArgsExecute(t *testing.T) {
	o, err := parseArgs([]string{"execute", "docs/plans/x.md"}, nil)
	if err != nil || !o.OneShot || o.Execute != "docs/plans/x.md" || o.Prompt != "" {
		t.Fatalf("%+v %v", o, err)
	}
	if o, err = parseArgs([]string{"execute", "x.md", "-p", "small commits"}, nil); err != nil || o.Prompt != "small commits" {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err = parseArgs([]string{"execute", "x.md", "--mode", "plan"}, nil); err == nil {
		t.Fatal("execute with --mode plan must be refused")
	}
	if oneShotSlug(Options{Execute: "docs/plans/add-json.md"}) != session.Slug("execute add-json") {
		t.Fatal("slug")
	}
}

// --resume <id8> from another directory is a usage error (exit 2) naming the
// session's own workdir, and nothing is appended; --resume last means this
// directory's newest session — never a newer one from elsewhere, and "no
// session for <dir>" when this directory has none.
func TestResumeFromAnotherDirRefused(t *testing.T) {
	isolate(t)
	home, other := t.TempDir(), t.TempDir()
	t.Chdir(home)
	t.Setenv("MOCA_T_KEY", "k")
	srv := fakeCompletions(t, 200, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	cfg := writeCfg(t, `{"model":"loc/m","providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "-p", "hello"}, nil, &out, &errb); code != 0 {
		t.Fatalf("seed run: %d %q", code, errb.String())
	}
	dir := filepath.Join(os.Getenv("XDG_DATA_HOME"), "moca", "sessions")
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("want one session, got %d", len(ents))
	}
	sess := filepath.Join(dir, ents[0].Name())
	before, _ := session.ReadFile(sess)
	name := strings.TrimSuffix(ents[0].Name(), ".jsonl")
	id8 := name[len(name)-8:]
	resume := func(id string) int {
		out.Reset()
		errb.Reset()
		return run(context.Background(), []string{"--config", cfg, "--resume", id, "-p", "again"}, nil, &out, &errb)
	}

	t.Chdir(t.TempDir())
	if code := resume(id8); code != 2 || !strings.Contains(errb.String(), "another directory") || !strings.Contains(errb.String(), session.WorkdirOf(sess)) {
		t.Fatalf("--resume %s elsewhere: code %d stderr %q", id8, code, errb.String())
	}
	if code := resume("last"); code != 2 || !strings.Contains(errb.String(), "no session for") {
		t.Fatalf("--resume last in a directory without sessions: code %d stderr %q", code, errb.String())
	}
	if after, _ := session.ReadFile(sess); len(after) != len(before) {
		t.Fatalf("a refused resume wrote entries: %d → %d", len(before), len(after))
	}

	// A newer session elsewhere must not win `last` back home.
	time.Sleep(20 * time.Millisecond)
	t.Chdir(other)
	if code := run(context.Background(), []string{"--config", cfg, "-p", "elsewhere"}, nil, &out, &errb); code != 0 {
		t.Fatalf("other seed run: %d %q", code, errb.String())
	}
	t.Chdir(home)
	if code := resume("last"); code != 0 {
		t.Fatalf("own workdir: code %d stderr %q", code, errb.String())
	}
	if after, _ := session.ReadFile(sess); len(after) <= len(before) {
		t.Fatalf("--resume last must continue this directory's session %s", id8)
	}
}

// M-35: `moca -p ... --continue` and `moca -p ... --resume <id8>` must work
// when the config file has no default `model` (the session brings its own).
func TestOneShotResumeAndContinueWithoutConfiguredModel(t *testing.T) {
	isolate(t)
	t.Chdir(t.TempDir())
	srv := fakeCompletions(t, 200, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	defer srv.Close()
	t.Setenv("MOCA_T_KEY", "k")
	// Config with provider configured, but NO top-level "model".
	cfg := writeCfg(t, `{"providers":{"loc":{"baseUrl":"`+srv.URL+`","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":32768}}}}}`)

	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "--model", "loc/m", "-p", "seed"}, nil, &out, &errb); code != 0 {
		t.Fatalf("seed run: exit %d stderr %q", code, errb.String())
	}
	dir := filepath.Join(os.Getenv("XDG_DATA_HOME"), "moca", "sessions")
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("want 1 session, got %d", len(ents))
	}
	name := strings.TrimSuffix(ents[0].Name(), ".jsonl")
	id8 := name[len(name)-8:]

	for _, args := range [][]string{
		{"--config", cfg, "--continue", "-p", "follow up 1"},
		{"--config", cfg, "--resume", id8, "-p", "follow up 2"},
	} {
		out.Reset()
		errb.Reset()
		if code := run(context.Background(), args, nil, &out, &errb); code != 0 || out.String() != "ok\n" {
			t.Fatalf("%v without default model: exit %d out %q stderr %q", args, code, out.String(), errb.String())
		}
	}
}

// L-19: `-p -` placed before `execute <plan.md>` must still read stdin even
// though the second fs.Parse resets fs.actual.
func TestParseArgsStdinBeforeExecute(t *testing.T) {
	o, err := parseArgs([]string{"-p", "-", "execute", "docs/plans/x.md"}, strings.NewReader("extra notes\n"))
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if !o.OneShot || o.Execute != "docs/plans/x.md" || o.Prompt != "extra notes" {
		t.Fatalf("got %+v", o)
	}
}

// L-20: mcp import rejects unknown args, writes errors to stderr, does not
// panic on nil stdin, and mcp index rejects extra args and exits 130 on cancel.
func TestMCPImportAndIndexHardening(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.WriteFile(filepath.Join(home, ".claude.json"),
		[]byte(`{"mcpServers":{"s1":{"command":"npx","args":["-y","pkg"]}}}`), 0o600)
	providers := `"providers":{"loc":{"baseUrl":"http://127.0.0.1:1","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY"}}`
	cfg := writeCfg(t, `{"model":"loc/m",`+providers+`}`)

	// Extra/unknown args on import and index -> exit 2.
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"--config", cfg, "mcp", "import", "--bogus"}, nil, &out, &errb); code != exitUsage {
		t.Fatalf("mcp import --bogus: code %d stderr %q", code, errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "mcp", "index", "extra"}, nil, &out, &errb); code != exitUsage {
		t.Fatalf("mcp index extra: code %d stderr %q", code, errb.String())
	}

	// nil stdin on interactive import confirm -> aborts cleanly, no panic.
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"--config", cfg, "mcp", "import"}, nil, &out, &errb); code != exitOK || !strings.Contains(out.String(), "aborted") {
		t.Fatalf("nil stdin confirm: code %d out %q err %q", code, out.String(), errb.String())
	}

	// Write failure during import goes to stderr, not stdout.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		roDir := t.TempDir()
		roCfg := filepath.Join(roDir, "config.jsonc")
		os.WriteFile(roCfg, []byte(`{"model":"loc/m",`+providers+`}`), 0o400)
		os.Chmod(roDir, 0o500)
		t.Cleanup(func() {
			os.Chmod(roDir, 0o700)
			os.Chmod(roCfg, 0o600)
		})
		out.Reset()
		errb.Reset()
		if code := run(context.Background(), []string{"--config", roCfg, "mcp", "import", "--yes"}, nil, &out, &errb); code != exitRuntime {
			t.Fatalf("unwritable config: code %d out %q err %q", code, out.String(), errb.String())
		}
		if !strings.Contains(errb.String(), "moca:") {
			t.Fatalf("import write error must go to stderr, got stderr %q stdout %q", errb.String(), out.String())
		}
	}

	// mcp import cancelled ctx at confirmation prompt -> exit 130.
	impCtx, impCancel := context.WithCancel(context.Background())
	impCancel()
	out.Reset()
	errb.Reset()
	if code := run(impCtx, []string{"--config", cfg, "mcp", "import"}, strings.NewReader(""), &out, &errb); code != exitInterrupted {
		t.Fatalf("cancelled mcp import: exit %d want %d (out %q err %q)", code, exitInterrupted, out.String(), errb.String())
	}

	// mcp index cancelled ctx -> exit 130.
	idxCfg := writeCfg(t, `{"model":"loc/m",`+providers+`,"mcp":{"servers":{"s1":{"command":"echo"}}}}`)
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	out.Reset()
	errb.Reset()
	if code := run(cctx, []string{"--config", idxCfg, "mcp", "index"}, nil, &out, &errb); code != exitInterrupted {
		t.Fatalf("cancelled mcp index: exit %d want %d (stderr %q)", code, exitInterrupted, errb.String())
	}
}
