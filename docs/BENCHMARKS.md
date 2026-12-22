# Benchmarks

Every number here comes from the same harness, on the same 12 tasks, with every agent and tool
version pinned. The harness lives in [adeotek/coding-agent-bench](https://github.com/adeotek/coding-agent-bench)
and the full reports are in its `docs/`; the live comparison dashboard — moca against OpenCode, Pi
and Hermes Agent on the same model, with 95% confidence intervals and tokens/cost per solved task —
is at [adeotek.github.io/coding-agent-bench](https://adeotek.github.io/coding-agent-bench/index.html).
Runs are cheap enough to repeat, which is the point:
moca's own scores have moved 6 → 7 → 10 → 8 on this subset, and this page reports the moving
number rather than the best one.

**Setup.** [Terminal-Bench 2.0](https://www.tbench.ai) via [Harbor](https://github.com/harbor-framework/harbor)
0.24.0, one trial per task × agent in a Docker container that installs the agent CLI inside the
task environment and scores the result with the task's own verifier. moca, OpenCode and Pi run
`opencode-go/deepseek-v4.1-flash` since 2026-10-24 — before that, `glm-5.3-flash`, which is what
every row in the tables below ran, so the first deepseek round is a new baseline, not a
successor to those rows. Claude Code runs `claude-sonnet-5`, its own model (it cannot use a
zen key) — same tasks, same sandbox, different model, which is why its cost is an
API-equivalent, not cash. A model id is checked against the provider's live `/models` catalog
before a sweep, so a retired id is named up front rather than discovered mid-run.

**The 12 tasks** (`docs/tb2-subset-12.txt` in the harness repo): `fix-git`,
`cobol-modernization`, `kv-store-grpc`, `build-cython-ext`, `custom-memory-heap-crash`,
`db-wal-recovery`, `extract-elf`, `log-summary-date-ranges`, `multi-source-data-merger`,
`nginx-request-logging`, `mailman`, `filter-js-from-html`.

## Four agents, 2026-10-16 (48 trials, n=1, $1.13 cash)

| agent | model | solved | $ / solved task | median agent-run |
|---|---|---|---|---|
| pi 1.3.0 | glm-5.3-flash | **11/12** | $0.047 | 97 s |
| opencode 2.0.30 | glm-5.3-flash | 10/12 | **$0.030** | 156 s |
| claude-code 2.1.301 | claude-sonnet-5 | 10/12 | $0.568 (equiv) | 108 s |
| moca v0.5.1-beta | glm-5.3-flash | 6/12 | $0.051 | **46 s** |

moca was **last on accuracy and the most expensive zen agent per solved task** in that run: it
consumed ~1.27M input tokens per solved task against OpenCode's ~0.59M. It was also the fastest
per agent-run, which is the honest reading — it fails fast as well as succeeding fast.

## moca since then (moca only, same 12 tasks, n=1)

| moca | date | solved | $ / solved task | what changed |
|---|---|---|---|---|
| v0.6.0 | 2026-10-16 | 7/12 | $0.044 | effort clamp + progress nudge |
| v0.6.1 | 2026-10-17 | **10/12** | **$0.018** | stateful-file guard, four working-style rules |
| v0.7.4 | 2026-10-21 | 8/12 | $0.052 | 22 commits later; two losses, both diagnosed |

The round-7 losses were run down with cell diagnostics (3 attempts each) rather than called
regressions: `db-wal-recovery` passed **3/3** on re-run, so the red was variance;
`custom-memory-heap-crash` passed 2/3 at a raised 150-step budget, with the failing arm burning
the whole budget in a search space it never pruned — so the step budget stays 100 and the cell
stays a known weakness.

## What this does not measure

- **One attempt per task.** A single trial per cell cannot separate a bug from variance; the
  cell diagnostics above exist because 8/12 vs 10/12 is inside that noise band on this subset.
- **One model.** Every agent except Claude Code ran the same cheap, fast zen model. Higher-effort
  models change accuracy and cost together, and none of these numbers say how.
- **12 tasks out of Terminal-Bench 2.0's full set.** A 12-cell subset is a spot check, not a
  leaderboard position; the tasks were chosen to span multi-file edits, forensics, a build and a
  service handoff, not to flatter any agent.
- **Cost comparability across providers.** Claude Code's column is API-equivalent pricing for a
  subscription run. The three zen agents' cash cost is real.
- **Anything about the terminal UI, ACP, skills or MCP** — the harness drives `-p` (headless)
  runs only.

## Reproducing

```bash
git clone https://github.com/adeotek/coding-agent-bench && cd coding-agent-bench
make setup && cp .env.example .env    # OPENCODE_API_KEY — one Zen key for moca, OpenCode and Pi (moca's own default for opencode-go)
make probe                            # one live request per agent, proves the credential flow
TASK_NAMES=$(tr '\n' ',' < docs/tb2-subset-12.txt | sed 's/,$//') make subset
```

`MOCA_VERSION` pins the release under test — set it to the release whose numbers you are reproducing
(the tables below were measured on v0.7.11 and v0.7.12), not to whatever is newest; the rendered Harbor
config is copied into every job directory,
so a run records exactly what ran.

## The truncated-turn work, measured end to end

v0.7.11 and v0.7.12 exist because of a finding from this benchmark, and both were measured on it: the cell
(`regex-chess`), ten attempts per release, one variable at a time. Same model, same 250-step budget, same
`--mode yolo`.

| release | solves | trials truncated | runs *ended* by a truncation | rescues taken / fatal | median trial | cost / trial |
|---|---|---|---|---|---|---|
| v0.7.10 | 2/10 | 8/10 | 8/10 | — | 5 m | $0.035 |
| v0.7.11 (retry once, lower effort) | 2/10 | 9/10 | 8/10 | 9 / 8 | 7 m | $0.034 |
| **v0.7.12 (raise the ceiling, 3 rescues/wall)** | **10/10** | 6/10 | **0/10** | **11 / 0** | **32 m** | **$0.107** |

The two releases teach different lessons and the benchmark owns both:

- **v0.7.11's mechanism claim is a k=6 result that did not replicate.** In the two-arm retest
  (2 cells × 3 attempts) a truncation stopped being fatal — 6/6 runs ended by one at v0.7.10, 1/6 at
  v0.7.11, p = 0.015 — but the k=10 arms in the table, run the same day, have 8/10 runs on **both**
  releases still ending on a truncation and the same cell solved 2/10 against 2/10 (p = 1.00). The k=3
  "one cell moved" reading was noise and was retracted rather than quietly dropped; what the k=6 sample
  measured, the k=10 arms do not reproduce.
- **v0.7.12's diagnosis was the ceiling, and at k=10 that is significant** (10/10 against 2/10, p = 0.0007;
  fatal truncations 0/10 against 8/10, same p) — but the price sits in the same row. The solves cost 32
  minutes and $0.107 a trial instead of 5 minutes and $0.035, one run reached the task's 3600 s agent cap
  after finishing its work, and output tokens per trial went from 33–76 k to 41–260 k. A raised ceiling is
  not free; it is the difference between being cut off mid-thought and being allowed to finish.

Full per-trial tables, session excerpts and the pre-registration (metrics fixed before the run) live in
`coding-agent-bench/docs/prereg-2026-10-30-truncation.md` and the two reports there.

## codemode v4 campaign (2026-12)

Two fixtures, both arms identical except the `codemode.mode` switch, `opencode-go/deepseek-v4.1-flash`,
336 sessions, **$6.66 of a $30 pre-declared ceiling**. Bands and the quality floor (63/70) were fixed
before the run; round 2 was predeclared before its first session.

| cell | passes | tokens per solved task, on ÷ off | read |
|---|---|---|---|
| 97-file bulk change | 70→69 / 70→70 (r1) | **0.74** [0.66, 0.83] | Band A, pinned (need 38) |
| small read-only join | 69→67 / 70→70 (r1), 96→95 / 98→98 (r2) | **1.25** [1.14, 1.38] | established regression |
| aggregate | 166→164 over 168 per arm | 0.80 [0.73, 0.88] | Band B, pinned |

Cost per run tracked the tokens (0.75 [0.70, 0.81] aggregate, 0.63 on bulk), so the saving is not a
token-accounting artifact; steps rose slightly (1.09 [1.04, 1.14]) while tokens fell.

`evalstats`' own verdict line reads "worse" because the pass count fell; the operator decided
(2026-12-02) that the pre-declared band rule governs and the verdict line is a pass-rate alarm. That
decision is recorded in the campaign manifest and in `ROUND1.md`, not retrofitted into the numbers.

**Loss included:** codemode is 25% dearer per solved task on small read-only work; the fixed
ninth-tool `mixed` gate then failed as well (`MIXED-RESULT.md`, `MIXED-R2-RESULT.md`), and the feature
was removed in 2026-12 — the eight-tool default is the whole surface again.
