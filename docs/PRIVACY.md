# moca — privacy statement

**Last updated: 2026-12-14**

moca (Mo Coding Agent) is an open-source, local command-line coding agent distributed from
<https://github.com/adeotek/moca> under the MIT licence. This statement explains what the moca
program does and does not do with your data: what it stores, what it transmits, to which
third-party services, how credentials are handled, how long data is kept, and how you can control
or delete it.

moca is a client program, not a service. The maintainer operates no server, proxy or relay behind
it and receives no data from your use of moca.

## In short

- **No accounts, no telemetry.** moca has no sign-up, no usage analytics, no crash reporting, no
  advertising identifiers, and no automatic update or "phone home" checks. The only outbound
  connections are the ones described under
  [What is transmitted](#what-is-transmitted-and-to-whom) — made to
  the AI providers, search providers, MCP servers and (for `moca update` only) GitHub that you
  configure or invoke.
- **Everything it records is local, plain-text and owner-only.** Session transcripts, prompt
  history, diagnostic logs and pre-edit snapshots live on your machine under your home directory,
  readable only by your OS user (files `0600`, directories `0700`).
- **Prompts and code context go to the AI provider you choose.** Every model request sends the
  system prompt, your prompts and the context the agent has gathered — including file contents it
  read, shell output, search results and fetched web pages — to the provider configured for the
  session. It is not sent to the maintainer.
- **Credentials stay on your machine** and travel only to the service they belong to.

## What moca stores on your machine

moca follows the same layout on every platform (on Windows `~` is your user-profile directory):
`~/.config/moca` (or `$XDG_CONFIG_HOME/moca`), `~/.local/share/moca` (or `$XDG_DATA_HOME/moca`),
`~/.local/state/moca` (or `$XDG_STATE_HOME/moca`).

### Configuration directory — `~/.config/moca`

| Path | Permissions | Contents |
|---|---|---|
| `config.jsonc` | your file | Your settings: provider and model, optional `providers.<name>.baseUrl`, permission rules and mode, MCP server definitions (command/args/env/url/headers), web-search provider, `log.level`, `snapshot.retentionDays`. `apiKey` fields must be `env:VAR` references — literal keys are rejected. |
| `.env` | optional, user-created (plain text; moca recommends `chmod 600`) | Environment variables loaded at startup — typically provider keys referenced by `env:` entries. moca reads it and never writes or empties it. |
| `auth.json` | `0600` (directory `0700` when moca creates it) | The credential store: OAuth token records (access token, refresh token, expiry, account id, issued client id, retained ID token, account email, granted scopes), provider API keys stored with `/login` or `moca login`, and a random opaque per-host id (`hostId`, a `urn:uuid:` used as OpenAI's "Sign in with ChatGPT" `ext_agent_host_id`; it is not a credential). Written atomically, with an `auth.json.lock` file for cross-process locking. |
| `prompts/` | user files | Prompt templates you saved (each becomes a `/name` command). |
| `skills/` | user files | Your global agent skills. On first start moca also seeds the two bundled `rtk` and `graphify` skills here unless something already exists at that path. |

### Data directory — `~/.local/share/moca`

| Path | Permissions | Contents |
|---|---|---|
| `sessions/<date>-<slug>-<id8>.jsonl` | file `0600`, dir `0700` | The append-only session transcript. It holds the full system prompt (fixed text, project instructions from `AGENTS.md`/`CLAUDE.md`, the skill index, MCP server names, and an environment block with the workdir path and config/skills paths, OS and architecture, date, git branch/state and moca version), every user prompt, model output and thinking, every tool call and its result (file contents read, search matches, shell command output, fetched web pages, MCP results), compaction summaries, token usage and cost, provider/model/effort and permission-mode changes. |
| `snapshot/<sha256>` | `0600` | Pre-edit content of files the agent edits (clean git-tracked files are skipped). Used by `/undo`. |
| `overflow/<id>/…` | `0600` files, `0700` dirs | The full text of tool outputs that exceeded the model-facing size cap (the model gets a truncated copy plus a pointer). |
| `history.jsonl` | `0600` | Prompt history for TUI recall, per working directory. Messages over 8 KiB or containing control bytes are not stored. |
| `trust.json` | `0600` | Working directories you marked trusted (so project resources may load). |
| `mcp-index.json` | `0600` | Cached MCP tool names, descriptions and annotations plus a config hash. No tool schemas. |
| `models-cache/<provider>.json` | `0600`, 24 h TTL | Provider model-list metadata only (ids, context windows, prices, effort levels). No prompts, responses or keys. |
| `builtin-skills/<hash>/` | `0700`/`0600` | The embedded skills extracted per binary version; `moca prune` removes stale extractions. |

### State directory — `~/.local/state/moca`

| Path | Permissions | Contents |
|---|---|---|
| `logs/<YYYY-MM-DD>-<pid>.log` | `0600`, dir `0700` | Diagnostic log, one file per TUI / `-p` / `acp` process. **Metadata only**: process and session events, token counts, durations, model names, tool names, approval answers and error classes. Prompts, model output, tool inputs/outputs, file contents, shell command text, search queries and credential values are never written. A redaction pass additionally masks attribute names containing `key`/`apikey`/`token`/`secret`/`password`/`authorization`/`cookie`. Set `log.level` to `off` (or `MOCA_LOG=off`) and no log file is created. |

### Project-local files in the working directory

moca can write to the repository you point it at, under the permission rules you control:

- `.moca/config.jsonc` — project-scoped permission rules persisted when you answer "allow always",
  MCP approvals, and `skills` opt-outs;
- `.moca/skills/<name>/SKILL.md` — self-managed skills, only when you enable `skills.selfManaged`
  and the workdir is trusted;
- `.moca/prompts/` — saved project commands (written only with your approval).

These are ordinary repository files: if you commit them, they are shared like any other commit.
Project resources (`.moca/`, `AGENTS.md`/`CLAUDE.md`, project MCP configs, project skills) are only
loaded when the working directory is trusted.

## What is transmitted, and to whom

moca talks directly from your machine to the endpoints described here; it does not route anything
through the maintainer. **The services you configure are independent controllers** of what they
receive, and their own privacy policies and terms apply.

### The AI provider of the session

Each model request sends the following to the provider configured for the session (its default
endpoint or the `baseUrl` you set):

- the system prompt and the conversation built so far: your prompts, the model's replies and
  thinking (when replayed), every tool call and tool result — **including source-code context and
  any file contents the agent read, search hits, shell command output, fetched web pages and MCP
  results** — plus compaction summaries;
- the tool definitions, model id, effort level and generation limits;
- the credential (an `Authorization` or `x-api-key` header for that provider) and
  `User-Agent: moca/<version>`.

Two providers receive extra routing or attribution headers. The OpenCode Go tier receives a stable
per-conversation `x-opencode-session` header (its API requires one). OpenRouter receives
`X-OpenRouter-Title: moca`, `HTTP-Referer: https://github.com/adeotek/moca` and `x-session-id`.

Built-in provider integrations in the current release and their default endpoints:

| Provider | Default endpoint | Notes |
|---|---|---|
| `anthropic` | `https://api.anthropic.com` | API key only. Anthropic does not permit third-party subscription OAuth; moca rejects `auth: "oauth"` for it. |
| `openai` | `https://api.openai.com/v1` | API key, or browser sign-in to a ChatGPT subscription (Sign in with ChatGPT) — see below. |
| `opencode-go` | `https://opencode.ai/zen/go` (Anthropic-messages) / `https://opencode.ai/zen/go/v1` | OpenCode Zen. |
| `opencode` | `https://opencode.ai/zen/v1` | OpenCode Zen, pay-as-you-go tier (OpenAI-completions). |
| `openrouter` | `https://openrouter.ai/api/v1` | OpenRouter. |
| `ollama` | `http://localhost:11434` (or your `baseUrl` / `$OLLAMA_HOST`) | A local or LAN model server; opt-in, needs no key. Nothing leaves your network unless you point it elsewhere. |
| custom | the `baseUrl` you configure | Any OpenAI- or Anthropic-compatible endpoint (vLLM, LM Studio, a proxy…). |

**Model-list discovery.** At session start and when you refresh model lists, moca requests the
model catalogue from every configured provider for which a credential is available (each
provider's `/models`-style endpoint, with the credential and the same User-Agent). A configured
Ollama server is queried for its installed models. The answers (ids, windows, prices, effort
levels) are cached locally — metadata only.

**Subscription sign-in (OpenAI, "Sign in with ChatGPT").** If you choose subscription login for
`openai`, moca opens your browser at OpenAI's authorization page (`https://auth.openai.com/...`),
receives the redirect on a loopback HTTP listener on `127.0.0.1` (or accepts a pasted code on a
headless machine), exchanges the code at OpenAI's token endpoint, validates the ID token against
OpenAI's JWKS, and stores the returned tokens and account email in `auth.json`. The opaque per-host
id (the stored `hostId`) is sent on authorization. Your password is entered only on OpenAI's
pages — moca never sees it. Access tokens are refreshed against the token endpoint (rotated
refresh tokens are serialized across moca processes); `moca logout openai` makes a best-effort
revocation call before clearing the local entry.

### Web access — `fetch` and `search`

- **`web fetch`** performs an HTTP `GET` from your machine to the URL the model asks for (with
  `User-Agent: moca (+https://github.com/adeotek/moca)`; no cookies or credentials). The page
  content returns to the model as a tool result and therefore becomes part of the next provider
  request. Fetches to private, loopback, link-local or cloud-metadata addresses require your
  approval every time, per host, and a redirect to another host always asks again.
- **`web search`** sends the search query (and result count) to a search provider: **Tavily**
  (`https://api.tavily.com/search`) by default — in keyless mode unless you configure a key — or
  **Exa** (`https://api.exa.ai/search`), which requires a key. Provider choice is
  `web.search.provider`; keys must be `env:` references.

### MCP servers

moca starts and contacts only the MCP servers you declare (in your config, or in a trusted
project's `.moca/config.jsonc` / `.mcp.json` / `opencode.json[c]` / `.pi/mcp.json`). A stdio server
runs as a local child process; an HTTP server is called at the URL and with the headers you
configure. moca sends tool-call arguments and receives tool results and the server's tool
descriptions; the server — and anything behind it — is a third party you have chosen. Servers
start on first use and stop after the idle timeout.

### GitHub — only when you ask for an update

`moca update` (and `moca update --check`) reads
`https://api.github.com/repos/adeotek/moca/releases` and downloads the release archive and
`checksums.txt` from GitHub. `GITHUB_TOKEN` / `GH_TOKEN`, if set in your environment, is sent to
the GitHub API host only, to raise the rate limit. The `install.sh` / `install.ps1` scripts
likewise download release assets from GitHub. Nothing contacts GitHub otherwise.

### ACP sessions

When an editor drives moca over the Agent Client Protocol (`moca acp`), the editor supplies
prompts and the working directory; moca sends the same kinds of requests to the configured
provider and stores sessions in the same local directories. The connected client can read session
history over the local stdio channel (`session/load`) and delete a session.

### What is not shared

moca has no telemetry, analytics, crash-reporting, advertising or data-broker integration, and no
third-party SDKs. Nothing is sold or shared with the maintainer or with anyone you did not
configure. The only sharing is with the services listed above, and in whatever you choose to
export or commit (session files, `.moca/`, your own notes).

## Credential handling

- **Where credentials come from.** Provider API keys come from an environment variable named by an
  `env:` reference (your shell or `~/.config/moca/.env`), or from `auth.json` after `/login` or
  `moca login <provider>` — a stored key wins over an env reference. OAuth tokens live only in
  `auth.json`. Literal keys in `config.jsonc` are rejected by config validation.
- **Where they are sent.** Only to the service each credential belongs to: the provider's request
  endpoint (and its model-list and OAuth endpoints), the search provider (`Authorization` or
  `x-api-key`), or an MCP server whose configured `headers` you set. A credential is never placed
  in a request body, a tool result, a session transcript or a snapshot.
- **Not logged.** The diagnostic log never records credential values, and its redaction pass masks
  secret-shaped attribute names.
- **Storage is plain text and owner-only — not encrypted.** `auth.json` is written atomically with
  mode `0600` in a `0700` directory (when moca creates the directory); it is not kept in an OS
  keychain and not encrypted at rest, so anyone who can read your user account or its backups can
  read it. `~/.config/moca/.env`, if you use it, is likewise plain text — keep it out of version
  control and at `0600`.
- **Logging out.** `moca logout <provider>` (or `/logout` in the TUI) attempts a remote revocation
  for an OAuth subscription session (bounded to 15 seconds; a failure is a warning) and then
  deletes the provider's stored token and API key. Deleting `auth.json` clears every stored
  credential. `moca login <provider> --api-key` stores a key without validating it over the
  network.
- **What moca cannot protect.** Anything the agent reads within the permissions you grant enters
  the transcript and the next provider request — including secrets in files or command output. The
  permission rules and approvals (not secret-scanning) are the boundary: keep credentials out of
  what you let the agent read, or deny those paths and commands.

## Retention and deletion

**Automatic retention.** At startup moca removes snapshot blobs, overflow directories and
diagnostic logs older than `snapshot.retentionDays` (default **30 days**; `0` keeps them forever).
Nothing else is aged out automatically: session transcripts, prompt history, `trust.json`,
`mcp-index.json` and `models-cache/` stay until you delete them. `moca prune` removes only stale
built-in skill extractions left by previous versions — never sessions, snapshots, history or
config.

**Deleting locally.**

- one session: `/sessions` in the TUI, `ctrl+d` on a row (with confirmation; refused for a session
  currently open in a process), or the ACP `session/delete` method, or delete the `.jsonl` file;
- everything: delete the files or the whole directories —
  `~/.config/moca` (config, `.env`, `auth.json`, prompts, skills),
  `~/.local/share/moca` (sessions, snapshots, history, trust, caches, overflow),
  `~/.local/state/moca` (logs);
- full uninstall: `install.sh --remove-data` (Linux/macOS) or `install.ps1 -RemoveData` (Windows)
  removes the binary and those three directories. A Homebrew, Scoop or WinGet install is
  uninstalled by its package manager, which leaves the data directories for you to remove as
  above;
- project files: delete the repository's `.moca/` directory (and remove it from git if you
  committed it);
- credentials alone: `moca logout <provider>` / `/logout`, or delete `auth.json`.

**What moca cannot delete.** Anything already transmitted to a third-party provider (AI, search,
MCP) is held under that provider's own policies and retention; moca has no control over it and
cannot delete it for you — use the provider's account controls or contact the provider. A local
transcript does not expire on its own: delete it when you no longer need it.

## Your choices

- **Pick the provider, or keep it local.** You decide which provider and model each session uses,
  and may point a provider or custom entry at an endpoint you control. Using `ollama` on a local
  or LAN server keeps prompts and code context on your network.
- **Decide what the agent can reach.** Permission modes (`ask`, `auto`, `plan`, `yolo`), rule lists
  and per-action approvals govern reads, writes, shell commands, web access and MCP calls. Project
  resources (`.moca/`, `AGENTS.md`/`CLAUDE.md`, project MCP configs) load only in a trusted working
  directory; `-p` trusts nothing unless you pass `--approve`. Choosing `yolo` lifts those checks
  explicitly, on your flag.
- **Manage credentials yourself.** Use environment variables instead of `auth.json`, skip `/login`,
  log out when done, or delete `auth.json`.
- **Limit what stays behind.** Set `log.level` to `off` for no diagnostic log; tune
  `snapshot.retentionDays`; delete sessions via `/sessions` or the directories above.
- **Choose your search provider.** `web.search.provider` selects Tavily or Exa; a key is optional
  for Tavily and required for Exa.
- **Declare only the MCP servers you want.** Servers you do not list are never started.
- **Update on your terms.** moca never checks for or installs updates on its own; run `moca update`
  (or `moca update --check`) when you choose. Package-manager copies refuse self-update so the
  package manager stays in charge.
- **No telemetry to opt out of.** There is nothing to disable because none is collected.

## Contact, scope and changes

This statement covers the moca program (`cmd/moca`, its built-in skills and the release
installers) as published at <https://github.com/adeotek/moca>. It does not cover third-party
services you connect it to, nor forks or modified builds made by others. Questions and
corrections: open an issue at <https://github.com/adeotek/moca/issues>; security reports: the
private advisory channel in [`SECURITY.md`](SECURITY.md). Technical detail behind every
claim here lives in [`specs/SPECS.md`](specs/SPECS.md) (config §4, providers and
credentials §6, tools §10, sessions and snapshots §13, diagnostic log §13.5).

Changes to this statement are tracked in the repository's git history; the date above is updated
when its content changes.
