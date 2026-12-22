# codemode mixed — Phase 2 result (2026-12-20)

Predeclared in `manifest-mixed.json` (`status: approved-for-spend`, approved 2026-12-20 after
14/14 instrument smokes at $0.0451). Model `opencode-go/deepseek-v4.1-flash`; arms `off` vs
`mixed` differ only in `codemode.mode`; transport **Option I** (ACP driver
`test/evals/acpc/driver`, `moca acp --mode ask --approve`, real
`session/request_permission` answered `allow-once` in the workdir scope), tag `mixed-r1`, run
order off arm then mixed arm, one look, no top-ups.

## Completeness and spend

| cell | sessions | passes | spend |
|---|---:|---:|---:|
| off / v4-bulk | 70/70 | 70/70 | $2.0444 |
| off / v4-triage | 70/70 | 70/70 | $0.1748 |
| off / everyday (5 scenarios) | 50/50 | 42/50 | $0.1226 |
| mixed / v4-bulk | 70/70 | 65/70 | $0.9410 |
| mixed / v4-triage | 70/70 | 70/70 | $0.1959 |
| mixed / everyday (5 scenarios) | 50/50 | 44/50 | $0.1101 |
| **total** | **380/380** | **361** | **$3.5887 of the $10 ceiling** |

No quarantine, no ledger refusal, no held cell, zero leak-scan hits. Smoke spend $0.0451
excluded from the funded total.

## Effect (tokens/solved, mixed ÷ off; `evalstats -compare -iters 2000 -seed 1`)

```
scenario     passes      runs     cv   need n  tokens/solved [lo, hi]   cost/run [lo, hi]   steps [lo, hi]
bugfix.1     10→10     10→10    12%   1326    1.02 [0.92, 1.14]        0.94 [0.84, 1.05]   0.96 [0.88, 1.06]
feature.1    10→10     10→10    23%    142    0.90 [0.74, 1.09]        0.95 [0.84, 1.07]   0.88 [0.76, 1.02]
refactor.1   10→10     10→10    17%     42    0.87 [0.76, 1.00]        0.87 [0.77, 0.98]   0.85 [0.76, 0.97]
reuse.1      10→10     10→10    19%   2326    1.02 [0.87, 1.21]        1.02 [0.92, 1.13]   0.97 [0.86, 1.11]
v4-bulk.1    70→65     70→70    47%     78    0.77 [0.67, 0.89]        0.46 [0.41, 0.52]   1.13 [1.03, 1.25]
v4-triage.1  70→70     70→70    37%    329    1.13 [1.01, 1.28]        1.12 [1.00, 1.27]   1.03 [0.97, 1.10]
vague.1       2→4      10→10    41%      3 ✓  0.39 [0.28, 0.54]        0.78 [0.61, 0.99]   0.80 [0.65, 1.01]
∑ all        182→179   190→190  120%    148 ✓  0.77 [0.68, 0.87]        0.53 [0.48, 0.59]   1.05 [1.00, 1.11]
```

Everyday-only aggregate (bugfix, feature, reuse, refactor, vague; 50/arm):
`tokens/solved 0.87 [0.78, 0.95]`, `cost/run 0.90 [0.83, 0.97]`, passes 42→44 — direction only,
unpinned (`need n` 89); the aggregate leans on `vague` 2→4 solves (effect 0.39), the other four
sit at 0.87–1.02 and none is pinned.

`evalstats` line printed alongside (not the gate rule): **"Verdict: worse — tokens/solved Lo 0.68
with passes 182→179"**. As in ROUND1, the predeclared clause table governs; the tool line is
reported as-is, not re-read.

## Mechanism (plan §5.4, `analyze_mixed.py --tag mixed-r1`)

| metric | value |
|---|---:|
| self-selection share, solved bulk | 59/65 (90.8 %) |
| self-selection share, solved triage | 6/70 (8.6 %); direct-only 64/70 (91.4 %) |
| self-selection share, solved everyday | 0/44 (0 %) |
| first-write choice (solved mixed, mutating) | direct 44, codemode 59, none 6 (of 109) |
| multi-target batch rate (solved mixed v4-bulk) | 59/65 (90.8 %) |
| multi-target apply then `verify.py` (solved mixed v4-bulk) | 59/65 |
| surface churn (all mixed runs) | 720 codemode calls: refused 0, failed 192, stopped 0 |

## Predeclared clauses (§5.6) — disposition

| clause | threshold | measured | result |
|---|---|---|---|
| bulk saving preserved | `v4-bulk` `Hi < 0.85` (Band A, pinned) and ≥ 63/70 solves | 0.77 [0.67, 0.89]; Hi 0.89; unpinned (need 78 vs 70); solves 65/70 | **FAIL** |
| triage penalty eliminated | `Point <= 1.05`, ≥ 63/70 solves, ≥ 70 % direct-only | Point 1.13 [1.01, 1.28]; solves 70/70; direct-only 91.4 % | **FAIL** |
| everyday corpus parity | aggregate `Hi <= 1.05` and passes ≥ off − 1 | Hi 0.95; passes 44 ≥ 41 | **PASS** |
| mechanism genuinely used | bulk ≥ 50 % codemode use and ≥ 1 solved run with confirmed multi-target commit + verification | 90.8 % use; 59/65 multi-target + verification | **PASS** |
| zero vetoes | zero authority, integrity, private-data projection, key-leak or off-identity regressions | 0 leak hits; 190/190 off transcripts omit the surface and make zero codemode calls; 190/190 mixed carry `mixed-stage-surface/1` | **PASS** |

**Gate verdict: FAIL** (clauses 1 and 2). Branch 3A is therefore not taken; the Phase 3 fork
chose **Branch 3C** — the in-session `/codemode [on|off]` toggle + `--codemode` flag (plan
Decision Log; implementation contract in `docs/specs/codemode.md`, "In-session toggle (Branch
3C)"). Neither §6 3B trigger fires literally: the model did not over-trigger on triage
(91.4 % direct-only) and did not ignore `codemode` on bulk (90.8 % use). The failures are: bulk
saving is −23 % point / cost 0.46× but missed the stricter Band A bound and was not pinned at
n=70; triage pays +13 % tokens even though 91 % of solved runs never call `codemode`.

## Reproduce

Archived in git (`test/evals/codemode-campaign/records/`): the per-arm rows
(`mixed-r1-{off,mixed}.jsonl`, 190 rows each), the everyday subsets
(`mixed-r1-{off,mixed}-everyday.jsonl`, 50 rows each — the aggregate clause's input), the campaign
ledger rows (`mixed-r1-ledger.jsonl`), and the read-outs recorded from this run
(`mixed-r1-compare.txt`, `mixed-r1-compare-everyday.txt`, `mixed-r1-analysis.txt`,
`mixed-r1-verify.txt`).

The raw `test/evals/results/` tree (380 funded + 14 smoke row files, their 394 transcript files,
and the shared ledger) is gitignored and stays local; the analyzer and the transcript-level veto
scan read it and cannot run from a fresh clone.

```bash
go run ./test/evals/evalstats -compare test/evals/codemode-campaign/records/mixed-r1-off.jsonl,test/evals/codemode-campaign/records/mixed-r1-mixed.jsonl -iters 2000 -seed 1
go run ./test/evals/evalstats -compare test/evals/codemode-campaign/records/mixed-r1-off-everyday.jsonl,test/evals/codemode-campaign/records/mixed-r1-mixed-everyday.jsonl -iters 2000 -seed 1
python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r1    # needs the local test/evals/results/ tree
```
