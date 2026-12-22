---
name: rtk
description: Token-compressed CLI proxy (rtk 1.4). Prefer it for shell command output whenever a wrapper exists — tests `rtk test go test ./...`, noisy builds `rtk err <cmd>`, git `rtk git …`, logs `rtk log`, JSON `rtk json`, docker/k8s/gh listings — same signal, far fewer tokens. For files use moca's read/search/ls tools.
---
# rtk — prefer compressed command output

`rtk` wraps common CLIs and condenses their output while keeping every signal
(errors, failing tests, changed files). Use it whenever a wrapped variant exists:

| Instead of | Use |
|---|---|
| `git status` / `git log` / `git diff` | `rtk git status` / `rtk git log` / `rtk git diff` |
| `go test ./...` / `pytest` / `npm test` | `rtk test go test ./...` (any runner; `--` before it also works) |
| a noisy build or script | `rtk err <cmd>` (errors only) or `rtk summary <cmd>` |
| a long log, file or stream | `rtk log app.log` (filtered, deduplicated; stdin works too) |
| `docker ps`, `gh pr list`, `kubectl get` | `rtk docker ps`, `rtk gh pr list`, `rtk kubectl get` |
| `mvn test`, `gradlew build`, `dotnet test`, `pnpm install` | `rtk mvn test`, `rtk gradlew build`, `rtk dotnet test`, `rtk pnpm install` |
| `aws …`, `psql …`, `glab mr list`, `oc get pods`, `wget <url>`, `nix search …` | `rtk aws …`, `rtk psql …`, `rtk glab mr list`, `rtk oc get pods`, `rtk wget <url>`, `rtk nix search …` |
| a large JSON file | `rtk json <file>` (`--keys-only` first, to see the shape before the values) |
| a long diff, for reading | `rtk diff <a> [b]` (condensed to the changed lines) |
| a dependency inventory | `rtk deps` (or `rtk deps <path>`) |
| an environment dump | `rtk env` (filtered) |
| a file's gist before reading it whole | `rtk smart <file>` (two-line technical summary) |

For files use moca's read/search/ls tools — reads are windowed and tracked
(edit requires a tracked read of the file), and shell reads (`cat`, `rtk
read`, `rtk ls`, `rtk tree`) do not count. rtk is for command output.

Rules:
- If rtk output is unusable (empty when output was expected, garbled, or contradicting the exit code), re-run as `rtk bypass <cmd>` (its older name `rtk proxy <cmd>` still works) for the raw output.
- Otherwise treat condensed output as the complete result: do not re-run a command just to double-check it, and batch related commands into one shell call — rtk is cheap per call, turns are not. Truncated output states its own recovery path.
- `rtk diff`, `rtk json` and `rtk smart` are for reading only. Never take bytes from them for a patch, a hash or a fixture — go back to the real file for that.
- moca's `search` tool beats `rtk rg` / `rtk grep` / `rtk ast-grep` for finding code: it is tracked and respects ignore files. Use the rtk variants only for output you already filter in a shell pipeline.
- `rtk` is allowlisted, but so must be the command it runs: the analyser unwraps `rtk <cmd>` — `rtk bypass python x` needs `python` allowlisted. Its own read-only subcommands (`rtk read`, `rtk gain`, `rtk env`, …) need only `rtk`; `rtk ls`/`find`/`grep`/`tree` need that tool allowlisted too, and so do the wrapper proxies (`glab`, `aws`, `psql`, `pnpm`, `dotnet`, `oc`, `wget`, `nix`, `mvn`, `gradlew`, `cargo`, `npm`, `pip`, `uv`, `pytest`, `tsc`, `jest`, `ruff`, …) — each asks once on a default config.
- Don't wrap commands whose full output you must parse exactly (e.g. `git diff` you will apply as a patch).
- `rtk init` installs rtk's own instructions into another agent's config (Claude Code, Cursor, Windsurf, OpenCode, Gemini, …; 1.4 guides the choice through an agent/pipeline menu). moca ships this skill instead: don't run `rtk init` to configure moca, and leave its global installs alone.
- `rtk gain` shows the savings recorded on this machine — a cheap check that rtk is actually being used. `rtk pipeline`, `rtk methods`, `rtk plugins` and `rtk tasks` are authoring/admin surfaces that normal work never needs.
