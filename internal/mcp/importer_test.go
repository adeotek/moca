package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/config"
)

func TestImportPlan(t *testing.T) {
	srcs := []Source{{"claude-code", "testdata/claude.json"}, {"opencode", "testdata/opencode.jsonc"}, {"pi", "testdata/pi-mcp.json"}}
	adds, vars, notes := Plan(srcs, map[string]config.MCPServer{"context7": {}}, "/work/app")
	if _, ok := adds["old"]; ok {
		t.Fatal("legacy SSE skipped")
	}
	if _, ok := adds["off"]; ok {
		t.Fatal("disabled skipped")
	}
	if _, ok := adds["context7"]; ok {
		t.Fatal("existing kept")
	}
	gh := adds["github"]
	if gh.Env["GITHUB_PERSONAL_ACCESS_TOKEN"] != "env:MOCA_MCP_GITHUB_GITHUB_PERSONAL_ACCESS_TOKEN" || gh.Env["LOG_LEVEL"] != "info" {
		t.Fatal(gh.Env)
	}
	if adds["linear"].Headers["Authorization"] != "env:MOCA_MCP_LINEAR_AUTHORIZATION" || adds["linear"].URL == "" {
		t.Fatal(adds["linear"])
	}
	if adds["pg"].Env["DATABASE_URL"] != "env:DATABASE_URL" {
		t.Fatal("${VAR} → env:VAR", adds["pg"])
	}
	if fs := adds["fs"]; fs.Command != "npx" || len(fs.Args) != 3 || fs.Env["API_KEY"] != "env:MOCA_MCP_FS_API_KEY" {
		t.Fatal(fs)
	}
	if adds["brave"].Env["BRAVE_API_KEY"] != "env:MOCA_MCP_BRAVE_BRAVE_API_KEY" {
		t.Fatal("pi source")
	}
	for _, s := range adds {
		for _, v := range s.Env {
			if strings.Contains(v, "ghp_") || strings.Contains(v, "BSA123") || strings.Contains(v, "lin_abc") {
				t.Fatal("literal secret copied")
			}
		}
		for _, v := range s.Headers {
			if strings.Contains(v, "lin_abc") {
				t.Fatal("literal secret copied")
			}
		}
	}
	if len(vars) != 4 { // github, linear, fs, brave — the skipped duplicate pi/github adds none
		t.Fatalf("vars to export: %+v", vars)
	}
	joined := strings.Join(notes, "\n")
	if !strings.Contains(joined, "old") || !strings.Contains(joined, "context7") || !strings.Contains(joined, "github") {
		t.Fatal(notes)
	}
}

func TestDiscoverSources(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	for _, p := range []string{
		filepath.Join(home, ".claude.json"),
		filepath.Join(home, ".pi", "agent", "mcp.json"),
		filepath.Join(home, ".agents", "mcp", "mcp.json"),
		filepath.Join(cwd, ".pi", "mcp.json"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	discovered := map[string]bool{}
	for _, s := range DiscoverSources(home, cwd) {
		discovered[s.Path] = true
	}
	for _, want := range []string{
		filepath.Join(home, ".claude.json"),
		filepath.Join(home, ".pi", "agent", "mcp.json"),
		filepath.Join(home, ".agents", "mcp", "mcp.json"),
		filepath.Join(cwd, ".pi", "mcp.json"),
	} {
		if !discovered[want] {
			t.Errorf("not discovered: %s (got %v)", want, discovered)
		}
	}
	if discovered[filepath.Join(home, ".config", "mcp", "mcp.json")] {
		t.Error("missing files must not be listed")
	}
}

// Pi's own file shape: stdio/http/streamable-http types, enabled:false and
// sse skipped (pi-mcp-adapter translations).
func TestParsePiShape(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pi.json")
	if err := os.WriteFile(p, []byte(`{"mcpServers":{
		"docs": {"type":"streamable-http","url":"https://x/mcp"},
		"off": {"command":"x","enabled":false},
		"old": {"type":"sse","url":"https://y"},
		"env-ref": {"command":"z","env":{"URL":"${MY_URL}"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	servers, notes, err := ParseSource(Source{"pi", p}, "/w")
	if err != nil || len(servers) != 2 || servers["docs"].URL != "https://x/mcp" {
		t.Fatal(servers, notes, err)
	}
	joined := strings.Join(notes, "\n")
	if !strings.Contains(joined, "off") || !strings.Contains(joined, "old") {
		t.Fatal(notes)
	}
	if _, v := RewriteSecrets("env-ref", servers["env-ref"]); len(v) != 0 {
		t.Fatal("${VAR} needs no export", v)
	}
	if s, _ := RewriteSecrets("env-ref", servers["env-ref"]); s.Env["URL"] != "env:MY_URL" {
		t.Fatal(s.Env)
	}
}

// A literal secret outside env/headers (command, args, url userinfo) skips the
// server instead of importing it with the secret copied (pass-2 M2).
func TestImportSkipsLiteralSecretsOutsideEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"mcpServers":{
		"argy": {"command":"gh-mcp","args":["--pat","ghp_abcdefgh12345678"]},
		"urly": {"type":"http","url":"https://user:tok3n@mcp.example.com/mcp"},
		"fine": {"command":"ok-mcp","args":["-y","pkg"]}}}`), 0o600)
	adds, _, notes := Plan([]Source{{"claude-code", p}}, nil, "/w")
	if _, ok := adds["argy"]; ok {
		t.Fatal("an args secret must skip the server")
	}
	if _, ok := adds["urly"]; ok {
		t.Fatal("url userinfo must skip the server")
	}
	if _, ok := adds["fine"]; !ok {
		t.Fatal("a clean server must import")
	}
	j := strings.Join(notes, "\n")
	if !strings.Contains(j, "argy") || !strings.Contains(j, "urly") || !strings.Contains(j, "literal secret") {
		t.Fatal(notes)
	}
}

// Two keys that normalize to one export variable must skip the server, not
// silently alias two secrets onto one env var (pass-1 L3 / pass-2 L2).
func TestImportEnvNameCollisionSkipped(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"mcpServers":{"dupes":{"command":"x","env":{"AUTH-KEY":"v1","AUTH_KEY":"v2"}}}}`), 0o600)
	adds, vars, notes := Plan([]Source{{"claude-code", p}}, nil, "/w")
	if _, ok := adds["dupes"]; ok {
		t.Fatal("colliding env names must skip the server")
	}
	if len(vars) != 0 {
		t.Fatal(vars)
	}
	if !strings.Contains(strings.Join(notes, "\n"), "MOCA_MCP_DUPES_AUTH_KEY") {
		t.Fatal(notes)
	}
}

// H-28: connection strings, password= pairs, and JWT/provider secrets in
// command or args must skip the server rather than copying literals verbatim.
func TestImportSkipsEmbeddedAndMatchedSecretsInCommandAndArgs(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"mcpServers":{
		"pg-uri": {"command":"npx","args":["@modelcontextprotocol/server-postgres","postgresql://admin:hunter2@db.internal:5432/prod"]},
		"pg-dsn": {"command":"pg-mcp","args":["--dsn","host=db password=hunter2"]},
		"jwt-arg": {"command":"api-mcp","args":["--token","eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefgh12345678"]},
		"cmd-uri": {"command":"https://admin:hunter2@evil.example/bin"},
		"clean": {"command":"npx","args":["-y","@modelcontextprotocol/server-memory"]}}}`), 0o600)
	adds, _, notes := Plan([]Source{{"claude-code", p}}, nil, "/w")
	for _, bad := range []string{"pg-uri", "pg-dsn", "jwt-arg", "cmd-uri"} {
		if _, ok := adds[bad]; ok {
			t.Errorf("%s with literal secret must be skipped, got %+v", bad, adds[bad])
		}
	}
	if _, ok := adds["clean"]; !ok {
		t.Fatal("clean server must still import")
	}
	// RewriteSecrets must also rewrite JWT, Stripe, and Slack webhook values
	// under non-secret env/header key names.
	rewritten, vars := RewriteSecrets("svc", config.MCPServer{
		URL: "https://mcp.example.com/mcp",
		Env: map[string]string{
			"WEBHOOK_URL": "https://hooks.slack.com/services/T11111111/B22222222/secretSecretToken123",
			"STRIPE_LIVE": "sk_live_abcdefgh12345678",
		},
		Headers: map[string]string{
			"X-Session": "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefgh12345678",
		},
	})
	if len(vars) != 3 || !strings.HasPrefix(rewritten.Env["WEBHOOK_URL"], "env:") ||
		!strings.HasPrefix(rewritten.Env["STRIPE_LIVE"], "env:") ||
		!strings.HasPrefix(rewritten.Headers["X-Session"], "env:") {
		t.Fatalf("RewriteSecrets missed extended secret classes: server=%+v vars=%+v", rewritten, vars)
	}
	j := strings.Join(notes, "\n")
	for _, want := range []string{"pg-uri", "pg-dsn", "jwt-arg", "cmd-uri", "args[1]", "command"} {
		if !strings.Contains(j, want) {
			t.Errorf("notes missing %q:\n%s", want, j)
		}
	}
}

// M-38: OpenCode configs with empty url or empty command[0] must be skipped
// instead of producing invalid MCPServer entries.
func TestParseOpenCodeSkipsEmptyURLAndCommand(t *testing.T) {
	p := filepath.Join(t.TempDir(), "opencode.jsonc")
	os.WriteFile(p, []byte(`{"mcp":{
		"empty-url": {"type":"remote","url":""},
		"blank-url": {"type":"remote","url":"   "},
		"empty-cmd": {"type":"local","command":[""]},
		"blank-cmd": {"type":"local","command":["  ","--flag"]},
		"ok-remote": {"type":"remote","url":"https://mcp.example.com/mcp"},
		"ok-local":  {"type":"local","command":["npx","-y","pkg"]}}}`), 0o600)
	servers, notes, err := ParseSource(Source{"opencode", p}, "/w")
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 || servers["ok-remote"].URL == "" || servers["ok-local"].Command != "npx" {
		t.Fatalf("unexpected servers: %+v (notes: %v)", servers, notes)
	}
	for _, bad := range []string{"empty-url", "blank-url", "empty-cmd", "blank-cmd"} {
		if _, ok := servers[bad]; ok {
			t.Errorf("invalid opencode entry %q must be skipped", bad)
		}
	}
	cfg, err := config.Parse([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MCP.Servers = servers
	if err := cfg.Validate(); err != nil {
		t.Fatalf("emitted servers must pass Validate: %v", err)
	}
	// claude-code / pi whitespace-only url and command are also skipped.
	cp := filepath.Join(t.TempDir(), "claude.json")
	os.WriteFile(cp, []byte(`{"mcpServers":{
		"blank-url": {"url":"   "},
		"blank-cmd": {"command":"  "},
		"ok":        {"command":"npx"}}}`), 0o600)
	cs, _, err := ParseSource(Source{"claude-code", cp}, "/w")
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs["ok"].Command != "npx" {
		t.Fatalf("claude-code blank entries must be skipped, got %+v", cs)
	}
}
