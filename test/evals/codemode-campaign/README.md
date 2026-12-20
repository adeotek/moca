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

## `manifest-mixed.json` — Phase 2 Design A gate draft (not yet runnable)

`manifest-mixed.json` is the draft manifest for the `mixed` arm: `off` vs `mixed`
(`test/evals/config.codemode-{off,mixed}.jsonc` — the arms differ only in
`codemode.mode`) over `v4-bulk` (70/arm), `v4-triage` (70/arm, the
penalty-elimination bucket) and five everyday scenarios (`bugfix`, `feature`,
`reuse`, `refactor`, `vague`, 10/arm each) — 380 funded sessions under a $30
ceiling, one look, no top-ups. Its status is `unapproved-for-spend`: no billed
session may start until the operator records the transport choice (§5.1, ACP
`allow-once` vs `--mode yolo -p`), lands the §5.5 runner updates
(`--arm mixed` with the config guard, `--manifest`, `--tag mixed-r1`) and the
§5.4 analyzer, runs the `--smoke` sessions, and flips the status with the
approval and measured cost basis in the note. The Tier 2 frontier pilot is
predeclared in `tier2Pilot` pending the operator's model and ceiling.
