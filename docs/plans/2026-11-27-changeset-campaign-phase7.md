# Changeset campaign (plan v7 phase 7) — what it measured

Status: **run. 70 valid runs across two sizes, $1.05. The changeset surface lost to the
status quo on every axis, at both sizes.**

> **Correction appended 2026-11-29.** Two claims below do not survive audit: the additive cohort is
> **39/45**, not 39/50, and the no-shell "placement" result measured **local versus remote hashing**,
> not the surface. The ratio `0.65 [0.55, 0.77]` is **withdrawn**, not reinterpreted. See
> "Correction: the no-shell placement claim is withdrawn" at the end; where the two disagree, the
> correction governs.

## Design

Three arms per scenario, model pinned to `opencode-go/deepseek-v4.1-flash`, binary built with
`-tags codemodecarry` so every row carries the request counter:

- **cm-off** — control: codemode absent, the session's nine-tool surface.
- **cm-workspace** — read-only workspace (nine tools, `stageEdit` absent).
- **cm-workspace-edits** — writable workspace (`stageEdit` present, host applies after the program).

Ten runs per cell over `changeset-pins` (25 files, 20 targets) and `changeset-registry` (22 plugins,
18 pages), then five runs per cell at scale: `changeset-scale`, the same join as pins over 121
services / 124 files / 96 targets.

## Results

| size | scenario | arm | pass | steps | $/run |
|---|---|---|---|---|---|
| 25 files | pins | cm-off | **10/10** | **14.6** | **0.0101** |
| 25 files | pins | cm-workspace | 9/10 | 16.5 | 0.0115 |
| 25 files | pins | cm-workspace-edits | 10/10 | 17.3 | 0.0135 |
| 22 files | registry | cm-off | **10/10** | **17.3** | **0.0078** |
| 22 files | registry | cm-workspace | 9/10 | 17.3 | 0.0086 |
| 22 files | registry | cm-workspace-edits | 9/10 | 21.0 | 0.0102 |
| 124 files | scale | cm-off | **5/5** | **20.0** | **0.0344** |
| 124 files | scale | cm-workspace-edits | 2/5 | 31.6 | 0.0525 |

Aggregate: control 25/25 passing, codemode arms 39/50. Control cheaper per run at every size, and
the gap widens with size (50 % more expensive, 58 % more turns at 124 files).

## The failures are the surface's own rules

All five codemode failures are one of two things, and both are workflow, not capability:

- 4 × "`verify.py` ran, then codemode changed the tree" — the model staged a batch after its last
  verification and never re-verified.
- 1 × "no successful `verify.py` run in the transcript" — it never got to verification at all
  (exit 3).

No run failed because the staging API refused an edit or produced wrong bytes. The mechanism works;
the discipline it demands — stage everything, then verify once — is what the model does not reliably
keep.

## What this means

**The request-floor argument that motivated the surface does not survive contact with a model.**
The hand-written feasibility harness said codemode needed 2 requests where shell needed 3. A real
model needs ~15–20 requests either way, because it batches several `edit` calls per turn and never
pays the per-file turn cost the argument assumed. At 96 targets the control still wins: one shell
loop or a handful of batched edits beat a staged program on turns, tokens and dollars.

That is a decisive result about *placement*, not about the code: where a shell exists, codemode is
a more expensive way to do what the model already does well. Where a shell does not exist — the
no-execution deployment the workspace surface was built for — it is the only way to write many files
at once, and no eval can measure that against an alternative that isn't there.

## What the campaign cost and what it found besides the verdict

$1.05 for the valid runs; ~$1.0 was spent on three earlier attempts that were void because of harness
defects, all fixed and now covered:

1. `python3` was not in the shell allowlist, so no run could ever run the required verification.
2. The grader crashed on `content: null` (a turn that only calls tools), losing every failure reason.
3. The grader counted the legacy entry among untouched services, rejecting a correct answer.
4. `_lib/trial.sh` declared `local work` for the request counter, shadowing the trial's workdir:
   `cd 18` → the checker never ran, and 60 runs reported "no session".

A 0/N arm is a harness smell first and a result second; that is the lesson worth carrying forward.

## What is untested

- Whether a single clause in the edits description ("stage everything, then verify once, after the
  host applies") converts the four ordering failures. Five runs per arm would answer it for ~$0.25.
- Whether the surface wins where the alternative is a read-only session: that needs a scenario whose
  control arm genuinely cannot write, which no current fixture provides.

## Follow-up 1: the discipline clause (description only)

`stage every edit in this program; the host applies the batch when it returns, so verify after it
returns, not before.` — added to the frozen `stageEdit` description (still inside the 768 B variant
cap), five runs on `changeset-scale`, same binary tags, same model:

| arm | pass | turns | $/run |
|---|---|---|---|
| control (no codemode) | 5/5 | 20.0 | 0.0344 |
| codemode, before the clause | 2/5 | 31.6 | 0.0525 |
| codemode, after the clause | **4/5** | **27.6** | **0.0372** |

The clause fixed most of the ordering failures (one remains: verify, then stage more). Turns −13 %,
cost −29 %, and the arm is now within 8 % of the control on cost — but still behind it on pass rate
and turns. A description cannot make it cheaper than doing the work directly.

## Follow-up 2: the placement test (`changeset-noshell`)

The claim the surface could still make is not "cheaper than shell" but "the only multi-file write
path where nothing executes". New pilot scenario: 61 services, 46 targets, two arms, and **neither
arm may run a command** (`shell.allow` holds one no-op). The grader skips the verification rule for
this scenario by name — neither arm can verify, so grading on it would fail the control by
construction.

| arm | pass | turns | tokens | $/run |
|---|---|---|---|---|
| control: edit/write only | 5/5 | 28.2 | 1.06 M | 0.0348 |
| codemode: one staged program | **5/5** | **23.4** | **0.73 M** | **0.0272** |

**Codemode wins where there is no shell**: −17 % turns, −31 % tokens, −22 % cost, same 5/5. It is the
only arm in the whole campaign that beats the status quo on every axis, and it does so in exactly the
deployment the surface was designed for.

## The two results together

The surface's value is conditional and now measured in both directions:

- **With a shell available**: it is a slower, more expensive way to do what the model already does
  well (25/25 control vs 39/50 codemode across sizes).
- **Without a shell**: it is the cheapest correct way to write many files at once (5/5, −22 % cost).

That is a placement argument, not a performance one, and it is the argument the feature should ship
on: the writable workspace is for sessions that cannot execute — sandboxed, locked-down, or
review-only deployments — not for replacing `edit` in sessions that can.

## Follow-up 3: the discipline problem was the grader (and the fixture)

The one surviving "verify, then change" failure turned out not to be the model: its transcript shows
`python3 verify.py` → ok → two refused `git status` calls → a **read-only** codemode script that only
recounted the targets. `MUTATIONS` held `"codemode"` wholesale, so any script counted as a tree
change. The rule now matches the surface's real capability: a codemode call is a mutation exactly
when the program contains `stageEdit`, the only write the guest has (matched in the source, so
dynamic access still counts).

Fixing that exposed a fake test: the selftest arm for "rejects a verify before the last edit" used
`codemode({"code": "return 1;"})` as its stand-in for a mutation — a no-op script, not a change. It
had been passing for the wrong reason. The fixture now uses a real `edit`, and the twelve arms are
green under the sharper rule.

Under the corrected rule, `changeset-scale` / cm-workspace-edits at n=8: **7/8**, 30.2 turns,
$0.0475/run. The single failure is an ordinary content error (`svc-053` length differs), not a
verifier artefact. The control stays ahead (5/5, 20.0 turns, $0.0344) — where a shell exists, the
surface is still the slower way to do the same work.

## Follow-up 4: the placement result, pinned

`changeset-noshell`, thirteen runs per arm, same model, no execution in either arm:

| arm | pass | turns | tokens | $/run |
|---|---|---|---|---|
| control (`edit`/`write` only) | 12/13 | 28.2 | 987 k | 0.0334 |
| **codemode (one staged program)** | **13/13** | **23.4** | **726 k** | **0.0278** |

`evalstats -compare` (stratified bootstrap, 13 runs/arm, cv 30 %, `need n` 7 — **pinned**):

- tokens/solved **0.65 [0.55, 0.77]**
- cost/run **0.83 [0.77, 0.89]**
- steps **0.83 [0.73, 0.94]**

Every interval sits entirely below 1.00 with passes 12→13: the codemode arm is cheaper in tokens,
cheaper in dollars and shorter, and it also passed the run the control failed. This is the one arm in
the whole campaign that beats the status quo on every axis.

## The pin, in one line

**Where a shell exists, codemode loses (25/25 control vs 39/50, and 7/8 vs 5/5 at scale). Where no
shell exists, codemode wins by a measured 17–35 % (13/13 vs 12/13, pinned at 13 runs/arm).**

The writable workspace ships on that placement: sessions that cannot execute, not sessions that can.

## Follow-up 5: the staged content (P0), and why it stopped there

`stageEdit` now returns the post-edit image (`content`, `bytes`, `sha256`, `truncated`) so a program
can check its own work before the host applies. Measured against the same arm without it:

| read | base (n=8) | with content (n=13) | ratio [CI] |
|---|---|---|---|
| passes | 7/8 | 13/13 | — |
| tokens/solved | 1.44 M | 1.35 M | 0.82 [0.61, 1.18] |
| cost/run | $0.0475 | $0.0443 | 0.93 [0.72, 1.30] |
| steps | 30.2 | 29.9 | 0.99 [0.83, 1.21] |

Underpowered (cv 32 %, `need n` 126). The base arm's single failure was a content error the returned
content would have caught — the mechanism hit exactly the failure class it was built for — but one run
is not evidence, and the cost and turn intervals straddle 1.00.

**Verdict: the phase failed its predeclared gate, so the wider primitives (`writeFile`, `rename`,
`delete`, `exec`) are not built.** Pinning the cost effect honestly would cost ≈ $11, more than the
phase's whole cap. Where codemode is worth shipping is unchanged and pinned: `changeset-noshell`,
0.65 tokens/solved [0.55, 0.77] with 13/13 against the control's 12/13.

---

## Correction: the no-shell placement claim is withdrawn (2026-11-29)

This section supersedes the "Follow-up 4" result and the placement recommendation that follows it.
It changes no raw outcome: every number below comes from the retained transcripts and the metrics
files named in the label, re-read on 2026-11-29.

### 1. The count was 39/45, not 39/50

The additive cohort is three cells, two of them ten-run **pairs** of scenarios and one five-run scale
cell:

| Cell | Pins | Registry | Total |
|---|---|---|---|
| `campaign.p7c-workspace` | 9/10 | 9/10 | 18/20 |
| `campaign.p7c-workspace-edits` | 10/10 | 9/10 | 19/20 |
| `campaign.p7d-workspace-edits` (scale) | — | — | 2/5 |
| **candidate** | | | **39/45** |
| `campaign.p7c-off` / `p7d-off` (control) | | | **25/25** |

"All five codemode failures" above is also wrong: there are **six** across the three cells (2 + 1 + 3).

### 2. The no-shell cell never applied a batch

Twelve transcripts per arm are retained (the 13th run keeps its metrics row only). Counted from the
tool uses paired with their results:

| | candidate (`cm-workspace-edits`) | control (`cm-off`) |
|---|---|---|
| `codemode` calls | 102 (74 non-error) | — |
| `changeset applied` receipts | **0** | — |
| discard receipts | **12** (one per run) | — |
| `edit` | 961 (904 succeeded) | 782 (782) |
| `write` | 200 (184) | 187 (187) |
| `web` | 0 | **1,135** (1,126 succeeded), 93–102 per run |
| `shell` | 7 (0 succeeded) | 49 (1 succeeded: the allowlist's `true`) |

So the candidate solved the task with ordinary edits and writes while **every staged batch was
discarded** — headless `-p` in ask mode has no approver, and the arm was never able to land one. The
0.65 tokens/solved ratio therefore describes two arms that both used direct tools, one of which also
wrote a program per run and had it thrown away.

### 3. What the difference actually measured

The fixture requires SHA-256: the tag is the first seven hex characters of `sha256("salt:name:replicas")`
(`changeset-scale/prompt.txt:6`, and `fixture/verify.py:30` derives each `releaseId` the same way). The
candidate had `sha256` locally in its prelude; the control had no local digest and spent ~94 `web`
calls per run asking a remote API. The measured gap tracks **that primitive**, not the surface.

### 4. What survives, and what does not

- **Does not survive:** "where no shell exists, codemode wins on tokens per solved task", the
  `0.65 [0.55, 0.77]` interval, and the recommendation to ship on that placement.
- **Survives:** the additive surface loses to the status quo wherever a shell exists (25/25 control,
  39/45 candidate; at scale 5/5 against 2/5, and later 7/8 with one genuine content failure). The
  corrected grader reading — a `codemode` call is a mutation only when the program stages an edit —
  changes no outcome here.
- **Untested:** an *exclusive* surface, and a fair no-shell comparison. Both need a driver that can
  approve a batch (ACP, not `-p`) and a fixture that does not reward a primitive one arm lacks.
  `docs/plans/2026-11-27-codemode-v4-exclusive-surface-v10.md` specifies exactly that (P0b, §7.1).

The lesson to carry: an arm that cannot apply its own output is not a treatment, and a fixture that
forces a digest is not a fair test of a surface.
