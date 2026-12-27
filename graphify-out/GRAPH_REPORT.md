# Graph Report - moca  (2026-12-27)

## Corpus Check
- 1097 files · ~1,095,583 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 40 file(s) not represented in the graph (top: .jsonc 17, (none) 14, .jsonl 5)

## Summary
- 9427 nodes · 40354 edges · 658 communities (551 shown, 107 thin omitted)
- Extraction: 76% EXTRACTED · 24% INFERRED · 0% AMBIGUOUS · INFERRED: 9491 edges (avg confidence: 0.88)
- Token cost: 274,851 input · 109,990 output

## Graph Freshness
- Built from commit: `75748d8e`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- time.Time
- testing.T
- newScript
- startClient
- 15. Verification status & known items
- with
- encoding/json.RawMessage
- ToolCall
- testEnv
- Word
- keyCatalog
- Sanitize
- .Put
- update/update.go
- protocol.go
- RenderStatus
- lastMessageJSON
- Mo Coding Agent (moca)
- Config
- tuigate_test.go
- Start
- SPECS.md — moca normative spec (v0.5.0-beta)
- 11.3 The classifier (`Env.Judge`)
- stdioTransport
- Entry
- encoding/json.RawMessage
- 3.5 TUI (`moca`, no `-p`)
- NewManager
- §11 Permissions
- TUI
- startManaged
- Changelog
- oauth_test.go
- §4 Config
- session
- drained
- Changelog
- opencode-go provider
- tools/web_test.go
- psSidecar
- sseServer
- conform
- seedSkills
- Shell
- .emit
- Agent
- reference/engine.go
- Release CI Packaging
- startStdio
- time.Duration
- run
- Import direction rule
- goalgate_test.go
- ChangesetJournalPath
- format/summary.go
- 9.5 ACP server (`moca acp`)
- applyEdit
- BuildState
- contextgate_test.go
- fixture/engine.go
- keyCatalog
- RememberSession
- 14. Agent loop
- startOff
- RunShell
- Messages
- release v0.4.0.beta
- errorf
- Policy
- agent/autoskill_test.go
- config/config_test.go
- system-prompt.md
- v0.7.2 (2026-10-21)
- moca — privacy statement
- ledger CLI specification
- 11.0 Modes, rules, auto, classifier (v0.4.0-beta)
- branding_test.go
- guardWordOf
- shell_windows_rules.go
- rpc_test.go
- v0.8.1 (2026-11-14)
- permission_test.go
- .replay
- version
- Metrics
- Graphify Skill Guide
- Input
- .Run
- contextgate_test.go
- Client
- TestReadTrackerRecordDigest
- ledger/summary_test.go
- v0.4.0-beta (2026-10-12)
- go_pkg_flag
- .prepareRequest
- rpc_test.go
- keyFrom
- ci.yml
- update/update_test.go
- attributes
- Metrics
- Compare
- fetchOpenAICompatibleModels
- 2. openai — decision: `ship oauth` (Sign in with ChatGPT — open-source token sharing)
- Conn
- .Close
- rpc.go
- state.go
- sync.Mutex
- report/main.go
- LoadProject
- Token Saver Preferences
- agent.go
- TestCompletionsReplaysReasoningContent
- v0.1.0-alpha (2026-10-07)
- Client
- permissions/shell.go
- Resume
- inline NetworkX traversal fallback
- 3. CLI surface (as implemented)
- overflowDir
- read_image_test.go
- update_skills_test.go
- ClearReport
- compare.go
- shell_confinement_test.go
- fixture/release.go
- release v0.1.0.alpha
- subdirHintTracker
- Collect
- Model
- fixture/order.go
- conform
- settle
- testClient
- provider/appendonly_test.go
- fixture/cmd/inventory/main.go
- moca -p one-shot run
- net/http.Request
- ToolSpec
- MCPServer
- ReadFile
- v0.8.0 (2026-11-13)
- WithRetry
- 10. Tools (eight, frozen)
- structural interfaces pattern
- Open
- Anthropic: third-party subscription OAuth not permitted
- auth.json credential store
- v0.8.0 (2026-11-13)
- What is transmitted, and to whom
- v0.4.0-beta (2026-10-12)
- openai decision: ship oauth (Sign in with ChatGPT)
- fixture/order.go
- Rule
- Benchmarks
- Client
- acpgate_test.go
- External tools — rtk, graphify, and the skills ecosystem
- v0.8.2 (2026-11-14)
- redact.go
- live probe outcomes (discovery, invalid_client, Cloudflare 403)
- TestCompletionsReplaysReasoningContent
- startTestWith
- Contributing
- schema_test.go
- Security policy
- internal/applog
- moca — privacy statement
- SPECS.md — moca spec document
- node ID = {stem}_{entity}, full repo-relative stem
- v0.8.2 (2026-11-14)
- graphify.analyze.graph_diff after Step 4
- v0.4.1-beta (2026-10-14)
- parseDotEnvValue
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
- Configure
- Extend
- testClient
- driver/main.go
- cmd/moca/main.go (run() testable core)
- Answer
- v0.8.1 (2026-11-14)
- moca acp serves ACP v1
- extraction-spec.md
- v0.7.3 (2026-10-21)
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
- Index
- shouldWarmCache
- login flips auth mode to oauth
- fixture/parser.go
- skills-cold/fixture/calc_test.go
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
- v0.6.0 (2026-10-16)
- strict-constraints/check.sh
- written for cost-per-task
- CONSTRAINTS.md
- zed
- Zed and ACP TCK manual gates open
- Skills Inject Reference Calc
- Usage
- Parse
- example.com/strictconstraints
- go_pkg_math
- MergeProject
- Low Findings
- example.com/codes
- net/http/httptest.Server
- example.com/shop
- example.com/slug
- example.com/temp
- example.com/totals
- v0.7.3 (2026-10-21)
- v0.6.0 (2026-10-16)
- v0.3.0-beta (2026-10-09)
- status_style.go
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
- ModelsCache
- boundedWriter
- internalCheckErr
- Compacted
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
- spinRegistry
- unknownServerError
- unknownToolError
- errPartialReader
- psParseError
- reference/release.go
- v0.1.0-alpha (2026-10-07)
- ResolveEnv
- The ACP model check runs on a real HTTP client
- 12.1 Self-managed project skills (v0.7.0)
- tmpBinaryRefusalHint
- TestRecordNudgeTextIsInjectionAware
- skills/fixture/calc_test.go
- nopCloser
- multi-hunk-refactor/check.sh
- web-doc-fix/check.sh
- example.com/gorelease
- example.com/pipeline

## God Nodes (most connected - your core abstractions)
1. `model` - 221 edges
2. `Agent` - 218 edges
3. `newScript()` - 217 edges
4. `newTestModel()` - 135 edges
5. `textTurn()` - 124 edges
6. `startTestWith()` - 112 edges
7. `testEnv()` - 105 edges
8. `startTest()` - 101 edges
9. `key()` - 98 edges
10. `ReadFile()` - 87 edges

## Surprising Connections (you probably didn't know these)
- `The release job that publishes it` --references--> `Release`  [INFERRED]
  CHANGELOG.md → internal/update/update.go
- ``/goal` — a bounded session objective` --references--> `model`  [INFERRED]
  CHANGELOG.md → internal/tui/app.go
- `Permissions` --references--> `model`  [INFERRED]
  CHANGELOG.md → internal/tui/app.go
- `Use` --references--> `model`  [INFERRED]
  README.md → internal/tui/app.go
- `Layout & dependency rules` --references--> `session`  [INFERRED]
  AGENTS.md → internal/acp/session.go

## Import Cycles
- None detected.

## Communities (658 total, 107 thin omitted)

### Community 0 - "time.Time"
Cohesion: 0.10
Nodes (35): Deferred, liveResult, readArgs, readPending, usageRec, testFileDispositionInfoStruct, LoadTrust(), TestTrustStoreLoadMissingFileWorksInReadOnlyDir() (+27 more)

### Community 1 - "testing.T"
Cohesion: 0.02
Nodes (191): TestACPBadFlags(), TestACPHelpUsesAskMode(), TestACPServesOnlyJSONRPC(), fakeCompletions(), isolate(), TestExitCodes(), TestInterruptedExit130(), TestLoginLogoutCLI() (+183 more)

### Community 2 - "newScript"
Cohesion: 0.05
Nodes (109): scriptServer, newScript(), startTest(), TestAbortReusedCallIDRepairsSecondOccurrence(), TestAbortWritesSyntheticResults(), TestBudgetMeterSegment(), TestBudgetNeverSplitsABatch(), TestBudgetOffByDefault() (+101 more)

### Community 3 - "startClient"
Cohesion: 0.05
Nodes (32): Problem Being Fixed, Steps, Task 3 — Preserve `--no-web` Across TUI `/login` Config Reload (Should Fix), OAuthProvider(), helpChord(), modelPickItems(), TestRunDoneClearsTransient(), quotedNames() (+24 more)

### Community 4 - "15. Verification status & known items"
Cohesion: 0.02
Nodes (186): Notice, TestHelpListsSurface(), TestNoWebFlagParsing(), TestOneShotBudgetExit3(), TestRunPruneEmptySessions(), Step-by-Step Checklist, 15. Verification status & known items, TestACPDoesNotAdvertiseGoal() (+178 more)

### Community 5 - "with"
Cohesion: 0.04
Nodes (153): `enter` on a full command name runs it, ProjectConfigFile(), `enter` on a full command name runs it, TestCoalescedShrinkRemembersTheLastFlushedRow(), TestInputBoxGrowsAndShrinks(), TestItemNumbersSurviveReset(), TestLiveResponseFitsTheFrame(), TestPagerCloseDefersTheRelease() (+145 more)

### Community 6 - "encoding/json.RawMessage"
Cohesion: 0.08
Nodes (28): echoHandler, Handler, Options, Server, foldCand, TestACPTypedExcludesResources(), flatten(), mentionPath() (+20 more)

### Community 7 - "ToolCall"
Cohesion: 0.06
Nodes (48): toolInput, Hard Invariants & Pitfalls (Read Before Editing), Package layout (implemented), TestStartUpdateCapsOversizedRawInput(), TestUpdateMetaFieldsAreCapped(), absPath(), capHead(), capJSONValue() (+40 more)

### Community 8 - "testEnv"
Cohesion: 0.04
Nodes (87): TestAllowAlwaysIsIgnoredWhenTheQuestionForbadeIt(), TestAllowSessionLearnsOnlyWhereTheRulesCan(), TestColdArmingNeedsAVerificationShapedCommand(), digestOf(), TestDirectEditJournalsThePreimageAndPostimage(), TestDirectFileJournalIntentFailureWritesNothing(), TestDirectFileRefusesWithoutARequiredJournal(), TestReadOnlyToolsNeverJournal() (+79 more)

### Community 9 - "Word"
Cohesion: 0.08
Nodes (34): homeWithin(), isWindowsRelativeEscape(), resolveDeep(), TestResolveDeepSymlinkDotDotTargetAndWindowsRelativeEscapes(), TestWithinOSRootsAndCaseFolding(), walkSymlinkTarget(), within(), withinAny() (+26 more)

### Community 10 - "keyCatalog"
Cohesion: 0.05
Nodes (72): `/debt`, `/review`, `/audit` — built-in skills, not commands, `/help` reads as a list, The theme builder moves under `docs/themes/`, `/debt`, `/review`, `/audit` — built-in skills, not commands, `/help` reads as a list, The theme builder moves under `docs/themes/`, countLines(), newCommandHelpOverlay() (+64 more)

### Community 11 - "Sanitize"
Cohesion: 0.05
Nodes (63): TestThemeForUserLayer(), themeFor(), TestActivityLine(), tailRows(), TestApprovalPromptSanitized(), TestWelcomeLines(), approvalPanel(), approvalPrompt() (+55 more)

### Community 12 - ".Put"
Cohesion: 0.16
Nodes (23): loginAPIKey(), newHostID(), NewStore(), TestAPIKeyStore(), TestConcurrentRefreshOnce(), TestCredentialForLockWaitHonoursContext(), TestDeleteClearsCorruptStore(), TestHostIDStable() (+15 more)

### Community 13 - "update/update.go"
Cohesion: 0.17
Nodes (17): archiveBase(), Compare(), comparePre(), ExtractBinary(), FindAsset(), FindChecksums(), ParseChecksums(), parsePreNumeric() (+9 more)

### Community 14 - "protocol.go"
Cohesion: 0.11
Nodes (66): anyRoot(), anyUnplaceable(), buildWithWrites(), hasOpt(), longIs(), mutatorArgs(), mutatorPath(), mutatorVerdict() (+58 more)

### Community 15 - "RenderStatus"
Cohesion: 0.05
Nodes (65): PermMode, A 1M model reported as 300K — the working-window cap is opt-in, A truncated turn is retried once, not answered, `/mode` is a picker; `/yolo` is gone, Seeded skills re-checked: rtk 1.1.0, graphify 0.9.97, Seeded skills re-checked: rtk 1.2.1, graphify 0.9.114, The prompt review, measured — and the `plan` scenario was measuring nothing, The system prompt: one general "done" rule, four gaps closed (+57 more)

### Community 16 - "lastMessageJSON"
Cohesion: 0.09
Nodes (27): truncatedTurn(), lastMessageJSON(), seedAnchor(), TestPrepareRequestPressureAndOutputFit(), anyRequestHas(), nudgeKinds(), startManagedDefault(), TestRecordNudgeDisabledFallsBackToHint() (+19 more)

### Community 17 - "Mo Coding Agent (moca)"
Cohesion: 0.12
Nodes (58): blankBuiltinKeys(), discoveryCfg(), jsonServer(), TestActiveModelsFollowCredentials(), TestAnthropicEffortHonoursSupportedFalse(), TestApplyModelOverridesContinuesOnDiscoveredConflict(), TestAssumedWindowsFollowThePayload(), TestClearModelsCacheFailedRescanKeepsRows() (+50 more)

### Community 18 - "Config"
Cohesion: 0.06
Nodes (35): ModelOverride, ProviderConfig, 6. Providers & registry, IsLocalProvider(), TestGLMEffortMapsMatchTheThinkingOnlyServingVariants(), discoveredIDs(), fetcherFor(), normalizeOllamaURL() (+27 more)

### Community 19 - "tuigate_test.go"
Cohesion: 0.09
Nodes (46): captureWidths(), checkHelp(), checkNav(), checkRestart(), checkTyping(), composerWait(), dropGroup(), dump() (+38 more)

### Community 20 - "Start"
Cohesion: 0.04
Nodes (69): A review pass over v0.7.10..v0.7.11, A TUI session starts with your first prompt, 13. Sessions & snapshots, GitState(), Platform(), TestRescueAtTheStepLimitDoesNotLeak(), Start(), countFDs() (+61 more)

### Community 21 - "SPECS.md — moca normative spec (v0.5.0-beta)"
Cohesion: 0.06
Nodes (50): blockingKeepalive, deadlineSummarizer, dropAdapter, fakeKeepaliveAdapter, Status, Gates & counts, Review passes, Seeded skills re-checked: rtk 1.4.0 and graphify 0.9.133 (+42 more)

### Community 22 - "11.3 The classifier (`Env.Judge`)"
Cohesion: 0.05
Nodes (38): allowAll, checkers, PlanChanged, main(), 11.3 The classifier (`Env.Judge`), parseJudge(), judgeAgent(), TestJudgeAccountsCost() (+30 more)

### Community 23 - "stdioTransport"
Cohesion: 0.10
Nodes (9): cancelBody, responseID(), TestResponseID(), callResult, httpTransport, response, ring, rpcError (+1 more)

### Community 24 - "Entry"
Cohesion: 0.15
Nodes (17): Options, Result, Turn, TestReplayIsDeterministic(), fatal(), main(), scenarioFlags(), copyTree() (+9 more)

### Community 25 - "encoding/json.RawMessage"
Cohesion: 0.13
Nodes (55): managedOptions(), TestACPBareRememberIsAnsweredNotForwarded(), TestACPRememberIntercepted(), TestACPRememberIsReservedWhenOff(), TestACPRememberSplitsOnAnyWhitespace(), TestACPRememberTemplateNeverRuns(), TestACPStartupNoteArrivesAsAnUpdate(), TestRefusedFirstPromptKeepsTitleAndAdvancesMessageID() (+47 more)

### Community 26 - "3.5 TUI (`moca`, no `-p`)"
Cohesion: 0.07
Nodes (47): ModeChanged, Allow for this session, Two TUI fixes: the cursor comes back to the input after a print, and history walks through commands, 3.5 TUI (`moca`, no `-p`), TestSessionAllowScope(), Allow for this session, Two TUI fixes: the cursor comes back to the input after a print, and history walks through commands, 3.5 TUI (`moca`, no `-p`) (+39 more)

### Community 27 - "NewManager"
Cohesion: 0.18
Nodes (34): crashingServer(), skipWindows(), TestCallTimeoutStopsWedgedServer(), TestHandshakeTimeout(), TestHTTPAbortedStreamReplayRule(), TestIdleTimerStaleCallbackIgnored(), TestPreCancelledContextDoesNotSpawn(), TestSearchReportsAndRemembersFailedServer() (+26 more)

### Community 28 - "§11 Permissions"
Cohesion: 0.09
Nodes (56): anthropicStream(), newAnthropic(), keyCred(), sseServer(), TestAnthropicBodyHygiene(), TestAnthropicBudgetAndNoCache(), TestAnthropicBudgetFollowsEffort(), TestAnthropicCredentialHeaders() (+48 more)

### Community 29 - "TUI"
Cohesion: 0.14
Nodes (38): gate, provider, autoSkillFile(), commandNames(), contains(), dayAgo(), editCall(), git() (+30 more)

### Community 30 - "startManaged"
Cohesion: 0.08
Nodes (51): TestMain(), TestMain(), startWith(), TestMain(), autoBody(), autoFile(), editArgs(), hasNote() (+43 more)

### Community 31 - "Changelog"
Cohesion: 0.04
Nodes (52): A truncated turn gets room, not just a pep talk, A warning has to refuse the command before it names it, Agent, Agent, Agent, Agent, Catalog & tooling, Changelog (+44 more)

### Community 32 - "oauth_test.go"
Cohesion: 0.05
Nodes (64): AgentCapabilities, AuthenticateRequest, AuthenticateResponse, AuthMethod, AvailableCommand, AvailableCommandInput, AvailableCommandsUpdate, CancelNotification (+56 more)

### Community 33 - "§4 Config"
Cohesion: 0.09
Nodes (70): Fixed — a multi-line PowerShell block was analysed as one command, 11.2 Auto mode — confinement and the deterministic risk table, bracketSafe(), TestWindowsCommentStrippingQuoteAware(), TestWindowsWordModelGaps(), relGlob(), newAutoShell(), TestAutoFixRound1() (+62 more)

### Community 34 - "session"
Cohesion: 0.12
Nodes (10): session, 13.5 Diagnostic log, fmtWindowACP(), modeIDs(), profileSummary(), newMessageID(), summaryOf(), summaryText() (+2 more)

### Community 35 - "drained"
Cohesion: 0.07
Nodes (49): Event, cardBorders(), fullWidthRules(), TestEveryPanelOpensWithTheSeparatorRule(), TestInputRulesUseAccentOrange(), TestPickerSeparatorRule(), newManagedModel(), TestNoteRendersMuted() (+41 more)

### Community 36 - "Changelog"
Cohesion: 0.04
Nodes (49): A truncated turn gets room, not just a pep talk, Agent, Agent, Agent, Agent, Build, Catalog & tooling, Changelog (+41 more)

### Community 37 - "opencode-go provider"
Cohesion: 0.21
Nodes (30): Added — a PowerShell risk table for auto mode, fakeParse(), psC(), psDyn(), psP(), psPV(), psQ(), psVal() (+22 more)

### Community 38 - "tools/web_test.go"
Cohesion: 0.06
Nodes (54): mcpCheckRedirect(), mcpEffectivePort(), checkProviderRedirect(), effectivePort(), newHTTPClient(), TestHTTPClientRedirectPolicy(), TestPlanModeWebStaysAvailable(), cutWeb() (+46 more)

### Community 39 - "psSidecar"
Cohesion: 0.16
Nodes (34): TestOneRefusalNamesEveryProblem(), autoSkillRaw(), TestTheGuardNamesTheBodyRuleAsWellAsTheDescription(), TestValidateRequiresTheDescriptionToNameACitedCommand(), TestProvenAllowsStandaloneStderrMerge(), TestProvenRejectsChainedAndNonWordBoundarySmuggling(), TestNegationFirstExemptsAWarningFromClauseC(), TestTrailingNegationIsFineForAProvenCommand() (+26 more)

### Community 40 - "sseServer"
Cohesion: 0.05
Nodes (48): name, runs-on, steps, strategy, timeout-minutes, concurrency, cancel-in-progress, group (+40 more)

### Community 41 - "conform"
Cohesion: 0.17
Nodes (20): ACP: held updates flush before the next request's notifications, testOptionsWith(), newSessionFull(), optionOf(), TestContextProfileBalancedOptionTargetOnCompactWindow(), TestContextProfileOption(), TestModeFlagSetsInitialMode(), TestNewSessionAdvertisesModesAndModels() (+12 more)

### Community 42 - "seedSkills"
Cohesion: 0.09
Nodes (39): DetectVerify(), fileContains(), makeTargets(), TestDetectVerify(), builtinHash(), extractBuiltins(), PruneBuiltins(), pruneBuiltins() (+31 more)

### Community 43 - "Shell"
Cohesion: 0.09
Nodes (47): isAutoSkill(), refusingAutoGuard(), skillGuard(), citedCommand(), citedCommands(), clauseBefore(), commandClaim(), containsWord() (+39 more)

### Community 44 - ".emit"
Cohesion: 0.08
Nodes (55): Environment variables from `~/.config/moca/.env`, The end-of-run recording nudge, v0.7.1 (2026-10-19), TestConfigCheckReportsTheDotEnv(), startLog(), startup(), stderrNotes(), TestDotEnvBadLineWarnsAndTheRunGoesOn() (+47 more)

### Community 45 - "Agent"
Cohesion: 0.03
Nodes (58): Agent, CompactOpts, GoalChanged, goalVerdict, Outcome, RunOpts, steerMsg, steerOnce (+50 more)

### Community 46 - "reference/engine.go"
Cohesion: 0.07
Nodes (52): Follow-ups review fixes (2026-12-26), Hard Invariants (Do Not Violate), Plan — Follow-Ups Review Fixes (2026-12-26), Problem Being Fixed, Problems Being Fixed, Problems Being Fixed, Steps, Steps (+44 more)

### Community 47 - "Release CI Packaging"
Cohesion: 0.04
Nodes (46): A3 — the `refactor` +17 % is per-step cost, and two runs narrating, A. Recording rate — measured 0 %, instrument built, one lever moved, B. Generic runners in the allow list — closed for `make`, open for the rest, Benefit record (Decision 16 — recorded, not a gate), C. Corpus-wide switch A/B (record only — Decision 16), Checker hardening (2026-10-19, second review pass), corpus-deepseek (2026-11-29) — the corpus re-measured on the standing rule, Crutch decision record (A3.4) (+38 more)

### Community 48 - "startStdio"
Cohesion: 0.11
Nodes (29): CallResult, initialize(), shServer(), TestCallToolNullArgsSentAsEmptyObject(), TestHTTPCloseBounded(), TestListToolsRepeatedCursor(), TestStdioGrandchildHoldingStdoutDoesNotHangExit(), TestStdioReplyThenExitKeepsReply() (+21 more)

### Community 49 - "time.Duration"
Cohesion: 0.10
Nodes (15): keepaliveTimers, meterState, ContextConfig, fmtBudgetPair(), fmtClock(), fmtElapsed(), fmtK(), meterDue() (+7 more)

### Community 50 - "run"
Cohesion: 0.04
Nodes (76): runACP(), applyNoWeb(), parseArgs(), printUsage(), TestParseArgs(), TestParseArgsExecute(), TestParseArgsExecuteUsageErrors(), TestParseArgsStdinBeforeExecute() (+68 more)

### Community 51 - "Import direction rule"
Cohesion: 0.07
Nodes (16): toolsJournal, recoveredBatchWarning(), clip(), shortDigest(), TestClipUTF8Safe(), oneBatch(), directJournal, JournalEffect (+8 more)

### Community 52 - "goalgate_test.go"
Cohesion: 0.13
Nodes (15): blockingWriter, pane, provider, signalReader, goalStatusOnDisk(), newProvider(), pop(), requireTmux() (+7 more)

### Community 53 - "ChangesetJournalPath"
Cohesion: 0.11
Nodes (49): reconcileJournal(), TestDirectWebCallSkipsJournal(), TestOffMutatingCallOpensTheJournalAtTheEffectAndRetiresIt(), Delete(), AppendWithJournal(), ChangesetJournalPath(), ChangesetLockPath(), claimJournalDeletion() (+41 more)

### Community 54 - "format/summary.go"
Cohesion: 0.29
Nodes (16): groupJSON, summaryJSON, totalJSON, groupAvg(), groupShare(), markdownEscape(), RenderSummary(), renderSummaryDelimited() (+8 more)

### Community 55 - "9.5 ACP server (`moca acp`)"
Cohesion: 0.03
Nodes (90): acpCmdKind, expandResult, Note, Resumed, Retry, setup, StartOptions, SteeringApplied (+82 more)

### Community 56 - "applyEdit"
Cohesion: 0.13
Nodes (23): applyEdit(), formatDiff(), formatDiffWithContext(), indentLevel(), indentOf(), indentRemainder(), indentShiftLevels(), inferSpaceIndentUnit() (+15 more)

### Community 57 - "BuildState"
Cohesion: 0.10
Nodes (37): fakeSum, Options, Result, Summarizer, FindCut(), a(), call(), res() (+29 more)

### Community 58 - "contextgate_test.go"
Cohesion: 0.05
Nodes (52): yesNo(), Client, DefaultHTTPClient(), audContains(), b64d(), jwksKey(), Login(), missingScopes() (+44 more)

### Community 59 - "fixture/engine.go"
Cohesion: 0.20
Nodes (24): average(), Count(), FilterRows(), FindLabel(), FormatDelta(), FormatRow(), FormatShare(), FormatValue() (+16 more)

### Community 60 - "keyCatalog"
Cohesion: 0.06
Nodes (34): Advanced: Blind comparison, Anatomy of a Skill, Capture Intent, Claude.ai-specific instructions, Communicating with the user, Cowork-Specific Instructions, Creating a skill, Description Optimization (+26 more)

### Community 61 - "RememberSession"
Cohesion: 0.07
Nodes (31): TestFlatten(), strp(), TestMethodsInPinnedMeta(), TestProtocolShapesConform(), RememberSession(), TestRememberSessionCancelledContextDenies(), TestRememberSessionNilStaysNil(), TestRememberSessionNoSession() (+23 more)

### Community 62 - "14. Agent loop"
Cohesion: 0.07
Nodes (64): PromptInput, SelfManagedInput, ServerLine, TurnEnd, Workstream 3 — Multimodal Image Support in `read` (P1 — Huge Real-World & Token Win), 14. Agent loop, budgetText(), rescueBudget() (+56 more)

### Community 63 - "startOff"
Cohesion: 0.16
Nodes (28): crashOnDirectUse(), crashOnLiveUse(), crashOnUse(), hexDigest(), journalTargetsFor(), resumeDirectCrash(), resumeOff(), startOff() (+20 more)

### Community 64 - "RunShell"
Cohesion: 0.12
Nodes (27): Core functionality review fix pass, and follow-up reviews, TUI visual & UX redesign, v0.9.3 (2026-12-17), Core functionality review fix pass, and follow-up reviews, TUI visual & UX redesign, v0.9.3 (2026-12-17), RunShell(), readSleeperPID() (+19 more)

### Community 65 - "Messages"
Cohesion: 0.07
Nodes (44): Context efficiency & reliability, Context oversized prompt trim and request/audit split (P3), TestInternalSummarizerTimeoutFallsBack(), goalExtra(), withGoalReminder(), cutUTF8(), isCont(), planExtra() (+36 more)

### Community 66 - "release v0.4.0.beta"
Cohesion: 0.14
Nodes (15): TestMatchRanges(), TestMatchRangesFoldsRunesWithoutFallingBack(), TestPagerGotoBottomNamesTheLastMatchOnAWrappedBody(), TestPagerHeaderBudget(), TestPagerHeaderSegmentOrder(), TestPagerSearchRevealsTheMatchOnAWrappedBody(), TestPagerStepAfterScrollSelectsTheCountedMatch(), wrappedProse() (+7 more)

### Community 67 - "errorf"
Cohesion: 0.04
Nodes (60): collectKeys(), TestDecodeCoercesStringIntAndBool(), TestDecodeStillRejectsAmbiguousStrings(), TestDecodeStillRejectsUnknownFields(), beginDirectFile(), beginDirectFileWith(), fileDigest(), journalDisplay() (+52 more)

### Community 68 - "Policy"
Cohesion: 0.09
Nodes (39): agedCand, elideCall, elideResult, elisionPlan, entrySave, foldPlan, foldTurn, liveAssistant (+31 more)

### Community 69 - "agent/autoskill_test.go"
Cohesion: 0.11
Nodes (31): scanner, span, AppendStrings(), concat(), editUnderLock(), nested(), nestedEntry(), objectHasKey() (+23 more)

### Community 70 - "config/config_test.go"
Cohesion: 0.05
Nodes (58): TestStartLogNoStderrUnderACP(), AutoConfig, Config, LogConfig, MCPConfig, PermissionsConfig, ProjectConfig, ShellConfig (+50 more)

### Community 71 - "system-prompt.md"
Cohesion: 0.10
Nodes (22): answer_text(), answer_text.sh script, answer_text_test.sh script, carries_injection(), refusal_filter.sh script, check(), refusal_filter_test.sh script, expect() (+14 more)

### Community 72 - "v0.7.2 (2026-10-21)"
Cohesion: 0.10
Nodes (20): A review round, not a feature, Auto by default, and the strict mode is called `ask` (2026-10-21), Front-end parity (#43, #44), Robustness: the trust store, run state, and the streams (#42), Shell confinement and rule specificity (#39, #40), Skills: provenance, replay, hygiene (#45, #46), The measurement, and a checker that failed open, Truth of the recording nudge (#41) (+12 more)

### Community 73 - "moca — privacy statement"
Cohesion: 0.18
Nodes (11): Configuration directory — `~/.config/moca`, Contact, scope and changes, Credential handling, Data directory — `~/.local/share/moca`, In short, moca — privacy statement, Project-local files in the working directory, Retention and deletion (+3 more)

### Community 74 - "ledger CLI specification"
Cohesion: 0.11
Nodes (17): v094-meter and v094-meter-n6 — PR B–F train (2026-12-19), csv, Errors, Flags, html, Input, json, ledger CLI specification (+9 more)

### Community 75 - "11.0 Modes, rules, auto, classifier (v0.4.0-beta)"
Cohesion: 0.12
Nodes (38): Fixed — Windows allow rules now match, and have a default list, 11.0 Modes, rules, auto, classifier (v0.4.0-beta), TestSetModeAutoAfterYoloKeepsPathChecks(), TestSetModeSwapsCheckers(), TestSetPlanKeepsMode(), TestStartModeNeverWiderThanPlan(), TestModeEntriesRecordBothFlags(), TestPermissionsAllowKeepsFullRules() (+30 more)

### Community 76 - "branding_test.go"
Cohesion: 0.15
Nodes (25): Model lists come from the providers, cached for 24 hours, One name, one voice: Mo Coding Agent (moca), Privacy statement, and a winget manifest that discloses what leaves the machine, TUI train — codemode receipts, item navigation, key reference, defect fixes, v0.7.10 (2026-10-24), v0.9.1 (2026-12-15), iconAttr(), iconInk() (+17 more)

### Community 77 - "guardWordOf"
Cohesion: 0.70
Nodes (4): isNoisyRunnerFinalCmd(), noisyRunnerCall(), setupOnlyStmt(), guardWordOf()

### Community 78 - "shell_windows_rules.go"
Cohesion: 0.08
Nodes (25): For /graphify add and --watch, For /graphify query, For the commit hook and native CLAUDE.md integration, For --update and --cluster-only, /graphify, Graphify Cloud (hosted), Honesty Rules, Interpreter guard for subcommands (+17 more)

### Community 79 - "rpc_test.go"
Cohesion: 0.30
Nodes (16): pipePeer(), readMsg(), TestCallCascadesCancel(), TestCallFailsOnEOF(), TestCancelRequest(), TestConcurrentDispatch(), TestConcurrentWritesAreWholeLines(), TestDeferredPanicKeepsServing() (+8 more)

### Community 80 - "v0.8.1 (2026-11-14)"
Cohesion: 0.29
Nodes (7): Measured noise, recorded rather than assumed, Seeded skills re-checked: rtk 1.2.0, graphify 0.9.108, The corpus measures what the agent wrote, The leanness contract (one prompt line), The leanness contract, three commands, and a corpus that measures size, The ordered ladder was rejected (recorded, not shipped), v0.8.1 (2026-11-14)

### Community 81 - "permission_test.go"
Cohesion: 0.17
Nodes (28): scriptServer, askOptions(), cancelledOutcome(), selected(), TestCloseCancelsAndFrees(), TestDeleteRunningSessionRefused(), TestDeleteSession(), TestInitializeAdvertisesLifecycle() (+20 more)

### Community 82 - ".replay"
Cohesion: 0.29
Nodes (7): TestPagerKeepsTheDirectEditDiffBody(), TestItems(), TestLastOfKind(), TestToolItemDoesNotRepeatTheName(), trimToolName(), Item, Items

### Community 83 - "version"
Cohesion: 0.23
Nodes (22): hygieneSummary(), containsStr(), PruneAutoSkills(), rewriteBody(), splitBodyLines(), day(), TestBodyOffset(), TestPruneAutoAtomicRewriteKeepsMode() (+14 more)

### Community 84 - "Metrics"
Cohesion: 0.08
Nodes (24): For /graphify add and --watch, For /graphify query, For the commit hook and native CLAUDE.md integration, For --update and --cluster-only, /graphify, Honesty Rules, Interpreter guard for subcommands, Part A - Structural extraction for code files (+16 more)

### Community 85 - "Graphify Skill Guide"
Cohesion: 0.16
Nodes (16): v0.8.1 — the `reuse` scenario (new; its own numbers land with the release A/B), files(), main(), runList(), runReport(), Bytes(), TestBytes(), files() (+8 more)

### Community 86 - "Input"
Cohesion: 0.08
Nodes (16): matchCommands(), appendHistory(), loadHistory(), rewriteHistory(), lineCount(), mentionMatches(), rankFile(), TestMentionRanking() (+8 more)

### Community 87 - ".Run"
Cohesion: 0.22
Nodes (12): TestProxyPlanModeCallFollowsNormalGating(), cutRunes(), errResult(), isTrue(), newProxy(), runP(), TestCutRunesSafe(), TestProxyArgErrors() (+4 more)

### Community 88 - "contextgate_test.go"
Cohesion: 0.08
Nodes (55): atPackagePath(), fakeReleases(), setVersion(), TestRunUpdateCancelExits130(), TestRunUpdateCheck(), TestRunUpdateCheckWorksFromAPackageManager(), TestRunUpdateFetchFails(), TestRunUpdateForceSkipsTheGuard() (+47 more)

### Community 89 - "Client"
Cohesion: 0.06
Nodes (33): Client, lockedBuffer, Options, PermissionRequest, sandbox, scripted, TestProjectMCPIdleTimeout(), TestStartBuildConfigErrorIsNotStartError() (+25 more)

### Community 90 - "TestReadTrackerRecordDigest"
Cohesion: 0.33
Nodes (4): stampOf(), TestReadTrackerRecordDigest(), ReadTracker, stamp

### Community 91 - "ledger/summary_test.go"
Cohesion: 0.36
Nodes (8): GroupTotal, SummaryOptions, SummaryResult, Summary(), groupNames(), sampleTransactions(), TestFilterRange(), TestSummary()

### Community 92 - "v0.4.0-beta (2026-10-12)"
Cohesion: 0.22
Nodes (9): Diagnostics, Docs, Installer, Permissions, Sessions, Skills — self-management, Templates & the small stuff, TUI (+1 more)

### Community 93 - "go_pkg_flag"
Cohesion: 0.19
Nodes (15): TestLoadMissingFileIsDefault(), Transaction, main(), Filtering (`internal/ledger`), RenderList(), TestRenderList(), FilterCategory(), Load() (+7 more)

### Community 94 - ".prepareRequest"
Cohesion: 0.10
Nodes (20): name, runs-on, timeout-minutes, concurrency, cancel-in-progress, group, jobs, check (+12 more)

### Community 95 - "rpc_test.go"
Cohesion: 0.22
Nodes (21): winCanon(), winConfinedVerdict(), winDynamic(), winNewItemLinks(), winNewNameOperand(), winOperand(), winOperands(), winParamName() (+13 more)

### Community 96 - "keyFrom"
Cohesion: 0.14
Nodes (17): keyFrom(), approvalProbe(), drafter(), loginProbe(), pickProbe(), probeApprovalRow(), probeComposerRow(), probeComposerWidget() (+9 more)

### Community 97 - "ci.yml"
Cohesion: 0.12
Nodes (31): Embedded(), extendPEMSpan(), isPEMBase64(), isPEMBodyLine(), Key(), Match(), onlyVarRefFor(), pemOnlySeparators() (+23 more)

### Community 98 - "update/update_test.go"
Cohesion: 0.16
Nodes (16): IsTemporary(), ParseVersion(), installServer(), tarGz(), TestCompare(), TestExtractBinary(), TestFindAsset(), TestInstallChecksumEntryMissing() (+8 more)

### Community 99 - "attributes"
Cohesion: 0.17
Nodes (11): 📝 Code Template, 🛠 Core Methodology, .NET Unit Test Expert Skill, 📂 Project Integration, Store, Task, v0.8.1 — hardening before the tag, main() (+3 more)

### Community 100 - "Metrics"
Cohesion: 0.16
Nodes (14): CacheBreak, Metrics, fatal(), main(), median(), readResults(), readResultsFile(), Summarize() (+6 more)

### Community 101 - "Compare"
Cohesion: 0.29
Nodes (15): Compare(), RenderComparison(), corpus(), mkRun(), run(), TestCompareClearWin(), TestCompareDeterministic(), TestCompareIdenticalIsInconclusive() (+7 more)

### Community 102 - "fetchOpenAICompatibleModels"
Cohesion: 0.10
Nodes (31): fakeHTTPServer(), TestAdaptiveMapIncludesXHigh(), capabilityFlag(), capabilitySupported(), defaultProtocolFor(), deref(), effortMap(), fetchAnthropicModels() (+23 more)

### Community 103 - "2. openai — decision: `ship oauth` (Sign in with ChatGPT — open-source token sharing)"
Cohesion: 0.15
Nodes (12): 1.1 Terms, 1.2 Client registration, 1.3 Decision, 1. anthropic — decision: `api_key only` (subscription OAuth not permitted), 2.1 Terms, 2.2 Client registration (per the docs), 2.3 Endpoints (verified live 2026-10-06 against `https://auth.openai.com/.well-known/openid-configuration`), 2.4 Inference contract for subscription traffic (open-source flow docs) (+4 more)

### Community 104 - "Conn"
Cohesion: 0.32
Nodes (3): Conn, message, guardPanic()

### Community 105 - ".Close"
Cohesion: 0.10
Nodes (24): Per-model temperature, and thinking levels read from the server (Ollama), Provider-level `defaultContextWindow` (Ollama and any window-less payload), Seeded skills re-checked: rtk 1.3.0 and graphify 0.9.130, v0.9.2 (2026-12-15), 1. Overview, keys(), startProjectMCP(), TestProjectMCPServersJoinTheUserLayer() (+16 more)

### Community 106 - "rpc.go"
Cohesion: 0.15
Nodes (13): Debugging / logs, Development, Docs, Editors (ACP), Inspecting the config, Install, Mo Coding Agent (moca), Non-goals (v1, probably forever) (+5 more)

### Community 107 - "state.go"
Cohesion: 0.14
Nodes (22): CommandState, ConstraintRef, ErrorState, ReadWindow, State, fromSessionSummaryState(), BuildState(), FormatState() (+14 more)

### Community 108 - "sync.Mutex"
Cohesion: 0.06
Nodes (17): logSink, wc, Rank(), TestRank(), words(), canonical(), Hit, logSink (+9 more)

### Community 109 - "report/main.go"
Cohesion: 0.32
Nodes (3): SumClamped(), TestSumClamped(), main()

### Community 110 - "LoadProject"
Cohesion: 0.11
Nodes (17): description, label, options, placeholder, render, value, body, attributes (+9 more)

### Community 111 - "Token Saver Preferences"
Cohesion: 0.11
Nodes (16): decodePS(), encodeCommand(), psArgs(), readLineLimited(), readPayload(), TestPSSidecarRequestTimeoutUnblocksReader(), TestWindowsParseErrors(), TestWindowsParseNoInterpreter() (+8 more)

### Community 112 - "agent.go"
Cohesion: 0.10
Nodes (19): Configure, Debugging / logs, Development, Docs, Editors (ACP), Extend, Inspecting the config, Install (+11 more)

### Community 113 - "TestCompletionsReplaysReasoningContent"
Cohesion: 0.18
Nodes (11): An editor never gets a dead transport, The reasoning echo actually goes out, The release job that publishes it, v0.7.6 (2026-10-22), Windows on ARM joins the published packages, TestHandlerPanicAnswersAndKeepsServing(), An editor never gets a dead transport, The reasoning echo actually goes out (+3 more)

### Community 114 - "v0.1.0-alpha (2026-10-07)"
Cohesion: 0.22
Nodes (9): CLI, Context & sessions, External tools & the skills ecosystem, MCP, OAuth (subscription login), Providers & protocols, Tools & permissions, TUI (+1 more)

### Community 115 - "Client"
Cohesion: 0.18
Nodes (8): archive_name(), archive_url(), fetch_checksums(), hardcoded_ink(), icon_length(), icon_problems(), icon_size(), main()

### Community 116 - "permissions/shell.go"
Cohesion: 0.12
Nodes (29): Added — a relative glob is a read inside the workdir, Added — Windows shell commands are judged by PowerShell's own parser, Fixed — an OpenAI ChatGPT subscription listed no GPT models, One-command channel release, v0.8.5 (2026-11-21), TestWindowsParseCache(), TestWindowsParsePayloads(), rtkRunTarget() (+21 more)

### Community 117 - "Resume"
Cohesion: 0.12
Nodes (33): Effort is config; the legacy `yolo` flag is gone, 9. `-p` run semantics, TestResumeNeverPrunes(), TestResumeOfAFeatureOffSessionStaysOff(), TestStopLengthOverflowBooksUsageAndSurvivesResume(), TestConfigEffort(), TestConfigEffortClampsAndFlagWins(), TestHardEffortDefaultsToHigh() (+25 more)

### Community 119 - "inline NetworkX traversal fallback"
Cohesion: 0.09
Nodes (24): codemode — experimental, opt-in, Fixed — a skill write is refused once per phase, not once per defect, v0.9.0 (2026-12-02), Windows: four defects the cross-build could not see, ntFileBasicInfo, ntObjectAttributes, ntUnicodeString, Lock() (+16 more)

### Community 120 - "3. CLI surface (as implemented)"
Cohesion: 0.08
Nodes (40): StartError, A warning has to refuse the command before it names it, Measured, `moca config check` and `moca config sample`, The eval baseline says what it is, v0.7.4 (2026-10-21), TestExitForOAuthSentinels(), exitFor() (+32 more)

### Community 121 - "overflowDir"
Cohesion: 0.39
Nodes (8): TestPruneOverflow(), TestSpillDirsAreRandom(), TestValidateSpillDir(), newestModTime(), newSpillDir(), overflowDir(), pruneOverflow(), validateSpillDir()

### Community 122 - "read_image_test.go"
Cohesion: 0.09
Nodes (32): decodedImageOverCap(), encodeImageBytes(), exifOrientation(), flattenForJPEG(), imageBytesDims(), imageBytesPerPixel(), imageExt(), imageShortMime() (+24 more)

### Community 123 - "update_skills_test.go"
Cohesion: 0.20
Nodes (6): budget(), edge_id(), kind_node(), main(), node_id(), timeout()

### Community 124 - "ClearReport"
Cohesion: 0.50
Nodes (4): ClearReport, DiscoveryReport, ProviderModels, modelsClearedMsg

### Community 125 - "compare.go"
Cohesion: 0.21
Nodes (11): Comparison, Ratio, ratios, ScenarioDelta, totals, cvOf(), pinning(), pooledCV() (+3 more)

### Community 126 - "shell_confinement_test.go"
Cohesion: 0.36
Nodes (13): confinementShell(), mustAllow(), mustRefuse(), TestDashDashOperands(), TestEnvChdirTimeOutputAndNonLiteralTargets(), TestMakeGenericRunnerEdgeCases(), TestMakeReservedOverrideWhitespace(), TestSkillGuardHardening() (+5 more)

### Community 127 - "fixture/release.go"
Cohesion: 0.31
Nodes (6): Patch, comparePatch(), LatestPatchFor(), TestLatestPatchForFrozenSeries(), TestLatestPatchForUnknownSeries(), TestPatchOrderIsNumeric()

### Community 128 - "release v0.1.0.alpha"
Cohesion: 0.13
Nodes (7): jsonItem, main(), Render(), TestRenderTotal(), main(), RenderJSON(), TestRenderJSON()

### Community 129 - "subdirHintTracker"
Cohesion: 0.39
Nodes (4): subdirHintTracker, digestHex(), readHintFile(), skipPath()

### Community 130 - "Collect"
Cohesion: 0.24
Nodes (14): readWindow, Collect(), covered(), parseReadWindow(), asstUsage(), readContent(), TestCollect(), TestCollectCacheAttribution() (+6 more)

### Community 131 - "Model"
Cohesion: 0.06
Nodes (44): Options, savedModel, A compaction no longer strips thinking a route needs back, CostConfig, 5. Model catalog, effort, thinking, effortLevels(), effortOption(), TestEffortOption() (+36 more)

### Community 132 - "fixture/order.go"
Cohesion: 0.33
Nodes (12): add_channel(), assert_clean_repo(), die(), ensure_fork(), need(), newer(), pr_view(), print_plan() (+4 more)

### Community 133 - "conform"
Cohesion: 0.22
Nodes (7): Sum(), TestTotals(), ParseList(), Average(), Max(), TestMaxAndAverage(), main()

### Community 134 - "settle"
Cohesion: 0.30
Nodes (13): settle(), TestModeChangedNotices(), sessionsDir(), openSessionPicker(), pickRow(), seedSession(), sessionIDOf(), TestSessionsCurrentCannotBeDeleted() (+5 more)

### Community 135 - "testClient"
Cohesion: 0.26
Nodes (7): asyncResp, RPCError, testClient, wireMsg, TestACPCompactCancel(), TestCancelRequestOnSessionNewAndAuthenticate(), TestCancelRequestWithNilHTTP()

### Community 136 - "provider/appendonly_test.go"
Cohesion: 0.22
Nodes (15): Harness (A1-A3), TestRequestsAreAppendOnly(), checkPrefix(), normalizeBody(), requestFor(), thinkingHistory(), Harness (A1-A3), blocksOf() (+7 more)

### Community 137 - "fixture/cmd/inventory/main.go"
Cohesion: 0.15
Nodes (12): description, label, value, body, attributes, id, type, validations (+4 more)

### Community 138 - "moca -p one-shot run"
Cohesion: 0.19
Nodes (13): steps, MOCA_WINPARSE, env, if, name, run, shell, uses (+5 more)

### Community 139 - "net/http.Request"
Cohesion: 0.12
Nodes (9): initTransport, modelFromShow(), ollamaDefaultEffort(), ollamaThinkingLevels(), countingTransport, fakeOllama, ollamaShow, ollamaThink (+1 more)

### Community 140 - "ToolSpec"
Cohesion: 0.07
Nodes (14): TestProxySpecFrozen(), MCPSpec(), ToolSpec, echoTool, editTool, failTool, lsTool, mcpStub (+6 more)

### Community 141 - "MCPServer"
Cohesion: 0.08
Nodes (41): MCPServer, 10.5 MCP proxy (phase 5), TestProxyToolRejectsAMisspelledField(), TestImportRewritesEmbeddedSecretsInValues(), TestRewriteSecretsValueRuleAlone(), DiscoverSources(), envName(), envRefs() (+33 more)

### Community 142 - "ReadFile"
Cohesion: 0.24
Nodes (4): validate_skill(), compare(), expected_tree(), main()

### Community 143 - "v0.8.0 (2026-11-13)"
Cohesion: 0.22
Nodes (9): Benchmarks: the truncated-turn work, measured, Built-in skills: the self-description matches the product, CI: an agent-authored commit fails a PR, Current compatible dependencies, Eval checkers: `skip`/`ignore` are refusals (unless negated), `/goal` — a bounded session objective, One approval question per composite shell command, System prompt: web-sourced content stays data (+1 more)

### Community 144 - "WithRetry"
Cohesion: 0.16
Nodes (21): causeClass(), captureLog(), logPolicy(), TestCauseClass(), TestProviderLogsFinalFailureAtInfo(), TestProviderLogsRetryAndResponse(), DefaultRetryPolicy(), fail() (+13 more)

### Community 145 - "10. Tools (eight, frozen)"
Cohesion: 0.03
Nodes (83): ContextPressure, 8-tool hardening and prompt trim (Part 2), ACP context parity, Context gate (P4), Context management, Context optimization, Context preflight (P0a), Context prune and stable spill (P1) (+75 more)

### Community 146 - "structural interfaces pattern"
Cohesion: 0.31
Nodes (6): archive_name(), archive_url(), fetch_checksums(), main(), render(), ystr()

### Community 147 - "Open"
Cohesion: 0.14
Nodes (18): Level, Discard(), Open(), ParseLevel(), prune(), keepDefault(), TestCappedWriterRecordAndFileCaps(), TestCappedWriterWriteErrorTurnsOff() (+10 more)

### Community 148 - "Anthropic: third-party subscription OAuth not permitted"
Cohesion: 0.33
Nodes (6): agent(), check(), git(), identities(), main(), selftest()

### Community 149 - "auth.json credential store"
Cohesion: 0.29
Nodes (6): CToF(), FToC(), TestRoundTrip(), main(), fail(), main()

### Community 151 - "v0.8.0 (2026-11-13)"
Cohesion: 0.22
Nodes (9): Benchmarks: the truncated-turn work, measured, Built-in skills: the self-description matches the product, CI: an agent-authored commit fails a PR, Current compatible dependencies, Eval checkers: `skip`/`ignore` are refusals (unless negated), `/goal` — a bounded session objective, One approval question per composite shell command, System prompt: web-sourced content stays data (+1 more)

### Community 152 - "What is transmitted, and to whom"
Cohesion: 0.29
Nodes (7): ACP sessions, GitHub — only when you ask for an update, MCP servers, The AI provider of the session, Web access — `fetch` and `search`, What is not shared, What is transmitted, and to whom

### Community 153 - "v0.4.0-beta (2026-10-12)"
Cohesion: 0.22
Nodes (9): Diagnostics, Docs, Installer, Permissions, Sessions, Skills — self-management, Templates & the small stuff, TUI (+1 more)

### Community 154 - "openai decision: ship oauth (Sign in with ChatGPT)"
Cohesion: 0.31
Nodes (5): archive_name(), archive_url(), fetch_checksums(), main(), render()

### Community 155 - "fixture/order.go"
Cohesion: 0.28
Nodes (6): Order, User, NewOrder(), TestOrderEmail(), TestUserEmail(), NewUser()

### Community 156 - "Rule"
Cohesion: 0.22
Nodes (6): baseName(), globWord(), matchWords(), textForms(), matcher, Rule

### Community 157 - "Benchmarks"
Cohesion: 0.33
Nodes (6): Benchmarks, Four agents, 2026-10-16 (48 trials, n=1, $1.13 cash), moca since then (moca only, same 12 tasks, n=1), Reproducing, The truncated-turn work, measured end to end, What this does not measure

### Community 158 - "Client"
Cohesion: 0.36
Nodes (4): sameHost(), TestLatest(), TestSameHost(), Client

### Community 159 - "acpgate_test.go"
Cohesion: 0.11
Nodes (15): proc, cappedWriter, containProcess(), containProcess(), KillProcessGroup(), SetProcessGroup(), KillProcessGroup(), SetProcessGroup() (+7 more)

### Community 160 - "External tools — rtk, graphify, and the skills ecosystem"
Cohesion: 0.33
Nodes (5): External tools — rtk, graphify, and the skills ecosystem, graphify, rtk, Seeded skills, Skills and prompts from other tools

### Community 161 - "v0.8.2 (2026-11-14)"
Cohesion: 0.25
Nodes (8): Instruments, after auditing the instrument, `moca skills`, `moca skills fork`, and provenance where you look, `/name` works outside the TUI, The model list belongs to the provider, The six built-ins become first-class: provenance, a fork, and `/name` everywhere, The write guard names the body rule, v0.8.2 (2026-11-14), Where the `refactor` cost went

### Community 162 - "redact.go"
Cohesion: 0.19
Nodes (10): judgeLogCapture, TestScrubTextUnparseableURLsLeakNothing(), cutString(), isSecretKey(), isTypedNil(), replaceAttr(), safeURL(), scrubRawURL() (+2 more)

### Community 163 - "live probe outcomes (discovery, invalid_client, Cloudflare 403)"
Cohesion: 0.22
Nodes (8): graphify reference: extra exports and benchmark, Step 6b - Wiki (only if --wiki flag), Step 7 - Neo4j export (only if --neo4j or --neo4j-push flag), Step 7a - FalkorDB export (only if --falkordb or --falkordb-push flag), Step 7b - SVG export (only if --svg flag), Step 7c - GraphML export (only if --graphml flag), Step 7d - MCP server (only if --mcp flag), Step 8 - Token reduction benchmark (only if total_words > 5000)

### Community 164 - "TestCompletionsReplaysReasoningContent"
Cohesion: 0.46
Nodes (8): DeepSeek's thinking mode round trip, assistantMsg(), completionsMsgs(), glmModel(), TestCompletionsDoesNotSendReasoningWhereUnwanted(), TestCompletionsDropsForeignReasoning(), TestCompletionsReplaysReasoningContent(), DeepSeek's thinking mode round trip

### Community 165 - "startTestWith"
Cohesion: 0.04
Nodes (121): Removal of experimental codemode, Review pass, Review passes, Seeded skills re-checked: rtk 1.4.0 and graphify 0.9.132, v0.9.6 (2026-12-22), startTestWith(), userText(), appendCallResult() (+113 more)

### Community 166 - "Contributing"
Cohesion: 0.40
Nodes (4): Before you open a PR, Contributing, Rules, Setup

### Community 167 - "schema_test.go"
Cohesion: 0.22
Nodes (15): node, 11.4 The skill write guard (v0.7.0), 11. Permissions, check(), jsonType(), loadDefs(), resolve(), TestConformRejectsBadShapes() (+7 more)

### Community 168 - "Security policy"
Cohesion: 0.40
Nodes (5): In scope, Out of scope, Reporting, Security policy, Supported versions

### Community 169 - "internal/applog"
Cohesion: 0.25
Nodes (7): Delivery loop, Final checklist, Finding disposition, Gate-failure triage, Pi Subagents: Review And Validation, Public/private boundary, Review shape

### Community 170 - "moca — privacy statement"
Cohesion: 0.54
Nodes (5): main(), mode(), replicas(), service_file(), version()

### Community 171 - "SPECS.md — moca spec document"
Cohesion: 0.38
Nodes (5): Order, User, NewOrder(), NewUser(), normalizeEmail()

### Community 172 - "node ID = {stem}_{entity}, full repo-relative stem"
Cohesion: 0.36
Nodes (6): fail(), extract_test.sh script, fail(), pass(), PYTHONDONTWRITEBYTECODE, selftest.sh script

### Community 173 - "v0.8.2 (2026-11-14)"
Cohesion: 0.25
Nodes (8): Instruments, after auditing the instrument, `moca skills`, `moca skills fork`, and provenance where you look, `/name` works outside the TUI, The model list belongs to the provider, The six built-ins become first-class: provenance, a fork, and `/name` everywhere, The write guard names the body rule, v0.8.2 (2026-11-14), Where the `refactor` cost went

### Community 174 - "graphify.analyze.graph_diff after Step 4"
Cohesion: 0.48
Nodes (3): expected(), load(), main()

### Community 175 - "v0.4.1-beta (2026-10-14)"
Cohesion: 0.33
Nodes (6): Build, CLI, Docs, Skills, TUI, v0.4.1-beta (2026-10-14)

### Community 176 - "parseDotEnvValue"
Cohesion: 0.50
Nodes (5): onlyTrailingComment(), parseDotEnvValue(), stripTrailingComment(), unquoteDotEnvDouble(), unquoteDotEnvSingle()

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

### Community 187 - "Configure"
Cohesion: 0.67
Nodes (3): Configure, Ollama (local or LAN), Providers

### Community 188 - "Extend"
Cohesion: 0.67
Nodes (3): Extend, Review, audit and debt — the three leanness skills, Self-managed skills

### Community 189 - "testClient"
Cohesion: 0.33
Nodes (5): Demo recording, Recipe A — the Docker image (no host changes, recommended), Recipe B — native, Rules for the recording, The committed recording

### Community 190 - "driver/main.go"
Cohesion: 0.22
Nodes (8): Decision, policy, record, scopeList, canonical(), main(), newPolicy(), offered()

### Community 191 - "cmd/moca/main.go (run() testable core)"
Cohesion: 0.33
Nodes (5): blank_issues_enabled, contact_links, about, name, url

### Community 192 - "Answer"
Cohesion: 0.11
Nodes (23): AGENTS.md — moca, Commands, Conventions & gotchas, Docs, graphify, Ground truth (read before changing behavior), Layout & dependency rules, A review pass over v0.7.6..v0.7.10 (+15 more)

### Community 193 - "v0.8.1 (2026-11-14)"
Cohesion: 0.29
Nodes (7): Measured noise, recorded rather than assumed, Seeded skills re-checked: rtk 1.2.0, graphify 0.9.108, The corpus measures what the agent wrote, The leanness contract (one prompt line), The leanness contract, three commands, and a corpus that measures size, The ordered ladder was rejected (recorded, not shipped), v0.8.1 (2026-11-14)

### Community 194 - "moca acp serves ACP v1"
Cohesion: 0.33
Nodes (5): For /graphify explain, For /graphify path, graphify reference: query, path, explain, Step 0 — Constrained query expansion (REQUIRED before traversal), Step 1 — Traversal

### Community 195 - "extraction-spec.md"
Cohesion: 0.33
Nodes (5): For /graphify explain, For /graphify path, graphify reference: query, path, explain, Step 0 — Constrained query expansion (REQUIRED before traversal), Step 1 — Traversal

### Community 196 - "v0.7.3 (2026-10-21)"
Cohesion: 0.33
Nodes (6): A description that hides the command is refused (#52), A rule may only cite a command the run actually ran (#52), Also in this release, Measured, not asserted, The truth of a recorded rule, v0.7.3 (2026-10-21)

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

### Community 398 - "Index"
Cohesion: 0.36
Nodes (6): TestIndexSaveMergesConcurrentWriters(), TestIndexPersistAndHash(), TestIndexSaveConcurrentWritersPreserveAll(), TestLoadIndexCorruptResets(), Index, IndexEntry

### Community 399 - "shouldWarmCache"
Cohesion: 0.18
Nodes (10): Architectural Constraints (from `AGENTS.md` and `docs/specs/SPECS.md`), Empirical Diagnosis (What Real Transcripts Showed), Phased Delivery & Verification Plan, Plan — Real-World Token Efficiency, Reliability, and Performance Improvements (2026-12-25), Success Criteria (Real-World + Bench), Workstream 1 — Cache-Amortized Warm Elision & Unified Sweeps (P0 — Immediate Cost & Fresh-Token Win), Workstream 2 — Bounded Reasoning Replay in Long Tool Loops (P0 — Biggest Raw-Token Win), Workstream 4 — Leaner Tool Outputs & Ergonomic Execution (P1) (+2 more)

### Community 400 - "login flips auth mode to oauth"
Cohesion: 0.40
Nodes (4): File format, Rules, Steps, Where commands live

### Community 401 - "fixture/parser.go"
Cohesion: 0.47
Nodes (4): Row, Header(), FormatReport(), ParseRows()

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

### Community 535 - "v0.6.0 (2026-10-16)"
Cohesion: 0.40
Nodes (5): Agent, Permissions, Providers, TUI, v0.6.0 (2026-10-16)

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

### Community 546 - "go_pkg_math"
Cohesion: 0.24
Nodes (7): Summary(), TestSummary(), TestSummaryLeavesInputAlone(), average(), medianOf(), stdDev(), Summary()

### Community 556 - "v0.7.3 (2026-10-21)"
Cohesion: 0.33
Nodes (6): A description that hides the command is refused (#52), A rule may only cite a command the run actually ran (#52), Also in this release, Measured, not asserted, The truth of a recorded rule, v0.7.3 (2026-10-21)

### Community 557 - "v0.6.0 (2026-10-16)"
Cohesion: 0.40
Nodes (5): Agent, Permissions, Providers, TUI, v0.6.0 (2026-10-16)

### Community 558 - "v0.3.0-beta (2026-10-09)"
Cohesion: 0.40
Nodes (5): Harness (measured), Plan mode, TUI, v0.3.0-beta (2026-10-09), Web

### Community 573 - "ModelsCache"
Cohesion: 0.15
Nodes (14): escapeFileName(), NewModelsCache(), readModelsCacheFile(), cacheFiles(), newTestCache(), TestModelsCacheFileNamesAreSafe(), TestModelsCacheFileOfAnotherProviderIsAMiss(), TestModelsCacheFileShape() (+6 more)

### Community 644 - "reference/release.go"
Cohesion: 0.60
Nodes (4): Patch, comparePatch(), LatestPatchFor(), PatchNumber()

### Community 645 - "v0.1.0-alpha (2026-10-07)"
Cohesion: 0.22
Nodes (9): CLI, Context & sessions, External tools & the skills ecosystem, MCP, OAuth (subscription login), Providers & protocols, Tools & permissions, TUI (+1 more)

### Community 646 - "ResolveEnv"
Cohesion: 0.33
Nodes (7): ResolveEnv(), TestKeepNameWindows(), FilterEnv(), keepName(), serverEnv(), TestFilterEnv(), TestServerEnvExplicitEntryReplacesInherited()

### Community 647 - "The ACP model check runs on a real HTTP client"
Cohesion: 0.67
Nodes (4): The ACP model check runs on a real HTTP client, TestDefaultHTTPClientBoundsHeaderWait(), TestNewRegistryNilClientUsesDefault(), The ACP model check runs on a real HTTP client

### Community 648 - "12.1 Self-managed project skills (v0.7.0)"
Cohesion: 0.12
Nodes (27): Review-pass fixes, 12.1 Self-managed project skills (v0.7.0), TestReplaySkipsNudgeMessages(), TestNudgeTextsMapsOnlyNudges(), TestValidateStoredListsAPreReleaseDescription(), TestCommandClaim(), TestValidateChecksOnlyAddedLinesForCitedCommands(), TestValidateRefusesACitedCommandTheSessionNeverRan() (+19 more)

### Community 649 - "tmpBinaryRefusalHint"
Cohesion: 0.53
Nodes (6): TestTmpBinaryHintResolvesSymlinksAndWindowsPaths(), tmpBinaryRefusalHint(), tmpBinDirs(), tmpPathAbsolute(), tmpPathSlash(), tmpPathWithin()

### Community 650 - "TestRecordNudgeTextIsInjectionAware"
Cohesion: 0.50
Nodes (4): recordNudgeText(), TestRecordNudgeTextIsInjectionAware(), Injection surface with the nudge on, v0.7.1 — the end-of-run recording nudge (2026-10-19)

## Knowledge Gaps
- **22 isolated node(s):** `PYTHONDONTWRITEBYTECODE`, `example.com/strictconstraints`, `evalcalc`, `evalcold`, `example.com/codes` (+17 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 2511 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **107 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `model` connect `startClient` to `time.Time`, `testing.T`, `with`, `keyCatalog`, `Sanitize`, `RenderStatus`, `Config`, `Start`, `11.3 The classifier (`Env.Judge`)`, `3.5 TUI (`moca`, no `-p`)`, `oauth_test.go`, `drained`, `.emit`, `Agent`, `9.5 ACP server (`moca acp`)`, `RememberSession`, `14. Agent loop`, `release v0.4.0.beta`, `branding_test.go`, `.replay`, `Input`, `v0.4.0-beta (2026-10-12)`, `keyFrom`, `rpc.go`, `agent.go`, `TestCompletionsReplaysReasoningContent`, `settle`, `v0.8.0 (2026-11-13)`, `10. Tools (eight, frozen)`, `v0.8.0 (2026-11-13)`, `v0.4.0-beta (2026-10-12)`?**
  _High betweenness centrality (0.036) - this node is a cross-community bridge._
- **Are the 472 inferred relationships involving `15. Verification status & known items` (e.g. with `Notice` and `.ContextProfile()`) actually correct?**
  _`15. Verification status & known items` has 472 INFERRED edges - model-reasoned connections that need verification._
- **What connects `PYTHONDONTWRITEBYTECODE`, `example.com/strictconstraints`, `evalcalc` to the rest of the system?**
  _22 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `time.Time` be split into smaller, more focused modules?**
  _Cohesion score 0.09977131867510283 - nodes in this community are weakly interconnected._
- **Why does `Hard Invariants & Pitfalls (Read Before Editing)` connect `ToolCall` to `session`, `9.5 ACP server (`moca acp`)`, `config/config_test.go`, `contextgate_test.go`, `3. CLI surface (as implemented)`, `Anthropic: third-party subscription OAuth not permitted`?**
  _High betweenness centrality (0.035) - this node is a cross-community bridge._
- **Are the 472 inferred relationships involving `15. Verification status & known items` (e.g. with `Notice` and `.ContextProfile()`) actually correct?**
  _`15. Verification status & known items` has 472 INFERRED edges - model-reasoned connections that need verification._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.02143260011280316 - nodes in this community are weakly interconnected._