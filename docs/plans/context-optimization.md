# Context Optimization Plan — Profiles, Turn Folding, Planned Sweeps & Capture Hygiene

> **Target implementer:** Autonomous coding agent (`deepseek-v4.1-flash`).
> Follow phases **in order**. Complete every checkbox and run the phase verification command before moving to the next phase. Do not commit without explicit user approval.

## 1. Objective

Improve `moca`’s token efficiency, latency, and focus across **all four** usage regimes while keeping the core philosophy: **works great out-of-the-box with zero config; config tweaks are optional.**

1. **Multi-turn TUI sessions:** Stop dragging dead intermediate tool outputs across unrelated prompts. Keep user prompts + final assistant answers verbatim; fold intermediate tool scaffolding deterministically (automatically at cold-cache boundaries and on demand via `/fold`), and add `/compact [focus]` / `/compact --all [focus]`.
2. **Long single-prompt runs (`longrun`, `/goal`):** Replace passive waiting-for-75%-of-1M with planned, high-payoff cache-reset sweeps (≥25% reclaimed, 5-batch cooldown), tool half-life tiers, a bounded `latest[path]` LRU, `/goal` round-boundary folding, and a configurable **120K soft target** (`context.targetTokens`, transparently displayed in the TUI status bar).
3. **Small-window / local models (Ollama, 16K–64K):** Fix hard-coded 20K/25K pruning floors that currently disable aged pruning on ≤64K windows, scale tool output caps (`read`, `shell`, `web`, `mcp`) to `b.Effective`, trim oversized `AGENTS.md`, and eagerly fold older turns (`N-2` and earlier) without thrashing Turn `N-1`.
4. **Medium-task API cost & latency:** Compress clean-pass noisy-runner `shell` output at capture time, bound/drop foreign `[prior reasoning]` text on `/model` and `/hard` switches, strip prior-turn `reasoning_content` on `ReplayReasoning` routes at clean boundaries, wire up `session.SummaryState` for lossless compaction memory, and tighten built-in skill descriptions.

---

## 2. Hard Invariants & Non-Goals (Read Before Touching Any File)

1. **Zero tool-schema changes.** Do NOT modify any JSON schema or description in `internal/tools/testdata/schemas.golden.json`. Window-scaled caps ride `tools.Env` at runtime, never tool schemas.
2. **Strict package import direction (SPECS §2):**
   - `llm` / `config` / `update` / `secret` import nothing internal.
   - `tools`, `permissions`, `session`, `skills`, `compact` **never import each other**.
   - `provider` imports `llm` + `config`; `mcp` imports `tools` + `config` + `llm`.
   - `agent` imports everything; `tui` and `acp` import `agent` + pure packages (never each other).
3. **Append-only transcript & byte-identical resume.** Never mutate past `session.Entry` records. Folded/pruned outputs must be persisted as `session.TypeElision` (`IDs` + `Stubs`) with verified `tools.Spill` pointers; trimmed prompts/instructions must use `session.TypeTrim`. The audit view (`session.Messages`) keeps full history; `session.MessagesRequest` renders the model-facing request.
4. **`Model.HistoryBound()` (Anthropic adaptive thinking) safety.** Never rewrite earlier messages in place behind bound thinking blocks on a `HistoryBound()` route (`m.ThinkingMode == "adaptive"`). On `HistoryBound()` routes:
   - Unforced in-place elision / warm sweeps / Turn Folding stay disabled (avoiding `prefix_binding_mismatch` / HTTP 400).
   - Crossing `targetTokens` escalates directly to a clean compaction boundary (which resets the prefix cleanly), and manual `/fold` returns a clear notice explaining that adaptive-thinking routes require `/compact`.
5. **`Model.ReplayReasoning` (DeepSeek) safety.** Never strip `reasoning_content` from assistant messages inside the **current** (uncompleted) user turn’s tool-call chain. Only completed turns *strictly before* the current user turn may have `reasoning_content` omitted, and only at a compaction or cold-cache boundary so warm caches are not broken mid-turn.
6. **Strict config decode & doc mirrors.** Config decode rejects unknown keys. Adding `context.profile` and `context.targetTokens` requires updating:
   - `internal/config/config.go` (struct, helpers, defaults, `Validate()`)
   - `internal/config/sample.jsonc` (`moca config sample`)
   - `internal/config/testdata/example.jsonc` (SPECS §4 fixture)
   - `docs/specs/SPECS.md` (§3.5, §4, §13, §14, §15) and `README.md` (if user-facing)
   - Byte-identical self-knowledge mirrors (`internal/skills/builtin/self-knowledge/references/specs.md`, `readme.md`, `changelog.md`) — verified by `TestSelfKnowledgeReferencesAreByteIdentical`.
7. **Doc-count pins.** Adding/removing Go files or tests requires keeping `AGENTS.md` (Go-file count) and `docs/specs/SPECS.md` §15 (package & test counts) passing `go test -tags counts ./cmd/moca`.
8. **Non-goals:**
   - Do NOT lower `readDefaultLines` (400) for `balanced` or `full` profiles (only lower it for `compact` windows).
   - Do NOT add extra numeric config knobs for LRU size, cooldown batches, noisy-runner lists, or turn-fold thresholds — keep the config surface strictly to `context.profile` and `context.targetTokens`.
   - Do NOT build per-tool output parsers inside `moca` (that is `rtk`’s job); noisy-runner compression uses head+tail + spill pointer only.

---

## 3. Detailed Technical Specification

### 3.1 Config Surface (`internal/config/config.go`)

Add exactly two fields to `ContextConfig`:

```go
// Profile selects the context-hygiene strategy: "auto" (default), "compact",
// "balanced", or "full". Empty resolves to "auto".
Profile string `json:"profile"`

// TargetTokens is the soft working-set ceiling for the "balanced" profile
// (nil = DefaultTargetTokens = 120000; 0 disables the soft target; nonzero
// values must be >= 16000). Ignored in "full" and when >= Trigger().
TargetTokens *int `json:"targetTokens"`
```

Constants & helpers on `ContextConfig`:
- `DefaultContextProfile = "auto"`
- `ContextProfiles = []string{"auto", "compact", "balanced", "full"}`
- `DefaultTargetTokens = 120_000`
- `func (c ContextConfig) EffectiveProfile() string` → returns `c.Profile` if non-empty, else `"auto"`.
- `func (c ContextConfig) Target() int` → returns `DefaultTargetTokens` if `c.TargetTokens == nil`, else `*c.TargetTokens`.

Validation in `Config.Validate()`:
- If `c.Context.Profile != ""` and `!slices.Contains(ContextProfiles, c.Context.Profile)` → return error listing valid values.
- If `p := c.Context.TargetTokens; p != nil && *p != 0 && *p < 16000` → return error `"context.targetTokens must be 0 (disabled) or at least 16000, got %d"`.

### 3.2 Profile Resolution & Policy Table (`internal/compact/policy.go`)

Create a pure, provider-free `compact.Policy` struct resolved from `(configuredProfile string, effectiveWindow int, cacheReadCost float64, keepRecent int, targetTokens int)`:

1. **Auto resolution (`configuredProfile == "" || configuredProfile == "auto"`):**
   - If `effectiveWindow <= 64_000` **or** (`cacheReadCost <= 0` && `effectiveWindow <= 128_000`) → `"compact"`.
   - Otherwise → `"balanced"`.
2. **Resolved policy values:**

| Field | `compact` | `balanced` | `full` |
|---|---|---|---|
| `Name` | `"compact"` | `"balanced"` | `"full"` |
| `ProtectTokens` | `min(keepRecent, effective/5)` (floor `1024`) | `min(keepRecent, 20_000)` | `max(20_000, min(keepRecent, 40_000))` |
| `ElideMinTokens` (warm) | `min(2_000, max(512, effective/16))` | `6_000` | `8_000` |
| `AgedGateWarm` | `min(6_000, max(1_024, effective/6))` | `max(16_000, ctx/4)` | `max(25_000, ctx/4)` |
| `AgedGateCold` | `1` (any eligible savings) | `6_000` | `16_000` |
| `WarmCooldownBatches` | `2` | `5` | `0` (no cooldown needed; high gate) |
| `LatestPathLRU` | `3` | `8` | `0` (unbounded, preserves legacy behavior) |
| `ShortHalfLifeBatches` (`ls`/`search`/clean `shell`) | `1` | `2` | `3` |
| `MedHalfLifeBatches` (`read`/`web`/`mcp`) | `2` | `3` | `3` |
| `FoldOldTurnsMode` | `"older-than-1"` (fold Turn `N-2` and older on every new prompt; fold Turn `N-1` on cold cache or >50% pressure) | `"cold-and-goal"` (fold completed turns on cold cache ≥5m, `--resume`, `/goal` round boundary, or when crossing `Target`) | `"manual"` (only via `/fold` or forced compaction) |
| `SoftTarget` | `0` (window trigger already small) | `targetTokens` if `targetTokens > 0 && targetTokens < trigger`, else `0` | `0` |
| `MaxToolResultBytes` | `min(toolCap, max(4_096, effective*4/8))` | `0` (use each tool's default cap) | `0` |
| `ReadDefaultLines` | `200` (if `effective <= 32_000` then `150`) | `0` (use tool default `400`) | `0` |

> **Sanity check on `compact` @ 32K:** `Effective = 32,000`, `Trigger = 24,000`, `ProtectTokens = 6,400`, `ElideMinTokens = 2,000`, `AgedGateWarm = 5,333`, `MaxToolResultBytes = 16,000` (~4K tokens max per tool result instead of 50 KB / 15K tokens), `ReadDefaultLines = 150`. Every threshold fits cleanly below the 24K compaction trigger.

### 3.3 TUI Status Bar Display of the Target (`internal/agent/control.go`, `internal/tui/status.go`, `internal/tui/app.go`)

For full transparency of the 120K soft target without breaking existing status bar contracts:

1. **Data plumbing:**
   - Add `Target int` to `agent.Status` ([internal/agent/control.go](file:///home/toor/projects/moca-dev/internal/agent/control.go#L28-L41)), populated from `a.Policy().SoftTarget` (which is `0` when inactive: `"full"`, `targetTokens == 0`, or `Trigger <= targetTokens`).
   - Add `Target int` to `tui.StatusInfo` ([internal/tui/status.go](file:///home/toor/projects/moca-dev/internal/tui/status.go#L21-L42)), populated in `model.refreshStatus()` ([internal/tui/app.go](file:///home/toor/projects/moca-dev/internal/tui/app.go#L388-L415)).
2. **Segment format & shrink priority:**
   - Line 2 becomes:
     `model · effort · ctx W [· cap C] [· tgt T] · P% [· /compact] · in/out · cost`
   - Add `targetSegment(s StatusInfo) string`: returns `"tgt " + FmtWindow(s.Target)` when `s.Target > 0 && s.Target < s.effectiveWindow()`, else `""`.
   - Give `targetSegment(s)` `role: roleMuted, drop: 3` (the exact same rank as `capSegment(s)`, outliving `in/out` and `/compact` so the percent never loses its divisor).
3. **Divisor & pressure semantics:**
   - Add `func (s StatusInfo) percentDivisor() int`: returns `s.Target` when `s.Target > 0 && s.Target < s.effectiveWindow()`, else `s.effectiveWindow()`.
   - `FmtPercent(s.Used, s.percentDivisor())` renders `%` against the active target when one is shown, so on a 1M model with 120K target:
     - At 30K used: `ctx 1M · tgt 120k · 25%` (normal)
     - At 90K used: `ctx 1M · tgt 120k · 75%` (amber — `pressureWarn` at ≥70% of divisor)
     - At 120K used: `ctx 1M · tgt 120k · 100% · /compact` (red — `pressureHot` at `Used >= min(Trigger, Target)` when `Target > 0`, else `Used >= Trigger`)
   - When `Target == 0` (in `"full"`, `targetTokens: 0`, or on a ≤128K window where `Trigger <= 120K`), `targetSegment` is `""` and every existing behavior/test stays 100% identical!
   - **Check existing test `TestStatusBarKeepsTheAdvertisedWindow`** in [internal/tui/status_test.go](file:///home/toor/projects/moca-dev/internal/tui/status_test.go#L49-L80): it passes `maxWindowTokens: 300000` on a `1000000` window with default config, so line 2 will now include `ctx 1M · cap 300k · tgt 120k` — its assertions check `strings.Contains(line, "ctx 1M") && strings.Contains(line, "cap 300k")`, which remain valid; add a dedicated test verifying `tgt 120k`, `percentDivisor`, narrow-width shrink priority (`tgt` outlives `in/out`), and `targetTokens: 0` hiding `tgt`.

### 3.4 Escalation Order at `SoftTarget` (`internal/agent/compaction.go`)

In `prepareRequest(ctx, allowCompact)`:
1. Run `trimOversizedPrompt(b)`.
2. Run `a.elide(false)` (which handles stale elision, cold-cache sweep/fold, `compact` old-turn folding, and planned warm sweeps with the 25% payoff + cooldown gate).
3. Measure `est := a.ContextTokens()`.
4. **If `pol.SoftTarget > 0 && est > pol.SoftTarget` (and `!b.Over(est)`):**
   - Step 4a (non-`HistoryBound()` only): run deterministic **forced prune + completed-turn fold** (`a.foldAndPruneToTarget()`). Re-measure `est`.
   - Step 4b: if `est > pol.SoftTarget` **still** holds (or on `HistoryBound()` where in-place fold/prune is skipped) and `allowCompact`: run `a.CompactWithOptions(ctx, CompactOpts{Reason: fmt.Sprintf("target %s", fmtTokensShort(pol.SoftTarget))})` (respecting `summaryCooldownUntil`).
   - Emit `Compacted` with the reason so the TUI prints e.g. `compacted: 124k → 18k tokens (120k target)` instead of an unexplained compaction at 12% of a 1M window.
5. Continue existing `b.Over(est)` (75% trigger) and `b.Ceiling()` (80% hard ceiling) logic unchanged.

### 3.5 Deterministic Turn Folding (`internal/agent/fold.go`, `internal/tui/commands.go`, `internal/tui/app.go`)

- **Definition of completed user turns:** Walk `live` entries from start to end. Each `KindUser` entry starts a user turn; a turn is **completed** once an assistant message (`KindAssistant`) with **no subsequent `KindToolUse` for that assistant turn** appears before the next `KindUser` (or before the end of `live` when called between runs via `/fold`). The active/in-progress turn (the last turn if it has open tool calls or is currently running) is **never** folded.
- **What gets folded inside a completed turn:**
  - Every non-elided, non-error `KindToolResult` inside that turn (keeping the user prompt, the assistant's final text reply, and any error tool result that ended the turn — or keeping the turn's last `edit` diff if it is the newest edit on a modified file and we are not in `manual /fold`).
  - Each folded result is spilled via `tools.Spill(a.opts.Env, "fold", content)` and replaced with `formatPrunedStub(name, input, content, note)`.
  - Persisted via a single `session.Entry{Type: session.TypeElision, Elision: &session.Elision{IDs: ids, Tokens: saved, Stubs: stubs}}`, invalidating `a.anchorValid`.
- **Automatic invocation points:**
  1. **Cold cache** (`!lastTurn.IsZero() && now.Sub(lastTurn) >= coldCacheTTL`): fold all completed prior turns if total foldable tokens ≥ `pol.AgedGateCold`.
  2. **`compact` profile (`FoldOldTurnsMode == "older-than-1"`):** at the start of a new prompt (`prepareRequest`), fold completed turns **older than the most recent completed turn** (`Turn N-2` and earlier) whenever savings > 0. Keep `Turn N-1` intact (protected by the 3-path LRU) unless cache is cold or `est > b.Effective/2`.
  3. **`/goal` round boundary** in [internal/agent/goal_run.go](file:///home/toor/projects/moca-dev/internal/agent/goal_run.go): right after `reviewGoal` returns `CONTINUE` (before launching the next round), call `a.FoldCompletedTurns(12_000)` (no-op on `HistoryBound()` or `"full"`).
- **Explicit TUI commands:**
  - Add `"fold"` to `BuiltinCommands` and `builtinHelp` in [internal/tui/commands.go](file:///home/toor/projects/moca-dev/internal/tui/commands.go#L36-L78):
    `"fold": "collapse tool outputs from completed earlier turns (keeps prompts & replies, $0)"`
  - Handle `case "fold":` in [internal/tui/app.go](file:///home/toor/projects/moca-dev/internal/tui/app.go#L1348): refuse while running (`m.refuseRunning()`), call `a.FoldCompletedTurns(1)`, print `"folded N tool results (~Xk tokens saved)"` or `"nothing to fold"` (or the `HistoryBound()` hint).
  - Extend `/compact` in [internal/tui/commands.go](file:///home/toor/projects/moca-dev/internal/tui/commands.go#L66) and [internal/tui/app.go](file:///home/toor/projects/moca-dev/internal/tui/app.go#L1348-L1356):
    - Help: `"compact": "[--all] [focus]  summarize older context now (--all summarizes everything)"`
    - Parse optional leading `--all` flag and optional trailing `focus` string from `c.Args`.
    - Add `Agent.CompactWithOptions(ctx, CompactOpts{All bool, Focus string, Reason string})`:
      - When `All == true`: `compact.Compact` summarizes the **entire** live window (`keepRecent = 0`, `cut = len(live)` — sets `FirstKeptEntryID` to the compaction entry's own ID, or empty sentinel handled cleanly by `session.Messages` starting after the compaction entry! **Verify `session.Messages` and `liveEntries` handle `FirstKeptEntryID == ""` / `start = idx + 1` cleanly**).
      - When `Focus != ""`: append `"Focus instructions from the user: " + focus + "\n\n"` to the summarizer user payload.

### 3.6 Bounded `latest[path]` LRU, Tool Half-Life & Warm Sweep Cooldown (`internal/agent/elision.go`)

1. **Bounded `latest[path]` LRU in `agedResults`:**
   - Track two sets while scanning backwards from the end of `live`: `modifiedPaths` (paths touched by `write`/`edit`) and `pinnedPaths` (ordered by recency).
   - If `pol.LatestPathLRU > 0`: allow at most `pol.LatestPathLRU` paths to be pinned as `isLatest`. Prioritize paths in `modifiedPaths` first (up to the cap), then most recently read paths up to remaining cap slots. Older read-only paths beyond the cap become eligible for pruning.
2. **Tool half-life:**
   - Classify each tool result:
     - Short-lived (`ls`, `search`, or non-error `shell` with `[exit 0]`): protected for `pol.ShortHalfLifeBatches` batches (default `2` in `balanced`, `1` in `compact`).
     - Medium-lived (`read`, `web`, `mcp`, `edit`): protected for `pol.MedHalfLifeBatches` batches (default `3` in `balanced`, `2` in `compact`).
     - Errors (`IsError == true`): always protected (same as today).
3. **Planned warm-sweep cooldown:**
   - Add `batchesSinceWarmElide int` (or `warmElideAtBatch int`) on `Agent` (reset on compaction / session start, incremented per completed tool batch).
   - When `!force` and cache is warm (`now.Sub(lastTurn) < coldCacheTTL`): skip unforced elision if `batchesSinceWarmElide < pol.WarmCooldownBatches` (default `5` in `balanced`, `2` in `compact`). Once cooldown passes, fire when `saved + agedSaved >= max(pol.AgedGateWarm, ctx/4)` (or stale alone ≥ `pol.ElideMinTokens`).

### 3.7 Capture-Time Hygiene (`internal/tools/`, `internal/agent/transform.go`, `internal/provider/`, `internal/skills/`)

1. **Window-scaled tool caps (`internal/tools/tool.go`, `read.go`, `shell.go`, `web.go`, `internal/mcp/tool.go`):**
   - Add two optional zero-default fields on `tools.Env`:
     ```go
     MaxResultBytes   int // 0 = tool's built-in default cap
     ReadDefaultLines int // 0 = readDefaultLines (400)
     ```
   - `Agent` updates `a.opts.Env.MaxResultBytes` and `a.opts.Env.ReadDefaultLines` from `a.Policy()` at startup and inside `applyModel()` (whenever `/model` or `/hard` switches models!).
   - In `read.go`: use `limit = env.ReadDefaultLines` when `*a.Limit` is omitted and `env.ReadDefaultLines > 0`; cap byte budget at `min(readMaxBytes, env.MaxResultBytes)` when `env.MaxResultBytes > 0`.
   - In `shell.go`, `web.go`, `internal/mcp/tool.go`: cap output at `min(defaultCap, env.MaxResultBytes)` when `env.MaxResultBytes > 0` (always spilling full output when over cap).
2. **Oversized `AGENTS.md` trimming in `compact` (`internal/agent/start.go` / `prompt.go`):**
   - When `pol.Name == "compact"` and `b.Effective <= 32_000`, if any loaded project instruction (`skills.Instruction.Content`) exceeds `4_000` bytes, spill it to the session spill dir (if available) and replace with a 2,500 B head + 1,000 B tail + spill notice before `BuildSystemPrompt`. (Does not touch `balanced` or `full`, leaving `TestSystemPromptIsByteIdentical` untouched.)
3. **Clean-pass noisy-runner `shell` capture compression (`internal/tools/shell.go`):**
   - Add `isNoisyRunnerFinalCmd(command string) bool` using `mvdan.cc/sh/v3/syntax` (already imported in `internal/tools/stateful.go`!):
     - Parse `command` with `syntax.NewParser().Parse(...)`. On parse error → return `false` (fail safe, never compress).
     - Inspect the **last** top-level statement / pipeline / `&&` / `||` right-hand command (unwrap `env`/`time`/`nice`/`timeout`/`command` if simple).
     - If the command starts with `rtk` → return `false` (already compressed by `rtk`).
     - Match against `testRunners` (without `"rtk test"`) plus a small fixed build/install set: `go build`, `go vet`, `cargo build`, `cargo check`, `npm install`, `npm ci`, `pnpm install`, `yarn install`, `pip install`, `uv sync`, `make`, `docker build`, `mvn`, `gradle`.
   - Compression guard: ONLY compress when:
     - `res.Exit == 0 && !res.TimedOut`
     - `!testRunFailed(command, res.Output, res.Exit, res.TimedOut)`
     - Full pre-truncation output does NOT contain error markers (`\nFAIL`, `panic:`, `ERROR:`, `error[E` — case-sensitive/bounded check)
     - `len(res.Output) > noisyRunnerCap` (`4_000` bytes)
   - Compression format: keep `500` B head + `\n[… N bytes of passing command output omitted; full output saved to <spill> …]\n` + `3_500` B tail (snapped to UTF-8 rune boundaries). Spill full output via `Spill(env, "shell", res.Output)`.
   - Keep `res.Output` unmodified for the TUI pager (`shellDetailMax`), just like existing `ShellMaxOutput` truncation.
4. **Bound foreign `[prior reasoning]` (`internal/agent/transform.go`):**
   - Change `TransformHistory(msgs []llm.Message, target string)` so foreign `BlockThinking` (`c.Model != target`):
     - Is **dropped** on all assistant messages strictly before the last assistant message (or before the last user turn).
     - On the latest assistant message (if foreign, non-redacted, non-empty): capped to `1_500` bytes tail (rune-safe) as `[prior reasoning (truncated)]\n…`.
   - Check existing `internal/agent/transform_test.go` and update/add tests covering multi-turn foreign thinking drop + latest-turn cap.
5. **Strip prior-turn `reasoning_content` on `ReplayReasoning` routes (`internal/provider/openai_completions.go`, `internal/session/rebuild.go`):**
   - Add an optional `StripPriorTurnReasoning` flag or handle it cleanly in `session.MessagesRequest`:
     - Only strip `BlockThinking` on assistant messages belonging to **completed user turns before a compaction boundary** (already done for non-`KeepsTailThinking()`), AND for `ReplayReasoning` routes (`!HistoryBound()`), when a **cold-cache fold or compaction** occurs, mark prior completed turns' thinking as eligible to drop by scoping `openai_completions.go` or `session.MessagesRequest` so **only** turns after the latest completed-turn boundary (i.e., the active user turn) replay `reasoning_content` once a compaction/cold-cache reset happens.
     - **Important cache rule:** Do NOT strip `reasoning_content` on every new user prompt while the cache is warm! Only persist a lightweight marker or tie it to compaction / cold-cache fold (e.g., `Elision.StripThinkingBeforeID string` on `session.Elision` — persisted once on cold cache or fold, so subsequent warm requests stay 100% append-only and byte-identical on resume!).
     - Verify with a regression test that an active tool-call chain on a `ReplayReasoning` model **always** retains `reasoning_content` (zero 400 risk).
6. **Tighter built-in skill descriptions (`internal/skills/builtin/*/SKILL.md`):**
   - Shorten the one-line `description:` frontmatter in the 6 built-in `SKILL.md` files (keeping every trigger keyword and meaning intact, aiming to shave ~150–250 bytes off the runtime skill index paid on every request).
   - Verify `TestTheSkillIndexFitsItsBudget` and `TestExtractBuiltins` stay green; verify `review` and `debt` eval scenarios still pass.

### 3.8 Wire Up `session.SummaryState` (`internal/compact/state.go`, `internal/compact/summary.go`, `internal/agent/compaction.go`)

`session.SummaryState` is already defined in [internal/session/entry.go:121-135](file:///home/toor/projects/moca-dev/internal/session/entry.go#L121-L135).

- Add `internal/compact/state.go` (pure Go, no `session` import — define `compact.State` mirroring `session.SummaryState` fields and convert in `internal/agent/compaction.go`, respecting package independence!).
- `BuildState(es []Entry, prev State) State`: deterministically extracts and merges:
  - `ReadFiles`, `ModifiedFiles` (same normalized rules as `TrackFiles`)
  - `Reads` (latest `ReadWindow{Path, Offset, Limit}` per read path, capped at 20)
  - `Commands` (latest `CommandState{Command, Exit, Verified}` per distinct command, capped at 10)
  - `Errors` (up to 5 newest unresolved `ErrorState{Tool, Text (≤300 chars), Artifact (spill path)}`, cleared if the same command later succeeded)
  - `Artifacts` (spill paths referenced in pruned/trimmed entries, capped at 10)
- `FormatState(st State) string`: renders a concise `<session-state>` block (~200–400 tokens max) appended to the compaction summary (replacing the bare `<read-files>` / `<modified-files>` tags or extending them compatibly — **check all tests grepping `<read-files>` / `<modified-files>` first so we preserve those tags inside or beside `<session-state>`!**).
- Persist `SummaryState` on `session.Compaction` (both LLM compaction and `compactDeterministic()`), and carry `prev.State` into the next compaction so facts never decay across chained compactions.
- Also populate `Compaction.TokensAfter`, `Compaction.PrunedTokens`, and `Compaction.SummaryTokens` telemetry fields already declared on `session.Compaction` ([entry.go:81-86](file:///home/toor/projects/moca-dev/internal/session/entry.go#L81-L86)).

---

## 4. Phased Implementation Checklist

### Phase 1 — Config, Policy Engine, Status Bar & Local-Model Rescue

- [ ] **1.1 Config keys & validation** (`internal/config/config.go`, `internal/config/config_test.go`, `internal/config/sample.jsonc`, `internal/config/testdata/example.jsonc`):
  - Add `Profile string` and `TargetTokens *int` to `ContextConfig` with `DefaultContextProfile`, `ContextProfiles`, `DefaultTargetTokens = 120_000`, `EffectiveProfile()`, and `Target()`.
  - Validate both keys in `Config.Validate()`.
  - Update `sample.jsonc` and `testdata/example.jsonc` with comments explaining `profile` and `targetTokens`.
  - Add unit tests for defaults, valid values (`auto`/`compact`/`balanced`/`full`, `0`, `16000`, `120000`), and invalid rejections (`"invalid"`, `-1`, `8000`).

- [ ] **1.2 Pure policy resolver** (`internal/compact/policy.go`, `internal/compact/policy_test.go`):
  - Implement `compact.Policy` and `compact.ResolvePolicy(...)` matching the §3.2 table.
  - Add table-driven tests covering: 16K/32K/64K local Ollama (`auto` → `compact`), 128K uncached local (`auto` → `compact`), 200K/1M cloud (`auto` → `balanced` with `SoftTarget = 120_000`), 128K cloud where `Trigger = 96K < 120K` (`SoftTarget = 0`), explicit `full` (`SoftTarget = 0`), and explicit `targetTokens = 0`.

- [ ] **1.3 Status bar `tgt` segment & pressure** (`internal/agent/control.go`, `internal/tui/status.go`, `internal/tui/app.go`, `internal/tui/status_test.go`):
  - Expose `Agent.Policy() compact.Policy` and add `Target int` to `agent.Status` and `tui.StatusInfo`.
  - Wire `m.status.Target = st.Target` in `model.refreshStatus()`.
  - Implement `targetSegment(s)`, `percentDivisor()`, and target-aware `pressure()` in `internal/tui/status.go` per §3.3.
  - Add tests: `TestRenderStatusTarget`, `TestRenderStatusTargetOutlivesInOut`, `TestRenderStatusCapAndTarget`, `TestRenderStatusTargetDisabled`, and verify `TestStatusBarKeepsTheAdvertisedWindow` passes.

- [ ] **1.4 Window-scaled pruning floors, bounded `latest[path]` LRU & tool caps** (`internal/agent/elision.go`, `internal/agent/elision_test.go`, `internal/tools/tool.go`, `internal/tools/read.go`, `internal/tools/shell.go`, `internal/tools/web.go`, `internal/mcp/tool.go`, `internal/agent/agent.go`, `internal/agent/control.go`, `internal/agent/start.go`):
  - Update `agedResults` and `elide` to read `ProtectTokens`, `ElideMinTokens`, `AgedGateWarm`, `AgedGateCold`, `LatestPathLRU`, and tool half-life from `a.Policy()`.
  - Add `MaxResultBytes` and `ReadDefaultLines` to `tools.Env`; sync them from `a.Policy()` in `agent.New` and `applyModel`.
  - Apply `MaxResultBytes` / `ReadDefaultLines` in `read.go`, `shell.go`, `web.go`, and `mcp/tool.go` (preserving overflow spilling).
  - Add small-window (`compact` + `Effective <= 32K`) oversized `AGENTS.md` spill/trim in `start.go` / `prompt.go`.
  - Add tests proving a 32K model triggers aged pruning well before 24K compaction, caps single `read` output to ~16 KB / 150 lines, and evicts read-only paths past the LRU while keeping modified paths pinned.

- [ ] **1.5 Bound foreign `[prior reasoning]`** (`internal/agent/transform.go`, `internal/agent/transform_test.go`):
  - Drop foreign `BlockThinking` on older turns; cap the latest foreign thinking block to 1,500 bytes (rune-safe).
  - Update/add unit tests in `internal/agent/transform_test.go`.

- [ ] **1.6 Phase 1 verification:**
  ```bash
  make vet && make test
  ```

---

### Phase 2 — Deterministic Turn Folding, `/fold`, `/compact [--all] [focus]` & Planned Warm Sweeps

- [ ] **2.1 Deterministic Turn Folding engine** (`internal/agent/fold.go`, `internal/agent/fold_test.go`, `internal/session/entry.go`, `internal/session/rebuild.go`):
  - Implement completed-turn detection and `Agent.FoldCompletedTurns(minSavings int, keepLastN int) (foldedCount, savedTokens int, err error)` using `session.TypeElision` + `tools.Spill` + `formatPrunedStub`.
  - Guard `HistoryBound()` routes cleanly (no in-place rewrite; return typed sentinel `ErrFoldHistoryBound` so `/fold` can show a helpful message).
  - Add optional `StripThinkingBeforeID string` on `session.Elision` (`omitempty`) and honor it in `session.MessagesRequest` for non-`HistoryBound()` routes (including `ReplayReasoning` routes, stripping `BlockThinking` strictly before that ID so active tool-call chains are untouched and warm caches stay append-only).
  - Add unit tests: completed vs active turn detection, `compact` Turn `N-2` rule (Turn `N-1` preserved on warm follow-up), cold-cache fold, `HistoryBound()` refusal, `ReplayReasoning` active-turn preservation, and resume byte-identity.

- [ ] **2.2 Planned warm sweeps, cooldown & `SoftTarget` escalation** (`internal/agent/elision.go`, `internal/agent/compaction.go`, `internal/agent/agent.go`, `internal/agent/goal_run.go`):
  - Track `batchesSinceWarmElide` on `Agent` and enforce `pol.WarmCooldownBatches` + 25% payoff gate on warm sweeps.
  - Wire `SoftTarget` escalation (Sweep → Fold → Compact with reason) in `prepareRequest`, and surface `Compacted.Reason` in `internal/tui/app.go` scrollback print.
  - Wire automatic cold-cache folding and `compact` Turn `N-2` folding in `prepareRequest` / `elide`.
  - Wire `/goal` round-boundary folding after `CONTINUE` in `internal/agent/goal_run.go`.
  - Add unit tests for cooldown suppression, 25% warm sweep firing, `SoftTarget` sweep-avoids-compaction path, `SoftTarget` sweep-then-compact path (with reason), `HistoryBound()` direct-to-compact at `SoftTarget`, and `/goal` round folding.

- [ ] **2.3 `/fold` and `/compact [--all] [focus]` TUI commands** (`internal/agent/compaction.go`, `internal/compact/cut.go`, `internal/compact/summary.go`, `internal/session/rebuild.go`, `internal/tui/commands.go`, `internal/tui/app.go`, `internal/tui/compact_test.go`):
  - Add `CompactOpts{All bool, Focus string, Reason string}` and `Agent.CompactWithOptions(ctx, opts)` (keep `Agent.Compact(ctx)` calling it with zero opts).
  - Ensure `All == true` handles `FirstKeptEntryID` cleanly in both `session.Messages` and `liveEntries()` (starts *after* the compaction entry so zero old messages leak back).
  - Add `/fold` to `BuiltinCommands`, `builtinHelp`, and `app.go` dispatch.
  - Update `/compact` parsing in `app.go` to accept `--all` and optional `focus` text.
  - Add TUI tests in `internal/tui/compact_test.go` and `internal/tui/commands_test.go` (help alignment, picker discovery, `/fold` output, `/compact --all focus ...` mid-run refusal & success).

- [ ] **2.4 Phase 2 verification:**
  ```bash
  make vet && make test && make build && bash test/contextgate/run.sh && bash test/goalgate/run.sh && bash test/tuigate/run.sh
  ```
  *(Note: expand `test/contextgate/` with a 32K small-window leg and a 120K soft-target leg.)*

---

### Phase 3 — Capture-Time Hygiene & `SummaryState`

- [ ] **3.1 Clean-pass noisy-runner `shell` compression** (`internal/tools/shell.go`, `internal/tools/shell_test.go`):
  - Implement `isNoisyRunnerFinalCmd(command string) bool` using `mvdan.cc/sh/v3/syntax` (final simple command, skips `rtk` prefix, matches `testRunners` + build/install list, fails closed to `false` on parse error).
  - Apply `noisyRunnerCap = 4_000` (500 B head + 3,500 B tail + spill pointer) ONLY when `exit == 0 && !timedOut && !testRunFailed(...)` and no failure/panic marker in full output.
  - Add comprehensive unit tests: passing `go test -v` (>4 KB) compressed + spilled, failing `go test` kept full 12 KB, piped `go test | tee` with `FAIL` and exit 0 kept full 12 KB, `go test && git diff` NOT compressed, `rtk test ...` NOT double-compressed, `git diff` (>4 KB) NOT compressed, TUI `res.Output` detail preserved intact.

- [ ] **3.2 Wire up `session.SummaryState` & compaction telemetry** (`internal/compact/state.go`, `internal/compact/state_test.go`, `internal/compact/summary.go`, `internal/agent/compaction.go`, `internal/agent/compaction_test.go`):
  - Implement `compact.State`, `BuildState`, and `FormatState` per §3.8 (preserving `<read-files>` and `<modified-files>` compatibility).
  - Persist `SummaryState`, `TokensAfter`, `PrunedTokens`, and `SummaryTokens` on `session.Compaction` (both LLM and deterministic fallback paths).
  - Carry prior `SummaryState` across chained compactions; test that modified files, verified commands, and unresolved errors survive 2+ consecutive compactions without decay.

- [ ] **3.3 Tighten built-in skill descriptions** (`internal/skills/builtin/*/SKILL.md`):
  - Trim verbose phrasing in the 6 built-in `SKILL.md` `description:` lines while preserving every trigger keyword.
  - Verify `go test ./internal/agent -run TestTheSkillIndexFitsItsBudget -v` and `go test ./internal/skills -race -count=1`.

- [ ] **3.4 Phase 3 verification:**
  ```bash
  make vet && make test && make build && bash test/skillgate/run.sh && bash test/acpgate/run.sh && bash test/evals/replay/run.sh
  ```

---

### Phase 4 — Docs, Mirrors, Counts & Full Gate Verification

- [ ] **4.1 Update normative docs & mirrors:**
  - Update `docs/specs/SPECS.md`:
    - §3.5: document `/fold`, `/compact [--all] [focus]`, and the `tgt` status-bar segment.
    - §4: document `context.profile` and `context.targetTokens` (defaults, validation, interaction with `maxWindowTokens`).
    - §10: document clean-pass noisy-runner `shell` capture compression and window-scaled caps in `compact`.
    - §13: document `Elision.StripThinkingBeforeID`, `Compaction.SummaryState` population, and `/compact --all` empty-kept-tail rebuild rule.
    - §14: document `compact.Policy`, Turn Folding, planned warm sweeps (25% / cooldown), `SoftTarget` escalation, and bounded foreign `[prior reasoning]`.
    - §15: update verification status and re-measured test/package counts.
  - Update `README.md` (briefly note automatic context optimization, `context.profile`, `/fold`).
  - Update `AGENTS.md` Go-file count if new `.go` files were added (`git ls-files '*.go' | wc -l`).
  - Re-copy byte-identical self-knowledge mirrors:
    ```bash
    cp docs/specs/SPECS.md internal/skills/builtin/self-knowledge/references/specs.md
    cp README.md internal/skills/builtin/self-knowledge/references/readme.md
    cp CHANGELOG.md internal/skills/builtin/self-knowledge/references/changelog.md
    ```

- [ ] **4.2 Run complete verification suite:**
  ```bash
  make vet
  make test
  go test -tags counts ./cmd/moca -v
  make build
  bash test/contextgate/run.sh
  bash test/tuigate/run.sh
  bash test/goalgate/run.sh
  bash test/acpgate/run.sh
  bash test/skillgate/run.sh
  bash test/evals/replay/run.sh
  bash test/evals/run.sh --selftest
  ```
- [ ] **4.3 (Optional, if API key available) Live A/B eval check:**
  - Run `bash test/evals/run.sh -n 6 -j 4 -l ctx-opt-cand` and compare against the standing baseline with `go run ./test/evals/evalstats -compare <base>.jsonl,test/evals/results/ctx-opt-cand.jsonl`, checking that `review` and `debt` pass rates hold after the skill-description trim and `longrun` / overall tokens/solved improve or hold with zero lost passes.

---

## 5. Key Files Quick Reference

| Area | Files |
|---|---|
| Config & samples | `internal/config/config.go`, `internal/config/sample.jsonc`, `internal/config/testdata/example.jsonc` |
| Pure budget/policy/state | `internal/compact/budget.go`, `internal/compact/policy.go` *(new)*, `internal/compact/state.go` *(new)*, `internal/compact/cut.go`, `internal/compact/summary.go` |
| Session transcript & rebuild | `internal/session/entry.go`, `internal/session/rebuild.go` |
| Agent loop, elision, folding, compaction | `internal/agent/agent.go`, `internal/agent/compaction.go`, `internal/agent/elision.go`, `internal/agent/fold.go` *(new)*, `internal/agent/transform.go`, `internal/agent/control.go`, `internal/agent/goal_run.go`, `internal/agent/start.go` |
| Tool caps & noisy runners | `internal/tools/tool.go`, `internal/tools/read.go`, `internal/tools/shell.go`, `internal/tools/web.go`, `internal/mcp/tool.go` |
| TUI status bar & commands | `internal/tui/status.go`, `internal/tui/commands.go`, `internal/tui/app.go` |
| Built-in skills & mirrors | `internal/skills/builtin/*/SKILL.md`, `internal/skills/builtin/self-knowledge/references/*.md` |
| Docs & gates | `docs/specs/SPECS.md`, `README.md`, `AGENTS.md`, `test/contextgate/` |
