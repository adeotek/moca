# codemode v4 — round 2 predeclaration (2026-12-01)

Written **before** any round-2 session runs. Round 1 is in `ROUND1.md`; it is not re-analysed, its n is
not extended by reinterpretation, and no round-1 row is reused as a round-2 row.

## Question

Round 1 could not pin `v4-triage` in either direction: tokens/solved 1.29 with `need n` 98, against 70
runs per arm. Round 2 asks one question only: **is the triage regression real at the declared precision?**

## Design (frozen before the run)

- **Scenario:** `v4-triage` only. `v4-bulk` is settled at Band A and is not re-run.
- **Runs:** 98 per arm total — the `need n` round 1 reported. Runs 1–70 already exist; **runs 71–98 are
  new** (28 per arm, 56 sessions), appended by the same runner, which skips recorded cells.
- **Identical instrument:** same fixture, prompt, checker, oracles, arm configs and model
  (`opencode-go/deepseek-v4.1-flash`). Any change to those would make the two rounds two populations.
- **Cost:** about $0.6 at the observed $0.0086/session; ceiling unchanged at $30, round-1 spend $6.1751.
- **One look.** No further triage runs after this without a new predeclaration.

## Decision rule (pre-declared)

Same metric and the same bands as round 1, applied to the triage cell at n=98 per arm:

- upper bound **< 1.00** → the saving/regression holds at the declared precision; the direction in
  round 1 is confirmed and may be stated as an effect, with the interval published.
- upper bound **≥ 1.00** with a lower bound **< 1.00** → parity cannot be excluded; publish "not
  established at n=98", and the design note keeps the workload qualifier rather than a claim.
- lower bound **≥ 1.00** → the regression is established; codemode is documented as bulk-only with a
  measured penalty for small read tasks.

No post-hoc filter, no dropping of round-1 rows, no re-derivation of the bands, and the tool's own
verdict line is reported alongside the band whatever it says.

## Run

```bash
cd <repo>
bash test/evals/codemode-campaign/run.sh --arm off --runs 98 --scenario v4-triage
bash test/evals/codemode-campaign/run.sh --arm on  --runs 98 --scenario v4-triage
```
