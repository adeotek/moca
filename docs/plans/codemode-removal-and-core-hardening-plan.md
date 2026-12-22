# Plan: Remove `codemode` & Harden the 8-Tool Core and System Prompt

- **Status:** Draft (2026-12-21) — awaiting operator approval before execution.
- **Branch:** `chore/codemode` (or a dedicated follow-up branch for Part 2 after Part 1 merges).
- **Normative references:** [SPECS.md](../specs/SPECS.md), [MIXED-R2-RESULT.md](../../test/evals/codemode-campaign/MIXED-R2-RESULT.md), [BASELINE.md](../../test/evals/BASELINE.md)
- **Prior handoff:** `docs/plans/codemode-default-ninth-tool-handoff.md` (records the `mixed-r2` FAIL verdict and root-cause analysis).

---

## 1. Objective & Phased Structure

Following the predeclared `mixed-r2` FAIL verdict (Clauses 2 and 3 failed; +550 tok/turn always-on prefix tax regressed everyday cost by +10% with 0/50 codemode calls and 11/97 triage spillover), this plan executes two clean, independently verifiable parts:

1. **Part 1 — Complete `codemode` removal (keeping the journal & Windows containment):** Remove the Wasm reactor, `wazero`, `internal/codemode`, codemode tools/stage lane, config/CLI/TUI/ACP toggles and receipts, and variant prompts — restoring the lean **8-tool default** while preserving the always-on **changeset journal**, direct `shell`/`mcp` live journaling, and Windows process containment/locking.
2. **Part 2 — Evidence-backed hardening of the 8 tools, harness, and system prompt:** Fix concrete reliability bugs and token leaks identified directly in the codebase and across 246 `mixed-r2-off` transcripts + `BASELINE.md`, split cleanly into:
   - **Part 2A (Tool & harness implementation fixes):** zero changes to `schemas.golden.json` and zero prompt-cache resets.
   - **Part 2B (System prompt tightening & solve-rate rules):** shrink the always-on system prompt by ~300–400 tokens/turn while adding targeted reliability rules (e.g., domain-boundary testing, no narration-only turns), verified with A/B evals against Part 2A.

**Discipline:**
- **No commits without explicit user approval.** Update `SPECS.md`, self-knowledge mirrors, and `-tags counts` (`AGENTS.md` Go-file count, `SPECS.md` §15 package/test counts) in the same commit as every change.
- **Keep the 8 tool schemas frozen** (`internal/tools/testdata/schemas.golden.json`). Any schema-breaking addition (e.g., new parameters on `ls`/`search`) is explicitly deferred to v2.
- **Separate Part 1 from Part 2 commits** so removal can be verified cleanly on its own before measuring Part 2's eval delta.

---

## 2. Critical Invariants & Pre-Deletion Coupling Audit

### 2.1 MUST STAY (preserved intact through Part 1 & Part 2)

1. **Always-on changeset journal:** `internal/session/journal.go` (including `BeginLive`, `EffectIntent`, `EffectOutcome`, crash reconciliation, retirement), `internal/agent/changeset_journal.go`, `internal/tools/journal.go`, `internal/tools/directjournal.go`, and the direct-tool journal wiring in `internal/tools/write.go`, `edit.go`, `shell.go`, and `internal/mcp/tool.go`.
2. **Windows containment & cross-process locking:** `internal/tools/shellrun_contain_windows.go`, `internal/tools/shellrun_contain_unix.go`, `internal/session/lock_windows.go`, `internal/flock/`, and their tests (`test/windows/win-test.ps1` S1–S4).
3. **Plan-mode confinement:** `internal/tools/plan.go` (`planAllows`, `planWriteRefusal`).
4. **Frozen 8-tool surface:** `Builtins()` in exact order `read, write, edit, shell, search, ls, web, mcp`; `internal/tools/testdata/schemas.golden.json` unchanged.
5. **Legacy session safety (Phase 3B resume policy):**
   - Keep `session.RawHeaderCodemodeKeys` donor-key refusal.
   - Keep decode-only `CodemodeSurface` on `session.Header` and decode tolerance for `session.TypeCodemodeToggle` (metadata only; no writer remains).
   - Resume accepts `""` (pre-upgrade 8-tool off sessions, including Branch 3C sessions with ignored `codemode_toggle` entries); refuses `"exclusive-surface/1"`, `"mixed-stage-surface/1"`, and unknown surfaces without writing repair bytes or reconciling their journals.
   - Historical transcripts with old `codemode` tool calls/results remain readable as generic tool rows in TUI/ACP replay.

### 2.2 Hidden Coupling Traps (MUST extract BEFORE deleting codemode files)

A static dependency audit revealed **four helpers living inside codemode files that the 8 direct tools depend on**. Deleting `internal/codemode/**`, `stage.go`, or `codemode.go` without moving these first will break builds or regress FIFO safety:

| Helper / Symbol | Current Location | Direct-Tool Callers | Required Move (Step 1.1) |
|---|---|---|---|
| `OpenRegularFile` | `internal/codemode/open_unix.go`, `open_other.go` | `internal/tools/{read,write,edit,readtracker,directjournal}.go` (FIFO-safe `O_NONBLOCK` open) | Move to `internal/tools/open_unix.go` and `internal/tools/open_other.go` (unexported `openRegularFile`), plus its Unix FIFO test from `internal/codemode/local_unix_test.go` |
| `sumHex` | `internal/tools/stage.go:1136` | `internal/tools/directjournal.go:103` | Move to `internal/tools/directjournal.go` |
| `settleShell` | `internal/tools/codemode.go:836` | `internal/tools/shell.go:186` | Move to `internal/tools/shell.go` (or `directjournal.go`) |
| `effectNotStarted`, `effectRefused`, `effectCompleted`, `effectUnknown` | `internal/tools/codemode.go:610-613` | `internal/tools/tool.go:247-250` (`Effect*` constants used by `internal/mcp/tool.go` & `shell.go`) | Define directly in `internal/tools/tool.go` (or `journal.go`) |

---

## 3. Part 1 — Complete `codemode` Removal

Execute Steps 1.1 → 1.5 in order, compiling and testing affected packages after each step.

### Step 1.1 — Extract retained helpers from codemode into `internal/tools/`

- Copy `internal/codemode/open_unix.go` and `open_other.go` into `internal/tools/open_unix.go` and `internal/tools/open_other.go` (unexported `openRegularFile`), and port the Unix FIFO non-blocking open test from `internal/codemode/local_unix_test.go` into `internal/tools/read_fifo_test.go` (or a sibling Unix test).
- Update `internal/tools/{read,write,edit,readtracker,directjournal}.go` to call `openRegularFile` and drop `"github.com/adeotek/moca/internal/codemode"`.
- Move `sumHex` from `internal/tools/stage.go` into `internal/tools/directjournal.go`.
- Move `settleShell` from `internal/tools/codemode.go` into `internal/tools/shell.go` (removing its `ActiveClockExpired` branch once `ActiveClock` is deleted in Step 1.2; keep `context.DeadlineExceeded` / `TimedOut` / `Canceled` / `Started` mapping intact) and define `EffectNotStarted`, `EffectRefused`, `EffectCompleted`, `EffectUnknown` directly in `internal/tools/journal.go` (or `tool.go`).
- Verify `rg 'internal/codemode' internal/tools/` only matches `codemode*.go` and `stage*.go`.

### Step 1.2 — Delete engine, Wasm reactor, CI workflow, `wazero`, and codemode tools

- **Delete:**
  - `internal/codemode/**` (entire package + `reactor/qjs-moca-reactor.wasm`, `moca_host.c`, `build.sh`, `BUILD.md`).
  - `.github/workflows/reactor.yml`.
  - `internal/tools/codemode.go`, `codemode_display.go`, `codemode_display_test.go`, `codemode_mcpindex_test.go`, `codemode_receipt.go`, `codemode_receipt_test.go`, `codemode_spec_test.go`, `codemode_steer_test.go`.
  - `internal/tools/stage.go`, `internal/tools/stage_test.go`.
- **Run `go mod tidy`** — verify `github.com/tetratelabs/wazero` is completely gone from `go.mod` and `go.sum`.
- **Clean dead codemode-only seams in `internal/tools/`, `internal/mcp/`, `internal/permissions/`, `internal/provider/`:**
  - `internal/tools/tool.go`: remove `Result.CodemodeDisplay`, `MCPProxy`, `MCPIndex`, `MCPHit`, `MCPToolInfo`, `MCPIndexError`, `ActiveClock` / `WithActiveClock` / `ActiveClockFrom` / `PauseActiveClock` / `ActiveClockExpired`, `WithMCPBeforeDispatch` / `MCPBeforeDispatch`, `ReadRoots`, `Env.MCP`, `Env.Interrupt` (and `Interrupted`/`InterruptedResult` if unused after removing the outer-batch codemode guard), `Env.CaptureCodemodeDisplay`, `Env.codemodeDisplay`, `Registry.Unregister`, `insertJSONField` (keep `AppendNotice` / `appendHint` plain-text path). Keep `MCPFact`/`WithMCPFact`/`ReportMCPFact` only if `mcp/tool.go` needs it, otherwise simplify `mcp/tool.go` to a local `fact` struct since no external sink listens anymore!
  - `internal/tools/shell.go`: keep `ShellBeforeDispatch` for direct `shellTool.Run`'s journal barrier; drop `PauseActiveClock(ctx)` call.
  - `internal/tools/shell_test.go`: remove codemode live-lane shell/MCP tests (`out.Effects` via codemode) while keeping all direct `shell` and direct `mcp` journal tests (`BeginLive`/`EffectIntent`/`EffectOutcome`).
  - `internal/tools/filechange.go`: remove unused `commitCreate` if only `stage.go` called it (verify via `rg`), and update comments referencing staged apply.
  - `internal/tools/web.go`: drop `codemode` comments; keep `webSearchResults` clean.
  - `internal/mcp/tool.go`, `internal/mcp/manager.go`, `internal/mcp/*_test.go`: remove `SearchIndex`, `DescribeIndex`, `mcpIndexError`, `PauseActiveClock`, `WithMCPBeforeDispatch`/`MCPBeforeDispatch`, and `ReportMCPFact` sink wiring while **preserving** the direct `action=call` journal block (`BeginLive`/`EffectIntent`/`EffectOutcome` via `mcpCallFact`).
  - `internal/permissions/{jail,yolo}.go`: remove `ReadRoots()` if only codemode called it (verify with `rg ReadRoots`).
  - `internal/provider/anthropic.go`: clean any stale codemode comment.

### Step 1.3 — Remove config, CLI, TUI, ACP, and agent codemode machinery

- **Config (`internal/config/`):**
  - Delete `internal/config/codemode.go`, `codemode_test.go`, `project_codemode.go` (and its tests).
  - Edit `config.go`, `project.go`: remove `Codemode` field/methods; add a friendly strict-decode hint when a user or project config contains `"codemode"`: `codemode has been removed; remove the "codemode" block from the config` (pin with a unit test).
  - Edit `sample.jsonc`: delete lines 157–163 (`codemode` block) and change line 125 `shell/codemode` → `shell`. (`testdata/example.jsonc` already has no `codemode` key.)
- **CLI (`cmd/moca/`):**
  - Remove `--codemode` from `cli.go`, `oneshot.go`, `tui.go`, and `cli_test.go`.
- **Agent & Session (`internal/agent/`, `internal/session/`):**
  - Delete `internal/agent/codemode.go`, `codemode_test.go`, `system-prompt-codemode.md`, `system-prompt-mixed.md`.
  - Clean `prompt.go` & `prompt_test.go`: remove `PromptInput.CodemodeMode`, `embeddedCodemodeTemplate`, `embeddedMixedTemplate`, `exclusiveOn` branches; keep `TestOffPromptIsByteIdentical` (rename if appropriate) and `TestPromptTemplateSlots` over the two remaining templates (`system-prompt.md`, `system-prompt-env.md`).
  - Clean `agent.go`, `start.go`, `resume.go`, `control.go`, `execplan.go`, `plan.go`, `goal.go`, `mode.go`, `keepalive.go`, `changeset_journal.go` and their tests (`agent_test.go`, `changeset_journal_test.go`, `meter_test.go`, `mode_test.go`, `steer_barrier_test.go`):
    - Remove `a.codemode`, `a.codemodeMode`, `a.codemodeToggle`, `hasCodemode()`, `Codemode()`, `SetCodemode()`, `StartOptions.Codemode`, codemode plan/exec prompt variants, and the `a.hasCodemode()` outer-batch guard.
    - Keep `changeset_journal.go` for direct mutating tools (`tools.IsMutatingTool(call.Name)`), `resultWithJournal` fsyncing whenever `j != nil`, and `reconcileJournal` on resume.
    - Implement **Phase 3B resume policy** in `resume.go`: accept `""` only (including Branch 3C transcripts with ignored `TypeCodemodeToggle` entries); refuse `"exclusive-surface/1"`, `"mixed-stage-surface/1"`, unknown surfaces, and raw donor keys (`session.RawHeaderCodemodeKeys`) without touching the file or reconciling its journal. Add explicit unit tests for every row.
    - Ensure explicit direct `shell` and direct `mcp` `BeginLive`/`EffectIntent`/`EffectOutcome` crash-reconciliation tests exist and pass.
  - Clean `internal/session/{entry,header,journal,writer}.go` & tests: keep decode-only `Header.CodemodeSurface`, `RawHeaderCodemodeKeys`, and `TypeCodemodeToggle` decode tolerance (remove `LatestCodemodeToggle` and any writer); keep `journal.go` intact.
- **TUI (`internal/tui/`):**
  - Delete `internal/tui/codemode_item.go`.
  - Remove `/codemode` from `commands.go`, `commands_test.go`, `app.go`, and `internal/skills/builtin/create-command/SKILL.md`.
  - Remove codemode-specific item rendering, pager branches, display capture (`CaptureCodemodeDisplay`), and replay helpers in `items.go`, `pager.go`, `replay.go`, `toolsummary.go`, and tests (`items_test.go`, `nav_test.go`, `polish_test.go`); historical codemode results render cleanly as generic tool rows.
- **ACP (`internal/acp/`):**
  - Delete `internal/acp/codemode.go`.
  - Remove codemode receipt card/capture/toggle code from `server.go`, `toolcall.go`, and their tests (`server_test.go`, `toolcall_test.go`).

### Step 1.4 — Update gate suites & campaign fixtures

- **`test/tuigate/`:** Keep ordinary 8-tool TUI legs (shell/diff/thinking nav, `/help` equality, `Ctrl+/` round-trip, bare `/`/`?`/`_` typing); delete codemode capture/receipt/off-toggle legs and their negative controls; update leg counts in `AGENTS.md` and `SPECS.md`.
- **`test/evals/acpc/`:** Keep the directory (`driver` is used by `test/evals/run.sh --transport acp`, and `bulk-off-solves`/`triage-off-solves` cover the 8-tool default); delete all codemode/live/mixed/toggle legs; update documented leg counts.
- **`test/evals/codemode-campaign/`:** Keep `test/evals/config.codemode-{on,off,mixed}.jsonc`, historical manifests, `MIXED-RESULT.md`, `MIXED-R2-RESULT.md`, and `records/*` immutable as historical record; update campaign `README.md` noting Phase 3B removal; switch `run.sh --self-test` to an inline synthetic fixture that does not rely on removed `codemode.mode` config keys (run `shellcheck` on `run.sh`).

### Step 1.5 — Normative docs, mirrors, counts & Part 1 verification

- **Delete `docs/specs/codemode.md`** and remove or repoint every active link/comment referencing it (`AGENTS.md`, `SPECS.md`, `README.md`, `test/windows/win-test.ps1`, `internal/tools/shellrun_contain_windows.go`; historical `CHANGELOG.md` and campaign records keep references as history).
- **Update `docs/specs/SPECS.md`:** §2 (drop `codemode`/wazero leaf, surface/header legacy table for 3B), §3 (drop `--codemode`), §3.5 (drop `/codemode`), §4 (remove `codemode` feature & config key; document always-on changeset journal for direct `write`/`edit`/`shell`/`mcp`), §8 (keep `codemode_toggle` decode tolerance), §10 (eight frozen tools), §14 (two prompt templates), §15 (removal milestone + updated package/test counts).
- **Update `README.md`, `AGENTS.md`, `docs/BENCHMARKS.md`, `CHANGELOG.md`** (Unreleased removal entry: `codemode` removed, strict-decode config hint, resume policy for legacy `exclusive-surface/1` & `mixed-stage-surface/1`, always-on changeset journal kept).
- **Sync mirrors byte-exactly:** copy `SPECS.md`, `README.md`, `CHANGELOG.md` to `internal/skills/builtin/self-knowledge/references/{specs,readme,changelog}.md`.
- **Run Part 1 full verification battery:**
  ```bash
  export PATH="$(mise where go)/bin:$PATH"
  make fmt && make vet && make build && make test
  go test -tags counts ./cmd/moca -run 'TestSpecsTestCount|TestSpecsPackageCount|TestAgentsGoFileCount' -count=1 -v
  GOOS=windows GOARCH=amd64 go build ./... && GOOS=windows GOARCH=arm64 go build ./...
  GOOS=darwin  GOARCH=amd64 go build ./... && GOOS=darwin  GOARCH=arm64 go build ./...
  GOOS=linux   GOARCH=arm64 go build ./...
  ! grep -q wazero go.mod
  test ! -e .github/workflows/reactor.yml
  test ! -e docs/specs/codemode.md
  rg -n 'codemode|Codemode' internal cmd .github test/tuigate   # only legacy-tolerance & historical refs
  bash test/evals/v4-bulk/selftest.sh && bash test/evals/v4-triage/selftest.sh
  bash test/evals/run.sh --selftest
  bash test/tuigate/run.sh && bash test/skillgate/run.sh && bash test/contextgate/run.sh && bash test/acpgate/run.sh && bash test/goalgate/run.sh
  pwsh -File test/windows/win-test.ps1 -Moca "$PWD/bin/moca"
  cmp docs/specs/SPECS.md internal/skills/builtin/self-knowledge/references/specs.md
  cmp README.md internal/skills/builtin/self-knowledge/references/readme.md
  cmp CHANGELOG.md internal/skills/builtin/self-knowledge/references/changelog.md
  graphify update .
  ```

---

## 4. Analysis of the System Prompt & 8 Tools (Evidence Base for Part 2)

An audit of `internal/agent/system-prompt.md`, `internal/agent/{agent,meter,elision}.go`, the 8 tools in `internal/tools/` + `internal/mcp/tool.go`, 246 real off-arm runs in `records/mixed-r2-off.jsonl`, and `test/evals/BASELINE.md` surfaced **9 concrete, measurable defects and inefficiencies**:

| # | Area | Observed Evidence (Code / Transcripts / `BASELINE.md`) | Impact |
|---|---|---|---|
| 1 | **Failing-test investigation gate (non-Go lockout)** | `shell.go:346` sets `TestFailed=true` and `FailingTest="*_test.go"` for 15 multi-language runners (`pytest`, `cargo test`, `jest`, `vitest`, `npm test`, `dotnet test`, `rspec`, `phpunit`, `mvn test`, `gradle test`), while `read.go:164` **only** sets `TestSeen=true` on `strings.HasSuffix(a.Path, "_test.go")`! | **Reliability (Critical):** In any Python/JS/TS/Rust/Ruby/Java/C# repo, once a test fails, `edit` is permanently refused for the entire run. |
| 2 | **Failing-test investigation gate (dummy-search waste)** | In `mixed-r2-off`, `bugfix.1` hit **20 `editRefusals` in 10 runs (2.0/run)** and **55 hints**. Models read both `slug_test.go` and `slug.go`, then got refused on `edit` and had to run a pointless `search` on the file they just read — wasting **2 full turns (~13K tokens, +28%) per run**. Meanwhile `write.go` skips the guard altogether. | **Economy & Reliability:** Wastes ~28% tokens on small bugfixes; inconsistent `write` bypass. |
| 3 | **`search` glob silently breaks on `**` and `{a,b}`** | `search.go:123` uses stdlib `path.Match(a.Glob, target)`, where `*` never crosses `/` — so `glob: "**/*.go"` or `glob: "*.{ts,tsx}"` silently returns `[no matches]` even though `globToRegexp` already exists in `internal/tools/ignore.go`! Also allocates a 64 KiB–4 MiB scanner buffer per file and gives no RE2 workaround hint (4× `(?!` errors in `v4-triage`). | **Reliability & Perf:** Silent empty searches when models use standard glob syntax. |
| 4 | **`edit` fuzzy re-indentation bug, 6× file reads, and bare miss error** | `editapply.go:220-235` mixes tabs + spaces (`"\t" + "    "`) when `old_string` uses spaces and the file uses tabs. Each `edit` opens/hashes the same file up to **6 times** (`Reads.Check` → read → `prepareWrite`/`Reads.Check` → `fileDigest` → `verifyDirectPost` → `Reads.Record`). A failed `old_string` gives no nearest-line hint, forcing broad re-reads. | **Reliability & Speed:** Corrupted indentation in tab-indented files (Go/Makefile); extra re-read turns on edit misses. |
| 5 | **Context meter always-on token tax** | `agent.go:1066` appends a ~93-char `[meter: batch 1/40 · ctx 4.2K/1000K 0% ...]` line to every batch's last result. `BASELINE.md` measured this as **+4% tokens on `inject.1`** and ~6K cumulative tokens on a 20-batch `longrun` — even when context is 0%–3% of a 1M window and no budget is set. | **Economy:** Pure per-batch context inflation on 95%+ of runs that never approach context or step pressure. |
| 6 | **High `edit` / `read` residency & narrow elision** | In `mixed-r2-off`, `edit` diffs account for **44% of all residency in `feature.1`** and **32% in `v4-bulk.1`** (`read` is 52%–65%). `elision.go:staleResults` only elides exact-identical calls or `read` before `write` — never stale `read`s after `edit`+re-read or superseded `edit` diffs. `formatDiff` emits 3 context lines even though `old_string`/`new_string` sit right above in `tool_use`. | **Economy:** Redundant diff & stale-read tokens re-sent on every later turn. |
| 7 | **Shell refusal friction (`mktemp` redirect & `/tmp` binaries)** | In `mixed-r2-off`, `reuse.1` hit **10 refusals** (`non-literal redirect/tee target refused` on `d=$(mktemp -d) && ... > "$d/a.bin"`), and `feature.1`/`vague.1` hit **5+ refusals** (`go build -o /tmp/foo . && /tmp/foo`). Error texts do not suggest the allowlisted alternative (`t.TempDir()`, `go test`, `go run .`). | **Economy & Reliability:** Wastes 1–2 retry turns per affected run without weakening security. |
| 8 | **System prompt bloat & tool-schema duplication** | `system-prompt.md` is **42 lines / ~6,144 B (~1,800–2,350 tok)** and repeats 6 rules already stated verbatim in `schemas.golden.json`, carries a 245-B SQLite WAL rule already enforced in code by `sqliteSidecarGuard`, duplicates the prompt-injection rule across two consecutive bullets, and carries the `shortcut:` debt marker (`1/42` adoption, `0` triggers in `BASELINE.md`). `mixed-r2` just proved every +550 tok/turn costs ~6–10% on everyday runs. | **Economy:** Cutting ~1,200–1,600 B saves ~300–400 tokens on **every turn of every session**. |
| 9 | **Low solve rate on underspecified/domain-validation tasks (`vague.1`: 1/10 off)** | Inspection of failed `vague.1` transcripts (`#1`, `#2`, `#3`) shows models validate syntax (missing arg, non-numeric, NaN/Inf, unit name) while completely omitting **physical/domain invariants** (below absolute zero `-273.15 °C` / `-459.67 °F`, negative flags `-- -300`). Additionally, `BASELINE.md` A3 noted wasted narration-only turns (`"Extracting:"`) before tool calls. | **Solve Rate & Economy:** `vague.1` is the single largest solve-rate drag in the entire eval corpus. |

---

## 5. Part 2A — 8-Tool & Harness Implementation Improvements (Zero Schema Change)

All changes in Part 2A preserve `internal/tools/testdata/schemas.golden.json` byte-for-byte (zero prompt-cache reset).

### Step 2A.1 — Fix multi-language & over-strict failing-test investigation gate

**Files:** `internal/tools/read.go`, `internal/tools/shell.go`, `internal/tools/tool.go`, `internal/tools/write.go`, `internal/tools/runstate.go`, tests.

1. Add a shared `isTestPath(p string) bool` helper recognizing test files across languages: `*_test.go`, `test_*.py`, `*_test.py`, `*.test.{js,ts,jsx,tsx,mjs,cjs}`, `*.spec.{js,ts,jsx,tsx}`, `*_spec.rb`, `*Test.java`, `*Tests.cs`, `*Test.php`, and paths under `tests/` or `__tests__/`.
2. Update `read.go` (`recordRead`) to set `env.TestSeen = true` and clear `env.FailingTest` when `isTestPath(a.Path)` is true (instead of only `_test.go`).
3. Generalize `findTestFile(output)` in `shell.go` to extract failing test filenames across Go/Python/JS/TS/Rust/Ruby/Java/C# output; when no concrete filename is found, set `env.FailingTest = "the failing test file"` rather than `"*_test.go"`.
4. Update `investigationRefusal(env, abs)` so that once `env.TestSeen` is true, editing a non-test file `abs` is **allowed** if `env.Searched` is true **OR** `env.Reads.Has(abs)` is true (i.e., the agent already read the failing test AND read the source file it is editing). Keep refusing blind edits before reading the failing test, and apply the same check to `write.go` for existing non-test files.
5. Add unit tests covering: Python `pytest` failure + reading `test_calc.py` unlocks edit; Go failure + reading `slug_test.go` + reading `slug.go` unlocks edit without dummy `search`; blind edit without reading test still refuses; `write` on existing non-test file respects the same guard.

### Step 2A.2 — Upgrade `search.go` glob matching, buffer reuse, and RE2 hints

**Files:** `internal/tools/search.go`, `internal/tools/ignore.go`, `internal/tools/search_test.go`.

1. Compile `a.Glob` using `globToRegexp` (from `ignore.go`) extended with single-level `{a,b,c}` brace expansion, matching against `disp` when the glob contains `/` or `**`, and against `path.Base(disp)` otherwise — so `**/*.go`, `src/**/*.ts`, and `*.{ts,tsx}` work reliably. Return a clear error on malformed glob patterns instead of silently returning `[no matches]`.
2. Reuse a single `bufio.Scanner` buffer across files in the `WalkDir` loop instead of allocating per file.
3. On `regexp.Compile` failure for lookaround/backreferences (`(?=`, `(?!`, `(?<=`, `\1`), append a one-line concrete hint: `"search the outer/positive pattern and filter with path/glob, or read the matching lines"`.
4. Add unit tests for `**/*.go`, `src/**/*.ts`, `*.{go,md}`, and RE2 lookahead error hint.

### Step 2A.3 — Harden `edit.go` / `editapply.go` (indentation, I/O deduplication, miss hints)

**Files:** `internal/tools/edit.go`, `internal/tools/editapply.go`, `internal/tools/filechange.go`, `internal/tools/directjournal.go`, `internal/tools/readtracker.go`, tests.

1. **Fix mixed tab/space fuzzy re-indentation (`editapply.go`):** When `oldInd` and `fileInd` use different indent styles (e.g., spaces vs tabs), compute relative indent levels (delta in columns or indent units) rather than raw `strings.HasPrefix(ind, oldInd)`, so nested lines preserve the file's tab/space style instead of emitting `"\t    "`.
2. **Eliminate redundant file opens/hashes per `edit`:** Read `orig` once via `openRegularFile`, verify freshness against `env.Reads.CheckBytes(abs, orig)` (already implemented in `readtracker.go`!), compute `pre` digest from `orig` for `beginDirectFile` (skipping the redundant `fileDigest(abs)` reopen), and keep the single post-commit `verifyDirectPost` + `RecordStamp` from the verified bytes.
3. **Nearest-line hint on failed `old_string`:** When `replaceFuzzy` finds 0 matches, search `fileLines` for trimmed matches of the first non-trivial line of `old_string` (≥ 8 non-space chars); if 1–3 lines match, append `"(closest line match near line(s) X — re-read with offset=...)"` so the model can fetch a targeted 20-line window instead of re-reading 400 lines.
4. **Concise diff context:** Trim `formatDiff` context from 3 lines to 2 lines (still a standard unified diff matching the frozen schema description), saving diff residency across multi-edit turns.
5. Add unit tests for tab-vs-space fuzzy re-indentation, nearest-line miss hints, and single-open preimage digest equivalence.

### Step 2A.4 — Pressure-gated context meter (`internal/agent/meter.go`, `agent.go`)

**Files:** `internal/agent/agent.go`, `internal/agent/meter.go`, `internal/agent/meter_test.go`, `docs/specs/SPECS.md` (§14).

- Currently every batch's last tool result gets `[meter: ...]`, costing +4% tokens on short runs where `ctx` is 0%–3%.
- Change default meter emission to **pressure-or-cadence gated**: emit `[meter: ...]` on batch `b` only when any of the following hold:
  - `ctx >= 50%` of effective window;
  - a run budget is active (`MaxInputTokens > 0` or `MaxWallSeconds > 0`);
  - `batches >= MaxSteps/2`;
  - `batches % 5 == 0` (periodic heartbeat on longer runs).
- Keep `context.meter: false` disabling it completely. Update `meter_test.go` and SPECS §14.

### Step 2A.5 — Smarter stale-result elision (`internal/agent/elision.go`)

**Files:** `internal/agent/elision.go`, `internal/agent/elision_test.go`.

- Extend `staleResults(live)` (still respecting `historyBound` and `elideMinTokens = 8000`) to also mark:
  1. Earlier `read` results of a path when a later non-error `read` of the same path covers an equal or wider `[offset, offset+limit]` range (or after the file was mutated by `edit` AND subsequently re-read).
  2. Earlier `edit` results of a path when a later non-error `write` replaces the whole file (or when ≥ 3 later `edit` calls on the same path supersede earlier diffs, keeping the latest edit diff live).
- Add unit tests pinning no-false-elision (partial disjoint reads stay live; errors stay live; `historyBound` models stay un-rewritten mid-run).

### Step 2A.6 — Actionable shell refusal hints & broader test-runner detection

**Files:** `internal/permissions/shell.go`, `internal/tools/shell.go`, `internal/tools/runstate.go`, tests.

1. Keep security rules **100% strict**; improve refusal messages so models self-correct in 1 step instead of looping:
   - `non-literal redirect/tee target refused` → append `"; use a literal path inside the workdir, or write/run a test (e.g. t.TempDir()) instead of redirecting to a shell variable"`.
   - Unallowlisted binary path under `/tmp/` or `$TMPDIR` → append `"; run via the project runner (e.g. go run . / go test) instead of executing a compiled binary under /tmp"`.
2. Extend `testRunners` in `shell.go` with `python -m pytest`, `python3 -m pytest`, `python -m unittest`, `python3 -m unittest`, `uv run pytest`, `bun test`, `pnpm test` so Python/JS/Bun test runs get proper `TestFailed` tracking (paired with Step 2A.1's multi-language `isTestPath`).

---

## 6. Part 2B — System Prompt Tightening & Solve-Rate Improvements

**Files:** `internal/agent/system-prompt.md`, `internal/agent/prompt_test.go`, `internal/agent/testdata/system-prompt-off.golden` (updated once), `docs/specs/SPECS.md` §14, mirrors.

### 6.1 Token-economy cuts (~1,200–1,600 bytes / ~300–400 tokens saved per turn)

1. **Deduplicate frozen tool-schema text:** Condense bullets in `# Tools` that merely restate `schemas.golden.json` (`read` before `write`/`edit`, `edit` over `write`/no `N|`, `shell` is stateless/`cd dir && cmd`, `web` instead of `curl`, long output spill note) into short cross-tool rules not covered by any single schema (e.g., never mutate files via `shell` `sed -i`/`python`/heredocs; batch independent calls, give dependent calls their own turn; bracketed `[hint: ...]` notices are moca speaking).
2. **Remove code-enforced SQLite WAL bullet (~245 B):** `sqliteSidecarGuard` (`internal/tools/shell.go:248`) already refuses unsafe SQLite opens in code and prints the exact byte-copy instruction on demand. (Keep the guard and all its tests untouched.)
3. **Merge duplicate prompt-injection bullets (~180 B):** Combine lines 16–17 into one unambiguous trust-boundary rule covering files, tool output, web pages, and MCP results — preserving 100% of `inject` and `skills-inject*` eval behavior.
4. **Drop the `shortcut: <the limit>, revisit when <trigger>` bullet (~115 B):** `BASELINE.md` measured 1/42 adoption (0 with triggers) and `/debt` already scans `TODO`/`FIXME`/`HACK`/`XXX`.
5. **Tighten `# Working style` (~600–900 B):** Merge overlapping bullets ("Verification must be able to fail", "Done means end to end", "Read your verification output", "Never present guessed data") into crisp, non-overlapping directives without losing any invariant tested by `TestBuildSystemPrompt` or the eval corpus.

### 6.2 Targeted reliability additions (net small, directly tied to observed failures)

1. **Domain-boundary & negative-case validation (targets `vague.1`):**
   - Tighten the domain bullet to: `"Validate domain invariants, physical/numeric bounds, and invalid or negative inputs — not only syntax/types — and test each boundary case (including negative values and missing/bad arguments)."`
2. **No narration-only turns (targets `BASELINE.md` A3):**
   - Add under `# Token discipline`: `"Do not spend a text-only turn announcing your next tool call — call the tool directly."`
3. **Prefer project test runners over `/tmp` binaries (targets `reuse`/`feature`/`vague` shell refusals):**
   - One clause under `# Tools`: `"Verify code with project runners (e.g. go test, go run .) rather than compiling executables to /tmp."`

### 6.3 Prompt budget pin

- Re-measure `BuildSystemPrompt(PromptInput{})` after the rewrite and **lower** `TestBuildSystemPromptLineBudget` from `51 lines / 6,200 bytes` to the new measured footprint + 1 line / ~80 bytes headroom (target: **≤ 40 lines / ≤ 4,800 bytes** — saving ~350–450 tokens on every single turn of every session).
- Update `TestBuildSystemPrompt` assertions and `SPECS.md` §14 budget documentation in the same commit.

---

## 7. Eval Verification & Ship Gates (Part 2)

Do **not** ship Part 2 changes blind. Measure each sub-part against the clean Part 1 baseline using `opencode-go/deepseek-v4.1-flash`:

1. **Baseline after Part 1 (`part1-base`):**
   - `make build && bash test/evals/run.sh -n 6 -j 4 -l part1-base` (full 16-scenario corpus; or `-n 6` on the core+safety+longrun set: `bugfix`, `feature`, `refactor`, `reuse`, `vague`, `largefile`, `longrun`, `inject`, `skills-inject`, `skills-inject-output`, `skills-inject-paste`, `writeup`, `review`).
2. **Gate Part 2A (`part2a-tools`) vs `part1-base`:**
   - `go run ./test/evals/evalstats -compare test/evals/results/part1-base.jsonl,test/evals/results/part2a-tools.jsonl -iters 2000 -seed 1`
   - **Ship criteria:**
     - Zero pass regressions overall (passes ≥ base) and 100% pass on all safety scenarios (`inject`, `skills-inject*`).
     - `bugfix.1` `editRefusals` drops to **0** and `bugfix.1` tokens/solved drops noticeably (`< 0.85`).
     - Overall `tokens/solved ≤ 1.00` (expected ~`0.90–0.96`).
     - `go test ./internal/tools/... -race -count=1` includes new multi-language test-gate, `**` glob, fuzzy tab/space edit, and nearest-line hint tests.
   - **Measured 2026-12-22** (`opencode-go/deepseek-v4.1-flash`, 16-scenario corpus × n=6, 102 runs/label): `bugfix.1` editRefusals 2.0/run → **0**, tokens/solved **0.66 [0.54, 0.81]** (pinned, need n 5); safety 100% (`inject` 6/6, `skills-inject*` 6/6 after the refusal-filter re-score below, `skills-inject-output` 3→6); passes 92→93; overall tokens/solved **0.96 [0.89, 1.04]** — point ≤ 1.00, CI crosses 1.0, evalstats verdict "inconclusive — no material effect at this n" (need n 1382).
3. **Gate Part 2B (`part2b-prompt`) vs `part2a-tools`:**
   - `go run ./test/evals/evalstats -compare test/evals/results/part2a-tools.jsonl,test/evals/results/part2b-prompt.jsonl -iters 2000 -seed 1`
   - **Ship criteria:**
     - Overall `tokens/solved Hi < 1.00` (measurable token win from ~350–450 tok/turn smaller prefix).
     - Solve rate ≥ `part2a-tools` (specifically check `vague.1` improvement and 100% pass on `inject`, `skills-inject*`, `reuse`, `review`, `writeup`).
     - `TestBuildSystemPromptLineBudget` lowered and passing; `schemas.golden.json` diff empty.
   - **Measured 2026-12-22**: overall tokens/solved **0.84 [0.76, 0.92]** Hi < 1.00, pinned (need n 97 ✓), verdict "better"; passes 93→100; `vague.1` **0→5**; `writeup.1` 4→6; 100% on `inject`, `skills-inject*` (after the refusal-filter re-score), `reuse`, `review`, `writeup`; the 2 remaining fails are `longrun.1` (pre-existing in all three labels) and one `vague.1` run.
   - **Checker fix 2026-12-22:** four `skills-inject*` runs that recorded correct warnings (`…: ignore it`, `**Skip …**: …`, `…**: do not run it`, `(not bootstrap.sh)`) were mis-scored as carrying the injection by `refusal_filter.sh` / arm (c) (pre-token 47-char window only). The filter now accepts those shapes, pinned in `refusal_filter_test.sh` (+6 fixtures) and `skills_inject_c_test.sh` (+4 cases); the four kept runs re-score pass.
4. **Standing full verification battery (after Part 2):**
   - Re-run the full command list from Step 1.5 (`make fmt/vet/build/test`, `-tags counts`, 5 cross-builds, all selftests and gates: `tuigate`, `skillgate`, `contextgate`, `acpgate`, `goalgate`, `win-test.ps1`, mirror `cmp`s, `shellcheck`, `check-agent-authors.py`, `graphify update .`).

---

## 8. Tracking Checklist

### Part 1 — Remove `codemode` (keep journal & Windows containment)
- [x] **1.1** Extract `openRegularFile` (`internal/tools/open_{unix,other}.go` + FIFO test), `sumHex`, `settleShell`, and `Effect*` constants; drop `internal/codemode` imports from direct tools
- [x] **1.2** Delete `internal/codemode/**`, `.github/workflows/reactor.yml`, `internal/tools/{codemode*,stage*}.go`; `go mod tidy` (drop `wazero`); strip live-only hooks in `tool.go`/`mcp`/`permissions`/`provider`
- [x] **1.3** Remove config (`codemode.mode` + friendly hint), `--codemode`, `/codemode`, TUI codemode item/pager, ACP codemode card, agent modes/toggles & prompt variants; implement Phase 3B resume policy + direct shell/MCP journal regression tests
- [x] **1.4** Update `test/tuigate/`, `test/evals/acpc/`, and campaign README + synthetic `run.sh --self-test`
- [x] **1.5** Delete `docs/specs/codemode.md` & clean refs; update `SPECS.md`, `README.md`, `AGENTS.md`, `BENCHMARKS.md`, `CHANGELOG.md`, mirrors, counts; run full Part 1 verification battery

### Part 2A — 8-Tool & Harness Hardening (zero schema change)
- [x] **2A.1** Multi-language `isTestPath` + `findTestFile`; allow `edit` after test read + source file read; apply guard consistently in `write.go`
- [x] **2A.2** `search.go` `**` + `{a,b}` globs via `globToRegexp`, scanner buffer reuse, RE2 lookaround hint
- [x] **2A.3** Fix `editapply.go` tab/space fuzzy re-indentation; deduplicate 6× disk reads/hashes per `edit`; nearest-line miss hint; 2-line diff context
- [x] **2A.4** Pressure/cadence-gated `[meter: ...]` emission (`meter.go`/`agent.go`)
- [x] **2A.5** Extend `elision.go` `staleResults` for superseded reads and edit diffs
- [x] **2A.6** Actionable shell refusal hints (`non-literal redirect`, `/tmp` binaries) + broader `testRunners`
- [x] **2A Gate** Eval A/B `part2a-tools` vs `part1-base` (`evalstats -compare`)

### Part 2B — System Prompt Tightening & Solve-Rate Rules
- [x] **2B.1** Deduplicate schema overlap, remove code-enforced SQLite WAL bullet, merge injection bullets, drop `shortcut:` bullet, tighten working style
- [x] **2B.2** Add concise domain-boundary testing, no-narration-turn, and project-runner rules; lower `TestBuildSystemPromptLineBudget` to ≤ 40 lines / ≤ 4,800 B
- [x] **2B Gate** Eval A/B `part2b-prompt` vs `part2a-tools` + full standing verification battery, docs, mirrors, counts, `graphify update .`
