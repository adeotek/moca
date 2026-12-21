# Codemode Evaluation & Evolution Plan

- **Status:** Draft / Ready for Phase 1 implementation
- **Owner:** Operator
- **Created:** 2026-12-20
- **Normative references:** [SPECS.md](../specs/SPECS.md), [codemode.md](../specs/codemode.md), [ROUND1.md](../../test/evals/codemode-campaign/ROUND1.md), [ROUND2.md](../../test/evals/codemode-campaign/ROUND2.md), [ROUND3-JOURNAL.md](../../test/evals/codemode-campaign/ROUND3-JOURNAL.md)

## 1. Objective

Achieve a tool surface where providers **consistently use the 8 standard tools for small/everyday tasks** and **use `codemode` for multi-stage, repetitive, or bulk file tasks** where scripted execution outperforms turn-by-turn tool calling—without degrading everyday token usage, pass rates, cross-platform reliability, or `moca`'s safety guarantees.

### Starting Baseline (v4 Campaign, Exclusive Surfaces)

Measured on `opencode-go/deepseek-v4.1-flash` (`codemode.mode: "off"` vs `"on"`, 336 billed sessions, `$6.6604`):

| Scenario | Runs/arm | Passes (`off → on`) | Tokens/solved (`on ÷ off`, 95% CI) | Verdict |
|---|---:|---|---|---|
| `v4-bulk` (97-path change / 123 files) | 70 | `70 → 69` | `0.74 [0.66, 0.83]` | Band A (pinned, −26% tokens) |
| `v4-triage` (200-file read-only join, 41 rows) | 98 | `96 → 95` | `1.25 [1.14, 1.38]` | Established regression (+25% tokens) |
| Aggregate | 168 | `166 → 164` | `0.80 [0.73, 0.88]` | Band B; steps rose `1.09 [1.04, 1.14]` |

Key caveats from v4 that shape this plan:
1. Part of `on`'s 26% saving on `v4-bulk` came from replacing 8 tool schemas with 2 (`[codemode, web]`), shrinking the fixed prompt prefix (`codemode.md` §"Cache shape").
2. Round 1 ran headless (`moca -p --mode ask`) with no approver, so multi-target staging was refused as `ineligible`; billed `on` solves landed via singleton applies and live `shell` rather than aggregate multi-target commits (`ROUND1.md` §"Predeclared clause disposition").
3. The always-on changeset journal for mutating tools (`write`, `edit`, `shell`, `mcp`) was measured separately in Round 3 (`70/70` passes, cost/tokens flat within noise).

---

## 2. Options Evaluated & Decisions

| Option | Summary | Decision | Rationale |
|---|---|---|---|
| **1. Add current `codemode` directly as default tool #9** | Append full `codemode` (both `stage` and `live` lanes) to `tools.Builtins()` immediately. | **Rejected** | Pays ~765 B schema + dual-surface prompt tax on every turn of every small session; unmeasured self-routing across model tiers; resets prompt caches for all users; creates competing paths for `shell`/`web`/`mcp`. |
| **2. Remove `search`/`ls` and merge `codemode` into `shell`** | Drop `search`/`ls` to shrink tool count; either make `shell` polymorphic (`command` or JS `program`) or drop QuickJS and script via `shell`. | **Rejected** | Removing `search`/`ls` breaks Windows parity, forces subprocess + allowlist + journal fsync on every repo browse, loses `.gitignore` filtering and `env.Searched` investigation gating. A polymorphic `shell` schema degrades tool calling and tangles `Kind:"shell"` vs `Kind:"changeset"` approvals/journals. Dropping QuickJS for raw `shell` scripts breaks tracked reads, `/undo` snapshots, and aggregate diff approvals. |
| **3. Narrowed opt-in `codemode.mode: "mixed"` (Refined Design A)** | Keep the 8 frozen builtins intact; add an opt-in `"mixed"` mode that exposes a **stage-only** `codemode` tool as tool #9 (no `live` `shell`/`web`/`mcp` overlap), then run a predeclared multi-tier evaluation. | **Selected (Next)** | Eliminates tool-domain overlap (direct tools own normal work + `shell`/`web`/`mcp`; `codemode` owns bulk multi-file read/transform/stage), halves schema overhead, preserves `off` byte-for-byte, and directly measures whether models self-route reliably. |
| **4. Progressive one-way escalation (Design B)** | Start every session on the 8 direct tools; expose `codemode` mid-session once bulk evidence appears (one prompt-cache reset). | **Fallback A** | Only build if Option 3 fails the self-selection gate (avoids premature complexity). |
| **5. In-session `/codemode` toggle** | Keep the 8-tool default clean; replace the process-start config switch with a user-invoked `/codemode` toggle. | **Fallback B** | Lowest-complexity ergonomic upgrade if neither Design A nor Design B clears its empirical bar. |

---

## 3. Non-Negotiable Invariants (Read Before Changing Code)

Any implementation agent **must** preserve all of the following:

1. **`codemode.mode: "off"` stays byte-for-byte identical:**
   - `tools.Builtins()` order and `internal/tools/testdata/schemas.golden.json` are **untouched** during Phases 1–2 (`TestSchemasFrozen` must pass unchanged).
   - `internal/agent/system-prompt.md` is **untouched** (`TestOffPromptIsByteIdentical` must pass unchanged).
   - `off` session headers carry no `codemodeSurface` key.
   - Read-only direct calls (`read`, `search`, `ls`, `web`, `mcp` `search`/`describe`) open no journal and take no lock in both `off` and `mixed`.
2. **`codemode.mode: "on"` stays byte-for-byte identical during Phases 1–2:**
   - `tools.CodemodeSurface()` remains `[codemode, web]`.
   - `TestCodemodeSpecFrozen`, `TestCodemodeSurfaceIsTheTwoToolPair`, and `TestOnStartDeclaresTheCodemodeSurface` remain green without relaxing assertions.
3. **Strict import direction** (from `AGENTS.md`):
   - `llm` / `config` / `update` → `provider` → `mcp` → `agent` → `tui` | `acp`. Never reverse. `tools` / `permissions` / `session` / `skills` / `compact` / `codemode` remain mutually independent.
4. **User-config-only switch:**
   - `codemode` stays rejected in `.moca/config.jsonc` (project config has no `Codemode` field).
5. **No commits without explicit user approval.**
6. **Doc-count pins:**
   - Adding/removing any tracked `.go` file requires updating the opening count in `AGENTS.md` (pinned by `TestAgentsGoFileCount` in `cmd/moca/counts_test.go`).
   - Adding/removing tests requires updating `SPECS.md` §15 and verifying with `go test -tags counts ./cmd/moca -run TestSpecsTestCount -v`.

---

## 4. Phase 1 — Implement Narrowed `codemode.mode: "mixed"`

Execute steps **1.1 → 1.7** in order. Run targeted tests after each step, then the full gate battery in step 1.7.

### Step 1.1 — Config Switch (`internal/config/`)

**Files:**
- `internal/config/codemode.go`
- `internal/config/codemode_test.go`

**Changes:**
1. Add constant `CodemodeMixed = "mixed"` alongside `CodemodeOff` and `CodemodeOn`.
2. Update `(c CodemodeConfig) validate(path string) error` to accept `CodemodeOff`, `CodemodeOn`, and `CodemodeMixed`. Update the error string to name all three legal values:
   ```go
   fmt.Errorf(`%s.mode must be "off", "on", or "mixed", got %q`, path, *c.Mode)
   ```
3. Keep `Config.CodemodeMode()` returning `CodemodeOff` when `c.Codemode.Mode == nil`.
4. Project config rejection (`TestProjectCodemodeKeyIsRejected`) remains unchanged.
5. Update `internal/config/codemode_test.go`:
   - Verify `"mixed"` parses to `CodemodeMixed`.
   - Update error-message assertions for invalid values (still rejecting `"true"`, `"auto"`, `"both"`, etc.).

**Verify:** `go test ./internal/config -race -count=1`

---

### Step 1.2 — Stage-Only Mixed `codemode` Tool (`internal/tools/`)

**Files:**
- `internal/tools/codemode.go`
- `internal/tools/codemode_spec_test.go`

**Design contract for mixed mode:**
- `Builtins()` stays `[read, write, edit, shell, search, ls, web, mcp]` (8 tools).
- `CodemodeSurface()` stays `[codemode, web]` (2 tools, exclusive `on` mode).
- Add `MixedSurface() []Tool`: returns the 8 builtins in exact `Builtins()` order followed by `codemodeTool{stageOnly: true}` as the **9th** tool:
  ```go
  func MixedSurface() []Tool {
      return append(Builtins(), codemodeTool{stageOnly: true})
  }
  ```
- Extend `type codemodeTool struct { stageOnly bool }`.
  - Zero value `codemodeTool{}` (`stageOnly == false`) behaves **identically** to today (`mode: "on"`).
  - When `stageOnly == true`:
    - **Name:** `"codemode"` (so TUI display capture, pager, ACP cards, keepalive, and journal receipts work through the existing name-based paths).
    - **Input schema (`codemodeMixedSchema`):** **no `lane` field**; only `program` (required string) and `timeout_ms` (optional integer, 1–30000, default 10000), `additionalProperties: false`.
      ```json
      {"type":"object","properties":{"program":{"type":"string","description":"JavaScript program body for bulk file reads, filtering, or staged edits"},"timeout_ms":{"type":"integer","description":"optional active deadline in milliseconds (1-30000, default 10000)"}},"required":["program"],"additionalProperties":false}
      ```
    - **Description (`codemodeMixedDescription`):** frozen literal capped at **≤ 512 UTF-8 bytes**. Must state:
      1. When to use it vs. direct tools: bulk/repetitive operations across many files (>5 files) or cross-file filtering/aggregation; use the direct tools for small edits, `shell`, `web`, and `mcp`.
      2. Synchronous contract: await every host call; batch reads with `tools.batchRead`, never `Promise.all`.
      3. Stage-only API only: `tools.read`, `tools.search`, `tools.ls`, `tools.batchRead` (1–16 serially), `tools.stageWrite`, `tools.stageEdit`, `text()`, `log()`.
      4. Staging semantics: files land only after successful return; >1 target asks once and applies in order with no cross-file rollback.
    - **Execution (`Run`)**:
      - Decode with a strict struct containing only `Program` and `TimeoutMS` (so passing `lane` fails strict decode with an invalid-arguments error).
      - Always run with lane `"stage"` and `live := nil` (or `stageOnly: true` flag passed into `codemodeDispatcher`).
    - **Dispatcher (`codemodeDispatcher`)**:
      - When `stageOnly == true`, calls to `"shell"`, `"mcp.call"`, `"mcp.search"`, `"mcp.describe"`, `"web.fetch"`, `"web.search"` must refuse immediately before any host side effect with `&codemode.CallError{Class: "refused", Message: "..."}` explicitly pointing to the corresponding direct tool (e.g., `"tools.shell is disabled in mixed mode; use the direct shell tool instead"`).
      - Record the refusal via `env.recordDispatchRefusal(...)` so TUI/ACP receipts stay accurate.
      - Unknown-name fallback message in `stageOnly` mode lists only the stage-only methods.

**Tests to add in `internal/tools/codemode_spec_test.go`:**
- `TestMixedCodemodeSpecFrozen`: pins exact name, description literal, `<= 512` byte cap, exact JSON schema (verifying `lane` is absent), and required contract clauses.
- `TestMixedSurfaceHasNineToolsInOrder`: verifies `[read, write, edit, shell, search, ls, web, mcp, codemode]` with the first 8 byte-identical to `Builtins()`.
- `TestMixedCodemodeRefusesLaneAndLiveCapabilities`:
  - passing `{"program":"return 1","lane":"live"}` returns an error (unknown property);
  - calling `tools.shell`, `tools.mcp.call`, `tools.mcp.search`, `tools.mcp.describe`, `tools.web.fetch`, `tools.web.search` from inside a mixed-mode program returns typed `refused` naming the direct tool and runs nothing;
  - `tools.read`, `tools.batchRead`, `tools.stageWrite`, `tools.stageEdit` work normally and advance `env.Reads` / `env.Searched` / `env.TestSeen`.

**Verify:** `go test ./internal/tools -race -count=1`

---

### Step 1.3 — Mixed System Prompt (`internal/agent/`)

**Files:**
- `internal/agent/system-prompt-mixed.md` (new embedded template)
- `internal/agent/prompt.go`
- `internal/agent/prompt_test.go` (or `internal/agent/codemode_test.go`)

**Design rules:**
1. Base `system-prompt-mixed.md` on `internal/agent/system-prompt.md` so **all** direct-tool rules stay intact (including `{{rtk}}`, read-before-edit, stateful files, shell allowlist, untrusted data, verification, token discipline).
2. Add **one concise block** under `# Tools` (target ≤ 6 lines) specifying the routing boundary:
   - Default to the direct tools (`read`, `edit`, `write`, `search`, `ls`, `shell`, `web`, `mcp`) for small tasks (1–5 files), single edits, commands, web lookups, and MCP calls.
   - Use `codemode` **only** for bulk or repetitive file work across many files (>5 files) or multi-file filtering/aggregation where keeping raw file contents out of conversation context saves tokens.
   - Inside `codemode`, only `tools.read`, `tools.search`, `tools.ls`, `tools.batchRead`, `tools.stageWrite`, `tools.stageEdit`, `text()`, and `log()` are available; await every call serially (never `Promise.all`), and return only the synthesized result.
   - Note that multi-target `codemode` stages apply after successful return with one approval and no cross-file rollback (and refuse in headless ask/auto mode, where singleton stages or direct edits apply).
3. In `internal/agent/prompt.go`:
   - Embed `//go:embed system-prompt-mixed.md` as `embeddedMixedTemplate` and trim trailing newline into `mixedPromptTemplate`.
   - Replace `PromptInput.Codemode bool` with `PromptInput.CodemodeMode string` (or keep `CodemodeMode` alongside `Codemode` if any external/test caller constructs `PromptInput{Codemode: true}`—check all callers with `rg "PromptInput"` first!).
   - Select template:
     - `config.CodemodeOn` → `codemodePromptTemplate`
     - `config.CodemodeMixed` → `mixedPromptTemplate`
     - otherwise (`""` / `config.CodemodeOff`) → `promptTemplate` (byte-identical to pre-change `off`!).
   - Verify `SplitSystemPrompt` continues to split the head from the `# Environment` tail identically in all three modes.
   - Add `mixedPromptTemplate` to `TestPromptTemplateSlots`'s template list in `internal/agent/prompt_test.go` (it iterates a hard-coded `{promptTemplate, codemodePromptTemplate, envTemplate}` slice) and add `TestMixedPromptIsItsOwnVariant` alongside `TestCodemodePromptIsItsOwnVariant`.

**Verify:** `go test ./internal/agent -run 'TestOffPromptIsByteIdentical|TestSplitSystemPrompt|TestMixedPrompt' -race -count=1`

---

### Step 1.4 — Agent Lifecycle, Surface Binding, Journal & Barrier (`internal/agent/`)

**Files:**
- `internal/agent/codemode.go`
- `internal/agent/start.go`
- `internal/agent/resume.go`
- `internal/agent/agent.go`
- `internal/agent/changeset_journal.go`
- `internal/agent/codemode_test.go`

**Carefully distinguish exclusive `on` vs. `mixed` at EVERY call site** (do **not** conflate them into one `bool`):

| Behavior | `off` | `on` (exclusive) | `mixed` (stage-only 9th tool) |
|---|---|---|---|
| Session header `CodemodeSurface` | `""` (omitted) | `"exclusive-surface/1"` (`codemodeSurfaceV1`) | `"mixed-stage-surface/1"` (`codemodeSurfaceMixedV1`) |
| Tool registry | `tools.Builtins()` | `tools.CodemodeSurface()` | `tools.MixedSurface()` |
| MCP proxy wiring (when servers configured) | `reg.Register(proxy)` | `env.MCP = proxy` (no direct `mcp` tool) | `reg.Register(proxy)` (`env.MCP` stays `nil`) |
| Self-managed skills block & guard | On when `st.smOn` | Off (no direct `write` tool) | **On** when `st.smOn` (direct `write`/`edit` exist) |
| Startup & resume journal ownership probe | No | Yes | **Yes** (codemode calls require verified ownership) |
| `env.Interrupt` admission barrier | `nil` (off scheduling untouched) | `a.interrupt` | **`a.interrupt`** (stops running codemode programs on steer/cancel) |
| Outer-batch sibling stop on steer (`agent.go` ~L1039) | Off | On | **On** when `a.codemodeMode == config.CodemodeOn` (or both `on`/`mixed`; document explicitly—recommended: guard `codemode` and any remaining siblings once steered in `on` and `mixed`, or keep off-identical for direct-only batches; simplest & safest: check `a.hasCodemode()` and add a dedicated unit test) |
| `runTool` journaling (`changeset_journal.go` ~L160) | Direct mutating tools journaled; read-only tools unjournaled | `codemode` journaled (`JournalRequired=true`) | **CRITICAL:** Direct read-only tools (`read`, `search`, `ls`, `web`, `mcp` index reads) stay **unjournaled**; direct mutating tools (`write`, `edit`, `shell`, `mcp` call) journal and **refuse via `journalRefusal(call.Name, jerr)` if `jerr != nil`**; `codemode` opens journal with `JournalRequired=true` and logs warning on `jerr != nil` so the tool itself refuses staging cleanly. |
| `resultWithJournal` fsync (`agent.go` ~L695) | Fsync only when `j != nil` | Fsync always (`j != nil \|\| a.codemode`) | Fsync when `j != nil \|\| call.Name == "codemode"` (keeps direct read-only calls fast/unsynced!) |
| `abort` fsync (`agent.go` ~L734) | `false` | `true` | `a.hasCodemode()` |

**Call sites that must stay exclusive-`on`:** `a.codemode` is the prompt-variant selector, not a "has codemode" flag. Four sites choose between an off-flavor and an on-flavor prompt text and must keep the **off** flavor in `mixed` (direct `write`/`edit` exist there): `internal/agent/execplan.go` `execPrompt(..., a.codemode)` (`edit tool` vs `tools.stageEdit in a codemode program`), `internal/agent/goal.go` `planExtra(e, a.codemode)` (`planEnvelope` vs `planEnvelopeCodemode`), `internal/agent/plan.go` `planNudgeText()` (`planNudge` vs `planNudgeCodemode`), and `internal/agent/prompt.go`'s skills / self-managed / MCP-roster text. Add `a.hasCodemode()` (or a `codemodeMode` field) for the journal, barrier, fsync and surface checks; leave `a.codemode` meaning **exclusive `on` only** — do not mass-flip every `a.codemode` reference.

**Exact bug to avoid in `internal/agent/changeset_journal.go` — TWO guard lines, not one:**
Currently lines 165–175 read:
```go
if (!a.codemode || call.Name != "codemode") && (!tools.IsMutatingTool(call.Name) || mcpIndexRead(call)) {
    return a.withSubdirHint(call, a.opts.Tools.Run(ctx, a.opts.Env, call)), nil
}
j, ordinal, jerr := a.openCallJournal(use)
if jerr != nil {
    if !a.codemode {
        return journalRefusal(call.Name, jerr), nil
    }
    slog.Warn("changeset journal unavailable; the codemode call will refuse its batch/effects", "err", jerr)
}
```
1. **Line 165 (the larger defect):** in `mixed` mode `a.codemode` is `false`, and `tools.IsMutatingTool` (`internal/tools/directjournal.go`) lists only `write`/`edit`/`shell`/`mcp` — so a `codemode` call short-circuits onto the **unjournaled** branch. `Env.Journal` stays nil and `Env.JournalRequired` stays false; `stageLane.beginJournal` (`internal/tools/stage.go`) then returns nil and intents no-op, so staged files land with **no crash journal at all**. Route the codemode call into the journal path explicitly for both `on` and `mixed` (e.g. `isCodemodeCall := call.Name == "codemode" && a.hasCodemode(); if !isCodemodeCall && (!tools.IsMutatingTool(call.Name) || mcpIndexRead(call)) { ... }`) — do not merely widen `IsMutatingTool` without re-reading its doc contract.
2. **Line 170:** change `if !a.codemode` to **`if call.Name != "codemode"`**. Otherwise, a direct `write`/`edit`/`shell`/`mcp` call in `mixed` mode whose journal failed to open would skip `journalRefusal`!

**Resume surface matching (`internal/agent/resume.go`):**
Define helper `expectedSurface(mode string) string`:
- `config.CodemodeOff` → `""`
- `config.CodemodeOn` → `codemodeSurfaceV1` (`"exclusive-surface/1"`)
- `config.CodemodeMixed` → `codemodeSurfaceMixedV1` (`"mixed-stage-surface/1"`)

In `Resume`:
1. Keep `session.RawHeaderCodemodeKeys(raw)` refusal unchanged (donor keys rejected in all modes).
2. Reject any `h.CodemodeSurface` not in `{"", codemodeSurfaceV1, codemodeSurfaceMixedV1}` as an unknown surface revision.
3. Reject whenever `h.CodemodeSurface != expectedSurface(mode)`, naming both the session's frozen surface, the current process mode, and both remedies (resume with matching `codemode.mode`, or start a new session).
4. Run `session.ProbeJournalOwnership(path)` when `mode == config.CodemodeOn || mode == config.CodemodeMixed`.

**Tests to add in `internal/agent/codemode_test.go`:**
- `TestMixedStartDeclaresNineToolsAndHeader`: verifies 9 tools in order, header freezes `"mixed-stage-surface/1"`, MCP proxy registers directly when servers are configured, and self-managed skills remain active when configured + trusted.
- `TestResumeMixedSurfaceMatrix`: full 3×3 matrix (`off`, `on`, `mixed` header × `off`, `on`, `mixed` process) — diagonal succeeds, all 6 off-diagonal pairs refuse without modifying the session file; unknown surface `"mixed-stage-surface/2"` refuses in all 3 modes; donor-keyed header refuses in `mixed` mode.
- `TestMixedJournalBehavior`: verifies read-only direct calls create no journal sidecar; direct `write` refuses via `journalRefusal` if journal ownership fails; `codemode` call journals its staged batch and retires cleanly.
- `TestMixedSteerStopsCodemodeProgram`: verifies `env.Interrupt` stops a running `codemode` program in `mixed` mode.

**Verify:** `go test ./internal/agent -race -count=1`

---

### Step 1.5 — Interactive Front Ends (TUI & ACP) Verification

Inspect `internal/tui/` and `internal/acp/` for any assumptions tied to `config.CodemodeOn` rather than tool name `"codemode"`:
1. Run `rg -n "CodemodeOn|CodemodeMode|codemode" internal/tui/ internal/acp/ cmd/moca/`.
2. Confirm TUI display capture (`CaptureCodemodeDisplay`), pager diffs, replay receipts, and ACP codemode cards activate in `mixed` mode whenever a `"codemode"` tool call runs, and stay ordinary for the 8 direct tools.
3. Add a leg (or subtest) in `test/evals/acpc/` (`mixed-declares` and `mixed-batch-allow` / `mixed-direct-edit`) confirming that over real `moca acp` stdio:
   - `mixed` declares 9 tools;
   - a direct `edit` works normally;
   - a 3-file `codemode` batch asks one aggregate permission and lands all 3 files;
   - a `tools.shell` call inside `codemode` is refused with the direct-tool remedy.

---

### Step 1.6 — Documentation & Count Pins

Update in the same PR (per `AGENTS.md` and `SPECS.md` §16):
1. `docs/specs/codemode.md`: document `codemode.mode: "mixed"`, surface `"mixed-stage-surface/1"`, stage-only API, dual write-path safety note (decision E2: aggregate consent applies to the codemode lane, not direct `write`/`edit`). Describe the mode in place — **do not link this plan file**: `docs/plans/*` is deleted once implemented, so a plan path in a permanent doc is a dead link (name the plan by title, never a path).
2. `docs/specs/SPECS.md`: update §4 (`codemode.mode` legal values `"off" | "on" | "mixed"`), §14 (three prompt templates), and §15 (test/package counts).
3. `AGENTS.md`: update Go-file count if any `.go` file was added.

---

### Step 1.7 — Phase 1 Standing Verification Gate

Every command below must pass before any billed campaign spend:

```bash
export PATH="$(mise where go)/bin:$PATH"
make vet
make build
make test
go test -tags counts ./cmd/moca -run TestSpecsTestCount -v
bash test/evals/v4-bulk/selftest.sh
bash test/evals/v4-triage/selftest.sh
bash test/evals/run.sh --selftest
bash test/evals/acpc/run.sh
bash test/tuigate/run.sh
bash test/skillgate/run.sh
bash test/contextgate/run.sh
bash test/acpgate/run.sh
bash test/goalgate/run.sh
```

Also verify cross-compilation (`make release` or `GOOS=windows GOARCH=amd64 go build ./...`) and the Windows gate (`pwsh -File test/windows/win-test.ps1`).

---

## 5. Phase 2 — Predeclared Empirical Evaluation Campaign (Design A Gate)

**Hard rule:** No billed API call may run until:
1. All Phase 1 hermetic gates are green.
2. A frozen campaign manifest (`test/evals/codemode-campaign/manifest-mixed.json`) is written and explicitly approved for spend by the operator (`"status": "approved-for-spend"`).
3. Instrument smokes (`--smoke`, 1 run per scenario) pass and confirm transcripts record cost, tokens, cache, tool counts, and self-selection metrics.

### 5.1 Fixing Round 1's Instrumentation Gap (Multi-Target Staging)

In Round 1, headless `moca -p --mode ask` had no approver, so every multi-target `codemode` batch was refused as `ineligible` before any effect (`ROUND1.md`). That prevented measuring `codemode`'s main bulk advantage (one batched multi-file commit).

**Fix for Phase 2:** Run the campaign with one of these two predeclared, identical-across-arms execution modes (choose **one** in `manifest-mixed.json` before starting):
- **Option I (Recommended — ACP driver with real `allow-once`):** Drive both `off` and `mixed` arms via the ACP harness (`moca --config <arm> acp --mode ask --approve`), answering real `session/request_permission` events with `allow-once`. Exercises the exact interactive aggregate-consent path on `v4-bulk` while keeping `ask` policy real.
- **Option II (Simpler — trusted `--mode yolo` on disposable scratch workdirs):** Run `moca --config <arm> --mode yolo --approve -p` on isolated fresh fixture copies. Multi-target `codemode` batches are eligible and execute directly; both arms run under identical `--mode yolo` so the only variable is `codemode.mode`.

*(Record which option is chosen in §7 Decision Log before freezing the manifest.)*

### 5.2 Arm Configs & Model Tiers

Create paired arm configs that differ **only** in `codemode.mode` (`"off"` vs `"mixed"`):
- **Tier 1 (Baseline comparability — required):** `opencode-go/deepseek-v4.1-flash`
  - `test/evals/config.codemode-off.jsonc` (existing)
  - `test/evals/config.codemode-mixed.jsonc` (new — exact copy of `config.codemode-off.jsonc` with `"codemode": { "mode": "mixed" }`)
- **Tier 2 (Frontier routing check — strongly recommended):** One frontier coding model configured in the operator's environment (e.g., Claude Sonnet / Gemini Pro / GPT-5 class), with paired `config.codemode-off-frontier.jsonc` and `config.codemode-mixed-frontier.jsonc`.
  - Purpose: test whether self-selection succeeds on frontier models even if a flash-tier model struggles (or vice versa).

### 5.3 Scenarios (Three Buckets)

| Bucket | Scenarios | Purpose | Planned `n` per arm (Tier 1) |
|---|---|---|---:|
| **Bulk mutation** | `v4-bulk` (97-path change / 123 files) | Verify `mixed` actually reaches for `codemode` and preserves Band A savings. | 70 |
| **Small read-only join** | `v4-triage` (200-file read-only join, 41 rows) | Verify `mixed` stays on direct tools and eliminates the v4 `1.25×` penalty. | 70 |
| **Everyday small coding tasks** | Subset of standard corpus: `bugfix`, `feature`, `reuse`, `refactor`, `vague` (5 scenarios) | Verify the 9th tool does not cause over-triggering, pass drops, or token regressions on ordinary small work. | 10 per scenario (50 total) |

*(For Tier 2 frontier model, start with a smaller predeclared pilot — e.g. `n=20` on `v4-bulk`, `n=20` on `v4-triage`, `n=5` × 5 everyday scenarios — with its own explicit USD ceiling in `manifest-mixed.json`.)*

### 5.4 Metrics Required per Session Row

Extend the campaign transcript analyzer (or add a small helper script under `test/evals/codemode-campaign/analyze_mixed.py`) to extract from every transcript, without modifying the `evalstats` schema:
1. Standard `evalstats` metrics: `passes`, `TokensPerSolved` (input + cache read + cache write + output), `CostPerRun`, `Steps`, `WallTime`, bootstrap 95% CI (`-iters 2000 -seed 1`).
2. **Self-selection share:** fraction of solved `mixed` runs that invoked `codemode` at least once, reported separately per bucket (`v4-bulk`, `v4-triage`, everyday subset).
3. **First-write choice:** on mutating tasks, whether the first file mutation used direct `write`/`edit` or `codemode`.
4. **Multi-target batch rate:** fraction of `v4-bulk` `mixed` solves with ≥1 confirmed multi-target (`>1` file) `codemode` commit.
5. **Surface churn & refusal count:** count of `codemode` calls that returned `refused` (e.g., attempting disabled `tools.shell`/`web`/`mcp`) or `failed`/`syntax`/`script` errors.

### 5.5 Runner Updates (`test/evals/codemode-campaign/run.sh`)

1. Allow `--arm mixed` alongside `on` and `off`.
2. Add the same config-integrity guard for `mixed` that `on` has (verify `config.codemode-mixed.jsonc` actually sets `"codemode": {"mode": "mixed"}` before any billed call).
3. Support `--manifest <path>` (defaulting to `manifest.json`) so `manifest-mixed.json` never mutates or overwrites the frozen v4 `manifest.json`.
4. Use a distinct `--tag mixed-r1` so ledger cells never collide with v4 campaign rows.
5. Run `shellcheck` on any modified `.sh` scripts.

### 5.6 Predeclared Decision Gate (Ship / No-Ship)

Evaluated with one look, no post-hoc filtering, no top-ups, using exact unrounded `evalstats -compare` bounds (`-iters 2000 -seed 1`):

| Clause | Threshold (all required to PASS) |
|---|---|
| **Bulk saving preserved** | `v4-bulk` `TokensPerSolved` `Hi < 0.85` (Band A, pinned) **and** ≥ 63/70 solves |
| **Triage penalty eliminated** | `v4-triage` `TokensPerSolved` `Point <= 1.05` (no regression vs. `off`), ≥ 63/70 solves, **and** ≥ 70% of solved `mixed` triage runs use direct tools only (or ≤ 1.05 overall without penalty) |
| **Everyday corpus parity** | Everyday 5-scenario aggregate `TokensPerSolved` `Hi <= 1.05` **and** pass count `mixed >= off - 1` |
| **Mechanism genuinely used** | On `v4-bulk`, ≥ 50% of solved `mixed` runs use `codemode` and ≥ 1 solved run records a confirmed multi-target commit + verification |
| **Zero vetoes** | Zero authority, integrity, private-data projection, key-leak, or `off`-identity regressions |

---

## 6. Phase 3 — Post-Campaign Decision Fork

### Branch 3A — Phase 2 Gate PASSES (Promote to Default 9-Tool Surface)

1. Update `tools.Builtins()` to include the narrowed stage-only `codemode` tool as tool #9 (in a deliberate minor/major surface bump, noting the one-time prompt-cache reset in release notes).
2. Update `internal/tools/testdata/schemas.golden.json` and `internal/agent/system-prompt.md` from the validated `system-prompt-mixed.md`.
3. Retire exclusive `codemode.mode: "on"` (keep resume refusal for legacy `"exclusive-surface/1"` headers with clear guidance, per `codemode.md` resume contract) so only one default surface and one prompt are maintained.
4. Update `docs/specs/SPECS.md`, `docs/specs/codemode.md`, `README.md`, `CHANGELOG.md`, and run all gates + doc-count pins.

### Branch 3B — Phase 2 Gate FAILS (Implement Design B: Progressive One-Way Escalation)

Choose this branch if models **over-trigger** `codemode` on small/triage tasks (failing triage/everyday parity) or **ignore** `codemode` on `v4-bulk` while direct tools grind through repetitive edits.

**Predeclared Design B contract** (from `codemode.md` §"Future work"):
- Every session starts on the clean 8-tool surface (`off` prompt, zero upfront `codemode` schema tax).
- After each completed tool batch, evaluate one-way escalation triggers:
  1. `>= 8` successful direct calls of the same kind (`read` or `edit`/`write`) in the current turn sequence, **OR**
  2. a `search` or `ls` call returning `>= 40` hits (or triggering the 100-hit overflow spill), **OR**
  3. `>= 6` direct `edit`/`write` calls to paths sharing a directory prefix.
- When triggered, promote the session **once** (one-way, never demote, at most **one** prompt-cache reset per session): append the stage-only `codemode` tool to the active registry and inject a short bracketed notice (`[hint: bulk workload detected — the stage-only codemode tool is now available for multi-file batch reads/edits]`).
- Pin the promotion boundary with a seam test asserting `<= 1` cache reset and deterministic trigger firing, then evaluate on the same 3-bucket corpus.

### Branch 3C — Lowest-Complexity Fallback (In-Session `/codemode` Toggle)

Choose this branch if automatic routing (Design A) fails and Design B's mid-run cache reset + trigger state machine is judged not worth the complexity:
- Keep the 8 frozen tools as the spotless default.
- Add an interactive `/codemode` slash command (and `--codemode` CLI flag) to toggle stage-only `codemode` on/off for the current session without restarting `moca`, giving users explicit control right before a large refactor.

---

## 7. Tracking Ledger (Update As Work Progresses)

### Decision Log

| Date | Decision | Outcome / Notes |
|---|---|---|
| 2026-12-20 | Reject direct promotion of current `codemode` as default tool #9 | Recorded in §2 |
| 2026-12-20 | Reject removing `search`/`ls` and merging `codemode` into `shell` | Recorded in §2 |
| 2026-12-20 | Adopt Phase 1 (`codemode.mode: "mixed"`, stage-only) → Phase 2 empirical gate → Phase 3 fork | Recorded in §2–§6 |
| 2026-12-20 | **Phase 2 transport: Option I** — the ACP driver (`test/evals/acpc/driver`, `moca --config <arm> acp --mode ask --approve`) answering every real `session/request_permission` with `allow-once` under its deny-by-default workdir-scope policy | Chosen and recorded before freezing `manifest-mixed.json`; both arms driven identically through the same driver, so the only variable is `codemode.mode`. Option II (`--mode yolo -p`) was rejected: it removes the interactive aggregate-consent path from the measurement |
| 2026-12-20 | Approve `manifest-mixed.json` for spend: `opencode-go/deepseek-v4.1-flash`, ceiling **$10** (capped down from the $30 draft), n unchanged (380 Tier-1 sessions) | Approved by the operator after the 14/14 instrument smokes ($0.0451; mixed `v4-bulk` self-selected `codemode` with a multi-target commit, mixed `v4-triage` direct-only; projection ≈$1.71). Off arm runs before the mixed arm. Ceiling accounting is tag-scoped (`ledger_state tag|tagFunded`) so the finished v4 campaign's ledger spend is outside it. Tier 2 frontier pilot deferred — no frontier model named |
| 2026-12-20 | **Phase 2 gate read (one look, §5.6): FAIL** — bulk Hi 0.89 (need < 0.85, unpinned need 78) and triage Point 1.13 (> 1.05) fail; everyday parity, mechanism (90.8 % use, 59 multi-target + verify) and zero vetoes PASS | 380/380 funded sessions, $3.5887 of $10, passes 182→179 (bulk 70→65, triage 70→70, everyday 42→44); details `test/evals/codemode-campaign/MIXED-RESULT.md`. Phase 3 fork (3B vs 3C) pending |
| 2026-12-20 | **Phase 3 fork: Branch 3C** — in-session `/codemode [on|off]` toggle (TUI) + `--codemode` flag; the eight frozen tools stay the default, the fixed `mixed` surface stays config-only and is not promoted | Neither 3B trigger fired literally (self-selection worked: 91 % bulk codemode use, 91 % triage direct-only); the failures were the always-present ninth-schema tax and the strict bulk bound. Implemented: `tools.StageOnlyCodemode` + `Registry.Unregister`, `codemode_toggle` entry replayed on resume, off prompt/header untouched, config on/mixed refuse the toggle |

### Phase 1 Implementation Checklist

- [x] Step 1.1: `internal/config/codemode.go` + tests (`CodemodeMixed`)
- [x] Step 1.2: `internal/tools/codemode.go` + tests (`MixedSurface()`, stage-only schema/description/refusals)
- [x] Step 1.3: `internal/agent/system-prompt-mixed.md` + `prompt.go` + tests
- [x] Step 1.4: `internal/agent/{codemode,start,resume,agent,changeset_journal}.go` + tests (`mixed-stage-surface/1`, journal refusal fix, 3×3 resume matrix)
- [x] Step 1.5: TUI/ACP audit + `test/evals/acpc` mixed legs
- [x] Step 1.6: Update `SPECS.md`, `codemode.md`, `AGENTS.md` counts
- [x] Step 1.7: All standing hermetic gates green (`vet`, `build`, `test`, `counts`, `acpc`, `tuigate`, `skillgate`, `contextgate`, `acpgate`, `goalgate`, `v4-*` selftests, Windows cross-build, `test/windows/win-test.ps1`)

### Phase 2 Results Summary (Fill After Run)

| Model | Bucket / Scenario | `off` passes | `mixed` passes | Tokens/solved (`mixed ÷ off` [95% CI]) | Self-selection share (`codemode` used) | Multi-target commits | Gate |
|---|---|---:|---:|---|---:|---:|---|
| `deepseek-v4.1-flash` | `v4-bulk` | 70/70 | 65/70 | 0.77 [0.67, 0.89] (unpinned, need 78) | 59/65 = 90.8 % | 59/65 = 90.8 % | **FAIL** — Hi 0.89 ≥ 0.85, unpinned |
| `deepseek-v4.1-flash` | `v4-triage` | 70/70 | 70/70 | 1.13 [1.01, 1.28] (Point > 1.05) | 6/70 = 8.6 % (91.4 % direct-only) | _n/a_ | **FAIL** — Point 1.13 > 1.05 |
| `deepseek-v4.1-flash` | Everyday (5 scenarios) | 42/50 | 44/50 | 0.87 [0.78, 0.95] (aggregate; leans on vague 2→4) | 0/44 = 0 % | _n/a_ | **PASS** (Hi 0.95 ≤ 1.05; passes 44 ≥ 41) |
| _Frontier model TBD_ | — | not run | not run | Tier 2 pilot deferred (no frontier model named) | — | — | — |

**Phase 2 gate: FAIL** — clauses 1 (`v4-bulk` saving: Hi 0.89, unpinned at n=70) and 2
(`v4-triage` Point 1.13 despite 91.4 % direct-only) fail; clauses 3–5 pass (everyday parity,
mechanism 90.8 % use + 59 multi-target commits with verification, zero vetoes). 380/380
sessions, $3.5887 of the $10 ceiling, one look, no top-ups; aggregates and ledger archived in
`test/evals/codemode-campaign/records/mixed-r1-*`, full write-up in
`test/evals/codemode-campaign/MIXED-RESULT.md`. `evalstats` printed "Verdict: worse —
tokens/solved Lo 0.68 with passes 182→179" (pass-rate alarm, reported as-is; the predeclared
clause table governs). Phase 3 fork (3B vs 3C) pending operator — neither 3B trigger fires
literally (no over-trigger on triage: 91.4 % direct-only; no ignoring bulk: 90.8 % used).
