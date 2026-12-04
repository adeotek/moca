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
