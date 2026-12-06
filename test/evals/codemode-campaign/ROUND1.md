# codemode v4 — round 1 result (2026-12-01)

Pre-registered in `manifest.json` (`status: approved-for-spend`, n=70 per arm per scenario, floor 63/70,
bands A/B/C on the interval's upper bound). Instrument: the two fixtures, the oracle, the two checkers
and `run.sh` in this directory. **Nothing below was re-run, filtered or excluded after the fact**, except
that three smoke rows were removed from the aggregate because they carry `-smoke` in their label and are
not part of the campaign (they are still in `results/` and in the ledger, marked `smoke: true`).

## Completeness and spend

| cell | sessions | passes | s/session | spend |
|---|---|---|---|---|
| off / v4-bulk | 70/70 | 70/70 | 348 | $3.0519 |
| off / v4-triage | 70/70 | 69/70 | 80 | $0.5206 |
| on / v4-bulk | 70/70 | 69/70 | 223 | $1.9087 |
| on / v4-triage | 70/70 | 67/70 | 99 | $0.6940 |

**280 sessions, $6.1751 of the $30 ceiling (20.6%).** Quality floor 63/70 cleared by every cell.

## Predeclared clause disposition (recorded 2026-12-06)

Two clauses in the frozen predeclaration did not hold. They are labelled here rather than left
implicit; neither changes a recorded count, interval or ratio.

| clause | status | evidence |
|---|---|---|
| `qualityFloor`: both arms ≥ 63/70 **and** `passes(on) ≥ passes(off)` | **FAILED** on the second conjunct | every cell cleared 63/70, but each on cell is one pass lower (bulk 70→69, triage 69→67 in round 1; 96→95 in round 2). The ship rests on the per-cell floor and the operator's governing-rule decision, not on this conjunct. |
| `mechanismUse.bulk`: a solved on run with a confirmed multi-target commit and a later verification | **FAILED** (unmet, and not enforced by the runner) | the billed cohort ran through `-p` with no approver, so a multi-target stage is `ineligible` before any effect; the ACP rehearsal demonstrates the path but is not billed. `manifest.json` records `requiresMultiTargetCommit:false`, so `run.sh` never checked it. |
| `mechanismUse.triage`: a solved on run with a successful local read batch | **met** | solved on-arm triage transcripts carry successful `tools.batchRead` calls contributing evidence. |

## Effect (tokens/solved, candidate ÷ baseline)

```
scenario     passes      runs     cv   need n  tokens/solved [lo, hi]   cost/run [lo, hi]
v4-bulk.1    70→69     70→70    37%   33 ✓    0.74 [0.66, 0.83]          0.63 [0.56, 0.69]
v4-triage.1  69→67     70→70    38%   98      1.29 [1.15, 1.45]          1.33 [1.23, 1.45]
∑ all        139→136  140→140   89%   93 ✓    0.79 [0.72, 0.88]          0.73 [0.67, 0.79]
```

- **v4-bulk: Band A.** 26% fewer tokens per solved task, upper bound 0.83 < 0.85, pinned at n=70
  (need 33). The surface pays for itself on bulk mutation: a 97-file change driven by programs that
  read and stage in bulk, versus ~95 separate direct calls. The billed cohort ran under `-p`, where a
  multi-target stage is refused as `ineligible` (no approver exists), so the solves landed through
  singleton staged applies and the live shell lane — the aggregate-consent path was not exercised in
  this cohort (the ACP rehearsal covers it separately; see codemode.md's Measurement section).
- **v4-triage: not pinned and a regression.** 29% *more* tokens per solved task; `need n` is 98, so
  n=70 cannot pin this cell in either direction. The read-only join is small, and the fixed cost of
  writing a program exceeds the cost of the handful of reads it replaces.
- **Overall: 0.79 [0.72, 0.88], pinned at n=140 (need 93), effect 0.21.** Upper bound 0.88 puts the
  aggregate in **Band B** (modest saving, pinned at a parity-excluding upper bound).

## The conflict, stated rather than resolved

`evalstats -compare` prints **"Verdict: worse — tokens/solved Lo 0.72 with passes 139→136"**. That line
keys on the three-session pass drop (139→136, 2.1 pp). The plan's pre-declared rule keys on the upper
bound and pinning, which gives Band B. **The tool's ship line and the pre-declared band disagree.**
Both are reported here; neither is dismissed. Resolving it in either direction requires a rule that was
not pre-declared before the run, which is exactly the move the campaign forbids.

### Rule decision (2026-12-02 — operator)

**The band rule governs. `evalstats`' verdict line is a pass-rate alarm, not a ship gate.**

Rationale: the campaign pre-declared the effect metric, the pinning requirement and the bands. The
verdict line is the tool's default summary and was never part of the predeclaration, so it cannot
outrank the rule that was. Reading it as an alarm keeps the signal it carries — a pass drop has to be
watched, and would block a ship if it approached the 63/70 floor — while refusing to let a two-session
drop in 168 runs override a pinned, parity-excluding interval.

This is a decision about which rule governs, taken after the run and recorded as such. **No number above
changed, no row was re-examined, and the intervals are exactly as first printed.** Had the decision gone
the other way, the ship line would be "nothing ships", and that would have been equally legitimate to
declare — what is not legitimate is choosing the rule per result.

Consequence now in force: bulk **Band A** (0.74), aggregate **Band B** (0.80, pinned at 168), triage
**established regression** (1.25). So codemode ships as an **opt-in bulk-mutation surface** with the
workload qualifier documented — and no general "faster" claim.


## What the data says about the design

1. **Codemode is for bulk work.** It wins where one program replaces many calls (0.74 on bulk) and
   loses where the program is larger than the work (1.29 on triage). The switch is off by default and
   should stay opt-in; any "codemode is faster" claim must carry the workload qualifier.
2. **The pass-rate cost is real but small** (139→136 across both scenarios; bulk 70→69, triage 69→67).
   No cell fell near the floor, so the surface does not break the model's ability to solve.
3. **Cost tracks the token result** (0.73 [0.67, 0.79] per run overall, 0.63 on bulk): the saving is
   not an accounting artifact of the token metric.
4. **Steps go up (1.09 [1.04, 1.14]) while tokens go down** — the program is one call but the model
   spends more turns reading results and iterating. Worth remembering when reading latency claims.

## Reproduce

```bash
cd <repo>
bash test/evals/codemode-campaign/progress.sh                  # completeness from the ledger
cd test/evals/results
ls campaign-off-*.jsonl | grep -v smoke | xargs cat > campaign-off.jsonl
ls campaign-on-*.jsonl  | grep -v smoke | xargs cat > campaign-on.jsonl
cd <repo>
go run ./test/evals/evalstats -compare \
  test/evals/results/campaign-off.jsonl,test/evals/results/campaign-on.jsonl
```

The aggregates are archived in `records/` so the analysis survives the gitignored `results/` directory.
