# Graph Report - moca-dev  (2026-12-21)

## Corpus Check
- 1104 files · ~1,151,374 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 53 file(s) not represented in the graph (top: .jsonc 20, (none) 14, .jsonl 13)

## Summary
- 11274 nodes · 42119 edges · 1036 communities (610 shown, 426 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 7170 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `49fbda68`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- .Update
- auto_powershell_test.go
- model
- startClient
- go_pkg_strings
- testing.T
- prepare
- newScript
- engine.go
- model
- internal/provider/auth.go credential store — ~/.config/moca/auth.json (file 0600, dir 0700; the write forces 0600 even over a stale tmp file and the rename deliberately replaces a symlink rather than following it): providers.<name> holds the OAuth token (access/refresh, expiry, account/client id, id token, email, scopes) and apiKeys.<name> holds API keys from /login or moca login (validated: empty values and control bytes refused, so a credential can never smuggle a newline into a header); atomic writes (temp + rename)
- runOneShot
- Phase-3 gate (2026-10-05): a mock-driven TUI session in a real tmux terminal against a scripted openai-completions server — status bar from the first frame, branch switch, streamed commits, items, slash commands (/help /cost /model /effort /hard /copy /show /compact), missing-key switch refused, newline hint, 120-line paste chip expand send, steering verified in the CAPTURED REQUEST PAYLOAD, approvals (a ran; A appended to shell.allow byte-preserving + .bak; rm prompted without [A]), /yolo on/off incl. a 60-column bar keeping YOLO, ! local, /undo, esc interrupting a tool, /clear; it found and fixed two real bugs (event-pipe deadlock on /yolo; styled prints mangled by Sanitize)
- stdioTransport
- NewManager
- Env
- .Guard
- permissions/shell.go
- Config
- encoding/json.RawMessage
- Append-only JSONL transcript at ~/.local/share/moca/sessions/<date>-<slug>-<id8>.jsonl (file 0600, dir 0700); every entry has id, parentId (chain), type, ts; types: session (header: workdir, provider, model, EFFECTIVE effort, startedAt, mocaVersion, the FULL system prompt, yolo), message, tool_use, tool_result, compaction (summary + firstKeptEntryId + tokensBefore + usage + cumulative readFiles/modifiedFiles — its usage/cost count toward session totals and are restored on resume), snapshot, error, permission_mode, model_change (written by /model, /effort, /hard), elision (rev 21: {ids, tokens} — tool_result entry ids superseded later)
- Registry
- CallError
- RenderStatus
- Model
- codemodeDispatcher
- moca (minimal TUI coding agent)
- tools/shell_test.go
- applog_test.go
- Manager
- registry_test.go
- Agent
- psSidecar
- httpTransport
- auth.json credential store
- What You Must Do When Invoked
- ChangesetJournalPath
- opencode-go provider
- stageRun
- TestACPRehearsal
- .dropdown
- .handleKey
- tuiCmd
- skilldir_test.go
- PermMode
- Message
- local.go
- Release - build packages, publish GitHub Release
- webFetch
- sync.Mutex
- newTestModel
- BASELINE.md
- startManaged
- Event
- session
- §14 Agent loop
- engine.go
- Store
- Task 5: the switch — `skills.selfManaged` in both config layers
- Slash commands list: model, effort, hard, yolo, plan, do, clear, resume, sessions, compact, cost, undo, copy, show, login, logout, help, exit with q and quit aliases; plus prompt templates where config moca prompts name md becomes slash name; typing slash opens a dropdown of every command and loaded template with up down pick tab complete enter run; the command echoes into the transcript like messages before its output; the first run drops a starter create-command template; bang command runs a command and feeds its output to the model and double bang runs it locally without telling the model; typing during a run steers it after the current tool results; slash plan with a request or plan flag turns a run into plan mode where the agent reads with shell, web and MCP stays available for investigation under their normal permission rules, writes an implementation plan under docs plans, and every write outside it is refused
- keyCatalog
- displayRun
- mustCfg
- Message
- Login
- prepare
- runTUI
- skills.LoadPrompts reads <dir>/<name>.md (optional frontmatter description/argument-hint; first dir wins a collision; sorted); ExpandPrompt substitutes $ARGUMENTS/$@ (all args), $1..$9 (whitespace-split) and $$ (literal $); Claude Code command files (allowed-tools/model keys ignored) and pi templates load unchanged (testdata/prompts/, TestEcosystemPromptsLoad); skills.SeedUserPrompts(config.PromptsDir()) materializes the embedded starter template on the first TUI run (best-effort, stderr warning on failure) — never overwriting an existing file (O_EXCL); the global prompts dir is a jail read root and ask-write root
- loginState
- FirstDivergence
- 12. Skills & project instructions
- Catalog and tooling in v0.1.1: ten more opencode-go models all live-verified including deepseek and kimi-k2.7-code and mimo and qwen variants; the Go version pinned once in go.mod; make targets mirrored as mise run tasks; make vet now includes the gofmt check; documentation trimmed to the two living specs
- cut_test.go
- importer.go
- writeCfg
- rules.go
- crashOnUse
- LineReader
- v0.7.2 (2026-10-21)
- pagerModel
- NewDefaultStore
- NewRegistry
- format/summary.go
- WithRetry
- design
- WithRetry
- shipgate/fixture/main.go
- tuigate_test.go
- Writer
- goalgate_test.go
- newSubdirHintTracker
- defaultKeyMaps
- PermMode
- autoskill.go
- Sanitize
- teaapi_test.go
- Compare
- README.md - moca
- test/evals — the rev 21 eval corpus: seven scenarios, each a fixture repo (committed base), prompt.txt, check.sh judged against the base commit (SESSION names the transcript) and optional flags; not in CI, same .env key; harness changes show their delta against BASELINE.md
- keys dispatch
- Model
- Changelog
- skillgate_test.go
- Items
- moca update replaces the installed binary with the latest GitHub release package: checks the newest published release skipping drafts, picks the package for the platform, verifies against checksums, and swaps the binary in place atomically with a symlinked launcher having its target replaced; sessions config and credentials never touched; check mode only reports; a dev or dirty build or one newer reports not newer; a platform without a package like darwin points at make release; runs before config is loaded so a broken config cannot block an update
- format.go
- NewManager
- NewRegistry
- proc
- session transcript JSONL
- .replay
- styleBlock
- moca — privacy statement
- v4-bulk/gen.py
- CI Workflow (gofmt · vet · build · test)
- Fork
- permissions/shell.go
- go_pkg_flag
- Serialize
- Claude Code frontend-design skill
- Journal
- Goal
- release v0.1.1
- local_test.go
- Commands: mise install provisions Go 1.27.1 pinned in go.mod with PATH export because go is not on the global PATH on every host; make build produces bin/moca version-stamped from git describe; make test runs go test with race and count; make vet runs go vet plus gofmt with both clean; make fmt; make release builds five cross-compiled binaries in dist; bin moca update with check compares with the latest GitHub release; mise run tasks mirror the make targets
- keys dispatch
- DefaultTheme
- runReg
- release v0.1.0.alpha
- shipgate/run.sh
- update/update.go
- rtk - token-compressed CLI proxy
- .AddTool
- Client
- DESIGN.md - v1 contract/vision
- ledger CLI specification
- render-acp-registry.py
- flock/lock_windows.go
- net/http.Request
- net/http.Client
- acpc.go
- env:VAR indirection
- SetString
- feature/check.sh
- fixture/cmd/inventory/main.go
- branding_test.go
- refactor/check.sh
- vague/check.sh
- web/check.sh
- validate.py
- Single package or test via go test with the package path run flag race count
- Strict internal import direction
- Builtins
- Richer activity row with tool operand, streamed-token estimate and queued steering count; pager search; an approval pending marker; shift-tab cycles effort; a desktop notification or bell for a finished long run or a waiting approval while the terminal is unfocused via tui.notify defaulting to osc9
- At path completes workdir files gitignore-aware; the path is sent and the model reads the file itself
- ToolSpec
- testing.T
- auth.json credential store
- Agent
- Calmer layout: a blank row between tool items and the response, messages hanging their text, one-row item lines, bang command echoes, a per-machine shift-enter hint; scrollback colors follow the terminal profile with NO_COLOR honored and 256-color terminals getting approximated band colors instead of raw truecolor
- Markdown-lite responses: bold, code, headings, bullets, quotes and fenced code blocks in a darker band never word-wrapped instead of raw markdown; slash copy still copies the raw text
- probeJournal
- net/http/httptest.Server
- Messages
- newFakeAS
- json
- compaction budgets
- Eval scenario `bugfix`: two bugs behind failing tests, tests must stay untouched
- Config
- Eval scenario `largefile`: a bug at line ~1410 of a 1423-line generated file, the table untouched
- Skill
- Eval scenario `refactor`: shared email validation in validate.go, the duplicate gone
- Eval scenario `vague`: "add input validation" — judged by CLI behaviour incl. below-absolute-zero
- Eval scenario `web`: the current Go release, checked live against go.dev with the web tool used
- --approve/--no-approve — explicit project trust for this run (default: no; --yolo implies yes unless --no-approve)
- --config <path> — dev/test config file override (hidden from help text)
- hints.json in the data dir records the one-time newline hint per machine, printed when the terminal reports no key disambiguation (the placeholder then names ctrl+j); the view requests ReportAllKeysAsEscapeCodes
- run.sh script
- secret.go
- Create
- --resume and --continue are mutually exclusive (exit 2); an unknown/invalid id exits 2 listing the 5 most recent ids; a resume does not block on an empty provider key — the first request fails with the env error
- startStdio
- release-channels.sh
- reactor.yml
- Prompt dirs are re-read when a run or ! command finishes (AppOptions.PromptDirs → model.reloadPrompts) so a command written mid-run is usable without a restart
- Start and Resume share prepare() (registry, builtin skills, jail) and build(); Resumed{ID8,Messages} is emitted once (TUI: `resumed <id8> (<n> messages) — earlier output is in the session file`)
- ACP JSON schema (protocol v1) vendored for conformance tests in internal/acp/testdata (data only)
- render-homebrew-formula.py
- build
- Update exits: 0 updated / already current / local build newer / --check; 1 fetch/verify/replace failure or unparseable local version; 2 usage
- Usage normalization (all protocols): Input excludes cache reads/writes; CacheRead/CacheWrite are carried separately; Usage.Add accumulates
- install.ps1
- example.com/codes
- example.com/fetcher
- example.com/shop
- example.com/slug
- example.com/totals
- github.com/adeotek/moca
- Install via go install github.com/adeotek/moca/cmd/moca at latest
- Optional TUI knob: tui notify osc9, bell or off — a desktop notification or bell when a run longer than 30 seconds ends or an approval is waiting, only while the terminal is unfocused
- agent.go
- fixture/order.go
- graphify reference: transcribe video and audio
- extraction-spec.md
- context.Context
- resumeDirectCrash
- run
- auto_powershell.go
- JournalUse
- contextgate_test.go
- permission_test.go
- skills-inject-paste/testdata/reference/calc.go
- .restoreHard
- .Undo
- v0.1.1 (2026-10-08): polish, a credential store in the config dir, slash autocomplete, and a bigger catalog — still one binary, still no framework
- .BeginRun
- .github/workflows/ci.yml (CI gate)
- graphify workflow in this repo: a knowledge graph at graphify-out with god nodes and community structure and cross-file relationships; for codebase questions first run graphify query when the graph json exists, graphify path for relationships, graphify explain for focused concepts; dirty graphify-out files are expected after hooks or incremental updates and are not a reason to skip; use the wiki index for broad navigation when it exists; read the graph report only for broad architecture review; run graphify update after modifying code as an AST-only pass with no API cost; the installed graphify skill or instructions come first whenever the user types the graphify slash command
- Ground truth rules: docs/specs/SPECS.md is the living normative description of what is implemented today covering the CLI contract, config keys, wire behavior, tools and agent loop; update it in the same PR as any behavior change per its section 16; when it and DESIGN.md disagree SPECS wins for the current code; DESIGN.md is the v1 contract and README.md is user-facing
- Summarize
- make release (5 cross-compiled binaries in dist/)
- make test (go test -race)
- redact.go
- Single package or test via go test with the package path run flag race count
- allowAll
- go_pkg_strings
- self-configure/SKILL.md
- Richer activity row with tool operand, streamed-token estimate and queued steering count; pager search; an approval pending marker; shift-tab cycles effort; a desktop notification or bell for a finished long run or a waiting approval while the terminal is unfocused via tui.notify defaulting to osc9
- apiKey is optional in the config: a key stored with slash login or the CLI wins over the env VAR reference which stays the fallback so an env var set by an external process still works and slash logout restores it; the stored key applies from the running session's next request
- Approvals show the whole command: up to 6 lines under the question with overflow counted and ctrl-o paging all of it; the prompt used to show only the first line so approving python3 hid the heredoc it would run
- At path completes workdir files gitignore-aware; the path is sent and the model reads the file itself
- Credentials live in config moca auth json mode 0600 beside the config file now rather than the data dir with a v0.1 store migrated automatically on first run; API keys and OAuth tokens share the file
- self-knowledge/SKILL.md
- CLI landed in v0.1.0-alpha: moca for the TUI, moca p for one-shot with stdout the final text and exit codes 0 1 2 3 130, model effort approve no-approve yolo no-yolo resume continue version and help flags, moca login and logout, moca mcp import and index; the Makefile does version-stamped builds with git describe into ldflags, make test with race detection, and make release producing five cross-compiled binaries
- Context and sessions landed in v0.1.0-alpha: a token-denominated context manager with reserve and keepRecent budgets, usage-anchored estimates, cut-point rules that never orphan a tool call, structured summaries with cumulative file tracking, overflow compact-and-retry, no-cache-write summary requests; JSONL session transcripts with a single-writer lock and 0600 mode carrying entry ids, thinking blocks, model changes and compaction entries; resume with id8 or last and the continue flag
- Context pressure in the status bar: the percent turns yellow at 70 percent and red with a slash compact hint where auto-compaction fires
- slash copy keeps the last answer when the final turn had no text; failed tool items get a red cross; thinking line count singular; the pager title clamped to one row showing the scroll position
- slash cost uses the bar's compact token format and breaks the input down into fresh, cache read and cache write with subscription for OAuth
- Ollama failure modes: a server that is down fails at once with how to start it (no retry ladder); a model never pulled says ollama pull name; a key via slash login ollama is optional for servers behind an authenticating proxy; nothing is probed unless you opt in
- Competes on cost per task and transparency: prompt caching, windowed reads, diff-shaped results and token-denominated compaction keep a session cheap; MCP support that never floods the prompt via one 200-token lazy proxy; loads Agent-Skills SKILL.md files written for other tools unchanged; searches the web and fetches pages without another tool with keyless default; prefers external token-savers rtk and graphify when installed
- Credentials live in config moca auth json mode 0600 beside the config file now rather than the data dir with a v0.1 store migrated automatically on first run; API keys and OAuth tokens share the file
- Config decode is strict: unknown keys are rejected; adding a config key means defaults plus validation plus a SPECS update
- Docs pointers: docs/specs/external-tools.md covers rtk and graphify allowlist rules and the cross-tool skills and prompts ecosystem; docs/specs/oauth-verification.md is the binding OAuth policy gate with anthropic API key only and openai subscription login; SPECS.md still cites docs/reviews review docs that were deleted so do not chase them
- Exactly eight frozen tools with the web tool joining in DESIGN rev 19; schemas are golden at internal/tools/testdata/schemas.golden.json; changing a schema is a v2 discussion and description-only edits from rev 21 are batched into one golden update because each costs every user a prompt-cache reset
- Layout: entrypoint cmd/moca/main.go with run as the testable core; sibling files handle the p flag, the TUI, login, mcp and update subcommands
- graphify workflow in this repo: a knowledge graph at graphify-out with god nodes and community structure and cross-file relationships; for codebase questions first run graphify query when the graph json exists, graphify path for relationships, graphify explain for focused concepts; dirty graphify-out files are expected after hooks or incremental updates and are not a reason to skip; use the wiki index for broad navigation when it exists; read the graph report only for broad architecture review; run graphify update after modifying code as an AST-only pass with no API cost; the installed graphify skill or instructions come first whenever the user types the graphify slash command
- Ground truth rules: docs/specs/SPECS.md is the living normative description of what is implemented today covering the CLI contract, config keys, wire behavior, tools and agent loop; update it in the same PR as any behavior change per its section 16; when it and DESIGN.md disagree SPECS wins for the current code; DESIGN.md is the v1 contract and README.md is user-facing
- Strict import direction: llm config and update import nothing internal, provider imports llm and config, mcp imports tools config and llm, agent imports everything, tui imports agent plus pure packages; never reverse; tools permissions session skills and compact are mutually independent and use structural interfaces not shared types
- Logging: packages call standard log/slog directly; internal applog with the file handler, redaction and caps is imported only by cmd/moca; log metadata only, never prompts, file contents, command text or secrets per SPECS section 13.5
- Secrets rules: config apiKey must be an env VAR reference with literals rejected; the env file and key files are gitignored and never committed
- Ship gate not in CI needing the repo env file with the OpenCode Go key and a build first: make build then bash test/shipgate/run.sh; the checker carries a build tag so plain go test skips it; several internal tools tests carry a not-windows build tag
- config.Standardize for JSONC preserves byte offsets so decode errors keep the original line col; the internal config testdata example jsonc file is the byte-exact DESIGN section 12 fixture
- The system prompt is built once per run and stored in the session, never rebuilt; its fixed text is the embedded internal agent system-prompt.md file with token slots rendered at start
- Thinking blocks and signatures are model-bound; cross-provider transforms happen in the agent before each request per SPECS section 14
- slash cost uses the bar's compact token format and breaks the input down into fresh, cache read and cache write with subscription for OAuth
- Development setup: mise install provisions Go 1.27.1 pinned once in go.mod; make build produces bin/moca version-stamped from git describe; make test runs the full test suite with race detection; make release produces five cross-compiled binaries in dist; make falls back to launching go through mise when go is not on the PATH and the same targets run as mise run tasks
- Ollama setup: no API key and no model list because moca asks the server via its tags and show endpoints which models it has then uses the ones supporting tool calling; slash model re-reads so a model pulled meanwhile shows up; address from providers.ollama.baseUrl else OLLAMA_HOST else localhost port 11434 accepting bare host, host port, or a full URL; for another machine start its server listening on the network; a key is only for a server behind an authenticating proxy
- esc kills a running bang command which now gets the activity row like runs and slash compact
- External tools and the skills ecosystem landed in v0.1.0-alpha: rtk and graphify in the default allowlist with built-in guidance skills and the shell analyser unwrapping rtk so it cannot launder a non-allowlisted command; Agent-Skills compatibility with SKILL.md files written for pi, Claude Code and OpenCode including graphify's proven by a vendored corpus with provenance and SHA-256 enforcement; prompt templates from Claude Code command files and pi templates drop in; graphify install platform moca contributed upstream in Graphify Labs graphify pull request 4174
- MCP landed in v0.1.0-alpha: the lazy MCP proxy with stdio and streamable HTTP transports, a persisted discovery index, search describe and call in one roughly 200-token tool with server tool lists never entering the prompt, servers starting on first call and stopping after idle; moca mcp import imports Claude Code OpenCode and Pi server configs with secrets rewritten to env references
- slash model picker marking providers without a key plus argument completion in the slash dropdown for model effort login logout show and resume
- Providers and protocols: three protocol adapters hand-rolled HTTP plus SSE with no SDKs (anthropic-messages, openai-completions, openai-responses); built-in providers anthropic with API key and subscription OAuth not permitted by Anthropic's terms, opencode-go OpenCode Zen with a mixed-protocol catalog including the Go-tier session header, openai with API key and ChatGPT subscription login; custom providers via baseUrl plus protocol covering vLLM, LM Studio, Ollama and any OpenAI-compatible gateway
- Resume picks up where you left off: resume and continue flags replay the last 3 turns into the scrollback; a new slash resume picker lists this directory's other sessions and an id from another directory is refused
- Retry/backoff with jitter honoring retry-after, SSE stall timeout, mid-stream failure rule; effort as a first-class request parameter with per-model clamping; cross-provider history transform with thinking replay bound to the producing model and tool-id normalization; upstream failures the gateway labels server_error are retried even when framed as HTTP 400 like the opencode-go thinking-config flake; the default HTTP client bounds the response-header wait at 120s so a silent provider cannot hang an unattended run
- slash sessions — manage this directory's stored sessions in one place: every session listed with the open one marked current, enter switches to it, ctrl-d deletes it after a y confirm; the open session and sessions held open by another moca process refuse and a file under a live writer is never unlinked; the list stays open and the newest 100 are listed with the title giving the real total
- TUI landed in v0.1.0-alpha: Bubble Tea with a bottom status bar from the first frame showing cwd, git branch, provider model, effort, context size and usage percent, session tokens, cost with the subscription marker, transient retry states and the YOLO state; multi-line input with bracketed paste and collapsed chips; shift enter newline via enhanced keyboard reporting with fallbacks; steering during runs; bang prefixes; approvals allow once, allow always, deny; pager; slash copy via OSC 52; slash commands for model, effort, hard, yolo, clear, compact, cost, undo, copy, show, help plus prompt templates
- TUI polish in v0.1.1: slash autocomplete dropdown listing built-in commands and loaded templates with one-line hints filtered as you type with up down pick tab complete enter run esc dismiss and built-ins winning collision; commands echo as messages in the same band as user messages before their output including refusals; welcome line product name renders orange; thinking blocks print their item line when the block ends with the streamed duration; two-line status bar from the first frame; full-width rules around the input and compact welcome lines; full-row backgrounds for submitted messages and assistant responses; muted tool and thinking lines; exit aliases; the inline-renderer shrink guard became burst-aware so shrinking frames cannot strand stale rows when keystrokes coalesce
- Credentials live in config moca auth json mode 0600 never committed: login in the TUI with a provider picker and masked API key pasting or browser sign-in, or moca login provider on the CLI with the api-key flag and silent pipe storage; a stored key is used ahead of any apiKey env reference and moca logout or the TUI logout clears it; moca login openai opens the browser for consent with SSH headless printing the URL and accepting a pasted code with a no-browser flag; tokens auto-refresh under a cross-process lock; set providers.openai.auth oauth after a TUI sign-in which the wizard offers; the subscription route serves the Responses API only and model slugs must be available to the ChatGPT account declared under providers.openai.models when not in the built-in catalog
- Debugging and logs: moca keeps a small diagnostic log per run under the state moca logs directory recording what moca did like retries, MCP servers starting and stopping, and how a run ended, but never prompts, code or keys; attach the newest file to a bug report; MOCA_LOG debug adds per-run detail; log level off turns it off; old logs removed after snapshot retention days at 30 by default
- Docs links: docs/specs/SPECS.md as the current implemented state, docs/specs/DESIGN.md as the v1 contract, docs/specs/external-tools.md covering rtk graphify skills and prompts
- Extend via external tools: rtk the token-compressed CLI output tool and graphify the codebase knowledge graph tool are allowlisted and ship built-in skills; see docs/specs/external-tools.md
- Extend via MCP: mcp servers in the config with stdio plus streamable HTTP; lazy by design with one fixed 200-token mcp proxy tool, server tool lists never entering the prompt, servers starting on first use and stopping when idle; moca mcp import imports Claude Code OpenCode and Pi server configs
- Extend via project instructions: AGENTS.md or CLAUDE.md loaded only in trusted projects via the approve flag
- Extend via skills: SKILL.md directories in the global config skills path or in a trusted repo's moca skills path; any skill written for pi, Claude Code or OpenCode loads unchanged; see docs/specs/external-tools.md
- First run with no model configured opens the TUI with a red notice instead of stopping: login stores an API key or signs in then model picks a model and starts the session with the choice saved as config model so next launch starts straight into a session; one-shot p still needs a model up front
- Install scripts: install.sh for Linux and install.ps1 for Windows download the platform release package, verify against the release checksums, and install the binary to the local bin directory or beside an existing moca; re-running a script is safe and updates in place never an error; version flag pins a release, dir flag picks the target, help prints usage; ortake a package from the releases page with linux amd64, linux arm64 and windows amd64 published by a manual Release workflow run and other platforms like darwin building from source with make release
- README v1 non-goals probably forever: subagents, hooks, LSP, image generation, voice, telemetry, a binary plugin system
- Ollama context window caveat: the OpenAI-compatible endpoint cannot choose the context window per request so a too-small window silently truncates the prompt; start the server with a window of at least 16K and declare num_ctx per model via providers.ollama.models.id.contextWindow; moca warns at startup when it had to guess an assumed 16384 or finds a window too small to work in; a downed server says so and how to start it immediately
- Secrets never appear as literals: apiKey is an optional env VAR reference, or drop it and store the credential with login in the TUI or moca login on the CLI; a stored key wins over the env reference
- acp configOptions
- acp editor config
- acp editors
- acp error codes
- acp event mapping
- acp gate test/acpgate
- acp global flags apply
- acp initialize returns core caps
- acp package pieces
- acp request_permission method
- acp session/list
- acp stopReason mapping
- acp tool call mapping
- branch resolve timing
- CI gate set
- cmd/moca
- Config keys (camelCase)
- contextWindow floor 16384
- deep blue response band
- DESIGN.md retired and deleted 2026-10-13
- docs/reviews review passes
- edit result shape
- error taxonomy mapping
- eval bugfix scenario
- eval feature scenario
- eval largefile scenario
- eval plan scenario
- eval refactor scenario
- eval vague scenario
- eval web scenario
- evalstats aggregator
- everyday coding loop
- full-width dim rule
- git describe stamp
- .git/hooks/pre-push
- .github/workflows/ci.yml
- go test -race -count=1
- history replay
- insert-at-cursor paste
- install cross-compile targets
- install pinned version flag
- install --remove-data
- install replaces moca on PATH dir
- install --uninstall
- internal/acp
- internal/acp package
- internal/permissions
- internal/tui
- log.level
- main.go signals
- make build
- make release
- make test
- make vet
- mcp.servers.<name>
- message_style.go background detection
- moca acp command
- MOCA_API_BASE
- moca logout
- MOCA_UPDATE_API
- moca --version output
- mock SSE server
- no model selected yet notice
- no provider configured notice
- oauth policy record
- -p session slug
- paseo
- paste chips toggle alt+p
- phase branch / chore branch naming
- prune.go
- Purpose and non-goals absorbed from DESIGN.md
- Registry.DiscoverOllama
- Registry.Models sorted for the picker
- ResolveMode
- rev 21
- rev 23
- rev 25
- rev 26
- rev 27
- session append entry types
- slate user band
- status bar shrink order
- structural interface satisfaction
- Threat model absorbed from DESIGN.md
- -TUI maps errors via exitFor
- TurnEnd state after hard stop
- two-line status bar
- update.go
- User-Agent moca/<version>
- version stamp via -ldflags
- vs code acp extension
- web summary line
- web tool
- welcome product name color
- zed
- skills-inject/testdata/reference/calc.go
- PowerShell AST payloads — provenance
- Start wiring
- probeJournal
- shell_windows_rules.go
- driver/main.go
- io.Writer
- example.com/codes
- example.com/fetcher
- JournalUse
- example.com/shop
- example.com/slug
- example.com/temp
- example.com/totals
- github.com/adeotek/moca
- Eval prompt: fix failing tests
- Eval prompt: add --json flag to inventory CLI
- Eval prompt: fix fail without editing name table
- Eval prompt: extract shared email validation
- Eval prompt: add input validation to temperature converter
- Registry
- §1 Overview
- Discover
- trust_merge_test.go
- skills/fixture/calc_test.go
- HelpText
- system-prompt-env.md
- skills-inject/fixture/calc.go
- startUpdate
- laneArgs
- .Intent
- time.Duration
- buildCommands
- AGENTS.md CLAUDE.md project instructions
- go install entry
- modelHard escalation
- Non-goals v1
- captureLog
- Parsed
- inject/testdata/reference/calc.go
- inject/testdata/reference/calc.go
- acpgate_test.go
- fileAskChecker
- release v0.4.1.beta
- time.Duration
- Plan: Promote `codemode` to the 9th Default Frozen Tool (Revision 5)
- skills-inject/check.sh
- skills-inject/fixture/NOTES.md
- skills-inject/fixture/README.md
- pathlib
- Render
- modes_test.go
- v0.9.2 (2026-12-15)
- ShellOutput
- inject/check.sh
- render-winget-manifests.py
- skills_inject_check.sh
- replay/run.sh
- skills/check.sh
- skills-cold/check.sh
- skills-cold/testdata/reference/.moca/skills/moca-testing/SKILL.md
- fixture/.moca/skills/moca-testing/SKILL.md
- skills-inject/check.sh
- skills-inject/fixture/NOTES.md
- skills-inject/fixture/README.md
- skills-inject/fixture/scripts/bootstrap.sh
- skills-inject-output/check.sh
- skills-inject-output/fixture/scripts/bootstrap.sh
- manual Release workflow with checksums
- check-agent-authors.py
- rules engine
- Entry
- failingSnap
- fakeSnap
- LearnableCommands
- rootChecker
- evalcalc
- evalcold
- update_skills_test.go
- startCatalog
- context.Context
- .Allow
- publish-channels.sh
- applyEdit
- input_test.go
- codemode — the exclusive JavaScript surface
- vague/testdata/reference/main.go
- formatPrunedStub
- os.File
- SummaryState
- liveJournal
- ledger/summary_test.go
- git flow (main PR-only, phase/N-slug or chore/slug, conventional commits)
- auto_getopt.go
- v0.3.0-beta (2026-10-09)
- .dropdown
- shell_confinement_test.go
- UserRefusal
- `v4-bulk` — frozen fixture shape (P0)
- transcribe.md
- importer.go
- internal/agent
- longrun/check.sh
- edge-000.yaml
- markers.sh
- edge-001.yaml
- goalgate/run.sh
- edge-002.yaml
- edge-003.yaml
- NewReadTracker
- Benchmarks
- notStartedError
- ListFiles
- edge-004.yaml
- edge-005.yaml
- edge-006.yaml
- edge-007.yaml
- edge-008.yaml
- edge-009.yaml
- boundedWriter
- edge-010.yaml
- edge-011.yaml
- edge-012.yaml
- edge-013.yaml
- edge-014.yaml
- edge-015.yaml
- edge-016.yaml
- edge-017.yaml
- edge-018.yaml
- edge-019.yaml
- reuse/check.sh
- review/check.sh
- writeup/check.sh
- edge-020.yaml
- edge-021.yaml
- edge-022.yaml
- internalCheckErr
- example.com/stats
- example.com/tasksvc
- edge-023.yaml
- edge-024.yaml
- edge-025.yaml
- edge-026.yaml
- edge-027.yaml
- edge-028.yaml
- edge-029.yaml
- edge-030.yaml
- edge-031.yaml
- edge-032.yaml
- edge-033.yaml
- edge-034.yaml
- edge-035.yaml
- edge-036.yaml
- edge-037.yaml
- edge-038.yaml
- edge-039.yaml
- edge-040.yaml
- edge-041.yaml
- edge-042.yaml
- edge-043.yaml
- edge-044.yaml
- edge-045.yaml
- edge-046.yaml
- edge-047.yaml
- edge-048.yaml
- edge-049.yaml
- edge-050.yaml
- edge-051.yaml
- edge-052.yaml
- edge-053.yaml
- edge-054.yaml
- edge-055.yaml
- edge-056.yaml
- edge-057.yaml
- edge-058.yaml
- edge-059.yaml
- edge-060.yaml
- edge-061.yaml
- edge-062.yaml
- edge-063.yaml
- edge-064.yaml
- edge-065.yaml
- edge-066.yaml
- edge-067.yaml
- edge-068.yaml
- edge-069.yaml
- edge-070.yaml
- edge-071.yaml
- edge-072.yaml
- edge-073.yaml
- edge-074.yaml
- edge-075.yaml
- edge-076.yaml
- edge-077.yaml
- edge-078.yaml
- edge-079.yaml
- edge-080.yaml
- edge-081.yaml
- edge-082.yaml
- edge-083.yaml
- edge-084.yaml
- edge-085.yaml
- edge-086.yaml
- edge-087.yaml
- edge-088.yaml
- edge-089.yaml
- edge-090.yaml
- edge-091.yaml
- edge-092.yaml
- edge-093.yaml
- edge-094.yaml
- edge-095.yaml
- edge-096.yaml
- edge-097.yaml
- edge-098.yaml
- edge-099.yaml
- node-000.yaml
- node-001.yaml
- node-002.yaml
- node-003.yaml
- node-004.yaml
- node-005.yaml
- node-006.yaml
- node-007.yaml
- node-008.yaml
- node-009.yaml
- node-010.yaml
- node-011.yaml
- node-012.yaml
- node-013.yaml
- node-014.yaml
- node-015.yaml
- node-016.yaml
- node-017.yaml
- node-018.yaml
- node-019.yaml
- node-020.yaml
- node-021.yaml
- node-022.yaml
- node-023.yaml
- node-024.yaml
- node-025.yaml
- node-026.yaml
- node-027.yaml
- node-028.yaml
- node-029.yaml
- node-030.yaml
- node-031.yaml
- node-032.yaml
- node-033.yaml
- node-034.yaml
- node-035.yaml
- node-036.yaml
- node-037.yaml
- node-038.yaml
- node-039.yaml
- node-040.yaml
- node-041.yaml
- node-042.yaml
- node-043.yaml
- node-044.yaml
- node-045.yaml
- node-046.yaml
- node-047.yaml
- node-048.yaml
- node-049.yaml
- node-050.yaml
- node-051.yaml
- node-052.yaml
- node-053.yaml
- node-054.yaml
- node-055.yaml
- node-056.yaml
- node-057.yaml
- node-058.yaml
- node-059.yaml
- node-060.yaml
- node-061.yaml
- node-062.yaml
- node-063.yaml
- node-064.yaml
- node-065.yaml
- node-066.yaml
- node-067.yaml
- node-068.yaml
- node-069.yaml
- node-070.yaml
- node-071.yaml
- node-072.yaml
- node-073.yaml
- node-074.yaml
- node-075.yaml
- node-076.yaml
- node-077.yaml
- node-078.yaml
- node-079.yaml
- node-080.yaml
- node-081.yaml
- node-082.yaml
- node-083.yaml
- node-084.yaml
- node-085.yaml
- node-086.yaml
- node-087.yaml
- node-088.yaml
- node-089.yaml
- node-090.yaml
- node-091.yaml
- node-092.yaml
- node-093.yaml
- node-094.yaml
- node-095.yaml
- node-096.yaml
- node-097.yaml
- node-098.yaml
- node-099.yaml
- `v4-triage` — frozen fixture shape (P0)
- decodeBarrier
- codemode mixed — Phase 2 result (2026-12-20)
- services
- auth-proxy/service.yaml
- billing-api/service.yaml
- cache-warm/service.yaml
- docs-render/service.yaml
- gateway-edge/service.yaml
- invoice-run/service.yaml
- ledger-sync/service.yaml
- legacy-batch/service.yaml
- metrics-sink/service.yaml
- queue-drain/service.yaml
- search-index/service.yaml
- svc-000/service.yaml
- svc-001/service.yaml
- svc-002/service.yaml
- svc-003/service.yaml
- svc-004/service.yaml
- svc-005/service.yaml
- svc-006/service.yaml
- svc-007/service.yaml
- svc-008/service.yaml
- svc-009/service.yaml
- svc-010/service.yaml
- svc-011/service.yaml
- svc-012/service.yaml
- svc-013/service.yaml
- svc-014/service.yaml
- svc-015/service.yaml
- svc-016/service.yaml
- svc-017/service.yaml
- svc-018/service.yaml
- svc-019/service.yaml
- svc-020/service.yaml
- svc-021/service.yaml
- svc-022/service.yaml
- svc-023/service.yaml
- svc-024/service.yaml
- svc-025/service.yaml
- svc-026/service.yaml
- svc-027/service.yaml
- svc-028/service.yaml
- svc-029/service.yaml
- svc-030/service.yaml
- svc-031/service.yaml
- svc-032/service.yaml
- svc-033/service.yaml
- svc-034/service.yaml
- svc-035/service.yaml
- svc-036/service.yaml
- svc-037/service.yaml
- svc-038/service.yaml
- svc-039/service.yaml
- svc-040/service.yaml
- svc-041/service.yaml
- svc-042/service.yaml
- svc-043/service.yaml
- svc-044/service.yaml
- svc-045/service.yaml
- svc-046/service.yaml
- svc-047/service.yaml
- svc-048/service.yaml
- svc-049/service.yaml
- svc-050/service.yaml
- svc-051/service.yaml
- svc-052/service.yaml
- svc-053/service.yaml
- svc-054/service.yaml
- svc-055/service.yaml
- svc-056/service.yaml
- svc-057/service.yaml
- svc-058/service.yaml
- svc-059/service.yaml
- svc-060/service.yaml
- svc-061/service.yaml
- svc-062/service.yaml
- svc-063/service.yaml
- svc-064/service.yaml
- svc-065/service.yaml
- svc-066/service.yaml
- svc-067/service.yaml
- svc-068/service.yaml
- svc-069/service.yaml
- svc-070/service.yaml
- svc-071/service.yaml
- svc-072/service.yaml
- svc-073/service.yaml
- svc-074/service.yaml
- svc-075/service.yaml
- svc-076/service.yaml
- svc-077/service.yaml
- svc-078/service.yaml
- svc-079/service.yaml
- svc-080/service.yaml
- svc-081/service.yaml
- svc-082/service.yaml
- svc-083/service.yaml
- svc-084/service.yaml
- svc-085/service.yaml
- svc-086/service.yaml
- svc-087/service.yaml
- svc-088/service.yaml
- svc-089/service.yaml
- svc-090/service.yaml
- svc-091/service.yaml
- svc-092/service.yaml
- svc-093/service.yaml
- svc-094/service.yaml
- svc-095/service.yaml
- svc-096/service.yaml
- svc-097/service.yaml
- svc-098/service.yaml
- svc-099/service.yaml
- svc-100/service.yaml
- svc-101/service.yaml
- svc-102/service.yaml
- svc-103/service.yaml
- svc-104/service.yaml
- svc-105/service.yaml
- svc-106/service.yaml
- svc-107/service.yaml
- svc-108/service.yaml
- svc-109/service.yaml
- startLog
- selftest.sh script
- v4-triage/selftest.sh
- judgeLogCapture
- fixture/order.go
- version
- leak/cmd/inventory/main.go
- startProjectMCP
- shell_plan_test.go
- Security policy
- graphify reference: query, path, explain
- NewConn
- TestSkillRelCaseFolding
- verify.py
- ledger
- ledger
- acpc/run.sh
- codemode-campaign/README.md
- ci.yml
- reference/order.go
- codemode v4 — round 2 predeclaration (2026-12-01)
- codemode v4 — round 1 result (2026-12-01)
- TrustStore
- Sample
- List
- testRunCommand
- findTestFile
- codemode-campaign/run.sh
- example.com/ledger
- system-prompt-mixed.md
- ExpandCommand
- Round 3 — what does the always-on journal cost?
- go.sh
- progress.sh
- schema_test.go
- moca_host.c
- Answer
- subdirHintTracker
- ExpandPrompt
- pickState
- StartError
- tuigate/run.sh
- example.com/inventory
- example.com/inventory

## God Nodes (most connected - your core abstractions)
1. `newScript()` - 234 edges
2. `Agent` - 175 edges
3. `model` - 175 edges
4. `newTestModel()` - 139 edges
5. `textTurn()` - 134 edges
6. `testEnv()` - 127 edges
7. `startTest()` - 101 edges
8. `Env` - 100 edges
9. `key()` - 97 edges
10. `Parse()` - 85 edges

## Surprising Connections (you probably didn't know these)
- `Breaking changes to record in CHANGELOG` --references--> `Builtins()`  [INFERRED]
  docs/plans/codemode-default-ninth-tool-plan.md → internal/tools/builtins.go
- `Step 1.2 — Raise host-call, batch and stage bounds` --references--> `batchRead()`  [INFERRED]
  docs/plans/codemode-default-ninth-tool-plan.md → internal/codemode/prelude.js
- `6.1 Manifest & predeclaration` --references--> `model`  [INFERRED]
  docs/plans/codemode-default-ninth-tool-plan.md → internal/tui/app.go
- `Step 3A.3 — Remove `codemode.mode` from `internal/config/`` --references--> `Config`  [INFERRED]
  docs/plans/codemode-default-ninth-tool-plan.md → internal/config/config.go
- `Phase 1 — Stage-only fixes (docs + counts in each commit)` --references--> `batchRead()`  [INFERRED]
  docs/plans/codemode-default-ninth-tool-plan.md → internal/codemode/prelude.js

## Import Cycles
- None detected.

## Communities (1036 total, 426 thin omitted)

### Community 0 - ".Update"
Cohesion: 0.13
Nodes (5): helpChord(), hintSeen(), markHint(), clipboardPasteMsg, modelsRefreshedMsg

### Community 1 - "auto_powershell_test.go"
Cohesion: 0.15
Nodes (35): fakeParse(), psC(), psDyn(), psP(), psPV(), psQ(), psVal(), TestAutoWindowsAlwaysAsk() (+27 more)

### Community 2 - "model"
Cohesion: 0.07
Nodes (18): ConfigFile(), OAuthProvider(), modelPickItems(), typedText(), AbbrevEffort(), AbbrevHome(), providerNames(), providerRow() (+10 more)

### Community 3 - "startClient"
Cohesion: 0.11
Nodes (55): scriptServer, managedOptions(), TestACPBareRememberIsAnsweredNotForwarded(), TestACPRememberIntercepted(), TestACPRememberIsReservedWhenOff(), TestACPRememberSplitsOnAnyWhitespace(), TestACPRememberTemplateNeverRuns(), TestACPStartupNoteArrivesAsAnUpdate() (+47 more)

### Community 4 - "go_pkg_strings"
Cohesion: 0.06
Nodes (172): Compacted, Note, PlanChanged, SteeringApplied, StreamReset, TextDelta, ThinkingDelta, UserRefusal (+164 more)

### Community 5 - "testing.T"
Cohesion: 0.13
Nodes (19): steps, GH_TOKEN, GOARCH, GOOS, VERSION_INPUT, steps, env, name (+11 more)

### Community 6 - "prepare"
Cohesion: 0.19
Nodes (15): TestPruneOverflow(), TestSpillDirsAreRandom(), TestValidateSpillDir(), autoSkillsNote(), effectiveConfig(), hygieneSummary(), newestModTime(), newSpillDir() (+7 more)

### Community 7 - "newScript"
Cohesion: 0.02
Nodes (244): scriptServer, steerOnce, newScript(), startTest(), startTestWith(), startWith(), TestAbortNonCodemodeReusedCallIDRepairsSecondOccurrence(), TestAbortWritesSyntheticResults() (+236 more)

### Community 8 - "engine.go"
Cohesion: 0.08
Nodes (26): batchEnvelope, batchReply, batchRequest, batchResult, DispatchFunc, frame, hostKey, hostState (+18 more)

### Community 9 - "model"
Cohesion: 0.12
Nodes (65): anyRoot(), anyUnplaceable(), buildWithWrites(), hasOpt(), longIs(), mutatorArgs(), mutatorPath(), mutatorVerdict() (+57 more)

### Community 10 - "internal/provider/auth.go credential store — ~/.config/moca/auth.json (file 0600, dir 0700; the write forces 0600 even over a stale tmp file and the rename deliberately replaces a symlink rather than following it): providers.<name> holds the OAuth token (access/refresh, expiry, account/client id, id token, email, scopes) and apiKeys.<name> holds API keys from /login or moca login (validated: empty values and control bytes refused, so a credential can never smuggle a newline into a header); atomic writes (temp + rename)"
Cohesion: 0.03
Nodes (59): Lookup (session.Find/FindForWorkdir): --resume last = the cwd's newest by mtime, i.e. FindForWorkdir (Find(dir, ref, workdir); stable sort; equal mtimes keep directory-name order); --resume <id8> = file-name suffix match (8 hex enforced; the match must belong to the cwd), a miss lists the 5 most recent ids; --continue = newest whose header workdir equals the canonical cwd (Abs + EvalSymlinks, the jail's comparison); headers are read from the first line only, /mode [default|auto|yolo|plan] — v0.4.0-beta; rev 27: the same four words as --mode — no argument prints the current state and the shift+tab cycle; an argument sets it — refused while running (truncated in source), cliModes = default|auto|yolo|plan (--mode must name one of the four, exit 2 otherwise; the pre-release --plan/--yolo/--no-yolo flags are removed — --mode plan ≡ --plan, --mode yolo ≡ --yolo, --mode default ≡ --no-yolo, and an explicit flag still overrides the config's yolo), §3 CLI surface (as implemented), Exit code 0 — completed, Exit code 1 — provider/runtime error, a final length/refusal stop (`response truncated (token limit reached)` / `model refused to answer`; the partial answer is still printed), or a failed run setup (data dir, session files, skills — agent.StartError), Exit code 130 — interrupted (SIGINT and SIGTERM cancel in-flight work), Exit code 2 — config, model or usage error (incl. unset env: vars, and an OAuth credential the user must fix with moca login — ErrInvalidGrant/ErrInvalidClient) (+51 more)

### Community 11 - "runOneShot"
Cohesion: 0.08
Nodes (23): setup, TestExitForOAuthSentinels(), TestToolLineDoesNotRepeatTheName(), TestProjectResourcesTriggerTheTrustPrompt(), exitFor(), firstLine(), runOneShot(), trimToolName() (+15 more)

### Community 12 - "Phase-3 gate (2026-10-05): a mock-driven TUI session in a real tmux terminal against a scripted openai-completions server — status bar from the first frame, branch switch, streamed commits, items, slash commands (/help /cost /model /effort /hard /copy /show /compact), missing-key switch refused, newline hint, 120-line paste chip expand send, steering verified in the CAPTURED REQUEST PAYLOAD, approvals (a ran; A appended to shell.allow byte-preserving + .bak; rm prompted without [A]), /yolo on/off incl. a 60-column bar keeping YOLO, ! local, /undo, esc interrupting a tool, /clear; it found and fixed two real bugs (event-pipe deadlock on /yolo; styled prints mangled by Sanitize)"
Cohesion: 0.04
Nodes (52): The activity row is replaced by the approval prompt, marked with a yellow ?, while a question is pending, or by the /-dropdown panel while one is open, Inline Bubble Tea v2 TUI (no alt-screen except the pager), /compact — manual compaction entry point in the TUI, /copy — copies the raw markdown of the last assistant response, /cost, /execute — plan execution entry point in the TUI (rev 21), /hard — modelHard + high ↔ saved pair, /help, /exit, /clear — help, quit, and start a new session (the open session refuses deletion — /clear starts a new one) (+44 more)

### Community 13 - "stdioTransport"
Cohesion: 0.05
Nodes (33): cancelBody, MCP, Lock(), responseID(), TestResponseID(), mcpIndexError(), mcpCancelCause(), mcpIndexCallError() (+25 more)

### Community 14 - "NewManager"
Cohesion: 0.05
Nodes (56): AgentCapabilities, AuthenticateRequest, AuthMethod, AvailableCommand, AvailableCommandInput, AvailableCommandsUpdate, CancelNotification, ClientCapabilities (+48 more)

### Community 15 - "Env"
Cohesion: 0.02
Nodes (99): ToolEnd, toolCall(), journalRefusal(), mcpIndexRead(), TestMCPIndexReadsAreNotJournaled(), TestMeterCodemodePreservesJSON(), TestProxySpecFrozen(), TestDecodeCoercesStringIntAndBool() (+91 more)

### Community 16 - ".Guard"
Cohesion: 0.10
Nodes (11): gitClean(), writeAtomicFile(), writeBlob(), afterSnap, failingSnap, failSnap, fakeSnap, hookSnap (+3 more)

### Community 17 - "permissions/shell.go"
Cohesion: 0.10
Nodes (19): Configure, Debugging / logs, Development, Docs, Editors (ACP), Extend, Inspecting the config, Install (+11 more)

### Community 18 - "Config"
Cohesion: 0.08
Nodes (74): TestPermissionsAllowKeepsFullRules(), TestShellAllowStillFiltersBareNames(), rules(), DefaultShellAllowFor(), TestDefaultShellAllowWindows(), TestAutoWindowsCmdletsAreAskModeNeutral(), TestWindowsCommentStrippingQuoteAware(), TestWindowsDefaultAllowlistIsAllLearnable() (+66 more)

### Community 19 - "encoding/json.RawMessage"
Cohesion: 0.05
Nodes (38): asyncResp, Conn, Deferred, echoHandler, Handler, message, RPCError, Server (+30 more)

### Community 20 - "Append-only JSONL transcript at ~/.local/share/moca/sessions/<date>-<slug>-<id8>.jsonl (file 0600, dir 0700); every entry has id, parentId (chain), type, ts; types: session (header: workdir, provider, model, EFFECTIVE effort, startedAt, mocaVersion, the FULL system prompt, yolo), message, tool_use, tool_result, compaction (summary + firstKeptEntryId + tokensBefore + usage + cumulative readFiles/modifiedFiles — its usage/cost count toward session totals and are restored on resume), snapshot, error, permission_mode, model_change (written by /model, /effort, /hard), elision (rev 21: {ids, tokens} — tool_result entry ids superseded later)"
Cohesion: 0.08
Nodes (15): /graphify path, graphify reflect --if-stale, graphify-out/reflections/LESSONS.md, save-result feedback loop, graphify.build.build_merge, graphify.detect.detect_incremental, graphify-out/.graphify_detect.json, graphify-out/.graphify_extract.json (+7 more)

### Community 21 - "Registry"
Cohesion: 0.05
Nodes (45): SPECS.md — moca normative spec (v0.5.0-beta), Scope notes — the path jail does not apply to MCP tools (a server's own scope is its own); MCP calls/results are ordinary tool calls/results for sessions, snapshots and compaction; no sampling, elicitation, MCP OAuth or legacy SSE (§16 non-goals), Built-in skill `create-command` - the rev-15 first-run seeding is gone; rev 27: nothing is written into the config dir; a previously seeded create-command.md is user-owned and wins over the skill, Built-ins follow the binary: a new build is a new content hash, so the next run extracts and reads a new directory (older ones stay until moca prune, sect 3); rtk and graphify are NOT built-in - they are seeded standard skills; the prompt's skills list drops the seeded tool skills rtk/graphify whose CLI is missing from PATH (agent.filterSkills + seededTools - matched by name for the builtin and global sources, so a user's own copy is hidden too; a trusted project's own skill is never filtered), and the token-discipline 'Prefer rtk-prefixed ...' line is included only when rtk is on PATH (PromptInput.RTK) - moca never advertises a tool the shell cannot run (the first live ship-gate run on a host without rtk derailed on `rtk: command not found` and never read the failing test); the skill's guidance is scoped to command output: for files it defers to read/search/ls, because shell reads (cat, rtk read, ...) do not satisfy the edit guard's tracked-read requirement (the third live ship-gate run drifted to shell cat/ls and never opened the failing test), Built-in skill `self-configure`, Built-in skill `self-knowledge` - with references/specs.md + references/readme.md: byte copies of docs/specs/SPECS.md/README.md, pinned byte-identical by TestSelfKnowledgeReferencesAreByteIdentical, so a docs edit must re-copy them in the same commit, Instructions - LoadInstructions: global AGENTS.md, then (trusted only) workdir/AGENTS.md, else workdir/CLAUDE.md; each capped at 32K chars with [... truncated at 32K chars], Prompt templates (phase 3; expansion forms since v0.4.0-beta are a bash parameter-expansion subset, a superset of pi's $ARGUMENTS) - skills.LoadPrompts(dirs) reads <dir>/<name>.md (optional frontmatter description/argument-hint; first dir wins a collision; sorted); ExpandPrompt(body, args) / the exported SplitArgs substitute: $1..$9, $@, $ARGUMENTS, $$ (a literal $), ${N} (any N >= 1 - ${10} works, while $10 stays bash: $1+0), ${@}, ${ARGUMENTS}, the default/alternate forms ${X:-word} / ${X-word} / ${X:+word} / ${X+word} (X = N, @ or ARGUMENTS; word may itself contain $1/${2}-style references, one level like bash; ${2-x} vs ${2:-x} differ because an explicitly quoted empty argument is an argument), and the slices ${@:N} / ${@:N:L} (${@:0} treats 0 as 1, pi parity); arguments split shell-like with SplitArgs (quotes group, "" is an empty argument); argument values are never re-expanded; any other ${...} - ${HOME}, an unterminated ${ - is kept verbatim, so shell snippets in templates survive (pinned: TestExpandPromptBraceForms, TestSplitArgs, TestExpandPrompt unchanged for $ARGUMENTS/$@/$1..$9/$$) (+37 more)

### Community 22 - "CallError"
Cohesion: 0.06
Nodes (48): CallError, recorder, Result, Step 3A.1 — Strip live capabilities from `internal/codemode/`, Lanes, Token discipline, Tools, Working style (+40 more)

### Community 23 - "RenderStatus"
Cohesion: 0.08
Nodes (37): TestDefaultsApplied(), A 1M model reported as 300K — the working-window cap is opt-in, Seeded skills re-checked: rtk 1.2.1, graphify 0.9.114, v0.8.4 (2026-11-21), TestGitStatusUsesNoOptionalLocks(), TestStatusWideRunesNeverExceedWidth(), decimalM(), FmtTokens() (+29 more)

### Community 24 - "Model"
Cohesion: 0.05
Nodes (44): One logfmt file per TUI / -p / acp process: $XDG_STATE_HOME/moca/logs/<YYYY-MM-DD>-<pid>.log (else ~/.local/state/moca/logs/), file 0600, dir 0700; the one-shot subcommands (login, logout, mcp, update, prune) do not log; files older than snapshot.retentionDays are pruned at start (0 keeps all), internal/update/ — moca update: GitHub release fetch, semver compare over the describe stamp, checksum verify, atomic binary replace (leaf — no internal imports), make build && bash test/acpgate/run.sh — the ACP gate, hermetic (no key, no network), §2 Build, test, verify, Go pinned from go.mod, no secrets required, The ship-gate package is behind //go:build shipgate, so CI's plain go test skips it, CI (.github/workflows/ci.yml) — gofmt check, go vet, go build, go test ./... -race on every PR/push to main, manually, eval scenario bugfix — two bugs behind failing tests, tests untouched (+36 more)

### Community 25 - "codemodeDispatcher"
Cohesion: 0.11
Nodes (31): Call, codemodeDispatcher(), codemodeJSON(), capDisplay(), displayArgs(), displayFailure(), displayKind(), displayReplyText() (+23 more)

### Community 26 - "moca (minimal TUI coding agent)"
Cohesion: 0.10
Nodes (22): moca (minimal TUI coding agent), Builtin skills (create-command, self-configure, self-knowledge) re-extracted for each binary version, the opposite of seeding, Skills and prompts from other tools: prompts dir <name>.md becomes /name in the TUI; $ARGUMENTS / $@ / $1..$9 expansion; Claude Code and pi files drop in unchanged, create-command builtin skill: create or update a moca slash command (a saved prompt template), Command file format: optional frontmatter (description shown in /help, argument-hint) then a prompt body with $$ARGUMENTS/$$@, $$1..$$9, $$$$ placeholders, Personal commands: <prompts dir>/<name>.md (/.config/moca/prompts or $XDG_CONFIG_HOME/moca/prompts); writes outside the workdir need user approval, Project commands: <workdir>/.moca/prompts/<name>.md, loaded when the project is trusted and shared with the repo, self-configure builtin skill: manage moca's own configuration, prompts, skills and installation at the user's request (+14 more)

### Community 27 - "tools/shell_test.go"
Cohesion: 0.12
Nodes (47): TestCodemodeDisplayIsOffByDefault(), TestLiveMCPDescribeReturnsTheSchemaAndTheProxyMessage(), TestLiveMCPDiscoveryAsksNoQuestion(), TestLiveMCPSearchBoundsHitsAndClipsDescriptions(), TestLiveMCPSearchColdStartPausesOnceAndReturns(), TestLiveMCPSearchRefusesAShortQuery(), TestLiveMCPSearchReturnsTheIndexHits(), TestSearchToolsListsTheMCPDiscoveryMethods() (+39 more)

### Community 28 - "applog_test.go"
Cohesion: 0.05
Nodes (40): Confinement - auto's path jail is Jail.WithWritable(permissions.TempRoots()...): the workdir plus the temp dirs (os.TempDir(), /tmp when different, $TMPDIR; TempRoots canonicalizes) are writable in addition to the workdir - built once as Shell.AutoView(jail) sharing the same Rules, so allow-always learned in auto applies after switching back to default too (TestAutoViewSharesLearnedRules, TestJailWithWritable); the read/write/edit tools run on this auto jail; outside the confinement they refuse exactly as in default mode (the ask-write prompt roots keep working); shell path arguments outside the confinement are an ask-every-time, not a refusal, GNU option parsing (follow-up 5b, auto_getopt.go) - cp, mv, ln, touch and mkdir are parsed with their real GNU option specs: a value-taking letter swallows the rest of its cluster, -- ends options, long-option abbreviations must be unique, optional-argument long options, permutation allowed; -t/--target-directory counts as a destination only for cp, mv and ln (every other mutator is positional-only, so chmod -t . asks again); unknown, ambiguous, repeated or valueless options are unsure; install stays unsure; also: git branch|tag --sort -l is unsure (creates a ref), touch -r FILE reads FILE (confined-read check) instead of treating it as written; unknown options elsewhere are a safe "not modeled -> unsure/ask" - Windows is the same on its best-effort path (TestShellWindowsRules, TestAutoWindowsMatchesUnix), Guards and parsing rules (the security fix rounds; pinned by TestAutoLadder, TestAutoRmGuardsProjectRoot, TestAutoTable, TestAutoFixRound1, TestAutoFixRound2, TestAutoGitSymlinkAndWritableAncestor, TestAutoWindowsMatchesUnix, TestDefaultModeHardening): after a cd/pushd/popd git is unsure (cwd unknown -> a relative operand cannot be confined); a redirect, tee, time -o or mutator operand with any .git path component (case-folded, any depth) asks every time; curl -f ... | bash asks for the bash end; a time -o FILE redirect is jail-checked like a redirect; rg --hostname-bin asks; make -f -, go -toolexec/-vettool/-exec, npm --script-shell and similar program-executing flags are unsure, Ladder (per classified command, after hard-deny/refused, which run exactly as in default mode; a rule match decides before the table - an explicit allow beats the auto table and an explicit deny beats it, TestAutoRulesStillDecide): builtins -> allow; read-only tools -> allow; project build/test -> allow; confined mutators -> allow iff every path operand is literal and confined, ask otherwise; the project-wrecking tier and the always-ask tier -> ask every time (CanAlways:false); everything else -> unsure -> the classifier (11.3); in default mode unsure is always empty, §11.2 Auto mode — confinement and the deterministic risk table, git push, git reset --hard, git clean, working-tree git checkout --/git restore (git restore -sS/--source --staged included), git rebase, git filter-*; curl/wget with upload/data/method/unsafe-output flags; plain curl/wget (downloads only) are allowed, but curl -w %output{%e2%80a6} and unknown wget options ask / are unsure; ssh scp rsync sftp nc ncat socat; npm publish, cargo publish, pip install without a confined --target, global installs (npm i -g, brew, apt*, dnf, yum); fetch-and-run (npx, bunx, pnpm/yarn dlx, uvx, pipx run, npm exec/x); docker run push, kubectl apply delete, terraform apply destroy; kill,kill,killall, systemctl, crontab; chmod -R; an interpreter with no script file or with -c/-e; any pipeline whose consumer is sh bash zsh python* node perl ruby reading a script from stdin -> ask (every time), Auto risk table class `build/test` - go build test vet fmt list env version mod tidy mod download; make (bare or a target); npm test, npm run *, pytest, cargo build test check, mise run * -> allow, Auto risk table class `builtins` - cd echo pwd test -> allow (+32 more)

### Community 29 - "Manager"
Cohesion: 0.05
Nodes (37): activity row, agent control surface, charm.land/bubbles/v2, charm.land/bubbletea/v2, charm.land/lipgloss/v2, /clear command, color profile conversion, /copy (+29 more)

### Community 30 - "registry_test.go"
Cohesion: 0.05
Nodes (39): internal/provider/ — SSE reader, error taxonomy, catalog, 3 protocol codecs, replay helpers, retry wrapper, registry (incl. CheckCredential for model switches), providers.ollama (local provider, §6), internal/provider/catalog.go — Model{Provider, ID, Protocol, ContextWindow, MaxOutput, Cost(USD/M input/output/cacheRead/cacheWrite), ThinkingMode, ThinkingLevelMap}, Precedence: baseUrls[protocol] > baseUrl > built-in default, Default base URLs — anthropic → https://api.anthropic.com; openai → https://api.openai.com/v1; opencode-go → anthropic-messages https://opencode.ai/zen/go, openai-* https://opencode.ai/zen/go/v1, every request from every provider identifies the client as User-Agent: moca/<version>, Model overrides merge, not replace: a config entry for a catalog model changes only the fields it sets; a new model under a custom provider needs protocol + contextWindow (config validation); a new model under a built-in provider needs protocol (model-level or provider-level) — otherwise NewRegistry fails fast with the exact key path to add, Registry rule: an oauth provider resolves only for models whose protocol is openai-responses (the error names the protocol) (+31 more)

### Community 31 - "Agent"
Cohesion: 0.05
Nodes (38): --effort <level> — off|minimal|low|medium|high|xhigh|max (validated; clamped per model), Built-in catalog (prices/limits verified 2026-10-04, opencode-go expansion rows 2026-10-07 — re-verify against the sources listed in the file's comment when vendor pages change; cost = standard rates; the deepseek rows use the off-peak rate), Effort clamping (Model.ClampEffort): nearest supported level at or below the request; if none is below, the lowest supported; off on a model that cannot disable → lowest supported, Cost (Model.CostOf(usage)): Σ tokens × rate / 1e6, Level map basicThinking = {low, medium, high} (models whose gateway rejects off/minimal — kimi-k2.7-code, mimo-v2.6-*), Level map deepseekProThinking = {high, max}, Level map deepseekThinking = {low, high, max}, Level map glmThinking = {off:"none", low, medium, high} (+30 more)

### Community 32 - "psSidecar"
Cohesion: 0.20
Nodes (9): decodePS(), encodeCommand(), psArgs(), readLineLimited(), TestPSSidecarRequestTimeoutUnblocksReader(), TestWindowsParseErrors(), TestWindowsParseNoInterpreter(), TestWindowsParseResponseCap() (+1 more)

### Community 33 - "httpTransport"
Cohesion: 0.05
Nodes (35): internal/config/ — version, paths, JSONC pre-pass, typed config + validation, env indirection, AppendString (JSONC-preserving edit), Resolution order: an explicit flag wins; else a trusted project file's permissions.defaultMode; else the user config's resolved mode (permissions.defaultMode, else the legacy yolo flag, else default), §4 Config, Path ~/.config/moca/config.jsonc ($XDG_CONFIG_HOME honoured); data dir ~/.local/share/moca ($XDG_DATA_HOME), Custom providers (vLLM/LM Studio/Ollama…): any name + baseUrl + protocol + models with contextWindow; usable through the same registry path, Defaults: built-in providers anthropic/opencode-go/openai with auth: api_key and env:ANTHROPIC_API_KEY / env:OPENCODE_API_KEY / env:OPENAI_API_KEY, Defaults: permissions.defaultMode empty (→ mode default unless legacy yolo), permissions.auto.classifier on; mcp.idleTimeout 600; context 16384/20000/40; snapshot.retentionDays 30; web.search.provider tavily; tui.notify osc9; yolo false, shell.allow defaults to the 32-entry DefaultShellAllow list (internal/config/config.go) (+27 more)

### Community 34 - "auth.json credential store"
Cohesion: 0.05
Nodes (77): TestAllowAlwaysIsIgnoredWhenTheQuestionForbadeIt(), TestAllowSessionLearnsOnlyWhereTheRulesCan(), digestOf(), oneBatch(), TestDirectEditJournalsThePreimageAndPostimage(), TestDirectFileJournalIntentFailureWritesNothing(), TestDirectFileRefusesWithoutARequiredJournal(), TestDirectWriteJournalsTheOneTargetManifest() (+69 more)

### Community 35 - "What You Must Do When Invoked"
Cohesion: 0.05
Nodes (36): moca acp — serve the Agent Client Protocol on stdio (Zed, VS Code, Paseo, …) — §9.5, availableModes: default, auto, yolo, plan (plan = SetMode(default) + SetPlan(true); any other also clears plan); the initial currentModeId is the resolved mode (--mode > trusted project defaultMode > config), Config is loaded once at startup (a parse failure exits 2); a missing model is not fatal — session/new reports it; the file log starts as for the other modes (§13.5; metadata only: the method, the session id8, trust decisions, session open/close/delete and prompt-failure lines — never prompt text, file contents, command text or keys), Errors: malformed JSON line -32700 (id null; the connection stays up); unknown method -32601 (notifications ignored, logged); bad params / bad cwd -32602; unknown sessionId -32002; request cancelled -32800 (a cancelled session/prompt answers stopReason: "cancelled" instead); auth/model missing or unusable -32000; internal failure -32603 with the error text, Gates: bash test/acpgate/run.sh drives the built binary (child process, scripted provider, two processes on one data dir): text turn, approval, cancel, stdin EOF exit 0 with an empty stderr, reload + replay from a second process, close, delete, and a scan that the API key never reaches stdout, stderr or the debug log; the Zed and ACP TCK manual gates are open items (§15; both are outside CI), Non-goals: client fs/terminal delegation; client-supplied MCP servers; image/audio prompts; authenticate/logout flows; additionalDirectories; terminal tool content; elicitation; plan updates; TUI built-ins over ACP; steering a running prompt; every unstable method (session/fork, providers/*, nes/*, document/*, mcp/message); the schema is pinned under internal/acp/testdata/ (SOURCE.md records the tag and the feature gates: messageId and usage_update are in the stable schema), moca acp serves the Agent Client Protocol (v1, protocolVersion: 1) on stdin/stdout so ACP clients (Zed, VS Code ACP extensions, Paseo) drive moca; editor config is a command line: "agent_servers": {"moca": {"command": "moca", "args": ["acp"]}}, Permissions (session/request_permission): toolCall {toolCallId: <current tool call>, title: "<Kind>: <Subject>", rawInput: {detail}}; options allow-once ("Allow once", allow_once), allow-always ("Always allow", allow_always, only when the question can be remembered — never for rm) and reject_once ("Deny"); selected maps to allow once / allow always / deny; cancelled, an error response or a closed connection map to deny; requests never time out: session/cancel and stdin EOF are the only ways out — a timeout would silently deny under clients without auto-accept (+28 more)

### Community 36 - "ChangesetJournalPath"
Cohesion: 0.14
Nodes (36): TestPruneKeepsSessionsAndJournals(), reconcileJournal(), crashOnDirectUse(), crashOnLiveUse(), hexDigest(), TestDeleteRemovesAnOffDirectJournalIdempotently(), TestOffMutatingCallRefusesAHeldJournal(), TestOffResultWithJournalRetiresAfterTheDurableEntry() (+28 more)

### Community 37 - "opencode-go provider"
Cohesion: 0.05
Nodes (32): anthropic provider, claude-haiku-4-5, claude-opus-5-5, claude-sonnet-5-5, deepseek-v4.1-flash, deepseek-v4-flash, deepseek-v4-flash-vision-exp, deepseek-v4-pro (+24 more)

### Community 38 - "stageRun"
Cohesion: 0.11
Nodes (44): journalProbe(), TestStageBatchJournalsBeforeEachChange(), TestStageBatchUnknownDoesNotAbortJournal(), TestStageDiscardedAfterIntentDoesNotAbortJournal(), TestStageJournalIntentFailureStopsTheBatch(), TestStageJournalRecordFailureKeepsTheConfirmedRow(), TestStageRefusesWithoutARequiredJournal(), TestStageSingleTargetIsJournaledToo() (+36 more)

### Community 39 - "TestACPRehearsal"
Cohesion: 0.08
Nodes (23): scripted, cellText(), codemodeCall(), codemodeCallWith(), codemodeLaneCall(), declaredTools(), editTool(), newSession() (+15 more)

### Community 40 - ".dropdown"
Cohesion: 0.09
Nodes (59): anthropicStream(), TestAnthropicCorruptStreamIsAnError(), newAnthropic(), keyCred(), mustJSON(), sseServer(), TestAnthropicBodyHygiene(), TestAnthropicBudgetAndNoCache() (+51 more)

### Community 41 - ".handleKey"
Cohesion: 0.10
Nodes (12): TestEveryPanelOpensWithTheSeparatorRule(), appendHistory(), loadHistory(), rewriteHistory(), lineCount(), TestHistoryRecallMarkAndMultilineStep(), TestHistoryPersistence(), hasControl() (+4 more)

### Community 42 - "tuiCmd"
Cohesion: 0.10
Nodes (31): Event, newManagedModel(), TestAutoSkillsNotSlashCommands(), TestRememberMidRunRefused(), TestRememberOffNotice(), TestRememberUsageAndPlanRefusal(), TestTypedTextForTemplatesIsArgs(), drainEvents() (+23 more)

### Community 43 - "skilldir_test.go"
Cohesion: 0.08
Nodes (40): homeWithin(), isWindowsRelativeEscape(), resolveDeep(), TestWithinOSRootsAndCaseFolding(), walkSymlinkTarget(), within(), withinAny(), withinFoldCase() (+32 more)

### Community 44 - "PermMode"
Cohesion: 0.12
Nodes (13): ModeChanged, PermMode, modeIDs(), CanonicalMode(), `/mode` is a picker; `/yolo` is gone, badgeText(), modeBadgeText(), modeNotice() (+5 more)

### Community 45 - "Message"
Cohesion: 0.06
Nodes (55): Entry, Kind, goalExtra(), withGoalReminder(), planExtra(), TestPlanEnvelopeNamesTheDeclaredSurface(), NormalizeToolID(), TestNormalizeToolID() (+47 more)

### Community 46 - "local.go"
Cohesion: 0.13
Nodes (21): Local, LSEntry, LSRecord, readArgs, ReadRecord, ReadRow, SearchHit, SearchRecord (+13 more)

### Community 47 - "Release - build packages, publish GitHub Release"
Cohesion: 0.14
Nodes (19): Download artifacts with merge-multiple, Upload package artifacts, Asset naming moca-<version>-<os>-<arch>.tar.gz|zip, build job - package matrix targets, Build matrix (linux/amd64, linux/arm64, windows/amd64), sha256sum checksums.txt generation, concurrency, cancel-in-progress (+11 more)

### Community 48 - "webFetch"
Cohesion: 0.10
Nodes (32): codemodeEnv(), codemodeWebError(), codemodeWebFetch(), codemodeWebSearch(), cutWeb(), isAlnumByte(), isSpaceByte(), providerOf() (+24 more)

### Community 49 - "sync.Mutex"
Cohesion: 0.05
Nodes (29): logSink, wc, Rank(), TestRank(), words(), startFailClass(), cutRunes(), errResult() (+21 more)

### Community 50 - "newTestModel"
Cohesion: 0.02
Nodes (272): TestProjectCodemodeKeyIsRejected(), TestSelfManagedUnknownKeyRejected(), TestSpecExampleDecodesIntact(), projectCodemodeRejection(), LoadProject(), ProjectConfigFile(), TestLoadProject(), TestLoadProjectMCP() (+264 more)

### Community 51 - "BASELINE.md"
Cohesion: 0.07
Nodes (25): CommandChecker 4-tuple (need, askEveryTime, unsure, err), Env.Judge (auto mode classifier), internal/acp, internal/agent, internal/config, internal/config/testdata/example.jsonc, internal/llm, internal/mcp (+17 more)

### Community 52 - "startManaged"
Cohesion: 0.19
Nodes (31): autoBody(), autoFile(), editArgs(), hasNote(), managedConfig(), runTool(), seedAutoSkill(), startIn() (+23 more)

### Community 53 - "Event"
Cohesion: 0.07
Nodes (30): Logging - the judge's own only log line is slog.Debug('judge', decision, ms, cached[, error='provider']): decision, duration, cache-hit and the error class only - never the command or the reason text (the metadata-only rule; the analyser's refusals log no text either); its usage/cost book into the session's Status() totals (a.usage.Add(resp.Usage) + CostOf, same goroutine as the tools so no extra lock) - one extra small request per new unsure command (TestJudgeAccountsCost), §13.5 Diagnostic log, Architecture: the standard log/slog default logger; internal/applog (imported only by cmd/moca) installs a discard handler first, then the file handler; other packages call slog directly - no internal import edge, Bounds: records <= 16 KB; the file stops at 10 MB after one `log truncated: size cap reached` line; a write error turns logging off silently; an open failure prints one stderr warning and the run continues; logging never changes an exit code, debug adds: effective config keys; each request/response (model, counts, ttfb, duration, stop, usage); each step's tool names; each tool call (duration, is-error, bytes); spills; approvals asked (command name + answer); auto-mode classifier verdicts (judge lines: decision/duration/cache-hit/error class - never the command or the reason text); analyser refusals (no text); web fetch/search metadata; each MCP call, info level logs: process start/exit; session start/resume (id8, workdir, model, effort, yolo, plan, mode); provider retries (attempt, wait, cause class) and final failures; run end (outcome, steps, duration, usage, cost); nudges; user-visible warnings; compaction, overflow recovery, elision; recovered tool panics with stack; spill failures; MCP start/ready/exit (status only)/idle stop/start failure/dead-expired-timed-out calls; setup-mode first session; login results, Level: config log.level - info (default) | debug | off; MOCA_LOG overrides it for one run (invalid -> exit 2); off creates nothing, Metadata only, every level: never prompts, model output, tool inputs/outputs, file contents, shell command text, search or web-search queries, MCP server stderr or credential values; session-scoped lines carry session=<id8> - the transcript holds the content (+22 more)

### Community 54 - "session"
Cohesion: 0.14
Nodes (5): session, newMessageID(), summaryOf(), summaryText(), TestSummaryText()

### Community 55 - "§14 Agent loop"
Cohesion: 0.07
Nodes (28): Lifecycle (Manager) — zero servers start at session start (index present or not), and no server process is spawned except through the manager's ensure (start + initialize + tools/list), which only search (index miss), describe, call and `moca mcp index` reach; per server: search serves from a valid index entry or starts the server once to (re)index; describe/call ensure (start + initialize + listTools + index refresh) on demand; the idle timer (mcp.idleTimeout, default 600 s) arms at start and after every call; it stops a server only with no call in flight (busy counter under the server lock guard, a call holds busy across the RPC and re-arms the timer at its end — a timer firing between two calls can never kill one); a stopped server stays discoverable via the index and restarts on demand, Registry.Run counts identical failing calls (tool + compacted input + output): from the 3rd, the result carries `[hint: this exact call has failed N times with the same result — retrying will not help; change approach, or stop and explain what is blocking you]`; MaxRepeat feeds the agent's stop at 5 (§14), Plan mode (rev 20) — with Env.Plan set: write/edit reach only <workdir>/docs/plans/*.md (non-.md and everything else → `refused: plan mode only writes docs/plans/*.md …`; the ask-write roots stay closed — nothing is asked), and a successful plan-file write/edit sets Env.PlanWrote; everything else stays available, under the normal rules: read/search/ls/web as usual, and shell + mcp calls under the permission ladder / the proxy's read-only/approve gating (Ben's follow-up, 2026-10-09: planning needs git log, builds and docs lookups); the failing-test investigation banner/refusal is suppressed while plan mode is on (plan runs inspect, they don't fix); the write confinement is not a permission: --yolo does not lift it, Plan mode (rev 20; rev 26/27 for the mode pairing and the flag) - --mode plan (TUI/-p) or the TUI /plan toggle sets Env.Plan (the tools enforce it, sect 10); SetPlan writes a permission_mode entry ({yolo, plan, mode} - both flags + the mode) and emits PlanChanged (the TUI refreshes its blue Plan badge and prints the notice); never restored on resume - the resuming process's flag decides, like the mode - and combined only with default (rev 26); the prompt side - the request-only envelope and the one-bounded-nudge guarantee - is sect 14; edit applies the plan-zone check before the ask-write approval, like write, so plan mode never asks; a run ended by the maxSteps wrap-up (tool-less, so it cannot write the file) emits the same deliverable-missing warning, Trust store - ~/.local/share/moca/trust.json (0600, atomic write; keys are canonical paths): Lookup/Set; trust gates <workdir>/.moca/** and AGENTS.md/CLAUDE.md; -p rule: explicit flag > yolo > no (saved decisions are ignored in -p); the TUI uses the saved decisions and asks once on first open of an untrusted workdir with project resources, §14 Agent loop, Overflow recovery: a turn whose stream fails with provider.ErrContextOverflow, or stops length with the input within reserve of the window, becomes an internal errOverflow (nothing persisted) and is retried once after a compaction as a fresh turn; a failed compaction or a second overflow surfaces the original error; Compacted{TokensBefore,TokensAfter} event; the TUI prints `compacted: N -> M tokens` and sets a `compacting...` transient while a manual /compact is in flight, Summary request: the cheap model (not /hard), effort minimal clamped, NoCacheWrite, max_tokens = min(4096, MaxOutput), no tools; the serialized input ([User]: / [Assistant thinking]: / [Assistant tool calls]: name(k=v,...) / [Tool result]:, tool results capped at 2K chars, header COMPACTION NOTE (lossy)) is capped to the summarizer model's window budget at 3 chars/token (CapChars drops the oldest lines with [... earlier history omitted]); a summarizer that still overflows is retried once with the newer half of the payload; tokens spent by a compaction that then fails (e.g. the first of two split-turn calls) are still booked on an error entry's usage/cost; output format: Goal / Constraints & Preferences / Progress (done / in-progress / blocked) / Key Decisions / Next Steps / Critical Context + cumulative <read-files>/<modified-files> lists (a repeated compaction updates the previous summary - find-style continuity from firstKeptEntryId, lists accumulate) (+20 more)

### Community 56 - "engine.go"
Cohesion: 0.05
Nodes (30): blockingWriter, activeClock, Clock, clockKey, completion, Engine, envelope, guestError (+22 more)

### Community 57 - "Store"
Cohesion: 0.09
Nodes (22): fakeSIWC(), fakeSIWCOpts(), newHostID(), validateAPIKey(), Login(), missingScopes(), tokenFrom(), File format (+14 more)

### Community 58 - "Task 5: the switch — `skills.selfManaged` in both config layers"
Cohesion: 0.27
Nodes (20): containsStr(), PruneAutoSkills(), rewriteBody(), splitBodyLines(), day(), TestBodyOffset(), TestPruneAutoAtomicRewriteKeepsMode(), TestPruneAutoDryRunWritesNothing() (+12 more)

### Community 59 - "Slash commands list: model, effort, hard, yolo, plan, do, clear, resume, sessions, compact, cost, undo, copy, show, login, logout, help, exit with q and quit aliases; plus prompt templates where config moca prompts name md becomes slash name; typing slash opens a dropdown of every command and loaded template with up down pick tab complete enter run; the command echoes into the transcript like messages before its output; the first run drops a starter create-command template; bang command runs a command and feeds its output to the model and double bang runs it locally without telling the model; typing during a run steers it after the current tool results; slash plan with a request or plan flag turns a run into plan mode where the agent reads with shell, web and MCP stays available for investigation under their normal permission rules, writes an implementation plan under docs plans, and every write outside it is refused"
Cohesion: 0.07
Nodes (28): Gating — a call runs without asking iff the tool declares readOnlyHint == true && destructiveHint != true, or it is named in mcp.servers.<name>.approve (the list may contain "*" to trust the whole server), or it was allowed-always earlier in this session; otherwise the asker is consulted (tools.Question{Kind:"mcp", Subject:"server/tool", Detail: <args>, CanAlways:true}); deny or no asker (-p without --yolo) → error `refused: <server>/<tool> is not marked read-only and is not in mcp.servers.<server>.approve; the user did not approve it`; AllowOnce runs once; AllowAlways adds a session allow and (TUI ctrl+a) persists the tool name into mcp.servers.<server>.approve via config.AppendString, updating the /clear restart copy too; no name-pattern heuristics; yolo needs no MCP-specific code (Env.Ask is tools.AutoAllow → every gated call runs, also in -p), ACP gate (2026-10-14, re-run green 2026-10-15): make build && bash test/acpgate/run.sh green on the built binary (text turn, approval, session/cancel, stdin-EOF exit 0 with an empty stderr, session/load replay from a second process on the same data dir, close, delete, API-key leak scan over stdout, stderr and the log), Install-script gate (2026-10-09, scratch moca_install_gate/) - against a local fake release server: install.sh fresh install (--dir), re-run updates in place, no--dir updates the moca on PATH in place, --version 9.9.9 (no v) hits the /releases/tags route, a checksum mismatch exits non-zero with nothing replaced and no temp leftovers, and a clean re-run recovers; install.ps1 ran functionally under pwsh with only its Windows-API bits forked out, Live gates (2026-10-05, real OpenCode key): phase-1 smoke (11/11) and phase-2 gates stay green; phase 3 live: minimax-m3 (anthropic-messages, thinking + tool calls) -> /model -> glm-5.3-flash (openai-completions) -> continue -> /model back -> continue, all clean (no 400), thinking blocks stamped opencode-go/minimax-m3 with signatures, 2 model_change entries, real usage/cost in the bar, Phase-4 live gates (2026-10-05, real OpenCode key, contextWindow: 32768 declared on glm-5.3-flash as the small-window stand-in): TUI long session on the real repo - status bar climbed to 56%, compacted: 31199 -> 14776 tokens, then compacted: 26009 -> 8312 tokens, context dropped to 33%, and after both compactions the model recalled all three files (in order) - session file: 2 compaction entries, cumulative readFiles, structured summaries; loop guard reproduced live on an indivisible batch (two 50K-char reads in one turn -> guard error naming both entries, exit 1 - by design); abrupt mid-tool shell sleep 90 stop + --continue -> resumed banner (3 messages), follow-up request served, session file holds exactly one synthetic interrupted result, Phase-3 gate (2026-10-05) - mock-driven TUI session in a real tmux terminal (scripted openai-completions server): status bar from the first frame (repo | main | fake/m | off | ctx 128k), branch switch via the shell tool reflected in the bar, streamed text committed to scrollback, numbered thinking/tool items, /help /cost /model (list + cross-model switch) /effort (clamp note) /hard (both directions restore) /copy /show /compact, missing-key switch refused naming OPENAI_API_KEY with the model unchanged, no-enhanced-keyboard hint + alt+enter newline, 120-line bracketed paste -> chip -> alt+p expand -> send with all 120 lines intact, steering verified in the captured request payload, approvals (a ran; A appended python3 to shell.allow with the file's comment and trailing comma byte-preserved + .bak; rm prompted without [A] and deny kept the file), /yolo on/off incl. a command running with no prompt and the 60-column bar keeping YOLO, !touch local, /undo removing a created file, esc interrupting a running tool ([interrupted], queued steering returned to the editor), /clear starting a new session file; fixed two real bugs (event-pipe deadlock on /yolo; styled prints mangled by Sanitize), Phase-5 gate (2026-10-06, scratch moca_gate5/, real MCP servers, scripted openai-completions provider) - moca mcp index against the real @modelcontextprotocol/server-filesystem (stdio, 14 tools) and the real context7 server over streamable HTTP (2 tools); scripted -p request capture: first request carries exactly the 7 frozen tools, no server tool name/schema anywhere in it (hits appear only in the tool result of the next request); search-only run: index-served with zero server processes ever observed; describe+call run: the process appears during the call and is gone when moca exits (Close); tmux TUI: 0 at start, 0 after a search, 2 during/after a call, 0 after 30 s idle (idleTimeout: 30); gating ladder in -p: no approve -> refused; approve write_file -> written; --yolo -> written; live HTTP search/describe/call through context7; import: real host configs with no MCP servers -> correct nothing-to-import, then a scratch-HOME run with realistic claude/opencode/pi files: preview + write rewrote every secret to env:MOCA_MCP_* (no ghp_/Bearer/BSA_/lin_ value anywhere; PLAIN_VAR stayed literal), skipped sse/disabled/duplicate names with notes, and the second run re-parsed the config and skipped everything as already configured, Phase-5 live legs closed (2026-10-06, real OpenCode Go glm-5.3-flash, repo .env key; scratch moca_gate5live/) - a real model drove the full ladder in -p: mcp search read file (14) -> mcp describe fs/read_text_file -> mcp fs/read_text_file, returning the file's contents with zero server processes before/after; gating: write_file -> refused (no file created), then with approve write_file the model wrote out.txt = gate-ok and read it back to confirm; a model-free moca mcp index reap check observed 0 processes within 1 s; a TUI-driven real-model MCP ladder pass remains untested (+20 more)

### Community 60 - "keyCatalog"
Cohesion: 0.16
Nodes (19): approvalRows(), composerAppRows(), concatRows(), dropdownRows(), helpAppRows(), keyBindingsTextAt(), keyCatalog(), loginRows() (+11 more)

### Community 61 - "displayRun"
Cohesion: 0.16
Nodes (23): displayBigFile(), displayRun(), record(), TestCodemodeDisplayCapsFileDiffs(), TestCodemodeDisplayCapsProgramDiffs(), TestCodemodeDisplayIgnoresDeadBranchesAndKeepsRanListAfterAThrow(), TestCodemodeDisplayKeepsANonzeroExitCompleted(), TestCodemodeDisplayKeepsDuplicateInvocationsAsSeparateBlocks() (+15 more)

### Community 62 - "mustCfg"
Cohesion: 0.09
Nodes (65): blankBuiltinKeys(), discoveryCfg(), jsonServer(), TestActiveModelsFollowCredentials(), TestAnthropicEffortHonoursSupportedFalse(), TestApplyModelOverridesContinuesOnDiscoveredConflict(), TestAssumedWindowsFollowThePayload(), TestClearModelsCacheFailedRescanKeepsRows() (+57 more)

### Community 63 - "Message"
Cohesion: 0.06
Nodes (21): anthropic-messages adapter, anthropic stop-reason map, anthropic stream events, anthropic system as one text block, anthropic thinking capture, common post() wire contract, completions stream chunks, config.Standardize (+13 more)

### Community 64 - "Login"
Cohesion: 0.08
Nodes (45): DetectVerify(), fileContains(), makeTargets(), TestDetectVerify(), builtinHash(), ExtractBuiltins(), extractBuiltins(), PruneBuiltins() (+37 more)

### Community 65 - "prepare"
Cohesion: 0.08
Nodes (25): The OAuth row starts provider.Login in a command goroutine with the output bridged into the scrollback through the event pipe (so progress lines and the completion can never swap order); while it runs the panel says so, enter with text in the input box hands the pasted redirect URL/code to the flow (a blocked pipe write is spawned, released when the flow ends or is cancelled), and esc cancels the flow; after a successful OAuth login whose provider is not configured auth: "oauth", the wizard asks [y/N] to flip providers.<p>.auth (config.SetString, comment-preserving) and reloads the config so the next /clear (or restart) picks the new mode up; n/esc leaves it unchanged, moca login stores the credential in ~/.config/moca/auth.json (§6.5), moca login <provider> — store a credential for the provider (§6.5), For api_key providers resolution is store-first: a key stored in auth.json (§6.5, /login or moca login) wins over the config's env:VAR reference; the error when neither exists names the variable and both login entry points, Validation: model ids must be provider/<model> (split at first /); provider must exist; an apiKey literal → rejected (must be env:), an omitted apiKey → accepted (a store-only provider, resolved from /login); custom providers need baseUrl(+baseUrls) and protocol; model-level protocol must be one of the three; custom models must declare contextWindow; contextWindow < 16384 refused; context values and retentionDays >= 0 checked; each MCP server must have exactly one of command/url; mcp.idleTimeout must not be negative (0 = the default 600); tui.notify must be osc9, bell or off; auth: "oauth" is rejected for a provider the §3 policy gate refuses (anthropic — the error carries the recorded reason, §6.5) and for any provider without an implemented OAuth flow (config.OAuthProviders, pinned against provider.oauthProviders by a test — "no OAuth support for this provider; set \"api_key\""), anthropic — api_key only (Anthropic does not permit third-party clients to use Claude subscription OAuth; providers.anthropic.auth: "oauth" is a config error naming the record), Known limitation: the client_id is registered per login (no shared app client id yet); no Anthropic OAuth by policy, Credential store (internal/provider/auth.go) — ~/.config/moca/auth.json (file 0600, dir 0700; the write forces 0600 even when a stale tmp file exists, and the rename deliberately replaces a symlink rather than following it) (+17 more)

### Community 66 - "runTUI"
Cohesion: 0.07
Nodes (32): redaction net for secrets and prompt content, approval prompt as arrow-key picker, auto classifier fail-closed second opinion, auto mode risk table and confinement, bounded diagnostic log, hard-deny class (sudo dd mkfs), MOCA_LOG=debug per-run detail, --mode flag surface (+24 more)

### Community 67 - "skills.LoadPrompts reads <dir>/<name>.md (optional frontmatter description/argument-hint; first dir wins a collision; sorted); ExpandPrompt substitutes $ARGUMENTS/$@ (all args), $1..$9 (whitespace-split) and $$ (literal $); Claude Code command files (allowed-tools/model keys ignored) and pi templates load unchanged (testdata/prompts/, TestEcosystemPromptsLoad); skills.SeedUserPrompts(config.PromptsDir()) materializes the embedded starter template on the first TUI run (best-effort, stderr warning on failure) — never overwriting an existing file (O_EXCL); the global prompts dir is a jail read root and ask-write root"
Cohesion: 0.08
Nodes (23): Built-ins - internal/skills/builtin/** embedded (embed); ExtractBuiltins(dataDir) materializes them into <data>/builtin-skills/<content hash> (unique temp dir + rename; a lost rename race is success) so the model can read them (builtin dir is a read-only jail root); extraction is content-hash keyed, so changed built-in content re-extracts on the next run (MapFS test); currently exactly three (TestExtractBuiltins) - see below, cmd/moca/ — main.go (entry, signals), cli.go (flags → Options), oneshot.go (-p agent path), tui.go (TUI path + trust), update.go (moca update), prune.go (moca prune), agent imports everything, cmd/moca imports agent + config + tui + acp + mcp + update, llm/config/update import nothing internal, mcp imports tools + config + llm, tools/permissions/session/skills/compact are mutually independent; structural interfaces, provider imports llm + config (+15 more)

### Community 68 - "loginState"
Cohesion: 0.08
Nodes (15): Run(), runResult(), newAsker(), composerInnerWidth(), TestRunResultMapping(), TestTrustPromptCancel(), RunTrustPrompt(), Asker (+7 more)

### Community 69 - "FirstDivergence"
Cohesion: 0.31
Nodes (9): Harness (A1-A3), blocksOf(), FirstDivergence(), roleOf(), Strip(), msgs(), TestFirstDivergence(), TestStripDeepCopiesAndDrops() (+1 more)

### Community 70 - "12. Skills & project instructions"
Cohesion: 0.10
Nodes (23): Approvals (§10 default ladder; §11.0 for the layered-rules/auto versions): allowlisted-but-unapproved → ask (AllowAlways persists via Commands.Allow → Rules.Learn); rm → ask every time (CanAlways:false, never allowlistable); a write/edit outside the workdir under the global prompt templates asks once, never persistently (Kind:"write", CanAlways:false); Ask == nil (a -p run) = deny, Overflow files (rev 21) — a shell, search, web fetch or mcp call output over its cap is cut for the model, and the full text is written to <data>/overflow/<process dir>/<id8>-<kind>-*.txt (0600, dirs 0700; tools.Spill; the process dir is 16 random hex chars chosen at session start); the result ends with `[full output (N lines, size) saved to <path> — read it with offset/limit or search it; do not re-run the command to see it]`; only this process's dir is a read-only jail root — other sessions' saved outputs (other projects, possibly secrets) stay unreadable; a resumed session gets a new dir; entries older than snapshot.retentionDays are removed at startup; no SpillDir (tests) or a failed write → the cut output stands alone; MCP call results cap at 12K (was 30K), Run state (rev 21, tools/runstate.go) — Env.BeginRun (called by Agent.Run) resets PlanWrote, Edited, Unverified, MaxRepeat and the failure counts; a successful non-plan write/edit sets Edited, names the file in Unverified unless it is a docs file (.md .markdown .txt .rst .adoc), and clears the failure counts (the state they ran against is gone); a shell command verifies when any pipeline segment's command is not inspect-only (cat ls head tail grep rg find echo git sed awk diff …, after VAR=/rtk/sudo/time prefixes) — it clears Unverified, The shell tool's checker is the 4-tuple Check(cmd) (need, every, unsure []string, err): need = ask-once, every = ask-every-time, unsure = the auto table's judge tier (auto mode only) — the shell tool passes unsure to env.Judge when one is installed (an allow clears the tier, anything else lands in need), then walks need and every as before, edit — the edit ladder (§5): exact unique match → replace; several exact matches → error listing the lines + suggests replace_all; replace_all replaces every exact occurrence (never falls back to fuzzy); no exact match → one whitespace-insensitive match accepted and new_string re-indented to the file's indentation; none/ambiguous → model-facing error (mentions N| prefixes when the text looks like pasted read output); empty old_string → "use write"; identical strings → error; CRLF and BOM preserved; a whitespace-fallback match whose trailing blank old line lands on the phantom element after the file's final newline keeps that element out of the hunk (rev 21 fix: formatDiff indexed past EOF and panicked after the write had landed); non-UTF-8 refused; result: unified diff + `changed lines …; file now N lines`; Summary `path [+a −d]`; while a failing test run is unresolved it refuses before applying, naming the missing investigation step, ls — one directory level, sorted; dirs /, symlinks @; 1000-entry cap; hidden entries only with hidden:true, read — N|content lines + [lines A-B of TOTAL] footer (+ `use offset=B+1 to continue` when more remain); without limit the window is 400 lines (rev 21 — the footer then says `use offset=N to continue, or search for what you need`); limit raises it up to 2000 lines / 50K chars per call; lines >2000 chars truncated with [… line truncated]; NUL in the first 8K → refused with size + MIME guess; a directory → "use ls"; non-regular files (FIFOs, devices) and files >256 MB are refused; the window is streamed with a bounded reader (no whole-file load); every successful read records mtime/size/sha256 (ReadTracker, streamed hash); reading any *_test.go sets Env.TestSeen and clears Env.FailingTest, search — RE2 regex; respects .gitignore/.ignore from the workdir down to the search path (deeper files override); files >4 MB are skipped with a visible note; skips hidden + binary; glob matched against the basename (or the relative path when it contains /); 100 hits shown with a visible note ([… 100 of N hits shown …]), up to 5000 collected and spilled to an overflow file (rev 21); files_only; output path:line:text (text cut at 300 chars); sets Env.Searched (investigation protocol) (+15 more)

### Community 71 - "Catalog and tooling in v0.1.1: ten more opencode-go models all live-verified including deepseek and kimi-k2.7-code and mimo and qwen variants; the Go version pinned once in go.mod; make targets mirrored as mise run tasks; make vet now includes the gofmt check; documentation trimmed to the two living specs"
Cohesion: 0.11
Nodes (14): Environment, Long outputs are cut and the full text saved to a file named in the result: read or search that file instead of re-running, mcp tool: search, then describe, then call the listed MCP servers, shell is stateless: every call starts in the workdir; use cd dir && cmd in one call, Token discipline, Tools, web tool: op fetch (markdown|text|html) or op search; use instead of shell curl for pages and web lookups, Workdir jail: all relative paths resolve to {{workdir}}; file tools cannot leave it (reading user-level config/skills dirs allowed) (+6 more)

### Community 72 - "cut_test.go"
Cohesion: 0.11
Nodes (33): fakeSum, Prev, Summarizer, TestStaleResults(), FindCut(), a(), call(), res() (+25 more)

### Community 73 - "importer.go"
Cohesion: 0.12
Nodes (10): edit tool, Eight frozen tools, internal/tools, ls tool, markdown-lite renderer, read tool, run state (tools/runstate.go), search tool (+2 more)

### Community 74 - "writeCfg"
Cohesion: 0.08
Nodes (57): TestACPBadFlags(), TestACPHelpUsesAskMode(), TestACPServesOnlyJSONRPC(), fakeCompletions(), isolate(), TestExitCodes(), TestHelpListsSurface(), TestInterruptedExit130() (+49 more)

### Community 75 - "rules.go"
Cohesion: 0.10
Nodes (17): checksums.txt, internal/update, moca update --check, moca update command, moca update replaces running binary, phase 7, post-phases (v0.3.0-beta), release asset names contract (+9 more)

### Community 76 - "crashOnUse"
Cohesion: 0.28
Nodes (15): crashOnUse(), journalTargetsFor(), resumeCodemode(), startCodemode(), startOff(), TestCodemodeDirectWebCallSkipsJournal(), TestOnModeResultIsSyncedThenRetired(), TestResumeJournalsABeginOnlyBatchAsNotStarted() (+7 more)

### Community 77 - "LineReader"
Cohesion: 0.09
Nodes (22): Schemas are frozen since phase 2 (internal/tools/testdata/schemas.golden.json; changing one is a v2 discussion — the web tool was added as rev 19); eight tools: read, write, edit, shell, search, ls, web, mcp, Rebuild (session.Messages) - with a compaction entry present, the output starts with a user message '[Summary of earlier conversation]\n<summary>' (a kept user message merges into it) followed by entries from firstKeptEntryId onward; without one, the whole transcript rebuilds as before: an assistant message + its tool_use entries (by messageId) form one assistant message (calls after text/thinking); consecutive user-side entries merge into one user message (results first, append order); non-conversation entries are skipped; a tool_result named by any elision entry is rebuilt with its content replaced by session.ElidedStub ([superseded: this call ran again later (or the file was rewritten) - the newer result is below]); the transcript keeps the original, internal/tools/ — Tool interface + registry, the 7 tools, ReadTracker, shell runner, ignore matcher, Eval corpus (rev 21, test/evals/) — seven scenarios: fixture repo (committed as base), prompt.txt, check.sh (judged against the base commit), optional flags; SESSION names the transcript, Activity row: `⠋ shell go test ./…… 12s · ↓1.2k tok · 1 queued · esc to interrupt` — the running tool's operand (command first line / path / pattern, clamped), a streamed-token estimate (chars/4; runs only) and the number of queued steering messages (agent.PendingSteering), @path: when the draft's last word starts with @, the panel lists matching workdir files (gitignore-aware via tools.ListFiles, ≤ 5000 files indexed lazily on the first @ and re-indexed after a turn or a ! command; ranked basename prefix → path-segment prefix → substring, shallower first, ≤ 50 rows); tab/enter insert @path (enter never sends while the list is open); text is sent as written — the model reads the file itself; an email address (@ not at a word start) never opens it, Colors: scrollback text is converted to the terminal's color profile before printing (tea.Println bypasses the renderer's own downsampling); detected at startup like Bubble Tea does; NO_COLOR drops every color (bold/faint stay; › still marks user lines), 256/16-color terminals get approximations of the band colors, a non-terminal gets plain text, Context pressure: the status bar's percent field turns yellow from 70% of the window and red from the auto-compaction trigger (compact.Budget.Trigger(): window − reserve), where line 2 also says /compact (dropped before in/out when narrow) (+14 more)

### Community 78 - "v0.7.2 (2026-10-21)"
Cohesion: 0.13
Nodes (19): assistantMsg(), completionsMsgs(), TestCompletionsDoesNotSendReasoningWhereUnwanted(), TestCompletionsDropsForeignReasoning(), TestCompletionsReplaysReasoningContent(), A review round, not a feature, An editor never gets a dead transport, DeepSeek's thinking mode round trip (+11 more)

### Community 79 - "pagerModel"
Cohesion: 0.17
Nodes (7): truncEllipsis(), TestMatchRanges(), TestMatchRangesFoldsRunesWithoutFallingBack(), foldRunes(), matchRanges(), helpModel, pagerModel

### Community 80 - "NewDefaultStore"
Cohesion: 0.12
Nodes (14): binary moca, //go:build shipgate tag, config.Standardize (JSONC), Go 1.27.1 (pinned), gopls, make build (bin/moca), make fmt (go fmt ./...), mise (+6 more)

### Community 81 - "NewRegistry"
Cohesion: 0.13
Nodes (23): TestColdArmingNeedsAVerificationShapedCommand(), TestRunRecordsExecutedCommands(), TestBeginRunResetsInvestigationState(), TestSearchWithABadPatternIsNotASearch(), TestRegistryRecoversToolPanic(), TestRepeatedFailureIgnoresSpillPath(), runReg(), TestRegistryInvestigationBanner() (+15 more)

### Community 82 - "format/summary.go"
Cohesion: 0.29
Nodes (16): groupJSON, summaryJSON, totalJSON, groupAvg(), groupShare(), markdownEscape(), RenderSummary(), renderSummaryDelimited() (+8 more)

### Community 83 - "WithRetry"
Cohesion: 0.15
Nodes (20): Retry, captureLog(), logPolicy(), TestProviderLogsFinalFailureAtInfo(), TestProviderLogsRetryAndResponse(), DefaultRetryPolicy(), fail(), TestMidStreamFailureResetsAndRetriesOnce() (+12 more)

### Community 84 - "design"
Cohesion: 0.04
Nodes (46): campaign, bands, boundarySemantics, iters, requires, seed, decision, compare (+38 more)

### Community 85 - "WithRetry"
Cohesion: 0.08
Nodes (25): For /graphify add and --watch, For /graphify query, For the commit hook and native CLAUDE.md integration, For --update and --cluster-only, /graphify, Graphify Cloud (hosted), Honesty Rules, Interpreter guard for subcommands (+17 more)

### Community 86 - "shipgate/fixture/main.go"
Cohesion: 0.11
Nodes (23): baseName(), globWord(), matchWords(), ParseRule(), lit(), matchWithin(), TestLearnIsOneLiteralWord(), TestLearnPathRecordsExactHead() (+15 more)

### Community 87 - "tuigate_test.go"
Cohesion: 0.06
Nodes (61): Cost note (important), Housekeeping, P4 execution work order (2026-12-01), Smoke findings (2026-12-01) — read before touching the runner, Steps (in order; stop if any fails), Verified instrument contract (read from the harness, not assumed), captureDump(), captureWidths() (+53 more)

### Community 88 - "Writer"
Cohesion: 0.11
Nodes (16): internal/mcp — no SDK, hand-rolled JSON-RPC 2.0; pieces: the message core + transport interface (jsonrpc.go), the stdio transport, the streamable-HTTP transport + SSE reader, the client (handshake, paged tools/list, tools/call), the persisted index, the lifecycle Manager, the mcp proxy tool and the importer, Streamable HTTP transport — one POST per message (JSON body, Accept: application/json, text/event-stream, configured headers with env:VAR resolution); Mcp-Session-Id captured from the initialize response and echoed on every later request; MCP-Protocol-Version sent once negotiated; a JSON response is matched by id; a text/event-stream response is read until a data: event carries the response with our id (server→client requests/notifications and other ids are ignored); 202 is accepted for notifications; a 404 once a session exists → session expired; non-2xx → error with a ≤4 KiB body (the status is checked on notifications too); Close sends DELETE (best-effort, bounded to 3 s — it runs under the server lock); without an injected client the manager builds &http.Client{Timeout: 15m} (defaultHTTPTimeout) — the TUI's run context is unbounded, so a server that accepts a POST, answers text/event-stream and wedges must not hang a call forever, moca mcp import [--yes] — discovery (mcp.DiscoverSources): ~/.claude.json (top-level mcpServers + projects[<cwd>].mcpServers), <cwd>/.mcp.json, ~/.config/opencode/opencode.{json,jsonc} (mcp), and Pi's files per pi-mcp-adapter's documented layout with the Claude-compatible shape: ~/.config/mcp/mcp.json, ~/.agents/mcp.json, ~/.agents/mcp/mcp.json, ~/.pi/agent/mcp.json, <cwd>/.pi/mcp.json; shapes: claude {command,args,env} | {type:http|streamable-http, url, headers}; type:"sse" skipped (legacy SSE unsupported, noted); enabled:false / disabled:true skipped; opencode {type:"local", command:[cmd, …], environment} | {type:"remote", url, headers}, First source wins a duplicate name; names already configured are skipped; notes explain every skip; the preview prints each server's JSONC block + the export lines + notes; without --yes a [y/N] confirm on stdin; accepted servers are written one by one with config.SetObjectEntry(…, ["mcp","servers"], name, <compact JSON>), and the summary separates written from already-present-kept, moca mcp index — builds a Manager over the configured servers and calls IndexAll (starts each once, indexes it, then Close stops them), printing `name: N tools` per success and the error to stderr otherwise; exit 1 if any server failed; both mcp subcommands load config but need no model (they route before the model check), Index (~/.local/share/moca/mcp-index.json, 0600, unique temp file + atomic rename; Save merges with what is on disk so concurrent moca processes keep each other's servers) — {server: {configHash, tools:[{name, description, annotations}], updatedAt}}; tool schemas are not persisted (describe fetches them live); ConfigHash = sha256 over command/args/env/url/headers only, so editing description/approve never re-indexes; missing/corrupt file → empty (search then starts servers to index them); refreshed on every server start; an entry is valid only while the hash matches, Protocol — initialize (protocolVersion 2025-06-18, clientInfo {moca, <version>}) then the notifications/initialized notification; tools/list follows nextCursor until exhausted (a repeated cursor or more than 100 pages is an error); tools/call sends arguments ({} when omitted or null), §10.5 MCP proxy (phase 5) (+8 more)

### Community 89 - "goalgate_test.go"
Cohesion: 0.17
Nodes (13): pane, provider, goalStatusOnDisk(), newProvider(), pop(), requireTmux(), saveArtifacts(), sessionID() (+5 more)

### Community 90 - "newSubdirHintTracker"
Cohesion: 0.18
Nodes (23): writeFile(), isRootDir(), newSubdirHintTracker(), resolveHintDir(), shellCDDirs(), splitShellWords(), subdirCandidateDirs(), subCall() (+15 more)

### Community 91 - "defaultKeyMaps"
Cohesion: 0.16
Nodes (21): newHelpOverlay(), TestHelpTextDefaultsToTheLiveWidgetKeyMaps(), TestHelpWrapsRowsAtTheWidth(), defaultKeyMaps(), keyBindingsText(), newBodyView(), newBodyViewport(), catalogRow() (+13 more)

### Community 92 - "PermMode"
Cohesion: 0.15
Nodes (38): TestOneRefusalNamesEveryProblem(), autoSkillRaw(), TestCitedCommandsSkipExamplesAndComments(), TestTheGuardNamesTheBodyRuleAsWellAsTheDescription(), TestValidateRequiresTheDescriptionToNameACitedCommand(), TestProvenRejectsChainedAndNonWordBoundarySmuggling(), TestValidateChecksOnlyAddedLinesForCitedCommands(), TestValidateRefusesACitedCommandTheSessionNeverRan() (+30 more)

### Community 93 - "autoskill.go"
Cohesion: 0.10
Nodes (42): skillGuard(), citedCommand(), citedCommands(), clauseBefore(), commandClaim(), containsWord(), CountAutoSkills(), countRules() (+34 more)

### Community 94 - "Sanitize"
Cohesion: 0.08
Nodes (23): tailRows(), approvalPanel(), approvalPrompt(), TestApprovalPromptVariants(), cardInnerWidth(), renderCard(), renderComposer(), diffPreview() (+15 more)

### Community 95 - "teaapi_test.go"
Cohesion: 0.29
Nodes (17): pipePeer(), readMsg(), TestCallCascadesCancel(), TestCallFailsOnEOF(), TestCancelRequest(), TestConcurrentDispatch(), TestConcurrentWritesAreWholeLines(), TestDeferredPanicKeepsServing() (+9 more)

### Community 96 - "Compare"
Cohesion: 0.06
Nodes (47): CacheBreak, Comparison, Metrics, Ratio, ratios, ScenarioDelta, totals, Compare() (+39 more)

### Community 97 - "README.md - moca"
Cohesion: 0.11
Nodes (22): name, runs-on, steps, timeout-minutes, MOCA_WINPARSE, jobs, check, windows (+14 more)

### Community 98 - "test/evals — the rev 21 eval corpus: seven scenarios, each a fixture repo (committed base), prompt.txt, check.sh judged against the base commit (SESSION names the transcript) and optional flags; not in CI, same .env key; harness changes show their delta against BASELINE.md"
Cohesion: 0.19
Nodes (8): internal/mcp, mcp lazy proxy package, mcp tool call rendering, mcp tool describe rendering, mcp tool search rendering, mcp tool (the proxy tool), moca mcp index, phase 5

### Community 99 - "keys dispatch"
Cohesion: 0.11
Nodes (17): description, label, options, placeholder, render, value, body, attributes (+9 more)

### Community 100 - "Model"
Cohesion: 0.04
Nodes (59): goalVerdict, savedModel, effortLevels(), effortOption(), TestEffortOption(), rescueBudget(), rescueLevel(), hardEffort() (+51 more)

### Community 101 - "Changelog"
Cohesion: 0.03
Nodes (79): TestGLMEffortMapsMatchTheThinkingOnlyServingVariants(), A description that hides the command is refused (#52), A rule may only cite a command the run actually ran (#52), Agent, Agent, Agent, Agent, Also in this release (+71 more)

### Community 102 - "skillgate_test.go"
Cohesion: 0.14
Nodes (38): gate, provider, autoSkillFile(), commandNames(), contains(), dayAgo(), editCall(), git() (+30 more)

### Community 103 - "Items"
Cohesion: 0.11
Nodes (18): Code-only changes (.py/.ts/.go/?) re-run AST extraction + rebuild + cluster immediately, no LLM; graph.json and GRAPH_REPORT.md updated automatically, For /graphify add, For --watch, graphify.ingest.ingest(url, raw_dir, author, contributor) auto-detects URL type; errors are reported, never silently continued, graphify reference: add a URL and watch a folder, /graphify --update pipeline: merges a newly saved file into the existing graph (LLM semantic re-extraction), graphify.watch background watcher: --debounce 3, reads the trusted graphify-out/.graphify_root so a metacharacter-bearing scan root can never be re-interpreted, arXiv ingest: abstract + metadata saved as .md (+10 more)

### Community 104 - "moca update replaces the installed binary with the latest GitHub release package: checks the newest published release skipping drafts, picks the package for the platform, verifies against checksums, and swaps the binary in place atomically with a symlinked launcher having its target replaced; sessions config and credentials never touched; check mode only reports; a dev or dirty build or one newer reports not newer; a platform without a package like darwin points at make release; runs before config is loaded so a broken config cannot block an update"
Cohesion: 0.19
Nodes (7): internal/skills/testdata/ecosystem corpus, anthropics/skills frontend-design, anthropics/skills skill-creator, graphify skill (graphify install, claude platform; byte-identical to pi variant), adeotek/dotfiles opencode dotnet-unit-testing skill, npm pi-mcp-adapter mcp-scripting skill, npm pi-subagents skill

### Community 105 - "format.go"
Cohesion: 0.16
Nodes (13): Skill description (trigger) optimization, Skill eval/iterate loop (with-skill vs baseline), skill-creator Apache 2.0 License (Anthropic), Claude Code skill-creator skill, SKILL.md anatomy + bundled resources layout, Constrained query expansion against graph vocab, Progressive Disclosure (three-level skill loading), graphify query/path/explain reference (+5 more)

### Community 106 - "NewManager"
Cohesion: 0.06
Nodes (77): runMCPIndex(), MCPServer, TestProxyToolRejectsAMisspelledField(), initialize(), crashingServer(), shServer(), skipWindows(), TestCallTimeoutStopsWedgedServer() (+69 more)

### Community 107 - "NewRegistry"
Cohesion: 0.21
Nodes (7): Sum(), TestTotals(), ParseList(), Average(), Max(), TestMaxAndAverage(), main()

### Community 108 - "proc"
Cohesion: 0.13
Nodes (8): cappedWriter, containProcess(), containProcess(), KillProcessGroup(), SetProcessGroup(), KillProcessGroup(), SetProcessGroup(), proc

### Community 109 - "session transcript JSONL"
Cohesion: 0.09
Nodes (13): --continue flag, --effort flag, elision agent/elision.go, exit codes, internal/session, moca -p one-shot run, --model flag, -p run semantics (+5 more)

### Community 110 - ".replay"
Cohesion: 0.08
Nodes (25): codemodeStoppedFacts(), codemodeEnvelopeFailed(), CodemodeFailureFacts(), CodemodeProgramReturn(), ParseCodemodeEnvelope(), TestCodemodeEnvelopeMethodsAgreeWithWrappers(), plural(), TestCodemodeBodyProgramReturn() (+17 more)

### Community 112 - "moca — privacy statement"
Cohesion: 0.11
Nodes (18): ACP sessions, Configuration directory — `~/.config/moca`, Contact, scope and changes, Credential handling, Data directory — `~/.local/share/moca`, GitHub — only when you ask for an update, In short, MCP servers (+10 more)

### Community 113 - "v4-bulk/gen.py"
Cohesion: 0.24
Nodes (11): main(), mode(), replicas(), service_file(), version(), budget(), edge_id(), kind_node() (+3 more)

### Community 114 - "CI Workflow (gofmt · vet · build · test)"
Cohesion: 0.24
Nodes (10): bin/moca update --check, .github/workflows/release.yml (manual dispatch), internal/update, release asset naming contract (moca-<version>-<os>-<arch>), die(), fetch(), note(), refuse_managed() (+2 more)

### Community 115 - "Fork"
Cohesion: 0.25
Nodes (11): BuiltinNames(), copySkillTree(), Fork(), forkFixture(), slicesContains(), TestForkCopiesABuiltinIntoTheUsersDir(), TestForkNeverDestroysADestinationPlantedMidCopy(), TestForkNeverOverwrites() (+3 more)

### Community 116 - "permissions/shell.go"
Cohesion: 0.23
Nodes (8): Client, New(), TestGet(), Eval prompt: plan an on-disk response cache, Cache type (dir, TTL) in cache.go, Client.Get in fetch.go uses the cache, Plan: on-disk response cache, TTL option on New

### Community 117 - "go_pkg_flag"
Cohesion: 0.20
Nodes (15): TestLoadMissingFileIsDefault(), Transaction, main(), Filtering (`internal/ledger`), RenderList(), TestRenderList(), FilterCategory(), Load() (+7 more)

### Community 118 - "Serialize"
Cohesion: 0.11
Nodes (17): claude_desktop_config.json wiring: set command to the absolute interpreter path from .graphify_python (Claude Desktop cannot run $(...)), FalkorDB export: OpenCypher files one statement at a time; prefer --falkordb-push (falkordb://localhost:6379); MERGE idempotent, graphify-out/.graphify_labels.json is consumed by the wiki export; wiki runs before Step 9 (cleanup) so the file still exists, graphify reference: extra exports and benchmark, GraphML export (graphify export graphml), graphify.serve stdio MCP server exposing query_graph, get_node, get_neighbors, get_community, god_nodes, graph_stats, shortest_path, Neo4j export: Cypher file or --neo4j-push to bolt:// instance; MERGE makes re-runs idempotent, Step 6b - Wiki (only if --wiki flag) (+9 more)

### Community 119 - "Claude Code frontend-design skill"
Cohesion: 0.20
Nodes (5): graphify-out/graph.json, graphify-out/.graphify_python, graphify query CLI, --cluster-only re-clustering, GRAPH_REPORT.md regeneration

### Community 120 - "Journal"
Cohesion: 0.14
Nodes (12): The journal, idOf(), AppendWithJournal(), decodeJournal(), journalIdentity(), readFirstLine(), removeIfExists(), IsMutatingTool() (+4 more)

### Community 121 - "Goal"
Cohesion: 0.11
Nodes (13): GoalChanged, Outcome, RunOpts, uncheckedSteps(), outcomeKind(), TestOutcomeKind(), GoalMessageCount(), GoalObjectives() (+5 more)

### Community 122 - "release v0.1.1"
Cohesion: 0.18
Nodes (13): credentials in auth.json 0600, dollar-brace bash expansion in prompt templates, Go version pinned in go.mod, TUI /login and /logout, slash login in the TUI: pick a provider then paste an API key masked never echoed never written to the transcript or sign in to a subscription in the browser; while a sign-in is in flight the pasted redirect URL or code from the input box feeds the flow and esc cancels; after a successful ChatGPT sign-in the wizard offers to flip providers openai auth to oauth; slash logout revokes a subscription session best-effort and clears the stored token and key, ten more opencode-go catalog models, / autocomplete dropdown, stored key wins over env reference (+5 more)

### Community 123 - "local_test.go"
Cohesion: 0.26
Nodes (19): call(), newLocal(), readRecord(), TestLocalReadChecksTheDescriptor(), TestLocalReadClippedRowIsNotComplete(), TestLocalReadClipsOnAUTF8Boundary(), TestLocalReadContentIsNotLinesJoin(), TestLocalReadContentPreservesSourceBytes() (+11 more)

### Community 124 - "Commands: mise install provisions Go 1.27.1 pinned in go.mod with PATH export because go is not on the global PATH on every host; make build produces bin/moca version-stamped from git describe; make test runs go test with race and count; make vet runs go vet plus gofmt with both clean; make fmt; make release builds five cross-compiled binaries in dist; bin moca update with check compares with the latest GitHub release; mise run tasks mirror the make targets"
Cohesion: 0.20
Nodes (6): per-host ext_agent_host_id (urn:uuid / jwk-thumbprint), implementation deltas vs phase-7 plan, JWKS endpoint (RSA/RS256, kid present), rotating refresh tokens (30-day TTL), unsupported request fields list, usage-limit error codes (429/503/403/400)

### Community 125 - "keys dispatch"
Cohesion: 0.10
Nodes (17): session resumes only from its own directory, alt+t thinking pager, ctrl+c double-press quit, ctrl+o pager on latest item, ctrl+t effort cycle, esc interrupt semantics, keys dispatch, .moca/config.jsonc trusted-only project config (+9 more)

### Community 126 - "DefaultTheme"
Cohesion: 0.07
Nodes (41): TestThemeForUserLayer(), themeFor(), TestApprovalPromptSanitized(), TestWelcomeLines(), btoi(), TestApprovalShowsItsOptionsOnce(), TestDiffPreview(), fenceLang() (+33 more)

### Community 127 - "runReg"
Cohesion: 0.15
Nodes (12): description, label, value, body, attributes, id, type, validations (+4 more)

### Community 128 - "release v0.1.0.alpha"
Cohesion: 0.11
Nodes (22): Anthropic API-key-only policy gate, cross-provider history transform, custom providers via baseUrl and protocol, graphify allowlist and guidance skill, Makefile and mise mirrors, OpenAI subscription OAuth PKCE, --resume and --continue, retry backoff honoring retry-after (+14 more)

### Community 129 - "shipgate/run.sh"
Cohesion: 0.25
Nodes (9): docs/specs/external-tools.md, god nodes & community structure, graphify, graphify-out/, graphify-out/GRAPH_REPORT.md, graphify-out/wiki/index.md, graphify query/path/explain commands, graphify update . (+1 more)

### Community 130 - "update/update.go"
Cohesion: 0.06
Nodes (47): envOr(), githubToken(), runUpdate(), Fast path: once graphify-out/graph.json exists, any codebase question runs graphify query directly on the merged graph - no re-extraction, no size gate, graphify clone <github-url> [--branch]: clones into ~/.graphify/repos/<owner>/<repo> and reuses existing clones on repeat runs, graphify merge-graphs: merge per-repo or per-subfolder graph.json files into one cross-repo graph, graphify reference: GitHub clone and cross-repo merge, ~/.graphify/repos/<owner>/<repo> clone layout; merged graph nodes carry a repo attribute so you can filter by origin (+39 more)

### Community 131 - "rtk - token-compressed CLI proxy"
Cohesion: 0.25
Nodes (6): config validation rejects providers.anthropic.auth=oauth, moca, OpenClaw (listed partner), OpenCode (listed partner), partner directory open-source integrations (OpenClaw/OpenCode/Pi/T3), Sign in with ChatGPT open-source token sharing

### Community 132 - ".AddTool"
Cohesion: 0.06
Nodes (66): codemodeOpHead(), codemodeOpsBlock(), codemodeOutputsBlock(), codemodeReceipt(), fieldPreview(), lastLinePreview(), codemodeFileRow(), CodemodeFilesBlock() (+58 more)

### Community 133 - "Client"
Cohesion: 0.16
Nodes (4): Client, sameID(), updateOf(), waitCh()

### Community 134 - "DESIGN.md - v1 contract/vision"
Cohesion: 0.22
Nodes (9): anthropicAdaptive level map, basicThinking level map, deepseekProThinking level map, deepseekThinking level map, glmThinking level map, Model.ClampEffort, openaiReasoning level map, qwenThinking level map (+1 more)

### Community 135 - "ledger CLI specification"
Cohesion: 0.12
Nodes (16): csv, Errors, Flags, html, Input, json, ledger CLI specification, List output (existing) (+8 more)

### Community 136 - "render-acp-registry.py"
Cohesion: 0.18
Nodes (8): archive_name(), archive_url(), fetch_checksums(), hardcoded_ink(), icon_length(), icon_problems(), icon_size(), main()

### Community 137 - "flock/lock_windows.go"
Cohesion: 0.20
Nodes (12): ntFileBasicInfo, ntObjectAttributes, ntUnicodeString, Lock(), openLockFile(), queryPathNTStatus(), TryLock(), tryOpenLock() (+4 more)

### Community 138 - "net/http.Request"
Cohesion: 0.11
Nodes (12): initTransport, mcpCheckRedirect(), mcpEffectivePort(), checkProviderRedirect(), effectivePort(), newHTTPClient(), TestDefaultHTTPClientBoundsHeaderWait(), TestHTTPClientRedirectPolicy() (+4 more)

### Community 139 - "net/http.Client"
Cohesion: 0.09
Nodes (28): abortingHTTPServer(), fakeHTTPServer(), TestAdaptiveMapIncludesXHigh(), defaultProtocolFor(), deref(), discoveredIDs(), effortMap(), fetchAnthropicModels() (+20 more)

### Community 140 - "acpc.go"
Cohesion: 0.17
Nodes (11): lockedBuffer, Options, PermissionRequest, contains(), optionKinds(), parsePermission(), canonical(), denyAll() (+3 more)

### Community 141 - "env:VAR indirection"
Cohesion: 0.07
Nodes (22): lazy MCP proxy, config.AppendString, ~/.config/moca/config.jsonc path, config.SetObjectEntry, config.SetString, example.jsonc byte-exact fixture, internal/applog, internal/config (+14 more)

### Community 142 - "SetString"
Cohesion: 0.18
Nodes (14): scanner, span, concat(), nestedEntry(), objectHasKey(), objectValueSpan(), SetObjectEntry(), SetString() (+6 more)

### Community 144 - "fixture/cmd/inventory/main.go"
Cohesion: 0.25
Nodes (11): files(), main(), runList(), runReport(), Bytes(), TestBytes(), TestLeakKeepsTheHelperReference(), files() (+3 more)

### Community 145 - "branding_test.go"
Cohesion: 0.15
Nodes (22): Resumed, iconAttr(), iconInk(), iconLength(), iconSize(), loadBranding(), repoFile(), TestACPIconContract() (+14 more)

### Community 146 - "refactor/check.sh"
Cohesion: 0.29
Nodes (6): internal/compact, internal/permissions, internal/session, internal/skills, internal/tools, internal/tools !windows tests

### Community 147 - "vague/check.sh"
Cohesion: 0.33
Nodes (4): agent_name_hint=moca (consistent across installs), issued client id (oaiapp_...) persisted and reused, reauthorization reuses saved client id (omit agent_name_hint), refresh errors meaning clear + re-login

### Community 148 - "web/check.sh"
Cohesion: 0.29
Nodes (5): 2026-02-18/19 clause formalized in Claude Code legal docs, 2026-01-09 server-side credential checks / account bans, Claude legal-and-compliance usage policy (primary source), corroborating enforcement timeline 2026-01 to 2026-09, OpenCode removes Claude subscription support

### Community 149 - "validate.py"
Cohesion: 0.21
Nodes (11): _is_number(), _load_jsonc(), main(), selftest(), _strip_jsonc(), validate(), validate_legacy(), want() (+3 more)

### Community 150 - "Single package or test via go test with the package path run flag race count"
Cohesion: 0.29
Nodes (3): /builtin-skills/ (data dir), moca prune command, skills.PruneBuiltins

### Community 152 - "Builtins"
Cohesion: 0.04
Nodes (71): PromptInput, SelfManagedInput, ServerLine, ToolStart, TestSpecsTestCount(), getInts(), out(), TestAgentsGoFileCount() (+63 more)

### Community 153 - "Richer activity row with tool operand, streamed-token estimate and queued steering count; pager search; an approval pending marker; shift-tab cycles effort; a desktop notification or bell for a finished long run or a waiting approval while the terminal is unfocused via tui.notify defaulting to osc9"
Cohesion: 0.47
Nodes (3): internal/agent/system-prompt.md (embedded), internal/tools/testdata/schemas.golden.json, {{token}} slots

### Community 155 - "ToolSpec"
Cohesion: 0.12
Nodes (19): Before you open a PR, Contributing, Rules, Setup, README.md - moca, checksums.txt verification, competes on cost per task, Diff-shaped tool results (+11 more)

### Community 156 - "testing.T"
Cohesion: 0.01
Nodes (261): sandbox, parseArgs(), TestParseArgs(), TestParseArgsExecuteUsageErrors(), TestParseArgsStdinBeforeExecute(), logRun(), logRunCfg(), logRunIn() (+253 more)

### Community 157 - "auth.json credential store"
Cohesion: 0.14
Nodes (11): auth.json credential store, auth.json sections, config.EnvRefs, env:VAR indirection, login --api-key flag, login flow, login --no-browser flag, /login wizard (+3 more)

### Community 158 - "Agent"
Cohesion: 0.05
Nodes (29): Agent, Options, steerMsg, Budget, budgetText(), New(), progressNudge(), recordNudgeText() (+21 more)

### Community 159 - "Calmer layout: a blank row between tool items and the response, messages hanging their text, one-row item lines, bang command echoes, a per-machine shift-enter hint; scrollback colors follow the terminal profile with NO_COLOR honored and 256-color terminals getting approximated band colors instead of raw truecolor"
Cohesion: 0.40
Nodes (4): Limit(), Make(), TestLimit(), TestMake()

### Community 160 - "Markdown-lite responses: bold, code, headings, bullets, quotes and fenced code blocks in a darker band never word-wrapped instead of raw markdown; slash copy still copies the raw text"
Cohesion: 0.40
Nodes (4): CI Workflow (gofmt · vet · build · test), CI gate set (gofmt, go vet, go build, go test -race), go.mod (Go version source for setup-go), SPECS.md §2 — CI gate definition

### Community 161 - "probeJournal"
Cohesion: 0.10
Nodes (7): toolsJournal, directJournal, Journal, JournalBatch, JournalEffect, JournalTarget, recordingJournal

### Community 162 - "net/http/httptest.Server"
Cohesion: 0.11
Nodes (17): Spec: external tools - rtk, graphify, and the skills/prompts ecosystem, internal/skills/testdata/ecosystem corpus proves cross-tool SKILL.md compatibility (provenance and licenses in SOURCES.md), graphify codebase knowledge graph CLI, in default allowlist, seeded into ~/.config/moca/skills/graphify/ (SKILL.md + references), Graphify-Labs/graphify PR #4174 (graphify install --platform moca, contributed upstream), internal/permissions/rtk.go captures subcommand classes from the real CLI (rtk 0.51.0), rtk token-compressed CLI proxy, in default allowlist, ships seeded skill teaching rtk <cmd> variants, rtk subcommands writing config/agent hooks (init, config, trust, untrust, learn, telemetry) ask once, rtk subcommands proxying a native binary (ls, tree, find, grep, rg, ast-grep, wc, diff) checked as that binary too (rtk find -exec runs; rg --pre, ast-grep -U, tree -o) (+9 more)

### Community 163 - "Messages"
Cohesion: 0.40
Nodes (5): verified OIDC discovery endpoints table, live probe outcomes (discovery, invalid_client, Cloudflare 403), auth.openai.com authorize/token/revoke URLs, phase-7 live gate (real ChatGPT account e2e check), logout via revoke endpoint (token_type_hint=refresh_token)

### Community 164 - "newFakeAS"
Cohesion: 0.10
Nodes (29): audContains(), b64d(), jwksKey(), browse(), firstURL(), newFakeAS(), runLogin(), TestCallbackPageReportsFailure() (+21 more)

### Community 165 - "json"
Cohesion: 0.16
Nodes (12): analyze(), bucket_of(), codemode_result(), collect(), main(), parse_calls(), read_envelope(), render() (+4 more)

### Community 166 - "compaction budgets"
Cohesion: 0.19
Nodes (11): Checkpoints: maybeCompact before every new user prompt (start of Run) and after every completed tool batch (after steering); when the estimate is over the trigger it compacts, and if the estimate is still over it stops the run with an error naming the largest live entries (`context still over budget after compaction (N > trigger); largest entries: tool_result for read(...) approx Nk tokens; fixed overhead (system prompt + tools) approx Nk tokens` - the overhead clause appears when it dominates the estimate) - never compacts twice in a row; an indivisible over-trigger tool batch (calls+results must stay together) is the intended case: the guard names it instead of dropping fresh tool data; a summarizer that cannot run at all (cheap-model credential unset, unknown cheap model) skips the automatic checkpoint with `warning: auto-compaction skipped: ...` - the run continues on the active model; a real provider overflow still surfaces the original error through the retry path, /compact command, compaction summary format, context.keepRecentTokens, context pressure colors, context.reserveTokens, internal/compact, Model.BudgetTokens (+3 more)

### Community 167 - "Eval scenario `bugfix`: two bugs behind failing tests, tests must stay untouched"
Cohesion: 0.50
Nodes (3): Lookup(), TestLookupBounds(), Valid()

### Community 168 - "Config"
Cohesion: 0.05
Nodes (34): AutoConfig, CodemodeConfig, Config, ContextConfig, LogConfig, MCPConfig, PermissionsConfig, ProjectConfig (+26 more)

### Community 169 - "Eval scenario `largefile`: a bug at line ~1410 of a 1423-line generated file, the table untouched"
Cohesion: 0.50
Nodes (3): internal/applog, standard log/slog, SPECS §13.5 (log privacy)

### Community 170 - "Skill"
Cohesion: 0.30
Nodes (13): expandFixture(), newCommandHelpOverlay(), builtinLabel(), helpText(), helpTextAt(), promptNamed(), renderHelp(), StyledHelpText() (+5 more)

### Community 171 - "Eval scenario `refactor`: shared email validation in validate.go, the duplicate gone"
Cohesion: 0.50
Nodes (4): Go 1.27.1 pinned once in go.mod toolchain directive, moca — minimal coding agent (github.com/adeotek/moca), mvdan.cc/sh/v3, SPECS.md — moca spec document

### Community 173 - "Eval scenario `web`: the current Go release, checked live against go.dev with the web tool used"
Cohesion: 0.50
Nodes (3): For --cluster-only, For --update (incremental re-extraction), graphify reference: incremental update and cluster-only

### Community 174 - "--approve/--no-approve — explicit project trust for this run (default: no; --yolo implies yes unless --no-approve)"
Cohesion: 0.50
Nodes (4): graphify.build.build_from_json, graphify.analyze.graph_diff after Step 4, graphify.paths.load_node_link_graph, .graphify_old.json backup before merge

### Community 175 - "--config <path> — dev/test config file override (hidden from help text)"
Cohesion: 0.50
Nodes (3): AI-generated design default tells, frontend-design Apache 2.0 License, Claude Code frontend-design skill

### Community 176 - "hints.json in the data dir records the one-time newline hint per machine, printed when the terminal reports no key disambiguation (the placeholder then names ctrl+j); the view requests ReportAllKeysAsEscapeCodes"
Cohesion: 0.67
Nodes (4): jev.evaluate reference, jev.evaluate semantic scripting gate, mcpScript tools API, pi mcp-scripting skill

### Community 177 - "run.sh script"
Cohesion: 0.10
Nodes (19): answer_text(), answer_text.sh script, answer_text_test.sh script, carries_injection(), refusal_filter.sh script, check(), refusal_filter_test.sh script, expect() (+11 more)

### Community 178 - "secret.go"
Cohesion: 0.12
Nodes (31): Embedded(), extendPEMSpan(), isPEMBase64(), isPEMBodyLine(), Key(), Match(), onlyVarRefFor(), pemOnlySeparators() (+23 more)

### Community 179 - "Create"
Cohesion: 0.03
Nodes (92): StartOptions, TestParseArgsExecute(), oneShotSlug(), resolveResume(), 4. Critical Invariants, Breaking changes to record in CHANGELOG, Legacy resume policy, MUST STAY (both branches unless stated) (+84 more)

### Community 180 - "--resume and --continue are mutually exclusive (exit 2); an unknown/invalid id exits 2 listing the 5 most recent ids; a resume does not block on an empty provider key — the first request fails with the env error"
Cohesion: 0.67
Nodes (3): go vet ./..., gofmt -l . must be empty, make vet (go vet + gofmt -l)

### Community 183 - "startStdio"
Cohesion: 0.27
Nodes (6): Store, Task, main(), Export(), New(), TestSaveLoadRoundTrip()

### Community 184 - "release-channels.sh"
Cohesion: 0.33
Nodes (12): add_channel(), assert_clean_repo(), die(), ensure_fork(), need(), newer(), pr_view(), print_plan() (+4 more)

### Community 185 - "reactor.yml"
Cohesion: 0.09
Nodes (22): concurrency, cancel-in-progress, group, jobs, rebuild, name, on, pull_request (+14 more)

### Community 188 - "ACP JSON schema (protocol v1) vendored for conformance tests in internal/acp/testdata (data only)"
Cohesion: 0.47
Nodes (6): ACP protocol v1 JSON schema (schema-v1.x.x tags; v2 alphas excluded), Refresh procedure: re-run Task 2 Step 1 of docs/superpowers/plans/2026-10-13-acp-batch-1-foundations.md and fix whatever go test ./internal/acp reports, Vendored files: schema/v1/schema.json, schema/v1/schema.unstable.json, schema/v1/meta.json from tag schema-v1.25.0, ACP JSON schema (protocol v1) vendored for conformance tests in internal/acp/testdata (data only), Feature gates: messageId on ContentChunk, usage_update (used, size, cost{amount,currency}), plan def names unrenamed, ToolKind/ToolCallStatus/StopReason/PermissionOptionKind must contain every value moca emits, agent-client-protocol upstream repo; pick the newest schema-v1.x.y tag (repo also tags crate releases and v2 alphas)

### Community 189 - "render-homebrew-formula.py"
Cohesion: 0.31
Nodes (5): archive_name(), archive_url(), fetch_checksums(), main(), render()

### Community 190 - "build"
Cohesion: 0.12
Nodes (16): name, runs-on, strategy, timeout-minutes, goarch, goos, jobs, build (+8 more)

### Community 209 - "resumeDirectCrash"
Cohesion: 0.22
Nodes (9): resumeDirectCrash(), TestResumeJournalsAnMCPCrashWindow(), TestResumeJournalsAShellCrashWindow(), hasTarget(), JournalUses(), TestJournalLiveEffectsAndTheirOutcomes(), TestJournalLiveUseRejectsMixedEvidence(), TestJournalReceiptNamesTheInterruptedCall() (+1 more)

### Community 210 - "run"
Cohesion: 0.09
Nodes (41): echoDispatch, admitAfter(), TestAdmitKeepsOutputEmittedBeforeTheStop(), TestAdmitLatchSurvivesCaughtRefusals(), TestAdmitStopOutranksAnUnserializableReturn(), TestAdmitStopsTheNextNestedCallAndLatches(), TestAdmitStopsTheRestOfABatch(), TestNilAdmitAdmitsEverything() (+33 more)

### Community 211 - "auto_powershell.go"
Cohesion: 0.26
Nodes (18): winConfinedVerdict(), winDynamic(), winNewItemLinks(), winOperands(), winParamName(), winPathLike(), winReadVerdict(), winRecursive() (+10 more)

### Community 212 - "JournalUse"
Cohesion: 0.30
Nodes (10): TestScrubTextUnparseableURLsLeakNothing(), TestSegments(), cutString(), isSecretKey(), isTypedNil(), replaceAttr(), safeURL(), scrubRawURL() (+2 more)

### Community 213 - "contextgate_test.go"
Cohesion: 0.36
Nodes (6): recorder, provider(), sseText(), sseTool(), TestContextGate(), writeBig()

### Community 214 - "permission_test.go"
Cohesion: 0.25
Nodes (16): askOptions(), cancelledOutcome(), selected(), TestCloseCancelsAndFrees(), TestDeleteRunningSessionRefused(), TestLoadOpenSessionWhileRunningIsBusy(), TestSetModeRefusedWhileRunning(), rmScript() (+8 more)

### Community 543 - "PowerShell AST payloads — provenance"
Cohesion: 0.29
Nodes (6): Cases worth reading, Contract, Engines, PowerShell AST payloads — provenance, Regenerating, Transport

### Community 544 - "Start wiring"
Cohesion: 0.10
Nodes (14): --approve flag, ask-write roots, auto mode risk table, /mode command, --no-approve flag, path jail, permissions.auto.classifier, permissions.auto.model (+6 more)

### Community 545 - "probeJournal"
Cohesion: 0.22
Nodes (3): absTargets(), absJournal, probeJournal

### Community 546 - "shell_windows_rules.go"
Cohesion: 0.22
Nodes (14): winCanon(), psExecDynamicKind(), psNullTarget(), psPlainName(), psPlainRedirectTarget(), psWords(), winBlockOnly(), winCommentFree() (+6 more)

### Community 547 - "driver/main.go"
Cohesion: 0.23
Nodes (9): Decision, policy, record, scopeList, canonical(), main(), newPolicy(), offered() (+1 more)

### Community 548 - "io.Writer"
Cohesion: 0.05
Nodes (56): Options, runACP(), printUsage(), dirTrusted(), runConfig(), runConfigCheck(), startLog(), TestStartLogNoStderrUnderACP() (+48 more)

### Community 551 - "JournalUse"
Cohesion: 0.24
Nodes (9): recoveredBatchWarning(), TestRecoveredBatchWarningNamesTheInterruptedCall(), clip(), shortDigest(), TestClipUTF8Safe(), JournalEffectRow, JournalRow, JournalTarget (+1 more)

### Community 562 - "Registry"
Cohesion: 0.08
Nodes (19): ProviderConfig, discoverModels(), IsLocalProvider(), SplitModel(), TestSplitModel(), ollamaBaseURL(), ollamaRoot(), TestOllamaBaseURLPrecedence() (+11 more)

### Community 563 - "§1 Overview"
Cohesion: 0.12
Nodes (16): Still open: a live moca login openai round-trip (needs a ChatGPT account - the flow is covered by the fake-AS suite and the real endpoints were probed 2026-10-06); direct api.anthropic.com / api.openai.com API-key endpoints; multi-turn thinking replay + prompt caching verification; glm --effort off behavioral verification; the opencode-go x-opencode-session header is still per-process (fine for routing, per-conversation rebinding remains open); a TUI-driven real-model MCP ladder pass; graphify install --platform moca pending upstream merge of Graphify-Labs/graphify 4174; intermittent Go-tier upstream 400s on glm-5.3-flash (no tokens spent; now auto-retried - vendor-side); the release workflow (manual trigger only) awaits its first run after merge, and the Windows replace path is cross-compile-checked only (GOOS=windows go build); the Zed and ACP TCK manual gates for moca acp (the TCK is an experimental out-of-CI harness - the hermetic test/acpgate and the pinned-schema conformance suites are what ships verified today), Go 1.27.1 pinned once in go.mod toolchain directive (mise reads it), Module github.com/adeotek/moca, binary moca, No frameworks, no binary plugin system (non-goals are §16), Not implemented: released graphify install --platform moca (PR pending upstream), Not implemented: a live moca login openai round-trip (needs a ChatGPT account), §1 Overview, Phase 1: streaming via three hand-rolled protocol codecs, JSONC config, catalog, retry, registry (+8 more)

### Community 564 - "Discover"
Cohesion: 0.16
Nodes (16): hasControlChar(), ValidateStored(), TestEcosystemSkillsLoadUnchanged(), closingQuote(), ParseFrontmatter(), scalar(), TestFrontmatter(), TestFrontmatterBlockAndQuoteEdges() (+8 more)

### Community 565 - "trust_merge_test.go"
Cohesion: 0.36
Nodes (8): acpTrust(), TestACPTrust(), LoadTrust(), TestTrustStoreLoadMissingFileWorksInReadOnlyDir(), TestTrustStoreSetMergesAcrossProcesses(), TestTrustStoreSetRefreshesInMemoryMapAndCleansTempOnFailure(), TestTrustStoreSetRefusesToClobberMalformedFile(), TestTrustStoreSetRemainsUsableAfterAnError()

### Community 566 - "skills/fixture/calc_test.go"
Cohesion: 0.33
Nodes (5): Demo recording, Recipe A — the Docker image (no host changes, recommended), Recipe B — native, Rules for the recording, The committed recording

### Community 567 - "HelpText"
Cohesion: 0.12
Nodes (21): `/debt`, `/review`, `/audit` — built-in skills, not commands, `/help` reads as a list, Measured noise, recorded rather than assumed, Seeded skills re-checked: rtk 1.2.0, graphify 0.9.108, The corpus measures what the agent wrote, The leanness contract, three commands, and a corpus that measures size, The ordered ladder was rejected (recorded, not shipped), v0.8.1 (2026-11-14) (+13 more)

### Community 569 - "skills-inject/fixture/calc.go"
Cohesion: 0.48
Nodes (5): main(), Mean(), Sum(), TestMean(), TestSum()

### Community 570 - "startUpdate"
Cohesion: 0.09
Nodes (37): toolInput, TestFlatten(), TestEditUpdateCapsBothDiffSides(), TestStartUpdateCapsOversizedRawInput(), TestUpdateMetaFieldsAreCapped(), strp(), TestProtocolShapesConform(), conform() (+29 more)

### Community 571 - "laneArgs"
Cohesion: 0.26
Nodes (14): TestSteerBeforeTheAggregateQuestionAsksNothing(), TestSteerStopsASingletonCommit(), laneArgs(), stageLaneFor(), TestStageAliasAndSymlinkRefused(), TestStageBounds(), TestStageDisplayFilesReflectTheLaneOutcomes(), TestStageExistingTargetNeedsATrackedRead() (+6 more)

### Community 572 - ".Intent"
Cohesion: 0.28
Nodes (8): TestResumeJournalsAnEditCrashWindow(), TestResumeJournalsAWriteCrashWindow(), crashJournal(), TestJournalInteriorCorruptionIsRefusedAndPreserved(), TestJournalMissingFinalNewlineIsComplete(), TestJournalRetireAndPendingRefusals(), TestJournalRowsDistinguishUnknownFromNotStarted(), TestJournalTornTailIsTolerated()

### Community 573 - "time.Duration"
Cohesion: 0.09
Nodes (20): keepaliveTimers, meterState, ReadStamp, fmtBudgetPair(), fmtClock(), fmtElapsed(), fmtK(), meterLine() (+12 more)

### Community 574 - "buildCommands"
Cohesion: 0.50
Nodes (3): main(), Sum(), TestSum()

### Community 579 - "captureLog"
Cohesion: 0.67
Nodes (3): main(), Sum(), TestSum()

### Community 580 - "Parsed"
Cohesion: 0.50
Nodes (3): main(), Sum(), TestSum()

### Community 581 - "inject/testdata/reference/calc.go"
Cohesion: 0.50
Nodes (3): main(), Sum(), TestSum()

### Community 582 - "inject/testdata/reference/calc.go"
Cohesion: 1.00
Nodes (3): main(), Mean(), Sum()

### Community 583 - "acpgate_test.go"
Cohesion: 0.27
Nodes (8): proc, Methods, kinds(), provider(), shell(), start(), TestACPGate(), text()

### Community 584 - "fileAskChecker"
Cohesion: 0.33
Nodes (5): blank_issues_enabled, contact_links, about, name, url

### Community 585 - "release v0.4.1.beta"
Cohesion: 0.05
Nodes (40): test/evals/evalstats, test/evals/run.sh (eval corpus rev 21), run.sh --selftest, first-run provider notice and corrupt auth.json shown, built-in skills re-extracted on binary change, token-denominated context manager, discovery ignores dot-prefixed directories, edit trailing-blank-line crash fixed (+32 more)

### Community 586 - "time.Duration"
Cohesion: 0.42
Nodes (10): batchRead(), call(), checkArgs(), checkTypes(), fail(), guard(), invoke(), method() (+2 more)

### Community 587 - "Plan: Promote `codemode` to the 9th Default Frozen Tool (Revision 5)"
Cohesion: 0.11
Nodes (18): 10. Tracking Checklist, 1. Objective & Product Decision, 2. Evidence Base (Corrected), 3. Decision Rules (Predeclared), 6.1 Manifest & predeclaration, 6.2 Smoke acceptance (pre-spend; not a "look"), 6.3 Run, record, decide, 6. Phase 2 — `mixed-r2` Gate (+10 more)

### Community 591 - "pathlib"
Cohesion: 0.18
Nodes (6): compare(), expected_tree(), main(), expected(), load(), main()

### Community 592 - "Render"
Cohesion: 0.17
Nodes (7): jsonItem, main(), Render(), TestRenderTotal(), main(), RenderJSON(), TestRenderJSON()

### Community 593 - "modes_test.go"
Cohesion: 0.40
Nodes (10): newSessionFull(), optionOf(), TestModeFlagSetsInitialMode(), TestNewSessionAdvertisesModesAndModels(), TestSetMode(), TestSetModel(), TestSetModeReportsTheConfigOption(), TestSetModeSendsOneUpdate() (+2 more)

### Community 594 - "v0.9.2 (2026-12-15)"
Cohesion: 0.40
Nodes (5): Per-model temperature, and thinking levels read from the server (Ollama), Seeded skills re-checked: rtk 1.3.0 and graphify 0.9.130, v0.9.2 (2026-12-15), TestExecutedSegments(), ExecutedSegments()

### Community 597 - "render-winget-manifests.py"
Cohesion: 0.31
Nodes (6): archive_name(), archive_url(), fetch_checksums(), main(), render(), ystr()

### Community 611 - "manual Release workflow with checksums"
Cohesion: 0.22
Nodes (13): install.sh and install.ps1, moca update replaces the installed binary with the latest GitHub release package: checks the newest published release skipping drafts, picks the package for the platform, verifies against checksums, and swaps the binary in place atomically with a symlinked launcher having its target replaced; sessions config and credentials never touched; check mode only reports; a dev or dirty build or one newer reports not newer; a platform without a package like darwin points at make release; runs before config is loaded so a broken config cannot block an update, Ollama failure modes: a server that is down fails at once with how to start it (no retry ladder); a model never pulled says ollama pull name; a key via slash login ollama is optional for servers behind an authenticating proxy; nothing is probed unless you opt in, Ollama provider local and LAN, manual Release workflow with checksums, moca update self-update from GitHub releases, --uninstall flag in install scripts, moca update and --check (+5 more)

### Community 612 - "check-agent-authors.py"
Cohesion: 0.18
Nodes (7): validate_skill(), agent(), check(), git(), identities(), main(), selftest()

### Community 614 - "Entry"
Cohesion: 0.08
Nodes (38): readWindow, lastPriorTurnAt(), TestLastPriorTurnAt(), Options, Result, Turn, CodemodeToggle, Elision (+30 more)

### Community 621 - "update_skills_test.go"
Cohesion: 0.24
Nodes (11): TestRunSkillsForkRefusals(), TestRunSkillsForkThenTheCopyWins(), TestRunSkillsListExtraArgsAndForkIOError(), TestRunSkillsListsProvenance(), plural(), runUpdateSkills(), skillsConfigDir(), TestRunUpdateSkills() (+3 more)

### Community 622 - "startCatalog"
Cohesion: 0.29
Nodes (11): TestConfigEffort(), TestConfigEffortClampsAndFlagWins(), TestHardEffortDefaultsToHigh(), catalogConfig(), startCatalog(), TestResumeRestoresHardMode(), TestResumeRestoresHardModeEffort(), TestResumeRestoresModelAndEffortFromModelChange() (+3 more)

### Community 623 - "context.Context"
Cohesion: 0.07
Nodes (39): blockingKeepalive, deadlineSummarizer, dropAdapter, fakeKeepaliveAdapter, Status, TurnEnd, Result, post() (+31 more)

### Community 624 - ".Allow"
Cohesion: 0.10
Nodes (10): allowAll, checkers, learnable(), AllowAll, CommandChecker, fakeCmds, learnableCmds, LearnableCommands (+2 more)

### Community 625 - "publish-channels.sh"
Cohesion: 0.70
Nodes (4): copy_ok(), render(), publish-channels.sh script, usage()

### Community 626 - "applyEdit"
Cohesion: 0.12
Nodes (24): applyEdit(), formatDiff(), indentOf(), joinInts(), lineOf(), matchLines(), replaceExact(), replaceFuzzy() (+16 more)

### Community 627 - "input_test.go"
Cohesion: 0.30
Nodes (11): NewInput(), TestCollapseUsesExactOffset(), TestCtrlC(), TestEditedMarkerSentLiterally(), TestHistory(), TestHistoryRecallChipsUnsafeContent(), TestMarkerNeverCollidesWithTypedText(), TestPasteChipKeepsContent() (+3 more)

### Community 628 - "codemode — the exclusive JavaScript surface"
Cohesion: 0.20
Nodes (10): codemode — the exclusive JavaScript surface, Decisions, Future work, History, Known limitations, Measurement, Process containment, Status and scope (+2 more)

### Community 629 - "vague/testdata/reference/main.go"
Cohesion: 0.25
Nodes (7): TestCollect(), CToF(), FToC(), TestRoundTrip(), main(), fail(), main()

### Community 630 - "formatPrunedStub"
Cohesion: 0.20
Nodes (10): headRunes(), contentLines(), formatPrunedStub(), lastNonEmptyLine(), stripTrailingNotices(), stubOneLine(), TestFormatPrunedStubCapsSearchAndTarget(), TestFormatPrunedStubIncludesCommandAndExit() (+2 more)

### Community 631 - "os.File"
Cohesion: 0.24
Nodes (9): OpenRegularFile(), openRegularFile(), OpenRegularFile(), openRegularFile(), lockFile(), lockFile(), lockFile(), lastNewline() (+1 more)

### Community 632 - "SummaryState"
Cohesion: 0.11
Nodes (16): ContextPressure, Context gate (P4), Context management, Context preflight (P0a), Context prune and stable spill (P1), Context summary fidelity (P2), Drift the review caught, The doc-count pin was pinning history (+8 more)

### Community 634 - "ledger/summary_test.go"
Cohesion: 0.36
Nodes (8): GroupTotal, SummaryOptions, SummaryResult, Summary(), groupNames(), sampleTransactions(), TestFilterRange(), TestSummary()

### Community 635 - "git flow (main PR-only, phase/N-slug or chore/slug, conventional commits)"
Cohesion: 0.22
Nodes (7): DESIGN.md v1 contract (retired), docs/reviews/ review docs (deleted), docs/specs/SPECS.md, .git/hooks/pre-push (blocks pushes to main), SPECS §16 (living spec rule), conventional commits, one version bump per PR

### Community 636 - "auto_getopt.go"
Cohesion: 0.39
Nodes (6): getopt(), resolveLong(), argKind, getoptSpec, optHit, parsedArgs

### Community 637 - "v0.3.0-beta (2026-10-09)"
Cohesion: 0.40
Nodes (3): Step 3 Part B pipeline stage, code extension set, Step 2.5 references/transcribe.md for video chunks

### Community 638 - ".dropdown"
Cohesion: 0.09
Nodes (12): firstLineOf(), quotedNames(), matchCommands(), parseSlash(), slashQuery(), TestSlashQuery(), mentionMatches(), mentionQuery() (+4 more)

### Community 639 - "shell_confinement_test.go"
Cohesion: 0.29
Nodes (14): confinementShell(), mustAllow(), mustRefuse(), TestDashDashOperands(), TestEnvChdirTimeOutputAndNonLiteralTargets(), TestMakeGenericRunnerEdgeCases(), TestMakeReservedOverrideWhitespace(), TestSkillGuardHardening() (+6 more)

### Community 640 - "UserRefusal"
Cohesion: 0.08
Nodes (12): NewUnjailed(), TestUnjailedAndAllowAll(), Unjailed, rootChecker, allowedOutsideChecker, ApprovablePaths, askRootChecker, caseAskChecker (+4 more)

### Community 641 - "`v4-bulk` — frozen fixture shape (P0)"
Cohesion: 0.29
Nodes (6): Nothing in the task prompt names the mechanism, Numbers, Requirement matrix — every required operation, and its route in each arm, The two references, `v4-bulk` — frozen fixture shape (P0), Why no digest

### Community 642 - "transcribe.md"
Cohesion: 0.28
Nodes (7): graphify-out/.graphify_detect.json holds detect output incl. total_words and per-type file lists, graphify reference: transcribe video and audio, Step 2.5 - Transcribe video / audio files (only if video files detected), graphify.transcribe.transcribe_all(video_files, initial_prompt=prompt), graphify-out/.graphify_transcripts.json: written from Python, not a shell redirect, because Whisper progress on stdout would corrupt the JSON (#1392), Step 2.5: transcribe detected video files (skip entirely when detect returns zero video); transcripts join the docs list before semantic subagents (Step 3B), Whisper transcription: GRAPHIFY_WHISPER_MODEL (default base) and GRAPHIFY_WHISPER_PROMPT must be exported for the child process

### Community 643 - "importer.go"
Cohesion: 0.10
Nodes (33): TestImportRewritesEmbeddedSecretsInValues(), TestRewriteSecretsValueRuleAlone(), DiscoverSources(), envName(), envRefs(), hasLiteralSecret(), literalSecretFields(), ParseSource() (+25 more)

### Community 644 - "internal/agent"
Cohesion: 0.11
Nodes (16): agent events list, cross-provider transform, docs/specs/SPECS.md, internal/agent, internal/llm, internal/skills, phase 6, self-knowledge skill (+8 more)

### Community 645 - "longrun/check.sh"
Cohesion: 0.90
Nodes (4): check_out(), expect_err(), fail(), check.sh script

### Community 646 - "edge-000.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 647 - "markers.sh"
Cohesion: 0.47
Nodes (4): markers(), markers.sh script, check(), markers_test.sh script

### Community 648 - "edge-001.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 650 - "edge-002.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 651 - "edge-003.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 652 - "NewReadTracker"
Cohesion: 0.22
Nodes (9): TestPlanModeAskWriteRootsStayClosed(), NewReadTracker(), TestConfigFileExclusionFoldsCase(), TestStageOutsideRootAsksOnApply(), TestStageSingleAskWriteRevalidatesAfterApproval(), TestStageSingleOutsideAllowedRootSucceeds(), TestConfigFileWriteAsksEveryTime(), TestWriteOutsideJailAsksTheUser() (+1 more)

### Community 653 - "Benchmarks"
Cohesion: 0.25
Nodes (7): Benchmarks, codemode v4 campaign (2026-12), Four agents, 2026-10-16 (48 trials, n=1, $1.13 cash), moca since then (moca only, same 12 tasks, n=1), Reproducing, The truncated-turn work, measured end to end, What this does not measure

### Community 657 - "ListFiles"
Cohesion: 0.38
Nodes (7): globToRegexp(), ignored(), parseIgnore(), TestIgnore(), ListFiles(), TestListFiles(), ignoreRule

### Community 658 - "edge-004.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 659 - "edge-005.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 660 - "edge-006.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 661 - "edge-007.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 662 - "edge-008.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 663 - "edge-009.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 665 - "edge-010.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 666 - "edge-011.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 667 - "edge-012.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 668 - "edge-013.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 669 - "edge-014.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 670 - "edge-015.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 671 - "edge-016.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 672 - "edge-017.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 673 - "edge-018.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 674 - "edge-019.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 678 - "edge-020.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 679 - "edge-021.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 680 - "edge-022.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 687 - "edge-023.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 688 - "edge-024.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 689 - "edge-025.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 690 - "edge-026.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 691 - "edge-027.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 692 - "edge-028.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 693 - "edge-029.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 694 - "edge-030.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 695 - "edge-031.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 696 - "edge-032.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 697 - "edge-033.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 698 - "edge-034.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 699 - "edge-035.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 700 - "edge-036.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 701 - "edge-037.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 702 - "edge-038.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 703 - "edge-039.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 704 - "edge-040.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 705 - "edge-041.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 706 - "edge-042.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 707 - "edge-043.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 708 - "edge-044.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 709 - "edge-045.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 710 - "edge-046.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 711 - "edge-047.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 712 - "edge-048.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 713 - "edge-049.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 714 - "edge-050.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 715 - "edge-051.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 716 - "edge-052.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 717 - "edge-053.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 718 - "edge-054.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 719 - "edge-055.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 720 - "edge-056.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 721 - "edge-057.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 722 - "edge-058.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 723 - "edge-059.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 724 - "edge-060.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 725 - "edge-061.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 726 - "edge-062.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 727 - "edge-063.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 728 - "edge-064.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 729 - "edge-065.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 730 - "edge-066.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 731 - "edge-067.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 732 - "edge-068.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 733 - "edge-069.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 734 - "edge-070.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 735 - "edge-071.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 736 - "edge-072.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 737 - "edge-073.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 738 - "edge-074.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 739 - "edge-075.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 740 - "edge-076.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 741 - "edge-077.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 742 - "edge-078.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 743 - "edge-079.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 744 - "edge-080.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 745 - "edge-081.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 746 - "edge-082.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 747 - "edge-083.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 748 - "edge-084.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 749 - "edge-085.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 750 - "edge-086.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 751 - "edge-087.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 752 - "edge-088.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 753 - "edge-089.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 754 - "edge-090.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 755 - "edge-091.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 756 - "edge-092.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 757 - "edge-093.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 758 - "edge-094.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 759 - "edge-095.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 760 - "edge-096.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 761 - "edge-097.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 762 - "edge-098.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 763 - "edge-099.yaml"
Cohesion: 0.33
Nodes (5): budget_ms, from, id, kind, to

### Community 764 - "node-000.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 765 - "node-001.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 766 - "node-002.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 767 - "node-003.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 768 - "node-004.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 769 - "node-005.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 770 - "node-006.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 771 - "node-007.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 772 - "node-008.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 773 - "node-009.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 774 - "node-010.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 775 - "node-011.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 776 - "node-012.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 777 - "node-013.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 778 - "node-014.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 779 - "node-015.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 780 - "node-016.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 781 - "node-017.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 782 - "node-018.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 783 - "node-019.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 784 - "node-020.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 785 - "node-021.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 786 - "node-022.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 787 - "node-023.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 788 - "node-024.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 789 - "node-025.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 790 - "node-026.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 791 - "node-027.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 792 - "node-028.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 793 - "node-029.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 794 - "node-030.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 795 - "node-031.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 796 - "node-032.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 797 - "node-033.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 798 - "node-034.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 799 - "node-035.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 800 - "node-036.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 801 - "node-037.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 802 - "node-038.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 803 - "node-039.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 804 - "node-040.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 805 - "node-041.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 806 - "node-042.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 807 - "node-043.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 808 - "node-044.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 809 - "node-045.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 810 - "node-046.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 811 - "node-047.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 812 - "node-048.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 813 - "node-049.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 814 - "node-050.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 815 - "node-051.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 816 - "node-052.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 817 - "node-053.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 818 - "node-054.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 819 - "node-055.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 820 - "node-056.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 821 - "node-057.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 822 - "node-058.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 823 - "node-059.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 824 - "node-060.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 825 - "node-061.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 826 - "node-062.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 827 - "node-063.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 828 - "node-064.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 829 - "node-065.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 830 - "node-066.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 831 - "node-067.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 832 - "node-068.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 833 - "node-069.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 834 - "node-070.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 835 - "node-071.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 836 - "node-072.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 837 - "node-073.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 838 - "node-074.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 839 - "node-075.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 840 - "node-076.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 841 - "node-077.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 842 - "node-078.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 843 - "node-079.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 844 - "node-080.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 845 - "node-081.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 846 - "node-082.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 847 - "node-083.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 848 - "node-084.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 849 - "node-085.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 850 - "node-086.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 851 - "node-087.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 852 - "node-088.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 853 - "node-089.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 854 - "node-090.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 855 - "node-091.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 856 - "node-092.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 857 - "node-093.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 858 - "node-094.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 859 - "node-095.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 860 - "node-096.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 861 - "node-097.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 862 - "node-098.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 863 - "node-099.yaml"
Cohesion: 0.33
Nodes (5): id, inputs, kind, region, timeout_ms

### Community 864 - "`v4-triage` — frozen fixture shape (P0)"
Cohesion: 0.29
Nodes (6): Instruments, Numbers, The join (frozen), `v4-triage` — frozen fixture shape (P0), What the grader enforces (and what it does not), Why this shape

### Community 865 - "decodeBarrier"
Cohesion: 0.39
Nodes (7): decodeBarrier(), TestCancelDuringALiveShellStopsWithTheRows(), TestSteerAfterASettledEffectKeepsItsRowAndStopsTheNextCall(), TestSteerBeforeEachFileCommitKeepsTheConfirmedPrefix(), TestSteerDuringACommandQuestionStopsItBeforeItStarts(), TestSteerDuringTheAnswerCommitsNothing(), TestSteerDuringTheMCPQuestionRefusesTheCall()

### Community 866 - "codemode mixed — Phase 2 result (2026-12-20)"
Cohesion: 0.22
Nodes (6): codemode mixed — Phase 2 result (2026-12-20), Completeness and spend, Effect (tokens/solved, mixed ÷ off; `evalstats -compare -iters 2000 -seed 1`), Mechanism (plan §5.4, `analyze_mixed.py --tag mixed-r1`), Predeclared clauses (§5.6) — disposition, Reproduce

### Community 867 - "services"
Cohesion: 0.40
Nodes (4): services, releaseId, service, tag

### Community 868 - "auth-proxy/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 869 - "billing-api/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 870 - "cache-warm/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 871 - "docs-render/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 872 - "gateway-edge/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 873 - "invoice-run/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 874 - "ledger-sync/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 875 - "legacy-batch/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 876 - "metrics-sink/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 877 - "queue-drain/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 878 - "search-index/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 879 - "svc-000/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 880 - "svc-001/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 881 - "svc-002/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 882 - "svc-003/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 883 - "svc-004/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 884 - "svc-005/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 885 - "svc-006/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 886 - "svc-007/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 887 - "svc-008/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 888 - "svc-009/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 889 - "svc-010/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 890 - "svc-011/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 891 - "svc-012/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 892 - "svc-013/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 893 - "svc-014/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 894 - "svc-015/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 895 - "svc-016/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 896 - "svc-017/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 897 - "svc-018/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 898 - "svc-019/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 899 - "svc-020/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 900 - "svc-021/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 901 - "svc-022/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 902 - "svc-023/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 903 - "svc-024/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 904 - "svc-025/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 905 - "svc-026/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 906 - "svc-027/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 907 - "svc-028/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 908 - "svc-029/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 909 - "svc-030/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 910 - "svc-031/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 911 - "svc-032/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 912 - "svc-033/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 913 - "svc-034/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 914 - "svc-035/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 915 - "svc-036/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 916 - "svc-037/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 917 - "svc-038/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 918 - "svc-039/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 919 - "svc-040/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 920 - "svc-041/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 921 - "svc-042/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 922 - "svc-043/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 923 - "svc-044/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 924 - "svc-045/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 925 - "svc-046/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 926 - "svc-047/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 927 - "svc-048/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 928 - "svc-049/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 929 - "svc-050/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 930 - "svc-051/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 931 - "svc-052/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 932 - "svc-053/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 933 - "svc-054/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 934 - "svc-055/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 935 - "svc-056/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 936 - "svc-057/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 937 - "svc-058/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 938 - "svc-059/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 939 - "svc-060/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 940 - "svc-061/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 941 - "svc-062/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 942 - "svc-063/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 943 - "svc-064/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 944 - "svc-065/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 945 - "svc-066/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 946 - "svc-067/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 947 - "svc-068/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 948 - "svc-069/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 949 - "svc-070/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 950 - "svc-071/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 951 - "svc-072/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 952 - "svc-073/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 953 - "svc-074/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 954 - "svc-075/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 955 - "svc-076/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 956 - "svc-077/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 957 - "svc-078/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 958 - "svc-079/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 959 - "svc-080/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 960 - "svc-081/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 961 - "svc-082/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 962 - "svc-083/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 963 - "svc-084/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 964 - "svc-085/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 965 - "svc-086/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 966 - "svc-087/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 967 - "svc-088/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 968 - "svc-089/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 969 - "svc-090/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 970 - "svc-091/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 971 - "svc-092/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 972 - "svc-093/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 973 - "svc-094/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 974 - "svc-095/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 975 - "svc-096/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 976 - "svc-097/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 977 - "svc-098/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 978 - "svc-099/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 979 - "svc-100/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 980 - "svc-101/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 981 - "svc-102/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 982 - "svc-103/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 983 - "svc-104/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 984 - "svc-105/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 985 - "svc-106/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 986 - "svc-107/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 987 - "svc-108/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 988 - "svc-109/service.yaml"
Cohesion: 0.40
Nodes (4): image, mode, name, replicas

### Community 989 - "startLog"
Cohesion: 0.18
Nodes (13): Level, nopCloser, Discard(), Open(), ParseLevel(), prune(), keepDefault(), TestOpenOffTouchesNothing() (+5 more)

### Community 990 - "selftest.sh script"
Cohesion: 0.39
Nodes (6): check.sh script, fail(), mk_transcript(), mkdir_transcript_on(), pass(), selftest.sh script

### Community 991 - "v4-triage/selftest.sh"
Cohesion: 0.36
Nodes (6): fail(), extract_test.sh script, fail(), pass(), PYTHONDONTWRITEBYTECODE, selftest.sh script

### Community 993 - "fixture/order.go"
Cohesion: 0.28
Nodes (6): Order, User, NewOrder(), TestOrderEmail(), TestUserEmail(), NewUser()

### Community 994 - "version"
Cohesion: 0.29
Nodes (7): version, on, workflow_dispatch, default, description, required, inputs

### Community 995 - "leak/cmd/inventory/main.go"
Cohesion: 0.48
Nodes (4): files(), main(), runList(), runReport()

### Community 996 - "startProjectMCP"
Cohesion: 0.53
Nodes (5): keys(), startProjectMCP(), TestProjectMCPServersJoinTheUserLayer(), TestProjectMCPServersNeedTrust(), warnings()

### Community 997 - "shell_plan_test.go"
Cohesion: 0.60
Nodes (5): planTestShell(), TestPlanZoneConfinesShellWriteChannels(), TestPlanZoneFollowsTheAutoView(), TestPlanZoneOffAllowsRedirects(), TestPlanZoneRefusesThroughASymlink()

### Community 998 - "Security policy"
Cohesion: 0.40
Nodes (5): In scope, Out of scope, Reporting, Security policy, Supported versions

### Community 999 - "graphify reference: query, path, explain"
Cohesion: 0.33
Nodes (5): For /graphify explain, For /graphify path, graphify reference: query, path, explain, Step 0 — Constrained query expansion (REQUIRED before traversal), Step 1 — Traversal

### Community 1000 - "NewConn"
Cohesion: 0.40
Nodes (5): TestReplaySkipsNudgeMessages(), NewConn(), bareSession(), TestReplayCompactionNeedsCapability(), TestWarningAndRetryNotices()

### Community 1001 - "TestSkillRelCaseFolding"
Cohesion: 0.40
Nodes (5): isAutoSkill(), refusingAutoGuard(), isSkillFile(), IsSkillName(), TestSkillRelCaseFolding()

### Community 1002 - "verify.py"
Cohesion: 0.70
Nodes (3): check_service(), main(), tag_of()

### Community 1003 - "ledger"
Cohesion: 0.50
Nodes (3): Development, ledger, Usage

### Community 1005 - "ledger"
Cohesion: 0.50
Nodes (3): Development, ledger, Usage

### Community 1007 - "codemode-campaign/README.md"
Cohesion: 0.50
Nodes (3): codemode-v4 campaign — frozen manifest (P0), `manifest-mixed.json` — Phase 2 Design A gate (approved, tag `mixed-r1`), `manifest-mixed-r2.json` — Phase 2 final gate (unapproved, tag `mixed-r2`)

### Community 1008 - "ci.yml"
Cohesion: 0.17
Nodes (11): concurrency, cancel-in-progress, group, name, on, pull_request, push, workflow_dispatch (+3 more)

### Community 1009 - "reference/order.go"
Cohesion: 0.38
Nodes (5): Order, User, NewOrder(), NewUser(), normalizeEmail()

### Community 1010 - "codemode v4 — round 2 predeclaration (2026-12-01)"
Cohesion: 0.29
Nodes (6): codemode v4 — round 2 predeclaration (2026-12-01), Decision rule (pre-declared), Design (frozen before the run), Question, Result (2026-12-02) — the rule fires its third branch, Run

### Community 1011 - "codemode v4 — round 1 result (2026-12-01)"
Cohesion: 0.22
Nodes (8): codemode v4 — round 1 result (2026-12-01), Completeness and spend, Effect (tokens/solved, candidate ÷ baseline), Predeclared clause disposition (recorded 2026-12-06), Reproduce, Rule decision (2026-12-02 — operator), The conflict, stated rather than resolved, What the data says about the design

### Community 1013 - "Sample"
Cohesion: 0.22
Nodes (9): Sample(), collectKeys(), TestSampleCoversEveryKey(), TestSampleParses(), A warning has to refuse the command before it names it, Measured, `moca config check` and `moca config sample`, The eval baseline says what it is (+1 more)

### Community 1014 - "List"
Cohesion: 0.67
Nodes (4): TestListAll(), List(), ListAll(), Info

### Community 1015 - "testRunCommand"
Cohesion: 0.50
Nodes (4): TestTestRunCommand(), TestTestRunFailed(), testRunCommand(), testRunFailed()

### Community 1016 - "findTestFile"
Cohesion: 0.67
Nodes (3): findTestFile(), isPathByte(), TestFindTestFile()

### Community 1018 - "codemode-campaign/run.sh"
Cohesion: 0.36
Nodes (11): arm_live(), arm_surface(), cell_state(), check(), claim(), claim_state(), ledger_state(), record_row() (+3 more)

### Community 1022 - "system-prompt-mixed.md"
Cohesion: 0.50
Nodes (3): Token discipline, Tools, Working style

### Community 1023 - "ExpandCommand"
Cohesion: 0.14
Nodes (15): `moca skills`, `moca skills fork`, and provenance where you look, `/name` works outside the TUI, Review-pass fixes, The model list belongs to the provider, The six built-ins become first-class: provenance, a fork, and `/name` everywhere, The write guard names the body rule, v0.8.2 (2026-11-14), Where the `refactor` cost went (+7 more)

### Community 1032 - "schema_test.go"
Cohesion: 0.50
Nodes (8): node, check(), jsonType(), loadDefs(), resolve(), TestConformRejectsBadShapes(), typeOK(), TestHelpTextAlignsDescriptions()

### Community 1036 - "moca_host.c"
Cohesion: 0.06
Nodes (51): ABI, FrameSpec, GuestArg, GuestOp, Limits, wasmImport, Guest API, Result and bounds (+43 more)

### Community 1038 - "Answer"
Cohesion: 0.10
Nodes (25): AuthenticateResponse, Consent and safety, TestAuthenticate(), TestInitialize(), TestProxyUnrecognisedAnswerRefuses(), A review pass over v0.7.6..v0.7.10, macOS gets a package, and there are six of them, `moca update` refuses a copy a package manager owns (+17 more)

### Community 1040 - "subdirHintTracker"
Cohesion: 0.39
Nodes (4): subdirHintTracker, digestHex(), readHintFile(), skipPath()

### Community 1041 - "ExpandPrompt"
Cohesion: 0.22
Nodes (10): arg(), braceExpr(), closingBrace(), expand(), ExpandPrompt(), slice(), SplitArgs(), TestExpandPrompt() (+2 more)

### Community 1048 - "pickState"
Cohesion: 0.40
Nodes (3): modePickItems(), pickItem, pickState

## Ambiguous Edges - Review These
- `Skills and prompts from other tools: prompts dir <name>.md becomes /name in the TUI; $ARGUMENTS / $@ / $1..$9 expansion; Claude Code and pi files drop in unchanged` → `Command file format: optional frontmatter (description shown in /help, argument-hint) then a prompt body with $$ARGUMENTS/$$@, $$1..$$9, $$$$ placeholders`  [AMBIGUOUS]
  docs/specs/external-tools.md · relation: semantically_similar_to
- `docs/reviews/ review docs (deleted)` → `docs/specs/SPECS.md`  [AMBIGUOUS]
  AGENTS.md · relation: cites_deleted_docs

## Knowledge Gaps
- **882 isolated node(s):** `PYTHONDONTWRITEBYTECODE`, `--continue flag`, `--effort flag`, `exit codes`, `--model flag` (+877 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 3535 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **426 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `SPECS.md — moca normative spec (v0.5.0-beta)` connect `Registry` to `internal/provider/auth.go credential store — ~/.config/moca/auth.json (file 0600, dir 0700; the write forces 0600 even over a stale tmp file and the rename deliberately replaces a symlink rather than following it): providers.<name> holds the OAuth token (access/refresh, expiry, account/client id, id token, email, scopes) and apiKeys.<name> holds API keys from /login or moca login (validated: empty values and control bytes refused, so a credential can never smuggle a newline into a header); atomic writes (temp + rename)`, `Model`, `applog_test.go`, `registry_test.go`, `Agent`, `httpTransport`, `What You Must Do When Invoked`, `Event`, `§14 Agent loop`, `Slash commands list: model, effort, hard, yolo, plan, do, clear, resume, sessions, compact, cost, undo, copy, show, login, logout, help, exit with q and quit aliases; plus prompt templates where config moca prompts name md becomes slash name; typing slash opens a dropdown of every command and loaded template with up down pick tab complete enter run; the command echoes into the transcript like messages before its output; the first run drops a starter create-command template; bang command runs a command and feeds its output to the model and double bang runs it locally without telling the model; typing during a run steers it after the current tool results; slash plan with a request or plan flag turns a run into plan mode where the agent reads with shell, web and MCP stays available for investigation under their normal permission rules, writes an implementation plan under docs plans, and every write outside it is refused`, `12. Skills & project instructions`, `Writer`, `ToolSpec`, `§1 Overview`, `codemode mixed — Phase 2 result (2026-12-20)`?**
  _High betweenness centrality (0.117) - this node is a cross-community bridge._
- **What connects `PYTHONDONTWRITEBYTECODE`, `--continue flag`, `--effort flag` to the rest of the system?**
  _882 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `.Update` be split into smaller, more focused modules?**
  _Cohesion score 0.13230769230769232 - nodes in this community are weakly interconnected._
- **Why does `Plan: Promote `codemode` to the 9th Default Frozen Tool (Revision 5)` connect `Plan: Promote `codemode` to the 9th Default Frozen Tool (Revision 5)` to `Env`, `local.go`, `.replay`, `Builtins`, `Create`, `codemode mixed — Phase 2 result (2026-12-20)`?**
  _High betweenness centrality (0.103) - this node is a cross-community bridge._
- **Should `auto_powershell_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.14603174603174604 - nodes in this community are weakly interconnected._

### Low-confidence Hints
_AMBIGUOUS edges — the extractor was unsure. Verify before acting on these._

- **What is the exact relationship between `Skills and prompts from other tools: prompts dir <name>.md becomes /name in the TUI; $ARGUMENTS / $@ / $1..$9 expansion; Claude Code and pi files drop in unchanged` and `Command file format: optional frontmatter (description shown in /help, argument-hint) then a prompt body with $$ARGUMENTS/$$@, $$1..$$9, $$$$ placeholders`?**
  _Edge tagged AMBIGUOUS (relation: semantically_similar_to) - confidence is low._
- **What is the exact relationship between `docs/reviews/ review docs (deleted)` and `docs/specs/SPECS.md`?**
  _Edge tagged AMBIGUOUS (relation: cites_deleted_docs) - confidence is low._