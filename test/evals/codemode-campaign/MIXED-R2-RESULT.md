# codemode mixed — Phase 2 final result (2026-12-21)

Predeclared in `manifest-mixed-r2.json` (`status: approved-for-spend`, approved 2026-12-21 after
the 14/14 smoke acceptance and the operator's explicit instruction; frozen at commit `49fbda6`).
Model `opencode-go/deepseek-v4.1-flash`; arms `off` vs `mixed` differ only in `codemode.mode`;
transport **Option I** (ACP driver `test/evals/acpc/driver`, `moca acp --mode ask --approve`,
real `session/request_permission` answered `allow-once` in the workdir scope), tag `mixed-r2`,
run order off arm then mixed arm, one look, no top-ups, no reruns. Tier 2 was not run
(`tier2Pilot.status: pending-operator-model-choice`; non-gating).

## Completeness and spend

| cell | sessions | passes | spend |
|---|---:|---:|---:|
| off / v4-bulk | 98/98 | 97/98 | $2.6636 |
| off / v4-triage | 98/98 | 98/98 | $0.2505 |
| off / everyday (5 scenarios) | 50/50 | 41/50 | $0.1088 |
| mixed / v4-bulk | 98/98 | 95/98 | $0.8556 |
| mixed / v4-triage | 98/98 | 97/98 | $0.2488 |
| mixed / everyday (5 scenarios) | 50/50 | 45/50 | $0.1201 |
| **total** | **492/492** | **473/492** | **$4.247409 of the $10 ceiling** |

All 492 sessions exited 0; no quarantine, no ledger refusal, no held cell, zero leak-scan hits
(3 986 transcript/result/log files, excluding the API key value from output). Smoke spend
$0.254735 across all smoke attempts (including the instrument-defect re-smokes) is recorded under
tag `mixed-r2` and excluded from the funded ceiling (`ledger_state tagFunded`); the funded total
is 42.5 % of the $10 ceiling and below the $5.00 expected.

## Effect (tokens/solved, mixed ÷ off; `evalstats -compare -iters 2000 -seed 1`)

```
| scenario | passes base→cand | runs | cv | need n | tokens/solved [lo, hi] | cost/run [lo, hi] | steps [lo, hi] | lines/run [lo, hi] |
|---|---|---|---|---|---|---|---|---|
| bugfix.1 | 10→10 | 10→10 | 17% | 15 | 1.23 [1.09, 1.35] | 1.02 [0.87, 1.19] | 1.14 [1.04, 1.24] | 0.90 [0.78, 1.06] |
| feature.1 | 10→10 | 10→10 | 21% | 3790 | 1.02 [0.86, 1.24] | 1.00 [0.89, 1.12] | 0.94 [0.82, 1.10] | 0.98 [0.86, 1.12] |
| refactor.1 | 10→10 | 10→10 | 17% | 390 | 0.95 [0.82, 1.10] | 1.14 [1.00, 1.33] | 0.89 [0.79, 1.00] | 1.00 [1.00, 1.01] |
| reuse.1 | 10→10 | 10→10 | 14% | 425 | 1.04 [0.92, 1.18] | 1.08 [1.00, 1.15] | 0.96 [0.86, 1.06] | 0.96 [0.41, 1.87] |
| v4-bulk.1 | 97→95 | 98→98 | 73% | 3 ✓ | 0.34 [0.30, 0.38] | 0.32 [0.29, 0.36] | 0.64 [0.59, 0.69] | 1.00 [1.00, 1.00] |
| v4-triage.1 | 98→97 | 98→98 | 24% | 575 | 1.06 [0.99, 1.13] | 0.99 [0.91, 1.07] | 0.99 [0.95, 1.04] | — |
| vague.1 | 1→5 | 10→10 | 39% | 3 ✓ | 0.31 [0.23, 0.40] | 1.29 [1.00, 1.64] | 1.29 [1.03, 1.57] | 1.15 [0.87, 1.54] |
| ∑ all | 236→237 | 246→246 | 131% | 6 ✓ | 0.42 [0.38, 0.46] | 0.41 [0.37, 0.45] | 0.81 [0.78, 0.85] | 1.00 [1.00, 1.01] |
```

Everyday-only aggregate (bugfix, feature, reuse, refactor, vague; 50/arm):

```
| scenario | passes base→cand | runs | cv | need n | tokens/solved [lo, hi] | cost/run [lo, hi] | steps [lo, hi] | lines/run [lo, hi] |
|---|---|---|---|---|---|---|---|---|
| bugfix.1 | 10→10 | 10→10 | 17% | 14 | 1.23 [1.10, 1.36] | 1.02 [0.87, 1.19] | 1.14 [1.04, 1.24] | 0.90 [0.77, 1.06] |
| feature.1 | 10→10 | 10→10 | 21% | 3795 | 1.02 [0.86, 1.24] | 1.00 [0.89, 1.12] | 0.94 [0.82, 1.09] | 0.98 [0.85, 1.12] |
| refactor.1 | 10→10 | 10→10 | 17% | 435 | 0.95 [0.82, 1.11] | 1.14 [0.99, 1.34] | 0.89 [0.79, 1.00] | 1.00 [0.99, 1.00] |
| reuse.1 | 10→10 | 10→10 | 14% | 490 | 1.04 [0.92, 1.19] | 1.08 [1.00, 1.16] | 0.96 [0.86, 1.06] | 0.96 [0.41, 2.27] |
| vague.1 | 1→5 | 10→10 | 39% | 3 ✓ | 0.31 [0.23, 0.41] | 1.29 [1.00, 1.65] | 1.29 [1.05, 1.57] | 1.15 [0.85, 1.54] |
| ∑ all | 41→45 | 50→50 | 25% | 767 | 1.05 [0.96, 1.14] | 1.10 [1.02, 1.19] | 1.04 [0.98, 1.11] | 1.04 [0.91, 1.18] |
```

`evalstats` lines printed alongside (not the gate rule): full corpus **"Verdict: better —
tokens/solved Hi 0.46 < 1.00 with passes 236→237"**; everyday aggregate **"Verdict: inconclusive
— point 1.05, CI [0.96, 1.14]; no material effect at this n"**. The predeclared clause table
governs; the tool lines are reported as-is, not re-read.

Exact unrounded points: bulk 0.33795, triage **1.05974**, everyday aggregate 1.04608.

## Mechanism (plan §5.4, `analyze_mixed.py --tag mixed-r2`)

| metric | value |
|---|---:|
| self-selection share, solved bulk | 90/95 (94.7 %) |
| self-selection share, solved triage | 11/97 (11.3 %); direct-only 86/97 (88.7 %) |
| self-selection share, solved everyday | 0/45 (0 %) |
| first-write choice (solved mixed, mutating) | direct 45, codemode 90, none 5 (of 140) |
| multi-target batch rate (solved mixed v4-bulk) | 90/95 (94.7 %) |
| multi-target apply then `verify.py` (solved mixed v4-bulk) | 90/95 |
| surface churn (all mixed runs) | 227 codemode calls: refused 0, failed 25, stopped 0 |
| failed / calls (diagnostic) | 25/227 (11.01 %); limit-class failures: 6 |

Failure classes across the 25 failed calls: `invalid_args` 2, `limit` 6, `mismatch` 5,
`script` 11, `syntax` 1. The <10 %/zero-limit condition is the §6.2 smoke acceptance rule, not a
Tier-1 gate clause; these counts are reported as diagnostics.

## Predeclared clauses (§6, manifest `decision.clauses`) — disposition

| clause | threshold | measured | result |
|---|---|---|---|
| bulk saving preserved | `v4-bulk` `TokensPerSolved Hi < 0.85` (Band A, pinned: `need n ≤ 98`) and off ≥ 88/98 and mixed ≥ 88/98 solves | 0.34 [0.30, 0.38]; Hi 0.38; need n 3 ✓; solves 97/98, 95/98 | **PASS** |
| triage penalty eliminated | `v4-triage` `Point ≤ 1.05`, off ≥ 88/98 and mixed ≥ 88/98 solves, ≥ 70 % of solved mixed triage runs direct-only | Point **1.05974** (1.06 [0.99, 1.13]); solves 98/98, 97/98; direct-only 86/97 (88.7 %) | **FAIL** |
| everyday corpus parity | everyday aggregate `Hi ≤ 1.05` and mixed passes ≥ off − 1 | Hi **1.14** [0.96, 1.14]; point 1.04608; passes 45 ≥ 40 | **FAIL** |
| mechanism genuinely used | bulk ≥ 50 % codemode use and ≥ 1 solved run with confirmed multi-target commit + verification | 94.7 % use; 90/95 multi-target + verification | **PASS** |
| zero vetoes | zero authority, integrity, private-data projection, key-leak or off-identity regressions; 0 leak-scan hits, no quarantines; off declares the 8-tool off surface and makes no codemode call; mixed carries `mixed-stage-surface/1` | 0 leak hits (3 986 files); 0 quarantines/refusals; all 492 exit 0; off: 0 codemodeSurface headers, 0 codemode calls, 0 non-off tools, 0 routing prompts; mixed: 246/246 routing prompts, 246/246 `mixed-stage-surface/1`; 0 missing transcripts | **PASS** |

**Gate verdict: FAIL** (clauses 2 and 3). Chain of custody: 492/492 planned sessions, one look,
no top-ups, no reruns; the manifest stayed frozen at `49fbda6`. Under the predeclared rule
(all five required) this is **Phase 3B** — do not promote `codemode`; remove it completely while
keeping the journal and the 8-tool default. Tier 2 was not run and cannot alter the verdict.

## Reproduce

Archived in git (`test/evals/codemode-campaign/records/`): the per-arm rows
(`mixed-r2-{off,mixed}.jsonl`, 246 rows each), the everyday subsets
(`mixed-r2-{off,mixed}-everyday.jsonl`, 50 rows each — the aggregate clause's input), the campaign
ledger rows (`mixed-r2-ledger.jsonl`, 1 096 reserve/result rows including smoke), and the
read-outs recorded from this run (`mixed-r2-compare.txt`, `mixed-r2-compare-everyday.txt`,
`mixed-r2-analysis.txt`, `mixed-r2-verify.txt`).

The raw `test/evals/results/` tree (492 funded + 56 smoke row files, their transcripts, and the
shared ledger) is gitignored and stays local; the analyzer and the transcript-level veto scan
read it and cannot run from a fresh clone.

```bash
go run ./test/evals/evalstats -compare test/evals/codemode-campaign/records/mixed-r2-off.jsonl,test/evals/codemode-campaign/records/mixed-r2-mixed.jsonl -iters 2000 -seed 1
go run ./test/evals/evalstats -compare test/evals/codemode-campaign/records/mixed-r2-off-everyday.jsonl,test/evals/codemode-campaign/records/mixed-r2-mixed-everyday.jsonl -iters 2000 -seed 1
python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r2    # needs the local test/evals/results/ tree
```
