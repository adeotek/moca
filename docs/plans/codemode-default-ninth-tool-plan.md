# Plan: Promote `codemode` to the 9th Default Frozen Tool (Revision 5)

- **Status:** Revised draft (2026-12-21) — revision 5; supersedes revisions 1–4 of this file. The
  former evaluation plan was removed on 2026-12-21. Pending operator approval to start Phase 1 and,
  separately, to approve Phase 2 spend.
- **Created:** 2026-12-21
- **Normative references:** [SPECS.md](../specs/SPECS.md), [codemode.md](../specs/codemode.md), [MIXED-RESULT.md](../../test/evals/codemode-campaign/MIXED-RESULT.md)
- **Revision 5 fixes (second audit pass):** adds the `analyze_mixed.py --include-smoke` /
  failure-class/limit-rate extension the §6.2 smoke gate needs (the analyzer currently skips smoke
  labels and prints no failure rate); updates the stale `on`-mode prompt (`system-prompt-codemode.md`
  `1-16` → `1-64`, `400` → `2000` lines) and the old `1-16 serially` test clause in Phase 1; pins
  Tier-2 `expectedUSD` and exact config-model matching; replaces the remaining either/or hedges
  with decisions (campaign configs stay in place as frozen fixtures, `test/evals/acpc` keeps its
  driver + off-only legs, `ParseCodemodeEnvelope`/`LatestCodemodeToggle` are deleted, tuigate
  keeps the ordinary legs); notes `planAllows`/`planWriteRefusal` already live in `plan.go`; adds
  the missing cross-build targets and the analyzer selftest to Phase 4. All revision 3–4 fixes
  remain in force.

## 1. Objective & Product Decision

`codemode` is kept **only** if it works cleanly out of the box as the **9th default frozen tool**
(no opt-in config flag, no `/codemode` toggle, no `--codemode` flag, no exclusive `mode: "on"`
surface, no `live` lane).

Decision flow (predeclared):

- **Phase 1** fixes the guest API, caps, description and routing while `off` and `mixed` still
  coexist in the same binary.
- **Phase 2** runs one final predeclared binary gate on Tier 1 (`mixed-r2`, `n = 98/arm` where it
  matters, one look, no top-ups, no reruns). **Tier-1 PASS → Phase 3A** (promote + delete obsolete
  machinery). **Tier-1 FAIL → Phase 3B** (remove `codemode` completely, keeping the journal).
  The operator may waive Phase 2 only in writing; then Phase 3A runs directly on Phase 1.
- **Tier 2** (optional frontier model) is exploratory and **never gating**: it can neither pass a
  failed Tier 1 nor fail a passed Tier 1.
- **Phase 4** runs the full standing verification battery in either branch.

## 2. Evidence Base (Corrected)

`mixed-r1` (predeclared, one look; 380/380 sessions, 361 passes, $3.5887 of $10; 14/14 instrument
smokes at $0.0451): arms `off` vs `mixed`, only `codemode.mode` differs.

| measurement | value |
|---|---|
| solves | `v4-bulk` off 70/70 → mixed **65/70** (−5; Fisher p≈0.06); `v4-triage` 70/70 → 70/70; everyday 42/50 → 44/50 (entirely `vague` 2→4, Fisher p≈0.63 — noise; the other four identical 10/10) |
| self-selection | solved bulk 59/65 = **90.8 %** used `codemode`; **64/70 runs** used it (all 5 failed runs too); solved triage 6/70 = 8.6 % (direct-only 64/70 = **91.4 %**); everyday 0/44 = 0 % |
| bulk economics | tokens/solved **0.77 [0.67, 0.89]** (Hi 0.89, unpinned: need 78 vs 70); cost/run $0.0292 off → $0.0143 on the 64 codemode-using runs (**−51 %**), $0.0134 all-mixed (**−54 %**); mean 150 s → 83 s (**−45 %**) |
| triage | tokens/solved **1.13 [1.01, 1.28]** (Point > 1.05); direct-only 64 runs 48,293 tok/run vs off 48,124 (**+0.35 %**), cost/run $0.002474 vs $0.002497 (−0.9 %); the 6 codemode-using runs average 120,560 tok and account for 433,602 of the 445,429-token delta (**97 %**) |
| mechanism | 59/65 solved bulk runs (90.8 %) have a confirmed multi-target commit followed by `verify.py`; 720 codemode calls total |
| codemode failures | 192 of 720: **77 `limit`** (73 "more than 64 host calls", 4 "batch of 16 would need 16 more … left"), **51 `invalid_args`** (27 `tools.read` string, 10 `tools.ls` string, 10 `batchRead {paths}`, 4 other), **45 `syntax`** (22 `JSON.parse` at line 400/401 from the 400-line default), **19 `script`** |
| bulk misses | all 5 failed `v4-bulk` runs ran `verify.py` and their programs predominantly rebuild files with `lines.map(...).join('\n')`; the byte-for-byte oracle failed. The oracle diff itself is not archived — Phase 1 must reproduce the byte loss in a fixture/unit test, and Phase 2 smoke must show the mixed `v4-bulk` row passing the oracle |
| prior v4 `on` | bulk 0.74 [0.66, 0.83] (pinned), cost $3.05→$1.91, solves 70→69; triage 1.25 [1.14, 1.38] (established), solves 96/98→95/98; pooled passes 166→164 |

**Why the Phase 2 gate failed:** clause 1 (`Hi 0.89 ≥ 0.85` and unpinned at n=70) and clause 2
(Point 1.13 > 1.05) failed; everyday parity, mechanism and zero vetoes passed. The findings:
self-selection works (the model routes bulk to `codemode` and small work away); the fixed
ninth-tool surface pays a small fixed tax (triage +0.35 % for direct-only runs); bulk's point saving
was real but unpinned, and the fixed guest API/caps cost 5 solves and many failed calls.

**What Phase 1 targets (all measurable):**

1. the 5 bulk misses (exact `content` preserving trailing newlines + 2000-line default window so
   JSON/YAML no longer cuts at 400);
2. the 77 call-cap failures and the 32-target stage cap (raise host-call and batch/stage bounds);
3. the 51 `invalid_args` failures (put exact parameter shapes and returns in the description);
4. the 6 triage codemode runs (narrow routing wording to bulk/repetitive file edits, removing
   "cross-file filtering/aggregation").

If they work, the solve floor rises (more solves lowers tokens/solved), failed-call token waste
drops, and triage's 6-run excess disappears. Phase 2 is sized to pin that result, not to hope for it.

## 3. Decision Rules (Predeclared)

### Phase 2 Tier-1 gate — all five clauses required

| # | clause | threshold at n=98/arm (Tier 1) |
|---|---|---|
| 1 | bulk saving preserved | `v4-bulk` tokens/solved 95 % CI **`Hi < 0.85` and pinned** (`need n ≤ 98`, shown as ✓); off ≥ 88/98 and mixed ≥ 88/98 solves (the 63/70 ≈ 90 % floor scaled) |
| 2 | triage penalty eliminated | `v4-triage` tokens/solved **`Point ≤ 1.05`**; off ≥ 88/98 and mixed ≥ 88/98 solves; **≥ 70 %** of solved mixed triage runs direct-only (zero codemode calls) |
| 3 | everyday corpus parity | everyday aggregate tokens/solved **`Hi ≤ 1.05`**; mixed passes ≥ off passes − 1 (50/arm; the aggregate leans on `vague` — caveat stays) |
| 4 | mechanism genuinely used | solved mixed bulk runs: **≥ 50 %** used `codemode`; **≥ 1** solved run has a confirmed multi-target commit followed by `verify.py` |
| 5 | zero vetoes | zero authority, integrity, private-data-projection, key-leak or off-identity regressions; 0 leak-scan hits, no quarantines; off transcripts declare the 8-tool off surface and make no codemode call, mixed transcripts carry `mixed-stage-surface/1` |

`evalstats`' own `Verdict:` line is reported alongside but never replaces the clause table. One
interpretation, no post-hoc filters. **Tier-1 all five → PASS → Phase 3A / any fail → FAIL → Phase
3B.** No further codemode campaign without a new approved plan.

`pinned` means exactly that `evalstats -compare -iters 2000 -seed 1` shows the `need n` check (✓)
at the measured `n`; at 98/arm a repeat of the 0.77 effect (need 78) pins with margin. If it does
not pin, the clause fails like any other.

### Tier 2 — exploratory, non-gating

Operator may name one frontier model and a separate USD ceiling before approving the manifest.
Runs: `v4-bulk` 20/arm, `v4-triage` 20/arm, everyday 5 scenarios × 5/arm (65/arm, 130 sessions). It
reports point estimates + CIs only; **it is never a gate and never changes the Tier-1 verdict** (a
Tier-1 PASS ships Phase 3A even if Tier 2 looks bad; a Tier-1 FAIL stops even if Tier 2 looks
good). If no frontier model/ceiling is named, Tier 2 is skipped without affecting the gate.

### Operator waive

Phase 2 is skipped **only** by an explicit operator waiver recorded in the Decision Log; then Phase
3A runs directly on Phase 1. Tier 2 is always optional and non-gating.

## 4. Critical Invariants

### MUST STAY (both branches unless stated)

1. **Always-on changeset journal** — `internal/session/journal.go` (including `BeginLive`,
   `EffectIntent`, `EffectOutcome`, reconciliation/retirement) and the direct-tool journal wiring.
   Verified: direct `shell` uses them (`internal/tools/shell.go:175-187`) and MCP does
   (`internal/mcp/tool.go:211-223`); `internal/tools/journal.go` is the interface. Keep these in
   both branches.
2. **Windows containment and locking** — `internal/tools/shell_contain_windows.go`,
   `internal/session/lock_windows.go`, `internal/flock/`, and their tests.
3. **Checked-in QuickJS-NG Wasm reactor** — `internal/codemode/reactor/qjs-moca-reactor.wasm`
   (unchanged in Phase 1 and Phase 3A; deleted with the feature in Phase 3B).
4. **Interactive receipts** — TUI display capture / `codemode_item.go` / pager / replay and the ACP
   receipt card stay in Phase 3A (tolerant of historical envelopes with `effects[]`). Phase 3B
   removes codemode-specific UI and tests; historical sessions remain readable as generic tool rows.
5. **Admission barrier (`Env.Interrupt`)** — after Phase 3A it is always wired; only `codemode` and
   the stage lane read it. The outer-batch rule is decided in Step 3A.5 (unconditional barrier).
6. **Legacy resume safety**
   - Keep `session.RawHeaderCodemodeKeys` donor-key refusal. Verified donor keys are `codemode`,
     `codemodeNetwork`, `codemodeExposure`, `codemodeEdits` (none is the surface key), so donor
     refusal does not conflict with accepting a legacy surface string.
   - Keep decode tolerance for `codemodeSurface` and the legacy `TypeCodemodeToggle` entry
     (metadata only; new builds never write it).
   - Resume policies by branch (below). Every refusal message names the remedy and writes nothing
     into the file.
7. **No commits without explicit user approval**; doc/test-count pins updated in the same commit.

### Legacy resume policy

| stored `codemodeSurface` | Phase 3A (promoted, 9-tool default) | Phase 3B (abort, 8-tool default) |
|---|---|---|
| `""` (absent; pre-upgrade off, interim default, 3C toggled) | **accept** (stored prompt reused verbatim; 9 tools declared) | **accept** (8 tools; pre-upgrade off sessions) |
| `"mixed-stage-surface/1"` | **accept** (stored prompt reused; 9 tools; old API wording tolerated) | **refuse** (stored prompt promised codemode; feature removed) |
| `"exclusive-surface/1"` | **refuse** (exclusive mode retired; message names the remedy) | **refuse** |
| unknown surface | **refuse** (unknown revision) | **refuse** |
| donor keys in raw header | **refuse** (raw check first) | **refuse** |

Notes (documented in SPECS §2/§8 and `codemode.md`):

- `""` deliberately conflates pre-upgrade 8-tool off sessions and the new 9-tool default sessions.
  Resume reuses the stored prompt verbatim; an old prompt gains the ninth tool and its description
  (3C's design proved tool-description routing is the boundary). Add a resume test pinning this.
- `"mixed-stage-surface/1"` sessions keep their old stored mixed prompt (old routing wording); in
  Phase 3A the tool's new description and caps still apply. Pin a resume test.
- A session refused above is not modified and its crash journal is not reconciled; the message
  tells the user to resume with the build that wrote it or start a new session. Document this.
- `TypeCodemodeToggle` stays decodable forever (metadata); no writer remains; nothing reads it.
- Header schema: new sessions never write `codemodeSurface`; the `session.Header` field stays
  decode-only for legacy files, and the journal's informational `surface` record is empty for new
  sessions.

### Breaking changes to record in CHANGELOG

- `codemode` becomes a built-in default tool (Phase 3A) with a new frozen schema/prompt; every
  session's request prefix changes (one prompt-cache reset) and `tools.Builtins()` gains a 9th
  entry.
- `codemode.mode` config key removed (strict decode rejects it with an upgrade hint).
- `/codemode` and `--codemode` removed; plan-mode/execute prompt wording no longer chooses a
  codemode variant.
- `exclusive-surface/1` sessions refuse resume; `mixed-stage-surface/1` accept (3A) / refuse (3B).
- Phase 1 ABI/description/caps change (additive `content`, default 2000 lines, 256/64/128 bounds,
  700-byte description) is also a prompt/description cache change for `mixed` (and through the
  shared guest API for `on`).

## 5. Phase 1 — Fix the Guest API, Caps and Routing (off + mixed coexist)

Execute Steps 1.1 → 1.4. Commit in reviewable changes with docs and counts updated in every commit
(SPECS §16: no behavior change lands without its normative text).

### Step 1.1 — Exact `content` + 2000-line default window in `tools.read`

**Files:** `internal/codemode/local.go`, `internal/codemode/local_test.go`,
`internal/codemode/abi.json`, `docs/specs/codemode.md`, `docs/specs/SPECS.md` (§4 guest API),
mirrors.

1. `internal/codemode/local.go`:
   - `readDefaultLines = 2000` (was 400; matches `readMaxLines = 2000`, still bounded by
     `readMaxBytes = 50_000`).
   - Add `Content string` (`json:"content"`) to `ReadRecord`: the exact bytes of the returned
     window when no row is clipped; otherwise the clipped rows including their markers; an empty
     file returns `""`.
   - Change `readLine` to also return the line ending (`"\r\n"`, `"\n"`, or `""` at EOF without a
     trailing newline) so `readWindow` accumulates `Content`: original line endings, trailing
     newline presence/absence, and line order are preserved; `Lines[i].Text` keeps today's
     `\r`-stripped text. Accumulate only returned window rows (offset/limit). Clipped rows append
     the clipped text + ending as today's marker.
   - `ReadImage` inherits `Content` through `readWindow`.
   - Budget note: `readMaxBytes` stays 50 000 (row-text budget), but the serialized record now
     carries both `lines` and `content`, and `encoding/json` escapes control/HTML characters at up
     to 6 bytes per input byte. A 50 KiB adversarial file can therefore exceed
     `limits.response_bytes = 327680` if the page is chosen on unescaped text alone. Add an
     **encoded-reply budget** in `readWindow`: track each admitted row's worst-case serialized cost
     for both its `lines` entry and its `content` bytes (conservative escaped-size bound, ≤6× raw
     plus row/envelope overhead), and stop the page at a row boundary before the record could
     exceed a hard cap below `TheABI.Limits.ResponseBytes` (leave reply-envelope headroom; e.g.
     stop at ≤300 KiB, ≥20 KiB under 327,680 B). When that
     budget stops the page, set `Complete:false` with a reason naming the JSON-escaped budget and
     `use offset=...`. `mustJSON(rec)` must then always fit, so the host's typed `limit` refusal is
     never reached for a valid read.
2. `abi.json`: `tools.read` `limit` doc → "max lines to return (default 2000, max 2000)";
   `returns` includes `content`; example shows `r.content`.
3. `local_test.go`:
   - file ending `\n` → `Content` ends `\n`; no trailing `\n` → none added;
   - `\r\n` preserved in `Content`, stripped in `Lines[i].Text`;
   - 600-line (<50 KiB) file with `{path}` → `complete:true`, 600 lines and exact `Content`;
   - `ReadImage` overlay returns matching `Content`;
   - file over `readMaxBytes` → `complete:false` + `Reasons`;
   - update the stale "400-line default" comment at `local_test.go:42` to the 2000-line default;
   - an adversarial 50 KiB file of JSON-escaping bytes (e.g. control characters and `<`) returns a
     valid record whose `json.Marshal` length is smaller than `TheABI.Limits.ResponseBytes`
     (`327680`) with `complete:false` and the JSON-escaped-budget reason — and through the host
     yields a value, not a `limit` error; a normal ~50 KiB file also still fits;
   - **regression fixture** for the `mixed-r1` failure: a program that joins `lines` without a
     trailing newline fails a byte comparison, and `r.content` passes it.

### Step 1.2 — Raise host-call, batch and stage bounds

**Files:** `internal/codemode/engine.go`, `prelude.go`, `abi.json`, `host.go` (its `handleBatch`
comment says 1–16), tests; `internal/tools/stage.go`, `stage_test.go`;
`docs/specs/codemode.md`, `docs/specs/SPECS.md`, mirrors.

- `DefaultMaxCalls = 256` (was 64), `MaxMaxCalls = 512` (was 256).
- `prelude.go maxBatch = 64` (was 16); `abi.json` `tools.batchRead` docs 1–64 (still bounded by
  `response_bytes = 327680` and `MaxInspectBytes`).
- `internal/tools/stage.go`: `maxStageTargets = 128` (was 32), `maxStageEditSum = 1 << 20`
  (was 256 KiB), `maxStageRetained = 8 << 20` (was 2 MiB). Keep `maxStageFile = 512 KiB`,
  `maxStageEdit = 32 KiB`, `maxStageContent = 64 KiB`, `request_bytes = 65536`.
- Document the interaction: 128 targets is a count cap; `maxStageRetained` (8 MiB) and
  `maxStageEditSum` (1 MiB) bound image bytes first for large files. Likewise, `maxBatch = 64` is a
  count cap bounded by `TheABI.Limits.ResponseBytes` (`327680` bytes) across the whole batch reply
  (`handleBatch` in `internal/codemode/host.go` stops cleanly with `not_started` items when the
  reply budget fills). Add:
  - a 97-file small-file fixture proving one program can stage the batch within the new bounds,
    plus a failure test for a >8 MiB retained batch;
  - a 64-element `batchRead` test of small files succeeding completely, plus an oversized
    `batchRead` test confirming `handleBatch` reports `not_started` cleanly instead of overflowing
    the 320 KiB reply frame.
- Update every test/comment asserting old values (64, 16, 32, 256 KiB, 2 MiB), including
  `handleBatch`'s "1–16" comment in `internal/codemode/host.go`.

### Step 1.3 — Restore argument shapes + caps in the description; narrow routing

**Files:** `internal/tools/codemode.go`, `internal/tools/codemode_spec_test.go`,
`internal/agent/system-prompt-mixed.md`, `internal/agent/system-prompt-codemode.md` (on-mode prompt:
`1-16 local calls` → `1-64`, `pages 400 lines` → `pages 2000 lines`),
`internal/agent/codemode_test.go`,
`test/evals/acpc/acprehearsal_test.go` (its mixed-description cap assertion at ~line 780 must move
512 → 700 **in this step**, or Step 1.4's ACPC gate fails), docs/mirrors.

1. `codemodeMixedDescription`, cap **≤ 700 UTF-8 bytes** (510 today; a 618-byte candidate exists):
   - Routing: bulk/repetitive **file edits across >5 files only**; direct tools for small edits,
     read-only lookups/searches, `shell`, `web`, `mcp` (remove "cross-file filtering/aggregation").
   - Exact object-argument shapes and return hints:
     `tools.read({path,offset?,limit?})→{content,lines,complete}` (use `r.content` for exact
     trailing newlines); `tools.search({pattern,path?,glob?,files_only?})`;
     `tools.ls({path?,hidden?})`; `tools.batchRead({requests:[{tool,args}]})` 1–64;
     `tools.stageWrite({path,content})`; `tools.stageEdit({path,old_string,new_string,replace_all?})`;
     `text()`, `log()`.
   - Sync/caps: `Await every host call serially (never Promise.all); max 256 calls and 128 staged
     files per program. Files land only after a successful return; >1 target asks once, applies in
     order, no cross-file rollback.`
2. `system-prompt-mixed.md`: keep the routing block ≤5 lines and cut it to: direct tools for all
   read-only lookups/searches, small edits (1–5 files), commands, web, MCP; `codemode` only for
   bulk/repetitive **file edits across >5 files**; inside it use named-field objects and `r.content`;
   await serially; caps 256/128; multi-target approval/rollback rule as today.
3. `TestMixedCodemodeSpecFrozen` pins the new literal and ≤700 cap, including clauses `{path`,
   `{requests`, `256`, `128`, `content`, `never Promise.all`; replace its old `1-16 serially`
   clause assertion (`codemode_spec_test.go:190`) with the new 64-entry batch clause. Update
   `mode: "on"`'s `codemodeDescription` and `TestCodemodeSpecFrozen` only for the `1-16 serially` →
   `1-64 serially` bound change (same 765-byte length, ≤ 768 cap) so `mode: "on"` does not
   contradict `abi.json` during Phases 1–2; update `system-prompt-codemode.md` for the same two
   stale limits.
4. Update SPECS §4/§10's description/bounds text and `codemode.md`'s guest API/bounds tables (incl.
   the `1–16` batch rows) in this same change.

### Step 1.4 — Phase 1 gates and pins

```bash
export PATH="$(mise where go)/bin:$PATH"
make fmt && make vet && make build && make test
go test -tags counts ./cmd/moca -run 'TestSpecsTestCount|TestSpecsPackageCount|TestAgentsGoFileCount' -count=1 -v
bash test/evals/acpc/run.sh && bash test/tuigate/run.sh && bash test/skillgate/run.sh
cmp docs/specs/SPECS.md internal/skills/builtin/self-knowledge/references/specs.md
```

- Update SPECS §15's `=== RUN` count in the same commit as every test add/remove (counts tag).
- If any Go file is added/removed, update AGENTS.md's count in the same commit.
- Fix any ACPC/tuigate fixtures that pin old descriptions here; they run against the new
  description.

## 6. Phase 2 — `mixed-r2` Gate

### 6.1 Manifest & predeclaration

Create `test/evals/codemode-campaign/manifest-mixed-r2.json` (`unapproved-for-spend` until smoke +
operator approval):

- `tag: "mixed-r2"`; status `unapproved-for-spend` → `approved-for-spend` (matching `validate.py`
  and `manifest.json`) only after smoke acceptance and operator approval; model
  `opencode-go/deepseek-v4.1-flash`; Option I ACP driver; arms `off` then `mixed` (same binaries;
  `config.codemode-{off,mixed}.jsonc` still valid in Phase 1–2).
- **Tier 1 sessions:** `v4-bulk` **98/arm**, `v4-triage` **98/arm**, everyday 5 scenarios ×
  10/arm (50/arm) = **246/arm, 492 funded sessions**.
  Cost basis at r1 rates: bulk ~$4.17, triage ~$0.52, everyday ~$0.23 → **expected ≈ $4.9–5.5**
  (fixes can only lower mixed bulk/triage; set `expectedUSD` 5.0); **ceiling $10**; smokes excluded;
  one look, no top-ups, no replacements, no reruns, verdict published regardless.
- **Tier 2 (optional, non-gating):** implement as the existing `tier2Pilot` block used by
  `manifest-mixed.json`: `{status: "pending-operator-model-choice" | "approved-for-spend", model:
  null until the operator names one, arms: [{id: "off", config:
  "test/evals/config.codemode-off-frontier.jsonc"}, {id: "mixed", config:
  "test/evals/config.codemode-mixed-frontier.jsonc"}], sessionsPerArm: {"v4-bulk": 20,
  "v4-triage": 20, "everydayPerScenario": 5}, plannedSessions: 130, expectedUSD: null until set,
  ceilingUSD: null until set, tag: "mixed-r2-tier2", note: "..."}`. The two frontier arm configs
  (identical to the Tier-1 arm configs except the model, keeping `codemode.mode` off/mixed) must
  exist before `tier2Pilot.status` flips; approving Tier 2 records the model, numeric `expectedUSD`
  and `ceilingUSD`, and the approval note. Report points/CIs only; never part of the gate.
- **Runner update (`test/evals/codemode-campaign/run.sh`):** add `--tier 1|2` (default 1) and stop
  hardcoding the arm config path/model guard (~lines 62–65 build `config.codemode-$arm.jsonc` and
  grep `opencode-go/deepseek-v4.1-flash`). Read the selected tier's block (`design` + top-level
  `model`/`status` for Tier 1, `tier2Pilot` for Tier 2); take the selected arm's `config` path,
  derive the `-c` variant from its basename (`config.codemode-*-frontier.jsonc` →
  `codemode-*-frontier`), parse that config and assert its `model` field equals the tier's `model`
  exactly, pass `-c "$variant"` and `-m "$model"` to `test/evals/run.sh`, and take the ledger
  `expected`/`ceiling`/`tag` from the selected tier (`mixed-r2` or `mixed-r2-tier2`). Tier 2 billed
  runs require `tier2Pilot.status == "approved-for-spend"` with numeric `expectedUSD` and
  `ceilingUSD`; extend `sessions_for` for the Tier-2 `sessionsPerArm` map (`everydayPerScenario`);
  keep legacy fallbacks for manifests without an arm table. Run `shellcheck` on `run.sh`.
- `validate.py` gains `--manifest <path>` (default `manifest.json` kept) to validate the r2 file's
  shape: `unapproved-for-spend` / `approved-for-spend` status transition + approval note, tag,
  `transport.chosen == "I"`, plannedSessions = 492, ceiling $10, `expectedUSD` 5.0 < ceiling, the
  five clause thresholds above, Tier-2 non-gating flag, referenced configs/fixtures/oracle paths
  exist, and one-look/no-topup fields. It also validates `tier2Pilot` (130 sessions, n 20/20/
  everyday 5, non-gating; frontier configs exist once a model is named; `model`, `expectedUSD` and
  `ceilingUSD` set once approved, null only while pending). A self-test checks the validator
  rejects a changed threshold.
- `analyze_mixed.py`: add `--include-smoke` (default unchanged: smoke labels skipped) so the §6.2
  smoke gate can read the 14 smoke rows; extend each codemode result's classification with the
  failure `class` (count `limit` separately from `failed`/`refused`/`stopped`) and print
  `failed / calls` beside the counts; allow `-smoke` label parsing under the flag; selftest it.
- Update campaign `README.md`; do not touch `MIXED-RESULT.md` (historical).

### 6.2 Smoke acceptance (pre-spend; not a "look")

Run the 14 `--smoke` sessions (all 7 scenarios × 2 arms) first; approve the funded run only if:

- 14/14 sessions exit 0, rows recorded with `smoke:true`;
- the mixed `v4-bulk` smoke row is `pass:true` (byte-exact oracle and `verify.py` pass), calls
  `codemode`, and records ≥1 confirmed multi-target commit; if its transcript reconstructed files
  with `lines.map(...).join("\n")` instead of using `r.content`, treat the smoke as failed (the
  new content path must be the one exercised);
- `analyze_mixed.py --tag mixed-r2 --include-smoke` reports `runs: 14`, codemode call failure rate
  **< 10 %** (`failed / calls`), **0 `limit`-class failures**, and ≥1 solved mixed bulk run with a
  multi-target commit;
- smoke spend is recorded under the tag and excluded from the $10 funded ceiling.

A failed smoke is an instrument defect, not a funded result: fix it, re-smoke, then freeze the
manifest; no funded session starts until the operator approves `approved-for-spend`.

### 6.3 Run, record, decide

- Run off, then mixed; same runner/transport as `mixed-r1`. Archive
  `records/mixed-r2-{off,mixed}.jsonl`, the everyday subset rows, `mixed-r2-ledger.jsonl`, and the
  snapshot read-outs (`mixed-r2-compare.txt`, `mixed-r2-compare-everyday.txt`,
  `mixed-r2-analysis.txt`, `mixed-r2-verify.txt`); write `MIXED-R2-RESULT.md` with the same
  structure as `MIXED-RESULT.md` (completeness/spend, per-scenario table + everyday aggregate,
  verdict line, mechanism/self-selection/churn, clause disposition, reproduce commands).
- Decision: Tier 1 all five clauses → **Phase 3A**; any fails → **Phase 3B**; no re-run, no
  re-interpretation; `evalstats` verdict line is reported as an alarm only.
- Tier 2, if run, is recorded under its own heading and never alters the Tier-1 verdict.

## 7. Phase 3A — Promote `codemode` to 9th Default Tool (PASS branch)

Execute Steps 3A.1 → 3A.8 in order; after each step compile and run its package tests. No new
`codemode.mode`/toggle machinery survives.

### Step 3A.1 — Strip live capabilities from `internal/codemode/`

**Files:** `internal/codemode/abi.json`, `prelude.js`, `abi_test.go`, `fixture_test.go`.

- Remove the 6 live entries from `abi.json`'s `"guest"`: `tools.shell`, `tools.mcp.call`,
  `tools.mcp.search`, `tools.mcp.describe`, `tools.web.fetch`, `tools.web.search`. `abi.json.guest`
  then holds exactly **six tool methods**: `tools.read`, `tools.search`, `tools.ls`,
  `tools.batchRead`, `tools.stageWrite`, `tools.stageEdit`. (`text`, `log`, `searchTools`,
  `describeTool` are prelude JS helpers, **not** `abi.json.guest` entries — do not add them.)
- Update `TestGuestSurfaceIsPinned` to the six; update prelude comments/messages that mention
  removed tools; remove the corresponding tests.
- Confirm `git diff internal/codemode/reactor/` is empty.

### Step 3A.2 — Make `codemode` the 9th builtin; delete the live lane in `internal/tools/`

**Files:** `internal/tools/builtins.go`, `codemode.go`, `codemode_display.go`,
`codemode_receipt.go`, `tool.go`, tests, `testdata/schemas.golden.json`, `offidentity_test.go`,
`codemode_spec_test.go`; **delete** `internal/tools/codemode_mcpindex_test.go` and scan for other
live-only tests (`rg 'newLiveLane|lane.*live|tools\.mcp\.|tools\.shell|refuseShell|recordMCPAnswer'`).

1. `Builtins()` returns nine frozen tools in exact order: `read, write, edit, shell, search, ls,
   web, mcp, codemode` (`codemodeTool{}` last). Update `testdata/schemas.golden.json` to the nine
   specs; rewrite `TestBuiltinsAreTheOffSurface` → `TestBuiltinsAreTheDefaultNine`
   (`internal/tools/offidentity_test.go`); fix every assertion/comment that hardcodes 8 builtins
   or old counts.
2. `codemode.go`: collapse `codemodeTool` (no `stageOnly`); delete `CodemodeSurface`,
   `MixedSurface`, `StageOnlyCodemode`, the old `codemodeDescription`/`codemodeSchema`; keep the
   Phase 1 stage-only description/schema as the one `codemodeDescription`/`codemodeSchema`; delete
   `liveLane`, `newLiveLane`, live shell/MCP/web methods, live dispatcher cases and the `live.lane ==
   "live"` ask wrapper. `Run` strictly decodes `{program, timeout_ms?}`, always runs the stage
   lane; unknown frame names name only the six stage-only methods. Keep `CodemodeDisplay`,
   `CodemodeEnvelope`/`ParseCodemodeEnvelope`, display fixtures and tolerant replay of old
   envelopes with `effects[]`; remove dead live-only display helpers.
3. Remove `Env.MCP` from `tool.go` and its assignment in `internal/agent/start.go` (~line 568; only
   the live lane used it; `rg '\.MCP\b'` confirms).
4. Remove `Registry.Unregister` (only `Agent.SetCodemode` used it; `rg Unregister internal/`
   confirms) unless a remaining caller exists.
5. Tests: delete/replace the old surface/live tests (`TestCodemodeSurfaceIsTheTwoToolPair`,
   `TestMixedSurfaceHasNineToolsInOrder`, `TestStageOnlyCodemodeIsTheMixedNinth`,
   `TestRegistryUnregisterRestoresTheOffSurface`, `TestCodemodeShellPausesActiveClock`, MCP index,
   `TestMixedCodemodeRefusesLaneAndLiveCapabilities` → new stage-only refusal/schema tests); keep
   `TestCodemodeSpecFrozen` pinned to the 9th tool's ≤700 B description and lane-less schema, plus
   stage execution tests (`read`/`batchRead`/`stageWrite`/`stageEdit`, refusal of `lane`, unknown
   `tools.shell`/`mcp`/`web`).

### Step 3A.3 — Remove `codemode.mode` from `internal/config/`

**Files:** delete `internal/config/codemode.go`, `codemode_test.go`, `project_codemode.go` (and
its tests); edit `config.go`, `project.go`, `internal/config/sample.jsonc`, config tests.

- Remove `Codemode`/validation from `Config`; remove the commented `codemode` block from
  `internal/config/sample.jsonc` (lines 157–163; `internal/config/testdata/example.jsonc` already
  has no `codemode` key and stays untouched); update project-config rejection handling.
- Add a **friendly strict-decode hint** for an unknown `"codemode"` key (user and project decode
  paths): `codemode is now a built-in default tool; remove the "codemode" block from the config`;
  pin it in a unit test. Other unknown fields stay strict.
- Verify `rg 'CodemodeConfig|CodemodeMode|CodemodeOff|CodemodeOn|CodemodeMixed' internal cmd` is
  empty.

### Step 3A.4 — One default prompt; retire the variants and raise the prompt budget

**Files:** `internal/agent/system-prompt.md`, delete `system-prompt-codemode.md` and
`system-prompt-mixed.md`, `prompt.go`, `prompt_test.go`, `internal/agent/testdata/*.golden`,
`docs/specs/SPECS.md` §14, mirrors.

- Merge the Phase 1 routing block (from `system-prompt-mixed.md`) directly into `system-prompt.md`
  under `# Tools`.
- Delete the two variant templates and `PromptInput.CodemodeMode`; always render the one template +
  sections + env tail.
- **Prompt budget (intentional, measured):** the merge makes the template 45 lines / ~6 650 B and
  the built empty-input prompt **53 newlines / ~6 968 B**, which breaches the current
  `TestBuildSystemPromptLineBudget` ceilings (51 / 6 200). Raise the ceilings to **54 lines /
  7 050 bytes** (one line + a short line of headroom, the test's own rule), record the measured
  reason in the test comment, and update SPECS §14's budget text to match. Re-measure the final
  wording and pin the actual built numbers in the test.
- Tests: replace `TestOffPromptIsByteIdentical` + `system-prompt-off.golden` with a pinned default
  prompt golden (`system-prompt-default.golden`, captured from the new default builder); delete
  `TestCodemodePromptIsItsOwnVariant`, `TestMixedPromptIsItsOwnVariant`; update
  `TestPromptTemplateSlots` (no variant list) and any 3-template tests; keep `SplitSystemPrompt`
  tests.

### Step 3A.5 — Agent lifecycle, resume and journal — decisions fixed

**Files:** `internal/agent/{codemode.go,agent.go,start.go,resume.go,changeset_journal.go,execplan.go,plan.go,goal.go}`
and tests; `internal/session/{entry.go,writer.go,writer_test.go}` and tests.

Delete `Codemode()`, `SetCodemode()`, `hasCodemode()`, `expectedSurface`, `modeForSurface`,
`a.codemode`, `a.codemodeMode`, `a.codemodeToggle`, `StartOptions.Codemode`. Keep only the legacy
surface constants (`legacyExclusiveSurface = "exclusive-surface/1"`,
`legacyMixedSurface = "mixed-stage-surface/1"`).

Decided behaviours:

1. **Prompt selectors removed:** `execPrompt`, `planNudgeText` and `planExtra` always use the
   **direct-tool wording** (`edit` tool / plain plan envelope); delete the codemode variants
   (`planNudgeCodemode`, `planEnvelopeCodemode`, the `codemode` bool arguments). Routing for bulk
   is the prompt's general routing block, not a plan-mode special case. Plan mode still refuses
   multi-file stages (`internal/tools/stage.go:730,1117`) and permits only `docs/plans` writes in
   plan runs; pin that with a plan-mode + 9-tool test.
2. **Env.Interrupt always wired:** `New` sets `Env.Interrupt = a.interrupt` whenever `Env != nil`
   (only `codemode`/stage read it).
3. **Outer-batch admission barrier is unconditional:** remove the `hasCodemode()` guard around
   `if cause := a.interrupt(); ...` in the outer sibling loop — the default surface adopts the old
   mixed semantics: a queued steering message skips every later sibling in the turn with one
   factual interrupted result. In `internal/agent/steer_barrier_test.go`,
   `TestOffSteerSchedulingIsUnchanged` already pins the barrier-before-`ToolStart` rule (its single
   call still runs when steering fires at its own `ToolStart`), so keep that assertion and rename
   it if it now pins the default; add a multi-sibling direct-batch test for the post-steer skip and
   update any other off-mode steering tests that expected later direct siblings to finish. Add the
   direct-only and codemode batch steering tests.
4. **`resultWithJournal` sync rule:** fsync when `j != nil || call.Name == "codemode"` (direct
   read-only tool results stay unsynced; journaled direct calls and all codemode results sync).
   **`abort` repair entries are always fsynced** (`appendEntry(p.Result, true)`). Pin both with
   tests; update any off-mode expectations.
5. **`changeset_journal.go`:** `codemodeCall := call.Name == "codemode"`; keep all journal
   plumbing (`toolsJournal`, `BeginLive`, `EffectIntent`, `EffectOutcome`) for direct shell/MCP and
   codemode stage batches.
6. **`start.go`:** build the registry from `tools.Builtins()` (9); always register the MCP proxy
   (`reg.Register(proxy)`) when servers exist; install self-managed skills whenever `st.smOn`;
   never set `CodemodeSurface` in the header. Do not probe journal ownership unconditionally at
   Start; rely on the lazy fail-closed ownership check in `openCallJournal` before the first
   mutation (document and test the refusal).
7. **`resume.go`:** implement the Phase 3A column of §4 exactly: accept `""` and
   `"mixed-stage-surface/1"`, refuse `"exclusive-surface/1"` and unknown surfaces, keep raw
   donor-key refusal, remove toggle restoration/conditional probes and delete
   `session.LatestCodemodeToggle` (no callers left; update `entry.go` and its tests;
   `session.TypeCodemodeToggle` stays decode-tolerant and in `preConversation` as legacy).
   `reconcileJournal` keeps running for accepted sessions. Tests: accept both, refuse bad classes,
   no repair bytes written on refusal, stored prompt reused, legacy toggle entries open cleanly.
8. **`session`:** header keeps the decode-only `CodemodeSurface` field; new headers omit it; add a
   test that a pre-upgrade `""` session and a `mixed-stage-surface/1` session resume as above. Keep
   `TestHeaderMarshalOmitsCodemodeKeys`. Adapt writer tests; keep the decode-tolerance assertion.

### Step 3A.6 — Remove `/codemode` TUI command and `--codemode` flag

**Files:** `cmd/moca/{cli.go,oneshot.go,tui.go,cli_test.go}`,
`internal/tui/{app.go,commands.go,commands_test.go}`,
`internal/skills/builtin/create-command/SKILL.md`.

- Remove `--codemode` from usage/flags/`Options`/`StartOptions` pass-throughs and its tests
  (`TestOneShotCodemodeFlagDeclaresTheNinthTool`, flag assertions, usage list word).
- Remove `"codemode"` from `BuiltinCommands`, `builtinHelp`, the `runCommand` case, `runCodemode`
  and the TUI command tests; remove it from the create-command reserved list (a test pins it).

### Step 3A.7 — ACP, TUI gate and ACPC rehearsal for the 9-tool default

**Files:** `internal/acp/*` tests, `test/tuigate/tuigate_test.go`, `test/evals/acpc/*`,
`test/evals/config.codemode-*.jsonc` (campaign fixtures).

- ACP tests: drop `Config.Codemode.Mode` fixtures; `TestPromptCodemodeReceiptAndReplay` runs on the
  default 9 tools with a stage-only call; keep at least one legacy `effects[]` replay test.
- `test/tuigate`: remove the codemode `mode:on` fixture/toggle; rewrite capture/nav legs to the
  default 9-tool surface using stage-only calls, direct `shell` for ordinary command rows; keep
  every negative control; update the ordinary leg (a default session making no codemode call).
- `test/evals/acpc`: remove `setCodemode*` and live-lane legs; keep/update the 9-tool legs
  (declaration + exact frozen ≤700 B description, read/return, stage/apply, rollback, 3-file batch
  allow/deny, journal resume, steer, direct edit + codemode, unknown `tools.shell` refusal, deny,
  out-of-scope, deadline, cleanup, v4 oracles). Update the leg count everywhere documented
  (codemode.md §Gates, AGENTS.md, SPECS §15).
- Campaign fixtures: keep `test/evals/config.codemode-{on,off,mixed}.jsonc` in place as frozen
  historical fixtures (post-Phase-3 builds reject `codemode.mode`; the frozen `manifest*.json` keep
  their existing config paths and stay immutable and not runnable). Update campaign `README.md` to
  say so. Switch `test/evals/codemode-campaign/run.sh --self-test` to an inline synthetic
  manifest/config fixture that does not need the removed codemode keys, and update any AGENTS/README
  references; `MIXED-RESULT.md` stays untouched (historical).

### Step 3A.8 — Normative docs, mirrors, counts and release note

**Files:** `docs/specs/SPECS.md`, `docs/specs/codemode.md`, `README.md`, `AGENTS.md`,
`docs/BENCHMARKS.md`, `CHANGELOG.md`,
`internal/skills/builtin/self-knowledge/references/{specs,readme,changelog}.md`, this plan.

- **SPECS**: §2 (surface/header contract: new default writes no `codemodeSurface`; legacy table),
  §3 (remove `--codemode`), §3.5 (remove `/codemode`), §4 (codemode as 9th built-in, no config key,
  stage-only API/content/2000 lines/700 B description, bounds 256/64/128/1 MiB/8 MiB, consent,
  journal), §8 (legacy `codemode_toggle` decode tolerance), §10 (nine frozen tools in order,
  golden schema, stage-only schema, routing), §14 (one prompt template + env tail, budget numbers
  54/7 050, cache), §15 (history milestone + test count).
- **codemode.md**: rewrite for the 9-tool default (status/scope, API table with `content`, bounds,
  multi-target, journal kept, receipts/history, resume policy); preserve v4/`mixed-r1` numbers as
  historical evidence; update gates leg counts; remove stale "no runtime toggle/process level"
  claims.
- **README**: remove experimental `codemode.mode`/`/codemode`/`--codemode`; rewrite the codemode
  section as the default ninth tool (bulk-only; measured numbers + caveat); update slash-command
  list, key tables, usage/config snippets, experimental callout.
- **AGENTS.md**: nine frozen tools (golden schema, description cap 700); retire the "off surface
  byte-identical" invariants and pin the new default invariants (9-tool order, default prompt
  golden, 54/7 050 budget); two prompt templates; acpc/tuigate leg counts; remove the
  `codemode.mode` experimental bullet; update the Go-file count after deletions.
- **docs/BENCHMARKS.md**: codemode section reflects the default ninth tool and measured record.
- **CHANGELOG**: Unreleased entry for the §4 breaking/behaviour changes (default ninth tool,
  config key removal + hint, `/codemode`/`--codemode` removal, resume policy, prompt/schema cache
  reset for every session, ABI/caps/content).
- **Mirrors**: copy SPECS/README/CHANGELOG byte-exactly; `TestSelfKnowledgeReferencesAreByteIdentical`.
- **Counts**: re-run `TestAgentsGoFileCount`, `TestSpecsPackageCount`, `TestSpecsTestCount` in the
  same commit after additions/deletions.

## 8. Phase 3B — Abort: Remove `codemode` Completely (FAIL branch)

If Tier 1 fails: **do not promote**. Remove `codemode` entirely while keeping the journal and the
8-tool default. Execute Steps 3B.1 → 3B.3 (then Phase 4). Phase 1 commits may exist on the branch;
the removal lands on top of them (docs/ABI reverted as noted), and none of Phase 1's codemode
changes need to survive.

### Step 3B.1 — Delete the codemode engine, tool, Wasm CI job and dependency

- Remove `internal/codemode/**` (engine, abi.json/prelude, reactor wasm, local/stage guest, tests),
  **delete `.github/workflows/reactor.yml`** (which runs `internal/codemode/reactor/build.sh --check`),
  and run **`go mod tidy`** to remove `github.com/tetratelabs/wazero` from `go.mod`/`go.sum`.
- Remove `internal/tools/codemode*.go` (tool, display, receipt, goldens/tests) and the codemode
  stage lane (`internal/tools/stage.go` and tests); keep `internal/tools/plan.go` (`planAllows` and
  `planWriteRefusal` already live there) plus `journal.go`, `directjournal.go`, `shell.go` and the
  `mcp` journal wiring; before deleting `stage.go`, confirm with `rg` that no direct-tool helper
  remains in it (move any that is still used).
- Remove TUI codemode receipt/item display and ACP codemode card code + tests (including
  `ParseCodemodeEnvelope`/`CodemodeEnvelope`/receipt parsers and their tests); historical sessions
  render old tool results as generic tool rows. Keep every generic diff/journal/approval path.
- `Builtins()` stays the **eight** tools from `HEAD` (`schemas.golden.json` unchanged — Phase 1
  did not touch it); `system-prompt.md` stays the `HEAD` 8-tool default; delete
  `system-prompt-codemode.md` and `system-prompt-mixed.md`.

### Step 3B.2 — Remove modes/toggles/config; update gates, docs and resume

- Remove `codemode.mode` config (`internal/config/codemode.go`, tests, `project_codemode.go`,
  `sample.jsonc` lines 157–163, and change `sample.jsonc` line 125 `shell/codemode` → `shell`)
  with the friendly hint (`codemode has been removed; remove the "codemode" block from the
  config`); keep config tests (`example.jsonc` already has no `codemode` key).
- Remove `StartOptions.Codemode`, `/codemode`, `--codemode`, `Codemode()`/`SetCodemode()`,
  `hasCodemode`, `expectedSurface`, toggles, legacy surface constants from agent/session; keep
  `TypeCodemodeToggle` decode tolerance; delete mixed/on prompt tests and surface-matrix/toggle
  tests. Phase 1's doc/ABI/code changes are deleted or reverted with their code.
- Resume per the **Phase 3B column** of §4: accept only `""` (pre-upgrade 8-tool off sessions,
  including Branch 3C sessions whose ignored `codemode_toggle` metadata entries decode cleanly),
  refuse `"exclusive-surface/1"` and `"mixed-stage-surface/1"` and unknown, keep donor-key refusal
  and `reconcileJournal` for accepted sessions. Add tests.
- Keep the always-on journal for `write/edit/shell/mcp` exactly as on `HEAD`; ensure/add direct
  `shell` + MCP `BeginLive/EffectIntent/EffectOutcome` regression tests so the deletion cannot
  regress it; run `test/windows/win-test.ps1` (journal S1–S4).
- **Gate suite disposition for Phase 3B:**
  - `test/tuigate/`: keep the ordinary TUI legs on the 8-tool default (shell/diff/thinking nav,
    `/help` content equality, `Ctrl+/` round-trip, bare `/`/`?`/`_` typing); delete the `codemode`
    capture/receipt legs and their negative controls; update the leg count in `AGENTS.md`/`SPECS.md`.
  - `test/evals/acpc/`: keep the directory — its `driver` is used by `test/evals/run.sh --transport
    acp`, and the `bulk-off-solves`/`triage-off-solves` off-arm legs still cover the 8-tool
    default; delete all codemode/live/mixed legs and update the gate count in `AGENTS.md`/`SPECS.md`.
- Campaign fixtures/selftest policy as decided in Step 3A.7 (the three `config.codemode-*.jsonc`
  files stay in place as frozen historical fixtures; campaign README records they are not runnable
  on Phase 3+ builds; selftest uses an inline synthetic fixture; historical manifests/results stay
  immutable).
- Docs: SPECS §2 (remove the `codemode` leaf/wazero entry from the dependency-direction paragraph,
  the surface/header legacy rows and the §2/§4 feature text → eight tools), §10 (eight tools),
  §14 (two templates), §15 (removal milestone + new counts + AGENTS Go-file count); `codemode.md`
  removed — repoint or delete every link/comment to it in `AGENTS.md`, `SPECS.md`, `README.md`,
  `test/windows/win-test.ps1` and `internal/tools/shellrun_contain_windows.go` (historical
  CHANGELOG/campaign records keep their links as history); README/AGENTS/BENCHMARKS experimental
  notes removed; CHANGELOG removal entry; self-knowledge mirrors exact; this plan archived/removed
  per the `docs/plans` convention. Revert Phase 1's `content`/caps/700 claims from docs since the
  feature is gone.

### Step 3B.3 — Phase 3B verification

Run the shared + Phase 3B gates in §9. Additionally: `rg -n "codemode" internal cmd .github
test/tuigate` shows only historical/legacy-tolerance references (no tool, engine, config mode,
reactor workflow, or prompt routing); `go.mod` contains no `wazero`; direct journal tests +
Windows gate green; counts pins updated; mirrors exact.

## 9. Phase 4 — Final Verification Battery

Every applicable check below must pass cleanly before asking the user for commit approval (for the
phase/branch being committed):

**Shared (both Phase 3A and Phase 3B):**

```bash
export PATH="$(mise where go)/bin:$PATH"
make fmt && make vet && make build && make test
go test -tags counts ./cmd/moca -run 'TestSpecsTestCount|TestSpecsPackageCount|TestAgentsGoFileCount' -count=1 -v
GOOS=windows GOARCH=amd64 go build ./...
GOOS=windows GOARCH=arm64 go build ./...
GOOS=darwin  GOARCH=amd64 go build ./...
GOOS=darwin  GOARCH=arm64 go build ./...
GOOS=linux   GOARCH=arm64 go build ./...
bash test/evals/v4-bulk/selftest.sh
bash test/evals/v4-triage/selftest.sh
bash test/evals/run.sh --selftest
python3 test/evals/codemode-campaign/analyze_mixed.py --selftest
bash test/tuigate/run.sh
bash test/skillgate/run.sh
bash test/contextgate/run.sh
bash test/acpgate/run.sh
bash test/goalgate/run.sh
pwsh -File test/windows/win-test.ps1   # native Windows/CI; on Linux add -Moca "$PWD/bin/moca"
cmp docs/specs/SPECS.md internal/skills/builtin/self-knowledge/references/specs.md
cmp README.md internal/skills/builtin/self-knowledge/references/readme.md
cmp CHANGELOG.md internal/skills/builtin/self-knowledge/references/changelog.md
graphify update .
```

**Phase 3A only:**

```bash
bash test/evals/acpc/run.sh
test -z "$(git status --porcelain internal/codemode/reactor/)"   # reactor untouched; CI owns the rebuild check
```

**Phase 3B only:**

```bash
! grep -q wazero go.mod
test ! -e .github/workflows/reactor.yml
test ! -e docs/specs/codemode.md
```

- If any `.sh` script is created/modified, run `shellcheck` on it.
- Test-count pins are updated in every phase commit, not only at the end.
- `pwsh` full native run is the Windows CI job (`bin/moca.exe` default). On Linux run the smoke as
  `pwsh -File test/windows/win-test.ps1 -Moca "$PWD/bin/moca"`; it must pass with the 2
  native-only checks skipped. Do not run `internal/codemode/reactor/build.sh --check` locally — it
  downloads the pinned 119 MB wasi-sdk over the network; CI's path-filtered reactor job owns the
  rebuild check and Phase 3A only asserts the reactor directory is untouched.

## 10. Tracking Checklist

### Phase 1 — Stage-only fixes (docs + counts in each commit)
- [x] Step 1.1: `tools.read` `content` + 2000-line window + newline/CRLF/overlay + encoded-reply budget (adversarial escaping) + byte regression
- [x] Step 1.2: caps 256/64/128/1 MiB/8 MiB + 64-item `batchRead` & reply-budget tests + 97-file stage tests + `host.go` comment + docs
- [x] Step 1.3: ≤700 B description with signatures/caps; `mode: "on"` description + prompt `1-16`→`1-64` and `400`→`2000`; narrowed mixed prompt; ACPC cap updated
- [x] Step 1.4: gates + counts pins + self-knowledge mirrors

### Phase 2 — `mixed-r2` gate (Tier 1 gates; Tier 2 informative)
- [x] `manifest-mixed-r2.json` (`unapproved-for-spend`; `tier2Pilot` block) + `run.sh` manifest/`--tier`-driven config & model + `validate.py --manifest` (492 Tier-1 sessions: 98/98/50 per arm, $10, one look)
- [x] `analyze_mixed.py --include-smoke` + failure-class/limit counters + selftest
- [x] smoke acceptance via `--include-smoke` (14/14, mixed bulk oracle pass + multi-target commit, failure <10%, 0 limit)
- [x] operator spend approval → off then mixed → `records/mixed-r2-*` + `MIXED-R2-RESULT.md`
- [x] Tier 1 all 5 clauses **PASS → 3A** / any fail **FAIL → 3B** (Tier 2 never changes it) — verdict **FAIL** (clauses 2 and 3) → Phase 3B

### Phase 3A — Promote (PASS / written waiver)
- [ ] 3A.1 six-method abi guest, prelude/tests, reactor diff empty
- [ ] 3A.2 nine Builtins + golden, live lane deleted, Env.MCP/Unregister removed, tests rewritten
- [ ] 3A.3 config key removed + hint + `sample.jsonc`/tests
- [ ] 3A.4 single prompt + routing block; 54 lines/7050 B budget + SPECS §14; goldens/tests
- [ ] 3A.5 decided lifecycle: unconditional outer barrier (`steer_barrier_test.go`), direct prompt wording, sync rule, MCP proxy, resume table, session tolerance + tests
- [ ] 3A.6 `/codemode` + `--codemode` + reserved list removed
- [ ] 3A.7 ACP/tuigate/acpc updated; campaign configs kept as frozen fixtures; selftest uses synthetic fixture
- [ ] 3A.8 SPECS §2/§3/§3.5/§4/§8/§10/§14/§15, codemode.md, README, AGENTS, BENCHMARKS, CHANGELOG, mirrors, counts

### Phase 3B — Abort (FAIL)
- [ ] 3B.1 delete `internal/codemode/**`, `.github/workflows/reactor.yml`, `go mod tidy` (drop `wazero`), codemode tools/stage/UI/ACP cards; keep journal + direct shell/MCP live evidence + Windows gates
- [ ] 3B.2 modes/config/toggle/surface constants removed (`sample.jsonc` keepalive comment too); resume table 3B; `tuigate` ordinary legs kept, `acpc` driver + off-only legs kept; SPECS §2/wazero + dangling `codemode.md` refs; docs/CHANGELOG/mirrors/counts; campaign fixture policy
- [ ] 3B.3 shared + 3B gates green + `rg` residue check + no `wazero` in `go.mod` + no `codemode.md` + no reactor workflow + journal regression tests

### Phase 4 — Final verification
- [ ] Applicable branch battery green, counts/mirrors exact, graph refreshed
