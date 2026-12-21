# Mo Coding Agent (moca)

[![CI](https://github.com/adeotek/moca/actions/workflows/ci.yml/badge.svg)](https://github.com/adeotek/moca/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/adeotek/moca)](https://github.com/adeotek/moca/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**One Go binary. Eight tools. No framework.** A small, fast, provider-agnostic coding agent for the terminal: it speaks the Agent Client Protocol, so Zed, VS Code and Paseo can drive it; it loads the `SKILL.md` skills you already have, unchanged; and it publishes its benchmark numbers — including the runs it loses ([BENCHMARKS.md](docs/BENCHMARKS.md)).

moca is a coding agent for the terminal, inspired by Claude Code, OpenCode and Pi — deliberately about a tenth of their surface area. Prompt caching, windowed reads, diff-shaped results and token-denominated compaction keep a session cheap, and everything moca does ends up in plain session files you can read. It runs on Claude, ChatGPT (subscription login included), OpenCode Go and Zen, OpenRouter, Ollama, or any OpenAI-compatible endpoint. The agent is **Mo**; `moca` is the binary you run.

![moca: a prompt, a tool call, the approval picker, a diff and a green test run](docs/demo/moca-demo.gif)

- **Eight frozen tools** — `read` · `write` · `edit` · `shell` · `search` · `ls` · `web` (search + fetch) · `mcp`. Stable schemas by design; everything else is a [non-goal](#non-goals-v1-probably-forever).
- **MCP without prompt bloat** — one lazy ~200-token proxy tool; servers start on first use and their tool lists never enter your prompt.
- **Skills from other tools, unchanged** — `SKILL.md` skills written for pi, Claude Code or OpenCode load as-is, and every skill you add is invokable from the TUI as `/name` (agent-recorded `auto` notes are listed but never commands).
- **Web search + fetch built in** — keyless by default, no extra tool or API key needed.
- **Permission modes** — `ask` / `auto` / `plan` / `yolo`, per run or per project.
- **Editor support** — `moca acp` speaks the Agent Client Protocol, so Zed, VS Code and Paseo can drive it.

### Why not OpenCode or Pi?

Accuracy on the same model is no longer the gap it was in moca's early betas: on the [2026-12-17 Terminal-Bench 2.0 comparison](https://github.com/adeotek/coding-agent-bench/blob/main/docs/bench-2026-12-17-codemode-comparison.md) (25 scoreable cells × 3 attempts on `opencode-go/deepseek-v4.1-flash`), **moca v0.9.2** solved **81.3%** (`codemode` off, 95% CI 66.7–93.3%) and **85.3%** (`codemode` on, 70.7–96.0%) against **OpenCode 2.5.1** (**84.0%**, 73.3–93.3%) and **Pi 1.10.0** (**78.7%**, 64.0–92.0%), all within 1.6–1.8 min median agent time — every pairwise CI crosses zero, so none of the three separates on solve rate or speed at this power.

Each of the others still has real reasons to pick it: **OpenCode** emits 0.30× as many output tokens (the one token ratio that separated, 333 k total/solved vs moca's 374 k) alongside a wider feature surface; **Pi** was leanest per solved task (312 k tokens / $0.0135 vs moca's 374 k / $0.0145, within CI) with a plugin/extension model. And if you want subagents, hooks, LSP, voice or image tools, those are [explicit non-goals](#non-goals-v1-probably-forever) here. moca's case is the shape of the thing — one static binary with no runtime, eight tools whose schemas do not change under you, ~200 tokens of MCP no matter how many servers you have, skills that migrate unchanged, sessions you can read, and a codebase you can read in an afternoon — without giving up accuracy to get it. Earlier runs, losses included (plus the local `ollama/qwen4:35b-a3b` arm at 52.0% and 15.0 min median), are in [BENCHMARKS.md](docs/BENCHMARKS.md) and the [full report](https://github.com/adeotek/coding-agent-bench/blob/main/docs/bench-2026-12-17-codemode-comparison.md).

**Live comparison:** [adeotek.github.io/coding-agent-bench](https://adeotek.github.io/coding-agent-bench/index.html) — moca against OpenCode, Pi and Hermes Agent on Terminal-Bench 2.0 with the same model: solve rate with 95% confidence intervals, tokens and cost per solved task, every run browsable.

## Install

One command, no toolchain. The installer downloads the release package for your platform, verifies it against the release's `checksums.txt`, and installs to `~/.local/bin` (`%LOCALAPPDATA%\Programs\moca` on Windows, added to your user PATH), or next to an existing `moca` when one is already on `PATH`.

| | |
|---|---|
| **macOS / Linux** | `curl -fsSL https://raw.githubusercontent.com/adeotek/moca/main/install.sh \| bash` |
| **macOS / Linux (Homebrew)** | `brew install adeotek/tap/moca` |
| **Windows** | `irm https://raw.githubusercontent.com/adeotek/moca/main/install.ps1 \| iex` |
| **Any (with Go)** | `go install github.com/adeotek/moca/cmd/moca@latest` |

Re-running is safe — an existing installation is updated in place, never an error. `--version vX.Y.Z` / `-Version` pins a release, `--dir <path>` / `-Dir` picks the target directory, `--help` / `-?` prints usage. Packages for **linux, darwin and windows on amd64 and arm64** are on the [releases page](https://github.com/adeotek/moca/releases), published by a manual **Release** workflow run (Actions → Release → Run workflow).

**Homebrew** — [`adeotek/homebrew-tap`](https://github.com/adeotek/homebrew-tap) installs the same prebuilt tarball (`brew install adeotek/tap/moca`), rendered from the release's `checksums.txt` so the formula and the release cannot disagree. That copy updates with `brew upgrade moca`, not `moca update` — see below.

**Self-update** — an installed moca updates itself from the same releases:

```bash
moca update           # replace the binary with the latest release package for this platform
moca update --check   # only report whether a newer release exists
moca update skills    # refresh the seeded rtk/graphify skills from this binary (--check: report only)
moca skills           # list every skill that resolves, and where each one came from
moca skills fork review   # copy a built-in skill into your own dir, where your copy wins
```

`moca update` verifies the package against the release's `checksums.txt` when published, then swaps the binary in place (atomic) — your config, credentials and sessions are never touched, and a running session keeps working (the new version starts on the next launch).

A copy that a **package manager** installed is left alone: Homebrew, Scoop and WinGet own their own trees, so `moca update` names the manager's upgrade command and exits 2 instead of fighting it (`--force` overrides, for a copy you really do maintain by hand). `--check` stays read-only everywhere. The install scripts refuse the same way when the `moca` on `PATH` is a package manager's, before downloading anything — they name the manager's upgrade (or uninstall) command; `--dir` / `-Dir` installs a separate copy wherever you point it.

### Inspecting the config

```bash
moca config sample    # print a complete, commented user config (every option, defaults shown)
moca config check     # validate your config and the project's .moca/config.jsonc, listing every issue
```

`context.meter` (default on) appends a per-batch `[meter: …]` runtime line to the last tool result; `"context": { "meter": false }` disables it. Opt-in run ceilings `context.maxInputTokens` and `context.maxWallSeconds` (default 0/off) wrap a run up cleanly at the batch boundary and exit 3 in `-p`. `context.cacheKeepaliveSeconds` (default 240 s; 0 disables) keeps an Anthropic prompt cache warm during long `shell`/`codemode` calls. `moca config sample` is the full reference: copy it to `~/.config/moca/config.jsonc` and edit — the active values are the built-in defaults, so an unchanged copy behaves identically. `moca config check` reports unknown keys, malformed JSONC, rule syntax and `line:col` for each issue (exit 2 when there are any); the project file is only read for a trusted workdir and says so when it isn't.

Each version extracts its built-in skills to its own directory under `~/.local/share/moca/builtin-skills/` and keeps the older ones, so a moca still running from the previous version is not pulled out from under. Once nothing older is running, `moca prune` removes every one but the current version's (`moca prune --dry-run` lists them first); sessions, snapshots, history and your config are never touched.

## Uninstall

Remove the binary (the config, data and state directories are kept):

```bash
# macOS and Linux
curl -fsSL https://raw.githubusercontent.com/adeotek/moca/main/install.sh | bash -s -- --uninstall
```

```powershell
# Windows (PowerShell)
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/adeotek/moca/main/install.ps1))) -Uninstall
```

Full uninstall — the binary plus `~/.config/moca`, `~/.local/share/moca` and `~/.local/state/moca` (config, credentials, sessions, logs; `$XDG_CONFIG_HOME`/`$XDG_DATA_HOME`/`$XDG_STATE_HOME` are honored): pass `--remove-data` / `-RemoveData` instead. Both scripts refuse to delete anything whose `--version` output does not identify it as moca. A copy a package manager installed (Homebrew, Scoop, WinGet) is left to that manager: the scripts name its uninstall command instead, and with `--remove-data` / `-RemoveData` they also print the command that deletes the data directories, which the manager's uninstall leaves in place.

## Configure

`~/.config/moca/config.jsonc` (JSONC — comments allowed; `$XDG_CONFIG_HOME` is honored). Minimal:

```jsonc
{
  "model":      "opencode-go/glm-5.3-flash",   // everyday turns — cheap, fast
  "modelHard":  "opencode-go/glm-5.3",         // /hard escalation: planning, gnarly debug
  // "modelEffort": "medium",                  // off|minimal|low|medium|high|xhigh|max (clamped per model)
  // "modelHardEffort": "high",                // what /hard escalates to (default: high)

  "providers": {
    "opencode-go": { "auth": "api_key", "apiKey": "env:OPENCODE_API_KEY" },
    "anthropic":   { "auth": "api_key", "apiKey": "env:ANTHROPIC_API_KEY" },
    "openai":      { "auth": "api_key", "apiKey": "env:OPENAI_API_KEY" }
  }
}
```

**First run** — with no `"model"` configured, `moca` opens the TUI with a red notice instead of stopping: `/login` stores an API key or signs in, then `/model` picks a model and starts the session (your choice is saved here as `"model"`). `-p` still needs a model up front.

Optional TUI knobs: `"tui": { "notify": "osc9" }` (`osc9` · `bell` · `off`) — a desktop notification (or bell) when a run longer than 30 s ends or an approval is waiting, only while the terminal is unfocused — and `"tui": { "theme": { … } }` — every color the TUI draws, per role: `both`, `dark` and `light` groups (`dark`/`light` follow the terminal’s reported background, `both` fills whichever applies and loses to the variant’s own key), each value a `#rrggbb` hex or an ANSI color number `0`–`255`; an unset role keeps the built-in palette (`internal/tui/theme.go`), and the block is user-only — a project’s `.moca/config.jsonc` cannot carry colors. Tune it in [docs/themes/tui-theme-builder.html](docs/themes/tui-theme-builder.html), a live mock that emits the block.

Web search is keyless by default; to switch engines or lift tavily's rate limit: `"web": { "search": { "provider": "tavily", "apiKey": "env:TAVILY_API_KEY" } }` — `tavily` (default) or `exa` (a key is required). Fetching pages needs no config.

`"codemode": { "mode": "on" }` — **experimental** (see [codemode](#codemode-experimental)). Swaps the tool surface for one `codemode` tool the model drives with a JavaScript program: read tools inside the script, edits staged and applied only after the program returns. Measured 26% fewer tokens per solved task on a 97-file change and **25% more on small read tasks** — enable it for bulk work, not as a default.

Secrets never appear as literals: `apiKey` is an optional `env:VAR` reference — or drop it and store the credential with `/login` (TUI) / `moca login` below. A stored key wins over the env reference.

**Environment file.** Those variables do not have to be exported in every shell: `~/.config/moca/.env` beside the config holds them — `KEY=VALUE` lines, `#` comments, an optional `export`, bare or quoted values. moca reads it at startup, before anything resolves a credential, so `env:OPENCODE_API_KEY` and an MCP server's `env:` entries find it too. A variable already in your environment wins, and so does a key stored with `/login`; a malformed line is reported with its `file:line` and the rest of the file still loads; `moca config check` validates it on demand. Since it holds keys, keep it yours alone:

```sh
mkdir -p ~/.config/moca && touch ~/.config/moca/.env && chmod 600 ~/.config/moca/.env   # never empties an existing file; then edit it
# ~/.config/moca/.env
OPENCODE_API_KEY=...
MOCA_MCP_GITHUB_GITHUB_TOKEN=...                             # `moca mcp import` names the ones it rewrote
```

### Providers

| Provider | Auth | Notes |
|---|---|---|
| `opencode-go` | `OPENCODE_API_KEY` | OpenCode Go tier (glm-5.3, minimax-m3, kimi-k3, … — the list and its metadata come from the gateway) |
| `opencode` | `OPENCODE_API_KEY` | OpenCode Zen, pay-as-you-go — the same account key as the go tier (override with `providers.opencode.apiKey`); the key is the id models.dev (OpenCode's model registry) publishes for the tier, so `opencode/<model>` reads the same as in an `opencode.json` |
| `openrouter` | `OPENROUTER_API_KEY` | one key, hundreds of models; ids keep their vendor prefix (`openrouter/anthropic/claude-sonnet-5.5`) |
| `anthropic` | `ANTHROPIC_API_KEY` | Claude; subscription OAuth is **not permitted** by Anthropic's terms for third-party clients — API key only |
| `openai` | `OPENAI_API_KEY` **or** `moca login openai` | ChatGPT Plus/Pro subscription login via OpenAI's "Sign in with ChatGPT" open-source flow |
| `ollama` | none | local or LAN [Ollama](https://ollama.com) server — models are discovered from it; see below |
| any name | `baseUrl` + `protocol` | custom providers: vLLM, LM Studio, OpenAI-compatible gateways |

**Effort is config too**: `"modelEffort"` sets the level a fresh session runs at (absent = the model's own default, `medium` on most) and `"modelHardEffort"` the level `/hard` escalates to (default `high`) — both clamp to the levels the model really accepts (`glm-5.3-flash` has only `low|high|max`, so `medium` lands on `low`), `--effort` overrides the first for one run, and `/effort` or `ctrl+t` change it mid-session.

**Per-model knobs** sit under `providers.<name>.models.<id>`: `temperature` (0..2; 0..1 on `anthropic-messages`; absent sends nothing, `0` is a value) rides every request the model makes — on an `anthropic-messages` row that sends a thinking block it is dropped (thinking requires default sampling), and on an adaptive-thinking row it is refused at construction; `thinkingMode` (`none|openai|effort-object|adaptive|budget`) + `thinkingLevelMap` (`{level: wire value}`) declare a row's thinking knob for a server that publishes no reasoning levels (a custom or local gateway; `budget` uses the curated level table); `contextWindow` overrides the window. `providers.<name>.defaultContextWindow` sizes every model of that provider that neither declares a window nor is reported with one — Ollama's num_ctx-less Modelfiles above all — instead of the 16384 assumption and its startup warning.

**The model list — and its metadata — comes from the provider.** Each provider's own `/models` endpoint is read at startup and cached for 24 h (one file per provider in `~/.local/share/moca/models-cache/`): ids, context windows, output caps, prices and thinking levels, so a model released yesterday (or retired yesterday) is right in `/model` without a moca release. moca keeps only corrections on top of it — effort levels a gateway under-reports, the routes it cannot state (DeepSeek's reasoning replay), prices where the API publishes none (Anthropic) or nothing at all (OpenAI) — plus a small fallback list shown only when a provider's list could not be read at all. A model with no published price shows `—` rather than a fake `$0.00`, and one with no published window gets the provider's `defaultContextWindow` when one is configured, else 16384 plus a startup warning naming the keys that declare it. `/model` lists only providers you can actually run; a fresh install's first picker still shows everything, with a `/login <provider>` hint per row. `/clear-models-cache` empties the cache and re-reads the current model's provider at once — the session keeps every model it is using, and the other providers refetch on the next `/model`. A custom provider that declares its own models is used as declared.

#### Ollama (local or LAN)

```jsonc
{
  "model": "ollama/qwen3:8b",            // naming an ollama/… model is enough to enable it
  "providers": {
    "ollama": {}                         // same machine, default port: nothing else needed
    // "ollama": { "baseUrl": "http://nas.lan:11434", "defaultContextWindow": 32768 }   // another machine on the LAN
    // "ollama": { "models": { "qwen3:8b": { "contextWindow": 32768 } } }
  }
}
```

No API key and no model list: moca asks the server (`/api/tags`, `/api/show`) which models it has and uses the ones that support tool calling — `/model` re-reads them, so a model you `ollama pull` meanwhile shows up. The address is `providers.ollama.baseUrl`, else `$OLLAMA_HOST` (as for the `ollama` CLI), else `localhost:11434`; `nas`, `nas:11434` and `http://nas:11434` all work. For another machine, start *its* server listening on the network (`OLLAMA_HOST=0.0.0.0 ollama serve`). A key (`/login ollama`) is only for a server behind an authenticating proxy. If the server is down, moca says so and how to start it, immediately.

**Set the server's context length.** Ollama's OpenAI-compatible endpoint cannot choose the context window per request, so a window smaller than the conversation silently truncates the prompt. Start the server with a window of at least 16K — `OLLAMA_CONTEXT_LENGTH=32768 ollama serve` — and tell moca the same number once with `providers.ollama.defaultContextWindow` (every model whose Modelfile states no `num_ctx` gets it) or per model with `providers.ollama.models.<id>.contextWindow`; a Modelfile's own `num_ctx` and an explicit per-model window both win over the default. moca warns at startup when it had to guess (assuming 16384) or finds a window too small to work in.

**Thinking and sampling.** The model's thinking levels come from the server too — `/api/show`'s `thinking` object (the model's own level names or its on/off control, and the default effort a fresh session starts at); `providers.ollama.models.<id>.thinkingMode`/`thinkingLevelMap` override them and `providers.ollama.models.<id>.temperature` sets sampling per model.

**Credentials live in `~/.config/moca/auth.json`** (0600, never committed). `/login` in the TUI: pick a provider, then paste the API key (masked, never echoed) or sign in to a subscription in the browser. On the CLI: `moca login <provider>` (`--api-key` for a key; `echo -n "$KEY" | moca login anthropic` stores silently on a pipe), and `moca logout <provider>` (or the TUI `/logout`) clears it. A stored key is used ahead of any `apiKey` env reference.

`moca login openai` opens the browser for consent (SSH/headless: it prints the URL and accepts a pasted code — `--no-browser` forces that mode); tokens are auto-refreshed under a cross-process lock. Set `"auth": "oauth"` for `providers.openai` to use the subscription — after a successful TUI sign-in the wizard offers to flip it for you. The subscription route serves the Responses API only, and model slugs must be available to your ChatGPT account — declare them under `providers.openai.models` when they are not in the built-in catalog.

## Editors (ACP)

`moca acp` speaks the [Agent Client Protocol](https://agentclientprotocol.com) on stdio, so ACP editors can drive moca. It uses your existing config and credentials (`moca login` in a terminal first) — the agent advertises one `Sign in` method, and answering it re-checks that credential and reports moca's own fix when there is none.

```jsonc
// Zed — settings.json
"agent_servers": { "moca": { "command": "moca", "args": ["acp"] } }
```

VS Code (any ACP client extension) and Paseo take the same command line: `moca acp`. Optional flags apply to every session the editor opens: `--model provider/model`, `--effort <level>`, `--mode ask|auto|yolo|plan` (the legacy `default` is accepted as `ask`), `--approve` / `--no-approve`. By default a folder you already answered in moca's TUI trust prompt keeps that answer; any other folder the editor opens is trusted (project rules, AGENTS.md, project skills/prompts and project MCP servers apply).

What you get: streamed replies and thinking, tool calls with diffs, codemode receipts, approval prompts, cancel, the permission-mode picker, the model and effort pickers, your prompt templates and skills in the `/` menu, session titles, context-usage and compaction info, warnings as notices (where the editor supports them), and session history: reopen, resume, close and delete past moca sessions of the folder. Not supported: images, editor-provided MCP servers (configure them in moca), and TUI-only commands (`/compact`, `/undo`, …).

## Debugging / logs

moca keeps a small diagnostic log per run in `~/.local/state/moca/logs/` (or `$XDG_STATE_HOME/moca/logs/`). It records what moca did — retries, MCP servers starting and stopping, how a run ended — but never your prompts, code or keys. If something goes wrong, attach the newest file to your bug report.

- More detail for one run: `MOCA_LOG=debug moca …`
- Turn it off: `"log": { "level": "off" }` in the config, or `MOCA_LOG=off`.
- Old logs are removed after `snapshot.retentionDays` (30 days by default).

## Permission modes & rules

Every shell command the agent proposes runs through a permission ladder. Three modes decide how strict:

| Mode | Behavior |
|---|---|
| `ask` | every non-allowlisted command asks (once / for this session / always / deny) — this was called `default` before v0.7.2, and `default` still works as its name |
| `auto` | **the default since v0.7.2**: safe actions (reads, builds, tests, confined edits) just run; risky ones (`git push`, installs…) ask every time; commands the tables can't judge get a one-shot classifier opinion — allow or ask |
| `yolo` | no permission checks |

A fresh install starts at `auto`; `--mode ask`, `/mode ask` or `"defaultMode": "ask"` in the config switches to the strictest interactive mode. Auto mode's classifier is one extra model call only when the risk table cannot decide a command, and `"auto": {"classifier": false}` turns it off (unsure commands then ask).

Pick per run with `moca --mode ask|auto|yolo|plan` (`default` is still accepted — it is what earlier releases called `ask`) — `plan` is **plan mode** as a flag value (the plan scope: the run writes `docs/plans/`, nothing else; the v0.4.0-beta dev builds spelled these `--plan`, `--yolo` and `--no-yolo`, which now map to `--mode plan`, `--mode yolo` and `--mode default`) — or in the config with `"permissions": { "defaultMode": "auto" }` (user level; a trusted project's `.moca/config.jsonc` can pin it too and wins) — or in the TUI with **shift+tab** (`ask → auto → plan → yolo`) or `/mode` — no argument opens a picker over the four states, `/mode ask|auto|yolo|plan` sets one directly, and plan rides only on `ask`. The `/yolo` command is gone in v0.7.11; the mode itself is unchanged (`--mode yolo`, `"defaultMode": "yolo"` and the shift+tab stop all still work).

```jsonc
// ~/.config/moca/config.jsonc
{
  "permissions": {
    "defaultMode": "auto",                // ask | auto | plan | yolo (default: auto)
    "allow": ["rtk *", "make *", "git log *"],
    "ask":   ["git commit *"],
    "deny":  ["rm -rf *", "git push --force*"],
    "auto":  { "classifier": true }       // "auto.model" defaults to your "model"
  }
}

// <project>/.moca/config.jsonc — applies only when the workdir is trusted
// (moca asks once on first open). Holds a permissions object (the startup mode
// included — ask|auto|plan, winning over the user's) and an mcp block —
// never colors (tui is user-only), never yolo, a "*" allow rule, a "*" MCP
// approval or auto.model: a cloned repository cannot start permission-free
// sessions, blanket-allow commands or servers, or pick what model bills its
// classifier.
{
  "permissions": {
    "defaultMode": "plan",              // this project's startup mode (wins over the user's)
    "allow": ["docker compose *"],
    "deny":  ["terraform apply *"]
  },
  "mcp": {
    "servers": {
      "docs":   { "command": "npx", "args": ["-y", "docs-mcp"] }, // a server of this project's own
      "github": { "approve": ["create_issue"] }                   // an approval patch on a server your own config defines
    }
  }
}
```

On Windows the allow arm matches case-insensitively (the analyser lowercases the cmdlet name, so `Get-ChildItem` and `get-childitem` are the same rule), and an absent `shell.allow` starts from a PowerShell list — `Get-ChildItem`, `Get-Content`, `Select-String`, `New-Item`, `Copy-Item`, `Set-Content` and their aliases — instead of the Unix one.

Rules are whitespace-separated words with bash-style wildcards: `git push *` (prefix), `*.go` in a word, `rm *` beats `rm` on 100 spellings, and `mkfs*` style names still hard-deny no matter what the rules say. Project rules win over user rules; within one list, deny wins over ask, ask over allow. `shell.allow` keeps working and folds into the same user list (the approval prompt's *allow always* now writes a `permissions.allow` rule into the trusted project's `.moca/config.jsonc`, not `shell.allow`) — except for `rm`, which always asks unless a real `permissions.allow` rule covers the exact command. Safe things (reads, builds, tests, confined file edits, plain downloads) need no rule in auto mode; the risk table covers them. A composite command whose constituents are not all learnable (or that contains an ask-every-time name) is approved for the session only, keyed by the exact command line — to persist the learnable part, add its rule to `permissions.allow` yourself.

**In the TUI** the mode badge always leads status line 2, directly before the model (`Ask` / green `Auto` / red `Yolo`, plus blue `Plan` when plan mode is on) — and the model field renders in that same plan blue. An approval prompt is a picker: `↑`/`↓` and `enter` alongside `o` (allow once) / `s` (allow for this session — memory only, offered on `rm` and the other ask-every-time questions too) / `a` (allow always — the one answer that saves) / `d` (deny); with text in the input box `↑`/`↓` keep their history meaning and `enter` submits, while the four letters answer only after a ~0.7 s pause (a capital always types).

## Use

```bash
moca                            # TUI in the current directory
moca --mode auto -p "fix the failing test"  # one-shot; prompt also on stdin (-p -)
moca --mode plan -p "add a --json flag"   # write docs/plans/<slug>.md, change nothing else
moca execute docs/plans/add-json-flag.md   # execute it step by step, ticking each - [ ] box
moca --continue                 # resume the latest session of this directory (or --resume <id8|last>)
```

`-p` contract: stdout is the final answer text only; tool activity, retries and the token/cost summary go to stderr. Exit codes: `0` completed · `1` provider/runtime error · `2` config or usage error · `3` incomplete (step limit, or stopped after repeating the same failing call) · `130` interrupted.

Sessions are append-only files under `~/.local/share/moca/sessions/`, keyed by working directory — a TUI session is written on its first prompt, so opening moca and quitting (or only switching model or mode) leaves nothing behind: `--continue` reopens this directory's latest, `--resume <id8>` any of its sessions and `--resume last` its newest (a session resumes only from the directory it started in), and `/sessions` lists, switches or deletes them in the TUI.

**TUI keys**

| Key | Action |
|---|---|
| `enter` | send |
| `shift+enter` (`alt+enter` / `ctrl+j` fallback) | newline |
| `esc` | interrupt the run (or a running `!cmd` / `/compact`) |
| `ctrl+o` | pager on the latest item (full tool output / diff), or on the full command of a pending approval |
| `alt+t` | pager on the latest thinking block (the whole reasoning chain) |
| `[` / `]` | step to the previous/next numbered item in the pager (codemode receipt, thinking block, diff…) |
| `ctrl+/` (`ctrl+_`) | key-reference overlay — searchable; `/help` opens the same alt-screen overlay with commands, skills and keys |
| `ctrl+v` | paste the clipboard at the cursor (a long paste becomes a chip) |
| `alt+p` | paste chips (large pastes collapsed, buffer intact) |
| `ctrl+r` | search prompt history (type to filter · `enter` uses the match, doesn't send) |
| `shift+tab` | cycle the permission mode (ask → auto → plan → yolo) |
| `ctrl+t` | cycle the effort level |
| `@` + path | complete a workdir file (`tab`/`enter` inserts it) |
| `ctrl+c` ×2 | quit (or `/exit`) |
| `o` / `↑↓` `enter` / `s` / `a` / `d` | approval picker: allow once / move+confirm / allow for this session (memory only, never written) / allow always (saved into the project's `.moca/config.jsonc`) / deny (letters and arrows only after a 700 ms pause, arrows+enter only with an empty draft) |
| `↑`/`↓` · `tab` · `esc` | in the `/` dropdown: pick · complete · dismiss |

**Slash commands**: `/model` · `/clear-models-cache` · `/effort` · `/mode` · `/hard` · `/plan` · `/codemode` · `/goal` · `/execute` · `/clear` · `/resume` · `/sessions` · `/compact` · `/cost` · `/undo` · `/copy` · `/show <n>` · `/remember <text>` · `/login` · `/logout` · `/help` · `/exit (quit)` (`/q`/`/quit`). Typing `/` opens a rounded dropdown card of every command, loaded template (`prompt:`) and skill (`skill:`) as you type (`/q` and `/quit` match `exit (quit)`) — `↑`/`↓` pick, `tab` completes, `enter` on an exact name or alias runs it, and the command echoes into the transcript like your messages before its output. `/help` opens as a searchable alt-screen overlay (like `ctrl+/`) and leaves nothing in the scrollback once closed. Modal pickers (`/model`, `/resume`, `/sessions`, `/mode`) support live multi-token type-to-filter search (`esc` clears the filter first, then cancels).

Prompt templates (`~/.config/moca/prompts/<name>.md` becomes `/name`) and skills (every skill you add is invokable as `/name`; an agent-recorded `auto` note is listed but never a command) join the same dropdown. **`/create-command`** is a built-in skill (nothing is dropped into your config dir): run it and the agent writes or updates the command for you — personal commands in `~/.config/moca/prompts/` (moca asks you to approve a write outside the workdir — once or for the session, never persistently) or project ones in `.moca/prompts/`. New commands and skills are usable the moment the run that wrote them finishes — no restart.

`!cmd` runs a command and feeds its output to the model; `!!cmd` runs it locally without telling the model. Typing during a run steers it after the current tool results.

**`/goal <objective>`** keeps the session working toward one objective, judged by an evidence-only reviewer that reads tool results, tests and files — never the agent's claims. It runs in bounded rounds (8 continuations, 2 consecutive no-tool rounds) and pauses honestly on errors, cancellation, the step limit or a reviewer failure; the reviewer is one cheap call on the configured `model`, with room for a reasoning route's thinking and one retry if its answer is cut off. `/goal` alone prints the state and the spend, `/goal pause` stops the next round without killing the current turn (`esc` cancels), `/goal resume` starts a fresh budget and `/goal clear` removes it. Plan mode is refused for a start and a resume (its write confinement could never evidence the objective) and pauses an active goal on its next run. TUI only.

**`/plan <request>`** (or `--mode plan`) turns a run into plan mode: the agent reads (shell, web and MCP stay available for investigation under their normal permission rules), writes an implementation plan to `docs/plans/`, and `write`/`edit` reach nothing else — the plan file is the only file those two tools may touch. The shell tool's redirect, `tee` and `time -o` targets are confined to the same zone (a target outside `docs/plans/*.md` is refused before the command runs), while the commands themselves keep their ordinary permission rules: plan mode is a write confinement, not a sandbox — a program that opens files is still only as guarded as the ladder. On Windows the shell analyser is a best-effort word model with no redirect model, so the shell side applies on Unix; there `write`/`edit` alone carry the confinement.

## codemode (experimental)

Off by default. `"codemode": { "mode": "on" }` in the user config (user-level only — a project's
`.moca/config.jsonc` cannot enable it, and a session saved with it cannot be resumed without it).

**The ninth tool on demand.** `"mode": "mixed"` keeps the eight ordinary tools and adds a
stage-only `codemode` tool as the ninth — but the measured campaign against it failed its
predeclared gate (below), so it is not promoted. On an `off` session type `/codemode` in the TUI
(or start with `--codemode`) to toggle the same stage-only ninth tool for the current session:
`/codemode on|off` also works, the frozen system prompt and saved header stay the `off` ones (the
tool's own description says when to use it), the declared tool list changes (one prompt-cache
reset), and resuming replays the last toggle. `codemode.mode` `on`/`mixed` still pin their own
surfaces at process start and refuse the toggle.

The model sees exactly two tools: `codemode` and `web`. Everything else — `read`, `search`, `ls`,
`shell`, `mcp` and the staged `tools.stageWrite`/`tools.stageEdit` methods — is reachable only from
inside the program, so one turn's work is one program instead of a long ladder of direct calls (the
measured saving is on bulk workloads; a small read-only join measured slower — see the experiment
note below). `write` and `edit` are not guest methods: a program stages bytes with `stageWrite` and
`stageEdit`, and the host applies them through the ordinary guarded write path after the program
returns.

```js
const found = await tools.search({ pattern: "image: v1", path: "services", glob: "service.yaml" });
for (const f of found.hits.map(h => h.path)) {
  const doc = await tools.read({ path: f });
  tools.stageEdit({ path: f, old_string: "image: v1", new_string: "image: v2" });
}
log(`staged ${found.total} matches in ${found.hits.length} files`);   // applied when the program returns
```

`tools.search` answers with a `{total, complete, hits:[{path, line?, text?}], reasons?}` record — the
pattern is a content regex, `glob` is the filename filter, and `hits` is the array to iterate.

Two lanes, chosen by the program: `stage` (the default) stages writes into an overlay and applies them
once, after a successful return; `live` runs `tools.shell` and `tools.mcp.call` serially through the
ordinary tools, with the ordinary approvals. Staged bytes are only written by the ordinary guarded
write path, so snapshots, `/undo`, plan rules and the skill guard all still apply. A batch of more than
one target asks **one** question for the whole manifest, and every landed file is journaled before it is
written, so a crash is a recorded fact rather than a guess.

Each call lands in the transcript as one numbered receipt — a one-row summary and a pager body with
the full call detail you can open and search — and the receipt is rebuilt (without the live
detail) when you resume the session. In `moca acp` the tool-call card carries the same receipt;
a session reopened by the editor falls back to the result envelope. The receipt is host-observed
facts only: the program's tool result is what the guest returned, so the display trace never enters
the model's prompt or the session file — it is memory-only, and the receipt is rebuilt from the
persisted envelope.

**Measured** (2026-12, 336 sessions, $6.66, both arms identical except the switch, 70–98 runs per arm
per scenario):

| task | tokens per solved task, on vs off |
|---|---|
| 97-file bulk change | **0.74** [0.66, 0.83] — 26% cheaper, pinned |
| small read-only join | **1.25** [1.14, 1.38] — 25% dearer, established |

Read that as the design constraint, not a footnote: a program pays for itself when it replaces many
calls and costs more when it is larger than the work. A second predeclared campaign measured the
fixed `mixed` surface (the ninth tool always present) against `off` over 380 sessions ($3.59):
self-selection worked — 91% of solved bulk runs used it and 91% of triage solves did not — but bulk
landed at 0.77 [0.67, 0.89], missing the pinned `Hi < 0.85` bar, and triage paid 1.13
[1.01, 1.28] even when it never called the tool. The gate failed, which is why the ninth tool is an
explicit `/codemode` toggle instead of a default (`test/evals/codemode-campaign/MIXED-RESULT.md`).
On general tasks (the
[2026-12-17 Terminal-Bench 2.0 comparison](https://github.com/adeotek/coding-agent-bench/blob/main/docs/bench-2026-12-17-codemode-comparison.md),
25 scoreable cells × 3 attempts on `opencode-go/deepseek-v4.1-flash`), `codemode` on vs off showed no
measurable difference in solve rate (85.3% vs 81.3%, 95% CI −1.3…+9.4, McNemar p = 0.50) or speed
(1.8 vs 1.7 min median), with ~19% more total tokens on the pooled run (CI 0.95–1.42; output tokens
1.13×, CI 1.04–1.28). That is why the switch stays opt-in and why the "faster" claim carries a
workload.

Known limits: the journal covers every mutating tool — `write`, `edit`, `shell`, `mcp` — in every
mode, but it reconciles a crash after the fact rather than making a batch atomic; a shell call's
process tree is contained on Windows (a job object) and killed on cancel/timeout on Unix, but a
`kill -9` of moca itself still orphans children there. The full contract — measurement, decisions,
limitations and the native Windows verification — is
[docs/specs/codemode.md](docs/specs/codemode.md).

## Extend

- **Skills** — `SKILL.md` directories in `~/.config/moca/skills/` (global) or `<repo>/.moca/skills/` (trusted projects). Any skill written for pi, Claude Code or OpenCode loads unchanged, and every skill you add is invokable from the TUI as `/name` unless it is an agent-recorded `auto` note (the `/` picker tags skills `skill:`). moca ships six built-in skills that update with the binary: `create-command`, `self-knowledge` (answers questions about moca itself from embedded copies of these docs), `self-configure` (edits your config, commands and skills when you ask — config writes raise the approval prompt, and `auth.json` stays out of reach), and `debt`, `review` and `audit` — the report-only trio ([below](#review-audit-and-debt--the-three-leanness-skills)). Each of the six is invokable as `/name` and none of them reserves the name: your own `review.md` template still wins. It also plants two standard skills, `rtk` and `graphify`, in `~/.config/moca/skills/` on start when they are missing — they are yours from then on: edit or replace them (moca never rewrites an existing one), or keep an empty `~/.config/moca/skills/<name>/` to opt out; `moca update skills` is the on-demand refresh (bundled files follow the binary, files you added are kept). A seeded skill is hidden from the model on a host where its CLI is not installed. See [docs/specs/external-tools.md](docs/specs/external-tools.md).
- **MCP** — `mcp.servers` in the config (stdio + streamable HTTP), plus `mcp.servers` in a trusted project's `.moca/config.jsonc` and the project's own Claude Code / OpenCode / Pi files (`.mcp.json`, `opencode.json[c]`, `.pi/mcp.json`) — a project server starts only while that workdir is trusted, your config wins a name both define, and a duplicate warns with both file paths. Lazy by design: one fixed ~200-token `mcp` proxy tool, server tool lists never enter the prompt, servers start on first use and stop when idle. `moca mcp import` imports Claude Code / OpenCode / Pi server configs; `moca mcp index` prebuilds the discovery index from the CLI.
- **Project instructions** — `AGENTS.md` / `CLAUDE.md`, loaded only in trusted projects (`--approve`); nested `AGENTS.override.md`/`AGENTS.md`/`CLAUDE.md` files are delivered as hash-deduped, 16K-capped hints on the tool result at the first touch of their subdirectory (ancestors joined root-first, never the system prompt).
- **External tools** — `rtk` (token-compressed CLI output) and `graphify` (codebase knowledge graph) are allowlisted, and a skill teaching each is seeded into your skills dir on start (see Skills above). See [docs/specs/external-tools.md](docs/specs/external-tools.md).

### Review, audit and debt — the three leanness skills

Three built-in skills that only ever report, and the tooling half of the leanness contract: the agent marks
what it deliberately deferred, and these turn the marks into something with an owner.

| | target | what you get |
|---|---|---|
| **`/review`** | a change | the diff **and its callers**: bugs, risk, scale, risky logic without a test, speed, lean |
| **`/audit`** | the repository | map first (README, build and deploy config, entry points, tests), then the same findings at repo scale, capped at 20 |
| **`/debt`** | the deferrals | `shortcut:` markers **and** the `TODO`/`FIXME`/`HACK` a codebase already carries, as a ledger with a trigger per row |

`/review src/store` reviews that path; a bare `/review` takes the uncommitted change, or the last commit when
the tree is clean. `/audit` takes a path, a package or a focus. `/debt` takes the one word to harvest.

**One finding shape, on purpose.** A review that reads like an essay does not get acted on, and a finding
without a fix is a complaint. Every finding in all three is a bold `**path:lines**` title and exactly four
bullets — `What this is` · `Problem` · `Fix` · `If we skip it` — grouped `Must fix` / `Should fix` /
`Nice to have`, most important first. `/review` opens with what the change does and the load it assumed and
closes with `Verdict:`; `/audit` opens with what the repo does and the flows it traced; `/debt` closes with
`N markers, M without a trigger.`

**Report-only is the feature.** None of them edits a file or runs anything that mutates: a review that fixes
its own findings is unfalsifiable, and a ledger the agent tidies up is not a ledger. They also refuse to
invent — `/review` re-reads the lines before writing a finding, `/audit` searches the whole tree and says
what it searched before calling anything dead, `/debt` never invents a trigger for a marker that names none.
A `shortcut:` comment that names its limit is a decision, not a finding.

**Where the markers come from.** The working style asks the agent to leave `shortcut: <the limit>, revisit when
<trigger>` in the code it wrote; `/debt` harvests those. The rate is low — measured, 1 run of 42 emitted one,
and it named no trigger — so `/debt` also reads the deferral words a repository already carries instead of
pretending the marker is a census.

**Headless too.** Since v0.8.2 `moca -p "/review src/store"` and an ACP `session/prompt` expand `/name` the
way the TUI does — one rule (`skills.ExpandCommand`), not a second copy that drifts.

**Make one yours.** `moca skills` lists every skill with where it came from. `moca skills fork review` copies a
built-in into `~/.config/moca/skills/review/`, and your copy shadows the built-in from then on — the three are
tuned against the eval corpus, so a fork is how you keep your own shape while the binary keeps moving.

### Self-managed skills

Self-managed project skills are an opt-in feedback loop: instead of relearning the same thing every session, moca can record a reusable working rule as an ordinary project file that later sessions read from their prompt. It writes them in-turn with the existing `write`/`edit` tools — no ninth tool, no session-end pass, no second model call — into `<repo>/.moca/skills/moca-<domain>/SKILL.md`, so a lesson learned once (the command that actually verifies a change, a build quirk, a convention you stated) lands in the repository with your code: `0644`, visible in `git status`, reviewable in a diff.

```jsonc
// ~/.config/moca/config.jsonc
{
  "skills": {
    "selfManaged": true,   // off by default; the only opt-in
    "recordNudge": true    // default: one end-of-run recording nudge (false = the mid-run hint)
  }
}
```

**What it records.** A rule the project's own tooling proved by running, a repeated pattern, or something you stated — never a statement about the code, a file inventory or one-off task detail. `auto: true` in the frontmatter marks the file as agent-maintained; the body is one rule per line:

```markdown
---
name: moca-build
description: Build and verify this repository
auto: true
---

# Build

- **when** verifying a change: `make test` is the gate — `go test ./...` misses the generated fixtures (×1, 2026-10-18)
- **when** touching the CLI contract: update docs/specs/SPECS.md in the same change (user, 2026-10-18)
```

**Using it.** With the switch on there is nothing to invoke — the agent records when it has something worth keeping, and `/remember <text>` makes it explicit, e.g. `/remember always run make vet before calling a change done`.

**The contract.** 12 rule lines per skill, 240 runes a line, 1500 a body, 8 auto skills per project, 2 new skills per run. Provenance is checked against the host clock, not the model's word: a new line starts `×1`, a line the agent later revisits unchanged bumps once to `×2`, and a `(user, …)` line comes only from `/remember <text>` (the TUI says so when the switch is off) and never expires. Detection is in-turn: a one-shot hint fires at a decision point — a guard refused the agent, a third identical command failure in a row, a steer, a recovery after a failed verification, or a cold repository's first green check — and the recording is a `write`/`edit` like any other. Since v0.7.1 the invitation lands at the **end of the run** by default: one nudge before the final answer asks for the record (or for one line saying nothing durable came up), and `"skills": {"recordNudge": false}` — in the user config or a trusted project file — brings back the mid-run hint instead.

**The files are yours.** While the switch is on, `write`/`edit` validate the exact bytes that would land:

- a skill you hand-wrote has no `auto: true`, and the agent cannot edit it unless your own typed text in that run names it — `/remember` counts, a `-p` prompt does not;
- the marker cannot be stripped, a skill the agent creates must be an auto skill, and a case-variant spelling of a path inside the skills dir is refused;
- a credential-shaped value is refused, and the caps check what a write *changes*, so an already-over-cap file stays editable;
- `shell` refuses the common redirect and `tee` targets into that directory — an interpreter can still write there, so the next session re-validates every stored auto skill at load and drops a contract-breaking one from the listing with one warning.

**Per project.** A trusted repository's `.moca/config.jsonc` can opt out — of the feature, of the end-of-run nudge, or of both — and can never opt in:

```jsonc
{
  "skills": {
    "selfManaged": false,   // this repository takes no part
    "recordNudge": false    // …or keep the feature and the mid-run hint only
  }
}
```

Both keys come from the project layer only when the repository is trusted, and a user's `recordNudge: false` outranks a project `true`.

A project's `true` is declarative: it warns you when your user config does not enable the feature, and never enables it alone. Project skills load only in a trusted workdir, so `-p` needs `--approve`; `moca acp` trusts by default, which makes an editor the widest learning surface. Plan mode never learns (writes stay in `docs/plans/`); `moca execute` does. In the prompt, auto skills are listed with `(auto)` and a read-only "fallible memory — verify against the repo" framing, and they never become `/name` slash commands.

**Expiry.** At an interactive start (TUI, ACP) a `×1` rule nobody confirmed for 90 days is dropped, and an auto skill left with only headings loses its `SKILL.md`; a `-p` run only reports what it would remove, and `(user, …)` rules never expire. Turning the switch off deletes nothing and takes effect in a new process — a resumed session keeps the prompt it started with, so one that began while the switch was on refuses auto-skill writes for its whole life. A committed `skills` block is a config error for moca older than v0.7.0 (strict decoding), so a team upgrades before committing `.moca/config.jsonc`.

## Non-goals (v1, probably forever)

subagents · hooks · LSP · image gen · voice · telemetry · binary plugin system

## Development

```bash
mise install        # provisions Go 1.27.4 (pinned once, in go.mod) and gopls
make build          # bin/moca, version-stamped from git describe
make test           # go test ./... -race -count=1
make vet            # go vet ./... + gofmt -l . (both must be clean — the CI gate)
make release        # six cross-compiled binaries in dist/ (linux, darwin, windows × amd64/arm64)
```

`make` falls back to `mise x go -- go` when `go` is not on the PATH; with mise, the same targets run as `mise run build|test|vet|fmt|release|clean`. Seven scripted harnesses sit beside the unit suites. Five are hermetic (no key, no network) and drive the built binary, so `make build` first: **skillgate** (`bash test/skillgate/run.sh` — the self-managed project skills contract end to end, 17 legs, including the write guard and its refusals), **goalgate** (`bash test/goalgate/run.sh` — `/goal` in tmux: work → continue → complete, pause, resume, crash recovery), **acpgate** (`bash test/acpgate/run.sh` — `moca acp` over stdio: a text turn, an approval, cancel, replay, close), **contextgate** (`bash test/contextgate/run.sh` — a growing read history against the 80% estimated-input ceiling: every work request measured independently, at least one compaction summary, the run complete, the provider key un-leaked), and **tuigate** (`bash test/tuigate/run.sh` — the TUI in tmux against a scripted provider: codemode receipts, `[`/`]` item navigation, the `Ctrl+/` and `/help` key reference, a resume, and the codemode-off rows). Two spend real model calls from the repo `.env` (also build first): the **eval corpus** (`bash test/evals/run.sh -n 3 -l <label>` — sixteen scenarios with per-run metrics recorded under `test/evals/results/`, baseline in `test/evals/BASELINE.md`; `bash test/evals/run.sh --selftest` checks every checker with no model at all) and the **ship gate** (`bash test/shipgate/run.sh` — §14, a real bug behind a failing test fixed end to end; the checker is `//go:build shipgate`, so plain `go test ./...` skips it).

## Docs

[`docs/specs/SPECS.md`](docs/specs/SPECS.md) — the single source of truth for design, specs, features and constraints · [`BENCHMARKS.md`](docs/BENCHMARKS.md) — every measured run, losses included · [benchmark dashboard](https://adeotek.github.io/coding-agent-bench/index.html) — moca vs OpenCode, Pi and Hermes Agent, live numbers with confidence intervals · [`docs/specs/external-tools.md`](docs/specs/external-tools.md) — rtk, graphify, skills, prompts · [`docs/themes/tui-theme-builder.html`](docs/themes/tui-theme-builder.html) — live TUI theme builder (emits a `tui.theme` block) · [`CONTRIBUTING.md`](docs/CONTRIBUTING.md) · [`SECURITY.md`](docs/SECURITY.md) · [`PRIVACY.md`](docs/PRIVACY.md) — what moca stores and transmits, credentials, retention and your choices.

## Status

Latest release: **[github.com/adeotek/moca/releases/latest](https://github.com/adeotek/moca/releases/latest)** · full history in the [changelog](CHANGELOG.md) · published benchmark numbers, losses included, in [BENCHMARKS.md](docs/BENCHMARKS.md).

**Experimental:** `codemode` (opt-in, bulk-workloads only — measured to lose on small tasks). Everything else in this README is the stable surface.
