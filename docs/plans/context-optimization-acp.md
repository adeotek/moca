# Context Optimization — ACP Parity Plan

> **Prerequisite:** Wait for (or base on) the completed implementation of `docs/plans/context-optimization.md` (`context.profile`, `context.targetTokens`, `Agent.Policy()`, `Agent.FoldCompletedTurns(...)`, `Agent.CompactWithOptions(...)`, `Compacted.Reason`, `SummaryState`). Before writing code, inspect the exact landed signatures in `internal/agent/fold.go`, `internal/agent/compaction.go`, `internal/agent/control.go`, and `internal/compact/policy.go`.
>
> **Target implementer:** Autonomous coding agent (`deepseek-v4.1-flash`).
> Follow phases **in order**. Complete every checkbox and run the phase verification command before moving to the next phase. Do not commit without explicit user approval.

## 1. Objective

Bring full ACP parity for the context-optimization features that were scoped to the TUI in `docs/plans/context-optimization.md`, while preserving ACP schema conformance (`internal/acp/testdata/schema.json`) and `SPECS.md` §9.5 / §14 contracts:

1. **Manual `/fold` and `/compact [--all] [focus]` commands in ACP:** Reserve and advertise both in `available_commands_update` (just like `/remember`) and dispatch them in `Server.prompt`, refreshing `UsageUpdate` immediately after either succeeds.
2. **Transparent `targetTokens` (120K target) & profile visibility in ACP:**
   - Expose `context_profile` (`auto` | `compact` | `balanced` | `full`) as an ACP `ConfigOption` (`select`, category `model_config`) whose description clearly reports the resolved profile and active soft target (e.g., `Balanced · 120k soft target`), updating live on model or profile switches.
   - Surface `Compacted.Reason` (e.g., `120k target`) in ACP’s compaction output (`Notice` when the client supports `notices` and `Reason != ""`, and in the fallback thought line when the client lacks the `compaction` capability).
   - Send an updated `UsageUpdate` after `/fold` and `/compact` so the editor’s context meter drops immediately instead of waiting for the next LLM turn.
3. **Long multi-prompt ACP sessions & `/goal` boundary clarity:**
   - **Explicit invariant (SPECS §14):** Keep `/goal` **TUI-only** — do **not** add `/goal` commands, RPCs, or `StartGoal` wiring to `internal/acp/`. (In ACP, the editor/orchestrator owns multi-round prompt loops.)
   - Ensure multi-prompt ACP sessions and `session/load` replay (`internal/acp/history.go`) work seamlessly with folded turns (`TypeElision`), `/compact --all` (empty kept tail), `SummaryState`, and `120K` target escalation, and pin them in `internal/acp/` tests and `test/acpgate/`.

---

## 2. Hard Invariants & Non-Goals (Read Before Touching Any File)

1. **ACP schema conformance is mandatory.** Every notification and response struct emitted by `internal/acp/` MUST pass `internal/acp/schema_test.go` against `internal/acp/testdata/schema.json`.
   - Do **not** add non-schema fields to `UsageUpdate` (its schema allows only `used`, `size`, `cost`). Keep `UsageUpdate.Size = st.Window` (the advertised window, matching existing tests and schema semantics: *"Total context window size in tokens."*).
   - `ConfigOption.Category` must be a valid `SessionConfigOptionCategory` (use `"model_config"`).
   - Only emit `Notice` when `s.srv.clientSupports()` reports `notices == true`; only emit `CompactionSummaryChunk` / `CompactionUpdate` when `compaction == true`.
2. **Strict package import direction (SPECS §2):** `internal/acp` may import `agent` and pure packages (`config`, `llm`, `provider`, `session`, `skills`, `tools`), **never** `internal/tui`! Share argument parsing (e.g. `ParseCompactArgs`) via `internal/agent`, not `internal/tui`.
3. **Do NOT pollute `moca -p` (`skills.ExpandCommand`).** `/fold` and `/compact` are interactive session-maintenance commands, not one-shot `-p` prompts. Intercept them in `internal/acp/commands.go` **before** calling `skills.ExpandCommand`, rather than adding them to `skills.ExpandCommand`.
4. **Never return RPC `-32603` internal error for expected user-facing refusals/no-ops.**
   - `"nothing to fold"`, `"nothing to compact"`, and `ErrFoldHistoryBound` (adaptive-thinking route) MUST return a normal `agent_message_chunk` + `PromptResponse{StopReason: stopEndTurn}` (same pattern as `agent.UserRefusal` in [internal/acp/session.go:399-406](file:///home/toor/projects/moca-dev/internal/acp/session.go#L399-L406)).
   - Do **not** call `s.sendInfo(...)` on `/fold` or `/compact` so an untitled session never takes `"/compact"` as its session title.
5. **Keep `/goal` TUI-only (SPECS §14).** Do NOT add `/goal` to `buildCommands`, `Server.prompt`, or ACP RPCs.
6. **Docs, mirrors & counts:** Update `docs/specs/SPECS.md` (§9.5, §15), `AGENTS.md` (if Go file count changes), re-copy self-knowledge mirrors (`TestSelfKnowledgeReferencesAreByteIdentical`), and verify `go test -tags counts ./cmd/moca`.

---

## 3. Detailed Technical Specification

### 3.1 Shared Agent Helpers (`internal/agent/control.go`, `internal/agent/compaction.go`)

1. **Session-scoped context profile override (`internal/agent/control.go`):**
   - Add `profileOverride string` field on `Agent` (guarded by `a.mu`, empty = use `a.opts.Config.Context.EffectiveProfile()`).
   - Add two methods on `*Agent` (between-runs only, like `SetModel` / `SetEffort`):
     ```go
     // ContextProfile returns the session's configured profile ("auto"|"compact"|"balanced"|"full").
     func (a *Agent) ContextProfile() string

     // SetContextProfile sets a session-local context profile override and
     // re-syncs Env tool caps from the newly resolved Policy().
     func (a *Agent) SetContextProfile(profile string) error
     ```
   - `SetContextProfile` validates `profile` against `config.ContextProfiles` (empty normalizes to `"auto"`), sets `a.profileOverride`, and calls the same `syncEnvCaps()` helper that `agent.New` and `applyModel` call so `a.opts.Env.MaxResultBytes` and `ReadDefaultLines` update immediately.
   - Update `Agent.Policy()` to pass `a.ContextProfile()` instead of reading `a.opts.Config.Context.EffectiveProfile()` directly.

2. **Shared `/compact` argument parser (`internal/agent/compaction.go`):**
   - Add a pure helper so TUI and ACP parse `/compact [--all] [focus]` identically:
     ```go
     // ParseCompactArgs parses "[--all] [focus...]" into CompactOpts.
     func ParseCompactArgs(args string) CompactOpts
     ```
   - Rules: trim whitespace; if the first whitespace-delimited token is `"--all"`, set `All: true` and put the remaining trimmed text in `Focus`; otherwise put the whole trimmed string in `Focus`.
   - Update `internal/tui/app.go`'s `case "compact":` to call `agent.ParseCompactArgs(c.Args)` if it currently parses inline, so there is one single parser.

### 3.2 ACP Reserved Commands: `/fold` & `/compact` (`internal/acp/commands.go`, `internal/acp/server.go`)

1. **Advertise in `buildCommands` (`internal/acp/commands.go`):**
   - Right after `add("remember", ...)`, reserve and advertise:
     ```go
     add("fold", "collapse tool outputs from completed earlier turns (keeps prompts & replies, $0)", "")
     add("compact", "summarize older context now (--all summarizes everything)", "[--all] [focus]")
     ```
   - Because `buildCommands` is first-owner-wins, no prompt template or skill named `fold` or `compact` can shadow them in ACP (matching the TUI's `BuiltinCommands` precedence).
   - **Check existing test `internal/acp/commands_test.go`:** update any exact-list assertions that expected only `["remember", ...]` to include `"fold"` and `"compact"`.

2. **Dispatch in `internal/acp/commands.go` + `internal/acp/server.go`:**
   - Replace `(string, bool)` return of `s.expand(text)` with a small enum/struct (e.g., `expandResult{text, args string; kind acpCmdKind}` with `cmdNone`, `cmdRemember`, `cmdFold`, `cmdCompact`):
     - Inspect trimmed `text`: if it starts with `/` and not `//`, call `name, args := skills.SplitCommand(strings.TrimSpace(text))`:
       - `name == "fold"` → `cmdFold` (any extra args ignored or refused cleanly if unexpected; ignore trailing whitespace).
       - `name == "compact"` → `cmdCompact`, `args` taken from `typedSrc` (same untrusted-attachment rule as `/remember` — embedded `resource` blocks must never supply compaction focus).
     - Otherwise delegate to `skills.ExpandCommand(text, prompts, sk)` as today (preserving `/remember`, templates, skills, `//` escape, and unknown `/word` passthrough).
   - In `Server.prompt` (`internal/acp/server.go`):
     - **`case cmdFold:`**
       - Call `n, saved, err := s.agent.FoldCompletedTurns(...)` (match the exact landed signature in `internal/agent/fold.go`, using `minSavings = 1`, `keepLastN = 0` for manual `/fold`).
       - If `errors.Is(err, agent.ErrFoldHistoryBound)`: send `agent_message_chunk` explaining that adaptive-thinking routes cannot fold in place and suggesting `/compact`; return `PromptResponse{StopReason: stopEndTurn}, nil`.
       - If `err != nil`: return RPC internal error (or `stopCancelled` if `runCtx.Err() != nil`).
       - If `n == 0`: send `agent_message_chunk` `"nothing to fold"`.
       - Else: send `agent_message_chunk` `fmt.Sprintf("folded %d tool results (~%s tokens saved)", n, fmtTokensACP(saved))` and call `s.sendUsage()`.
       - Call `s.nextMessage()`, skip `s.sendInfo`, call `s.reportConfig()`, return `PromptResponse{StopReason: stopEndTurn}, nil`.
     - **`case cmdCompact:`**
       - Parse `opts := agent.ParseCompactArgs(args)`.
       - Call `err := s.agent.CompactWithOptions(runCtx, opts)`.
       - If `runCtx.Err() != nil || errors.Is(err, context.Canceled)`: return `PromptResponse{StopReason: stopCancelled}, nil`.
       - If `errors.Is(err, agent.ErrNothingToCompact)`: send `agent_message_chunk` `"nothing to compact"`, `s.nextMessage()`, return `PromptResponse{StopReason: stopEndTurn}, nil`.
       - If `err != nil`: return RPC internal error.
       - On success: `agent.Compacted` already fired via `s.emit` (sending `CompactionSummaryChunk` + `CompactionUpdate` or fallback thought line). Call `s.sendUsage()` so the editor's context usage updates immediately, call `s.reportConfig()`, skip `s.sendInfo`, and return `PromptResponse{StopReason: stopEndTurn}, nil`.

### 3.3 Transparent Target Display, `context_profile` Option & `Compacted.Reason` (`internal/acp/modes.go`, `internal/acp/session.go`)

1. **`context_profile` ConfigOption (`internal/acp/modes.go`):**
   - Add `contextProfileOption() ConfigOption` to `buildConfigOptions()` after `effort`:
     ```go
     func (s *session) contextProfileOption() ConfigOption
     ```
     - `ID: "context_profile"`, `Name: "Context"`, `Category: "model_config"`, `Type: "select"`, `CurrentValue: s.agent.ContextProfile()`.
     - Dynamic `Description` reporting the **effective** state transparently:
       - Resolve `pol := s.agent.Policy()` and `st := s.agent.Status()`.
       - If `pol.SoftTarget > 0`: e.g. `"Active: balanced · 120k target (sweep → fold → compact)"` (using a clean `fmtWindowACP(pol.SoftTarget)` helper: `120k`, `1M`, etc.).
       - Else: e.g. `"Active: compact · 32k window"` or `"Active: full · 1M window"`.
     - `Options`:
       - `auto`: `"Auto"` — description names what `auto` currently resolves to (e.g. `"Balanced · 120k target"` or `"Compact · 32k window"`).
       - `compact`: `"Compact"` — `"Tight caps and eager folding for small/local windows"`.
       - `balanced`: `"Balanced"` — `"Planned sweeps, cold-cache folding, and soft target"` (naming the target when `targetTokens > 0`, e.g. `"120k target"`).
       - `full`: `"Full"` — `"Keep history verbatim until 75% window compaction"`.
   - Handle `case "context_profile":` in `Server.setConfigOption` (`internal/acp/modes.go`):
     - Validate & call `s.agent.SetContextProfile(value)` inside `s.idle(...)`.
     - Existing `setConfigOption` already returns updated `ConfigOptions` / calls `s.reportConfig()` so the editor updates the description immediately; switching `model` also calls `s.reportConfig()`, so switching from a 1M cloud model to a 32K Ollama model updates `context_profile`'s description automatically!

2. **Immediate `UsageUpdate` helper (`internal/acp/session.go`):**
   - Extract the `UsageUpdate` block from `case agent.TurnEnd:` ([internal/acp/session.go:174-184](file:///home/toor/projects/moca-dev/internal/acp/session.go#L174-L184)) into `func (s *session) sendUsage()`.
   - Call `s.sendUsage()` on `TurnEnd`, after successful `/fold`, and after successful `/compact`.

3. **Surface `Compacted.Reason` (`internal/acp/session.go`):**
   - Update `s.compacted(summary string, before, after int, reason string)`:
     - When `compaction` capability is **enabled**: keep sending `CompactionSummaryChunk` + `CompactionUpdate` (identical to today so `TestCompactedUpdates` stays green!). If `reason != ""` and `notices` capability is also enabled, additionally send:
       ```go
       s.send(Notice{
           SessionUpdate: updNotice,
           Severity:      "info",
           Title:         fmt.Sprintf("Context compacted (%s)", reason),
           Description:   fmt.Sprintf("%d → %d tokens", before, after),
       })
       ```
     - When `compaction` capability is **disabled** (fallback thought line):
       - If `reason != ""`: `"moca: context compacted (%d → %d tokens · %s)\n"`
       - If `reason == ""`: `"moca: context compacted (%d → %d tokens)\n"` (byte-identical to today!).

### 3.4 Multi-Prompt ACP Long Sessions & Replay Safety (`internal/acp/history.go`)

Audit `s.replay(ctx)` in `internal/acp/history.go` against all new transcript states produced by `docs/plans/context-optimization.md`:
1. **Folded turns (`TypeElision` with `Stubs`):** Verify `s.agent.History()` (which calls `session.Messages`, the audit renderer) replays cleanly on `session/load`, and that a subsequent `session/prompt` uses `session.MessagesRequest` with the folded stubs intact (zero drift across restart).
2. **`/compact --all` (empty kept tail):** Verify `s.replay(ctx)` handles a session whose `History()` contains ONLY the `[Summary of earlier conversation]` message (no trailing user/assistant messages) without panicking or emitting an empty `agent_message_chunk`.
3. **`SummaryState` compaction entries:** Verify `summaryOf(...)` / `summaryText(...)` in `internal/acp/session.go` passes the summary (including `<session-state>`) cleanly into `CompactionSummaryChunk`.

---

## 4. Phased Implementation Checklist

### Phase 1 — Shared Agent Support & ACP Commands (`/fold`, `/compact`)

- [x] **1.1 Add `Agent.ContextProfile`, `Agent.SetContextProfile`, and `agent.ParseCompactArgs`** (`internal/agent/control.go`, `internal/agent/compaction.go`, `internal/tui/app.go`, `internal/agent/control_test.go`):
  - Implement `profileOverride`, `ContextProfile()`, `SetContextProfile(profile string) error`, and wire `Policy()` to use `ContextProfile()`.
  - Ensure `SetContextProfile` re-syncs `a.opts.Env.MaxResultBytes` and `ReadDefaultLines`.
  - Add `agent.ParseCompactArgs(args string) CompactOpts` and reuse it in `internal/tui/app.go`.
  - Add unit tests for `SetContextProfile` (valid/invalid values, immediate `Policy()` + `Env` cap updates) and `ParseCompactArgs` (`""`, `"--all"`, `"focus on auth"`, `"--all focus on auth"`).

- [x] **1.2 Reserve, advertise & dispatch `/fold` and `/compact` in ACP** (`internal/acp/commands.go`, `internal/acp/server.go`, `internal/acp/session.go`):
  - Add `fold` and `compact` to `buildCommands` right after `remember`.
  - Parse `/fold` and `/compact` in `session.expand` before calling `skills.ExpandCommand` (leaving `moca -p` untouched).
  - Dispatch `cmdFold` and `cmdCompact` in `Server.prompt`, sending concise `agent_message_chunk` results for no-ops/refusals, calling `s.sendUsage()` on success, and skipping `s.sendInfo`.
  - Extract `s.sendUsage()` in `internal/acp/session.go`.
  - Update `internal/acp/commands_test.go` and add unit tests covering `/fold` (success, nothing to fold, `HistoryBound()` hint), `/compact` (default, `--all`, focus text, nothing to compact, cancel), and ensuring `moca -p` / `skills.ExpandCommand` is unaffected.

- [x] **1.3 Phase 1 verification:**
  ```bash
  make vet && go test ./internal/agent ./internal/acp ./internal/tui -race -count=1
  ```

---

### Phase 2 — ACP Target Transparency (`context_profile` Option & `Compacted.Reason`) & Replay

- [x] **2.1 Expose `context_profile` ConfigOption in ACP** (`internal/acp/modes.go`, `internal/acp/modes_test.go`, `internal/acp/protocol_test.go`):
  - Add `contextProfileOption()` to `buildConfigOptions()` with `ID: "context_profile"`, `Category: "model_config"`, dynamic description showing resolved profile + active soft target (e.g. `120k target`), and the four options (`auto`, `compact`, `balanced`, `full`).
  - Handle `case "context_profile":` in `Server.setConfigOption` (between runs via `s.idle`, rejecting invalid values with `invalidParams`, refreshing `ConfigOptions`).
  - Verify `internal/acp/schema_test.go` passes with the new `ConfigOption`.
  - Add tests in `internal/acp/modes_test.go`: default `auto` on 1M model reports `120k target`, switching to `full` clears target from description, switching to a 32K model via `model` option updates `context_profile` description to `compact`, invalid value rejected, mid-run switch rejected with `busy`.

- [x] **2.2 Surface `Compacted.Reason` in ACP** (`internal/acp/session.go`, `internal/acp/updates_test.go`):
  - Pass `e.Reason` from `case agent.Compacted:` into `s.compacted(...)`.
  - Emit info `Notice` with `Reason` when `reason != ""` and client supports `notices`; include ` · <reason>` in fallback thought line when `compaction` capability is absent.
  - Keep existing behavior byte-identical when `reason == ""` (`TestCompactedUpdates` stays green).
  - Add tests in `internal/acp/updates_test.go` for `Reason != ""` with and without `compaction` / `notices` capabilities.

- [x] **2.3 Multi-prompt ACP replay & end-to-end gate** (`internal/acp/history.go`, `internal/acp/history_test.go`, `test/acpgate/`):
  - Audit and test `s.replay(ctx)` on sessions containing:
    1. Folded turns (`TypeElision` with `Stubs`), followed by a resumed prompt verifying folded stubs stay active on the wire.
    2. `/compact --all` (compaction summary with zero kept trailing messages).
    3. Automatic `120K` (or configured `targetTokens`) escalation across multiple ACP prompts.
  - Extend `test/acpgate/` with a leg driving `/fold`, `/compact --all`, and `set_config_option` (`context_profile`) over real stdio JSON-RPC on the built binary.

- [x] **2.4 Phase 2 verification:**
  ```bash
  make vet && make test && make build && bash test/acpgate/run.sh
  ```

---

### Phase 3 — Docs, Mirrors & Full Gate Verification

- [x] **3.1 Update docs & byte-identical mirrors:**
  - Update `docs/specs/SPECS.md`:
    - §9.5 (ACP server): document reserved `/fold` and `/compact [--all] [focus]` commands in `available_commands_update`, the `context_profile` `ConfigOption` (displaying resolved profile & soft target), immediate `UsageUpdate` after `/fold`/`/compact`, and `Compacted.Reason` surfacing; re-state that `/goal` remains TUI-only.
    - §15: update verification status and re-measured test counts.
  - Update `AGENTS.md` Go-file count if any new `.go` files were added (`git ls-files '*.go' | wc -l`).
  - Re-copy byte-identical self-knowledge mirrors:
    ```bash
    cp docs/specs/SPECS.md internal/skills/builtin/self-knowledge/references/specs.md
    cp README.md internal/skills/builtin/self-knowledge/references/readme.md
    cp CHANGELOG.md internal/skills/builtin/self-knowledge/references/changelog.md
    ```

- [x] **3.2 Run full verification suite:**
  ```bash
  make vet
  make test
  go test -tags counts ./cmd/moca -v
  make build
  bash test/acpgate/run.sh
  bash test/tuigate/run.sh
  bash test/contextgate/run.sh
  ```

---

## 5. Key Files Quick Reference

| Area | Files |
|---|---|
| Shared agent profile setter & compact arg parser | `internal/agent/control.go`, `internal/agent/compaction.go`, `internal/tui/app.go` |
| ACP reserved commands & prompt dispatch | `internal/acp/commands.go`, `internal/acp/server.go`, `internal/acp/commands_test.go` |
| ACP `context_profile` config option | `internal/acp/modes.go`, `internal/acp/modes_test.go`, `internal/acp/testdata/schema.json` |
| ACP `UsageUpdate` refresh & `Compacted.Reason` | `internal/acp/session.go`, `internal/acp/updates_test.go` |
| ACP `session/load` replay & stdio gate | `internal/acp/history.go`, `internal/acp/history_test.go`, `test/acpgate/` |
| Docs & mirrors | `docs/specs/SPECS.md`, `AGENTS.md`, `internal/skills/builtin/self-knowledge/references/*.md` |
