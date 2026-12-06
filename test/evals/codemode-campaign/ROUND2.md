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

## Result (2026-12-02) — the rule fires its third branch

98/98 on both triage arms, 56 new sessions, $0.485 more (campaign total $6.6604 of $30).

The two unmet predeclared clauses (the pass-count conjunct and the bulk mechanism check) are
labelled **FAILED** in round 1's disposition table; this round changes no clause's status and no
recorded number.

```
scenario     passes      runs     cv   need n  tokens/solved [lo, hi]   cost/run [lo, hi]
v4-bulk.1    70→69     70→70    37%   38 ✓    0.74 [0.66, 0.83]          0.63 [0.57, 0.70]
v4-triage.1  96→95     98→98    37%   99      1.25 [1.14, 1.38]          1.28 [1.18, 1.37]
∑ all        166→164  168→168  100%   121 ✓   0.80 [0.73, 0.88]          0.75 [0.70, 0.81]
```

**Lower bound 1.14 ≥ 1.00 — the pre-declared third branch: the regression is established.** On a small
read-only join codemode costs 25% more tokens per solved task, and the entire interval sits above
parity. The round-1 direction held; it did not shrink with 28 more runs per arm (1.29 → 1.25, interval
[1.15, 1.45] → [1.14, 1.38]).

`need n` is 99 against 98 — one run short of the general pinning bar. That does not affect the decision:
the rule keys on the interval's bounds, not on `need n`, and the bounds are unambiguous.

Passes: bulk 70→69, triage 96→95 (of 98). `evalstats` still prints **"Verdict: worse — tokens/solved Lo
0.73 with passes 166→164"**; the same conflict as round 1. The operator's rule decision
(2026-12-02, `ROUND1.md` §Rule decision) makes the band rule governing and the verdict line a pass-rate
alarm, so the triage read stands as an established regression and no number here was re-examined.

**Design consequence, now measured twice:** codemode is a bulk-mutation feature. It saves 26% of the
tokens per solved task there and costs 25% more on small read tasks. The switch stays opt-in; the
workload qualifier is part of the finding, not a footnote. No third round is predeclared, and none
should be run without a new question.

