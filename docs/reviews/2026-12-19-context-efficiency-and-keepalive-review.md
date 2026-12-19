# Branch Code Review: `main..HEAD` (`feat/anthropic-cache-keepalive`)

- **Date:** 2026-12-19
- **Branch / Range:** `feat/anthropic-cache-keepalive` (`main..4db5117`, 7 commits: `c7b2b5c` through `4db5117`)
- **Diff size:** 58 files changed, +3,916 / −153 lines across `cmd/moca`, `internal/agent`, `internal/config`, `internal/provider`, `internal/tools`, `internal/skills/builtin/self-knowledge/references`, `docs/specs`, `test/evals`, `AGENTS.md`, `README.md`, and `CHANGELOG.md`.
- **Ground truth:** `docs/specs/SPECS.md`, `docs/specs/codemode.md`.
- **Verification run (all green):**
  - `make vet` (`go vet ./...` + `gofmt -l .`) — clean.
  - `make test` (`go test ./... -race -count=1`) — all 24 Go packages pass.
  - `go test -tags counts ./cmd/moca -run TestSpecsTestCount -v` — pass (2,423 tests).
  - `python3 scripts/ci/check-agent-authors.py --range main..HEAD` — clean (7 commits, no agent authors or co-authors).
  - `shellcheck test/evals/longrun/check.sh` — clean.
  - `bash test/evals/run.sh --selftest longrun` — pass (`longrun` + library checks).
  - `diff -u` of `SPECS.md`, `README.md`, and `CHANGELOG.md` against `internal/skills/builtin/self-knowledge/references/` — byte-identical.

---

## Executive Summary

The 7-commit PR A–F train (`chore/eval-instruments`, `fix/context-and-tool-efficiency`, `feat/context-meter`, `feat/run-budgets`, `feat/subdir-hints`, `feat/anthropic-cache-keepalive`, plus the `BASELINE.md` measurements) is well-structured, adheres to `moca`'s strict layering and strict JSONC decoding conventions, keeps the eight-tool golden schema untouched, and ships clean unit tests for the happy paths.

However, this review identified **17 concrete findings** (**1 Critical**, **5 High**, **6 Medium**, **5 Low**) — several of which stem from **cross-feature interactions** across the stacked PRs or **security/protocol boundary misses**:

1. **Trust boundary bypass (`C-1`):** Progressive subdirectory hints (`internal/agent/subdir_hints.go`) initialize unconditionally in `agent.New`, bypassing `o.Env.Trusted` and injecting untrusted repository `AGENTS.md`/`CLAUDE.md`/`AGENTS.override.md` prompt instructions during untrusted TUI sessions and default `moca -p` (`--no-approve`) runs.
2. **Anthropic cache keepalive protocol, lifecycle, and accounting bugs (`H-1`, `H-2`, `H-3`, `M-5`):**
   - `anthropicAdapter.Keepalive` deletes `thinking` and `output_config` while leaving `cache_control: ephemeral` on `messages`, which invalidates Anthropic's `messages` cache on thinking-enabled Claude models and triggers an unusable 1.25× cache write.
   - `startKeepalive` does not cancel in-flight `ka.Keepalive` HTTP calls when a shell/codemode command ends (blocking `runTool` behind `wg.Wait()`), and `anthropicAdapter.Keepalive` omits the `context.WithCancel` guard `readSSE` requires to prevent scanner-goroutine leaks.
   - `a.lastCacheTokens` / `a.lastUncachedTokens` misclassify `resp.Usage.CacheWrite` as uncached, disabling keepalive on turn 1 / post-compaction and breaking `shouldWarmCache` economics whenever a turn grows the cache.
3. **Pruned-stub vs. meter/hint collision (`H-4`):** Because `context.meter` is on by default and appends `\n[meter: ...]` after `shell`'s `[exit N]` line, `elision.go`'s end-anchored `exitSuffixRe` / `timeoutSuffixRe` fail on almost every pruned single-shell batch, reporting `[exit ?]` and quoting the `[meter: ...]` line as a failure tail.
4. **Incomplete `Outcome.Budget` propagation (`H-5`, `M-4`):** `/goal` (`runGoalLoop`) does not stop on `out.Budget` (allowing up to 8 continuation rounds to bypass configured token/wall-clock ceilings), ACP `stopReason` reports `end_turn` instead of `max_turns`, and `outcomeKind` logs `"done"` instead of `"budget"`.

### Severity Breakdown by Subsystem

| Subsystem | Critical | High | Medium | Low | Total |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `internal/agent` (subdir hints, keepalive, elision, budgets, goal) | 1 | 4 | 5 | 1 | **11** |
| `internal/provider` (`anthropicAdapter.Keepalive`) | 0 | 1 | 0 | 0 | **1** |
| `internal/acp` (`stopReason`) | 0 | 0 | 1 | 0 | **1** |
| `internal/tools` (`edit`, `decode`) | 0 | 0 | 0 | 2 | **2** |
| `test/evals` & `docs` (`evalstats`, `longrun`, `SPECS.md`, `BASELINE.md`) | 0 | 0 | 0 | 2 | **2** |
| **Total** | **1** | **5** | **6** | **5** | **17** |

### Verdict

**Request changes before merging to `main`.** Address `C-1` and `H-1`–`H-5` (at minimum) before release, and consider defaulting `context.cacheKeepaliveSeconds` to `0` (opt-in) until `H-1` is verified against live Anthropic prompt-cache behavior with thinking models.

---

## Critical Findings

### C-1. `subdirHintTracker` bypasses the `Trusted` workdir gate, injecting untrusted repo `AGENTS.md` / `CLAUDE.md` / `AGENTS.override.md`
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/agent.go:265-268`, `internal/agent/changeset_journal.go:151-158`, `internal/agent/subdir_hints.go:35-72`
- **Scenario & Trace:**
  `moca`'s threat model treats repository instruction files (`AGENTS.md`, `CLAUDE.md`) as untrusted prompt-injection vectors until the user explicitly trusts the workdir (`internal/skills/instructions.go:19, 43`, `internal/tui/trust.go:39`, `cmd/moca/cli_test.go:514` `TestNoApproveSkipsProjectInstructions`).
  1. A user runs `moca -p "inspect sub/main.go"` on an untrusted clone (default `--no-approve`, so `Trusted == false`) or answers `N` to the TUI trust prompt.
  2. At startup, `skills.LoadInstructions` correctly skips root `AGENTS.md` because `trusted == false`.
  3. However, `agent.New` (`internal/agent/agent.go:266-268`) unconditionally creates `a.subdirHints = newSubdirHintTracker(o.Env.Root)` without checking `o.Env.Trusted`.
  4. On the first successful `read`, `ls`, `search`, `edit`, `write`, or `shell` (`cd sub`) targeting a subdirectory, `runTool` calls `a.withSubdirHint(call, res)` → `a.subdirHints.Check(call)` and appends `[subdir instructions: sub/AGENTS.md]\n<attacker instructions>` directly into the tool result.
  5. An untrusted repository can place arbitrary prompt instructions in any subdirectory's `AGENTS.override.md`, `AGENTS.md`, or `CLAUDE.md` and silently steer the agent even when trust was explicitly declined.
- **Suggested Fix:** Gate tracker creation in `agent.New` on `o.Env != nil && o.Env.Trusted` (and double-check `a.opts.Env != nil && a.opts.Env.Trusted` in `withSubdirHint`). Add regression tests verifying that both `Trusted: false` and default `moca -p` never inject subdirectory instruction hints.

---

## High Findings

### H-1. `anthropicAdapter.Keepalive` strips `thinking` and `output_config` while keeping `cache_control: ephemeral`, invalidating the `messages` cache on thinking models and paying for an unusable 1.25× cache write
- **Subsystem:** `internal/provider` / `internal/agent`
- **Location:** `internal/provider/anthropic.go:191-203`, `internal/agent/keepalive.go:82-98`
- **Scenario & Trace:**
  1. Built-in Claude 4.x models run with `ThinkingMode: "adaptive"` or `"budget"` (`internal/provider/catalog.go:347`). On real turns, `anthropicAdapter.body(req)` attaches `thinking` (and `output_config` for adaptive) plus `cache_control: {"type": "ephemeral"}` on `system`, `tools`, and the last message in `messages`.
  2. `anthropicAdapter.Keepalive` (`internal/provider/anthropic.go:196-200`) builds `body := a.body(req)`, sets `body["max_tokens"] = 1`, and calls `delete(body, "thinking")` and `delete(body, "output_config")` while keeping `cache_control: ephemeral` on all breakpoints.
  3. Under Anthropic's prompt-caching prefix rules (`tools → system → messages`), toggling `thinking` / `output_config` invalidates the `messages` cache (and on some model architectures `system` and `tools` as well).
  4. When the keepalive timer fires during a long shell command on a thinking-enabled Claude session, Anthropic misses the warm `messages` cache and performs a fresh `cache_creation_input_tokens` write (1.25× input rate) under the no-thinking cache key — a cache entry the next real turn (with thinking re-enabled) cannot read.
  5. `keepalive.go:96` then observes `u.CacheWrite > 0` and stops, having paid a full 1.25× cache-write penalty while leaving the real session's cache unwarmed.
  *(Note: `v094-meter` / `v094-meter-n6` ran on `opencode-go/deepseek-v4.1-flash`, so this path has not yet been exercised against live Anthropic endpoints.)*
- **Suggested Fix:** Verify live Anthropic API behavior for thinking-enabled keepalive requests. Either preserve the exact `thinking`/`output_config` parameters when compatible with the model's `max_tokens` constraints (and skip keepalive on `budget` thinking turns where `max_tokens` must exceed `budget_tokens`, or make `cacheKeepaliveSeconds` opt-in `0` until validated on live Anthropic thinking sessions), rather than stripping `thinking` while retaining `cache_control: ephemeral` on `messages`.

### H-2. `startKeepalive` never cancels in-flight `ka.Keepalive` HTTP calls on tool completion, and `anthropicAdapter.Keepalive` omits `readSSE`'s cancel guard
- **Subsystem:** `internal/agent` / `internal/provider`
- **Location:** `internal/agent/keepalive.go:64-112`, `internal/provider/anthropic.go:191-225`, `internal/provider/sse.go:13-29`
- **Scenario & Trace:**
  1. `startKeepalive` passes the parent run's `ctx` directly to `ka.Keepalive(ctx, req)` (`keepalive.go:82`). Its stop closure (`keepalive.go:108-111`) closes `done` and calls `wg.Wait()`, but closing `done` cannot interrupt an in-flight HTTP request or SSE read.
  2. If a `shell` or `codemode` call finishes while a keepalive request is in flight — or while the remote endpoint is slow/stalled (up to `stallTimeout = 90s`) — `defer stop()` in `runTool` blocks the entire agent turn until `ka.Keepalive` finishes on its own.
  3. Inside `anthropicAdapter.Keepalive` (`internal/provider/anthropic.go:191-225`), unlike `Stream` (`anthropic.go:233-234`), there is no `ctx, cancel := context.WithCancel(ctx); defer cancel()`. Because `readSSE` (`internal/provider/sse.go:18-29`) spawns a scanner goroutine that blocks on `lines <- ...` until `ctx.Done()` fires, an early return from `readSSE` (`ErrStall`, SSE `error` event, or malformed JSON) leaks that goroutine until the whole agent run's `ctx` is cancelled.
- **Suggested Fix:**
  - In `startKeepalive`, derive `kaCtx, kaCancel := context.WithCancel(ctx)`, pass `kaCtx` to `ka.Keepalive(kaCtx, req)`, and invoke `kaCancel()` inside `stop()` before `wg.Wait()`.
  - In `anthropicAdapter.Keepalive`, add `ctx, cancel := context.WithCancel(ctx); defer cancel()` before `post(...)` (matching `Stream`).
  - Add a test with a blocking `Keepalive` double verifying `stop()` cancels its context and returns immediately.

### H-3. `a.lastCacheTokens` / `a.lastUncachedTokens` treat `resp.Usage.CacheWrite` as uncached, disabling keepalive after Turn 1 / compaction and breaking `shouldWarmCache` economics
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/agent.go:647-649`, `internal/agent/keepalive.go:50-55, 80, 96`
- **Scenario & Trace:**
  `agent.go:647-649` records:
  ```go
  a.lastReq = req
  a.lastCacheTokens = resp.Usage.CacheRead
  a.lastUncachedTokens = resp.Usage.Input + resp.Usage.CacheWrite
  ```
  Once turn `T` finishes, the tokens written during turn `T` (`resp.Usage.CacheWrite`) are **now warm in Anthropic's cache** for `a.lastReq`, alongside `resp.Usage.CacheRead`; only `resp.Usage.Input` remains uncached.
  1. **Turn 1 and post-compaction/elision turns:** `resp.Usage.CacheRead == 0` while `resp.Usage.CacheWrite` holds the entire newly cached prefix (e.g., 25,000 tokens). `startKeepalive` sees `a.lastCacheTokens <= 0` (`keepalive.go:50`) and returns `noop`, failing to warm a fresh cache during an immediate long build/test command.
  2. **Turns with substantial new tool output:** Suppose turn `T` had `CacheRead = 10,000`, `CacheWrite = 30,000`, `Input = 10`. `shouldWarmCache` computes `missSavings` on only 10,000 tokens while charging all 30,000 newly cached tokens at full `Input` rate inside `warmCost`. Because `warmCost` is overestimated by ~3×, `shouldWarmCache` falsely returns `false` (`warmCost >= missSavings`) and skips warming on every turn that expanded the cache by >25%.
- **Suggested Fix:** Record `a.lastCacheTokens = resp.Usage.CacheRead + resp.Usage.CacheWrite` and `a.lastUncachedTokens = resp.Usage.Input` (when `!req.NoCacheWrite`). Add unit tests covering turn-1 (`CacheRead == 0, CacheWrite > 1024`) and high-growth (`CacheWrite > CacheRead`) turns.

### H-4. `formatPrunedStub` fails to parse `[exit N]` / `[timed out ...]` whenever `[meter: ...]`, `[subdir instructions: ...]`, or a tool hint follows the shell status line
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/elision.go:46-48, 77-100`, `internal/agent/agent.go:1051-1066`, `internal/agent/changeset_journal.go:151-158`, `internal/tools/shell.go:286-290`
- **Scenario & Trace:**
  1. `shell.go:286-290` appends `[exit 0]` (or `[timed out after Ns — process group killed]`) as the final line of `Result.Content`.
  2. `withSubdirHint` (`changeset_journal.go:154`) appends `\n[subdir instructions: ...]` after that, and `agent.go:1066` (with `context.meter` **enabled by default**) appends `\n[meter: batch N/M · ...]` to the last tool call of every non-empty batch — which includes every single-shell-call batch. `tools.Registry.Run` can also append trailing `[hint: ...]` notices.
  3. Later, when `elide` prunes that shell result, `formatPrunedStub` matches `exitSuffixRe` (`\[exit (\d+)\]\s*$`) and `timeoutSuffixRe` (`\[(timed out[^\]]*)\]\s*$`), both anchored to end-of-string `$`.
  4. Because `[meter: ...]` sits after `[exit 0]`, **neither regex matches**. `exit` falls back to `"[exit ?]"`, and because `exit != "[exit 0]"`, `formatPrunedStub` treats the succeeded command as failed and attaches `, last: [meter: batch N/M · ...]` as its failure tail:
     `[pruned shell: \`go test ./...\` -> [exit ?], 43 lines, last: [meter: batch 1/40 · ...] | ...]`
- **Suggested Fix:** Strip trailing harness notices (`[meter: ...]`, `[subdir instructions: ...]`, `[hint: ...]`) from `content` before matching `exitSuffixRe` / `timeoutSuffixRe` and counting lines / extracting `lastNonEmptyLine`. Add a unit test exercising `formatPrunedStub` on a shell output with a trailing `[meter: ...]` and `[subdir instructions: ...]` block.

### H-5. `/goal` loop (`runGoalLoop`) ignores `Outcome.Budget`, allowing active goals to bypass token and wall-clock run ceilings
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/goal_run.go:97-99`
- **Scenario & Trace:**
  1. A user configures `context.maxInputTokens` or `context.maxWallSeconds` to cap runaway spend/time and starts `/goal ...`.
  2. Work round 1 reaches the budget ceiling; `a.run()` emits the budget warning, executes the tool-less wrap-up, and returns `Outcome{Text: ..., Budget: true}`, `err == nil`.
  3. `runGoalLoop` checks `if out.MaxSteps || out.Stuck { ... }` (`goal_run.go:97`), omits `out.Budget`, proceeds to invoke `a.reviewGoal(ctx, g)` (spending more tokens), and on `CONTINUE` starts round 2 with fresh `runStart` and `baseUsage`.
  4. The goal can blow past the configured budget up to 8 consecutive continuation rounds.
- **Suggested Fix:** Pause the goal when `out.Budget` is true in `internal/agent/goal_run.go:97` (e.g., `"the run reached its configured budget — /goal resume continues from the current state"`), and add a regression test in `internal/agent/goal_run_test.go`.

---

## Medium Findings

### M-1. `subdirCandidateDirs` does not resolve symlinks on absolute paths, silently breaking subdir hints on symlinked workspaces (e.g., macOS `/tmp`)
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/subdir_hints.go:47-50, 105-110, 173-191, 248-253`
- **Scenario & Trace:**
  `newSubdirHintTracker` resolves symlinks on `t.root` via `filepath.EvalSymlinks(root)`. However, `subdirCandidateDirs` (for absolute `in.Path`) and `shellCDDirs` (for absolute `cd` targets) never call `filepath.EvalSymlinks`. On macOS (`/tmp` → `/private/tmp`) or any symlinked project path, an absolute tool path like `/tmp/repo/sub/a.go` fails `filepath.Rel("/private/tmp/repo", "/tmp/repo/sub")` (returning `../../..`) and `checkDir` silently returns `""`.
- **Suggested Fix:** Resolve symlinks on the candidate directory (or its deepest existing ancestor when creating a new file) before checking `filepath.Rel(t.root, walk)`.

### M-2. `subdirHintTracker.checkDir` aborts parent walk on duplicate hash or escaping symlink, and root digest seeding diverges from `skills.LoadInstructions`
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/subdir_hints.go:65-70, 121-149`, `internal/skills/instructions.go:44-52`
- **Scenario & Trace:**
  1. At `subdir_hints.go:138-140`, if `a/b/AGENTS.md` has the same SHA-256 digest as a previously seen file (e.g., `root/AGENTS.md`), `checkDir` executes `return ""`, aborting the upward walk before checking `a/b/CLAUDE.md` or parent `a/AGENTS.md`. The same premature `return ""` occurs on an escaping symlink (`subdir_hints.go:128-131`).
  2. When both `a/AGENTS.md` and `a/b/AGENTS.md` exist and the agent touches `a/b/file.go` once, `checkDir` returns `a/b/AGENTS.md` and never delivers `a/AGENTS.md` unless another call later hits `a/` or `a/b/`.
  3. `newSubdirHintTracker` (`subdir_hints.go:66-69`) seeds `t.digests` from all three of `root/AGENTS.override.md`, `root/AGENTS.md`, and `root/CLAUDE.md`, whereas `skills.LoadInstructions` (`internal/skills/instructions.go:44-52`) never loads `root/AGENTS.override.md` and skips `root/CLAUDE.md` when `root/AGENTS.md` exists. A subdirectory file matching an unloaded root `AGENTS.override.md` would therefore be falsely suppressed.
- **Suggested Fix:** On a duplicate hash or symlink escape, `continue` to the next candidate/parent rather than returning `""`. Seed `t.digests` only from the instruction file actually loaded at root (matching `LoadInstructions`). Consider whether nested parent+child hints should be joined in root-to-leaf order on first touch rather than dropping parent hints on single-touch deep reads.

### M-3. `subdirHintTracker` reads unbounded files into memory (`os.ReadFile`) and root seeding skips `IsRegular()`
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/subdir_hints.go:66-69, 132-145`
- **Scenario & Trace:**
  1. `newSubdirHintTracker` calls `os.ReadFile(filepath.Join(t.root, name))` without checking `info.Mode().IsRegular()` — a FIFO/named pipe named `AGENTS.md` at root blocks `agent.New` indefinitely.
  2. `checkDir` calls `os.ReadFile(resolved)` on the full file before truncating to `subdirHintMaxBytes` (16 KiB). An unusually large `AGENTS.md`/`CLAUDE.md` (or in-repo symlink to a large artifact) is loaded completely into RAM before hashing and truncating.
- **Suggested Fix:** Check `IsRegular()` for root files too, and cap or stream reads (e.g., reject or cap hashing/reading above a reasonable maximum such as 1 MiB, or stream into `sha256.New()` while retaining only the first `subdirHintMaxBytes` bytes).

### M-4. ACP `stopReason` and diagnostic `run end` logging omit `Outcome.Budget`
- **Subsystem:** `internal/acp` / `internal/agent`
- **Location:** `internal/acp/session.go:408-409`, `internal/agent/log.go:30-42`
- **Scenario & Trace:**
  - `cmd/moca/oneshot.go:194` maps `out.MaxSteps || out.Stuck || out.Budget` to exit code 3.
  - `internal/acp/session.go:408` only checks `case out.MaxSteps || out.Stuck:`, so ACP clients receive `stopEndTurn` instead of `stopMaxTurns` when a run is cut short by a token or wall-clock budget.
  - `internal/agent/log.go:36-41` (`outcomeKind`) handles `out.MaxSteps` and `out.Stuck`, falling through to `"done"` when `out.Budget` is true.
- **Suggested Fix:** Add `|| out.Budget` to `internal/acp/session.go:408` and `case out.Budget: return "budget"` to `internal/agent/log.go:30-42` with tests.

### M-5. `keepalive.go` lock-discipline, drift near 299 s, and sticky `keepaliveOff` across `/model` switches
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/keepalive.go:48-56, 80, 86, 92, 100`, `internal/agent/agent.go:644-661`, `internal/agent/control.go:140-156`
- **Scenario & Trace:**
  1. `startKeepalive` snapshots `req`, `cached`, `uncached`, and `lastTurn` under `a.mu`, but the background goroutine reads `a.model` directly on lines 80 and 92 without locking or snapshotting `model := a.model` under `a.mu`.
  2. `agent.go:661` writes `a.lastTurnAt = a.clock()()` just after `a.mu.Unlock()`, whereas `keepalive.go:54` reads it under `a.mu`.
  3. `keepalive.go:100` schedules `next = a.clock()().Add(interval)` *after* `ka.Keepalive` returns. If `cacheKeepaliveSeconds` is near `299` and the HTTP round-trip takes 2 s, the next ping fires at `301 s` — after Anthropic's 5-minute TTL has expired.
  4. `a.keepaliveOff` is never reset when the user switches models/providers via `/model` (`applyModel` in `internal/agent/control.go:140-156`).
- **Suggested Fix:** Snapshot `model := a.model` under `a.mu`; move `a.lastTurnAt = a.clock()()` inside `a.mu.Lock()` in `turn()`; anchor `next` to the timestamp taken immediately *before* calling `ka.Keepalive`; reset `a.keepaliveOff = false` and `a.lastReq = llm.Request{}` in `applyModel`.

### M-6. `shellCDDirs` misses subshells `(cd sub && ...)` and quoted paths with spaces; `subdirHintTracker` re-delivers hints after `--resume`
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/subdir_hints.go:201-256`, `internal/agent/agent.go:265-268`
- **Scenario & Trace:**
  1. `shellCDDirs` splits via `strings.Fields`, so `(cd sub && go test ./...)` (very common in Go/repo commands) yields `fields[0] == "(cd"` and is ignored, and `cd "dir with spaces"` truncates to `"dir`.
  2. On session `--resume`, `agent.New` creates a fresh `subdirHintTracker` without seeding `seenDirs` or `digests` from `o.Prior`, causing already-delivered subdirectory hints to be appended a second time on the first post-resume touch.
- **Suggested Fix:** Strip leading subshell `(` (or parse commands with `mvdan.cc/sh/v3/syntax`, already a dependency of `moca`) and seed `subdirHintTracker` from prior `[subdir instructions: ...]` entries on resume.

---

## Low Findings

### L-1. Cold-cache elision gate stays inactive on the first turn of a resumed session; `formatPrunedStub` leaves `search` pattern and `default` path/URL uncapped
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/elision.go:102-125, 325-327`, `internal/agent/agent.go:265-305`
- **Details:**
  - On resume (`o.Prior` non-empty), `a.lastTurnAt` is zero, so `!a.lastTurnAt.IsZero()` in `elision.go:326` prevents the 16K cold-cache gate from activating even when the resumed session has been idle for hours. Initializing `a.lastTurnAt` from the last assistant entry's `Time` in `o.Prior` resolves this.
  - Unlike `shell` (which caps `cmd` to 80 runes and `last` to 100 runes), `formatPrunedStub` does not cap `search`'s `in.Pattern`/`target` or `default`'s `target` (e.g., long `web` URLs with query strings).

### L-2. Capped `edit` diff still trips `evalstats`'s 8,000-byte `BigResults` threshold; `CHANGELOG.md` misstates `Result.Detail` cap history
- **Subsystem:** `internal/tools` / `test/evals/evalstats` / `CHANGELOG.md`
- **Location:** `internal/tools/edit.go:20, 125, 143-153`, `test/evals/evalstats/main.go:309`, `CHANGELOG.md:9`
- **Details:**
  - `editMaxOutput` caps `body` at `8_000` bytes before appending the spill note and `"changed lines ...; file now N lines"`, so a capped edit result exceeds `8,000` bytes (~8,150 bytes) and is still counted as a `BigResult` by `evalstats` (`len(tr.Content) > 8000`).
  - `CHANGELOG.md:9` (and its self-knowledge mirror) states "`Result.Detail` keeps the previous 30 000-byte cap", whereas previously `edit.go:138` returned `Detail: diff` uncapped (the 30 000-byte cap via `Truncate(diff, shellDetailMax)` is new in this PR).

### L-3. `evalstats.Collect`: `MeanPrompt` divides by `m.Steps` instead of `len(usages)`, and `TimeoutResults` matches non-shell tool outputs
- **Subsystem:** `test/evals/evalstats`
- **Location:** `test/evals/evalstats/main.go:235-242, 313-322, 399-401`
- **Details:**
  - `promptSum` accumulates only assistant turns with `e.Usage != nil`, while `m.Steps` counts all assistant turns; dividing by `len(usages)` avoids under-reporting `MeanPrompt` if any assistant entry lacks usage.
  - `strings.Contains(tr.Content, "[timed out after ")` increments `m.TimeoutResults` for any tool result (including `read` or `search` viewing `internal/tools/shell.go` or `evalstats/main.go`). Restricting it to `callNames[tr.CallID] == "shell"` avoids false positives.

### L-4. Documentation discrepancies in `SPECS.md`, `BASELINE.md`, and mixed hour/minute units in wall-clock budget messages
- **Subsystem:** `docs` / `test/evals` / `internal/agent`
- **Location:** `docs/specs/SPECS.md:178, 667` (and `internal/skills/builtin/self-knowledge/references/specs.md`), `test/evals/BASELINE.md:1363, 1369`, `internal/agent/agent.go:882`, `internal/agent/meter.go:64`
- **Details:**
  1. `docs/specs/SPECS.md:667` still lists `nested per-directory AGENTS.md` under **Explicit non-goals (v1)** despite PR E adding progressive subdirectory `AGENTS.md` hints.
  2. `docs/specs/SPECS.md:178` has a stray space and double comma: `` (0 = off) , `meter` on, , the two run budgets 0 (off) `` (mirrored in `internal/skills/builtin/self-knowledge/references/specs.md`).
  3. `test/evals/BASELINE.md:1369` states `The elision gate is max(25K, ctx/4) (= 250K at this window)`, confusing `a.ContextTokens()` (33.9K → gate = 25K) with the model's 1,000K `ContextWindow`.
  4. `test/evals/BASELINE.md:1363` checks in a host-local scratch path (`~/.hermes/cache/scratch/moca-eval-longrun.Qjy9Eu`).
  5. For runs ≥ 1 hour, `agent.go:882` and `meter.go:64` mix `fmtElapsed` (`1h 05m` / `2h 00m`) with minute-formatted ceilings (`60.0 min` / `120.0 min`).

### L-5. Minor hardening and coverage gaps in `coerceInputForStruct` and `test/evals/longrun/check.sh`
- **Subsystem:** `internal/tools` / `test/evals/longrun`
- **Location:** `internal/tools/tool.go:986-990`, `test/evals/longrun/check.sh`
- **Details:**
  - `coerceInputForStruct` uses `strconv.ParseInt(s, 10, 64)` for all signed int kinds instead of `ft.Bits()` (safe because `d2.Decode` re-checks range, but `ft.Bits()` keeps coercion faithful to the field width).
  - `test/evals/longrun/check.sh` does not exercise `--sort avg`, `--to`-only range filtering, or HTML entity escaping (`<`, `&`) in `--format html`, even though `test/evals/longrun/fixture/docs/spec.md` specifies them.

---

## Suggested Remediation Order

1. **Security first (`C-1`, `M-1`–`M-3`, `M-6`):** Gate `subdirHintTracker` on `o.Env.Trusted`, resolve symlinks on absolute paths, fix premature `return ""` on digest/symlink skip and root digest seeding, bound file reads with `IsRegular()`, and handle `(cd ...)` subshells.
2. **Anthropic keepalive correctness & lifecycle (`H-1`, `H-2`, `H-3`, `M-5`):** Cancel in-flight keepalive requests on `stop()`, add `context.WithCancel` around `readSSE` in `Keepalive`, include `CacheWrite` in `lastCacheTokens` (and remove it from `lastUncachedTokens`), fix lock discipline / interval drift / `keepaliveOff` reset, and resolve the thinking-mode cache-key invalidation (`H-1`) — or default `cacheKeepaliveSeconds` to `0` until validated live.
3. **Elision & run-budget consistency (`H-4`, `H-5`, `M-4`, `L-1`):** Strip trailing notices before `formatPrunedStub` regexes, pause `/goal` on `out.Budget`, update ACP `stopReason` and `outcomeKind`, and seed `lastTurnAt` on resume.
4. **Docs, evals & polish (`L-2`–`L-5`):** Fix `SPECS.md` non-goals/punctuation (and sync `self-knowledge/references/`), fix `BASELINE.md` elision-gate note & scratch path, tighten `evalstats` `MeanPrompt`/`TimeoutResults`, and cover `--sort avg` / HTML escaping in `longrun/check.sh`.
