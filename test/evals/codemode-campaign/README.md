# codemode-v4 campaign — frozen manifest (P0)

`status: approved-for-spend` (approved 2026-12-01; the note in `manifest.json`
records who, when and the measured basis). Rounds 1–3 have run — `ROUND1.md`,
`ROUND2.md`, `ROUND3-JOURNAL.md` — under the generic corpus runner
(`test/evals/run.sh`, `-p`, no approver); the ACP driver is rehearsed separately
under `test/evals/acpc`. The two arm configs are `test/evals/config.codemode-{off,on}.jsonc`.

```
python3 test/evals/codemode-campaign/validate.py
```

The validator checks only the frozen invariants — 70 sessions per arm per
scenario, 280 planned, $30 ceiling with an expected $28 under it, one look and
no top-ups, a 63/70 quality floor, one `off` and one `on` arm, the A/B/C band
rules with exact-boundary semantics, the five failure classes and four veto
classes — plus that every referenced prompt, fixture and oracle exists. It never
approves spend and never runs a model.

The workloads themselves are frozen in `test/evals/v4-bulk/requirements.md` and
`test/evals/v4-triage/requirements.md`; each has its own hermetic selftest.

## `manifest-mixed.json` — Phase 2 Design A gate (approved, tag `mixed-r1`)

`manifest-mixed.json` is the frozen manifest for the `mixed` arm: `off` vs `mixed`
(`test/evals/config.codemode-{off,mixed}.jsonc` — the arms differ only in
`codemode.mode`) over `v4-bulk` (70/arm), `v4-triage` (70/arm, the
penalty-elimination bucket) and five everyday scenarios (`bugfix`, `feature`,
`reuse`, `refactor`, `vague`, 10/arm each) — 380 funded sessions under a **$10**
ceiling (expectedUSD 3; smoke projection ≈$1.71), one look, no top-ups. Its
status is `approved-for-spend` (approved 2026-12-20 by the operator after the
14/14 instrument smokes, $0.0451; the basis is in the note). **Result: gate FAIL**
— see `MIXED-RESULT.md` (bulk Hi 0.89, unpinned; triage Point 1.13; everyday
parity, mechanism and zero vetoes pass; $3.5887 spent of $10). Transport is
**Option I**: `run.sh --arm mixed --manifest manifest-mixed.json` delegates each
session to the ACP driver (`test/evals/acpc/driver`,
`moca acp --mode ask --approve`, answering real `session/request_permission`
events with `allow-once` inside the workdir scope) via `test/evals/run.sh
--transport acp`, for both arms identically. Run order: the off arm completes
before the mixed arm; the ceiling is tag-scoped (`mixed-r1`), so the finished v4
campaign's spend in the shared ledger is outside it. The Tier 2 frontier pilot
is predeclared in `tier2Pilot` pending the operator's model and ceiling.

Funded run, smoke and analysis commands:

```
bash test/evals/codemode-campaign/run.sh --arm off   --manifest test/evals/codemode-campaign/manifest-mixed.json
bash test/evals/codemode-campaign/run.sh --arm mixed --manifest test/evals/codemode-campaign/manifest-mixed.json
bash test/evals/codemode-campaign/run.sh --arm mixed --manifest test/evals/codemode-campaign/manifest-mixed.json --smoke
python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r1   # §5.4 metrics; --selftest is hermetic
```
