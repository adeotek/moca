# External tools — rtk, graphify, and the skills ecosystem

moca integrates command-line tools through two mechanisms: the shell
allowlist (`shell.allow` in the config; defaults in `internal/config`) and
skills (SKILL.md directories the model discovers and reads). No plugin API:
a tool is available when its command is allowlisted, and its usage guidance
ships as a skill.

## rtk

`rtk` (token-compressed CLI proxy) is in the default allowlist and ships a
seeded standard skill (`internal/skills/seed/rtk/`, planted in
`~/.config/moca/skills/rtk/` on start when missing — see below) teaching the
model to prefer `rtk <cmd>` variants.

The seeded skill is kept current with **rtk 1.4.0** (re-verified 2026-12-22
and again 2026-12-25 — latest stable still 1.4.0 — against the latest
Homebrew/GitHub release and `rtk --help`): it documents the
wrapper families, and the 1.3 read-side surface the earlier text missed — `rtk log`,
`rtk json --keys-only`, `rtk diff`, `rtk deps`, `rtk env`, `rtk smart`, `rtk gain`,
`rtk bypass` (with `proxy` as the deprecated alias) — plus the 1.3.0 `nix` wrapper
(`rtk nix search …` filtered, every other nix command passed through) and the
standing rule that `rtk init` configures *other* agents (1.4 guides the choice
through an agent/pipeline menu) and is not how moca is set up. 1.4.0 itself
changed no taught wrapper: its full `rtk --help` is byte-identical to 1.3.0's,
and the release is the `init` menu, telemetry/tracking internals and bug fixes.

The shell analyser unwraps rtk so it cannot launder a non-allowlisted
command:

- `rtk <cmd> …` (e.g. `rtk git status`, `rtk docker ps`) is checked as both
  `rtk` **and** `<cmd>` — the wrapped command must be allowlisted too.
- `rtk test`, `rtk err`, `rtk summary`, `rtk run`, `rtk bypass` and its
  deprecated alias `rtk proxy` run the command given as their first argument
  (after `--` also works): that command is what gets checked.
- Shell command strings (`rtk run -c '…'`, `--shell`) and unknown options
  are refused — the analyser cannot see inside them; on rtk 1.2.1 the
  string form is the option-*before*-command shape (`rtk run -c …`,
  `rtk test --shell sh …`), which is the refused one (a later `--shell …`
  after the command word is literal argv — spy-probed; `rtk bypass` has no
  command-string option at all).
- rtk's own read-only machinery (`rtk read`, `rtk gain`, `rtk json`,
  `rtk deps`, `rtk log`, `rtk smart`, …) is allowed as plain `rtk`.
- Subcommands that proxy a native binary (`rtk ls`, `rtk tree`, `rtk find`,
  `rtk grep`, `rtk rg`, `rtk ast-grep`, `rtk wc`, `rtk diff`) are checked as
  that binary too: rtk forwards the tool's flags (`rtk find … -exec …` runs
  the command, `rg --pre`, `ast-grep -U`, `tree -o` run or write), so they
  must pass the allowlist exactly as when run directly. On the default
  allowlist only `tree` and `ast-grep` ask.
- Subcommands that write configuration or other agents' hook files
  (`rtk init`, `config`, `trust`, `untrust`, `learn`, `telemetry`) ask once
  (as `init`, `config`, …) instead of running silently.

The subcommand classes are captured from the real CLI (rtk **1.4.0**,
re-checked 2026-12-22 — 1.4.0 adds no subcommand over the 1.3.0 list (the full
`rtk --help` is identical) and moves no class; 1.3.0 adds exactly one subcommand
over the 1.2.1 list,
`nix`, a native-binary proxy (nix search is filtered, the rest passes through)
that stays on the generic rule so `nix` must be allowlisted, and moved no
class; 1.2.1 is a bugfix release (cargo prefix routing, proxy/hook fixes) and
moved no class from the 1.2.0 capture; the 0.51.0 and
1.1.0 captures moved none either; 1.2.0 renames `proxy` to `bypass` — the old
name is a deprecated alias that behaves identically — and adds `bypass` to the
run class, so `rtk bypass <cmd>` is checked as `rtk` **and** `<cmd>` and an
allowlist rule for the subcommand cannot launder what it wraps; the expanded
proxy/runner set, `glab aws psql pnpm dotnet oc wget mvn mvnd gradlew cargo npm
pip uv go pytest tsc jest ruff`, and the authoring subcommands, `pipeline
methods plugins tasks`, deliberately fall into the generic rule and must pass
the allowlist as their own word; `llm-proxy` starts a daemon and is generic for
the same reason) in `internal/permissions/rtk.go` — re-check them when the
documented rtk version changes.

On Windows the best-effort analyser unwraps rtk on the same rule, without a
quoting model or option tables; the Unix analyser stays the reference.

## graphify

**Current: byte-identical to graphify 0.9.133** — `SKILL.md` plus the eight
`references/*.md` match the wheel's `claude` bundle by sha256 (verified
2026-12-25 against PyPI `graphifyy` 0.9.133; 0.9.133's bundle is byte-identical
to 0.9.132's, which is byte-identical to 0.9.130's, so the seed files did not
change since the last re-generation). The
history below records the last re-generation and is kept for the "what changed and why" trail.

`graphify` (codebase knowledge graph) is in the default allowlist, and its
skill is seeded like rtk's: on start moca plants the bundled copy (graphify
**0.9.133**: `SKILL.md` + the eight `references/*.md`, the `claude` bundle the
moca platform entry reuses — Apache-2.0 OR MIT; re-checked against 0.9.133 on
2026-12-25 (byte-identical to 0.9.132, itself byte-identical to 0.9.130);
re-generated from 0.9.130 on
2026-12-15 — one file moved from the 0.9.125 seed: `SKILL.md` adds the terse
structural commands (`graphify def`, `callers`/`callees` with `--depth`,
`chain`, `importers`, `tests`, `outline`), the `callers` rg cross-check note
and the fast-path description wording; the eight references are byte-identical;
0.9.125 moved nothing from 0.9.114 (the 2026-12-03 re-check was
byte-identical); the 0.9.114 seed moved three files from the 0.9.108 seed:
`SKILL.md`, `extraction-spec` and `exports` — a dispatched file with no
coverage entry, or 0 lines, is now treated as unread: whatever was guessed
from its name is dropped and the file is retried on the next `--update`
(#2225), the extraction spec requires a coverage entry for every file and
never lets a node come from a filename alone, and the MCP server gains the
`get_section` tool; the other five references are byte-identical; the 0.9.108
seed itself moved five files from 0.9.97: `SKILL.md` and `extraction-spec`, `hooks`, `query`, `update` — the
trusted `graphify-out/.graphify_root` scan root in place of in-prompt path
substitution, `--force`, Unicode-aware node IDs, the source-read freshness
check, the hub bypass check and the partial-list cleanup) in
`~/.config/moca/skills/graphify/` when
nothing exists at that path. An existing skill — yours, or an empty directory
kept as an opt-out — is never touched, and moca never refreshes it on its own:
run `moca update skills` after upgrading (bundled files follow the binary, your
own files are kept), or replace it with one of the routes below.

    graphify install --platform moca

writes the skill to `~/.config/moca/skills/graphify/` (honoring
`$XDG_CONFIG_HOME`; `--project` targets `<repo>/.moca/skills/graphify/`).
Contributed upstream in
[Graphify-Labs/graphify#4174](https://github.com/Graphify-Labs/graphify/pull/4174) —
it works from a graphify build that includes that PR; until it lands in a
graphify release, install the skill manually. The 0.9.133 release (2026-12-23)
still lists no `moca` platform (`graphify install --help`; the upstream PR is
open), so the manual route stands. Copy it — symlinked skill
directories are skipped by design (skill bodies load through the read
jail):

    mkdir -p ~/.config/moca/skills
    cp -r ~/.claude/skills/graphify ~/.config/moca/skills/

Any platform's install output works as the source (`graphify install
--platform claude` writes `~/.claude/skills/graphify/`, `--platform pi`
writes `~/.pi/agent/skills/graphify/`, `--platform opencode` writes
`~/.config/opencode/skills/graphify/`). With the skill in place, questions
about a repo that has `graphify-out/graph.json` can be answered with
`graphify query "…"`.

## Seeded skills

`rtk` and `graphify` are standard skills that moca creates, not built-ins: on
start, for each one, if nothing exists at `~/.config/moca/skills/<name>`
moca writes the bundled copy there, otherwise it does nothing — so edits and
overrides survive every update. `moca update skills [--check]` is the explicit
refresh: bundled files that differ are rewritten (atomically, per file), a
bundled file you deleted comes back, files you added are kept and named, and a
symlinked skill is reported instead of written through. (The built-ins —
`create-command`, `self-configure`, `self-knowledge` — are the opposite:
re-extracted for each binary version, see SPECS §12.) Deleting a seeded skill
brings it back on the next start; keep an empty `~/.config/moca/skills/<name>/`
to opt out. A seeded skill is left out of the system prompt on a host where its
CLI is not on `PATH`.

## Skills and prompts from other tools

**Skills** — copy a skill directory into `~/.config/moca/skills/` (global)
or, in a trusted project, `<repo>/.moca/skills/`. Name, description and
absolute path go into the system prompt; the model loads the body with
`read` when the description matches the task. Any SKILL.md written for pi,
Claude Code or OpenCode loads unchanged — the corpus in
`internal/skills/testdata/ecosystem/` proves it (provenance and licenses in
its `SOURCES.md`).

**Prompts** — `~/config/moca/prompts/<name>.md` becomes `/name` in the TUI
(project prompts at `<repo>/.moca/prompts/`, trusted projects only).
Frontmatter is optional: `description` and `argument-hint` are shown by
`/help`; `$ARGUMENTS` / `$@` expand to all arguments and `$1`…`$9` to
positional ones. Claude Code command files and pi prompt templates drop in
unchanged.
