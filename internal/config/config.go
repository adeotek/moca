package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const MinContextWindow = 16384

var DefaultShellAllow = []string{"go", "git", "gh", "grep", "rg", "find", "ls", "cat", "head", "tail",
	"wc", "sort", "uniq", "diff", "which", "jq", "mkdir", "sed", "awk",
	"curl", "make", "mise", "python", "pytest", "node", "npm",
	"docker", "kubectl", "terraform", "ansible", "rtk", "graphify"}

// defaultShellAllowWindows is the Windows built-in list. The Unix one names
// tools a PowerShell session does not have by those spellings (`rg` needs its
// own install, `grep` is `Select-String`, `sed` has no PowerShell equivalent),
// so absent a `shell.allow` entry a Windows session prompted for everything —
// measured: `Get-ChildItem`, `Get-Content`, `Select-String`, `Test-Path`,
// `dir`, `type` all asked. Names are lowercase because the analyser lowercases
// the head; a mixed-case entry would be inert before the case fold existed and
// is merely redundant after it. Nothing from the ask-every-time classes
// (hard-deny, `rm` and the removal aliases) is here: LegacyAllowNames drops
// them anyway, and listing one would only pretend.
var defaultShellAllowWindows = []string{
	"get-childitem", "gci", "dir", "ls", "get-content", "gc", "cat", "type", "get-item", "gi",
	"select-string", "sls", "test-path", "resolve-path", "split-path", "join-path",
	"get-location", "gl", "get-date", "get-command", "get-help", "get-module",
	"measure-object", "sort-object", "select-object", "format-table", "format-list",
	"out-string", "convertto-json", "convertfrom-json", "write-output",
	"new-item", "ni", "md", "mkdir", "copy-item", "copy", "cp", "cpi",
	"move-item", "move", "mv", "mi", "rename-item", "ren", "rni",
	"set-content", "add-content", "out-file", "tee-object", "tee",
	"go", "git", "gh", "node", "npm",
}

// DefaultShellAllowFor is the built-in first-word allowlist for goos. It is what
// an absent `shell.allow` resolves to, so a Windows session starts from the
// cmdlets it actually runs instead of prompting for every one of them.
func DefaultShellAllowFor(goos string) []string {
	if goos == "windows" {
		return slices.Clone(defaultShellAllowWindows)
	}
	return slices.Clone(DefaultShellAllow)
}

// BuiltinProviders are always known; config entries with these names
// override fields, they don't need baseUrl/protocol.
var BuiltinProviders = map[string]string{
	"anthropic":   "env:ANTHROPIC_API_KEY",
	"openai":      "env:OPENAI_API_KEY",
	"opencode-go": "env:OPENCODE_API_KEY",
	"opencode":    "env:OPENCODE_API_KEY", // the pay-as-you-go tier: same account key as the go tier; override per provider
	"openrouter":  "env:OPENROUTER_API_KEY",
}

// LocalProviders are built-in providers that need no API key and have no
// static catalog (their models are discovered from the server). Unlike
// BuiltinProviders they exist only when the user opts in — a providers entry,
// or a model reference such as "ollama/llama3.1" — so nothing probes a local
// port for people who never asked. They need no baseUrl or protocol.
var LocalProviders = []string{"ollama"}

// IsLocalProvider reports whether name is one of LocalProviders.
func IsLocalProvider(name string) bool { return slices.Contains(LocalProviders, name) }

// UseProvider makes sure a local provider has an entry (the implicit opt-in
// of a model reference). The Providers map is replaced by a copy, so a caller
// sharing the Config value is not mutated behind its back.
func (c *Config) UseProvider(name string) {
	if _, ok := c.Providers[name]; ok || !IsLocalProvider(name) {
		return
	}
	next := make(map[string]ProviderConfig, len(c.Providers)+1)
	for k, v := range c.Providers {
		next[k] = v
	}
	next[name] = ProviderConfig{Auth: "api_key"}
	c.Providers = next
}

var Protocols = []string{"anthropic-messages", "openai-completions", "openai-responses"}

// ThinkingModes are the thinking knobs a model row may declare
// (providers.<name>.models.<id>.thinkingMode): the vocabulary
// provider.Model.ThinkingMode uses (§5). none = no thinking; openai =
// reasoning_effort on completions / reasoning.effort on responses;
// effort-object = OpenRouter's reasoning:{effort}; adaptive and budget are
// the anthropic-messages modes.
var ThinkingModes = []string{"none", "openai", "effort-object", "adaptive", "budget"}

// OAuthUnsupported lists providers whose subscription OAuth was rejected by
// the phase-7 policy gate (docs/specs/oauth-verification.md): config
// `auth: "oauth"` for one of these is an error citing the reason. openai's
// Sign in with ChatGPT token sharing is supported, so it is not listed.
var OAuthUnsupported = map[string]string{
	"anthropic": "Anthropic does not permit third-party clients to use Claude subscription OAuth (docs/specs/oauth-verification.md); use an API key",
}

// OAuthProviders lists the providers whose subscription OAuth flow is
// implemented — provider/oauth_providers.go holds the endpoint table and a
// provider test pins the two lists together. `auth: "oauth"` for anything
// else is a config error at load, not a request-time surprise with a
// runtime exit code.
var OAuthProviders = []string{"openai"}

type Config struct {
	Model     string `json:"model"`
	ModelHard string `json:"modelHard"`
	// ModelEffort is the effort a fresh session starts at (v0.7.11): empty
	// keeps the model's own default, and --effort still wins over both.
	ModelEffort string `json:"modelEffort,omitempty"`
	// ModelHardEffort is the effort `/hard` escalates to: empty means high,
	// the level it shipped with (§4).
	ModelHardEffort string                    `json:"modelHardEffort,omitempty"`
	Providers       map[string]ProviderConfig `json:"providers"`
	Shell           ShellConfig               `json:"shell"`
	MCP             MCPConfig                 `json:"mcp"`
	Web             WebConfig                 `json:"web"`
	Log             LogConfig                 `json:"log"`
	Snapshot        SnapshotConfig            `json:"snapshot"`
	Context         ContextConfig             `json:"context"`
	TUI             TUIConfig                 `json:"tui"`
	// Permissions holds the user-level mode and rules. Project is the trusted
	// project file's content (set by cmd after the trust decision, never
	// decoded): its permissions block joins the rule layers, its mcp block
	// joins the MCP servers (§4, §10.5).
	Permissions PermissionsConfig `json:"permissions"`
	Skills      SkillsConfig      `json:"skills"`
	Project     *ProjectConfig    `json:"-"`
}

// SkillsConfig is the self-managed project skills switch (SPECS §4/§12). In
// the user config it is the opt-in; in a trusted project file `false` opts the
// repository out and `true` is declarative — it never enables the feature on
// its own (Decisions 2 and 13; ResolveSelfManagedSkills).
type SkillsConfig struct {
	SelfManaged *bool `json:"selfManaged,omitempty"`
	// RecordNudge is the end-of-run recording nudge (SPECS §12.1, v0.7.1). It
	// is on by default; either layer can turn it off with false and no layer
	// needs to turn it on — a project true is declarative, like SelfManaged's.
	RecordNudge *bool `json:"recordNudge,omitempty"`
}

// SelfManagedState is the resolved skills.selfManaged switch (§3.3). Warning
// and Note are user-facing texts the agent emits once per start/resume
// (prepare(), task 3); both are empty for an untrusted workdir, where
// cfg.Project is nil.
type SelfManagedState struct {
	On      bool
	Warning string
	Note    string
}

// ResolveSelfManagedSkills: on only when the user config says true and the
// trusted project file does not say false. A project true never enables it
// alone — it warns a user who has not opted in.
func ResolveSelfManagedSkills(cfg Config) SelfManagedState {
	user := cfg.Skills.SelfManaged
	var proj *bool
	if cfg.Project != nil {
		proj = cfg.Project.Skills.SelfManaged
	}
	userOn := user != nil && *user
	switch {
	case userOn && proj != nil && !*proj:
		return SelfManagedState{Note: "self-managed skills are off in this project: its .moca/config.jsonc sets skills.selfManaged false"}
	case userOn:
		return SelfManagedState{On: true}
	case proj != nil && *proj:
		how := "does not enable it"
		if user != nil {
			how = "sets it false"
		}
		return SelfManagedState{Warning: fmt.Sprintf("this project's .moca/config.jsonc sets skills.selfManaged true, but your user config %s — "+
			"self-managed skills are off; set \"skills\": {\"selfManaged\": true} in %s and restart moca to take part", how, ConfigFile())}
	}
	return SelfManagedState{}
}

// ResolveRecordNudge: the end-of-run recording nudge is on unless a layer sets
// skills.recordNudge false. Unlike selfManaged it needs no opt-in — the
// default is on — so a false is the only value that decides anything, and
// either the user config or the trusted project file can supply it (a project
// true never overrides a user's false).
func ResolveRecordNudge(cfg Config) bool {
	if cfg.Skills.RecordNudge != nil && !*cfg.Skills.RecordNudge {
		return false
	}
	if cfg.Project != nil && cfg.Project.Skills.RecordNudge != nil && !*cfg.Project.Skills.RecordNudge {
		return false
	}
	return true
}

// PermissionsConfig is the permissions block of the user config and, with
// fewer allowed keys, of a project .moca/config.jsonc.
type PermissionsConfig struct {
	DefaultMode string     `json:"defaultMode,omitempty"` // "ask" | "auto" | "yolo" | "plan" (the legacy "default" normalizes to ask)
	Allow       []string   `json:"allow,omitempty"`
	Ask         []string   `json:"ask,omitempty"`
	Deny        []string   `json:"deny,omitempty"`
	Auto        AutoConfig `json:"auto"`
}

// AutoConfig tunes auto mode.
type AutoConfig struct {
	Classifier *bool  `json:"classifier,omitempty"` // default true
	Model      string `json:"model,omitempty"`      // default: config `model`
}

// PermModes are the valid permission modes — the `--mode` flag's values and
// permissions.defaultMode in both config layers (§3, §4). "plan" is the plan
// scope: wherever a mode is consumed it resolves to (ask, plan=true). The
// legacy "default" normalizes to "ask" (CanonicalMode).
var PermModes = []string{"ask", "auto", "yolo", "plan"}

// LegacyPermMode is v0.7.1's name for "ask". Accepted in a config so an
// existing `"defaultMode": "default"` keeps working; never emitted, and never
// listed in an error message.
const LegacyPermMode = "default"

// CanonicalMode maps a mode name to the one moca runs with: the legacy
// "default" is "ask", and "" stays "" (an unset layer has no opinion).
func CanonicalMode(mode string) string {
	if mode == LegacyPermMode {
		return "ask"
	}
	return mode
}

func (p PermissionsConfig) validate(key string) error {
	if p.DefaultMode != "" && !slices.Contains(PermModes, CanonicalMode(p.DefaultMode)) {
		return fmt.Errorf("%s.defaultMode must be one of %s, got %q", key, strings.Join(PermModes, ", "), p.DefaultMode)
	}
	for _, l := range []struct {
		name string
		list []string
	}{{"allow", p.Allow}, {"ask", p.Ask}, {"deny", p.Deny}} {
		for i, r := range l.list {
			if len(strings.Fields(r)) == 0 {
				return fmt.Errorf("%s.%s[%d]: empty rule", key, l.name, i)
			}
		}
	}
	return nil
}

// Efforts are the model effort levels a config may name (modelEffort,
// modelHardEffort). llm.Efforts is the runtime list and config may not import
// llm (it is a leaf that imports nothing internal), so the words are repeated
// here; TestEffortsMatchLLM pins the two lists together.
var Efforts = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// Mode is the user-level default permission mode (§11): permissions.defaultMode,
// else **auto** (v0.7.2 — the allowlist-only mode is `ask` now, and a fresh
// install starts at auto). The legacy top-level `yolo` flag was removed in
// v0.7.11 — `"permissions": {"defaultMode": "yolo"}` is the one way to ask for
// that mode in a config now, and strict decode reports the removed key. A
// configured "plan" is the plan scope — ResolveMode maps any "plan" to
// (ask, plan=true). CLI flags and a trusted project file are applied on top by
// cmd. It may return "plan", which is not an agent.PermMode — resolve through
// ResolveMode/ResolveExecuteMode, never cast.
func (c Config) Mode() string {
	if c.Permissions.DefaultMode != "" {
		return CanonicalMode(c.Permissions.DefaultMode)
	}
	return "auto"
}

// ResolveMode resolves a run's permission mode and plan scope (§3): an
// explicit flag value wins — "plan" is the plan scope at the default mode —
// else a trusted project file's defaultMode (the project layer wins over the
// user's), else the config's mode. A configured or flagged "plan" always
// resolves to (default, plan=true), so it never counts as yolo for the trust
// decision either. Shared by the CLI front ends and the ACP server.
func ResolveMode(flag string, c Config) (string, bool) {
	return resolveMode(flag, c, false)
}

// ResolveExecuteMode is ResolveMode for `moca execute` (§3): executing a plan
// is plan-exiting, so a configured layer whose mode is "plan" is skipped and
// the next layer decides — a project plan over a user auto runs at auto. The
// flag cannot be "plan" here (parseArgs rejects execute + --mode plan).
func ResolveExecuteMode(flag string, c Config) string {
	mode, _ := resolveMode(flag, c, true)
	return mode
}

// resolveMode walks flag → trusted project → user; skipPlan drops a layer
// whose value is "plan". A "plan" that decides is the plan scope.
func resolveMode(flag string, c Config, skipPlan bool) (string, bool) {
	for _, mode := range []string{flag, c.Project.Mode(), c.Mode()} {
		if mode == "" || skipPlan && mode == "plan" {
			continue
		}
		if mode == "plan" {
			return "ask", true
		}
		return CanonicalMode(mode), false
	}
	return "auto", false
}

// ClassifierOn reports whether auto mode consults the classifier (default on).
func (a AutoConfig) ClassifierOn() bool { return a.Classifier == nil || *a.Classifier }

type ProviderConfig struct {
	Auth     string            `json:"auth"`               // "api_key" | "oauth"
	APIKey   string            `json:"apiKey,omitempty"`   // must be "env:VAR"
	BaseURL  string            `json:"baseUrl,omitempty"`  // overrides every protocol's base URL
	BaseURLs map[string]string `json:"baseUrls,omitempty"` // per-protocol override (opencode-go's dual URLs)
	Protocol string            `json:"protocol,omitempty"` // custom providers: default protocol of its models
	// DefaultContextWindow is the context window for this provider's models
	// that neither declare contextWindow themselves nor are reported with one
	// by the server — Ollama's num_ctx-less Modelfiles above all. A configured
	// value replaces the 16384 assumption (and its startup warning); an
	// explicit per-model contextWindow and a server-reported num_ctx both win.
	DefaultContextWindow int                      `json:"defaultContextWindow,omitempty"`
	Models               map[string]ModelOverride `json:"models,omitempty"`
}

type ModelOverride struct {
	Protocol        string      `json:"protocol,omitempty"`
	ContextWindow   int         `json:"contextWindow,omitempty"`
	MaxOutputTokens int         `json:"maxOutputTokens,omitempty"`
	Cost            *CostConfig `json:"cost,omitempty"`
	// Temperature, when set, is sent as the request's `temperature` on every
	// protocol that accepts one (0..2; 0..1 on anthropic-messages). Absent
	// sends nothing and leaves the provider's default alone.
	Temperature *float64 `json:"temperature,omitempty"`
	// ThinkingMode overrides the row's thinking knob (§5) and
	// ThinkingLevelMap its level → wire-value map — the escape hatch for a
	// model whose server does not publish its reasoning levels (a custom
	// OpenAI-compatible server, or an Ollama model discovery mis-reads).
	// A level map requires a thinking mode other than none.
	ThinkingMode     string            `json:"thinkingMode,omitempty"`
	ThinkingLevelMap map[string]string `json:"thinkingLevelMap,omitempty"`
}

type CostConfig struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

type ShellConfig struct {
	Allow []string `json:"allow"`
}

// WebConfig configures the web tool (§4, rev 19). fetch needs no config.
type WebConfig struct {
	// Enabled is the web tool switch: absent means on. false turns the tool
	// off for good (the agent leaves it out of the session registry and
	// webTool.Run refuses a hand-issued call, §10) — an air-gapped run then
	// reaches neither the network nor a missing search key. --no-web
	// overrides it for one process.
	Enabled *bool           `json:"enabled,omitempty"`
	Search  WebSearchConfig `json:"search"`
}

// IsEnabled reports whether the web tool is on: an absent key is true.
func (w WebConfig) IsEnabled() bool { return w.Enabled == nil || *w.Enabled }

type WebSearchConfig struct {
	Provider string `json:"provider,omitempty"` // "tavily" (default; keyless when apiKey is omitted) | "exa"
	APIKey   string `json:"apiKey,omitempty"`   // must be "env:VAR"; optional for tavily, required for exa
}

// LogConfig configures the diagnostic log (SPECS §13.5): a metadata-only
// logfmt file per process under <state>/logs. MOCA_LOG overrides level.
type LogConfig struct {
	Level string `json:"level,omitempty"` // "info" (default) | "debug" | "off"
}

type MCPConfig struct {
	IdleTimeout int                  `json:"idleTimeout"` // seconds
	Servers     map[string]MCPServer `json:"servers"`
}

type MCPServer struct {
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	URL         string            `json:"url,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Description string            `json:"description,omitempty"`
	Approve     []string          `json:"approve,omitempty"`
}

type SnapshotConfig struct {
	RetentionDays *int `json:"retentionDays,omitempty"` // nil → 30; 0 → forever
}

// TUIConfig holds the interactive front end's few knobs.
type TUIConfig struct {
	// Notify is how the TUI signals a finished long run or a waiting approval
	// while the terminal is unfocused: "osc9" (desktop notification escape),
	// "bell", or "off".
	Notify string `json:"notify"`
	// Theme overrides scrollback/status colors. Every field is optional; an
	// empty value keeps the built-in default (internal/tui/theme.go).
	Theme ThemeConfig `json:"theme"`
}

// ThemeConfig overrides the TUI's colors (§3.5, §4). Both `light` and `dark`
// sub-objects exist because moca picks a variant from the terminal's reported
// background; a `both` sub-object applies to whichever variant the terminal
// reports and is the common case for a color that reads well on either. A
// key's precedence is per-key and per-variant: `light`/`dark` for the reported
// theme, else `both`, else the built-in default. The block is user-only: a
// project file cannot carry colors (§4).
type ThemeConfig struct {
	Light ThemeColors `json:"light"`
	Dark  ThemeColors `json:"dark"`
	Both  ThemeColors `json:"both"`
}

// ThemeColors is one variant's color overrides — every field a #rrggbb hex or
// an ANSI color number ("1", "208", …), empty = keep the default.
// internal/tui uses this type as its palette (tui.Colors); every field needs a
// built-in default in tui.DefaultTheme (TestDefaultThemeComplete).
type ThemeColors struct {
	// Scrollback bands (message_style.go).
	UserBg  string `json:"userBg,omitempty"`
	UserFg  string `json:"userFg,omitempty"`
	RespBg  string `json:"respBg,omitempty"`
	RespFg  string `json:"respFg,omitempty"`
	CodeBg  string `json:"codeBg,omitempty"`
	CodeFg  string `json:"codeFg,omitempty"`
	Muted   string `json:"muted,omitempty"`   // thinking/tool/notice lines
	Error   string `json:"error,omitempty"`   // error: lines
	Warning string `json:"warning,omitempty"` // warning: lines, `?` prompts
	Accent  string `json:"accent,omitempty"`  // welcome product name, pager selection
	Plan    string `json:"plan,omitempty"`    // plan-mode notice
	HelpCmd string `json:"helpCmd,omitempty"` // /help's command column (v0.7.11)
	DiffAdd string `json:"diffAdd,omitempty"` // edit-diff added lines
	DiffDel string `json:"diffDel,omitempty"` // edit-diff removed lines
	// Status-bar roles (status_style.go): a #rrggbb hex or ANSI number per segment.
	// statusMode also colors the default-mode badge.
	StatusMode   string `json:"statusMode,omitempty"`
	StatusModel  string `json:"statusModel,omitempty"`
	StatusEffort string `json:"statusEffort,omitempty"`
	StatusPct    string `json:"statusPct,omitempty"`
	StatusHint   string `json:"statusHint,omitempty"`
	StatusCwd    string `json:"statusCwd,omitempty"`
	StatusBranch string `json:"statusBranch,omitempty"`
	StatusCost   string `json:"statusCost,omitempty"`
	StatusMuted  string `json:"statusMuted,omitempty"`
	StatusSep    string `json:"statusSep,omitempty"`
	// Mode badges + context-pressure colors.
	BadgeAuto string `json:"badgeAuto,omitempty"`
	BadgePlan string `json:"badgePlan,omitempty"`
	BadgeYolo string `json:"badgeYolo,omitempty"`
	PctWarn   string `json:"pctWarn,omitempty"` // context percent ≥ 70%
	PctHot    string `json:"pctHot,omitempty"`  // at/past the compact trigger
}

// NotifyModes are the valid tui.notify values.
var NotifyModes = []string{"osc9", "bell", "off"}

// themeHexRe matches a #rrggbb color (the form the built-in defaults use;
// bare ANSI numbers are the short form).
var themeHexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// validateTheme checks the user config's tui.theme block. Every
// non-empty value must be a #rrggbb hex or an ANSI color number (0-255);
// empty keeps the built-in default (internal/tui/theme.go).
func validateTheme(key string, t ThemeConfig) error {
	for _, v := range []struct {
		name string
		c    ThemeColors
	}{{"light", t.Light}, {"dark", t.Dark}, {"both", t.Both}} {
		if err := validateThemeColors(key+"."+v.name, v.c); err != nil {
			return err
		}
	}
	return nil
}

// validateThemeColors walks ThemeColors' fields, so adding a role cannot
// silently skip validation (the json tag is the key users write).
func validateThemeColors(key string, c ThemeColors) error {
	rv := reflect.ValueOf(c)
	rt := rv.Type()
	for i := range rt.NumField() {
		name := strings.TrimSuffix(rt.Field(i).Tag.Get("json"), ",omitempty")
		if err := validateColor(key+"."+name, rv.Field(i).String()); err != nil {
			return err
		}
	}
	return nil
}

// validateColor accepts a #rrggbb hex or an ANSI color number 0-255.
func validateColor(key, v string) error {
	if v == "" || themeHexRe.MatchString(v) {
		return nil
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 255 {
		return nil
	}
	return fmt.Errorf("%s: %q must be a #rrggbb color or an ANSI color number 0-255", key, v)
}

type ContextConfig struct {
	ReserveTokens    int `json:"reserveTokens"`
	KeepRecentTokens int `json:"keepRecentTokens"`
	MaxSteps         int `json:"maxSteps"`
	// ProgressNudgeAt: the tool-batch count after which a run that has not
	// created or edited a file gets one §14 progress nudge. nil = the default
	// (DefaultProgressNudgeAt), 0 disables the nudge — a pointer so an
	// explicit 0 is distinguishable from an absent key.
	ProgressNudgeAt *int `json:"progressNudgeAt"`
	// CompactAtPercent is the operating trigger as a percent of the effective
	// window (§14.1). nil = DefaultCompactAtPercent; 0 selects the reserve
	// trigger; nonzero values are 1..80.
	CompactAtPercent *int `json:"compactAtPercent"`
	// MaxWindowTokens caps the effective working window (§14.1). nil or 0 =
	// the advertised model window (no cap — the default); nonzero values are
	// >= 16000. A cap is opt-in: silently running a 1M model at 300K was the
	// v0.8.3 default this key lost.
	MaxWindowTokens *int `json:"maxWindowTokens"`
	// SummaryModel is the dedicated compaction summarizer, provider/model.
	// Empty resolves the configured `model`, then the active model.
	SummaryModel string `json:"summaryModel"`
	// Meter toggles the per-batch [meter: …] notice (default on; nil = on).
	Meter *bool `json:"meter"`
	// MaxInputTokens and MaxWallSeconds are opt-in run ceilings (0 = off;
	// negative values are refused). Reaching either wraps the run up cleanly.
	MaxInputTokens int `json:"maxInputTokens"`
	MaxWallSeconds int `json:"maxWallSeconds"`
	// CacheKeepaliveSeconds refreshes an Anthropic ephemeral cache during a
	// long blocking shell call: nil = 240 s, 0 disables, valid 0..299.
	CacheKeepaliveSeconds *int `json:"cacheKeepaliveSeconds"`
	// Profile selects the context-hygiene strategy: "auto" (default),
	// "compact", "balanced", or "full". Empty resolves to "auto".
	Profile string `json:"profile"`
	// TargetTokens is the soft working-set ceiling for the "balanced" profile
	// (nil = DefaultTargetTokens = 120000; 0 disables the soft target; nonzero
	// values must be >= 16000). Ignored in "full" and when >= Trigger().
	TargetTokens *int `json:"targetTokens"`
}

// DefaultContextProfile is the resolved strategy when context.profile is
// absent: the policy resolver picks compact or balanced from the window.
const DefaultContextProfile = "auto"

// ContextProfiles lists the accepted context.profile values.
var ContextProfiles = []string{"auto", "compact", "balanced", "full"}

// DefaultTargetTokens is the balanced profile's soft working-set target when
// context.targetTokens is absent.
const DefaultTargetTokens = 120_000

// EffectiveProfile resolves the configured profile: an empty value is "auto".
func (c ContextConfig) EffectiveProfile() string {
	if c.Profile == "" {
		return DefaultContextProfile
	}
	return c.Profile
}

// Target resolves the soft target: absent = DefaultTargetTokens, 0 = disabled.
func (c ContextConfig) Target() int {
	if c.TargetTokens == nil {
		return DefaultTargetTokens
	}
	return *c.TargetTokens
}

// DefaultCacheKeepaliveSeconds is the cache keepalive interval when the key
// is absent.
const DefaultCacheKeepaliveSeconds = 240

// CacheKeepalive resolves the keepalive interval: absent = 240 s, 0 = off.
func (c ContextConfig) CacheKeepalive() time.Duration {
	secs := DefaultCacheKeepaliveSeconds
	if c.CacheKeepaliveSeconds != nil {
		secs = *c.CacheKeepaliveSeconds
	}
	if secs <= 0 {
		return 0
	}
	return time.Duration(secs) * time.Second
}

// MeterEnabled reports whether the per-batch meter notice is on: absent
// defaults to true; an explicit false disables it.
func (c ContextConfig) MeterEnabled() bool { return c.Meter == nil || *c.Meter }

// DefaultCompactAtPercent is the operating trigger when
// context.compactAtPercent is absent.
const DefaultCompactAtPercent = 75

// CompactPercent resolves the operating trigger percentage: the configured
// value, else the default. 0 means the reserve trigger.
func (c ContextConfig) CompactPercent() int {
	if c.CompactAtPercent == nil {
		return DefaultCompactAtPercent
	}
	return *c.CompactAtPercent
}

// MaxWindow resolves the effective-window cap: the configured value, else 0 —
// the advertised model window. No cap is the default; a working-window limit
// is a cost/quality decision the user opts into.
func (c ContextConfig) MaxWindow() int {
	if c.MaxWindowTokens == nil {
		return 0
	}
	return *c.MaxWindowTokens
}

// DefaultProgressNudgeAt is the §14 progress nudge's threshold when
// context.progressNudgeAt is absent.
const DefaultProgressNudgeAt = 12

// ProgressNudge resolves the §14 progress-nudge threshold: the configured
// value, else the default; 0 (or below) means the nudge is off.
func (c ContextConfig) ProgressNudge() int {
	if c.ProgressNudgeAt == nil {
		return DefaultProgressNudgeAt
	}
	return *c.ProgressNudgeAt
}

func (c Config) RetentionDays() int {
	if c.Snapshot.RetentionDays == nil {
		return 30
	}
	return *c.Snapshot.RetentionDays
}

func Default() Config {
	c := Config{}
	c.applyDefaults()
	return c
}

func (c *Config) applyDefaults() {
	if c.Providers == nil {
		c.Providers = map[string]ProviderConfig{}
	}
	for name, key := range BuiltinProviders {
		p := c.Providers[name]
		if p.Auth == "" {
			p.Auth = "api_key"
		}
		if p.Auth == "api_key" && p.APIKey == "" {
			p.APIKey = key
		}
		c.Providers[name] = p
	}
	for _, q := range []string{c.Model, c.ModelHard, c.Context.SummaryModel, c.Permissions.Auto.Model} {
		if p, _, err := SplitModel(q); err == nil {
			c.UseProvider(p)
		}
	}
	for _, name := range LocalProviders {
		if p, ok := c.Providers[name]; ok && p.Auth == "" {
			p.Auth = "api_key"
			c.Providers[name] = p
		}
	}
	if c.Shell.Allow == nil {
		c.Shell.Allow = DefaultShellAllowFor(runtime.GOOS)
	}
	if c.MCP.IdleTimeout == 0 {
		c.MCP.IdleTimeout = 600
	}
	if c.Context.ReserveTokens == 0 {
		c.Context.ReserveTokens = 32768
	}
	if c.Context.KeepRecentTokens == 0 {
		c.Context.KeepRecentTokens = 20000
	}
	if c.Context.MaxSteps == 0 {
		c.Context.MaxSteps = 40
	}
	if c.TUI.Notify == "" {
		c.TUI.Notify = "osc9"
	}
	if c.Web.Search.Provider == "" {
		c.Web.Search.Provider = "tavily"
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
}

// Load reads and parses path. A missing file yields Default().
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	c, err := Parse(data)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func Parse(data []byte) (Config, error) {
	std, err := Standardize(data)
	if err != nil {
		return Config{}, err
	}
	var c Config
	dec := json.NewDecoder(bytes.NewReader(std))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Config{}, removedYolo(std, withPosition(data, err))
	}
	// T-7: Decode reads one value and stops — `{...} {...}` or `{...} junk`
	// used to parse as the first object with the rest silently dropped.
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		return Config{}, fmt.Errorf("%s: trailing content after the config object", "config")
	}
	c.applyDefaults()
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// removedYolo completes strict decode's error for the top-level `yolo` key
// v0.7.11 removed: "unknown field" alone does not say what to do, and the fix
// depends on the value. The v0.7.10 sample shipped `false`, which changed
// nothing and is a deletion; only `true` moves to permissions.defaultMode —
// advice a `false` config must never be handed.
func removedYolo(std []byte, err error) error {
	var legacy struct {
		Yolo *bool `json:"yolo"`
	}
	if !strings.HasSuffix(err.Error(), `unknown field "yolo"`) || json.Unmarshal(std, &legacy) != nil || legacy.Yolo == nil {
		return err
	}
	if *legacy.Yolo {
		return fmt.Errorf(`%w: removed in v0.7.11 — replace it with "permissions": {"defaultMode": "yolo"}`, err)
	}
	return fmt.Errorf("%w: removed in v0.7.11 — delete the line (false changed nothing)", err)
}

func withPosition(src []byte, err error) error {
	var off int64 = -1
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &se):
		off = se.Offset
	case errors.As(err, &te):
		off = te.Offset
	}
	if off < 0 {
		// Decoder.DisallowUnknownFields reports a plain error with no offset.
		// The field name is still in the message, so point at its first
		// occurrence: every unknown key's error carries line:col, and a
		// search for the key is the only handle the decoder leaves.
		if field := unknownField(err); field != "" {
			if i := bytes.Index(src, []byte(`"`+field+`"`)); i >= 0 {
				off = int64(i)
			}
		}
	}
	if off < 0 {
		return err
	}
	line, col := 1, 1
	for _, b := range src[:min(int(off), len(src))] {
		if b == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	return fmt.Errorf("%d:%d: %w", line, col, err)
}

// unknownField extracts the field name from encoding/json's
// `json: unknown field "name"` error; any other error returns "".
func unknownField(err error) string {
	const marker = `unknown field "`
	s := err.Error()
	i := strings.Index(s, marker)
	if i < 0 {
		return ""
	}
	rest := s[i+len(marker):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func SplitModel(q string) (string, string, error) {
	p, m, ok := strings.Cut(q, "/")
	if !ok || p == "" || m == "" {
		return "", "", fmt.Errorf("model %q must be provider-qualified: provider/model (e.g. opencode-go/glm-5.3-flash)", q)
	}
	return p, m, nil
}

// Validate checks structure only. Whether a built-in provider knows a model
// id is checked by provider.Registry (it owns the catalog).
func (c Config) Validate() error {
	if err := c.Permissions.validate("permissions"); err != nil {
		return err
	}
	for _, e := range []struct{ key, val string }{{"modelEffort", c.ModelEffort}, {"modelHardEffort", c.ModelHardEffort}} {
		if e.val != "" && !slices.Contains(Efforts, e.val) {
			return fmt.Errorf("%s must be one of %s, got %q", e.key, strings.Join(Efforts, ", "), e.val)
		}
	}
	for _, q := range []string{c.Model, c.ModelHard} {
		if q == "" {
			continue
		}
		p, _, err := SplitModel(q)
		if err != nil {
			return err
		}
		if _, ok := c.Providers[p]; !ok {
			return fmt.Errorf("model %q: unknown provider %q (known: %s)", q, p, strings.Join(c.providerNames(), ", "))
		}
	}
	for name, p := range c.Providers {
		switch p.Auth {
		case "api_key":
			// apiKey is an optional env indirection: omitted, the provider
			// resolves from the credential store (a key saved with /login or
			// `moca login <provider>`), which also wins over the env value
			// when both exist.
			if p.APIKey != "" && !isValidEnvRef(p.APIKey) {
				return fmt.Errorf("providers.%s.apiKey must be an env: reference (e.g. \"env:MY_KEY\"), never a literal (omit it to rely on the key stored by /login)", name)
			}
		case "oauth":
			if reason, ok := OAuthUnsupported[name]; ok {
				return fmt.Errorf("providers.%s.auth \"oauth\" is not available: %s", name, reason)
			}
			if !slices.Contains(OAuthProviders, name) {
				return fmt.Errorf("providers.%s.auth \"oauth\" is not available: no OAuth support for this provider; set \"api_key\"", name)
			}
		default:
			return fmt.Errorf("providers.%s.auth must be \"api_key\" or \"oauth\", got %q", name, p.Auth)
		}
		_, builtin := BuiltinProviders[name]
		builtin = builtin || IsLocalProvider(name)
		if !builtin && p.BaseURL == "" && len(p.BaseURLs) == 0 {
			return fmt.Errorf("providers.%s: custom provider needs baseUrl and protocol", name)
		}
		if p.Protocol != "" && !slices.Contains(Protocols, p.Protocol) {
			return fmt.Errorf("providers.%s.protocol %q unknown (want %s)", name, p.Protocol, strings.Join(Protocols, "|"))
		}
		if !builtin && p.Protocol == "" {
			return fmt.Errorf("providers.%s: custom provider needs protocol", name)
		}
		if p.DefaultContextWindow != 0 && p.DefaultContextWindow < MinContextWindow {
			return fmt.Errorf("providers.%s.defaultContextWindow %d below the %d minimum", name, p.DefaultContextWindow, MinContextWindow)
		}
		for mid, m := range p.Models {
			if m.Protocol != "" && !slices.Contains(Protocols, m.Protocol) {
				return fmt.Errorf("providers.%s.models.%s.protocol %q unknown", name, mid, m.Protocol)
			}
			if !builtin && m.ContextWindow == 0 {
				return fmt.Errorf("providers.%s.models.%s: custom models must declare contextWindow", name, mid)
			}
			if m.ContextWindow != 0 && m.ContextWindow < MinContextWindow {
				return fmt.Errorf("providers.%s.models.%s: contextWindow %d below the %d minimum", name, mid, m.ContextWindow, MinContextWindow)
			}
			if m.ThinkingMode != "" && !slices.Contains(ThinkingModes, m.ThinkingMode) {
				return fmt.Errorf("providers.%s.models.%s.thinkingMode %q unknown (want %s)", name, mid, m.ThinkingMode, strings.Join(ThinkingModes, "|"))
			}
			for lvl, wire := range m.ThinkingLevelMap {
				if !slices.Contains(Efforts, lvl) {
					return fmt.Errorf("providers.%s.models.%s.thinkingLevelMap: unknown level %q (want %s)", name, mid, lvl, strings.Join(Efforts, ", "))
				}
				if strings.TrimSpace(wire) == "" {
					return fmt.Errorf("providers.%s.models.%s.thinkingLevelMap.%s must not be empty", name, mid, lvl)
				}
			}
			if t := m.Temperature; t != nil && (*t < 0 || *t > 2) {
				return fmt.Errorf("providers.%s.models.%s.temperature %g out of range (0..2; 0..1 on anthropic-messages)", name, mid, *t)
			}
		}
	}
	if c.Context.MaxSteps < 1 || c.Context.ReserveTokens < 1 || c.Context.KeepRecentTokens < 1 {
		return fmt.Errorf("context: reserveTokens, keepRecentTokens and maxSteps must be positive")
	}
	if c.Context.MaxInputTokens < 0 {
		return fmt.Errorf("context.maxInputTokens must be >= 0 (0 disables)")
	}
	if c.Context.MaxWallSeconds < 0 {
		return fmt.Errorf("context.maxWallSeconds must be >= 0 (0 disables)")
	}
	if p := c.Context.CacheKeepaliveSeconds; p != nil && (*p < 0 || *p >= 300) {
		return fmt.Errorf("context.cacheKeepaliveSeconds must be 0 (off) or 1..299, got %d", *p)
	}
	if p := c.Context.CompactAtPercent; p != nil && (*p < 0 || *p > 80) {
		return fmt.Errorf("context.compactAtPercent must be 0 (reserve trigger) or 1..80, got %d", *p)
	}
	if p := c.Context.MaxWindowTokens; p != nil && *p != 0 && *p < 16000 {
		return fmt.Errorf("context.maxWindowTokens must be 0 (advertised window) or at least 16000, got %d", *p)
	}
	if p := c.Context.Profile; p != "" && !slices.Contains(ContextProfiles, p) {
		return fmt.Errorf("context.profile %q unknown (want %s)", p, strings.Join(ContextProfiles, "|"))
	}
	if p := c.Context.TargetTokens; p != nil && *p != 0 && *p < 16000 {
		return fmt.Errorf("context.targetTokens must be 0 (disabled) or at least 16000, got %d", *p)
	}
	if m := c.Context.SummaryModel; m != "" {
		p, _, err := SplitModel(m)
		if err != nil {
			return fmt.Errorf("context.summaryModel: %w", err)
		}
		if _, ok := c.Providers[p]; !ok {
			return fmt.Errorf("context.summaryModel %q names unknown provider %q", m, p)
		}
	}
	if c.Context.ProgressNudgeAt != nil && *c.Context.ProgressNudgeAt < 0 {
		return fmt.Errorf("context.progressNudgeAt must be >= 0 (0 disables the progress nudge, absent = %d)", DefaultProgressNudgeAt)
	}
	if !slices.Contains(NotifyModes, c.TUI.Notify) {
		return fmt.Errorf("tui.notify %q unknown (want %s)", c.TUI.Notify, strings.Join(NotifyModes, "|"))
	}
	if err := validateTheme("tui.theme", c.TUI.Theme); err != nil {
		return err
	}
	if c.Snapshot.RetentionDays != nil && *c.Snapshot.RetentionDays < 0 {
		return fmt.Errorf("snapshot.retentionDays must be >= 0")
	}
	if c.MCP.IdleTimeout < 0 {
		return fmt.Errorf("mcp.idleTimeout must not be negative (0 means the default, 600)")
	}
	for name, s := range c.MCP.Servers {
		if (s.Command == "") == (s.URL == "") {
			return fmt.Errorf("mcp.servers.%s: exactly one of command (stdio) or url (streamable HTTP)", name)
		}
	}
	switch c.Web.Search.Provider {
	case "tavily", "exa":
	default:
		return fmt.Errorf("web.search.provider %q unknown (want tavily|exa)", c.Web.Search.Provider)
	}
	if k := c.Web.Search.APIKey; k != "" && !isValidEnvRef(k) {
		return fmt.Errorf("web.search.apiKey must be an env: reference (e.g. \"env:TAVILY_API_KEY\"), never a literal")
	}
	if c.Web.Search.Provider == "exa" && c.Web.Search.APIKey == "" {
		return fmt.Errorf("web.search: provider \"exa\" needs apiKey (an env: reference) — exa has no keyless mode; tavily works without a key")
	}
	switch c.Log.Level {
	case "info", "debug", "off":
	default:
		return fmt.Errorf("log.level %q unknown (want info|debug|off)", c.Log.Level)
	}
	return nil
}

func (c Config) providerNames() []string {
	var n []string
	for k := range c.Providers {
		n = append(n, k)
	}
	slices.Sort(n)
	return n
}
