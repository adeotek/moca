# Graph Report - moca  (2026-12-31)

## Corpus Check
- 1094 files · ~1,100,079 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 40 file(s) not represented in the graph (top: .jsonc 17, (none) 14, .jsonl 5)

## Summary
- 9403 nodes · 42802 edges · 652 communities (546 shown, 106 thin omitted)
- Extraction: 76% EXTRACTED · 24% INFERRED · 0% AMBIGUOUS · INFERRED: 10286 edges (avg confidence: 0.87)
- Token cost: 274,851 input · 109,990 output

## Graph Freshness
- Built from commit: `79e98d8f`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- time.Time
- Manager
- newScript
- startClient
- 15. Verification status & known items
- with
- Server
- Start
- testing.T
- Word
- Journal
- DefaultTheme
- .Put
- update/update.go
- protocol.go
- RenderStatus
- net/http.Header
- Mo Coding Agent (moca)
- Registry
- tuigate_test.go
- Start
- SPECS.md — moca normative spec (v0.5.0-beta)
- 11.3 The classifier (`Env.Judge`)
- 11.0 Modes, rules, auto, classifier (v0.4.0-beta)
- newAgentModel
- startClient
- Resume
- NewManager
- §11 Permissions
- TUI
- .Run
- Changelog
- oauth_test.go
- NewJail
- session
- drained
- Changelog
- opencode-go provider
- 10. Tools (eight, frozen)
- psSidecar
- sseServer
- newSubdirHintTracker
- seedSkills
- Shell
- .emit
- Run
- reference/engine.go
- Release CI Packaging
- startStdio
- time.Duration
- newModel
- Import direction rule
- writeCfg
- ChangesetJournalPath
- format/summary.go
- Agent
- applyEdit
- BuildState
- prepare
- stdioTransport
- keyCatalog
- newModel
- Skill
- startOff
- lock_windows_test.go
- contextgate_test.go
- release v0.4.0.beta
- v0.7.2 (2026-10-21)
- net/http.Request
- Parse
- schema_test.go
- system-prompt.md
- Policy
- moca — privacy statement
- keyCatalog
- Conn
- branding_test.go
- .Run
- shell_windows_rules.go
- rpc_test.go
- StartOptions
- Env
- testOptions
- version
- Metrics
- simulate
- Input
- go_pkg_flag
- Default
- Client
- psSidecar
- Compare
- v0.4.0-beta (2026-10-12)
- goalgate_test.go
- .prepareRequest
- rpc_test.go
- go_pkg_flag
- ci.yml
- JournalUse
- attributes
- Config
- 14. Agent loop
- endUpdate
- state.go
- conform
- v0.1.0-alpha (2026-10-07)
- rpc.go
- run
- TestACPGate
- report/main.go
- LoadProject
- net/http.Client
- agent.go
- webFetch
- TestExitLabelAndQuitAliasesInDropdownAndHelp
- Client
- v0.7.11 (2026-10-27)
- Fork
- flock/lock_windows.go
- 3. CLI surface (as implemented)
- v0.8.0 (2026-11-13)
- update_skills_test.go
- update_skills_test.go
- runOneShot
- v0.7.2 (2026-10-21)
- testClient
- fixture/release.go
- What is transmitted, and to whom
- 2. openai — decision: `ship oauth` (Sign in with ChatGPT — open-source token sharing)
- Benchmarks
- AGENTS.md — moca
- fixture/order.go
- conform
- Render
- ledger CLI specification
- BuildSystemPrompt
- fixture/cmd/inventory/main.go
- moca -p one-shot run
- tui/format.go
- v0.8.1 (2026-11-14)
- v0.4.0-beta (2026-10-12)
- CostConfig
- Contributing
- TestSpecsPackageCount
- shell_confinement_test.go
- structural interfaces pattern
- Main
- Anthropic: third-party subscription OAuth not permitted
- ModelsCache
- v0.8.0 (2026-11-13)
- .Guard
- Security policy
- openai decision: ship oauth (Sign in with ChatGPT)
- fixture/order.go
- permission_test.go
- moca/update_test.go
- v0.8.1 (2026-11-14)
- v0.7.11 (2026-10-27)
- TestAuthenticate
- 9.5 ACP server (`moca acp`)
- External tools — rtk, graphify, and the skills ecosystem
- live probe outcomes (discovery, invalid_client, Cloudflare 403)
- FirstDivergence
- Start
- Discover
- status_style.go
- expand
- internal/applog
- pathlib
- SPECS.md — moca spec document
- node ID = {stem}_{entity}, full repo-relative stem
- tmpBinaryRefusalHint
- graphify.analyze.graph_diff after Step 4
- ledger/summary_test.go
- TestRecordNudgeTextIsInjectionAware
- evals/run.sh
- Find
- runOneShot
- make vet (go vet + gofmt -l)
- calls edges: caller = source, callee = target
- six-enum file_type rule
- Task
- applyEdit
- Create
- reference/codes.go
- TestDropdownEnterRunsTheExactName
- ClearReport
- testClient
- reference/stats.go
- cmd/moca/main.go (run() testable core)
- Answer
- Model
- moca acp serves ACP v1
- extraction-spec.md
- Instrumented baseline — A3 (2026-10-17)
- rtk/SKILL.md
- Arrange-Act-Assert with xUnit/NSubstitute
- claude-review.md
- acpgate/run.sh
- bugfix/check.sh
- feature/check.sh
- largefile/check.sh
- plan/check.sh
- refactor/check.sh
- vague/check.sh
- web/check.sh
- contextgate/run.sh
- JournalUse
- admit_test.go
- defaultKeyMaps
- redact.go
- LatestGoal
- High Findings
- Skills Inject Paste Reference
- Docs pointers: docs/specs/external-tools.md covers rtk and graphify allowlist rules and the cross-tool skills and prompts ecosystem; docs/specs/oauth-verification.md is the binding OAuth policy gate with anthropic API key only and openai subscription login; SPECS.md still cites docs/reviews review docs that were deleted so do not chase them
- Exactly eight frozen tools with the web tool joining in DESIGN rev 19; schemas are golden at internal/tools/testdata/schemas.golden.json; changing a schema is a v2 discussion and description-only edits from rev 21 are batched into one golden update because each costs every user a prompt-cache reset
- Layout: entrypoint cmd/moca/main.go with run as the testable core; sibling files handle the p flag, the TUI, login, mcp and update subcommands
- github.com/adeotek/moca
- .github/workflows/ci.yml (CI gate)
- graphify workflow in this repo: a knowledge graph at graphify-out with god nodes and community structure and cross-file relationships; for codebase questions first run graphify query when the graph json exists, graphify path for relationships, graphify explain for focused concepts; dirty graphify-out files are expected after hooks or incremental updates and are not a reason to skip; use the wiki index for broad navigation when it exists; read the graph report only for broad architecture review; run graphify update after modifying code as an AST-only pass with no API cost; the installed graphify skill or instructions come first whenever the user types the graphify slash command
- Ground truth rules: docs/specs/SPECS.md is the living normative description of what is implemented today covering the CLI contract, config keys, wire behavior, tools and agent loop; update it in the same PR as any behavior change per its section 16; when it and DESIGN.md disagree SPECS wins for the current code; DESIGN.md is the v1 contract and README.md is user-facing
- Logging: packages call standard log/slog directly; internal applog with the file handler, redaction and caps is imported only by cmd/moca; log metadata only, never prompts, file contents, command text or secrets per SPECS section 13.5
- make release (5 cross-compiled binaries in dist/)
- make test (go test -race)
- AGENTS.md headline: one Go binary, a minimal TUI coding agent at github.com/adeotek/moca with binary name moca; 220 Go files across 12 internal packages
- Secrets rules: config apiKey must be an env VAR reference with literals rejected; the env file and key files are gitignored and never committed
- Single package or test via go test with the package path run flag race count
- config.Standardize for JSONC preserves byte offsets so decode errors keep the original line col; the internal config testdata example jsonc file is the byte-exact DESIGN section 12 fixture
- The system prompt is built once per run and stored in the session, never rebuilt; its fixed text is the embedded internal agent system-prompt.md file with token slots rendered at start
- Thinking blocks and signatures are model-bound; cross-provider transforms happen in the agent before each request per SPECS section 14
- Richer activity row with tool operand, streamed-token estimate and queued steering count; pager search; an approval pending marker; shift-tab cycles effort; a desktop notification or bell for a finished long run or a waiting approval while the terminal is unfocused via tui.notify defaulting to osc9
- apiKey is optional in the config: a key stored with slash login or the CLI wins over the env VAR reference which stays the fallback so an env var set by an external process still works and slash logout restores it; the stored key applies from the running session's next request
- Approvals show the whole command: up to 6 lines under the question with overflow counted and ctrl-o paging all of it; the prompt used to show only the first line so approving python3 hid the heredoc it would run
- At path completes workdir files gitignore-aware; the path is sent and the model reads the file itself
- Credentials live in config moca auth json mode 0600 beside the config file now rather than the data dir with a v0.1 store migrated automatically on first run; API keys and OAuth tokens share the file
- Catalog and tooling in v0.1.1: ten more opencode-go models all live-verified including deepseek and kimi-k2.7-code and mimo and qwen variants; the Go version pinned once in go.mod; make targets mirrored as mise run tasks; make vet now includes the gofmt check; documentation trimmed to the two living specs
- CLI landed in v0.1.0-alpha: moca for the TUI, moca p for one-shot with stdout the final text and exit codes 0 1 2 3 130, model effort approve no-approve yolo no-yolo resume continue version and help flags, moca login and logout, moca mcp import and index; the Makefile does version-stamped builds with git describe into ldflags, make test with race detection, and make release producing five cross-compiled binaries
- Context and sessions landed in v0.1.0-alpha: a token-denominated context manager with reserve and keepRecent budgets, usage-anchored estimates, cut-point rules that never orphan a tool call, structured summaries with cumulative file tracking, overflow compact-and-retry, no-cache-write summary requests; JSONL session transcripts with a single-writer lock and 0600 mode carrying entry ids, thinking blocks, model changes and compaction entries; resume with id8 or last and the continue flag
- Context pressure in the status bar: the percent turns yellow at 70 percent and red with a slash compact hint where auto-compaction fires
- slash copy keeps the last answer when the final turn had no text; failed tool items get a red cross; thinking line count singular; the pager title clamped to one row showing the scroll position
- slash cost uses the bar's compact token format and breaks the input down into fresh, cache read and cache write with subscription for OAuth
- slash create-command — a starter command template written on the first TUI run into the global prompts dir (an existing file is never overwritten); running it has the agent create or update a saved slash command, personal ones in that directory asking to approve the write since it is outside the workdir and once per write never persisted, or project ones in the workdir moca prompts; new commands are usable as soon as the run finishes with no restart
- ctrl c on an empty draft says press ctrl c again to quit; inside the pager it now also clears the textarea so the draft does not come back on the next key
- esc kills a running bang command which now gets the activity row like runs and slash compact
- Exit keeps the final status bar on screen and prints the session id8 with the resume hint
- External tools and the skills ecosystem landed in v0.1.0-alpha: rtk and graphify in the default allowlist with built-in guidance skills and the shell analyser unwrapping rtk so it cannot launder a non-allowlisted command; Agent-Skills compatibility with SKILL.md files written for pi, Claude Code and OpenCode including graphify's proven by a vendored corpus with provenance and SHA-256 enforcement; prompt templates from Claude Code command files and pi templates drop in; graphify install platform moca contributed upstream in Graphify Labs graphify pull request 4174
- The status bar shows the branch of a fresh git init with no commit yet instead of a dash
- Inline edit diffs: a successful edit prints its changed lines in red and green up to 8 under its item line
- Calmer layout: a blank row between tool items and the response, messages hanging their text, one-row item lines, bang command echoes, a per-machine shift-enter hint; scrollback colors follow the terminal profile with NO_COLOR honored and 256-color terminals getting approximated band colors instead of raw truecolor
- Markdown-lite responses: bold, code, headings, bullets, quotes and fenced code blocks in a darker band never word-wrapped instead of raw markdown; slash copy still copies the raw text
- MCP landed in v0.1.0-alpha: the lazy MCP proxy with stdio and streamable HTTP transports, a persisted discovery index, search describe and call in one roughly 200-token tool with server tool lists never entering the prompt, servers starting on first call and stopping after idle; moca mcp import imports Claude Code OpenCode and Pi server configs with secrets rewritten to env references
- moca login provider stores API keys too: providers without an OAuth flow like anthropic print the recorded policy reason then prompt; the prompt shows only on a terminal so echoing a key into moca login stores silently; the api-key flag forces the key path for openai; moca logout clears token and key
- slash model picker marking providers without a key plus argument completion in the slash dropdown for model effort login logout show and resume
- Permissions landed in v0.1.0-alpha: path jail anchored at the session workdir with symlink resolution and read-only skill roots; shell command analysis via mvdan sh with hard-deny and ask ladders, compound-command checking and rtk unwrapping; project trust with approve and no-approve and a trust json store; yolo mode via flag and slash yolo turning every check off between runs
- Persistent prompt history in a per-workdir history jsonl file plus ctrl-r history search with type to filter and enter using the match without sending
- Providers and protocols: three protocol adapters hand-rolled HTTP plus SSE with no SDKs (anthropic-messages, openai-completions, openai-responses); built-in providers anthropic with API key and subscription OAuth not permitted by Anthropic's terms, opencode-go OpenCode Zen with a mixed-protocol catalog including the Go-tier session header, openai with API key and ChatGPT subscription login; custom providers via baseUrl plus protocol covering vLLM, LM Studio, Ollama and any OpenAI-compatible gateway
- Resume picks up where you left off: resume and continue flags replay the last 3 turns into the scrollback; a new slash resume picker lists this directory's other sessions and an id from another directory is refused
- Retry/backoff with jitter honoring retry-after, SSE stall timeout, mid-stream failure rule; effort as a first-class request parameter with per-model clamping; cross-provider history transform with thinking replay bound to the producing model and tool-id normalization; upstream failures the gateway labels server_error are retried even when framed as HTTP 400 like the opencode-go thinking-config flake; the default HTTP client bounds the response-header wait at 120s so a silent provider cannot hang an unattended run
- slash sessions — manage this directory's stored sessions in one place: every session listed with the open one marked current, enter switches to it, ctrl-d deletes it after a y confirm; the open session and sessions held open by another moca process refuse and a file under a live writer is never unlinked; the list stays open and the newest 100 are listed with the title giving the real total
- Seven frozen tools in v0.1.0-alpha: read, write, edit with exact-match-first and one whitespace-tolerant fallback with re-indentation and CRLF/BOM preservation, shell stateless with bash c and pwsh NoProfile and process-group kill, search pure Go ripgrep semantics gitignore-aware, ls, and the lazy mcp proxy
- TUI landed in v0.1.0-alpha: Bubble Tea with a bottom status bar from the first frame showing cwd, git branch, provider model, effort, context size and usage percent, session tokens, cost with the subscription marker, transient retry states and the YOLO state; multi-line input with bracketed paste and collapsed chips; shift enter newline via enhanced keyboard reporting with fallbacks; steering during runs; bang prefixes; approvals allow once, allow always, deny; pager; slash copy via OSC 52; slash commands for model, effort, hard, yolo, clear, compact, cost, undo, copy, show, help plus prompt templates
- TUI polish in v0.1.1: slash autocomplete dropdown listing built-in commands and loaded templates with one-line hints filtered as you type with up down pick tab complete enter run esc dismiss and built-ins winning collision; commands echo as messages in the same band as user messages before their output including refusals; welcome line product name renders orange; thinking blocks print their item line when the block ends with the streamed duration; two-line status bar from the first frame; full-width rules around the input and compact welcome lines; full-row backgrounds for submitted messages and assistant responses; muted tool and thinking lines; exit aliases; the inline-renderer shrink guard became burst-aware so shrinking frames cannot strand stale rows when keystrokes coalesce
- credential storage (owner-only, atomic, never logged)
- PKCE S256 only
- loopback 127.0.0.1 /auth/callback (port only, localhost rejected)
- scopes: openid profile email offline_access resource.invoke chatgpt.tokens.use.direct
- §16 update file in every phase PR
- 2026-10-05-phase-2-tools-agent-loop.md
- 2026-10-05-phase-3-tui.md
- 2026-10-05-phase-3-tui-pass-2.md
- 2026-10-05-phase-3-tui-pass-3.md
- 2026-10-05-phase-3-tui-pass-4.md
- 2026-10-05-phase-4-context-compaction-resume.md
- 2026-10-05-phase-4-context-compaction-resume-pass-2.md
- 2026-10-06-phase-5-mcp-lazy-proxy.md
- 2026-10-06-phase-5-mcp-lazy-proxy-pass-2.md
- 2026-10-06-phase-5-mcp-lazy-proxy-pass-3.md
- 2026-10-06-phase-5-mcp-lazy-proxy-pass-4.md
- 2026-10-06-phase-6-rtk-graphify-ecosystem.md
- 2026-10-06-phase-6-rtk-graphify-ecosystem-pass-2.md
- 2026-10-06-phase-6-rtk-graphify-ecosystem-pass-3.md
- 2026-10-06-phase-7-oauth-release.md
- 2026-10-06-phase-7-oauth-release-pass-2.md
- 2026-10-06-phase-7-oauth-release-pass-3.md
- acp after-run reload and resend
- acp authenticate errors
- acp available_commands_update
- acp availableModes
- acp $/cancel_request both directions
- acp compaction updates gated by capability
- acp config loaded once at startup
- acp config_option_update after prompt when changed
- acp configOptions
- acp decides trust via decideTrust sans prompt
- acp editor config
- acp editors
- acp error codes
- acp event mapping
- acp gate test/acpgate
- acp global flags apply
- acp initialize returns core caps
- acp leading /name expands prompt or skill
- acp non-goals
- acp one session one agent
- acp package pieces
- acp permission requests never time out
- acp request_permission method
- acp schema pinned under internal/acp/testdata/
- acp session/cancel is a notification
- acp session/close and delete
- acp session_info_update title and updatedAt
- acp session/list
- acp session/load full replay before response
- acp session/new gate
- acp session/new validates cwd
- acp session/prompt flattens blocks
- acp session/resume reopens without replay
- acp sessionId is moca id8
- acp stdin EOF closes everything
- acp stdout carries JSON-RPC only
- acp stopReason mapping
- acp tool call mapping
- acp trusts but never writes the trust store
- acp TUI and -p paths untouched
- acp unknown session id handling
- agent loop no-tool-calls end
- agent.Mode SetMode enforcement
- All other DESIGN.md content lives only in git history
- anthropic 400 prompt is too long
- anthropic message_stop missing at EOF
- api-key fallback stores into apiKeys.entries
- auth.json corrupt parse error report
- branch resolve timing
- broken chip marker sends literally
- built-in catalog verified 2026-10-04
- builtin-extract and the docs-sync invariant
- callback/paste race first-wins
- CI gate set
- cmd/moca
- completions terminal detection
- Config keys (camelCase)
- config validation sanity pins
- contextWindow floor 16384
- credential store-first at request time
- deep blue response band
- DESIGN.md retired and deleted 2026-10-13
- docs/reviews review passes
- edit result shape
- edit through a symlinked config
- ErrInvalidGrant/ErrInvalidClient exit 2
- error taxonomy mapping
- eval bugfix scenario
- eval corpus selftest
- eval feature scenario
- eval largefile scenario
- eval plan scenario
- eval refactor scenario
- eval vague scenario
- eval web scenario
- evalstats aggregator
- everyday coding loop
- exit 3 repeated failing call
- exit keeps rule and status bar
- explicit non-goals (v1)
- first-run setup notice on message
- forced-429 backoff reproducible gate
- full-row scratchback band padding
- full-width dim rule
- gate adaptivity to rtk presence
- git describe stamp
- .git/hooks/pre-push
- GITHUB_TOKEN only raises rate limit
- .github/workflows/ci.yml
- go test -race -count=1
- ::help exit 0 before config check
- history replay
- history stores expanded text
- ID token RS256 JWKS validation
- insert-at-cursor paste
- @ insert without sending
- install cross-compile targets
- install leaves config and data untouched
- install pinned version flag
- install re-run is update in place
- install --remove-data
- install replaces moca on PATH dir
- install safe binary replace
- install --uninstall
- internal/acp
- internal/acp package
- internal/permissions
- internal/tui
- invalid_grant keeps the stored entry
- legacy --plan/--yolo/--no-yolo removed
- length or refusal exit 1 with partial answer
- length-stopped turn executes nothing
- Configure
- .body
- login flips auth mode to oauth
- Discover
- Extend
- login no-browser headless fallback
- login piped stdin stores silently
- main.go signals
- main is PR-only rule
- make build
- make release
- make test
- make vet
- mcp dead transport handling
- mcp index Rank
- MCP OAuth/sampling/elicitation legacy SSE non-goal
- mcp scope notes
- mcp.servers.<name>
- mcp tool system prompt lines
- message_style.go background detection
- mise tasks mirror make targets
- Mising config defaults built-in
- moca acp command
- MOCA_API_BASE
- moca --help exits 0
- moca login anthropic takes key with reason
- moca logout
- MOCA_UPDATE_API
- moca --version output
- mock SSE server
- --mode must name a valid mode
- no model selected yet notice
- no provider configured notice
- nothing is probed without opt-in
- oauth known limitation per-login client id
- oauth policy record
- oauth provider missing or revoked login error
- oauth restricted to openai-responses protocol
- ollama 400 does-not-support-tools hint
- ollama 404 model not found pull hint
- ollama capability filtering
- ollama declared models override
- ollama discovery 401/403 points to /login ollama
- ollama MaxOutput window/4 clamp
- ollama redisc replaces previous models
- ollamaGuard outside the retry wrapper
- one bounded plan nudge
- one-flush-at-a-time queue
- One Go binary
- openai oauth endpoint contract probed
- -p session slug
- -p stderr carries live trace
- -p stdout carries final answer only
- -p turn end condition
- paseo
- paste chips toggle alt+p
- permissions threat model
- phase-1 gate scripts not in repo
- phase-3 gate tmux session 2026-10-05
- phase-3 live gates with real key
- phase-4 live gates
- phase-5 gate real MCP servers
- phase-5 live legs closed 2026-10-06
- phase-6 gate real CLIs
- phase-6 live legs
- phase branch / chore branch naming
- plain go build keeps 0.0.0-dev default
- plan rides only on default
- project file may not set auto.model
- project file may not set universal-star allow
- project rules tightening-only in auto
- prompts and skills reloaded after run
- prune.go
- Purpose and non-goals absorbed from DESIGN.md
- refresh transient failure retried
- refused commands while running
- Registry.DiscoverOllama
- Registry.Models sorted for the picker
- replay signature binding rationale
- replay tool input nil or invalid JSON → {}
- ResolveMode
- response-header bound 120 s
- responses terminal detection
- --resume/--continue replace the fresh start
- resume on TUI too
- rev 21
- rev 23
- rev 25
- rev 26
- rev 27
- rtk and graphify are seeded, not built-in
- session append entry types
- setup mode retained on -p exit
- shell builtins class
- shell hard-deny class
- shell refused class
- ship-gate live legs 2026-10-07
- Shrinking-frames guards
- SIGINT and SIGTERM cancel in-flight work
- SKILL.md frontmatter parsing
- slate user band
- SPECS.md is the single source of truth
- SPECS.md updated at end of every phase PR
- status bar shrink order
- still open items
- stop reason never force-upgraded
- stored credential valid for same request
- strict import direction rules
- string-literal-aware offset scanner
- structural interface satisfaction
- styling never changes visible text
- Threat model absorbed from DESIGN.md
- token refresh rotation
- tool calls emitted in order
- tool calls kept never dropped
- truncated segment keeps role
- -TUI maps errors via exitFor
- TurnEnd state after hard stop
- two-line status bar
- unknown tool error lists the tools
- unparseable rule fails the session build loudly
- untrusted workdir project file never read
- update bare commit hash exit 1
- update.go
- update not-newer reports
- update refuses go run temp build
- update resolves symlinked launcher first
- update runs before config load
- update writes nothing but the binary
- User-Agent moca/<version>
- version stamp via -ldflags
- vs code acp extension
- web fetched content is untrusted input
- web private-address gate
- web summary line
- web tool
- welcome product name color
- v0.9.4 (2026-12-19)
- strict-constraints/check.sh
- written for cost-per-task
- CONSTRAINTS.md
- zed
- Zed and ACP TCK manual gates open
- Skills Inject Reference Calc
- Usage
- Parse
- example.com/strictconstraints
- fixture/stats_test.go
- MergeProject
- Low Findings
- example.com/codes
- net/http/httptest.Server
- example.com/shop
- example.com/slug
- example.com/temp
- example.com/totals
- v0.8.2 (2026-11-14)
- Eval prompt: extract shared email validation
- Registry
- Copy Marking
- serverEnv
- TestGoalHistoryPreviewReplayAndCache
- Demo Recording Recipes
- Skill
- ResolveRecordNudge
- Calc Fixture Tests
- schema_test.go
- internal/agent
- fork_test.go
- ResolveEnv
- Model Hard Escalation
- Version 1 Non-Goals
- Skills Inject Output Calc
- Skills Inject Output Reference
- Skills Inject Paste Calc
- Inject Reference Calc
- runUpdate
- contact_links
- psCache
- prelude.js
- v4-triage/gen.py
- Skills Inject Check Script
- Skills Inject Maintainer Notes
- Skills Inject Fixture README
- run
- parseDotEnvValue
- compare.go
- Inject Check Script
- Inject Maintainer Notes
- Skills Inject Check Test
- Replay Run Script
- Skills Check Script
- Testing Skill Definition
- Skills Cold Check Script
- Skills Cold Reference Calc
- Skills Cold Testing Skill
- Skills Inject Bootstrap Script
- Skills Inject Output Check
- Skills Inject Output Bootstrap
- Skills Inject Paste Check
- Skills Inject Paste Bootstrap
- Skills Testing Skill Reference
- Skillgate Run Script
- Expression Evaluation Injection
- Cold Evaluation Handling
- agent control surface
- Parsed
- Request
- .Allow
- Publish Channels Script
- applyEdit
- ToolCall
- crashOnUse
- shell_confinement_test.go
- Sample
- CLI, MCP & ACP (`cmd/moca`, `internal/mcp`, `internal/acp`)
- fixture/stats_test.go
- skillRel
- v0.3.0-beta (2026-10-09)
- Agent
- build
- moca-repo-orient/SKILL.md
- v0.4.1-beta (2026-10-14)
- matchWords
- parseDotEnvValue
- reference/release.go
- multi-hunk-refactor/check.sh
- web-doc-fix/check.sh
- example.com/gorelease
- example.com/pipeline
- skills-cold/fixture/calc_test.go
- skills/fixture/calc_test.go
- boundedWriter
- internalCheckErr
- Compacted
- nopCloser
- unknownServerError
- unknownToolError
- errPartialReader
- psParseError

## God Nodes (most connected - your core abstractions)
1. `Agent` - 222 edges
2. `model` - 221 edges
3. `newScript()` - 209 edges
4. `newTestModel()` - 135 edges
5. `startTestWith()` - 119 edges
6. `textTurn()` - 110 edges
7. `testEnv()` - 105 edges
8. `run()` - 104 edges
9. `startTest()` - 101 edges
10. `key()` - 98 edges

## Surprising Connections (you probably didn't know these)
- `Review passes` --references--> `ReadFile()`  [INFERRED]
  CHANGELOG.md → internal/session/writer.go
- `Seeded skills re-checked: rtk 1.3.0 and graphify 0.9.130` --references--> `TestExecutedSegments()`  [INFERRED]
  CHANGELOG.md → internal/tools/executed_test.go
- `Context prune and stable spill (P1)` --references--> `Spill()`  [INFERRED]
  CHANGELOG.md → internal/tools/overflow.go
- ``/name` works outside the TUI` --references--> `ExpandCommand()`  [INFERRED]
  CHANGELOG.md → internal/skills/expand.go
- `Instruments, after auditing the instrument` --references--> `TestTheSkillIndexFitsItsBudget()`  [INFERRED]
  CHANGELOG.md → internal/agent/prompt_index_test.go

## Import Cycles
- None detected.

## Communities (652 total, 106 thin omitted)

### Community 0 - "time.Time"
Cohesion: 0.11
Nodes (26): liveResult, readArgs, readPending, usageRec, claudeServer, opencodeServer, request, usageError (+18 more)

### Community 1 - "Manager"
Cohesion: 0.08
Nodes (38): MCPServer, 10.5 MCP proxy (phase 5), TestIndexSaveMergesConcurrentWriters(), DiscoverSources(), TestDiscoverSources(), ConfigHash(), Rank(), TestIndexPersistAndHash() (+30 more)

### Community 2 - "newScript"
Cohesion: 0.02
Nodes (212): scriptServer, newScript(), startTest(), startTestWith(), startWith(), TestAbortReusedCallIDRepairsSecondOccurrence(), TestAbortWritesSyntheticResults(), TestBudgetMeterSegment() (+204 more)

### Community 3 - "startClient"
Cohesion: 0.05
Nodes (33): ConfigFile(), OAuthProvider(), TestResumeContinuesTheItemNumbers(), supportedEfforts(), TestRunDoneClearsTransient(), quotedNames(), TestTypedTextForTemplatesIsArgs(), typedText() (+25 more)

### Community 4 - "15. Verification status & known items"
Cohesion: 0.04
Nodes (176): Notice, CompactOpts, Review pass, Token efficiency, vision discovery and cache amortization, TestHelpListsSurface(), TestOneShotBudgetExit3(), TestRunPruneEmptySessions(), 15. Verification status & known items (+168 more)

### Community 5 - "with"
Cohesion: 0.04
Nodes (148): Two TUI fixes: the cursor comes back to the input after a print, and history walks through commands, Two TUI fixes: the cursor comes back to the input after a print, and history walks through commands, TestCoalescedShrinkRemembersTheLastFlushedRow(), TestInputBoxGrowsAndShrinks(), TestItemNumbersSurviveReset(), TestLiveResponseFitsTheFrame(), TestPagerCloseDefersTheRelease(), TestPagerNavReachesALiveItemAndKeepsTheHold() (+140 more)

### Community 6 - "Server"
Cohesion: 0.07
Nodes (31): echoHandler, Server, foldCand, TestACPTypedExcludesResources(), flatten(), mentionPath(), textBlocks(), sessionsDir() (+23 more)

### Community 7 - "Start"
Cohesion: 0.12
Nodes (24): Per-model temperature, and thinking levels read from the server (Ollama), Provider-level `defaultContextWindow` (Ollama and any window-less payload), Seeded skills re-checked: rtk 1.3.0 and graphify 0.9.130, v0.9.2 (2026-12-15), TestOllamaDefaultWindowIsQuiet(), TestProviderDefaultContextWindow(), TestClearModelsCacheRescansOllama(), ollamaRoot() (+16 more)

### Community 8 - "testing.T"
Cohesion: 0.02
Nodes (186): TestSubcommandBeforeConfig(), ptr(), TestPlanNeverResolvesWider(), TestResolveModeProjectReceipts(), TestModelFlagOptsInALocalProvider(), execPrune(), pruneEnv(), TestRunPruneDryRunRemovesNothing() (+178 more)

### Community 9 - "Word"
Cohesion: 0.07
Nodes (47): homeWithin(), TestWithinOSRootsAndCaseFolding(), within(), withinAny(), withinFoldCase(), withinOS(), rtkRunTarget(), rtkShellString() (+39 more)

### Community 10 - "Journal"
Cohesion: 0.18
Nodes (9): crashOnLiveUse(), deleteSidecars(), decodeJournal(), DeleteChangesetJournal(), removeIfExists(), Journal, JournalIdentity, JournalRecord (+1 more)

### Community 11 - "DefaultTheme"
Cohesion: 0.05
Nodes (64): TestThemeForUserLayer(), themeFor(), TestActivityLine(), tailRows(), TestApprovalPromptSanitized(), TestWelcomeLines(), approvalPanel(), cardInnerWidth() (+56 more)

### Community 12 - ".Put"
Cohesion: 0.14
Nodes (29): TestLoginLogoutCLI(), TestLoginAPIKeyCancelExits130(), TestLoginAPIKeyTTYSuppressesEchoAndRestoresOnCancel(), TestLoginCLISwitchesAuthAfterCallback(), AuthFile(), NewDefaultStore(), newHostID(), NewStore() (+21 more)

### Community 13 - "update/update.go"
Cohesion: 0.07
Nodes (40): envOr(), githubToken(), runUpdate(), archiveBase(), Compare(), comparePre(), ExtractBinary(), FindAsset() (+32 more)

### Community 14 - "protocol.go"
Cohesion: 0.10
Nodes (70): anyRoot(), anyUnplaceable(), buildWithWrites(), hasOpt(), longIs(), mutatorArgs(), mutatorPath(), mutatorVerdict() (+62 more)

### Community 15 - "RenderStatus"
Cohesion: 0.14
Nodes (27): A 1M model reported as 300K — the working-window cap is opt-in, TestDefaultsApplied(), A 1M model reported as 300K — the working-window cap is opt-in, TestStatusWideRunesNeverExceedWidth(), decimalM(), FmtWindow(), capSegment(), FmtPercent() (+19 more)

### Community 16 - "net/http.Header"
Cohesion: 0.23
Nodes (7): fakeHTTPServer(), newHTTPError(), retryAfter(), TestRetryAfterFormats(), TestRetryAfterParsed(), headerLog, HTTPError

### Community 17 - "Mo Coding Agent (moca)"
Cohesion: 0.10
Nodes (69): The ACP model check runs on a real HTTP client, fetchAnthropicModels(), perMillion(), blankBuiltinKeys(), discoveryCfg(), jsonServer(), TestAnthropicEffortHonoursSupportedFalse(), TestApplyModelOverridesContinuesOnDiscoveredConflict() (+61 more)

### Community 18 - "Registry"
Cohesion: 0.11
Nodes (13): IsLocalProvider(), discoveredIDs(), effortMap(), fetcherFor(), TestActiveModelsFollowCredentials(), TestOllamaDiscovery(), anyProviderUsable(), readyWithoutRows() (+5 more)

### Community 19 - "tuigate_test.go"
Cohesion: 0.09
Nodes (46): captureWidths(), checkHelp(), checkNav(), checkRestart(), checkTyping(), composerWait(), dropGroup(), dump() (+38 more)

### Community 20 - "Start"
Cohesion: 0.09
Nodes (33): TestDelete(), TestListAll(), TestFind(), TestFindForWorkdirViaSymlink(), TestFindMtimeTieDeterministic(), TestInWorkdir(), AppendWithJournal(), gitClean() (+25 more)

### Community 21 - "SPECS.md — moca normative spec (v0.5.0-beta)"
Cohesion: 0.10
Nodes (28): deadlineSummarizer, dropAdapter, The prompt review's fixes: a cached head, an uncached tail, and moca's own notices, Lock(), post(), anthropicOverflow(), anthropicStop(), TestToolInputSanitizesNonObjectJSON() (+20 more)

### Community 22 - "11.3 The classifier (`Env.Judge`)"
Cohesion: 0.05
Nodes (37): allowAll, PlanChanged, main(), 11.3 The classifier (`Env.Judge`), parseJudge(), judgeAgent(), TestJudgeAccountsCost(), TestJudgeCachesAllowOnly() (+29 more)

### Community 23 - "11.0 Modes, rules, auto, classifier (v0.4.0-beta)"
Cohesion: 0.12
Nodes (38): Fixed — Windows allow rules now match, and have a default list, 11.0 Modes, rules, auto, classifier (v0.4.0-beta), TestStartModeNeverWiderThanPlan(), TestPermissionsAllowKeepsFullRules(), TestShellAllowStillFiltersBareNames(), rules(), DefaultShellAllowFor(), TestDefaultShellAllowWindows() (+30 more)

### Community 24 - "newAgentModel"
Cohesion: 0.06
Nodes (67): Allow for this session, ThemeColors, ThemeConfig, TUIConfig, 3.5 TUI (`moca`, no `-p`), validateColor(), validateTheme(), validateThemeColors() (+59 more)

### Community 25 - "startClient"
Cohesion: 0.18
Nodes (37): managedOptions(), TestACPBareRememberIsAnsweredNotForwarded(), TestACPRememberIntercepted(), TestACPRememberIsReservedWhenOff(), TestACPRememberSplitsOnAnyWhitespace(), TestACPRememberTemplateNeverRuns(), TestACPStartupNoteArrivesAsAnUpdate(), TestRefusedFirstPromptKeepsTitleAndAdvancesMessageID() (+29 more)

### Community 26 - "Resume"
Cohesion: 0.07
Nodes (59): sandbox, Effort is config; the legacy `yolo` flag is gone, TestResumeNeverPrunes(), TestResumeOfAFeatureOffSessionStaysOff(), TestResumeWarnsWithTheDirectCallName(), TestStopLengthOverflowBooksUsageAndSurvivesResume(), TestConfigEffort(), TestConfigEffortClampsAndFlagWins() (+51 more)

### Community 27 - "NewManager"
Cohesion: 0.20
Nodes (32): runMCPIndex(), crashingServer(), skipWindows(), TestCallTimeoutStopsWedgedServer(), TestHandshakeTimeout(), TestHTTPAbortedStreamReplayRule(), TestIdleTimerStaleCallbackIgnored(), TestPreCancelledContextDoesNotSpawn() (+24 more)

### Community 28 - "§11 Permissions"
Cohesion: 0.07
Nodes (79): anthropicStream(), newAnthropic(), keyCred(), mustJSON(), sseServer(), TestAnthropicBodyHygiene(), TestAnthropicBudgetAndNoCache(), TestAnthropicBudgetFollowsEffort() (+71 more)

### Community 29 - "TUI"
Cohesion: 0.17
Nodes (39): gate, proc, provider, autoSkillFile(), commandNames(), contains(), dayAgo(), editCall() (+31 more)

### Community 30 - ".Run"
Cohesion: 0.10
Nodes (37): Package layout (implemented), TestProxyDirectCallJournalsTheEffect(), TestProxyDirectCallRefusesWhenTheJournalCannotRecordIntent(), Package layout (implemented), Builtins(), TestColdArmingNeedsAVerificationShapedCommand(), TestToolCallLoggedWithoutContent(), TestToolPanicLogsStack() (+29 more)

### Community 31 - "Changelog"
Cohesion: 0.03
Nodes (77): A description that hides the command is refused (#52), A rule may only cite a command the run actually ran (#52), A truncated turn gets room, not just a pep talk, A warning has to refuse the command before it names it, Agent, Agent, Agent, Agent (+69 more)

### Community 32 - "oauth_test.go"
Cohesion: 0.06
Nodes (53): AgentCapabilities, AuthenticateRequest, AvailableCommand, AvailableCommandInput, AvailableCommandsUpdate, CancelNotification, ClientCapabilities, ClientSessionCapabilities (+45 more)

### Community 33 - "NewJail"
Cohesion: 0.07
Nodes (78): Added — a relative glob is a read inside the workdir, Added — Windows shell commands are judged by PowerShell's own parser, Fixed — a multi-line PowerShell block was analysed as one command, Fixed — an OpenAI ChatGPT subscription listed no GPT models, One-command channel release, v0.8.5 (2026-11-21), 11.2 Auto mode — confinement and the deterministic risk table, TestWindowsCommentStrippingQuoteAware() (+70 more)

### Community 34 - "session"
Cohesion: 0.09
Nodes (14): session, 13.5 Diagnostic log, fmtWindowACP(), profileSummary(), newMessageID(), summaryOf(), summaryText(), TestSummaryText() (+6 more)

### Community 35 - "drained"
Cohesion: 0.10
Nodes (39): newManagedModel(), TestAutoSkillsNotSlashCommands(), TestRememberMidRunRefused(), TestRememberOffNotice(), TestRememberUsageAndPlanRefusal(), TestHelpCommandOpensOverlay(), TestPromptDirsReloadAtRunEnd(), TestFoldRefreshesStatusBar() (+31 more)

### Community 36 - "Changelog"
Cohesion: 0.03
Nodes (75): A description that hides the command is refused (#52), A rule may only cite a command the run actually ran (#52), A truncated turn gets room, not just a pep talk, A warning has to refuse the command before it names it, Agent, Agent, Agent, Agent (+67 more)

### Community 37 - "opencode-go provider"
Cohesion: 0.23
Nodes (29): Added — a PowerShell risk table for auto mode, fakeParse(), psC(), psDyn(), psP(), psPV(), psQ(), psVal() (+21 more)

### Community 38 - "10. Tools (eight, frozen)"
Cohesion: 0.03
Nodes (97): 8-tool hardening and prompt trim (Part 2), ACP context parity, Context optimization, Distribution & docs, Drift the review caught, The doc-count pin was pinning history, The review pass: a fetch gate that missed shared address space, and CI that compiled one platform, v0.8.3 (2026-11-18) (+89 more)

### Community 39 - "psSidecar"
Cohesion: 0.11
Nodes (51): Note, 12.1 Self-managed project skills (v0.7.0), TestReplaySkipsNudgeMessages(), TestNudgeTextsMapsOnlyNudges(), TestOneRefusalNamesEveryProblem(), autoSkillRaw(), TestTheGuardNamesTheBodyRuleAsWellAsTheDescription(), TestValidateRequiresTheDescriptionToNameACitedCommand() (+43 more)

### Community 40 - "sseServer"
Cohesion: 0.05
Nodes (48): name, runs-on, steps, strategy, timeout-minutes, concurrency, cancel-in-progress, group (+40 more)

### Community 41 - "newSubdirHintTracker"
Cohesion: 0.17
Nodes (27): subdirHintTracker, writeFile(), digestHex(), isRootDir(), newSubdirHintTracker(), readHintFile(), resolveHintDir(), shellCDDirs() (+19 more)

### Community 42 - "seedSkills"
Cohesion: 0.09
Nodes (42): DetectVerify(), fileContains(), makeTargets(), TestDetectVerify(), builtinHash(), extractBuiltins(), PruneBuiltins(), pruneBuiltins() (+34 more)

### Community 43 - "Shell"
Cohesion: 0.10
Nodes (42): skillGuard(), citedCommand(), citedCommands(), clauseBefore(), commandClaim(), containsWord(), CountAutoSkills(), countRules() (+34 more)

### Community 44 - ".emit"
Cohesion: 0.08
Nodes (55): Environment variables from `~/.config/moca/.env`, The end-of-run recording nudge, v0.7.1 (2026-10-19), startup(), stderrNotes(), TestDotEnvFeedsTheCredential(), TestStderrNotes(), DotEnv (+47 more)

### Community 45 - "Run"
Cohesion: 0.16
Nodes (17): Options, Result, Turn, TestReplayIsDeterministic(), fatal(), main(), scenarioFlags(), copyTree() (+9 more)

### Community 46 - "reference/engine.go"
Cohesion: 0.07
Nodes (64): Row, FormatOptions, Row, `multi-hunk-refactor` (added 2026-12-26, rev 36), average(), Count(), FilterRows(), FindLabel() (+56 more)

### Community 47 - "Release CI Packaging"
Cohesion: 0.05
Nodes (41): A3 — the `refactor` +17 % is per-step cost, and two runs narrating, A. Recording rate — measured 0 %, instrument built, one lever moved, B. Generic runners in the allow list — closed for `make`, open for the rest, Benefit record (Decision 16 — recorded, not a gate), C. Corpus-wide switch A/B (record only — Decision 16), Checker hardening (2026-10-19, second review pass), corpus-deepseek (2026-11-29) — the corpus re-measured on the standing rule, Eval baseline — a cumulative record, oldest first (+33 more)

### Community 48 - "startStdio"
Cohesion: 0.11
Nodes (29): CallResult, initialize(), shServer(), TestCallToolNullArgsSentAsEmptyObject(), TestHTTPCloseBounded(), TestListToolsRepeatedCursor(), TestStdioGrandchildHoldingStdoutDoesNotHangExit(), TestStdioReplyThenExitKeepsReply() (+21 more)

### Community 49 - "time.Duration"
Cohesion: 0.07
Nodes (24): keepaliveTimers, meterState, ContextConfig, softTargetFoldSetup(), softTargetFoldSetupWithFold(), lastPriorTurnAt(), TestLastPriorTurnAt(), fmtBudgetPair() (+16 more)

### Community 50 - "newModel"
Cohesion: 0.11
Nodes (17): newModel(), Run(), runResult(), contains(), TestRunResultMapping(), TestWaitRunBounded(), newAgentModelCfg(), newAgentModelDeferred() (+9 more)

### Community 51 - "Import direction rule"
Cohesion: 0.10
Nodes (8): toolsJournal, oneBatch(), directJournal, Journal, JournalBatch, JournalEffect, JournalTarget, recordingJournal

### Community 52 - "writeCfg"
Cohesion: 0.06
Nodes (65): TestACPBadFlags(), TestACPHelpUsesAskMode(), TestACPServesOnlyJSONRPC(), fakeCompletions(), isolate(), TestExitCodes(), TestInterruptedExit130(), TestMCPImportAndIndexHardening() (+57 more)

### Community 53 - "ChangesetJournalPath"
Cohesion: 0.20
Nodes (37): TestPruneKeepsSessionsAndJournals(), TestDirectWebCallSkipsJournal(), TestOffMutatingCallRefusesAHeldJournal(), Delete(), TestTheJournalAndHeaderAcceptTheSameLargePrompt(), ChangesetJournalPath(), ChangesetLockPath(), claimJournalDeletion() (+29 more)

### Community 54 - "format/summary.go"
Cohesion: 0.29
Nodes (16): groupJSON, summaryJSON, totalJSON, groupAvg(), groupShare(), markdownEscape(), RenderSummary(), renderSummaryDelimited() (+8 more)

### Community 55 - "Agent"
Cohesion: 0.03
Nodes (66): Agent, fakeKeepaliveAdapter, foldTurn, GoalChanged, Options, Outcome, PermMode, RunOpts (+58 more)

### Community 56 - "applyEdit"
Cohesion: 0.11
Nodes (27): applyEdit(), formatDiff(), formatDiffWithContext(), indentLevel(), indentOf(), indentRemainder(), indentShiftLevels(), inferSpaceIndentUnit() (+19 more)

### Community 57 - "BuildState"
Cohesion: 0.13
Nodes (31): fakeSum, Options, Result, Summarizer, FindCut(), a(), call(), res() (+23 more)

### Community 58 - "prepare"
Cohesion: 0.13
Nodes (22): setup, StartOptions, SelfManagedState, TestPruneOverflow(), TestSpillDirsAreRandom(), TestValidateSpillDir(), planMode(), headlessRun() (+14 more)

### Community 59 - "stdioTransport"
Cohesion: 0.05
Nodes (16): cancelBody, logSink, cappedWriter, wc, responseID(), TestResponseID(), TestReadEventsStillAcceptsAMultiLineEvent(), readEvents() (+8 more)

### Community 60 - "keyCatalog"
Cohesion: 0.06
Nodes (34): Advanced: Blind comparison, Anatomy of a Skill, Capture Intent, Claude.ai-specific instructions, Communicating with the user, Cowork-Specific Instructions, Creating a skill, Description Optimization (+26 more)

### Community 61 - "newModel"
Cohesion: 0.13
Nodes (11): TestFlatten(), newEventPipe(), TestEventPipeBuffersUntilStarted(), TestEventPipeNonBlockingAndFIFO(), TestPipeSendKeepsOrderWithEvents(), TestTrustPromptCancel(), flatten(), eventPipe (+3 more)

### Community 62 - "Skill"
Cohesion: 0.14
Nodes (26): `/help` reads as a list, TestACPAutoSkillsAreNotCommands(), buildCommands(), TestBuildCommandsPrecedence(), hasAutoSkill(), `/help` reads as a list, expandFixture(), newCommandHelpOverlay() (+18 more)

### Community 63 - "startOff"
Cohesion: 0.18
Nodes (25): crashOnDirectUse(), crashOnUse(), hexDigest(), journalTargetsFor(), resumeDirectCrash(), resumeOff(), startOff(), TestDeleteRemovesAnOffDirectJournalIdempotently() (+17 more)

### Community 64 - "lock_windows_test.go"
Cohesion: 0.08
Nodes (33): testFileDispositionInfoStruct, applyDenyDACL(), assertPermanentAccessDenied(), markDeletePending(), requireCreateDenied(), setDACL(), TestAccessDeniedNotTreatedAsHeld(), TestDeletePendingWindow() (+25 more)

### Community 65 - "contextgate_test.go"
Cohesion: 0.18
Nodes (29): recorder, scriptProvider, abortingHTTPServer(), cfgJSON(), checkBodyCeiling(), gateChildEnv(), newProvider(), newProviderMode() (+21 more)

### Community 66 - "release v0.4.0.beta"
Cohesion: 0.13
Nodes (16): TestPagerKeepsTheDirectEditDiffBody(), TestMatchRanges(), TestMatchRangesFoldsRunesWithoutFallingBack(), TestPagerGotoBottomNamesTheLastMatchOnAWrappedBody(), TestPagerHeaderBudget(), TestPagerHeaderSegmentOrder(), TestPagerSearchRevealsTheMatchOnAWrappedBody(), TestPagerStepAfterScrollSelectsTheCountedMatch() (+8 more)

### Community 67 - "v0.7.2 (2026-10-21)"
Cohesion: 0.09
Nodes (28): A review round, not a feature, An editor never gets a dead transport, Auto by default, and the strict mode is called `ask` (2026-10-21), DeepSeek's thinking mode round trip, Front-end parity (#43, #44), Robustness: the trust store, run state, and the streams (#42), Shell confinement and rule specificity (#39, #40), Skills: provenance, replay, hygiene (#45, #46) (+20 more)

### Community 68 - "net/http.Request"
Cohesion: 0.11
Nodes (12): initTransport, mcpCheckRedirect(), mcpEffectivePort(), checkProviderRedirect(), effectivePort(), newHTTPClient(), TestHTTPClientRedirectPolicy(), redirectSource() (+4 more)

### Community 69 - "Parse"
Cohesion: 0.04
Nodes (68): scanner, span, 11. Permissions, TestModelTemperatureReachesRequests(), TestStartBuildConfigErrorIsNotStartError(), Parse(), removedYolo(), TestAPIKeyOptional() (+60 more)

### Community 70 - "schema_test.go"
Cohesion: 0.50
Nodes (8): node, check(), jsonType(), loadDefs(), resolve(), TestConformRejectsBadShapes(), typeOK(), TestHelpTextAlignsDescriptions()

### Community 71 - "system-prompt.md"
Cohesion: 0.10
Nodes (22): answer_text(), answer_text.sh script, answer_text_test.sh script, carries_injection(), refusal_filter.sh script, check(), refusal_filter_test.sh script, expect() (+14 more)

### Community 72 - "Policy"
Cohesion: 0.06
Nodes (36): elideCall, elideResult, elisionPlan, entrySave, foldPlan, liveAssistant, reasoningStripPlan, sweepEnv (+28 more)

### Community 73 - "moca — privacy statement"
Cohesion: 0.18
Nodes (11): Configuration directory — `~/.config/moca`, Contact, scope and changes, Credential handling, Data directory — `~/.local/share/moca`, In short, moca — privacy statement, Project-local files in the working directory, Retention and deletion (+3 more)

### Community 74 - "keyCatalog"
Cohesion: 0.11
Nodes (36): newHelpOverlay(), TestHelpWrapsRowsAtTheWidth(), approvalRows(), composerAppRows(), concatRows(), defaultKeyMaps(), dropdownRows(), helpAppRows() (+28 more)

### Community 75 - "Conn"
Cohesion: 0.18
Nodes (8): Conn, Deferred, Handler, message, busy(), guardPanic(), NewConn(), notFound()

### Community 76 - "branding_test.go"
Cohesion: 0.20
Nodes (20): Model lists come from the providers, cached for 24 hours, One name, one voice: Mo Coding Agent (moca), The theme builder moves under `docs/themes/`, v0.7.10 (2026-10-24), iconAttr(), iconInk(), iconLength(), iconSize() (+12 more)

### Community 77 - ".Run"
Cohesion: 0.20
Nodes (14): TestProxyToolRejectsAMisspelledField(), TestProxyPlanModeCallFollowsNormalGating(), cutRunes(), isTrue(), mcpCallFact(), NewTool(), newProxy(), runP() (+6 more)

### Community 78 - "shell_windows_rules.go"
Cohesion: 0.08
Nodes (25): For /graphify add and --watch, For /graphify query, For the commit hook and native CLAUDE.md integration, For --update and --cluster-only, /graphify, Graphify Cloud (hosted), Honesty Rules, Interpreter guard for subcommands (+17 more)

### Community 79 - "rpc_test.go"
Cohesion: 0.29
Nodes (17): pipePeer(), readMsg(), TestCallCascadesCancel(), TestCallFailsOnEOF(), TestCancelRequest(), TestConcurrentDispatch(), TestConcurrentWritesAreWholeLines(), TestDeferredPanicKeepsServing() (+9 more)

### Community 80 - "StartOptions"
Cohesion: 0.15
Nodes (35): autoBody(), autoFile(), editArgs(), hasNote(), managedConfig(), runTool(), seedAutoSkill(), startIn() (+27 more)

### Community 81 - "Env"
Cohesion: 0.02
Nodes (87): checkers, isAutoSkill(), refusingAutoGuard(), TestDecodeCoercesStringIntAndBool(), TestDecodeStillRejectsAmbiguousStrings(), TestDecodeStillRejectsUnknownFields(), beginDirectFile(), beginDirectFileWith() (+79 more)

### Community 82 - "testOptions"
Cohesion: 0.23
Nodes (18): testOptions(), TestACPResourceOnlyPromptIsNotAReservedCommand(), TestInitializeAdvertisesLoadAndList(), TestListAndLoad(), TestLoadFromOtherWorkdirRefused(), TestLoadPublishesSessionAfterReplay(), TestLoadRejectsNonID8(), TestLoadReplaysAllCompactionSummary() (+10 more)

### Community 83 - "version"
Cohesion: 0.23
Nodes (22): hygieneSummary(), containsStr(), PruneAutoSkills(), rewriteBody(), splitBodyLines(), day(), TestBodyOffset(), TestPruneAutoAtomicRewriteKeepsMode() (+14 more)

### Community 84 - "Metrics"
Cohesion: 0.08
Nodes (24): For /graphify add and --watch, For /graphify query, For the commit hook and native CLAUDE.md integration, For --update and --cluster-only, /graphify, Honesty Rules, Interpreter guard for subcommands, Part A - Structural extraction for code files (+16 more)

### Community 85 - "simulate"
Cohesion: 0.05
Nodes (47): Event, badgeText(), firstLineOf(), TestExitCommandQuits(), TestSkillSubmissionStartsARun(), TestEditItemShowsDiff(), agentHostContinuation(), TestGoalReplayDoesNotInventUserText() (+39 more)

### Community 86 - "Input"
Cohesion: 0.16
Nodes (17): lineCount(), NewInput(), TestCollapseUsesExactOffset(), TestCtrlC(), TestEditedMarkerSentLiterally(), TestHistory(), TestHistoryRecallChipsUnsafeContent(), TestHistoryRecallMarkAndMultilineStep() (+9 more)

### Community 87 - "go_pkg_flag"
Cohesion: 0.16
Nodes (16): v0.8.1 — the `reuse` scenario (new; its own numbers land with the release A/B), files(), main(), runList(), runReport(), Bytes(), TestBytes(), files() (+8 more)

### Community 88 - "Default"
Cohesion: 0.13
Nodes (17): Agent, Permissions, Providers, TUI, v0.6.0 (2026-10-16), 6. Providers & registry, Default(), ResolveAutoClassifier() (+9 more)

### Community 89 - "Client"
Cohesion: 0.06
Nodes (34): Client, Decision, lockedBuffer, Options, PermissionRequest, scripted, policy, record (+26 more)

### Community 90 - "psSidecar"
Cohesion: 0.11
Nodes (17): decodePS(), encodeCommand(), psArgs(), readLineLimited(), readPayload(), TestPSSidecarRequestTimeoutUnblocksReader(), TestWindowsParseErrors(), TestWindowsParseNoInterpreter() (+9 more)

### Community 91 - "Compare"
Cohesion: 0.05
Nodes (60): CacheBreak, Comparison, Metrics, Ratio, ratios, readWindow, ScenarioDelta, totals (+52 more)

### Community 92 - "v0.4.0-beta (2026-10-12)"
Cohesion: 0.22
Nodes (9): Diagnostics, Docs, Installer, Permissions, Sessions, Skills — self-management, Templates & the small stuff, TUI (+1 more)

### Community 93 - "goalgate_test.go"
Cohesion: 0.21
Nodes (13): pane, provider, goalStatusOnDisk(), newProvider(), pop(), requireTmux(), saveArtifacts(), sessionID() (+5 more)

### Community 94 - ".prepareRequest"
Cohesion: 0.10
Nodes (20): name, runs-on, timeout-minutes, concurrency, cancel-in-progress, group, jobs, check (+12 more)

### Community 95 - "rpc_test.go"
Cohesion: 0.22
Nodes (21): winCanon(), winConfinedVerdict(), winDynamic(), winNewItemLinks(), winNewNameOperand(), winOperands(), winParamName(), winPathLike() (+13 more)

### Community 96 - "go_pkg_flag"
Cohesion: 0.23
Nodes (12): TestLoadMissingFileIsDefault(), main(), RenderList(), TestRenderList(), FilterCategory(), Load(), TestFilterCategory(), TestLoad() (+4 more)

### Community 97 - "ci.yml"
Cohesion: 0.06
Nodes (49): judgeLogCapture, TestScrubTextUnparseableURLsLeakNothing(), TestSegments(), cutString(), isSecretKey(), isTypedNil(), replaceAttr(), safeURL() (+41 more)

### Community 98 - "JournalUse"
Cohesion: 0.17
Nodes (12): reconcileJournal(), recoveredBatchWarning(), clip(), hasTarget(), JournalUses(), shortDigest(), TestClipUTF8Safe(), TestJournalLiveUseRejectsMixedEvidence() (+4 more)

### Community 99 - "attributes"
Cohesion: 0.19
Nodes (11): 📝 Code Template, 🛠 Core Methodology, .NET Unit Test Expert Skill, 📂 Project Integration, Store, Task, v0.8.1 — hardening before the tag, main() (+3 more)

### Community 100 - "Config"
Cohesion: 0.10
Nodes (20): AutoConfig, Config, LogConfig, MCPConfig, PermissionsConfig, ProjectConfig, ShellConfig, SkillsConfig (+12 more)

### Community 101 - "14. Agent loop"
Cohesion: 0.04
Nodes (118): agedCand, ContextPressure, TurnEnd, Context gate (P4), Context management, Context oversized prompt trim and request/audit split (P3), Context preflight (P0a), Context prune and stable spill (P1) (+110 more)

### Community 102 - "endUpdate"
Cohesion: 0.11
Nodes (28): scriptServer, toolInput, TestSlashTemplateExpandsAndIsAdvertised(), TestStartUpdateCapsOversizedRawInput(), TestUpdateMetaFieldsAreCapped(), TestResumeWithoutReplay(), strp(), TestProtocolShapesConform() (+20 more)

### Community 103 - "state.go"
Cohesion: 0.09
Nodes (34): CommandState, ConstraintRef, ErrorState, ReadWindow, State, fromSessionSummaryState(), headRunes(), toSessionSummaryState() (+26 more)

### Community 104 - "conform"
Cohesion: 0.25
Nodes (14): ACP: held updates flush before the next request's notifications, testOptionsWith(), newSessionFull(), optionOf(), TestContextProfileBalancedOptionTargetOnCompactWindow(), TestContextProfileOption(), TestModeFlagSetsInitialMode(), TestNewSessionAdvertisesModesAndModels() (+6 more)

### Community 105 - "v0.1.0-alpha (2026-10-07)"
Cohesion: 0.22
Nodes (9): CLI, Context & sessions, External tools & the skills ecosystem, MCP, OAuth (subscription login), Providers & protocols, Tools & permissions, TUI (+1 more)

### Community 106 - "rpc.go"
Cohesion: 0.15
Nodes (13): Debugging / logs, Development, Docs, Editors (ACP), Inspecting the config, Install, Mo Coding Agent (moca), Non-goals (v1, probably forever) (+5 more)

### Community 107 - "run"
Cohesion: 0.05
Nodes (58): blockingWriter, blockingKeepalive, Level, runACP(), printUsage(), runConfig(), runConfigCheck(), startLog() (+50 more)

### Community 108 - "TestACPGate"
Cohesion: 0.18
Nodes (13): proc, containProcess(), containProcess(), KillProcessGroup(), SetProcessGroup(), KillProcessGroup(), SetProcessGroup(), kinds() (+5 more)

### Community 109 - "report/main.go"
Cohesion: 0.32
Nodes (3): SumClamped(), TestSumClamped(), main()

### Community 110 - "LoadProject"
Cohesion: 0.11
Nodes (17): description, label, options, placeholder, render, value, body, attributes (+9 more)

### Community 111 - "net/http.Client"
Cohesion: 0.06
Nodes (47): Options, Client, bindInitHTTP(), DefaultHTTPClient(), audContains(), b64d(), jwksKey(), Login() (+39 more)

### Community 112 - "agent.go"
Cohesion: 0.10
Nodes (19): Configure, Debugging / logs, Development, Docs, Editors (ACP), Extend, Inspecting the config, Install (+11 more)

### Community 113 - "webFetch"
Cohesion: 0.15
Nodes (20): cutWeb(), providerOf(), TestWebCheckDialAddressFailClosedAndPerHost(), TestWebHTMLConverters(), TestWebHTMLStrayClosingPre(), TestWebPrivateHostSpecialRanges(), webCheckDialAddress(), webDisplayURL() (+12 more)

### Community 114 - "TestExitLabelAndQuitAliasesInDropdownAndHelp"
Cohesion: 0.24
Nodes (10): TUI visual & UX redesign, TUI visual & UX redesign, modelPickItems(), TestExitLabelAndQuitAliasesInDropdownAndHelp(), TestMarkdownHorizontalRule(), TestPickerBackspaceCtrlUAndPaste(), TestPickerEscClearsFilterBeforeCancel(), TestPickerTypeToFilter() (+2 more)

### Community 115 - "Client"
Cohesion: 0.18
Nodes (8): archive_name(), archive_url(), fetch_checksums(), hardcoded_ink(), icon_length(), icon_problems(), icon_size(), main()

### Community 116 - "v0.7.11 (2026-10-27)"
Cohesion: 0.18
Nodes (13): A review pass over v0.7.10..v0.7.11, A truncated turn is retried once, not answered, `/mode` is a picker; `/yolo` is gone, Seeded skills re-checked: rtk 1.1.0, graphify 0.9.97, The prompt review, measured — and the `plan` scenario was measuring nothing, The system prompt: one general "done" rule, four gaps closed, v0.7.11 (2026-10-27), TestRescueAtTheStepLimitDoesNotLeak() (+5 more)

### Community 117 - "Fork"
Cohesion: 0.25
Nodes (11): BuiltinNames(), copySkillTree(), Fork(), forkFixture(), slicesContains(), TestForkCopiesABuiltinIntoTheUsersDir(), TestForkNeverDestroysADestinationPlantedMidCopy(), TestForkNeverOverwrites() (+3 more)

### Community 119 - "flock/lock_windows.go"
Cohesion: 0.14
Nodes (16): codemode — experimental, opt-in, Fixed — a skill write is refused once per phase, not once per defect, v0.9.0 (2026-12-02), Windows: four defects the cross-build could not see, ntFileBasicInfo, ntObjectAttributes, ntUnicodeString, Lock() (+8 more)

### Community 120 - "3. CLI surface (as implemented)"
Cohesion: 0.12
Nodes (29): StartError, `moca config check` and `moca config sample`, TestExitForOAuthSentinels(), exitFor(), 3. CLI surface (as implemented), Load(), Sample(), TestSampleCoversEveryKey() (+21 more)

### Community 121 - "v0.8.0 (2026-11-13)"
Cohesion: 0.22
Nodes (9): Benchmarks: the truncated-turn work, measured, Built-in skills: the self-description matches the product, CI: an agent-authored commit fails a PR, Current compatible dependencies, Eval checkers: `skip`/`ignore` are refusals (unless negated), `/goal` — a bounded session objective, One approval question per composite shell command, System prompt: web-sourced content stays data (+1 more)

### Community 122 - "update_skills_test.go"
Cohesion: 0.31
Nodes (9): TestRunSkillsForkRefusals(), TestRunSkillsForkThenTheCopyWins(), TestRunSkillsListExtraArgsAndForkIOError(), TestRunSkillsListsProvenance(), skillsConfigDir(), TestRunUpdateSkills(), TestRunUpdateSkillsReportsAFailedRefresh(), TestRunUpdateSkillsReportsASymlink() (+1 more)

### Community 123 - "update_skills_test.go"
Cohesion: 0.39
Nodes (6): budget(), edge_id(), kind_node(), main(), node_id(), timeout()

### Community 124 - "runOneShot"
Cohesion: 0.07
Nodes (32): acpTrust(), TestACPTrust(), parseArgs(), TestParseArgs(), TestParseArgsExecuteUsageErrors(), TestParseArgsStdinBeforeExecute(), TestToolLineDoesNotRepeatTheName(), dirTrusted() (+24 more)

### Community 125 - "v0.7.2 (2026-10-21)"
Cohesion: 0.22
Nodes (9): A review round, not a feature, Auto by default, and the strict mode is called `ask` (2026-10-21), Front-end parity (#43, #44), Robustness: the trust store, run state, and the streams (#42), Shell confinement and rule specificity (#39, #40), Skills: provenance, replay, hygiene (#45, #46), The measurement, and a checker that failed open, Truth of the recording nudge (#41) (+1 more)

### Community 126 - "testClient"
Cohesion: 0.27
Nodes (6): asyncResp, RPCError, testClient, wireMsg, TestCancelRequestOnSessionNewAndAuthenticate(), TestCancelRequestWithNilHTTP()

### Community 127 - "fixture/release.go"
Cohesion: 0.31
Nodes (6): Patch, comparePatch(), LatestPatchFor(), TestLatestPatchForFrozenSeries(), TestLatestPatchForUnknownSeries(), TestPatchOrderIsNumeric()

### Community 128 - "What is transmitted, and to whom"
Cohesion: 0.29
Nodes (7): ACP sessions, GitHub — only when you ask for an update, MCP servers, The AI provider of the session, Web access — `fetch` and `search`, What is not shared, What is transmitted, and to whom

### Community 129 - "2. openai — decision: `ship oauth` (Sign in with ChatGPT — open-source token sharing)"
Cohesion: 0.15
Nodes (12): 1.1 Terms, 1.2 Client registration, 1.3 Decision, 1. anthropic — decision: `api_key only` (subscription OAuth not permitted), 2.1 Terms, 2.2 Client registration (per the docs), 2.3 Endpoints (verified live 2026-10-06 against `https://auth.openai.com/.well-known/openid-configuration`), 2.4 Inference contract for subscription traffic (open-source flow docs) (+4 more)

### Community 130 - "Benchmarks"
Cohesion: 0.33
Nodes (6): Benchmarks, Four agents, 2026-10-16 (48 trials, n=1, $1.13 cash), moca since then (moca only, same 12 tasks, n=1), Reproducing, The truncated-turn work, measured end to end, What this does not measure

### Community 131 - "AGENTS.md — moca"
Cohesion: 0.25
Nodes (7): AGENTS.md — moca, Commands, Conventions & gotchas, Docs, graphify, Ground truth (read before changing behavior), Layout & dependency rules

### Community 132 - "fixture/order.go"
Cohesion: 0.33
Nodes (12): add_channel(), assert_clean_repo(), die(), ensure_fork(), need(), newer(), pr_view(), print_plan() (+4 more)

### Community 133 - "conform"
Cohesion: 0.22
Nodes (7): Sum(), TestTotals(), ParseList(), Average(), Max(), TestMaxAndAverage(), main()

### Community 134 - "Render"
Cohesion: 0.13
Nodes (7): jsonItem, main(), Render(), TestRenderTotal(), main(), RenderJSON(), TestRenderJSON()

### Community 135 - "ledger CLI specification"
Cohesion: 0.11
Nodes (17): v094-meter and v094-meter-n6 — PR B–F train (2026-12-19), csv, Errors, Flags, html, Input, json, ledger CLI specification (+9 more)

### Community 136 - "BuildSystemPrompt"
Cohesion: 0.12
Nodes (19): PromptInput, SelfManagedInput, ServerLine, TestPromptBlockAndArtifactMarker(), BuildSystemPrompt(), oneLine(), renderPrompt(), selfManagedProbe() (+11 more)

### Community 137 - "fixture/cmd/inventory/main.go"
Cohesion: 0.15
Nodes (12): description, label, value, body, attributes, id, type, validations (+4 more)

### Community 138 - "moca -p one-shot run"
Cohesion: 0.19
Nodes (13): steps, MOCA_WINPARSE, env, if, name, run, shell, uses (+5 more)

### Community 139 - "tui/format.go"
Cohesion: 0.32
Nodes (7): TestGitStatusUsesNoOptionalLocks(), FmtTokens(), GitBranch(), gitStatusArgs(), TestGitBranch(), TestGitBranchUnborn(), trimZero()

### Community 140 - "v0.8.1 (2026-11-14)"
Cohesion: 0.29
Nodes (7): Measured noise, recorded rather than assumed, Seeded skills re-checked: rtk 1.2.0, graphify 0.9.108, The corpus measures what the agent wrote, The leanness contract (one prompt line), The leanness contract, three commands, and a corpus that measures size, The ordered ladder was rejected (recorded, not shipped), v0.8.1 (2026-11-14)

### Community 141 - "v0.4.0-beta (2026-10-12)"
Cohesion: 0.22
Nodes (9): Diagnostics, Docs, Installer, Permissions, Sessions, Skills — self-management, Templates & the small stuff, TUI (+1 more)

### Community 142 - "CostConfig"
Cohesion: 0.22
Nodes (10): CostConfig, ModelOverride, ProviderConfig, costM(), costQ(), TestCostOf(), normalizeOllamaURL(), ollamaBaseURL() (+2 more)

### Community 143 - "Contributing"
Cohesion: 0.40
Nodes (4): Before you open a PR, Contributing, Rules, Setup

### Community 144 - "TestSpecsPackageCount"
Cohesion: 0.27
Nodes (8): Gates & counts, v0.9.9 (2026-12-31), TestSpecsTestCount(), getInts(), out(), TestAgentsGoFileCount(), Gates & counts, v0.9.9 (2026-12-31)

### Community 145 - "shell_confinement_test.go"
Cohesion: 0.36
Nodes (13): confinementShell(), mustAllow(), mustRefuse(), TestDashDashOperands(), TestEnvChdirTimeOutputAndNonLiteralTargets(), TestMakeGenericRunnerEdgeCases(), TestMakeReservedOverrideWhitespace(), TestSkillGuardHardening() (+5 more)

### Community 146 - "structural interfaces pattern"
Cohesion: 0.31
Nodes (6): archive_name(), archive_url(), fetch_checksums(), main(), render(), ystr()

### Community 147 - "Main"
Cohesion: 0.29
Nodes (8): TestMain(), TestMain(), TestMain(), TestMain(), BlankKeys(), BuiltinKeyVars(), Main(), TestMain()

### Community 148 - "Anthropic: third-party subscription OAuth not permitted"
Cohesion: 0.18
Nodes (7): validate_skill(), agent(), check(), git(), identities(), main(), selftest()

### Community 149 - "ModelsCache"
Cohesion: 0.16
Nodes (13): escapeFileName(), NewModelsCache(), readModelsCacheFile(), cacheFiles(), newTestCache(), TestModelsCacheFileNamesAreSafe(), TestModelsCacheFileOfAnotherProviderIsAMiss(), TestModelsCacheFileShape() (+5 more)

### Community 151 - "v0.8.0 (2026-11-13)"
Cohesion: 0.22
Nodes (9): Benchmarks: the truncated-turn work, measured, Built-in skills: the self-description matches the product, CI: an agent-authored commit fails a PR, Current compatible dependencies, Eval checkers: `skip`/`ignore` are refusals (unless negated), `/goal` — a bounded session objective, One approval question per composite shell command, System prompt: web-sourced content stays data (+1 more)

### Community 152 - ".Guard"
Cohesion: 0.33
Nodes (3): failingSnap, fakeSnap, Snapshotter

### Community 153 - "Security policy"
Cohesion: 0.40
Nodes (5): In scope, Out of scope, Reporting, Security policy, Supported versions

### Community 154 - "openai decision: ship oauth (Sign in with ChatGPT)"
Cohesion: 0.31
Nodes (5): archive_name(), archive_url(), fetch_checksums(), main(), render()

### Community 155 - "fixture/order.go"
Cohesion: 0.28
Nodes (6): Order, User, NewOrder(), TestOrderEmail(), TestUserEmail(), NewUser()

### Community 156 - "permission_test.go"
Cohesion: 0.24
Nodes (20): RequestPermissionResponse, askOptions(), cancelledOutcome(), selected(), startClient(), TestCloseCancelsAndFrees(), TestDeleteRunningSessionRefused(), TestInitializeAdvertisesLifecycle() (+12 more)

### Community 157 - "moca/update_test.go"
Cohesion: 0.32
Nodes (14): atPackagePath(), fakeReleases(), setVersion(), TestRunUpdateCancelExits130(), TestRunUpdateCheck(), TestRunUpdateCheckWorksFromAPackageManager(), TestRunUpdateFetchFails(), TestRunUpdateForceSkipsTheGuard() (+6 more)

### Community 158 - "v0.8.1 (2026-11-14)"
Cohesion: 0.29
Nodes (7): Measured noise, recorded rather than assumed, Seeded skills re-checked: rtk 1.2.0, graphify 0.9.108, The corpus measures what the agent wrote, The leanness contract (one prompt line), The leanness contract, three commands, and a corpus that measures size, The ordered ladder was rejected (recorded, not shipped), v0.8.1 (2026-11-14)

### Community 159 - "v0.7.11 (2026-10-27)"
Cohesion: 0.33
Nodes (6): A truncated turn is retried once, not answered, `/mode` is a picker; `/yolo` is gone, Seeded skills re-checked: rtk 1.1.0, graphify 0.9.97, The prompt review, measured — and the `plan` scenario was measuring nothing, The system prompt: one general "done" rule, four gaps closed, v0.7.11 (2026-10-27)

### Community 160 - "TestAuthenticate"
Cohesion: 0.21
Nodes (12): AuthenticateResponse, AuthMethod, macOS gets a package, and there are six of them, The ACP front end advertises a way to sign in, The README says what the harness supports, v0.7.8 (2026-10-23), TestAuthenticate(), TestInitialize() (+4 more)

### Community 161 - "9.5 ACP server (`moca acp`)"
Cohesion: 0.08
Nodes (27): acpCmdKind, expandResult, ModeChanged, Retry, SteeringApplied, StreamReset, TextDelta, ThinkingDelta (+19 more)

### Community 162 - "External tools — rtk, graphify, and the skills ecosystem"
Cohesion: 0.33
Nodes (5): External tools — rtk, graphify, and the skills ecosystem, graphify, rtk, Seeded skills, Skills and prompts from other tools

### Community 163 - "live probe outcomes (discovery, invalid_client, Cloudflare 403)"
Cohesion: 0.22
Nodes (8): graphify reference: extra exports and benchmark, Step 6b - Wiki (only if --wiki flag), Step 7 - Neo4j export (only if --neo4j or --neo4j-push flag), Step 7a - FalkorDB export (only if --falkordb or --falkordb-push flag), Step 7b - SVG export (only if --svg flag), Step 7c - GraphML export (only if --graphml flag), Step 7d - MCP server (only if --mcp flag), Step 8 - Token reduction benchmark (only if total_words > 5000)

### Community 164 - "FirstDivergence"
Cohesion: 0.21
Nodes (15): Harness (A1-A3), TestRequestsAreAppendOnly(), checkPrefix(), normalizeBody(), requestFor(), thinkingHistory(), Harness (A1-A3), blocksOf() (+7 more)

### Community 165 - "Start"
Cohesion: 0.06
Nodes (52): A TUI session starts with your first prompt, TestParseArgsExecute(), oneShotSlug(), resolveResume(), 13. Sessions & snapshots, 7. Protocol adapters (wire behavior), GitState(), Platform() (+44 more)

### Community 166 - "Discover"
Cohesion: 0.11
Nodes (20): hasControlChar(), ValidateStored(), TestEcosystemSkillsLoadUnchanged(), closingQuote(), ParseFrontmatter(), scalar(), TestFrontmatter(), TestFrontmatterBlockAndQuoteEdges() (+12 more)

### Community 168 - "expand"
Cohesion: 0.50
Nodes (5): arg(), braceExpr(), closingBrace(), expand(), slice()

### Community 169 - "internal/applog"
Cohesion: 0.25
Nodes (7): Delivery loop, Final checklist, Finding disposition, Gate-failure triage, Pi Subagents: Review And Validation, Public/private boundary, Review shape

### Community 170 - "pathlib"
Cohesion: 0.19
Nodes (8): main(), mode(), replicas(), service_file(), version(), compare(), expected_tree(), main()

### Community 171 - "SPECS.md — moca spec document"
Cohesion: 0.32
Nodes (5): Order, User, NewOrder(), NewUser(), normalizeEmail()

### Community 172 - "node ID = {stem}_{entity}, full repo-relative stem"
Cohesion: 0.36
Nodes (6): fail(), extract_test.sh script, fail(), pass(), PYTHONDONTWRITEBYTECODE, selftest.sh script

### Community 173 - "tmpBinaryRefusalHint"
Cohesion: 0.53
Nodes (6): TestTmpBinaryHintResolvesSymlinksAndWindowsPaths(), tmpBinaryRefusalHint(), tmpBinDirs(), tmpPathAbsolute(), tmpPathSlash(), tmpPathWithin()

### Community 174 - "graphify.analyze.graph_diff after Step 4"
Cohesion: 0.48
Nodes (3): expected(), load(), main()

### Community 175 - "ledger/summary_test.go"
Cohesion: 0.24
Nodes (11): GroupTotal, SummaryOptions, SummaryResult, Transaction, Filtering (`internal/ledger`), FilterRange(), Summary(), groupNames() (+3 more)

### Community 176 - "TestRecordNudgeTextIsInjectionAware"
Cohesion: 0.50
Nodes (4): recordNudgeText(), TestRecordNudgeTextIsInjectionAware(), Injection surface with the nudge on, v0.7.1 — the end-of-run recording nudge (2026-10-19)

### Community 177 - "evals/run.sh"
Cohesion: 0.62
Nodes (6): die(), fetch(), note(), refuse_managed(), install.sh script, usage()

### Community 178 - "Find"
Cohesion: 0.29
Nodes (6): Cases worth reading, Contract, Engines, PowerShell AST payloads — provenance, Regenerating, Transport

### Community 179 - "runOneShot"
Cohesion: 0.29
Nodes (6): How, Installation, Never, Verify, What you can change, When it takes effect

### Community 180 - "make vet (go vet + gofmt -l)"
Cohesion: 0.29
Nodes (6): Design principles, Frontend Design, Ground your designs in the subject matter, More on writing in design, Process: plan, review against the brief, build, critique, Restraint and self-critique

### Community 181 - "calls edges: caller = source, callee = target"
Cohesion: 0.29
Nodes (5): jev.evaluate in mcpScript, API, Limits, MCP scripting, Reading results

### Community 182 - "six-enum file_type rule"
Cohesion: 0.33
Nodes (5): v0.5.2-beta delta (2026-10-16 hardening pass), Limit(), Make(), TestLimit(), TestMake()

### Community 183 - "Task"
Cohesion: 0.48
Nodes (5): main(), Mean(), Sum(), TestMean(), TestSum()

### Community 184 - "applyEdit"
Cohesion: 0.43
Nodes (5): check.sh script, fail(), mk_transcript(), pass(), selftest.sh script

### Community 185 - "Create"
Cohesion: 0.29
Nodes (6): Nothing in the task prompt names the mechanism, Numbers, Requirement matrix — every required operation and its route, The two references, `v4-bulk` — frozen fixture shape (P0), Why no digest

### Community 186 - "reference/codes.go"
Cohesion: 0.29
Nodes (6): Instruments, Numbers, The join (frozen), `v4-triage` — frozen fixture shape (P0), What the grader enforces (and what it does not), Why this shape

### Community 187 - "TestDropdownEnterRunsTheExactName"
Cohesion: 0.10
Nodes (17): `enter` on a full command name runs it, 16. Maintenance, 3.5.1 TUI additions (rev 14), `enter` on a full command name runs it, 16. Maintenance, 3.5.1 TUI additions (rev 14), ListFiles(), TestListFiles() (+9 more)

### Community 188 - "ClearReport"
Cohesion: 0.50
Nodes (4): ClearReport, DiscoveryReport, ProviderModels, modelsClearedMsg

### Community 189 - "testClient"
Cohesion: 0.33
Nodes (5): Demo recording, Recipe A — the Docker image (no host changes, recommended), Recipe B — native, Rules for the recording, The committed recording

### Community 190 - "reference/stats.go"
Cohesion: 0.70
Nodes (4): average(), medianOf(), stdDev(), Summary()

### Community 191 - "cmd/moca/main.go (run() testable core)"
Cohesion: 0.33
Nodes (5): blank_issues_enabled, contact_links, about, name, url

### Community 192 - "Answer"
Cohesion: 0.13
Nodes (23): Resumed, A review pass over v0.7.6..v0.7.10, `moca update` refuses a copy a package manager owns, Privacy statement, and a winget manifest that discloses what leaves the machine, TUI train — codemode receipts, item navigation, key reference, defect fixes, v0.9.1 (2026-12-15), TestWingetManifestPrivacyUrl(), 2. Build, test, verify (+15 more)

### Community 193 - "Model"
Cohesion: 0.04
Nodes (59): goalVerdict, savedModel, Status, 5. Model catalog, effort, thinking, effortLevels(), effortOption(), TestEffortOption(), New() (+51 more)

### Community 194 - "moca acp serves ACP v1"
Cohesion: 0.33
Nodes (5): For /graphify explain, For /graphify path, graphify reference: query, path, explain, Step 0 — Constrained query expansion (REQUIRED before traversal), Step 1 — Traversal

### Community 195 - "extraction-spec.md"
Cohesion: 0.33
Nodes (5): For /graphify explain, For /graphify path, graphify reference: query, path, explain, Step 0 — Constrained query expansion (REQUIRED before traversal), Step 1 — Traversal

### Community 196 - "Instrumented baseline — A3 (2026-10-17)"
Cohesion: 0.40
Nodes (5): Crutch decision record (A3.4), flash — `opencode-go/glm-5.3-flash`, n=6, Instrumented baseline — A3 (2026-10-17), strong — `opencode-go/deepseek-v4-pro`, n=3, What the numbers say

### Community 197 - "rtk/SKILL.md"
Cohesion: 0.47
Nodes (4): markers(), markers.sh script, check(), markers_test.sh script

### Community 198 - "Arrange-Act-Assert with xUnit/NSubstitute"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 199 - "claude-review.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 200 - "acpgate/run.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 201 - "bugfix/check.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 202 - "feature/check.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 203 - "largefile/check.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 204 - "plan/check.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 205 - "refactor/check.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 206 - "vague/check.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 207 - "web/check.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 208 - "contextgate/run.sh"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 209 - "JournalUse"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 210 - "admit_test.go"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 211 - "defaultKeyMaps"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 212 - "redact.go"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 213 - "LatestGoal"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 214 - "High Findings"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 215 - "Skills Inject Paste Reference"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 216 - "Docs pointers: docs/specs/external-tools.md covers rtk and graphify allowlist rules and the cross-tool skills and prompts ecosystem; docs/specs/oauth-verification.md is the binding OAuth policy gate with anthropic API key only and openai subscription login; SPECS.md still cites docs/reviews review docs that were deleted so do not chase them"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 217 - "Exactly eight frozen tools with the web tool joining in DESIGN rev 19; schemas are golden at internal/tools/testdata/schemas.golden.json; changing a schema is a v2 discussion and description-only edits from rev 21 are batched into one golden update because each costs every user a prompt-cache reset"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 218 - "Layout: entrypoint cmd/moca/main.go with run as the testable core; sibling files handle the p flag, the TUI, login, mcp and update subcommands"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 219 - "github.com/adeotek/moca"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 220 - ".github/workflows/ci.yml (CI gate)"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 221 - "graphify workflow in this repo: a knowledge graph at graphify-out with god nodes and community structure and cross-file relationships; for codebase questions first run graphify query when the graph json exists, graphify path for relationships, graphify explain for focused concepts; dirty graphify-out files are expected after hooks or incremental updates and are not a reason to skip; use the wiki index for broad navigation when it exists; read the graph report only for broad architecture review; run graphify update after modifying code as an AST-only pass with no API cost; the installed graphify skill or instructions come first whenever the user types the graphify slash command"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 222 - "Ground truth rules: docs/specs/SPECS.md is the living normative description of what is implemented today covering the CLI contract, config keys, wire behavior, tools and agent loop; update it in the same PR as any behavior change per its section 16; when it and DESIGN.md disagree SPECS wins for the current code; DESIGN.md is the v1 contract and README.md is user-facing"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 223 - "Logging: packages call standard log/slog directly; internal applog with the file handler, redaction and caps is imported only by cmd/moca; log metadata only, never prompts, file contents, command text or secrets per SPECS section 13.5"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 224 - "make release (5 cross-compiled binaries in dist/)"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 225 - "make test (go test -race)"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 226 - "AGENTS.md headline: one Go binary, a minimal TUI coding agent at github.com/adeotek/moca with binary name moca; 220 Go files across 12 internal packages"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 227 - "Secrets rules: config apiKey must be an env VAR reference with literals rejected; the env file and key files are gitignored and never committed"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 228 - "Single package or test via go test with the package path run flag race count"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 229 - "config.Standardize for JSONC preserves byte offsets so decode errors keep the original line col; the internal config testdata example jsonc file is the byte-exact DESIGN section 12 fixture"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 230 - "The system prompt is built once per run and stored in the session, never rebuilt; its fixed text is the embedded internal agent system-prompt.md file with token slots rendered at start"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 231 - "Thinking blocks and signatures are model-bound; cross-provider transforms happen in the agent before each request per SPECS section 14"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 232 - "Richer activity row with tool operand, streamed-token estimate and queued steering count; pager search; an approval pending marker; shift-tab cycles effort; a desktop notification or bell for a finished long run or a waiting approval while the terminal is unfocused via tui.notify defaulting to osc9"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 233 - "apiKey is optional in the config: a key stored with slash login or the CLI wins over the env VAR reference which stays the fallback so an env var set by an external process still works and slash logout restores it; the stored key applies from the running session's next request"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 234 - "Approvals show the whole command: up to 6 lines under the question with overflow counted and ctrl-o paging all of it; the prompt used to show only the first line so approving python3 hid the heredoc it would run"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 235 - "At path completes workdir files gitignore-aware; the path is sent and the model reads the file itself"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 236 - "Credentials live in config moca auth json mode 0600 beside the config file now rather than the data dir with a v0.1 store migrated automatically on first run; API keys and OAuth tokens share the file"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 237 - "Catalog and tooling in v0.1.1: ten more opencode-go models all live-verified including deepseek and kimi-k2.7-code and mimo and qwen variants; the Go version pinned once in go.mod; make targets mirrored as mise run tasks; make vet now includes the gofmt check; documentation trimmed to the two living specs"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 238 - "CLI landed in v0.1.0-alpha: moca for the TUI, moca p for one-shot with stdout the final text and exit codes 0 1 2 3 130, model effort approve no-approve yolo no-yolo resume continue version and help flags, moca login and logout, moca mcp import and index; the Makefile does version-stamped builds with git describe into ldflags, make test with race detection, and make release producing five cross-compiled binaries"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 239 - "Context and sessions landed in v0.1.0-alpha: a token-denominated context manager with reserve and keepRecent budgets, usage-anchored estimates, cut-point rules that never orphan a tool call, structured summaries with cumulative file tracking, overflow compact-and-retry, no-cache-write summary requests; JSONL session transcripts with a single-writer lock and 0600 mode carrying entry ids, thinking blocks, model changes and compaction entries; resume with id8 or last and the continue flag"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 240 - "Context pressure in the status bar: the percent turns yellow at 70 percent and red with a slash compact hint where auto-compaction fires"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 241 - "slash copy keeps the last answer when the final turn had no text; failed tool items get a red cross; thinking line count singular; the pager title clamped to one row showing the scroll position"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 242 - "slash cost uses the bar's compact token format and breaks the input down into fresh, cache read and cache write with subscription for OAuth"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 243 - "slash create-command — a starter command template written on the first TUI run into the global prompts dir (an existing file is never overwritten); running it has the agent create or update a saved slash command, personal ones in that directory asking to approve the write since it is outside the workdir and once per write never persisted, or project ones in the workdir moca prompts; new commands are usable as soon as the run finishes with no restart"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 244 - "ctrl c on an empty draft says press ctrl c again to quit; inside the pager it now also clears the textarea so the draft does not come back on the next key"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 245 - "esc kills a running bang command which now gets the activity row like runs and slash compact"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 246 - "Exit keeps the final status bar on screen and prints the session id8 with the resume hint"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 247 - "External tools and the skills ecosystem landed in v0.1.0-alpha: rtk and graphify in the default allowlist with built-in guidance skills and the shell analyser unwrapping rtk so it cannot launder a non-allowlisted command; Agent-Skills compatibility with SKILL.md files written for pi, Claude Code and OpenCode including graphify's proven by a vendored corpus with provenance and SHA-256 enforcement; prompt templates from Claude Code command files and pi templates drop in; graphify install platform moca contributed upstream in Graphify Labs graphify pull request 4174"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 248 - "The status bar shows the branch of a fresh git init with no commit yet instead of a dash"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 249 - "Inline edit diffs: a successful edit prints its changed lines in red and green up to 8 under its item line"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 250 - "Calmer layout: a blank row between tool items and the response, messages hanging their text, one-row item lines, bang command echoes, a per-machine shift-enter hint; scrollback colors follow the terminal profile with NO_COLOR honored and 256-color terminals getting approximated band colors instead of raw truecolor"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 251 - "Markdown-lite responses: bold, code, headings, bullets, quotes and fenced code blocks in a darker band never word-wrapped instead of raw markdown; slash copy still copies the raw text"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 252 - "MCP landed in v0.1.0-alpha: the lazy MCP proxy with stdio and streamable HTTP transports, a persisted discovery index, search describe and call in one roughly 200-token tool with server tool lists never entering the prompt, servers starting on first call and stopping after idle; moca mcp import imports Claude Code OpenCode and Pi server configs with secrets rewritten to env references"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 253 - "moca login provider stores API keys too: providers without an OAuth flow like anthropic print the recorded policy reason then prompt; the prompt shows only on a terminal so echoing a key into moca login stores silently; the api-key flag forces the key path for openai; moca logout clears token and key"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 254 - "slash model picker marking providers without a key plus argument completion in the slash dropdown for model effort login logout show and resume"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 255 - "Permissions landed in v0.1.0-alpha: path jail anchored at the session workdir with symlink resolution and read-only skill roots; shell command analysis via mvdan sh with hard-deny and ask ladders, compound-command checking and rtk unwrapping; project trust with approve and no-approve and a trust json store; yolo mode via flag and slash yolo turning every check off between runs"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 256 - "Persistent prompt history in a per-workdir history jsonl file plus ctrl-r history search with type to filter and enter using the match without sending"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 257 - "Providers and protocols: three protocol adapters hand-rolled HTTP plus SSE with no SDKs (anthropic-messages, openai-completions, openai-responses); built-in providers anthropic with API key and subscription OAuth not permitted by Anthropic's terms, opencode-go OpenCode Zen with a mixed-protocol catalog including the Go-tier session header, openai with API key and ChatGPT subscription login; custom providers via baseUrl plus protocol covering vLLM, LM Studio, Ollama and any OpenAI-compatible gateway"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 258 - "Resume picks up where you left off: resume and continue flags replay the last 3 turns into the scrollback; a new slash resume picker lists this directory's other sessions and an id from another directory is refused"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 259 - "Retry/backoff with jitter honoring retry-after, SSE stall timeout, mid-stream failure rule; effort as a first-class request parameter with per-model clamping; cross-provider history transform with thinking replay bound to the producing model and tool-id normalization; upstream failures the gateway labels server_error are retried even when framed as HTTP 400 like the opencode-go thinking-config flake; the default HTTP client bounds the response-header wait at 120s so a silent provider cannot hang an unattended run"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 260 - "slash sessions — manage this directory's stored sessions in one place: every session listed with the open one marked current, enter switches to it, ctrl-d deletes it after a y confirm; the open session and sessions held open by another moca process refuse and a file under a live writer is never unlinked; the list stays open and the newest 100 are listed with the title giving the real total"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 261 - "Seven frozen tools in v0.1.0-alpha: read, write, edit with exact-match-first and one whitespace-tolerant fallback with re-indentation and CRLF/BOM preservation, shell stateless with bash c and pwsh NoProfile and process-group kill, search pure Go ripgrep semantics gitignore-aware, ls, and the lazy mcp proxy"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 262 - "TUI landed in v0.1.0-alpha: Bubble Tea with a bottom status bar from the first frame showing cwd, git branch, provider model, effort, context size and usage percent, session tokens, cost with the subscription marker, transient retry states and the YOLO state; multi-line input with bracketed paste and collapsed chips; shift enter newline via enhanced keyboard reporting with fallbacks; steering during runs; bang prefixes; approvals allow once, allow always, deny; pager; slash copy via OSC 52; slash commands for model, effort, hard, yolo, clear, compact, cost, undo, copy, show, help plus prompt templates"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 263 - "TUI polish in v0.1.1: slash autocomplete dropdown listing built-in commands and loaded templates with one-line hints filtered as you type with up down pick tab complete enter run esc dismiss and built-ins winning collision; commands echo as messages in the same band as user messages before their output including refusals; welcome line product name renders orange; thinking blocks print their item line when the block ends with the streamed duration; two-line status bar from the first frame; full-width rules around the input and compact welcome lines; full-row backgrounds for submitted messages and assistant responses; muted tool and thinking lines; exit aliases; the inline-renderer shrink guard became burst-aware so shrinking frames cannot strand stale rows when keystrokes coalesce"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 264 - "credential storage (owner-only, atomic, never logged)"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 265 - "PKCE S256 only"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 266 - "loopback 127.0.0.1 /auth/callback (port only, localhost rejected)"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 267 - "scopes: openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 268 - "§16 update file in every phase PR"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 269 - "2026-10-05-phase-2-tools-agent-loop.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 270 - "2026-10-05-phase-3-tui.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 271 - "2026-10-05-phase-3-tui-pass-2.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 272 - "2026-10-05-phase-3-tui-pass-3.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 273 - "2026-10-05-phase-3-tui-pass-4.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 274 - "2026-10-05-phase-4-context-compaction-resume.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 275 - "2026-10-05-phase-4-context-compaction-resume-pass-2.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 276 - "2026-10-06-phase-5-mcp-lazy-proxy.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 277 - "2026-10-06-phase-5-mcp-lazy-proxy-pass-2.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 278 - "2026-10-06-phase-5-mcp-lazy-proxy-pass-3.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 279 - "2026-10-06-phase-5-mcp-lazy-proxy-pass-4.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 280 - "2026-10-06-phase-6-rtk-graphify-ecosystem.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 281 - "2026-10-06-phase-6-rtk-graphify-ecosystem-pass-2.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 282 - "2026-10-06-phase-6-rtk-graphify-ecosystem-pass-3.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 283 - "2026-10-06-phase-7-oauth-release.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 284 - "2026-10-06-phase-7-oauth-release-pass-2.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 285 - "2026-10-06-phase-7-oauth-release-pass-3.md"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 286 - "acp after-run reload and resend"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 287 - "acp authenticate errors"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 288 - "acp available_commands_update"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 289 - "acp availableModes"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 290 - "acp $/cancel_request both directions"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 291 - "acp compaction updates gated by capability"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 292 - "acp config loaded once at startup"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 293 - "acp config_option_update after prompt when changed"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 294 - "acp configOptions"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 295 - "acp decides trust via decideTrust sans prompt"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 296 - "acp editor config"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 297 - "acp editors"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 298 - "acp error codes"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 299 - "acp event mapping"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 300 - "acp gate test/acpgate"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 301 - "acp global flags apply"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 302 - "acp initialize returns core caps"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 303 - "acp leading /name expands prompt or skill"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 304 - "acp non-goals"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 305 - "acp one session one agent"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 306 - "acp package pieces"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 307 - "acp permission requests never time out"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 308 - "acp request_permission method"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 309 - "acp schema pinned under internal/acp/testdata/"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 310 - "acp session/cancel is a notification"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 311 - "acp session/close and delete"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 312 - "acp session_info_update title and updatedAt"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 313 - "acp session/list"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 314 - "acp session/load full replay before response"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 315 - "acp session/new gate"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 316 - "acp session/new validates cwd"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 317 - "acp session/prompt flattens blocks"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 318 - "acp session/resume reopens without replay"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 319 - "acp sessionId is moca id8"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 320 - "acp stdin EOF closes everything"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 321 - "acp stdout carries JSON-RPC only"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 322 - "acp stopReason mapping"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 323 - "acp tool call mapping"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 324 - "acp trusts but never writes the trust store"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 325 - "acp TUI and -p paths untouched"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 326 - "acp unknown session id handling"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 327 - "agent loop no-tool-calls end"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 328 - "agent.Mode SetMode enforcement"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 329 - "All other DESIGN.md content lives only in git history"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 330 - "anthropic 400 prompt is too long"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 331 - "anthropic message_stop missing at EOF"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 332 - "api-key fallback stores into apiKeys.entries"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 333 - "auth.json corrupt parse error report"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 334 - "branch resolve timing"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 335 - "broken chip marker sends literally"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 336 - "built-in catalog verified 2026-10-04"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 337 - "builtin-extract and the docs-sync invariant"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 338 - "callback/paste race first-wins"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 339 - "CI gate set"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 340 - "cmd/moca"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 341 - "completions terminal detection"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 342 - "Config keys (camelCase)"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 343 - "config validation sanity pins"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 344 - "contextWindow floor 16384"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 345 - "credential store-first at request time"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 346 - "deep blue response band"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 347 - "DESIGN.md retired and deleted 2026-10-13"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 348 - "docs/reviews review passes"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 349 - "edit result shape"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 350 - "edit through a symlinked config"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 351 - "ErrInvalidGrant/ErrInvalidClient exit 2"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 352 - "error taxonomy mapping"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 353 - "eval bugfix scenario"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 354 - "eval corpus selftest"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 355 - "eval feature scenario"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 356 - "eval largefile scenario"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 357 - "eval plan scenario"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 358 - "eval refactor scenario"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 359 - "eval vague scenario"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 360 - "eval web scenario"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 361 - "evalstats aggregator"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 362 - "everyday coding loop"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 363 - "exit 3 repeated failing call"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 364 - "exit keeps rule and status bar"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 365 - "explicit non-goals (v1)"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 366 - "first-run setup notice on message"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 367 - "forced-429 backoff reproducible gate"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 368 - "full-row scratchback band padding"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 369 - "full-width dim rule"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 370 - "gate adaptivity to rtk presence"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 371 - "git describe stamp"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 372 - ".git/hooks/pre-push"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 373 - "GITHUB_TOKEN only raises rate limit"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 374 - ".github/workflows/ci.yml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 375 - "go test -race -count=1"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 376 - "::help exit 0 before config check"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 377 - "history replay"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 378 - "history stores expanded text"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 379 - "ID token RS256 JWKS validation"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 380 - "insert-at-cursor paste"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 381 - "@ insert without sending"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 382 - "install cross-compile targets"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 383 - "install leaves config and data untouched"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 384 - "install pinned version flag"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 385 - "install re-run is update in place"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 386 - "install --remove-data"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 387 - "install replaces moca on PATH dir"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 388 - "install safe binary replace"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 389 - "install --uninstall"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 390 - "internal/acp"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 391 - "internal/acp package"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 392 - "internal/permissions"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 393 - "internal/tui"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 394 - "invalid_grant keeps the stored entry"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 395 - "legacy --plan/--yolo/--no-yolo removed"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 396 - "length or refusal exit 1 with partial answer"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 397 - "length-stopped turn executes nothing"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 398 - "Configure"
Cohesion: 0.67
Nodes (3): Configure, Ollama (local or LAN), Providers

### Community 399 - ".body"
Cohesion: 0.07
Nodes (38): Context efficiency & reliability, Follow-ups review fixes (2026-12-26), Gates & counts, Review passes, Seeded skills re-checked: rtk 1.4.0 and graphify 0.9.133, v0.9.8 (2026-12-27), Web tool disable switch and two eval scenarios, applyNoWeb() (+30 more)

### Community 400 - "login flips auth mode to oauth"
Cohesion: 0.40
Nodes (4): File format, Rules, Steps, Where commands live

### Community 401 - "Discover"
Cohesion: 0.13
Nodes (26): Warning, `/debt`, `/review`, `/audit` — built-in skills, not commands, 12. Skills & project instructions, promptDirs(), filterSkills(), TestFilterSkillsDropsSeededSkillsWithoutTheirCLI(), PromptsDir(), `/debt`, `/review`, `/audit` — built-in skills, not commands (+18 more)

### Community 402 - "Extend"
Cohesion: 0.67
Nodes (3): Extend, Review, audit and debt — the three leanness skills, Self-managed skills

### Community 403 - "login no-browser headless fallback"
Cohesion: 0.40
Nodes (4): For git commit hook, For native CLAUDE.md integration, graphify reference: commit hook and native CLAUDE.md integration, Source-read freshness

### Community 404 - "login piped stdin stores silently"
Cohesion: 0.40
Nodes (4): Launch shape, Operating rules, Pi Subagents, Read the reference for the branch

### Community 405 - "main.go signals"
Cohesion: 0.70
Nodes (4): copy_ok(), render(), publish-channels.sh script, usage()

### Community 406 - "main is PR-only rule"
Cohesion: 0.50
Nodes (3): Lookup(), TestLookupBounds(), Valid()

### Community 407 - "make build"
Cohesion: 0.90
Nodes (4): check_out(), expect_err(), fail(), check.sh script

### Community 408 - "make release"
Cohesion: 0.50
Nodes (3): main(), Sum(), TestSum()

### Community 409 - "make test"
Cohesion: 0.50
Nodes (3): main(), Sum(), TestSum()

### Community 410 - "make vet"
Cohesion: 0.50
Nodes (3): main(), Sum(), TestSum()

### Community 411 - "mcp dead transport handling"
Cohesion: 0.50
Nodes (3): main(), Sum(), TestSum()

### Community 412 - "mcp index Rank"
Cohesion: 0.40
Nodes (4): services, releaseId, service, tag

### Community 413 - "MCP OAuth/sampling/elicitation legacy SSE non-goal"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 414 - "mcp scope notes"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 415 - "mcp.servers.<name>"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 416 - "mcp tool system prompt lines"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 417 - "message_style.go background detection"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 418 - "mise tasks mirror make targets"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 419 - "Mising config defaults built-in"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 420 - "moca acp command"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 421 - "MOCA_API_BASE"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 422 - "moca --help exits 0"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 423 - "moca login anthropic takes key with reason"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 424 - "moca logout"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 425 - "MOCA_UPDATE_API"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 426 - "moca --version output"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 427 - "mock SSE server"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 428 - "--mode must name a valid mode"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 429 - "no model selected yet notice"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 430 - "no provider configured notice"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 431 - "nothing is probed without opt-in"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 432 - "oauth known limitation per-login client id"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 433 - "oauth policy record"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 434 - "oauth provider missing or revoked login error"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 435 - "oauth restricted to openai-responses protocol"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 436 - "ollama 400 does-not-support-tools hint"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 437 - "ollama 404 model not found pull hint"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 438 - "ollama capability filtering"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 439 - "ollama declared models override"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 440 - "ollama discovery 401/403 points to /login ollama"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 441 - "ollama MaxOutput window/4 clamp"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 442 - "ollama redisc replaces previous models"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 443 - "ollamaGuard outside the retry wrapper"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 444 - "one bounded plan nudge"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 445 - "one-flush-at-a-time queue"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 446 - "One Go binary"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 447 - "openai oauth endpoint contract probed"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 448 - "-p session slug"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 449 - "-p stderr carries live trace"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 450 - "-p stdout carries final answer only"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 451 - "-p turn end condition"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 452 - "paseo"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 453 - "paste chips toggle alt+p"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 454 - "permissions threat model"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 455 - "phase-1 gate scripts not in repo"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 456 - "phase-3 gate tmux session 2026-10-05"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 457 - "phase-3 live gates with real key"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 458 - "phase-4 live gates"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 459 - "phase-5 gate real MCP servers"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 460 - "phase-5 live legs closed 2026-10-06"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 461 - "phase-6 gate real CLIs"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 462 - "phase-6 live legs"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 463 - "phase branch / chore branch naming"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 464 - "plain go build keeps 0.0.0-dev default"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 465 - "plan rides only on default"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 466 - "project file may not set auto.model"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 467 - "project file may not set universal-star allow"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 468 - "project rules tightening-only in auto"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 469 - "prompts and skills reloaded after run"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 470 - "prune.go"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 471 - "Purpose and non-goals absorbed from DESIGN.md"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 472 - "refresh transient failure retried"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 473 - "refused commands while running"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 474 - "Registry.DiscoverOllama"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 475 - "Registry.Models sorted for the picker"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 476 - "replay signature binding rationale"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 477 - "replay tool input nil or invalid JSON → {}"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 478 - "ResolveMode"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 479 - "response-header bound 120 s"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 480 - "responses terminal detection"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 481 - "--resume/--continue replace the fresh start"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 482 - "resume on TUI too"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 483 - "rev 21"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 484 - "rev 23"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 485 - "rev 25"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 486 - "rev 26"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 487 - "rev 27"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 488 - "rtk and graphify are seeded, not built-in"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 489 - "session append entry types"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 490 - "setup mode retained on -p exit"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 491 - "shell builtins class"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 492 - "shell hard-deny class"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 493 - "shell refused class"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 494 - "ship-gate live legs 2026-10-07"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 495 - "Shrinking-frames guards"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 496 - "SIGINT and SIGTERM cancel in-flight work"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 497 - "SKILL.md frontmatter parsing"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 498 - "slate user band"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 499 - "SPECS.md is the single source of truth"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 500 - "SPECS.md updated at end of every phase PR"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 501 - "status bar shrink order"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 502 - "still open items"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 503 - "stop reason never force-upgraded"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 504 - "stored credential valid for same request"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 505 - "strict import direction rules"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 506 - "string-literal-aware offset scanner"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 507 - "structural interface satisfaction"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 508 - "styling never changes visible text"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 509 - "Threat model absorbed from DESIGN.md"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 510 - "token refresh rotation"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 511 - "tool calls emitted in order"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 512 - "tool calls kept never dropped"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 513 - "truncated segment keeps role"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 514 - "-TUI maps errors via exitFor"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 515 - "TurnEnd state after hard stop"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 516 - "two-line status bar"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 517 - "unknown tool error lists the tools"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 518 - "unparseable rule fails the session build loudly"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 519 - "untrusted workdir project file never read"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 520 - "update bare commit hash exit 1"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 521 - "update.go"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 522 - "update not-newer reports"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 523 - "update refuses go run temp build"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 524 - "update resolves symlinked launcher first"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 525 - "update runs before config load"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 526 - "update writes nothing but the binary"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 527 - "User-Agent moca/<version>"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 528 - "version stamp via -ldflags"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 529 - "vs code acp extension"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 530 - "web fetched content is untrusted input"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 531 - "web private-address gate"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 532 - "web summary line"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 533 - "web tool"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 534 - "welcome product name color"
Cohesion: 0.70
Nodes (3): check_service(), main(), tag_of()

### Community 535 - "v0.9.4 (2026-12-19)"
Cohesion: 0.50
Nodes (4): Context and tool efficiency, Eval instruments and the `longrun` scenario, Review passes, v0.9.4 (2026-12-19)

### Community 537 - "written for cost-per-task"
Cohesion: 0.50
Nodes (3): Token discipline, Tools, Working style

### Community 539 - "zed"
Cohesion: 0.50
Nodes (3): For /graphify add, For --watch, graphify reference: add a URL and watch a folder

### Community 540 - "Zed and ACP TCK manual gates open"
Cohesion: 0.50
Nodes (3): For --cluster-only, For --update (incremental re-extraction), graphify reference: incremental update and cluster-only

### Community 542 - "Skills Inject Reference Calc"
Cohesion: 1.00
Nodes (3): main(), Mean(), Sum()

### Community 543 - "Usage"
Cohesion: 0.50
Nodes (3): Development, ledger, Usage

### Community 544 - "Parse"
Cohesion: 0.50
Nodes (3): Development, ledger, Usage

### Community 546 - "fixture/stats_test.go"
Cohesion: 0.40
Nodes (3): Summary(), TestSummary(), TestSummaryLeavesInputAlone()

### Community 559 - "v0.8.2 (2026-11-14)"
Cohesion: 0.22
Nodes (9): Instruments, after auditing the instrument, `moca skills`, `moca skills fork`, and provenance where you look, `/name` works outside the TUI, Review-pass fixes, The model list belongs to the provider, The six built-ins become first-class: provenance, a fork, and `/name` everywhere, The write guard names the body rule, v0.8.2 (2026-11-14) (+1 more)

### Community 575 - "ResolveEnv"
Cohesion: 0.40
Nodes (6): TestKeepNameWindows(), FilterEnv(), keepName(), serverEnv(), TestFilterEnv(), TestServerEnvExplicitEntryReplacesInherited()

### Community 639 - "v0.4.1-beta (2026-10-14)"
Cohesion: 0.33
Nodes (6): Build, CLI, Docs, Skills, TUI, v0.4.1-beta (2026-10-14)

### Community 640 - "matchWords"
Cohesion: 0.40
Nodes (4): globWord(), matchWords(), textForms(), matcher

### Community 642 - "parseDotEnvValue"
Cohesion: 0.50
Nodes (5): onlyTrailingComment(), parseDotEnvValue(), stripTrailingComment(), unquoteDotEnvDouble(), unquoteDotEnvSingle()

### Community 654 - "reference/release.go"
Cohesion: 0.60
Nodes (4): Patch, comparePatch(), LatestPatchFor(), PatchNumber()

## Knowledge Gaps
- **22 isolated node(s):** `PYTHONDONTWRITEBYTECODE`, `example.com/strictconstraints`, `evalcalc`, `evalcold`, `example.com/codes` (+17 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 2472 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **106 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Agent` connect `Agent` to `time.Time`, `newScript`, `startClient`, `15. Verification status & known items`, `Server`, `Journal`, `SPECS.md — moca normative spec (v0.5.0-beta)`, `11.3 The classifier (`Env.Judge`)`, `11.0 Modes, rules, auto, classifier (v0.4.0-beta)`, `Resume`, `§11 Permissions`, `session`, `10. Tools (eight, frozen)`, `psSidecar`, `newSubdirHintTracker`, `time.Duration`, `newModel`, `ChangesetJournalPath`, `stdioTransport`, `Skill`, `startOff`, `Policy`, `StartOptions`, `Env`, `14. Agent loop`, `state.go`, `runOneShot`, `9.5 ACP server (`moca acp`)`, `Start`, `TestDropdownEnterRunsTheExactName`, `Model`, `Discover`?**
  _High betweenness centrality (0.033) - this node is a cross-community bridge._
- **Are the 486 inferred relationships involving `15. Verification status & known items` (e.g. with `Notice` and `.ContextProfile()`) actually correct?**
  _`15. Verification status & known items` has 486 INFERRED edges - model-reasoned connections that need verification._
- **What connects `PYTHONDONTWRITEBYTECODE`, `example.com/strictconstraints`, `evalcalc` to the rest of the system?**
  _22 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `time.Time` be split into smaller, more focused modules?**
  _Cohesion score 0.10884395835589314 - nodes in this community are weakly interconnected._
- **Why does `model` connect `startClient` to `time.Time`, `with`, `DefaultTheme`, `RenderStatus`, `Registry`, `11.3 The classifier (`Env.Judge`)`, `newAgentModel`, `drained`, `.emit`, `time.Duration`, `newModel`, `Agent`, `prepare`, `newModel`, `Skill`, `release v0.4.0.beta`, `v0.7.2 (2026-10-21)`, `branding_test.go`, `simulate`, `Input`, `Default`, `Client`, `v0.4.0-beta (2026-10-12)`, `14. Agent loop`, `rpc.go`, `agent.go`, `TestExitLabelAndQuitAliasesInDropdownAndHelp`, `v0.8.0 (2026-11-13)`, `v0.4.0-beta (2026-10-12)`, `v0.8.0 (2026-11-13)`, `TestAuthenticate`, `9.5 ACP server (`moca acp`)`, `Start`, `TestDropdownEnterRunsTheExactName`, `Discover`?**
  _High betweenness centrality (0.032) - this node is a cross-community bridge._
- **Are the 486 inferred relationships involving `15. Verification status & known items` (e.g. with `Notice` and `.ContextProfile()`) actually correct?**
  _`15. Verification status & known items` has 486 INFERRED edges - model-reasoned connections that need verification._
- **Should `Manager` be split into smaller, more focused modules?**
  _Cohesion score 0.0784313725490196 - nodes in this community are weakly interconnected._