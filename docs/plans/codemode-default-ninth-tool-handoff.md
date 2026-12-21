# Handoff & Analysis — `codemode` Default 9th Tool Plan (`chore/codemode`)

**Date:** 2026-12-21
**Repo:** `/home/toor/projects/moca-dev`
**Branch:** `chore/codemode` @ `91edc0f` (synced with `origin/chore/codemode`)
**Plan:** `docs/plans/codemode-default-ninth-tool-plan.md` (Revision 5)
**Status:** Phases 1 and 2 complete and pushed. **Phase 2 `mixed-r2` gate verdict: FAIL (Clauses 2 and 3).**
**Recommendation:** **Execute Phase 3B — remove `codemode` completely, keep the always-on changeset journal and the 8-tool default.** **NOT STARTED** (awaiting explicit operator approval).

Governing product decision (user, verbatim):

> "The decision is to try to fix and refine the `mixed` mode (`codemode` as the 9th default tool) and test it again. If it still doesn't hold, `codemode` will be completely removed, keeping the journal that came alongside it."

---

## 1. Executive Summary

| Item | Value |
|---|---|
| Branch / HEAD | `chore/codemode` @ `91edc0f` (24 commits ahead of `origin/main`) |
| Phase 1 (stage-only fixes) | Done — `458f93d` (+ graph `67826b8`); 20 files, +531/−124 |
| Phase 2 (harness + manifest) | Done — `49fbda6` (+ graph `97658a0`); manifest sha256 `c9f14cf1b658e4d3730c108e436a63ada2142d6cffab0b073b2797eba6cd3f74` |
| Funded `mixed-r2` run | **492/492** sessions, **473/492** passes, **$4.247409 / $10** ceiling ($0.254735 smoke spend excluded), 0 non-zero exits, 0 quarantines, 0 key leaks (3,986 files) |
| Gate verdict | **FAIL** — Clause 1 (bulk), Clause 4 (mechanism), Clause 5 (vetoes) **PASS**; Clause 2 (triage `1.05974 > 1.05`) and Clause 3 (everyday `Hi 1.14 > 1.05`) **FAIL** |
| Result artifacts | `test/evals/codemode-campaign/MIXED-R2-RESULT.md` + `records/mixed-r2-*` (`91edc0f`) |
| Tier 2 pilot | Not run (`pending-operator-model-choice`); non-gating and irrelevant to a 3B removal |
| Recommendation | **Honor the predeclared gate and run Phase 3B** (remove `codemode`, keep journal & 8-tool default) |

---

## 2. Progress Audit (Phases 1 & 2)

Both phases were executed rigorously with high data integrity:

- **Phase 1 (`458f93d`)** delivered every targeted fix for `mixed-r1`'s failure modes:
  - `tools.read`: exact `content` field preserving original line endings/trailing newlines, 2000-line default window (was 400), and a 300 KiB JSON-escaped reply budget below `limits.response_bytes` (327,680 B).
  - Raised bounds: `DefaultMaxCalls` 256 (was 64), `MaxMaxCalls` 512, `maxBatch` 64 (was 16), stage caps 128 targets / 1 MiB edit sum / 8 MiB retained (was 32 / 256 KiB / 2 MiB), journal max targets 128.
  - Tool description & routing: exact object-argument and return shapes in `codemodeMixedDescription` (final 697 B after smoke fix) and narrowed routing in `internal/agent/system-prompt-mixed.md` (3-line block, 897 B; built mixed prompt 7,041 B) targeting bulk/repetitive file edits >5 files only.
  - All Phase 1 gates green (`make fmt/vet/build/test`, counts pins, skillgate 17/17, tuigate, acpc 21 subtests, mirrors).
- **Phase 2 (`49fbda6`, `91edc0f`)** validated the harness and ran the predeclared binary gate cleanly:
  - Four smoke waves caught two pre-spend defects (missing `smoke:true` row tagging and missing `tools.search`/`tools.ls` return shapes causing `entries.filter(e => e.endsWith(...))` failures). Final smoke passed 14/14 ($0.040543; mixed bulk byte-exact oracle pass, 2 calls, 0 failures, 97 staged targets, `r.content` used).
  - Funded run (`opencode-go/deepseek-v4.1-flash`, Option I ACP transport, off arm then mixed arm, one look, no top-ups/reruns): 492/492 sessions completed cleanly under half the $10 budget.
- **Assessment of evidence:** There are no instrument defects, missing transcripts, or methodological issues explaining away the FAIL verdict. The measurement is trustworthy.

---

## 3. Results Analysis (`mixed-r1` → `mixed-r2`)

### 3.1 Side-by-side comparison

| Bucket / Metric | `mixed-r1` (380 runs) | `mixed-r2` (492 runs) | Predeclared Clause (`r2`) |
|---|---|---|---|
| `v4-bulk` tokens/solved | `0.77 [0.67, 0.89]` (unpinned, need 78) | **`0.34 [0.30, 0.38]`** (exact `0.33795`, `need n = 3 ✓`) | **Clause 1 PASS** (`Hi < 0.85`, pinned) |
| `v4-bulk` cost/run & latency | `0.46×`, `150.3 s → 83.4 s` | **`0.32 [0.29, 0.36]`** (`$2.6636 → $0.8556`), **`136.9 s → 33.4 s` (−76%)** | — |
| `v4-bulk` solves | `70→65` (92.9%) | **`97→95` (96.9%)** | PASS (both ≥ 88/98) |
| `v4-triage` tokens/solved | `1.13 [1.01, 1.28]` | **`1.06 [0.99, 1.13]`** (exact **`1.05974`** > `1.05`) | **Clause 2 FAIL** (`Point ≤ 1.05`) |
| `v4-triage` cost/run & steps | `1.12 [1.00, 1.27]`, `1.03×` | **`0.99 [0.91, 1.07]`** (`$0.2505 → $0.2488`), steps `0.99 [0.95, 1.04]` | — |
| `v4-triage` direct-only share | `64/70` (91.4%); `6/70` (8.6%) codemode | `86/97` (88.7%); **`11/97` (11.3%) codemode** | Direct-only ≥ 70% met, solves 98→97 |
| Everyday tokens/solved (50/arm) | `0.87 [0.78, 0.95]` | **`1.05 [0.96, 1.14]`** (exact `1.04608`, **`Hi 1.14`** > `1.05`) | **Clause 3 FAIL** (`Hi ≤ 1.05`) |
| Everyday cost/run (50/arm) | `0.90 [0.83, 0.97]` | **`1.10 [1.02, 1.19]`** (`$0.1088 → $0.1201`), **0/50 called codemode** | Passes 41→45 (≥ 40) met |
| Mechanism (`v4-bulk`) | `59/65` (90.8%) use & multi-target+verify | **`90/95` (94.7%)** use & multi-target+verify | **Clause 4 PASS** |
| Zero vetoes | PASS | 0 leaks, 0 quarantines, exact surface parity | **Clause 5 PASS** |
| Codemode call failures (all runs) | `192/720` (**26.7%**: 77 `limit`, 51 `invalid_args`, 45 `syntax`, 19 `script`) | `25/227` (**11.01%**: 6 `limit`, 2 `invalid_args`, 1 `syntax`, 5 `mismatch`, 11 `script`) | Diagnostic |

`evalstats` informational lines (non-gating): full corpus `"better — tokens/solved Hi 0.46 < 1.00 with passes 236→237"`; everyday `"inconclusive — point 1.05, CI [0.96, 1.14]"`.

### 3.2 Root-cause decomposition: why Clauses 2 and 3 failed

A superficial read might view Clause 2 as a tiny miss (`1.05974` vs `1.05` while triage USD cost was `0.99×`). Inspection of the archived JSONL rows (`records/mixed-r2-{off,mixed}.jsonl`) shows the failure is **structural**, not noise:

1. **Structural always-on prefix tax (+550 tokens/turn) — the core driver of Clause 3 and a catch-22:**
   - Fixing `r1`'s 26.7% failure rate required putting exact argument/return shapes and caps into `codemodeMixedDescription` and `system-prompt-mixed.md`.
   - That raised mean `firstPrompt` from **`4,363 → 4,914` (+550 tokens per LLM turn**: `+224` system prompt + `+326` tool schema), up from `+426` in `r1`.
   - On short everyday tasks (~6–8 turns, ~45K total tokens), `+550 tok/turn` imposes a **~3,850–4,150 token fixed tax per run (+8.4%–9.0% of billed tokens)** — even though **`codemode` was called 0 out of 50 times** across all everyday runs (including failed ones).
   - **Everyday-4 (excluding noisy `vague.1`: `bugfix`, `feature`, `refactor`, `reuse`, 40→40 passes):**
     - Steps actually *fell* (`0.9857×`), yet total tokens rose **+6.35%** (`1,803,264 → 1,917,723`) and cost rose **+5.17%**, closely tracking the estimated **+151,935 (+8.43%)** prefix tax. `bugfix.1` alone rose to `1.23 [1.09, 1.35]` (7.2→8.2 steps).
   - **Everyday-5 (all 50/arm, including `vague.1` 1→5 passes):**
     - Total tokens rose **+14.81%** (`2,194,643 → 2,519,745`, estimated prefix tax `+196,524` = `+8.95%`), and `cost/run` was **1.10 [1.02, 1.19]** (statistically worse than `1.00`). Even with the favorable 1→5 pass jump on `vague.1`, aggregate `tokens/solved` still failed at `1.05 [0.96, 1.14]` (`Hi 1.14 > 1.05`).
   - **The fundamental catch-22:** A terse tool description (`r1`, +426 tok/step) avoids the everyday tax but causes high codemode failure rates (26.7%) and weak bulk gains (`0.77`); a complete description (`r2`, +550 tok/step) makes bulk shine (`0.34`, 4× faster) but permanently taxes every everyday turn where `codemode` is never used.

2. **Persistent triage misrouting + denominator fragility (Clause 2):**
   - Narrowing routing text to "bulk or repetitive file edits over more than five files" (removing "cross-file filtering/aggregation") did **not** curb triage spillover: codemode usage on read-only triage ticked up from **6/70 (8.6%)** in `r1` to **11/97 (11.3%)** in `r2`.
   - Those **11 codemode-using triage runs** averaged `67,397` tokens (`1.35×` off, improved from `2.51×` in `r1`) and generated **+191,853 of the +239,543 total triage token delta (80.1%)**.
   - The **87 direct-only triage runs** averaged `50,504` tokens vs off `49,956` (`+1.10%`, cheaper in USD at `$0.00238` vs `$0.00256` thanks to slightly fewer steps `7.53` vs `7.69`).
   - Adding 1 failed direct-only mixed triage run (`98/98 → 97/98`, `+1.03%` denominator penalty) pushed `tokens/solved` to `1.0489 / (97/98) = 1.05974 > 1.05`.

3. **Codebase footprint & maintenance asymmetry:**
   - The codemode stack spans **21,095 lines** across `internal/codemode/*`, `internal/tools/codemode*`, `internal/tools/stage*`, `docs/specs/codemode.md`, and `.github/workflows/reactor.yml` (excluding agent/TUI/ACP/gate wiring), plus a **967.6 KB** checked-in Wasm reactor binary (`internal/codemode/reactor/qjs-moca-reactor.wasm`), the `github.com/tetratelabs/wazero` dependency, and a dedicated Wasm rebuild CI job.
   - The durable architectural win from this campaign — the always-on **changeset journal**, direct `shell`/`mcp` live journaling, and Windows locking/containment — is already decoupled and survives codemode removal intact.

---

## 4. Conclusions

1. **The engineering works unambiguously on bulk mechanical edits.** Phase 1 turned `codemode` into a clear win on 97-file mechanical refactors: **−66% tokens/solved (`0.34`), −68% cost (`0.32×`), −76% wall-clock latency (4.1× faster)**, pinned at `need n = 3`.
2. **As an always-on 9th default tool, it fails the product bar.** Paying a structural **+550 tok/turn** (~6–10% token/cost regression) on everyday sessions where `codemode` is used 0% of the time — plus ~11% spillover onto read-only multi-file tasks — fails the "no harm to everyday/triage" requirement.
3. **Further prompt/description iteration hits diminishing returns.** Because the description-completeness vs. prefix-tax trade-off is inherent to an always-on 9th programmable tool schema, additional prompt tweaks cannot cleanly resolve both sides without changing the activation architecture (e.g., opt-in/lazy loading).
4. **The journal is the keeper.** Keeping the always-on changeset journal + Windows containment/locking captures the permanent reliability value without carrying ~21K LOC + Wasm/wazero.

---

## 5. Recommendation

**Proceed with Phase 3B (remove `codemode` completely; keep the always-on changeset journal and the 8-tool default), followed by Phase 4 verification.**

Rationale:
- **Enforces predeclared gate discipline:** both Clauses 2 and 3 failed cleanly with zero instrument defects; overriding a predeclared one-look gate compromises the eval framework.
- **Removes a real everyday regression:** restores the zero-overhead 8-tool prefix across all standard coding tasks.
- **High maintenance ROI:** removes ~21K LOC, `wazero`, the 968 KB Wasm binary, and `.github/workflows/reactor.yml` while keeping the changeset journal and Windows containment/locking intact.

*Note on the only alternative:* Keeping `codemode` strictly **opt-in / off by default** (e.g., `/codemode` toggle or config flag) would avoid the +550 tok/turn everyday tax when off, but contradicts the governing product decision ("9th default tool or remove completely") and still leaves ~21K LOC + Wasm to maintain for a narrow workload. A Tier-2 frontier pilot is non-gating by plan and would not remove the +550 tok/turn prefix tax on everyday turns.

---

## 6. Operational Handoff for Phase 3B (NOT STARTED)

Do **not** start Phase 3B or create any commit until the operator gives explicit go-ahead. Follow `docs/plans/codemode-default-ninth-tool-plan.md` §8 (Phase 3B) and §9 (Phase 4):

### Checklist summary
1. **Step 3B.1 — Delete engine, tool, Wasm CI job, dependency:**
   - Delete `internal/codemode/**`, `.github/workflows/reactor.yml`; run `go mod tidy` (drops `github.com/tetratelabs/wazero`).
   - Delete `internal/tools/codemode*.go`, `internal/tools/stage.go` + tests (confirm via `rg` no direct-tool helper remains in `stage.go`). Keep `plan.go`, `journal.go`, `directjournal.go`, `shell.go`, and MCP journal wiring.
   - Remove TUI codemode receipt/item display and ACP codemode card code/tests (incl. `ParseCodemodeEnvelope`/`CodemodeEnvelope`); old tool results render as generic rows.
   - Keep 8-tool `Builtins()` / `schemas.golden.json` and `system-prompt.md`; delete `system-prompt-codemode.md` and `system-prompt-mixed.md`.
2. **Step 3B.2 — Remove modes/toggles/flags/config; resume, gates, docs:**
   - Remove `codemode.mode` config (`internal/config/codemode.go`, tests, `project_codemode.go`, `sample.jsonc` lines 157–163 + line 125 `shell/codemode` → `shell`) with strict-decode hint: `codemode has been removed; remove the "codemode" block from the config`.
   - Remove `StartOptions.Codemode`, `/codemode`, `--codemode`, `Codemode()`/`SetCodemode()`, `hasCodemode`, `expectedSurface`, toggles, legacy surface constants (keep `TypeCodemodeToggle` decode tolerance).
   - Resume (plan §4 Phase 3B column): accept `""` only; refuse `exclusive-surface/1`, `mixed-stage-surface/1`, unknown, and raw donor keys; keep `reconcileJournal` for accepted sessions.
   - Add/verify direct `shell` + MCP `BeginLive/EffectIntent/EffectOutcome` journal regression tests.
   - Gates: `test/tuigate/` keeps ordinary 8-tool legs (delete codemode capture/receipt legs); `test/evals/acpc/` keeps driver + off-only legs (delete codemode/live/mixed legs); campaign `config.codemode-*.jsonc` stay frozen as historical fixtures while `run.sh --self-test` switches to an inline synthetic fixture.
   - Docs: update `docs/specs/SPECS.md` (§2/§3/§3.5/§4/§8/§10/§14/§15), `README.md`, `AGENTS.md`, `docs/BENCHMARKS.md`, `CHANGELOG.md`; delete `docs/specs/codemode.md` and clean all active links/comments to it; sync self-knowledge mirrors byte-exactly; update Go-file/package/test counts in every commit.
3. **Step 3B.3 & Phase 4 — Verification battery:**
   - `make fmt && make vet && make build && make test`
   - `go test -tags counts ./cmd/moca -run 'TestSpecsTestCount|TestSpecsPackageCount|TestAgentsGoFileCount' -count=1 -v`
   - Five cross-builds (`windows/{amd64,arm64}`, `darwin/{amd64,arm64}`, `linux/arm64`)
   - Selftests & gates: `v4-bulk/selftest.sh`, `v4-triage/selftest.sh`, `test/evals/run.sh --selftest`, `analyze_mixed.py --selftest`, `tuigate`, `skillgate`, `contextgate`, `acpgate`, `goalgate`, `pwsh -File test/windows/win-test.ps1 -Moca "$PWD/bin/moca"`, `shellcheck` on any modified `.sh`, mirror `cmp`s, `graphify update .`.
   - 3B residue checks: `! grep -q wazero go.mod`, `test ! -e .github/workflows/reactor.yml`, `test ! -e docs/specs/codemode.md`, `rg -n "codemode" internal cmd .github test/tuigate` shows only legacy-tolerance/historical refs.

### Environment, invariants, and reproduction
- **Go toolchain:** pinned via `mise` (1.27.4) — `export PATH="$(mise where go)/bin:$PATH"`.
- **Current pinned counts (pre-3B):** 565 tracked `.go` files, 2,507 tests across 24 packages.
- **Frozen historical artifacts (never edit):** `manifest-mixed-r2.json`, `manifest-mixed.json`, `MIXED-RESULT.md`, `MIXED-R2-RESULT.md`, `records/mixed-r{1,2}-*`.
- **Commit discipline:** No commits without explicit approval; house title `[{type}:{category}] short description`; run `python3 scripts/ci/check-agent-authors.py --range origin/main..HEAD` before push; `main` is PR-only.
- **Reproduce archived `mixed-r2` read-outs:**
  ```bash
  export PATH="$(mise where go)/bin:$PATH"
  go run ./test/evals/evalstats -compare test/evals/codemode-campaign/records/mixed-r2-off.jsonl,test/evals/codemode-campaign/records/mixed-r2-mixed.jsonl -iters 2000 -seed 1
  go run ./test/evals/evalstats -compare test/evals/codemode-campaign/records/mixed-r2-off-everyday.jsonl,test/evals/codemode-campaign/records/mixed-r2-mixed-everyday.jsonl -iters 2000 -seed 1
  python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r2   # requires local gitignored test/evals/results/
  ```
