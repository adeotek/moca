# Implementation Plan: Real-World Capability & Token Efficiency for `moca`

> **For agentic workers (`deepseek-v4.1-flash-1214` or similar):**
> - Execute **ONLY Section 4 (PRs A through F, Tasks 1–13)** in strict PR order (`A → B → C → D → E → F`).
> - **DO NOT implement anything in Section 6 (Deferred Follow-Up Tracks)** — those require separate specs/evidence and intentionally have no checkboxes.
> - Work on one PR branch at a time (`git checkout -b <branch>` from clean `main`). **Never commit or push without explicit user approval** (`main` is PR-only; `.git/hooks/pre-push` blocks pushes to `main`).
> - Follow TDD strictly on every task: write the named failing test first, run it to observe failure, implement the minimal code, run the full verification command, then update docs/mirrors/counts in the same PR.
> - **Hard freeze across ALL of PRs A–F:** DO NOT modify `internal/agent/system-prompt.md`, `internal/agent/system-prompt-codemode.md`, `internal/agent/testdata/system-prompt-off.golden`, or `internal/tools/testdata/schemas.golden.json`. Verify with `git diff --exit-code` before finishing every PR.
> - If a task hits an unexpected test assertion or ambiguity, **stop and report the exact failing test and file/line** — never weaken a test or widen scope.

**Date:** 2026-12-18
**Baseline:** `moca` `v0.9.3` (`dfa9610`; 2026-12-17 benchmark measured `v0.9.2`)
**Tech Stack:** Go `1.27.4` (stdlib only — **zero new `go.mod` dependencies**), bash eval harness (`test/evals/run.sh`), `evalstats` (`test/evals/evalstats`).
**Evidence base:**
- 2026-12-17 five-arm Terminal-Bench 2.0 round (`coding-agent-bench/docs/bench-2026-12-17-codemode-comparison.md` + transcript forensics across 405+33 trials)
- Source audit of Microsoft Research **FreeHand** (`microsoft/FreeHand` v0.1.5, arXiv:2612.02442)
- Source audit of Nous Research **Hermes Agent** (`NousResearch/hermes-agent`)
- Companion plan `docs/plans/2026-12-18-real-world-levers.md`

---

## 1. Evidence Summary (Why These Exact Tasks)

1. **2026-12-17 Benchmark (`deepseek-v4.1-flash`, 25 scoreable cells, k = 3):**
   - `moca-off` 81.3% (374 k tok/solved, **14.0** mean turns, 3,884 Turn-1 tokens), `moca-on` 85.3% (424 k tok/solved, **15.5** mean turns, +19% tokens — not separated from off, p = 0.50), `pi` 78.7% (**312 k** tok/solved, **11.0** mean turns, 1,851 Turn-1 tokens), `opencode` 84.0% (333 k tok/solved, 11.9 turns; its reported "0.30× output" was a Harbor parser bug dropping 685,780 `tokens.reasoning` — true output is ~10.4 k/trial vs moca-off 12.2 k/trial), `moca-ollama` (`qwen4:35b-a3b`) 52.0% (39/75 `AgentTimeoutError`, 19.5 mean turns).
   - **Real bottlenecks proven in transcripts:**
     - `edit` (`internal/tools/edit.go:120-137`) has **no output cap** — a single minified-JSON edit injected **86,195 chars (~22 k tokens)** into every later turn.
     - `agedResults` (`internal/agent/elision.go:87`) gates behind `userTurns < 2`, silently disabling aged elision in all single-prompt (`-p`, `/goal`, long single-turn) runs (`0` compactions across all 225 moca trials, even on a 56-turn, 4.31 M-token `gcode-to-text` run).
     - `moca` has no model-visible runtime meter and no token/wall-clock run budgets (`maxSteps` only).
     - `codemode` (`moca-on`) had **115/135 errors (85%)** from self-inflicted friction: `42×` `timeout` ms/s unit mismatch (`1..300`), `36×` missing `lane: "live"`, `29×` QuickJS 10–30 s `activeClock` killing normal `tools.shell` calls, `8×` stage/live lane split.
     - `moca-off` spends **+3.4 turns / solved trial** over Pi (`12.8` vs `9.4`); no phase attribution exists yet, so Task 3 measures it before touching prompt rules.
2. **FreeHand (`microsoft/FreeHand`) — Adopt vs Reject:**
   - Wins on frontier models; **reverses on mid-tier models** (including `DeepSeek V4.1 Flash`: 23.8% vs 28.9%) and has no sandbox, no approvals, and no native Windows.
   - **Adopted here:** 1-line append-only runtime meter (zero prompt edit), cost-bounded Anthropic prompt-cache keepalive. **Rejected:** bash-only, dropping approvals/sandbox, raw editable `transcript.json`.
3. **Hermes Agent (`NousResearch/hermes-agent`) — Adopt vs Reject:**
   - **Adopted here:** informative one-line elision stubs + `cold_cache` opportunistic prune + summarizer fallback cooldown (`context_compressor_prune.py`), conservative tool-argument coercion (`arg_coercion.py`), progressive subdirectory `AGENTS.md`/`CLAUDE.md` hints appended to tool results (`subdirectory_hints.py`), exact Anthropic cache-warming economics formula (`economics.py`).
   - **Deferred to separate specs (§6):** non-blocking post-edit LSP diagnostics, provider-learned vision token accounting.
   - **Rejected:** 40+ toolsets, messaging gateways, cron, browser runtime, 50% default compaction, duplicating `moca`'s existing `Snapshots`/`Undo` (`internal/session/snapshot.go`) or self-managed skills (`internal/skills/autoskill.go`).

---

## 2. Global Invariants & Mandatory Rules

Every PR in Section 4 MUST preserve all of the following:

1. **Strict import direction (`AGENTS.md`):** `llm` / `config` / `update` / `flock` → `provider` → `mcp` → `agent` → `tui` | `acp`. `tools` / `permissions` / `session` / `skills` / `compact` are mutually independent — never import `agent` from `tools` or `provider`.
2. **Prompt & schema freeze (PRs A–F):** `git diff --exit-code origin/main -- internal/agent/system-prompt.md internal/agent/system-prompt-codemode.md internal/agent/testdata/system-prompt-off.golden internal/tools/testdata/schemas.golden.json` MUST be empty.
3. **Strict config decode & sample parity:** Every new config key in `internal/config/config.go` MUST also be added to `internal/config/sample.jsonc` (`TestSampleCoversEveryKey`), documented in `docs/specs/SPECS.md` §4 and `README.md`, and covered by strict-decode + validation unit tests.
4. **Append-only wire contract:** Never mutate stored transcript entries or rebuild `a.opts.System` per request. Meter and subdirectory hints attach to newly created tool results **before** `a.resultWithJournal` persists them.
5. **Codemode JSON receipt contract (`internal/tools/tool.go:755`):** Ordinary tool results are plain text; `codemode` tool results are JSON objects. Any text attached to a `codemode` result (meter, subdir hint) MUST be inserted as a JSON field (`"meter"`, `"hint"`) rather than appended after `}`, preserving valid JSON.
6. **Hermetic tests only:** Never use `time.Sleep` for wall-clock or TTL tests. Use injectable clock functions (`now func() time.Time`, defaulting to `time.Now`) and scripted providers / `httptest.Server`.
7. **Metadata-only `slog` (SPECS §13.5):** Never log prompt text, file contents, command lines, or secrets.
8. **Doc counts & mirrors in every PR that adds `.go` files, tests, or edits docs:**
   - Stage any new `.go` file, update the Go-file count in `AGENTS.md` (`git ls-files '*.go' | wc -l`), and verify `TestAgentsGoFileCount`.
   - Recount tests (`go test ./... -count=1 -v | grep -c '^=== RUN'`) and update `docs/specs/SPECS.md` §15; verify `go test -tags counts ./cmd/moca -count=1`.
   - Whenever `docs/specs/SPECS.md`, `CHANGELOG.md`, or `README.md` changes, copy them into `internal/skills/builtin/self-knowledge/references/{specs,changelog,readme}.md` and verify `go test ./internal/skills -count=1`.
   - Run `make vet && make test` and `graphify update .` after code changes.

---

## 3. PR Map & Dependency Order

| PR | Branch | Tasks | Summary | Prompt/Schema Diff |
|---|---|---|---|---|
| **A** | `chore/eval-instruments` | 1–3 | `evalstats` metrics, `longrun` scenario + baseline, turn-anatomy spike | Empty |
| **B** | `fix/context-and-tool-efficiency` | 4–7 | `edit` diff cap, single-turn aged elision + factual stubs + `cold_cache` + cooldown, `decode[T]` scalar coercion, `codemode` activeClock shell pause & error clarity | Empty |
| **C** | `feat/context-meter` | 8–9 | `context.meter` (default on) + `[meter: …]` on last result per batch + append-only pin | Empty |
| **D** | `feat/run-budgets` | 10–11 | `context.maxInputTokens` & `context.maxWallSeconds` (default 0) + loop-top `wrapUp` + exit 3 + meter budget segment | Empty |
| **E** | `feat/subdir-hints` | 12 | Progressive subdirectory `AGENTS.md`/`CLAUDE.md` hints appended to tool results (jailed, deduped, capped) | Empty |
| **F** | `feat/anthropic-cache-keepalive` | 13 | Cost-bounded Anthropic prompt-cache keepalive during long shell calls (`context.cacheKeepaliveSeconds`) | Empty |

**Order:** A merges before B/C (A creates the baseline & metrics); C merges before D (D adds budget fields to C's meter). B, E, and F are independent of each other once A is merged (merge sequentially to avoid `SPECS.md`/count conflicts).

---

## 4. Executable Implementation Train (Tasks 1–13)

### PR A — `chore/eval-instruments`

#### Task 1: Add context, pre-edit, big-result, and timeout metrics to `evalstats`

- **Objective:** Extend `test/evals/evalstats` to report `PeakPrompt`, `MeanPrompt`, `BatchesBeforeFirstEdit`, `BigResults`, `BigResultChars`, `TimeoutResults`, and `RerunAfterTimeout`.
- **Files:**
  - Modify: `test/evals/evalstats/main.go` (`Metrics` struct at line 43; `Collect` at line 188)
  - Modify: `test/evals/evalstats/main_test.go`
  - Modify: `docs/specs/SPECS.md` §2 and §15
  - Sync mirrors: `internal/skills/builtin/self-knowledge/references/specs.md`
- **Exact contract:**
  - Add fields to `Metrics`:
    ```go
    PeakPrompt             int `json:"peakPrompt,omitempty"`
    MeanPrompt             int `json:"meanPrompt,omitempty"`
    BatchesBeforeFirstEdit int `json:"batchesBeforeFirstEdit"` // -1 when run never succeeds on write/edit
    BigResults             int `json:"bigResults,omitempty"`
    BigResultChars         int `json:"bigResultChars,omitempty"`
    TimeoutResults         int `json:"timeoutResults,omitempty"`
    RerunAfterTimeout      int `json:"rerunAfterTimeout,omitempty"`
    ```
  - Definitions inside `Collect(entries []session.Entry)`:
    - Per assistant `session.TypeMessage` with `e.Usage != nil`: `promptTok := e.Usage.Input + e.Usage.CacheRead + e.Usage.CacheWrite`; track `PeakPrompt = max(PeakPrompt, promptTok)` and sum for `MeanPrompt = sumPrompt / steps` (when `steps > 0`).
    - Count tool batches: increment `batchIdx` on each assistant turn that has ≥ 1 subsequent `TypeToolUse`. Set `BatchesBeforeFirstEdit = -1` initially; on the **first** `TypeToolResult` whose paired `TypeToolUse` has `Name == "write" || Name == "edit"` and `!e.ToolResult.IsError`, set `BatchesBeforeFirstEdit = batchIdx - 1` (0-based count of batches completed before the editing batch).
    - Per `TypeToolResult`: if `len(e.ToolResult.Content) > 8000`, increment `BigResults` and add `len(e.ToolResult.Content)` to `BigResultChars`.
    - Per `TypeToolResult`: if `strings.Contains(e.ToolResult.Content, "[timed out after ")`, increment `TimeoutResults` and record the paired `shell` command normalized via `strings.Join(strings.Fields(cmd), " ")` in `timedOutCmds[norm] = true`.
    - Per `TypeToolUse` with `Name == "shell"`: if `timedOutCmds[norm]` is already true, increment `RerunAfterTimeout`.
- **Steps:**
  - [ ] **1.1** In `test/evals/evalstats/main_test.go`, add `TestMetricsContextAndTimeouts` feeding a synthetic transcript with 2 assistant messages (`Usage`), 1 read batch before a successful `edit`, a 9,000-char read result, a `[timed out after 30s — process group killed]` shell result, and a repeated identical shell call; assert all 7 fields. Run `go test ./test/evals/evalstats -count=1` and confirm FAIL.
  - [ ] **1.2** Implement the fields and walk logic in `test/evals/evalstats/main.go`.
  - [ ] **1.3** Run `go test ./test/evals/evalstats -race -count=1` and `bash test/evals/run.sh --selftest`.
  - [ ] **1.4** Update `docs/specs/SPECS.md` §2/§15, copy to `internal/skills/builtin/self-knowledge/references/specs.md`, run `make vet && go test ./internal/skills -count=1 && go test -tags counts ./cmd/moca -count=1`.
  - [ ] **1.5** Ready for commit: `[chore:evals] evalstats: peak prompt, pre-edit batches, big results, timeout results`.

#### Task 2: Add `longrun` corpus scenario and record baseline

- **Objective:** Add a real-world multi-file Go CLI scenario (`≥ 15` tool batches at baseline) gated strictly on runtime behavior, and record a baseline run.
- **Files:**
  - Create: `test/evals/longrun/prompt.txt`
  - Create: `test/evals/longrun/check.sh` (executable `chmod +x`)
  - Create: `test/evals/longrun/fixture/` (self-contained Go module: `go.mod`, CLI entrypoint, 2 packages with tests, `docs/spec.md`, `README.md` — no external dependencies)
  - Create: `test/evals/longrun/testdata/reference/` (known-good overlay passing `check.sh`)
  - Modify: `docs/specs/SPECS.md` §2/§15, `test/evals/BASELINE.md`, `internal/skills/builtin/self-knowledge/references/specs.md`
- **Exact contract:**
  - Follow the exact structure of `test/evals/feature/`. No scenario `config.jsonc` (uses shared corpus config).
  - `prompt.txt` asks to implement a new `--summary` subcommand/flag specified in `docs/spec.md`, add unit tests in both packages, and document it in `README.md`.
  - `check.sh` runs `go test ./...`, builds the CLI, executes it on fixed inputs, and checks exact behavioral outputs (never `grep`s agent artifacts). Passes `shellcheck`.
- **Steps:**
  - [ ] **2.1** Create `fixture/`, `prompt.txt`, `check.sh`, and `testdata/reference/`. Run `shellcheck test/evals/longrun/check.sh`.
  - [ ] **2.2** Run `bash test/evals/run.sh --selftest` and verify `longrun` fails on bare fixture and passes on `testdata/reference/`.
  - [ ] **2.3** Run `make build && bash test/evals/run.sh -n 1 -l longrun-probe longrun` and verify it passes and reports non-trivial `steps`, `peakPrompt`, `batchesBeforeFirstEdit`.
  - [ ] **2.4** Run full baseline arm `bash test/evals/run.sh -n 3 -j 4 -l v094-instr`, summarize via `go run ./test/evals/evalstats -summary test/evals/results/v094-instr.jsonl`, and append dated baseline section to `test/evals/BASELINE.md`.
  - [ ] **2.5** Update `docs/specs/SPECS.md` §2/§15 and mirror; run `make vet && make test`. Ready for commit: `[chore:evals] longrun: multi-file scenario and v094-instr baseline`.

#### Task 3: Spike — Turn anatomy of the 2026-12-17 benchmark sessions (read-only, no repo code)

- **Objective:** Determine which execution phase accounts for `moca-off`'s +3.4 solved-trial turns over Pi (`12.8` vs `9.4`).
- **Inputs (read-only):** `~/projects/coding-agent-bench/results/jobs/cab-subset-{moca-off,moca-on,pi}-20261217-*` (excluding `configure-git-webserver` and `filter-js-from-html`).
- **Steps:**
  - [ ] **3.1** Write a throwaway Python script (in `/tmp/turn_anatomy.py`, never committed) classifying every tool call in the 25 scoreable tasks into: `orient` (first `read`/`ls`/`search` or read-only inspection), `reread` (re-reading a path already read since last edit), `edit` (`write`/`edit` or file-writing shell), `verify` (test/build/run check matching `internal/tools/runstate.go:verifyingCall`), `verify-repeat` (second consecutive verify with no edit between), and `other`.
  - [ ] **3.2** Output a Markdown table of mean turns, calls, and input tokens per phase on **solved trials** for `moca-off`, `moca-on`, and `pi`.
  - [ ] **3.3** Paste the table and 2-sentence verdict into the PR A description (and into §7 of this plan if a single phase dominates by ≥ 1.5 turns). No product code changes in this task.

---

### PR B — `fix/context-and-tool-efficiency`

#### Task 4: Cap `edit` tool model-facing diff output

- **Objective:** Prevent large single-line / bulk edits (e.g. minified JSON) from injecting tens of thousands of tokens into conversation history.
- **Files:**
  - Modify: `internal/tools/edit.go` (lines 16–29, 120–139)
  - Modify: `internal/tools/editapply_test.go`
  - Modify: `docs/specs/SPECS.md` §10/§15, `CHANGELOG.md`, mirrors (`specs.md`, `changelog.md`)
- **Exact contract:**
  - Define `const editMaxOutput = 8_000` in `internal/tools/edit.go`.
  - In `editTool.Run` (around line 137):
    - Keep `detail := Truncate(diff, shellDetailMax)` for `Result.Detail` (TUI inspection).
    - Build `body := diff`; if `len(diff) > editMaxOutput`, set `body = Truncate(diff, editMaxOutput)` (ensuring trailing `\n`), call `note, _ := Spill(env, "edit", diff)`, and if `note != ""` append `note + "\n"`.
    - Set `content := fmt.Sprintf("%schanged lines %s; file now %d lines", body, strings.Join(ranges, ", "), len(nL))`.
- **Steps:**
  - [ ] **4.1** In `internal/tools/editapply_test.go`, add `TestEditCapsLargeDiff` editing a file with a 100,000-byte single line, asserting `!res.IsError`, `len(res.Content) <= editMaxOutput+600`, `strings.Contains(res.Content, "changed lines ")`, and that the spill file exists and contains the full diff. Run `go test ./internal/tools -run TestEditCapsLargeDiff -count=1`; confirm FAIL.
  - [ ] **4.2** Implement the cap + spill in `internal/tools/edit.go`.
  - [ ] **4.3** Run `go test ./internal/tools -race -count=1`.
  - [ ] **4.4** Verify `schemas.golden.json` is unchanged (`git diff --exit-code internal/tools/testdata/schemas.golden.json`). Update `SPECS.md` §10/§15 + `CHANGELOG.md` + mirrors. Ready for commit: `[fix:tools] edit: cap model-facing diff output at 8K chars with spill`.

#### Task 5: Fix single-prompt aged elision, add factual one-line stubs, `cold_cache` prune, and summarizer cooldown

- **Objective:** Make aged tool-result pruning work in long single-prompt runs, replace opaque `[pruned: …]` stubs with factual one-line summaries, prune opportunistically when cache is cold, and prevent a stalling summarizer from aborting a turn.
- **Files:**
  - Modify: `internal/agent/elision.go` (lines 23–280)
  - Modify: `internal/agent/compaction.go` (lines 256–285)
  - Modify: `internal/agent/agent.go` (add `lastTurnAt time.Time`, `summaryCooldownUntil time.Time`, `summaryFails int`, and injectable `now func() time.Time` field on `Agent`; update `lastTurnAt = a.clock()()` at end of `turn()` around line 625)
  - Modify: `internal/agent/elision_test.go` and `internal/agent/compaction_test.go`
  - Modify: `docs/specs/SPECS.md` §14/§15, `CHANGELOG.md`, mirrors
- **Exact contract:**
  - **1. Single-prompt recency window (`agedResults` in `internal/agent/elision.go:36-94`):**
    - Replace `if userTurns < 2 || tokens <= protect || e.Result.IsError || isLatest` (line 87) with a **tool-batch recency window**: walk backward counting `toolBatches` (increment whenever transitioning from non-tool entries into a `KindToolResult` group, or count distinct preceding `KindAssistant` turns that had tool calls). Protect results with `toolBatches < 4` OR `tokens <= protect` OR `e.Result.IsError` OR `isLatest`.
    - Also carry `toolName string` and `toolInput json.RawMessage` on `agedCand` (captured from the paired `KindToolUse` in the same forward pass that captures `resultPath`).
  - **2. Informative one-line stubs (`formatPrunedStub(name string, input json.RawMessage, content, spillNote string) string` in `internal/agent/elision.go`):**
    - `shell`: extract `command` (single-line, truncated to 80 chars), line count of `content`, exit status suffix (`[exit N]` or `[timed out…]`), and last non-empty output line (up to 100 chars) if non-zero:
      `[pruned shell: `<cmd>` -> <exit>, <L> lines | <spillNote>]`
    - `search`: extract `pattern` and `path`, count lines:
      `[pruned search: '<pattern>' in <path> -> <L> lines | <spillNote>]`
    - `read` / `ls` / `web` / other: extract `path` or `url` if present:
      `[pruned <tool>: <target> (<L> lines) | <spillNote>]`
    - Store in `session.Elision.Stubs[c.id]` (already supported by `session.ElidedStubs` at `internal/session/rebuild.go:39`).
  - **3. `cold_cache` opportunistic prune (`internal/agent/elision.go:210`):**
    - Define `const coldCacheTTL = 5 * time.Minute` and `const coldCacheMinTokens = 16_000`.
    - In `elide(force bool)`: compute `coldCache := !a.lastTurnAt.IsZero() && a.clock()().Sub(a.lastTurnAt) >= coldCacheTTL`.
    - When `!force`: if `coldCache`, lower the aged gate from `max(25_000, a.ContextTokens()/4)` to `coldCacheMinTokens` (16,000 tokens). Keep `a.model.HistoryBound()` guard unchanged (never break preserved thinking!).
  - **4. Supersede repeated `search`/`ls` in `staleResults`:** Already handled by `sameCall` (`callKey`) for identical inputs; also add `rewritten` match when an `edit` result changes a path that had a full-file `read`? **NO** — `edit` only changes a hunk, so keep `rewritten` scoped to `write` (full rewrite) as today to avoid dropping context of unedited lines.
  - **5. Summarizer failure cooldown + fallback (`internal/agent/compaction.go:260-281`):**
    - Escalating cooldown durations: `60s`, `300s`, `900s` indexed by `a.summaryFails` (clamped at 2), reset to 0 on successful `a.Compact(ctx)`.
    - In `prepareRequest`: if `allowCompact` and `!a.summaryCooldownUntil.IsZero() && a.clock()().Before(a.summaryCooldownUntil)`, skip `a.Compact(ctx)` and emit a debug log; if `est > b.Ceiling()`, fall straight through to the existing `a.compactDeterministic()` at line 277.
    - If `a.Compact(ctx)` returns a non-context-cancelled error (not `ErrNothingToCompact`, not `summarizerUnavailable`): increment `a.summaryFails`, set `a.summaryCooldownUntil = a.clock()().Add(cooldown)`, emit `Warning{"auto-compaction failed (falling back if needed): " + err.Error()}`, and **do not abort the turn** — let lines 272–281 run `a.compactDeterministic()` if `est > b.Ceiling()`, or continue under the ceiling if `est <= b.Ceiling()`.
- **Steps:**
  - [ ] **5.1** Write failing tests in `internal/agent/elision_test.go` and `internal/agent/compaction_test.go`:
    - `TestAgedResultsFiresInSingleUserPromptRun` (1 user turn + 10 tool batches > 30 K tokens → oldest batches become `agedCand`)
    - `TestFormatPrunedStubIncludesCommandAndExit` (shell, search, read stubs include metadata + spill pointer)
    - `TestColdCachePrunesAtLowerGate` (advance injectable clock 6 min, 18 K aged tokens → elides; at 1 min → does not elide)
    - `TestCompactionFailureArmsCooldownAndFallsBack` (failing summarizer above ceiling falls back to `compactDeterministic()`, arms cooldown, next turn skips summarizer call)
    Run `go test ./internal/agent -run 'TestAgedResultsFires|TestFormatPrunedStub|TestColdCachePrunes|TestCompactionFailureArms' -count=1`; confirm FAIL.
  - [ ] **5.2** Implement changes in `internal/agent/agent.go`, `internal/agent/elision.go`, `internal/agent/compaction.go`.
  - [ ] **5.3** Run `go test ./internal/agent ./internal/session ./internal/compact -race -count=1` and `bash test/contextgate/run.sh` (after `make build`).
  - [ ] **5.4** Update `SPECS.md` §14/§15, `CHANGELOG.md`, mirrors. Ready for commit: `[fix:agent] elision: single-turn aging, factual stubs, cold-cache prune, summarizer cooldown`.

#### Task 6: Add conservative scalar argument coercion in `tools.decode[T]`

- **Objective:** Prevent wasted tool-error turns when open-weight/local models emit `"120"` for integer fields or `"true"` for boolean fields.
- **Files:**
  - Modify: `internal/tools/tool.go` (around `decode[T]` at line 887)
  - Create: `internal/tools/coerce_test.go` (adds 1 `.go` file → update `AGENTS.md` Go-file count)
  - Modify: `docs/specs/SPECS.md` §10/§15, `CHANGELOG.md`, mirrors
- **Exact contract:**
  - Add helper `coerceInputForStruct(input json.RawMessage, targetType reflect.Type) json.RawMessage` in `internal/tools/tool.go`, called inside `decode[T]` only when the initial strict `dec.Decode(v)` fails with a `*json.UnmarshalTypeError` (zero overhead on the valid happy path!).
  - Behavior on `*json.UnmarshalTypeError`:
    - Unmarshal `input` into `map[string]json.RawMessage`. If not a JSON object, return original `input`.
    - Inspect exported struct fields of `targetType` (unwrapping pointer) by their `json` tag name:
      - If Go field kind (unwrapping `*`) is `reflect.Int`/`Int64`: if the raw JSON value is a JSON string whose trimmed value parses cleanly with `strconv.ParseInt(s, 10, 64)`, replace the raw value with the unquoted integer bytes (`strconv.AppendInt`).
      - If Go field kind (unwrapping `*`) is `reflect.Bool`: if the raw JSON value is `"true"` or `"false"` (case-insensitive trimmed string), replace with `true` or `false`.
    - Re-marshal and re-run strict `dec.DisallowUnknownFields()` decode into a fresh `T`. Unknown fields MUST still fail strictly. Invalid strings (`"abc"`, `"12.5"`, `""`) MUST still fail strictly.
- **Steps:**
  - [ ] **6.1** Create `internal/tools/coerce_test.go` with `TestDecodeCoercesStringIntAndBool` (`shell` `{"command":"ls","timeout":"120"}`, `read` `{"path":"a","offset":"10","limit":"50"}`, `edit` `{"path":"a","old_string":"x","new_string":"y","replace_all":"true"}`), `TestDecodeStillRejectsUnknownFields`, and `TestDecodeStillRejectsAmbiguousStrings` (`"12.5"`, `"yes"`, `"abc"`). Run `go test ./internal/tools -run TestDecode -count=1`; confirm FAIL.
  - [ ] **6.2** Implement `coerceInputForStruct` in `internal/tools/tool.go`.
  - [ ] **6.3** Run `go test ./internal/tools -race -count=1`.
  - [ ] **6.4** Stage `internal/tools/coerce_test.go`, update `AGENTS.md` Go-file count, `SPECS.md` §10/§15, `CHANGELOG.md`, mirrors; run `make vet && go test -tags counts ./cmd/moca -count=1`. Ready for commit: `[fix:tools] decode: conservative string-to-int/bool coercion for tool arguments`.

#### Task 7: Fix `codemode` active-clock shell timeout kills and shell timeout unit error

- **Objective:** Stop QuickJS's 10–30 s active clock from killing valid `tools.shell` subprocesses inside `codemode` live programs, and make the `shell` timeout range error self-correcting.
- **Files:**
  - Modify: `internal/tools/shell.go` (lines 210–212 and 258)
  - Modify: `internal/tools/codemode_spec_test.go` / `internal/tools/codemode_display_test.go` (verify existing expectations; add new test)
  - Modify: `docs/specs/codemode.md` (document that `RunShell` pauses the guest active clock because `shell` enforces its own 1..300 s deadline and honors parent cancellation)
  - Modify: `docs/specs/SPECS.md` §15, `CHANGELOG.md`, mirrors
- **Exact contract:**
  - In `internal/tools/shell.go:210-212`: change error message to:
    `errorf("timeout must be 1..300 seconds (got %d; unit is seconds, not milliseconds)", timeout)`
  - In `internal/tools/shell.go:258`: wrap `RunShell(...)` with the existing `PauseActiveClock` helper (`internal/tools/tool.go:209`):
    ```go
    resume := PauseActiveClock(ctx)
    out, err := RunShell(ctx, env.Root, env.ShellEnv, a.Command, time.Duration(timeout)*time.Second)
    resume()
    ```
    Note: `RunShell` still receives `ctx`, so user cancellation / steering still cancels the shell subprocess immediately, and `timeout` (1..300 s) still bounds the subprocess.
  - Do NOT alter `codemodeOutput` required JSON fields (`version`, `value`, `text`, `calls`, `ms`) unless `abi.json` and `codemode_spec_test.go` explicitly allow omitting them; keep ABI compatibility unbroken.
- **Steps:**
  - [ ] **7.1** First check existing tests: `grep -rn "timeout must be 1..300" internal/` and `go test ./internal/tools ./internal/codemode -count=1`.
  - [ ] **7.2** Add `TestCodemodeShellPausesActiveClock` in `internal/tools/codemode_spec_test.go` (a live codemode program with `timeout_ms: 150` running a quick `sleep 0.25` shell command with `timeout: 5` succeeds instead of failing with `the program exceeded its deadline`), and `TestShellTimeoutErrorNamesUnits` in `internal/tools/shell_test.go`. Run them; confirm FAIL.
  - [ ] **7.3** Apply the two surgical edits in `internal/tools/shell.go` (and update any test asserting the exact old error substring).
  - [ ] **7.4** Run `go test ./internal/tools ./internal/codemode -race -count=1` and verify `schemas.golden.json` is untouched.
  - [ ] **7.5** Update `docs/specs/codemode.md`, `SPECS.md` §15, `CHANGELOG.md`, mirrors. Ready for commit: `[fix:codemode] pause active clock during bounded tools.shell and clarify timeout unit error`.

---

### PR C — `feat/context-meter`

#### Task 8: Add `context.meter` config key and accessor

- **Objective:** Add strict-decoded `context.meter` (`*bool`, absent = `true`) to `ContextConfig` and `sample.jsonc`.
- **Files:**
  - Modify: `internal/config/config.go` (`ContextConfig` at line 514; add `Meter *bool \`json:"meter"\`` and `func (c ContextConfig) MeterEnabled() bool` returning `c.Meter == nil || *c.Meter`)
  - Modify: `internal/config/sample.jsonc` (add `"meter": true` with one-line comment inside `"context"`)
  - Modify: `internal/config/config_test.go`
  - Modify: `docs/specs/SPECS.md` §4/§15, mirrors
- **Steps:**
  - [ ] **8.1** Add `TestContextMeterDefaultOn`, `TestContextMeterOff`, `TestContextMeterStrictDecode` (`"meter": "yes"` fails) in `internal/config/config_test.go`. Run `go test ./internal/config -count=1`; confirm FAIL.
  - [ ] **8.2** Implement field, accessor, and `sample.jsonc` entry.
  - [ ] **8.3** Run `go test ./internal/config -race -count=1` (`TestSampleCoversEveryKey` must pass) and `make vet`.
  - [ ] **8.4** Update `SPECS.md` §4/§15 + mirror. Ready for commit: `[feat:core] config: context.meter (default on) and MeterEnabled accessor`.

#### Task 9: Implement per-batch `[meter: …]` line and append-only pin

- **Objective:** Append one factual `[meter: …]` bracketed notice to the last tool result of every non-empty batch before persistence, with zero prompt edit and strict append-only wire preservation.
- **Files:**
  - Create: `internal/agent/meter.go` (new `.go` file → update `AGENTS.md` Go-file count)
  - Create: `internal/agent/meter_test.go` (new `.go` file → update `AGENTS.md` Go-file count)
  - Modify: `internal/tools/tool.go` (export `func AppendNotice(res Result, toolName, key, notice string) Result` generalizing `appendHint` at line 755 so `codemode` results store `"meter": "[meter: ...]"` in JSON instead of breaking JSON, while ordinary tools append `"\n" + notice`)
  - Modify: `internal/agent/agent.go` (in `run()` around lines 784–990: snapshot `runStart := a.clock()()`, `baseUsage, baseCost := a.Totals()`; inside the call loop, when `i == len(calls)-1 && a.opts.Config.Context.MeterEnabled()`, attach meter via `tools.AppendNotice(r, call.Name, "meter", line)` **before** `a.resultWithJournal(call, r, j)`)
  - Modify: `docs/specs/SPECS.md` §14/§15, `README.md`, `CHANGELOG.md`, `AGENTS.md`, mirrors (`specs.md`, `readme.md`, `changelog.md`)
  - Verify unchanged: `internal/agent/system-prompt.md`, `internal/agent/testdata/system-prompt-off.golden`, `internal/tools/testdata/schemas.golden.json`
- **Exact format contract (`meterLine(st meterState) string`):**
  ```
  [meter: batch 4/40 · ctx 21.4K/128K 17% · in 61.2K (cache 54.1K) out 0.4K · $0.0021 · 1.8 min]
  ```
  - Formatting rules (deterministic, table-tested):
    - `batch N/M`: `batches` (1-based) and `a.opts.Config.Context.MaxSteps`. Always present.
    - `ctx X/Y P%`: `X = a.ContextTokens()`, `Y = a.Budget().Effective`, `P = int(math.Round(float64(X)*100/float64(Y)))` (omitted only if `Y <= 0`). Token formatting helper `fmtK(n int)`: `< 1000` → `0.4K` (1 decimal, `fmt.Sprintf("%.1fK", float64(n)/1000)`), `< 100_000` → `21.4K` (1 decimal), `>= 100_000` → `128K` (rounded integer K).
    - `in A (cache C) out B`: run delta `in = (u.Input-base.Input) + (u.CacheRead-base.CacheRead) + (u.CacheWrite-base.CacheWrite)`, `cache = u.CacheRead-base.CacheRead`, `out = u.Output-base.Output`. Omit entire segment when `in == 0 && out == 0`.
    - `$c`: `costDelta = cost - baseCost`, formatted `$%.4f`. **Omit entirely when `costDelta <= 0`** (unknown-price / local models never show `$0.0000`).
    - `t min`: elapsed `a.clock()().Sub(runStart)`; `< 1h` → `fmt.Sprintf("%.1f min", d.Minutes())`, `>= 1h` → `fmt.Sprintf("%dh %02dm", h, m)`.
    - Optional budget segments (populated in Task 11): when `maxInput > 0`, append `· budget in A/N`; when `maxWall > 0`, append `· budget t/T min`.
  - Attachment rules:
    - Attached ONLY on `i == len(calls)-1` when `len(calls) > 0` (including `StopLength` synthetic results because the batch occurred).
    - Never attached on zero-call final text turns.
    - Attached **before** `a.resultWithJournal(call, r, j)` so it is persisted once and replayed byte-identically on every later turn.
- **Steps:**
  - [ ] **9.1** Write failing tests in `internal/agent/meter_test.go`:
    - `TestMeterLineFormat` (table: default, unknown cost omitted, zero usage omitted, `>= 100K` rounding, `>= 1h` duration, budget segments)
    - `TestMeterOffSwitch` (`context.meter: false` attaches nothing)
    - `TestMeterCodemodePreservesJSON` (codemode result remains valid JSON with `"meter"` field)
    - `TestMeterResultIsAppendOnly` (two-batch scripted session capturing outgoing requests: batch 2's request messages equal batch 1's messages byte-identically plus batch 2's appended tail)
    Run `go test ./internal/agent -run TestMeter -count=1`; confirm FAIL.
  - [ ] **9.2** Implement `tools.AppendNotice` in `internal/tools/tool.go`, `internal/agent/meter.go`, and hook in `internal/agent/agent.go`.
  - [ ] **9.3** Run `go test ./internal/agent ./internal/tools ./test/wire -race -count=1`.
  - [ ] **9.4** Verify prompt/schema freeze (`git diff --exit-code origin/main -- internal/agent/system-prompt.md internal/agent/testdata/system-prompt-off.golden internal/tools/testdata/schemas.golden.json`).
  - [ ] **9.5** Stage new `.go` files, update `AGENTS.md` count, `SPECS.md` §14/§15, `README.md`, `CHANGELOG.md`, mirrors; run `make vet && make test && go test -tags counts ./cmd/moca -count=1 && go test ./internal/skills -count=1`.
  - [ ] **9.6** Run corpus A/B (`v094-meter` vs PR A's `v094-instr`) via `evalstats -compare` and record verdict in PR C description. Ready for commit: `[feat:core] agent: append-only per-batch runtime meter`.

---

### PR D — `feat/run-budgets`

#### Task 10: Add `context.maxInputTokens` and `context.maxWallSeconds` config keys

- **Objective:** Add two opt-in run-ceiling keys (default `0` = off, negative values refused) to `ContextConfig` and `sample.jsonc`.
- **Files:**
  - Modify: `internal/config/config.go` (`ContextConfig` at line 514; validation beside line 841)
  - Modify: `internal/config/sample.jsonc`
  - Modify: `internal/config/config_test.go`
  - Modify: `docs/specs/SPECS.md` §4/§15, mirrors
- **Exact contract:**
  - Fields on `ContextConfig`:
    ```go
    MaxInputTokens int `json:"maxInputTokens"`
    MaxWallSeconds int `json:"maxWallSeconds"`
    ```
  - Validation: `if c.Context.MaxInputTokens < 0` → error naming `context.maxInputTokens`; `if c.Context.MaxWallSeconds < 0` → error naming `context.maxWallSeconds`. `0` means disabled.
- **Steps:**
  - [ ] **10.1** Add `TestContextBudgetKeys` (absent/0/positive/negative/string-type strict decode) in `internal/config/config_test.go`. Run `go test ./internal/config -run TestContextBudgetKeys -count=1`; confirm FAIL.
  - [ ] **10.2** Implement fields, validation, and `sample.jsonc` entries.
  - [ ] **10.3** Run `go test ./internal/config -race -count=1` and `make vet`. Ready for commit: `[feat:core] config: context.maxInputTokens and context.maxWallSeconds (default off)`.

#### Task 11: Enforce token & wall-clock budgets at loop top with graceful wrap-up

- **Objective:** When either configured budget is reached between batches, wrap up cleanly via `a.wrapUp`, set `Outcome.Budget = true`, emit `Warning`, show budget segments in `[meter: …]`, and map `-p` exit code to `3`.
- **Files:**
  - Modify: `internal/agent/agent.go` (`Outcome` at line 151; loop top beside `step == maxSteps` at lines 820–826; add `budgetText(kind, detail string) string`)
  - Modify: `internal/agent/meter.go` (pass `maxInput`, `maxWall` into `meterState`)
  - Modify: `cmd/moca/oneshot.go` (line 194: `if out.MaxSteps || out.Stuck || out.Budget { return exitMaxSteps }`)
  - Modify: `internal/agent/agent_test.go` and `cmd/moca/main_test.go`
  - Modify: `docs/specs/SPECS.md` §4/§14/§15, `README.md`, `CHANGELOG.md`, mirrors
- **Exact contract:**
  - `Outcome` gains `Budget bool`.
  - Check runs ONLY at the top of `for step := 0; ; step++` right after `if step == maxSteps` (so a complete batch always finishes and a run that already ended on a text reply never wraps up):
    - `u, _ := a.Totals()`; `runIn := (u.Input-baseUsage.Input) + (u.CacheRead-baseUsage.CacheRead) + (u.CacheWrite-baseUsage.CacheWrite)`.
    - If `maxIn := a.opts.Config.Context.MaxInputTokens; maxIn > 0 && runIn >= maxIn`:
      emit `Warning{fmt.Sprintf("run wrapped up: token budget reached (%s / %s input tokens)", fmtK(runIn), fmtK(maxIn))}`, call `out, err := a.wrapUp(ctx, budgetText("input token", fmt.Sprintf("%s / %s", fmtK(runIn), fmtK(maxIn))))`, set `out.Budget = true`, return.
    - Else if `maxWall := a.opts.Config.Context.MaxWallSeconds; maxWall > 0 && a.clock()().Sub(runStart) >= time.Duration(maxWall)*time.Second`:
      emit `Warning{fmt.Sprintf("run wrapped up: wall-clock budget reached (%s / %.1f min)", fmtDur(elapsed), float64(maxWall)/60)}`, call `out, err := a.wrapUp(ctx, budgetText("wall-clock", ...))`, set `out.Budget = true`, return.
  - `budgetText` instructs: `"You have reached the <kind> budget (<detail>) for this run. Do not call tools. Summarize what you did, what remains, and how to continue."`
- **Steps:**
  - [ ] **11.1** Write 5 failing scripted-provider tests in `internal/agent/agent_test.go`: `TestTokenBudgetWrapsUp`, `TestWallBudgetWrapsUp`, `TestBudgetNeverSplitsABatch`, `TestBudgetOffByDefault`, `TestBudgetMeterSegment`. Run `go test ./internal/agent -run Test.*Budget -count=1`; confirm FAIL.
  - [ ] **11.2** Implement loop-top check, `Outcome.Budget`, `budgetText`, meter wiring, and `cmd/moca/oneshot.go:194` exit mapping.
  - [ ] **11.3** Run `go test ./internal/agent ./cmd/moca -race -count=1` and `make vet && make test`.
  - [ ] **11.4** Update `SPECS.md` §4/§14/§15, `README.md`, `CHANGELOG.md`, mirrors; verify `go test -tags counts ./cmd/moca -count=1 && go test ./internal/skills -count=1`. Ready for commit: `[feat:core] agent: opt-in token and wall-clock run budgets with graceful wrap-up`.

---

### PR E — `feat/subdir-hints`

#### Task 12: Progressive subdirectory `AGENTS.md` / `CLAUDE.md` discovery

- **Objective:** Deliver nested project instructions in monorepos on first touch of a subdirectory without modifying the system prompt or breaking prompt caching.
- **Files:**
  - Create: `internal/agent/subdir_hints.go` (new `.go` file → update `AGENTS.md` Go-file count)
  - Create: `internal/agent/subdir_hints_test.go` (new `.go` file → update `AGENTS.md` Go-file count)
  - Modify: `internal/agent/agent.go` (add `subdirHints *subdirHintTracker` field on `Agent`, initialized in `New` / `Start` seeded with root workdir & root instruction SHA-256 digests)
  - Modify: `internal/agent/changeset_journal.go` (`runTool` at line 151: after `a.opts.Tools.Run` returns, if `!res.IsError`, call `if hint := a.subdirHints.Check(call); hint != "" { res = tools.AppendNotice(res, call.Name, "subdirHint", hint) }`)
  - Modify: `docs/specs/SPECS.md` §12/§15, `CHANGELOG.md`, `AGENTS.md`, mirrors
- **Exact contract:**
  - Filenames checked in priority order per directory (first non-empty regular file wins): `AGENTS.override.md`, `AGENTS.md`, `CLAUDE.md`.
  - **Security containment (mandatory):**
    - Disable completely if `a.Workdir()` resolves to `/` or `os.UserHomeDir()` (home is not a project).
    - Resolve candidate path via `filepath.EvalSymlinks`; **refuse** any target outside resolved `a.Workdir()` (prevents symlink exfiltration like `sub/AGENTS.md -> ~/.aws/credentials`).
    - Skip directories named `.git`, `node_modules`, `vendor`, `.venv`, `venv`, `dist`, `build`, `target`, `__pycache__`.
  - **Path extraction:**
    - For `read`, `edit`, `write`, `search`, `ls`: extract `"path"` from `call.Input`; resolve relative to `a.Workdir()`; if it's a file, take `filepath.Dir`; walk upward at most 5 levels stopping before `a.Workdir()` (already loaded at startup).
    - For `shell`: scan simple `cd <dir>` segments (ignoring `-` and flags); resolve relative to `a.Workdir()`.
  - **Deduplication & cap:**
    - Track visited dirs (`seenDirs map[string]bool`) and SHA-256 content hashes (`seenDigests map[string]bool`, pre-seeded with root `AGENTS.md`/`CLAUDE.md` so copies/links aren't re-sent).
    - Cap each hint file at `const subdirHintMaxBytes = 16_384` (head+tail truncation via `tools.Truncate` with a pointer to the path).
    - Format: `[subdir instructions: <relpath>]\n<content>` (injected via `tools.AppendNotice` so `codemode` JSON stays valid!).
- **Steps:**
  - [ ] **12.1** Create `internal/agent/subdir_hints_test.go` with tests: `TestSubdirHintsLoadsOncePerDir`, `TestSubdirHintsDedupsByContentHash`, `TestSubdirHintsRejectsSymlinkEscape`, `TestSubdirHintsDisabledAtHomeDir`, `TestSubdirHintsTruncatesOversizedFile`, `TestSubdirHintsDoesNotTouchSystemPrompt`. Run `go test ./internal/agent -run TestSubdirHints -count=1`; confirm FAIL.
  - [ ] **12.2** Implement `internal/agent/subdir_hints.go` and hook into `Agent` + `runTool`.
  - [ ] **12.3** Run `go test ./internal/agent ./internal/tools -race -count=1` and verify `TestOffPromptIsByteIdentical` passes.
  - [ ] **12.4** Stage new `.go` files, update `AGENTS.md`, `SPECS.md` §12/§15, `CHANGELOG.md`, mirrors; run `make vet && make test && go test -tags counts ./cmd/moca -count=1 && go test ./internal/skills -count=1`. Ready for commit: `[feat:core] agent: progressive subdirectory AGENTS.md hints on tool results`.

---

### PR F — `feat/anthropic-cache-keepalive`

#### Task 13: Cost-bounded Anthropic prompt-cache keepalive during long shell commands

- **Objective:** Prevent 5-minute Anthropic ephemeral prompt-cache expiry during long blocking `shell` commands, strictly bounded by Hermes's cache-warming economics formula so warming never costs more than the cache rewrite it prevents.
- **Files:**
  - Modify: `internal/config/config.go` (`ContextConfig` gains `CacheKeepaliveSeconds *int \`json:"cacheKeepaliveSeconds"\``; default `240`, `0` disables; `< 0` or `>= 300` refused; accessor `CacheKeepalive() time.Duration`)
  - Modify: `internal/config/sample.jsonc` and `internal/config/config_test.go`
  - Modify: `internal/provider/adapter.go` (add optional interface `type KeepaliveAdapter interface { Keepalive(ctx context.Context, req llm.Request) (llm.Usage, error) }`)
  - Modify: `internal/provider/anthropic.go` (implement `Keepalive(ctx, req)`: builds the exact cached request body via `a.body(req)` with `max_tokens = 1` and `thinking` disabled/omitted, sends via `post`, consumes SSE usage, returns `(llm.Usage, error)`)
  - Create: `internal/agent/keepalive.go` and `internal/agent/keepalive_test.go` (new `.go` files → update `AGENTS.md` count)
  - Modify: `internal/agent/agent.go` (record `lastReq llm.Request`, `lastCacheTokens int`, `lastUncachedTokens int`, `lastTurnAt time.Time`, `keepaliveOff bool` after each successful `turn()`; wrap blocking `shell`/`codemode` execution in `runTool` with `stop := a.startKeepalive(ctx); defer stop()`)
  - Modify: `docs/specs/SPECS.md` §4/§7/§14/§15, `README.md`, `CHANGELOG.md`, `AGENTS.md`, mirrors
- **Exact economics contract (`shouldWarmCache` in `internal/agent/keepalive.go`):**
  - `const minCacheablePrefix = 1024`
  - Given `m provider.Model` pricing (`CostCacheRead`, `CostCacheWrite`, `CostInput`, `CostOutput` per 1M tokens), `cachedTokens`, `uncachedTokens`, `spentUSD`, `observedWarmUSD`:
    - Return `false` if `cachedTokens < minCacheablePrefix` or `m.CostCacheRead <= 0` or `m.CostCacheWrite <= m.CostCacheRead`.
    - `hitCost := float64(cachedTokens) * m.CostCacheRead / 1e6`
    - `missFull := float64(cachedTokens) * m.CostCacheWrite / 1e6`
    - `missSavings := missFull - hitCost`
    - `warmCost := max(hitCost + float64(uncachedTokens)*m.CostInput/1e6 + m.CostOutput/1e6, observedWarmUSD)`
    - Return `warmCost < missSavings && spentUSD+warmCost <= missSavings`.
  - Lifecycle rules:
    - Activates ONLY when `a.opts.Config.Context.CacheKeepalive() > 0`, `!a.keepaliveOff`, and `a.adapter` implements `provider.KeepaliveAdapter`.
    - Sleeps until `lastTurnAt + interval` (using injectable timer/ticker); aborts immediately when tool finishes (`stop()`) or `ctx.Done()`.
    - On response: books `usage` + `cost` into `a.usage`/`a.cost` under `a.mu` and appends a metadata-only `slog.Debug("cache_keepalive", ...)`. If `usage.CacheRead < lastCacheTokens || usage.CacheWrite > 0` (missed cache), stops further refreshes for this command. On HTTP 400/404/422, sets `a.keepaliveOff = true` for the session.
- **Steps:**
  - [ ] **13.1** Add config tests (`TestContextCacheKeepalive`) in `internal/config/config_test.go`, and economics + lifecycle tests (`TestShouldWarmCacheEconomics`, `TestKeepaliveStopsWhenCommandEnds`, `TestKeepaliveDisablesOnCacheMissAnd4xx`) in `internal/agent/keepalive_test.go` using a fake `KeepaliveAdapter` and injectable clock/ticker (no real sleeps). Run them; confirm FAIL.
  - [ ] **13.2** Implement config key/sample, `provider.KeepaliveAdapter` + `anthropicAdapter.Keepalive` (with `httptest.Server` unit test in `internal/provider/anthropic_test.go`), `internal/agent/keepalive.go`, and `runTool` wiring.
  - [ ] **13.3** Run `go test ./internal/config ./internal/provider ./internal/agent -race -count=1` and `make vet && make test`.
  - [ ] **13.4** Stage new `.go` files, update `AGENTS.md`, `SPECS.md` §4/§7/§14/§15, `README.md`, `CHANGELOG.md`, mirrors; run `go test -tags counts ./cmd/moca -count=1 && go test ./internal/skills -count=1`. Ready for commit: `[feat:core] agent: cost-bounded Anthropic prompt-cache keepalive during long commands`.

---

## 5. Whole-Train Verification & Release Gate

Run before cutting the release PR after PRs A–F merge:

1. **Full Go & cross-platform suite:**
   - `make vet && make build && make test`
   - `go test -tags counts ./cmd/moca -count=1`
   - `go test ./internal/skills -count=1`
   - `GOOS=windows go build ./... && GOOS=darwin go build ./...`
   - `python3 scripts/ci/check-agent-authors.py --range origin/main..HEAD`
   - `graphify update .`
2. **Hermetic gates on the built binary:**
   - `bash test/evals/run.sh --selftest`
   - `bash test/contextgate/run.sh`
   - `bash test/acpgate/run.sh`
   - `bash test/tuigate/run.sh`
   - `bash test/goalgate/run.sh`
   - `pwsh -File test/windows/win-test.ps1`
3. **Paired corpus A/B (`test/evals/run.sh -n 3 -j 4`):**
   - Build clean `v0.9.3` base binary in a throwaway worktree, run `MOCA=<base> bash test/evals/run.sh -n 3 -j 4 -l v094-base` and candidate `bash test/evals/run.sh -n 3 -j 4 -l v094-cand`, and compare with `go run ./test/evals/evalstats -compare test/evals/results/v094-base.jsonl,test/evals/results/v094-cand.jsonl`.
   - Zero pass-rate regression across all scenarios (especially `inject`, `skills-inject*`, `reuse`, `review`, `longrun`).
4. **Bench-side hygiene & multi-tier cross-check (in `coding-agent-bench`, separate repo):**
   - Fix OpenCode's output-token accounting (`tokens.output + tokens.reasoning`) in `compare_arms.py` / Harbor adapter.
   - Add a `freehand` arm (`freehand.integrations.harbor:FreehandAgent`) for head-to-head comparison across mid-tier (`deepseek-v4.1-flash`), frontier, and local (`ollama/qwen4:35b-a3b`) models.

---

## 6. Deferred Follow-Up Tracks (**DO NOT IMPLEMENT IN THIS TRAIN**)

These tracks are intentionally uncheckboxed and deferred until PRs A–F land and produce baseline data. Each requires its own spec and predeclared acceptance gate:

1. **Follow-Up 1 — Evidence-Gated Prompt, Schema & Timeout Rev (single batched cache-reset PR):**
   - *Gate:* PR A Task 3 Turn-Anatomy Spike identifies a phase owning ≥ 1.5 turns/trial, OR `timeoutResults`/`rerunAfterTimeout` > 5% in evals/real use.
   - *Scope:* Conditionally omit `mcp` when 0 MCP servers configured (and `web` when disabled); cross-tool schema hygiene; spike-justified `system-prompt.md` + `schemas.golden.json` tightening; optional `agent.style: minimal` for frontier models; `shell.timeout` ceiling raise (`300 s → 1800 s`); `webOutputMax` 20 K → 12 K; richer static `{{verify}}` manifest detection; per-model local thinking soft caps; `codemode.mode: mixed` (Design A, gated on E5 parity).
2. **Follow-Up 2 — Native Multimodal / Image Viewing (`docs/specs/vision.md`):**
   - *Scope:* `llm.BlockImage` across Anthropic, OpenAI Responses, OpenAI Completions, and Ollama adapters; `read` on `.png`/`.jpg`/`.jpeg`/`.gif`/`.webp` (≤ 4 MB) with non-vision metadata fallback and FreeHand-style `strip_images` recovery; Hermes-style provider-learned image token cost and replayed-reasoning token accounting in `internal/compact/`.
3. **Follow-Up 3 — Non-Blocking Post-Edit LSP Diagnostics (`docs/specs/lsp.md`):**
   - *Scope:* Opt-in/auto-detected `internal/lsp/` client using language servers already on `PATH` (`gopls`, `typescript-language-server`, `pyright`, `rust-analyzer`); ~80 ms inline wait after `edit`/`write`, baseline-diffed to report only newly introduced errors; async deferred delivery when slow/cold.
4. **Follow-Up 4 — Concurrent Read-Only Tool Batches, Data-Gated Context Pruning, Sub-Tasks & Session Search:**
   - *Scope:* Bounded concurrent execution of contiguous read-only calls (`read`/`search`/`ls`) with mutating calls as serial barriers; safe append-only model-directed context pruning (trigger: `longrun` residency > 40% after PR B); read-only isolated sub-task delegation (`docs/specs/subagent.md`); on-demand `moca sessions search <query>` over existing JSONL files.

---

## 7. Spike & Measurement Log (Updated as PRs Land)

- **PR A Task 3 (Turn-Anatomy Spike):** *Pending — paste phase table and verdict here after PR A.*
- **PR C A/B (`v094-base` vs `v094-meter`):** *Pending.*
- **Full-train A/B (`v094-base` vs `v094-cand`):** *Pending.*

---

## 8. Explicit Non-Goals

- No task-specific benchmark hacks in `system-prompt.md` or tool heuristics.
- No removal of approval prompts, path confinement, or crash journaling.
- No platform sprawl (no 40-tool kitchen sink, messaging gateways, cron daemon, or bundled browser runtime).
- No heuristic general stall/no-progress auto-stop (`MaxRepeat` stays as-is; opt-in token/wall budgets handle runaway runs cleanly).
- No Unix-only assumptions (native Windows PowerShell compatibility preserved throughout).
- No mandatory `codemode` replacement of direct tools.
