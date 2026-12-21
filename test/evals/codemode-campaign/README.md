# codemode-v4 campaign — frozen manifest (P0)

`status: approved-for-spend` (approved 2026-12-01; the note in `manifest.json`
records who, when and the measured basis). Rounds 1–3 have run — `ROUND1.md`,
`ROUND2.md`, `ROUND3-JOURNAL.md` — under the generic corpus runner
(`test/evals/run.sh`, `-p`, no approver); the ACP driver is rehearsed separately
under `test/evals/acpc`. The two arm configs are `test/evals/config.codemode-{off,on}.jsonc`.

> **Removed (2026-12, Phase 3B):** `codemode` was removed from the binary — the
> engine, the ninth tool and the `codemode.mode` config key are gone, and the
> eight frozen tools are the whole surface. This directory, `MIXED-RESULT.md`,
> `MIXED-R2-RESULT.md`, `records/*` and the `config.codemode-*.jsonc` arm configs
> are kept unchanged as the historical record; the runner's `--self-test` is an
> inline fixture (no manifest, no arm config), and the always-on changeset
> journal for direct `write`/`edit`/`shell`/`mcp` survives the removal
> (`docs/specs/SPECS.md` §4).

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

## `manifest-mixed-r2.json` — Phase 2 final gate (approved, tag `mixed-r2`; gate FAIL)

`manifest-mixed-r2.json` is the predeclared final gate after the Phase 1 fixes.
Its status is **`approved-for-spend`** (approved 2026-12-21 by the operator after the
14/14 smoke acceptance; frozen at commit `49fbda6`). **Result: gate FAIL** — see
`MIXED-R2-RESULT.md`: clause 2 (`v4-triage` Point 1.05974 > 1.05) and clause 3
(everyday aggregate Hi 1.14 > 1.05) fail; bulk 0.34 pinned, mechanism and zero
vetoes pass; 492/492 sessions, $4.2474 of $10 spent, one look, no reruns. The
predeclared rules point to Phase 3B (remove `codemode`, keep the journal) and
Tier 2 was not run.

- **Tier 1** (the gate): `off` vs `mixed`, `v4-bulk` 98/arm, `v4-triage` 98/arm,
  everyday 5 scenarios × 10/arm (50/arm) = **246/arm, 492 funded sessions**;
  expected ~$5 under a **$10** ceiling; one look, no top-ups, no reruns; model
  `opencode-go/deepseek-v4.1-flash`; Option I ACP driver; arms `off` then
  `mixed`; smoke spend recorded under `mixed-r2` and excluded from the funded
  ceiling. The five predeclared clauses live in `decision.clauses` (98/arm
  floors 88/98, `Hi < 0.85` pinned for bulk, triage `Point <= 1.05` + ≥70 %
  direct-only, everyday `Hi <= 1.05`, mechanism ≥50 % + multi-target commit,
  zero vetoes).
- **Tier 2** (optional, **non-gating**): `tier2Pilot` is
  `pending-operator-model-choice` with `model`/`expectedUSD`/`ceilingUSD` null,
  `tag: mixed-r2-tier2`, 20/arm bulk, 20/arm triage, 5/arm per everyday
  scenario = 65/arm, 130 sessions. The operator names the frontier model and
  ceiling (and the two `config.codemode-*-frontier.jsonc` configs — identical to
  the Tier-1 arm configs except the model — are written) before its status can
  become `approved-for-spend`. It is never part of the Tier-1 verdict.

Smoke acceptance passed on 2026-12-21 on the final clean batch (`14/14` exit 0,
rows `smoke:true`; mixed `v4-bulk` `pass:true` with 2 codemode calls, 0 failed /
0 limit, 97 applied targets and `r.content`; analyzer `runs: 14`,
`failed / calls` 0/2, 0 limit-class). The smoke exposed and fixed two instrument
defects (missing `smoke:true` row flag, then under-specified `tools.ls`/
`tools.search` return keys in the mixed description/prompt); those re-smokes
stay recorded under `mixed-r2` in the ledger, outside the funded ceiling. The
manifest was approved for the funded run on 2026-12-21 (frozen at commit
`49fbda6`); the funded run completed under the ceiling — see
`MIXED-R2-RESULT.md`.

The runner reads the selected tier's block (`--tier 1|2`, default 1): the arm's
config path and `-c` variant, the tier's model guard (the config's `model` must
equal the tier's model exactly) and its `expectedUSD`/`ceilingUSD`/tag. Tier 2
runs refuse while `tier2Pilot.status` is not `approved-for-spend`. The validator
checks the r2 shape and references and runs a hermetic selftest that rejects a
changed threshold:

```
python3 test/evals/codemode-campaign/validate.py --manifest test/evals/codemode-campaign/manifest-mixed-r2.json
python3 test/evals/codemode-campaign/validate.py --selftest
python3 test/evals/codemode-campaign/analyze_mixed.py --selftest
bash test/evals/codemode-campaign/run.sh --arm off --self-test   # inline fixture, no manifest
```

Smoke acceptance (`--smoke` records one session per scenario per arm, 14
sessions total, under `mixed-r2`, `smoke:true`, excluded from the funded
ceiling; run off then mixed):

```
bash test/evals/codemode-campaign/run.sh --arm off   --manifest test/evals/codemode-campaign/manifest-mixed-r2.json --smoke
bash test/evals/codemode-campaign/run.sh --arm mixed --manifest test/evals/codemode-campaign/manifest-mixed-r2.json --smoke
python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r2 --include-smoke
```

Acceptance: 14/14 exit 0; mixed `v4-bulk` `pass:true` with an oracle-pass and a
confirmed multi-target commit; the transcript used `r.content` rather than
`lines.map(...).join('\n')`; the analyzer reports `runs: 14`, `failed / calls`
below 10 %, zero `limit`-class failures, and at least one solved mixed bulk run
with a multi-target commit. The funded run (off, then mixed) starts only after
the operator flips the manifest to `approved-for-spend`:

```
bash test/evals/codemode-campaign/run.sh --arm off   --manifest test/evals/codemode-campaign/manifest-mixed-r2.json
bash test/evals/codemode-campaign/run.sh --arm mixed --manifest test/evals/codemode-campaign/manifest-mixed-r2.json
python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r2
```

`analyze_mixed.py` reports the mixed-specific metrics plus each failed
codemode call's failure class, with `limit` counted separately and the
`failed / calls` rate printed beside the churn counts; smoke labels are skipped
unless `--include-smoke` is passed. Tier 2, if approved, runs the same way with
`--tier 2` and is recorded separately; it never changes the Tier-1 result.
