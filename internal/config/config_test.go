// internal/config/config_test.go
package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/llm"
)

func TestSpecExampleDecodesIntact(t *testing.T) {
	data, err := os.ReadFile("testdata/example.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(data)
	if err != nil {
		t.Fatalf("§12 example must decode: %v", err)
	}
	if c.Model != "opencode-go/glm-5.3-flash" || c.ModelHard != "opencode-go/glm-5.3" {
		t.Fatalf("models: %q %q", c.Model, c.ModelHard)
	}
	if got := c.MCP.Servers["context7"].URL; got != "https://mcp.context7.com/mcp" {
		t.Fatalf("URL mangled: %q", got)
	}
	if c.MCP.Servers["context7"].Description != "library/API docs lookup" {
		t.Fatal("description lost")
	}
	if c.Providers["anthropic"].APIKey != "env:ANTHROPIC_API_KEY" {
		t.Fatal("apiKey lost")
	}
	if c.Web.Search.Provider != "tavily" {
		t.Fatalf("web.search lost: %+v", c.Web)
	}
	if c.Log.Level != "info" {
		t.Fatalf("log lost: %+v", c.Log)
	}
	if !slices.Contains(c.Shell.Allow, "graphify") || len(c.Shell.Allow) != 32 {
		t.Fatalf("allow list: %v", c.Shell.Allow)
	}
	if c.MCP.IdleTimeout != 600 || c.RetentionDays() != 30 {
		t.Fatal("scalars lost")
	}
	if c.Context.ReserveTokens != 16384 || c.Context.KeepRecentTokens != 20000 || c.Context.MaxSteps != 40 ||
		c.Context.ProgressNudge() != 12 || c.Context.CompactPercent() != 75 ||
		c.Context.MaxWindow() != 0 || c.Context.SummaryModel != "" {
		t.Fatalf("context: %+v", c.Context)
	}
	if c.ModelEffort != "" || c.ModelHardEffort != "" {
		t.Fatalf("effort keys: %q %q (the fixture leaves them at their built-in defaults)", c.ModelEffort, c.ModelHardEffort)
	}
	if c.Skills.SelfManaged == nil || *c.Skills.SelfManaged {
		t.Fatalf("skills.selfManaged: %v (the fixture pins the key at false)", c.Skills.SelfManaged)
	}
	// The legacy top-level `yolo` flag is gone (v0.7.11): strict decode must
	// refuse a config that still carries it, rather than silently ignore the
	// permission switch it was asking for.
	if _, err := Parse([]byte(`{"yolo": true}`)); err == nil || !strings.Contains(err.Error(), "yolo") {
		t.Fatalf("a removed `yolo` key must be an unknown-field error, got %v", err)
	}
	// The error says what to do, per value: the v0.7.10 sample's `false` is a
	// deletion and must never be pointed at yolo mode; `true` moves to
	// permissions.defaultMode.
	for src, want := range map[string]string{
		"{\n  // copied from the v0.7.10 sample\n  \"yolo\": false\n}": "delete the line",
		`{"yolo": true}`: `"defaultMode": "yolo"`,
	} {
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
		if strings.Contains(src, "false") && strings.Contains(err.Error(), "defaultMode") {
			t.Errorf("a `false` config must not be told to set yolo mode: %v", err)
		}
	}
	if _, err := Parse([]byte(`{"bogus": 1}`)); err == nil || strings.Contains(err.Error(), "v0.7.11") {
		t.Errorf("another unknown key must not get the yolo hint: %v", err)
	}
}

// TestEffortsMatchLLM: config.Efforts is the word list modelEffort and
// modelHardEffort are validated against; llm.Efforts is what the agent clamps
// against at runtime. config may not import llm (a leaf imports nothing
// internal), so this test is the pin that keeps the two lists identical.
func TestEffortsMatchLLM(t *testing.T) {
	var got []string
	for _, e := range llm.Efforts {
		got = append(got, string(e))
	}
	if !slices.Equal(Efforts, got) {
		t.Fatalf("config.Efforts %v != llm.Efforts %v", Efforts, got)
	}
}

// TestModelEfforts: the two effort keys (§4, v0.7.11) accept every level,
// stay empty when absent (the model's own default decides), and reject an
// unknown word by name.
func TestModelEfforts(t *testing.T) {
	c, err := Parse([]byte(`{"model":"opencode-go/glm-5.3-flash","modelEffort":"high","modelHardEffort":"max"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.ModelEffort != "high" || c.ModelHardEffort != "max" {
		t.Fatalf("effort keys: %q %q", c.ModelEffort, c.ModelHardEffort)
	}
	if d := Default(); d.ModelEffort != "" || d.ModelHardEffort != "" {
		t.Fatalf("absent effort keys must stay empty (model default), got %q %q", d.ModelEffort, d.ModelHardEffort)
	}
	for _, e := range Efforts {
		if _, err := Parse([]byte(`{"modelEffort":"` + e + `","modelHardEffort":"` + e + `"}`)); err != nil {
			t.Errorf("effort %q must be valid: %v", e, err)
		}
	}
	for _, key := range []string{"modelEffort", "modelHardEffort"} {
		if _, err := Parse([]byte(`{"` + key + `":"turbo"}`)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s:\"turbo\" must fail naming the key, got %v", key, err)
		}
	}
}

func TestResolveSelfManagedSkillsTable(t *testing.T) {
	b := func(v bool) *bool { return &v }
	rows := []struct {
		name    string
		user    *bool
		project *bool // nil = no trusted project file
		on      bool
		warning string // a substring, "" = none
		note    string
	}{
		{name: "user true, no project", user: b(true), on: true},
		{name: "user true, project true", user: b(true), project: b(true), on: true},
		{name: "user true, project false", user: b(true), project: b(false),
			note: "self-managed skills are off in this project"},
		{name: "user unset, project true", project: b(true),
			warning: "your user config does not enable it"},
		{name: "user false, project true", user: b(false), project: b(true),
			warning: "your user config sets it false"},
		{name: "user unset, project false"},
		{name: "user false, project false", user: b(false), project: b(false)},
		{name: "user unset, no project"},
		{name: "user false, no project", user: b(false)},
	}
	for _, r := range rows {
		cfg := Config{Skills: SkillsConfig{SelfManaged: r.user}}
		if r.project != nil {
			cfg.Project = &ProjectConfig{Skills: SkillsConfig{SelfManaged: r.project}}
		}
		got := ResolveSelfManagedSkills(cfg)
		if got.On != r.on {
			t.Errorf("%s: On = %v, want %v", r.name, got.On, r.on)
		}
		if r.warning == "" && got.Warning != "" {
			t.Errorf("%s: unexpected warning %q", r.name, got.Warning)
		}
		if r.warning != "" && !strings.Contains(got.Warning, r.warning) {
			t.Errorf("%s: warning %q does not contain %q", r.name, got.Warning, r.warning)
		}
		if r.note == "" && got.Note != "" {
			t.Errorf("%s: unexpected note %q", r.name, got.Note)
		}
		if r.note != "" && !strings.Contains(got.Note, r.note) {
			t.Errorf("%s: note %q does not contain %q", r.name, got.Note, r.note)
		}
	}
}

func TestResolveRecordNudgeTable(t *testing.T) {
	b := func(v bool) *bool { return &v }
	rows := []struct {
		name    string
		user    *bool
		project *bool // nil = no trusted project file
		want    bool
	}{
		{name: "default: no key anywhere", want: true},
		{name: "user true", user: b(true), want: true},
		{name: "user false", user: b(false)},
		{name: "project false, user unset", project: b(false)},
		{name: "project true, user unset", project: b(true), want: true},
		{name: "user true, project false", user: b(true), project: b(false)},
		{name: "user false, project true", user: b(false), project: b(true)},
	}
	for _, r := range rows {
		cfg := Config{Skills: SkillsConfig{RecordNudge: r.user}}
		if r.project != nil {
			cfg.Project = &ProjectConfig{Skills: SkillsConfig{RecordNudge: r.project}}
		}
		if got := ResolveRecordNudge(cfg); got != r.want {
			t.Errorf("%s: ResolveRecordNudge = %v, want %v", r.name, got, r.want)
		}
	}
}

func TestSelfManagedUnknownKeyRejected(t *testing.T) {
	if _, err := Parse([]byte(`{"skills":{"bogus":1}}`)); err == nil {
		t.Fatal("user config: unknown skills sub-key must be rejected")
	}
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, ".moca"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ProjectConfigFile(wd), []byte(`{"skills":{"bogus":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProject(wd); err == nil {
		t.Fatal("project config: unknown skills sub-key must be rejected")
	}
}

func TestDefaultsApplied(t *testing.T) {
	c, err := Parse([]byte(`{"model":"anthropic/x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Context.ReserveTokens != 16384 || c.Context.KeepRecentTokens != 20000 || c.Context.MaxSteps != 40 {
		t.Fatalf("context defaults: %+v", c.Context)
	}
	// The working-window cap is opt-in: no cap means the model's advertised
	// window (v0.8.3's 300K default silently shrank every 1M model).
	if c.Context.CompactPercent() != DefaultCompactAtPercent || c.Context.MaxWindow() != 0 {
		t.Fatalf("context trigger/cap defaults: %d %d", c.Context.CompactPercent(), c.Context.MaxWindow())
	}
	if c.Context.ProgressNudge() != DefaultProgressNudgeAt {
		t.Fatalf("progress nudge default: %d", c.Context.ProgressNudge())
	}
	if c.MCP.IdleTimeout != 600 || c.RetentionDays() != 30 || c.TUI.Notify != "osc9" {
		t.Fatal("scalar defaults")
	}
	if !slices.Equal(c.Shell.Allow, DefaultShellAllow) {
		t.Fatal("default allowlist")
	}
	if c.Providers["anthropic"].APIKey != "env:ANTHROPIC_API_KEY" ||
		c.Providers["openai"].APIKey != "env:OPENAI_API_KEY" ||
		c.Providers["opencode-go"].APIKey != "env:OPENCODE_API_KEY" {
		t.Fatalf("built-in provider defaults: %+v", c.Providers)
	}
}

func TestRetentionZeroMeansForever(t *testing.T) {
	c, err := Parse([]byte(`{"snapshot":{"retentionDays":0}}`))
	if err != nil || c.RetentionDays() != 0 {
		t.Fatalf("retention 0 must survive defaults: %v %d", err, c.RetentionDays())
	}
}

// TestProgressNudgeAtConfig: the threshold is context.progressNudgeAt — absent
// means the default, an explicit 0 disables the nudge (it must survive
// defaults, like snapshot.retentionDays), a positive value is used as given.
func TestProgressNudgeAtConfig(t *testing.T) {
	c, err := Parse([]byte(`{"context":{"progressNudgeAt":0}}`))
	if err != nil || c.Context.ProgressNudge() != 0 {
		t.Fatalf("progressNudgeAt 0 must disable, not default: %v %d", err, c.Context.ProgressNudge())
	}
	c, err = Parse([]byte(`{"context":{"progressNudgeAt":5}}`))
	if err != nil || c.Context.ProgressNudge() != 5 {
		t.Fatalf("progressNudgeAt 5: %v %d", err, c.Context.ProgressNudge())
	}
}

func TestValidationErrors(t *testing.T) {
	cases := map[string]string{
		`{"model":"glm-5.3"}`: "provider/model",
		`{"model":"foo/bar"}`: "unknown provider \"foo\"",
		`{"providers":{"anthropic":{"auth":"api_key","apiKey":"sk-x"}}}`:                                                                                           "env:",
		`{"providers":{"anthropic":{"auth":"magic"}}}`:                                                                                                             "auth",
		`{"providers":{"anthropic":{"auth":"oauth"}}}`:                                                                                                             "not available",
		`{"providers":{"vllm":{"auth":"api_key","apiKey":"env:K"}}}`:                                                                                               "baseUrl",
		`{"providers":{"vllm":{"baseUrl":"http://x/v1","protocol":"openai-completions","auth":"api_key","apiKey":"env:K","models":{"m":{}}}}}`:                     "contextWindow",
		`{"providers":{"vllm":{"baseUrl":"http://x/v1","protocol":"openai-completions","auth":"api_key","apiKey":"env:K","models":{"m":{"contextWindow":8192}}}}}`: "16384",
		`{"providers":{"vllm":{"baseUrl":"http://x/v1","protocol":"grpc","auth":"api_key","apiKey":"env:K"}}}`:                                                     "protocol",
		`{"modle":"x/y"}`:                    "unknown field",
		`{"context":{"maxSteps":-1}}`:        "maxSteps",
		`{"context":{"progressNudgeAt":-1}}`: "progressNudgeAt",
		`{"mcp":{"idleTimeout":-5}}`:         "mcp.idleTimeout",
		`{"tui":{"notify":"sms"}}`:           "tui.notify",
	}
	for in, want := range cases {
		_, err := Parse([]byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%s) err = %v, want containing %q", in, err, want)
		}
	}
}

func TestOAuthAllowedForOpenAI(t *testing.T) {
	c, err := Parse([]byte(`{"providers":{"openai":{"auth":"oauth"}}}`))
	if err != nil || c.Providers["openai"].Auth != "oauth" {
		t.Fatalf("openai oauth must parse: %v", err)
	}
}

// apiKey is optional: with the key stored (auth.json, /login) and no env
// reference, the provider config still validates.
func TestAPIKeyOptional(t *testing.T) {
	c, err := Parse([]byte(`{"providers":{"vllm":{"baseUrl":"http://x/v1","protocol":"openai-completions","auth":"api_key"}}}`))
	if err != nil || c.Providers["vllm"].APIKey != "" {
		t.Fatalf("apiKey-less provider must parse: %v", err)
	}
	if _, err := Parse([]byte(`{"providers":{"vllm":{"baseUrl":"http://x/v1","protocol":"openai-completions","auth":"api_key","apiKey":"sk-literal"}}}`)); err == nil || !strings.Contains(err.Error(), "env:") {
		t.Fatalf("a literal apiKey must still be refused: %v", err)
	}
}

func TestOAuthRejectedForNonOAuthProvider(t *testing.T) {
	// OAuth exists only where the policy gate permits it: `auth: "oauth"`
	// for anything else is a config error at load, not a request-time
	// failure with a runtime exit code.
	if _, err := Parse([]byte(`{"providers":{"opencode-go":{"auth":"oauth"}}}`)); err == nil || !strings.Contains(err.Error(), "no OAuth support") {
		t.Fatalf("oauth on a non-OAuth provider must be refused: %v", err)
	}
	if _, err := Parse([]byte(`{"providers":{"mycorp":{"auth":"oauth","baseUrl":"http://x","protocol":"openai-responses"}}}`)); err == nil || !strings.Contains(err.Error(), "no OAuth support") {
		t.Fatalf("oauth on a custom provider must be refused: %v", err)
	}
}

func TestSyntaxErrorReportsLineCol(t *testing.T) {
	// `x` is a genuine syntax error on line 3. (A trailing comma — e.g.
	// `"model": ,` — is legitimately blanked by the pre-pass, which moves
	// the decode error to the following `}` line; not what this test pins.)
	_, err := Parse([]byte("{\n  // c\n  \"model\": x,\n}"))
	if err == nil || !strings.Contains(err.Error(), "3:") {
		t.Fatalf("want line 3 in error, got %v", err)
	}
}

func TestSplitModel(t *testing.T) {
	p, m, err := SplitModel("openai/gpt-x/variant")
	if err != nil || p != "openai" || m != "gpt-x/variant" {
		t.Fatalf("%q %q %v", p, m, err)
	}
	for _, bad := range []string{"", "x", "/m", "p/"} {
		if _, _, err := SplitModel(bad); err == nil {
			t.Errorf("SplitModel(%q) must fail", bad)
		}
	}
}

func TestResolveEnv(t *testing.T) {
	t.Setenv("MOCA_T_KEY", "v")
	if v, err := ResolveEnv("env:MOCA_T_KEY"); err != nil || v != "v" {
		t.Fatal(v, err)
	}
	t.Setenv("MOCA_T_EMPTY", "")
	if _, err := ResolveEnv("env:MOCA_T_EMPTY"); err == nil || !strings.Contains(err.Error(), "MOCA_T_EMPTY") {
		t.Fatalf("empty var must name the variable: %v", err)
	}
	// Set-but-empty and unset are told apart: an empty value shadows the
	// user .env, so "add it to the file" would be the wrong advice.
	var ee *EnvError
	if _, err := ResolveEnv("env:MOCA_T_EMPTY"); !errors.As(err, &ee) || !ee.Empty || !strings.Contains(err.Error(), "set but empty") {
		t.Fatalf("set-but-empty: %v", err)
	}
	os.Unsetenv("MOCA_T_UNSET")
	if _, err := ResolveEnv("env:MOCA_T_UNSET"); !errors.As(err, &ee) || ee.Empty || !strings.Contains(err.Error(), "is not set") {
		t.Fatalf("unset: %v", err)
	}
	if v, err := ResolveEnv("literal"); err != nil || v != "literal" {
		t.Fatal("non-env strings pass through (headers may be literal)")
	}
}

func TestEnvRefs(t *testing.T) {
	c, _ := Parse([]byte(`{"mcp":{"servers":{"gh":{"url":"https://x","headers":{"Authorization":"env:GH_TOK"}},"fs":{"command":"x","env":{"A":"env:FS_KEY","B":"lit"}}}}}`))
	refs := EnvRefs(c)
	for _, want := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENCODE_API_KEY", "GH_TOK", "FS_KEY"} {
		if !slices.Contains(refs, want) {
			t.Errorf("EnvRefs missing %s: %v", want, refs)
		}
	}
}

func TestLoadMissingFileIsDefault(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.jsonc"))
	if err != nil || c.Context.MaxSteps != 40 {
		t.Fatal(err)
	}
}

func TestPathsHonourXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("XDG_DATA_HOME", "/data")
	if ConfigFile() != "/cfg/moca/config.jsonc" || DataDir() != "/data/moca" {
		t.Fatal(ConfigFile(), DataDir())
	}
}

func TestTUINotifyModes(t *testing.T) {
	for _, mode := range NotifyModes {
		c, err := Parse([]byte(`{"tui":{"notify":"` + mode + `"}}`))
		if err != nil || c.TUI.Notify != mode {
			t.Fatalf("%s: %v %+v", mode, err, c.TUI)
		}
	}
}

func TestOllamaProviderIsOptIn(t *testing.T) {
	c, err := Parse([]byte(`{"model":"anthropic/x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Providers["ollama"]; ok {
		t.Fatal("ollama must not exist unless the user opts in")
	}
	// An entry is enough: no baseUrl, protocol, key or model list needed.
	c, err = Parse([]byte(`{"providers":{"ollama":{}}}`))
	if err != nil || c.Providers["ollama"].Auth != "api_key" {
		t.Fatalf("empty entry: %v %+v", err, c.Providers["ollama"])
	}
	// So is a model reference (default or hard model).
	c, err = Parse([]byte(`{"model":"anthropic/x","modelHard":"ollama/llama3.1"}`))
	if err != nil || c.Providers["ollama"].Auth != "api_key" {
		t.Fatalf("model reference: %v", err)
	}
	// A remote host, a declared model, a key reference — all optional.
	c, err = Parse([]byte(`{"providers":{"ollama":{"baseUrl":"http://nas:11434","apiKey":"env:OLLAMA_KEY","models":{"qwen3:8b":{"contextWindow":32768}}}}}`))
	if err != nil || c.Providers["ollama"].Models["qwen3:8b"].ContextWindow != 32768 {
		t.Fatalf("full entry: %v", err)
	}
	// Other unknown providers are still rejected.
	if _, err := Parse([]byte(`{"model":"llamacpp/x"}`)); err == nil {
		t.Fatal("unknown provider")
	}
	// UseProvider copies the map rather than mutating a shared one.
	shared := map[string]ProviderConfig{"anthropic": {Auth: "api_key"}}
	d := Config{Providers: shared}
	d.UseProvider("ollama")
	if _, ok := shared["ollama"]; ok || d.Providers["ollama"].Auth != "api_key" {
		t.Fatal("UseProvider must not mutate the original map")
	}
	d.UseProvider("not-local")
	if _, ok := d.Providers["not-local"]; ok {
		t.Fatal("only local providers are implicit")
	}
}

func TestPermissionsBlock(t *testing.T) {
	c, err := Parse([]byte(`{"permissions":{"defaultMode":"auto","allow":["rtk *"],"ask":["git push *"],"deny":["rtk rm *"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode() != "auto" || c.Permissions.Allow[0] != "rtk *" || !c.Permissions.Auto.ClassifierOn() {
		t.Fatalf("got %+v", c.Permissions)
	}
}

func TestPermissionsValidation(t *testing.T) {
	bad := map[string]string{
		`{"permissions":{"defaultMode":"turbo"}}`: "defaultMode",
		`{"permissions":{"allow":[""]}}`:          "empty",
		`{"permissions":{"bogus":1}}`:             "unknown field",
		// The legacy top-level switch is removed (§4, v0.7.11); strict decode
		// is what tells a config that still sets it.
		`{"yolo":false}`: "unknown field",
	}
	for src, want := range bad {
		if _, err := Parse([]byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
	}
	// Every PermModes value is a valid startup mode — plan included (the plan
	// scope at the default mode) and yolo (the permission-free mode).
	for _, m := range PermModes {
		c, err := Parse([]byte(`{"permissions":{"defaultMode":"` + m + `"}}`))
		if err != nil {
			t.Errorf("defaultMode %q must be valid: %v", m, err)
			continue
		}
		if c.Mode() != m {
			t.Errorf("defaultMode %q resolved to %q", m, c.Mode())
		}
	}
	if c, _ := Parse([]byte(`{"permissions":{"defaultMode":"yolo"}}`)); c.Mode() != "yolo" {
		t.Error(`"defaultMode":"yolo" must resolve to mode yolo`)
	}
	if c, _ := Parse([]byte(`{}`)); c.Mode() != "auto" {
		t.Error("an unset permissions.defaultMode must resolve to auto (v0.7.2)")
	}
	// The legacy spelling is still accepted and normalizes to ask.
	if c, _ := Parse([]byte(`{"permissions":{"defaultMode":"default"}}`)); c.Mode() != "ask" {
		t.Errorf(`"defaultMode":"default" must resolve to ask, got %q`, c.Mode())
	}
}

// TestThemeValidation: tui.theme accepts #rrggbb and ANSI numbers 0-255 per
// variant (light/dark/both); anything else is a config error naming the key,
// and an unknown role is an unknown field (strict decode, §4).
func TestThemeValidation(t *testing.T) {
	good := []string{
		`{"tui":{"theme":{"dark":{"userBg":"#141618","accent":"3","statusCwd":"#67E8F9"}}}}`,
		`{"tui":{"theme":{"light":{"respBg":"#c9ddfb"},"both":{"muted":"8","error":"#ff0000"}}}}`,
		`{"tui":{"theme":{"dark":{"pctHot":"255"}}}}`,
	}
	for _, src := range good {
		if _, err := Parse([]byte(src)); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
	bad := map[string]string{
		`{"tui":{"theme":{"dark":{"userBg":"#123"}}}}`:    "userBg",
		`{"tui":{"theme":{"dark":{"userBg":"#12345g"}}}}`: "userBg",
		`{"tui":{"theme":{"both":{"accent":"256"}}}}`:     "accent",
		`{"tui":{"theme":{"light":{"statusCwd":"-1"}}}}`:  "statusCwd",
		`{"tui":{"theme":{"dark":{"bogus":"#000000"}}}}`:  "unknown field",
		`{"tui":{"theme":{"dark":{"userBg":"red"}}}}`:     "userBg",
	}
	for src, want := range bad {
		if _, err := Parse([]byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
	}
}

// TestResolveExecuteMode: executing a plan is plan-exiting (§3) — a layer
// whose mode is "plan" is skipped and the next layer decides; an explicit
// flag still wins.
func TestResolveExecuteMode(t *testing.T) {
	user := func(m string) PermissionsConfig { return PermissionsConfig{DefaultMode: m} }
	cases := []struct {
		name string
		flag string
		cfg  Config
		want string
	}{
		{"project plan over user auto", "", Config{Permissions: user("auto"), Project: &ProjectConfig{Permissions: user("plan")}}, "auto"},
		// v0.7.2: a plan layer resolves to the ask mode (the old "default"),
		// and an unset config to auto — so `moca execute` on a plan-only
		// config runs at auto unless the run itself sets a mode.
		{"user plan alone", "", Config{Permissions: user("plan")}, "auto"},
		{"project plan, user unset", "", Config{Project: &ProjectConfig{Permissions: user("plan")}}, "auto"},
		{"project auto over user plan", "", Config{Permissions: user("plan"), Project: &ProjectConfig{Permissions: user("auto")}}, "auto"},
		{"flag wins over project plan", "auto", Config{Project: &ProjectConfig{Permissions: user("plan")}}, "auto"},
		{"configured yolo", "", Config{Permissions: user("yolo")}, "yolo"},
	}
	for _, c := range cases {
		if got := ResolveExecuteMode(c.flag, c.cfg); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestResolveMode(t *testing.T) {
	base := Config{}
	proj := Config{Project: &ProjectConfig{Permissions: PermissionsConfig{DefaultMode: "auto"}}}
	planCfg := Config{Permissions: PermissionsConfig{DefaultMode: "plan"}}
	planProj := Config{Permissions: PermissionsConfig{DefaultMode: "auto"},
		Project: &ProjectConfig{Permissions: PermissionsConfig{DefaultMode: "plan"}}}
	projBeatsUserPlan := Config{Permissions: PermissionsConfig{DefaultMode: "plan"},
		Project: &ProjectConfig{Permissions: PermissionsConfig{DefaultMode: "auto"}}}
	cases := []struct {
		flag string
		cfg  Config
		mode string
		plan bool
	}{
		{"", base, "auto", false}, // v0.7.2: an unset config starts at auto
		{"", proj, "auto", false},
		{"yolo", proj, "yolo", false},
		{"plan", proj, "ask", true},
		// A configured plan (either layer) is the plan scope: never yolo for
		// the trust decision; the project layer still wins over the user's.
		{"", planCfg, "ask", true},
		{"", planProj, "ask", true},
		{"", projBeatsUserPlan, "auto", false},
		// The legacy name still selects ask, and still leaves plan.
		{"default", planProj, "ask", false},
		{"ask", planProj, "ask", false},
	}
	for _, c := range cases {
		m, p := ResolveMode(c.flag, c.cfg)
		if m != c.mode || p != c.plan {
			t.Errorf("ResolveMode(%q) = %q,%v; want %q,%v", c.flag, m, p, c.mode, c.plan)
		}
	}
}

func TestContextCacheKeepalive(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want time.Duration
	}{
		{`{"model":"opencode-go/glm-5.3-flash"}`, 240 * time.Second},
		{`{"context":{"cacheKeepaliveSeconds":0}}`, 0},
		{`{"context":{"cacheKeepaliveSeconds":120}}`, 120 * time.Second},
		{`{"context":{"cacheKeepaliveSeconds":299}}`, 299 * time.Second},
	} {
		c, err := Parse([]byte(tc.src))
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		if got := c.Context.CacheKeepalive(); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.src, got, tc.want)
		}
	}
	for _, src := range []string{
		`{"context":{"cacheKeepaliveSeconds":-1}}`,
		`{"context":{"cacheKeepaliveSeconds":300}}`,
		`{"context":{"cacheKeepaliveSeconds":600}}`,
		`{"context":{"cacheKeepaliveSeconds":"120"}}`,
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected a validation/strict-decode error", src)
		}
	}
}

func TestContextBudgetKeys(t *testing.T) {
	for _, tc := range []struct {
		src      string
		in, wall int
	}{
		{`{"model":"opencode-go/glm-5.3-flash"}`, 0, 0},
		{`{"context":{"maxInputTokens":0,"maxWallSeconds":0}}`, 0, 0},
		{`{"context":{"maxInputTokens":500000,"maxWallSeconds":1800}}`, 500000, 1800},
	} {
		c, err := Parse([]byte(tc.src))
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		if c.Context.MaxInputTokens != tc.in || c.Context.MaxWallSeconds != tc.wall {
			t.Fatalf("%s: got %d/%d, want %d/%d", tc.src, c.Context.MaxInputTokens, c.Context.MaxWallSeconds, tc.in, tc.wall)
		}
	}
	for _, src := range []string{
		`{"context":{"maxInputTokens":-1}}`,
		`{"context":{"maxWallSeconds":-5}}`,
		`{"context":{"maxInputTokens":"500"}}`,
		`{"context":{"maxWallSeconds":"10"}}`,
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected a validation/strict-decode error", src)
		}
	}
}

func TestContextMeterDefaultOn(t *testing.T) {
	c, err := Parse([]byte(`{"model":"opencode-go/glm-5.3-flash"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Context.Meter != nil || !c.Context.MeterEnabled() {
		t.Fatalf("meter default = %v / enabled %v, want nil / true", c.Context.Meter, c.Context.MeterEnabled())
	}
}

func TestContextMeterOff(t *testing.T) {
	c, err := Parse([]byte(`{"context":{"meter":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Context.Meter == nil || c.Context.MeterEnabled() {
		t.Fatalf("meter off = %v / enabled %v", c.Context.Meter, c.Context.MeterEnabled())
	}
	c, err = Parse([]byte(`{"context":{"meter":true}}`))
	if err != nil || !c.Context.MeterEnabled() {
		t.Fatalf("meter true = %+v / %v", c.Context.Meter, err)
	}
}

func TestContextMeterStrictDecode(t *testing.T) {
	if _, err := Parse([]byte(`{"context":{"meter":"yes"}}`)); err == nil {
		t.Fatal(`"meter":"yes" must fail strict decode`)
	}
}

func TestContextTriggerConfig(t *testing.T) {
	c, err := Parse([]byte(`{"context":{"compactAtPercent":0,"maxWindowTokens":0,"summaryModel":"opencode-go/glm-5.3"}}`))
	if err != nil {
		t.Fatalf("explicit zero must survive defaults: %v", err)
	}
	if c.Context.CompactPercent() != 0 || c.Context.MaxWindow() != 0 || c.Context.SummaryModel != "opencode-go/glm-5.3" {
		t.Fatalf("context overrides lost: %+v", c.Context)
	}
	for _, src := range []string{
		`{"context":{"compactAtPercent":81}}`,
		`{"context":{"compactAtPercent":-1}}`,
		`{"context":{"maxWindowTokens":15999}}`,
		`{"context":{"summaryModel":"not-a-model"}}`,
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected validation error", src)
		}
	}
}

// TestDefaultShellAllowWindows: the built-in list follows the GOOS. The Unix
// list stays byte-identical (a Windows-only addition must not move it), the
// Windows list names the cmdlets a session actually runs, and it may not name
// anything the legacy filter drops — a member that LegacyAllowNames would
// discard is a promise the config cannot keep.
func TestDefaultShellAllowWindows(t *testing.T) {
	if got, want := DefaultShellAllowFor("linux"), DefaultShellAllow; !slices.Equal(got, want) {
		t.Fatalf("linux list changed: %v", got)
	}
	if got, want := DefaultShellAllowFor("darwin"), DefaultShellAllow; !slices.Equal(got, want) {
		t.Fatalf("darwin list changed: %v", got)
	}
	win := DefaultShellAllowFor("windows")
	has := map[string]bool{}
	for _, n := range win {
		has[n] = true
		if n != strings.ToLower(n) {
			t.Errorf("%q must be lowercase: the analyser lowercases the head and a mixed-case entry is inert", n)
		}
	}
	for _, want := range []string{"get-childitem", "ls", "get-content", "select-string", "test-path", "new-item", "copy-item", "go", "git"} {
		if !has[want] {
			t.Errorf("windows list is missing %q", want)
		}
	}
	// The list must not *promise* what the analyser refuses: `rm` and the
	// removal aliases are ask-every-time and hard-deny names never lift, so a
	// member from those classes is inert. The permissions package pins that
	// side (TestWindowsDefaultAllowlistIsAllLearnable).
	for _, never := range []string{"rm", "del", "erase", "rd", "rmdir", "sudo", "dd", "shred"} {
		if has[never] {
			t.Errorf("windows list names %q, which no allow rule can lift", never)
		}
	}
}

// TestModelOverrideValidation: the per-model override keys validate at load —
// temperature range, the thinking-mode vocabulary, level-map keys and values —
// so a bad override is a config error naming the key, not a request-time 400.
func TestModelOverrideValidation(t *testing.T) {
	mk := func(fields string) string {
		return `{"providers":{"vllm":{"baseUrl":"http://x/v1","protocol":"openai-completions","auth":"api_key","models":{"q":{"contextWindow":65536` +
			fields + `}}}}}`
	}
	c, err := Parse([]byte(mk(`,"temperature":0.7,"thinkingMode":"openai","thinkingLevelMap":{"low":"low","high":"high"}`)))
	if err != nil {
		t.Fatalf("valid override: %v", err)
	}
	m := c.Providers["vllm"].Models["q"]
	if m.Temperature == nil || *m.Temperature != 0.7 || m.ThinkingMode != "openai" || m.ThinkingLevelMap["high"] != "high" {
		t.Fatalf("decoded override: %+v", m)
	}
	bad := map[string]string{
		`,"temperature":2.5`:      "temperature 2.5 out of range",
		`,"temperature":-0.1`:     "out of range",
		`,"thinkingMode":"turbo"`: `thinkingMode "turbo" unknown`,
		`,"thinkingMode":"openai","thinkingLevelMap":{"turbo":"x"}`: `unknown level "turbo"`,
		`,"thinkingMode":"openai","thinkingLevelMap":{"low":" "}`:   "must not be empty",
	}
	for fields, want := range bad {
		src := mk(fields)
		if _, err := Parse([]byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
	}
}

// TestProviderDefaultContextWindow: providers.<name>.defaultContextWindow is
// the window for the provider's models that neither declare one nor are
// reported with one — at least the 16384 minimum, absent leaves the
// assumption (and its startup warning) in place.
func TestProviderDefaultContextWindow(t *testing.T) {
	c, err := Parse([]byte(`{"providers":{"ollama":{"defaultContextWindow":32768}}}`))
	if err != nil || c.Providers["ollama"].DefaultContextWindow != 32768 {
		t.Fatalf("valid defaultContextWindow: %+v %v", c.Providers["ollama"], err)
	}
	_, err = Parse([]byte(`{"providers":{"ollama":{"defaultContextWindow":4096}}}`))
	if err == nil || !strings.Contains(err.Error(), "providers.ollama.defaultContextWindow 4096 below the 16384 minimum") {
		t.Fatalf("below-minimum defaultContextWindow: %v", err)
	}
}

// L-18: EnvRefs includes env: references from an attached project layer's MCP
// servers; Validate rejects empty "env:" refs; applyDefaults opts in local
// providers named by context.summaryModel.
func TestConfigL18Fixes(t *testing.T) {
	// 1. EnvRefs includes c.Project.MCP.Servers.
	c := Default()
	c.Project = &ProjectConfig{
		MCP: MCPConfig{
			Servers: map[string]MCPServer{
				"proj": {
					Command: "npx",
					Env:     map[string]string{"A": "env:PROJ_ENV_SECRET"},
					Headers: map[string]string{"X-Key": "env:PROJ_HDR_SECRET"},
				},
			},
		},
	}
	refs := EnvRefs(c)
	for _, want := range []string{"PROJ_ENV_SECRET", "PROJ_HDR_SECRET"} {
		if !slices.Contains(refs, want) {
			t.Errorf("EnvRefs missing %q: %v", want, refs)
		}
	}

	// 2. Validate rejects empty, whitespace-padded, or malformed env: refs on apiKey fields.
	for _, bad := range []string{
		`{"providers":{"openai":{"apiKey":"env:"}}}`,
		`{"providers":{"openai":{"apiKey":"env:   "}}}`,
		`{"providers":{"openai":{"apiKey":"env: MY_KEY "}}}`,
		`{"providers":{"openai":{"apiKey":"env:FOO=BAR"}}}`,
		`{"web":{"search":{"apiKey":"env:"}}}`,
		`{"web":{"search":{"apiKey":"env: "}}}`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse(%s) succeeded, want error for invalid env: ref", bad)
		}
	}

	// 3. applyDefaults opts in local provider referenced by context.summaryModel
	// and permissions.auto.model.
	parsed, err := Parse([]byte(`{"context":{"summaryModel":"ollama/qwen3:8b"}}`))
	if err != nil {
		t.Fatalf("summaryModel referencing local provider ollama must opt in automatically: %v", err)
	}
	if _, ok := parsed.Providers["ollama"]; !ok {
		t.Fatalf("ollama provider not opted in by context.summaryModel: %+v", parsed.Providers)
	}
	parsedAuto, err := Parse([]byte(`{"permissions":{"auto":{"model":"ollama/qwen3:8b"}}}`))
	if err != nil {
		t.Fatalf("permissions.auto.model referencing local provider ollama must opt in automatically: %v", err)
	}
	if _, ok := parsedAuto.Providers["ollama"]; !ok {
		t.Fatalf("ollama provider not opted in by permissions.auto.model: %+v", parsedAuto.Providers)
	}
}

func TestContextProfileAndTarget(t *testing.T) {
	var zero Config
	if zero.Context.EffectiveProfile() != "auto" || zero.Context.Target() != 120_000 {
		t.Fatalf("defaults: profile=%q target=%d", zero.Context.EffectiveProfile(), zero.Context.Target())
	}
	for _, p := range []string{"auto", "compact", "balanced", "full"} {
		c, err := Parse([]byte(`{"context":{"profile":"` + p + `"}}`))
		if err != nil || c.Context.EffectiveProfile() != p {
			t.Fatalf("profile %q: err=%v got %q", p, err, c.Context.EffectiveProfile())
		}
	}
	for _, tc := range []struct {
		in   string
		want int
	}{{`{"context":{"targetTokens":0}}`, 0}, {`{"context":{"targetTokens":16000}}`, 16000}, {`{"context":{"targetTokens":120000}}`, 120000}} {
		c, err := Parse([]byte(tc.in))
		if err != nil || c.Context.Target() != tc.want {
			t.Fatalf("%s: err=%v target=%d want %d", tc.in, err, c.Context.Target(), tc.want)
		}
	}
	for _, tc := range []struct{ in, want string }{
		{`{"context":{"profile":"invalid"}}`, "context.profile"},
		{`{"context":{"targetTokens":-1}}`, "targetTokens"},
		{`{"context":{"targetTokens":8000}}`, "targetTokens"},
	} {
		if _, err := Parse([]byte(tc.in)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err=%v want containing %q", tc.in, err, tc.want)
		}
	}
}
