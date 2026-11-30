# codemode-v4 campaign — frozen manifest (P0)

Shape only. **`status: unapproved-for-spend`**: no billed request may run
against this manifest until P5's separate approval names this exact file and its
hash (v4 plan §7). P1 produces the two `on` arm files; P0b produces the driver
that reads this shape.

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
