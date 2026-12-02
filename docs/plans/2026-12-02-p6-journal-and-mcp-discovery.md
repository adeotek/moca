# P6 — MCP discovery in a program, and the journal for direct tools (v0.9.0 addendum)

Status: approved by the operator for **v0.9.0**. Two independent slices; P6a lands first because it is
small and shares no code with P6b.

## 0. Scope

| slice | what | why |
|---|---|---|
| **P6a** | `tools.mcp.search` / `tools.mcp.describe` as guest methods | a live program can call an MCP tool it already knows, but cannot *find* one: the prompt names servers, not their tools |
| **P6b** | the changeset journal covers **every mutating direct tool**, always-on | a crash between a `write`/`edit`/`shell`/`mcp` effect and its result append is currently reconciled only as a generic "interrupted" |

## 1. The constraint (verified, not assumed)

`internal/session/journal.go`, `internal/flock` and `internal/agent/changeset_journal.go` import **no**
`internal/codemode` package — the journal is session/agent code that happens to be *used* by codemode.
Extending it to direct tools therefore adds no codemode dependency to the off path, and `off` keeps its
byte-identical surface (prompt, eight tools, header). What changes for `off` is runtime behaviour —
sidecars and fsyncs — which the operator has accepted as an improvement, and which this plan measures
rather than assumes.

## 2. P6a — MCP discovery

Guest API (declared in `internal/codemode/abi.json`, implemented in `prelude.js`, dispatched in
`internal/codemode/host.go` → `internal/tools/codemode.go`):

```js
await tools.mcp.search({ server?, query })   // → [{ server, tool, description }]
await tools.mcp.describe({ server, tool })   // → { server, tool, description, input_schema? }
```

- **Read-only index operations.** They map to the proxy's existing `action=search` / `action=describe`.
  No approval question is asked for an index read; a **cold start is allowed** and pauses the active
  clock through the existing `internal/tools.PauseActiveClock` seam (the manager already calls it inside
  the cold `ensure`→`start` path), so the budget accounting does not change.
- **Live lane only**, like `tools.mcp.call`: the stage lane declares no MCP methods.
- Bounds: at most 20 hits, each description clipped to 240 bytes on a UTF-8 boundary; a query shorter
  than 2 characters is an `invalid_args` refusal naming the minimum.
- Errors reuse the manager's own text (unknown server lists the configured names; unknown tool names
  `use action=search`) rather than inventing a second vocabulary.
- The mode-on prompt keeps naming **servers** only; the tool description gains one sentence saying
  discovery exists, so the model knows to look instead of guessing.

Tests: warm search issues no second pause and returns the fake manager's hits; a cold start pauses the
clock exactly once and still returns; no `Ask` is called for either method; a 1-character query refuses;
describe returns the schema and an unknown tool reuses the proxy's message; stage lane refuses both.
ACP rehearsal gains `on-live-mcp-search` (seventeen legs).

## 3. P6b — the journal covers every mutating direct tool

**Scope of "mutating"**: `write`, `edit`, `shell`, `mcp` (a call), and codemode's own lanes as today.
Read-only tools (`read`, `search`, `ls`, `web`) are never journaled: there is no effect to reconcile.

**Lifecycle**, per outer tool call, in every mode:

1. **Open lazily** at the first mutating call of the session (a session that was never prompted, or only
   read, creates no sidecar). The sidecar and lock are the existing `<transcript>.changeset.journal` /
   `.lock`, derived from `Writer.ExistingPath()`.
2. **Ownership** is the existing verified `flock.TryLock` + second-descriptor probe. If it cannot be
   proven, the mutating call **refuses** with `ErrJournalNoExclusion`/`ErrJournalHeld` naming the
   sidecar and the remedy — it does not proceed unjournaled, because silence would be a lie about crash
   safety.
3. **Records** (`begin` → `intent` → `record` → `finish`): for `write`/`edit` a one-target manifest
   (operation, path, explicit absent-preimage marker, whole-image digest and length) is exactly the
   singleton apply shape P2b already writes; for `shell`/`mcp` a content-free `intent` before dispatch
   and an `outcome` after, since neither can be verified by reading bytes — a crash mid-effect is
   `outcome_unknown`, never "did not run".
4. **Identity** reuses `tools.Env.Effect` (session header entry, persisted `tool_use` entry id + ordinal,
   inner sequence), bound in `Registry.Run` — the same binding codemode already uses, so there is one
   identity mechanism, not two.
5. **Durability**: every result in a journaled session is appended with `session.AppendWithJournal`
   (fsync, then retire the evidence). An ambiguous append leaves the journal for the next resume.
6. **Reconciliation** runs before `session.Repair` in **all modes** now, using the same
   occurrence-aware pairing and producing the same confirmed / unknown / not_started rows.

**What must not change**: the off surface (prompt, registry, header), the eight frozen schemas, the
`/undo` snapshot behaviour, the exit codes, and the ability of a session with no mutations to look
exactly as it does today.

## 4. Measurement (report, do not gate)

The bulk off-arm cell recorded 348 s and $0.0436 per run with ~95 `edit` calls. Re-run **70 sessions of
off/v4-bulk with the journal on** and report wall time, tokens and $ against those numbers:

```bash
make build
bash test/evals/run.sh -n 70 -j 4 -l off-journal-bulk -c codemode-off v4-bulk
go run ./test/evals/evalstats -summary test/evals/results/off-journal-bulk.jsonl
```

Expectation: two to three fsyncs per mutating call, sub-millisecond each, lost in the noise. If it is
not noise, that is a finding for the release notes, not a reason to ship it quietly.

## 5. Order and gates

P6a → gates → commit. P6b → gates → measurement → commit. Both under the standing battery: build,
`gofmt -l .` empty, `go vet`, full `-race` suite, `TestSchemasFrozen`, `TestOffPromptIsByteIdentical`,
three count pins, the ACP rehearsal (seventeen legs after P6a), SPECS + self-knowledge mirrors
byte-identical, `GOOS=windows`/`darwin` cross-builds.

## 6. PR gate

Unchanged and blocking: before any PR, ask the operator about native Windows verification of the file
locks (see the v5 plan §11).
