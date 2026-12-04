# P4 execution work order (2026-12-01)

Status: **historically superseded — this is the pre-execution record.** The manifest is
`approved-for-spend` and rounds 1–3 have run; the numbers live in `ROUND1.md`, `ROUND2.md` and
`ROUND3-JOURNAL.md`. This file is kept because it records what was verified before the first billed
session, not as current state.

## Verified instrument contract (read from the harness, not assumed)

`test/evals/run.sh` (424 lines) is **discovery-based**: every directory under `test/evals/*/` that
contains `prompt.txt` is a scenario, in `for d in "$EVALS"/*/` order. A scenario dir provides:

- `fixture/` — the repo, copied in and committed as the base (`fresh_repo`: `cp -r "$EVALS/$1/fixture/."`)
- `prompt.txt` — the task
- `check.sh` — run **in the repo**, exit 0 = pass, `SESSION` env = newest transcript; the check body is
  dot-sourced (an undefined helper is an error by design), `VARIANT` is `off`/`on`
- optional `sessions.txt` for multi-session scenarios

Oracle CLIs (already implemented and selftest-green):

- `v4-bulk/oracle.py --fixture <dir> --candidate <workdir> [--expected-out <dir>]`
  exit 0 prints `PASS 121 files, 97 changed, <n> compared`
- `v4-triage/oracle.py --fixture <dir> --answer <file> [--worktree <dir>] [--emit]`
  `--emit` prints the expected `matches=<n>` + sorted rows; `--answer` grades the exact spelling;
  `--worktree` grades byte-identical read-only behaviour

Gaps found:

1. `v4-triage/` has `catalog/`, not `fixture/` — the harness needs `fixture/`. Add `fixture` as a
   committed relative symlink to `catalog` (cp -r with the trailing `/.` dereferences it) rather than
   duplicating 200 files; confirm `fresh_repo` copies through it.
2. `v4-bulk/` has no `prompt.txt` and no `check.sh`; `v4-triage/` has `prompt.txt` but no `check.sh`.
3. No campaign runner, no reservation ledger, no run-order script exist (the manifest named them).
4. `run.sh` has no arm selection for the campaign beyond the corpus-wide `-c on` → `config.on.jsonc`.

## Steps (in order; stop if any fails)

1. **`v4-bulk/prompt.txt`** — the requirements file already states the shape; the prompt must ask for
   the staged bulk change and nothing else, and must not name the oracle's derivation.
2. **`v4-bulk/check.sh`** — `python3 "$EVALS/v4-bulk/oracle.py" --fixture "$EVALS/v4-bulk/fixture"
   --candidate "$PWD"`. The oracle already grades the full tree, so the checker adds no logic.
3. **`v4-triage/check.sh`** — extract the final assistant text from `$SESSION` using the existing
   `_lib` answer-text helper (the `writeup` scenario is the precedent), write it to a temp file, then
   `python3 "$EVALS/v4-triage/oracle.py" --fixture "$EVALS/v4-triage/fixture" --answer <tmp>
   --worktree "$PWD"`. Fails closed without a transcript.
4. **Selftest both** with `bash test/evals/run.sh --selftest`; both must fail on the untouched fixture
   and pass on their reference (`ref/direct.go`, `ref/triage.py`), and the triage checker must fail on
   a wrong answer and on a written worktree.
5. **Campaign runner** `test/evals/codemode-campaign/run.sh`:
   - fixed run order written into the ledger before the first billed call (pre-reservation), one
     ledger line per planned session: scenario, arm, run index, reserved estimate;
   - arm selection: `off` → `config.jsonc`, `on` → `config.on.jsonc`, both on
     `opencode-go/deepseek-v4.1-flash` (the model pin is not negotiable);
   - 70 runs per scenario per arm over the campaign scenarios; the corpus-wide floor is 63/70;
   - hard ceiling: refuse to start a session whose reservation would cross the ceiling, and stop the
     campaign rather than warn; never top up;
   - per-session record: tokens in/out, cache read/write, steps, cost, wall time, pass/fail from
     `check.sh`, plus the `effects`/`batch` envelope fields the analysis needs.
6. **Smoke (2 sessions, ~$0.01)** — one v4-bulk and one v4-triage on the `on` arm, and verify the
   record actually contains cost, tokens, cache efficiency and the envelope. No smoke, no campaign.
7. **Flip `status` to `approved-for-spend`** in `manifest.json` and `validate.py` must still pass.
8. **Run the campaign once.** One look, no re-runs of failed sessions, no post-hoc gate relaxation.
   Then `go run ./test/evals/evalstats -compare` against the off arm with the pre-declared bands.

## Smoke findings (2026-12-01) — read before touching the runner

The smoke ran (`--arm on --scenario v4-triage --smoke`, one session, $0.0172, 29 steps, cache eff 0.95,
recorded `smoke:true` in `test/evals/results/campaign-ledger.jsonl`). The **instrument records what the
analysis needs** — cost, input/output, cache read/write and efficiency, steps, seconds, files. But it
also proved the arm does not exist:

1. **`-c on` is not the codemode arm.** `run.sh` maps it to `VARIANT=on` → `config.on.jsonc`, which is
   the **skills self-managed** arm and pins **`opencode-go/glm-5.3-flash`** — not the campaign model —
   and contains **no `codemode` key**. The smoke therefore ran with codemode OFF (27 `shell`, 2 `ls`,
   zero `codemode` calls) on a model the model rule forbids. That was my error in writing the runner,
   not the harness's: `-c` was never an arm switch.
2. **The two arm configs the manifest names (`arms/off.jsonc`, `arms/on.jsonc`) were never written** —
   the manifest still says `status: to-be-written-in-P1`. Until they exist with
   `"codemode": {"mode": "off"|"on"}` and `"model": "opencode-go/deepseek-v4.1-flash"`, no campaign run
   is meaningful.
3. **v4-triage grades exact spelling** — the smoke's answer was *correct* (`matches=41` + the right
   rows) but preceded by prose, and the checker failed it, as the prompt's "nothing else" demands.
   That is an honest fail, but it means the scenario also measures instruction-following; decide
   BEFORE the funded run (and identically for both arms) whether that is the intended measurement, or
   whether the prompt should permit a prose preamble. Do not relax it after seeing results.

Fix order: write `arms/off.jsonc` and `arms/on.jsonc` (deepseek pin + codemode mode), teach the runner
to select a config path explicitly (`--config`), re-smoke (expect a `codemode` tool call), then flip the
manifest.

## Cost note (important)

The corpus baseline on this model was **$0.0033/session** (48 sessions, $0.16). The campaign's $28
estimate assumed long programs with staged batches and MCP calls. If the smoke lands near the corpus
baseline, 280 sessions cost **under $1** and the binding constraint is time, not money — which makes a
larger n affordable and the B/C band narrower. Decide n from the smoke's measured cost, not from the
pre-funding assumption, but **write the n into the manifest before the funded run** (changing it after
seeing results is exactly the post-hoc move the gate forbids).

## Housekeeping

- `git add -N` any new Go file before the count pins; the AGENTS pin counts `git ls-files`.
- Every SPECS edit requires the self-knowledge mirror re-copy (`cmp` must be clean).
- Nothing in this campaign touches `.env`; the apiKey stays `env:` indirection and no key may appear
  in any record, transcript or log — the existing leak scan stays in the pass cleanup.
