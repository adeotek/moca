# codemode v5 — adaptive exposure (plan v1)

Status: **draft for signature.** No code written, nothing spent. Supersedes nothing; v4 remains the
shipped baseline (`feat/codemode-v4`, P0–P4 complete).

## 0. Why this plan exists

The v4 campaign measured two exclusive surfaces on two fixtures at 70 runs per arm per scenario, then
98 runs per arm on the losing cell (336 sessions, $6.66 of a $30 ceiling):

| cell | tokens/solved [interval] | read |
|---|---|---|
| v4-bulk (97-file mutation) | 0.74 [0.66, 0.83] | Band A — 26% cheaper per solved task, pinned |
| v4-triage (read-only join) | 1.25 [1.14, 1.38] | established regression — 25% dearer per solved task |
| aggregate | 0.80 [0.73, 0.88] | Band B, pinned at 168 |

Codemode pays for itself when one program replaces many calls and loses when the program is larger than
the work. It therefore ships **opt-in, bulk-only**, with the workload qualifier documented.

The obvious next question is the one the operator asked: **can moca expose the right surface per task
instead of making the user choose?** This plan answers it by measurement rather than by intuition, and
it starts from a structural problem that shapes every option below.

## 1. The constraint that decides the design space

**"Bulk vs small" is not knowable before the work is read.** `v4-triage` only looks small once you see
one join over 200 files; `v4-bulk` only looks bulk once you see 121 service files. Any switch thrown
before reading — by the model or by a heuristic in the host — is a guess. Designs differ only in *who
guesses* and *when the guess is corrected*.

Second constraint: **the tool block is part of the request, so changing the surface mid-run invalidates
the prompt cache.** A fixed mixed registry costs tokens on every request but never breaks the cache; a
surface that changes per turn buys correctness at the price of at least one cache reset per escalation.

## 2. The four designs

| id | design | who guesses | when | build cost | cache cost |
|---|---|---|---|---|---|
| **A** | both surfaces declared, model chooses | the model | before acting | low (registry + prompt rule) | none (fixed set) |
| **B** | progressive exposure, escalate on evidence | the host | after observing the work | high (per-turn surface) | one reset, one-way |
| **C** | intake classifier | the host | before reading | medium | none |
| **D** | user switch (`codemode.mode`) | the user | at session start | shipped | none |

**A is measured first** because it answers the only question that decides whether B is worth building:
*does the model self-select well?* If it does, A is the product. If it does not, that measurement is
what justifies B's complexity — and B's thresholds can then be predeclared instead of tuned by feel.

C is rejected as a switch and demoted to a prompt hint, because a wrong class-wide guess is worse than
no guess: it either forces a pointless program or forfeits a real saving, with no feedback path.

## 3. Decisions to sign

| id | decision | recommendation |
|---|---|---|
| **E1** | Build **A** first as an arm; build **B** only if A's self-selection share fails (§5). | yes |
| **E2** | In a mixed session the **eight direct tools stay fully functional**; the aggregate consent and the journal govern the codemode lane only. SPECS must say plainly that a mixed session has two write paths and that "one question for the whole batch" applies to codemode's lane, not to the session. | yes — but it dilutes a v4 safety property, so sign it explicitly |
| **E3** | If B is built: escalation is **one-way** (direct → codemode, never back), fires at most once per session (one cache reset), and its triggers are predeclared (§6), not tuned after a run. | yes |
| **E4** | Round 3 (A) is predeclared: n=70 per arm per scenario on both fixtures, same model, same checkers, bands on the upper bound, floor 63/70, one look. | yes |
| **E5** | Ship rule for A: mixed ships only if **triage tokens/solved ≤ 1.05** (parity, not the 1.25 penalty) **and bulk ≤ 0.85** (Band A preserved) **and** the model's share of direct-tool triage solves is ≥ 0.7. Failing any, A does not ship. | yes |

## 4. Phase P5.0 — the immediate, zero-risk part

1. Config comment in `internal/config/sample.jsonc` and the codemode block of SPECS §4: *"bulk
   multi-file work only; measured ~25% more tokens per solved task on small read tasks (rounds 1–2,
   336 sessions)."*
2. `test/evals/codemode-campaign/records/` gains a one-page `FINDINGS.md` that states the two-round
   result and the rule decision, so the numbers are discoverable without reading the campaign logs.

Acceptance: no behaviour change; SPECS mirror byte-identical; count pins green.

## 5. Phase P5.1 — arm A, the mixed surface

**What is built**

- A third mode value, `codemode.mode: "mixed"` (config decode is strict; a new value means defaults,
  validation, SPECS).
- Registry: the eight direct tools **plus** `codemode` (and `web`, already shared). Descriptions and
  schemas unchanged — the golden schema file must not move.
- System prompt: a new template `system-prompt-codemode-mixed.md` — the v4 mixed text plus one rule:
  *use a codemode program when the task will touch many files or join data across files; use the direct
  tools when it will touch a few.* No task-size heuristic in the prompt, no examples that leak the
  fixtures.
- Resume: `mixed` behaves like `off` for the donor-key refusals and like `on` for the journal and the
  stage lane (a mixed session may use codemode, so it needs the journal for the same reasons).
- Off identity untouched: `off` stays byte-for-byte, eight tools, no journal.

**Metrics beyond tokens**, all derivable from the transcript with a small script:

- **self-selection share**: of runs that solved the task, the fraction that used codemode at least
  once, per scenario. This is the number that decides E5.
- **surface churn**: runs that used both surfaces — evidence of thrash if it is high.
- **first-tool choice**: the first write-shaped call's surface.

**Acceptance**: `TestOffIdentity` and the eight-schema golden unchanged; a rehearsal leg `mixed-declares`
(registry order shows nine entries) and `mixed-both-work` (a program stages and applies, then a direct
`read` succeeds in the same session); SPECS §4/§10/§15 updated; count pins green.

## 6. Phase P5.2 — round 3 (measurement of A)

Predeclared before the run, in a new `manifests/round3.json` with `status: approved-for-spend` only
after the operator signs E4:

- arms: `off` (8 tools) vs `mixed` (9 tools), both on `opencode-go/deepseek-v4.1-flash`;
- scenarios: `v4-bulk`, `v4-triage`; 70 runs per arm per scenario; 280 sessions;
- expected cost at measured rates: **~$5** (off bulk $0.0436/run dominates);
- floor 63/70 per cell; bands on the upper bound, same arithmetic as v4;
- primary comparison: mixed vs off on tokens/solved, per scenario and aggregate;
- secondary, descriptive only: mixed vs on, to see how much of the exclusive-surface saving survives;
- **self-selection table** published with the result, whatever it says.

Decision rule, fixed now: A ships if E5's three conditions all hold. If triage lands between 1.05 and
1.25 the model is choosing *somewhat* better but not enough, and that lands in "build B", not "ship A".

## 7. Phase P5.3 — arm B, only if A fails

- Per-turn surface: the registry gains a `Promote()` that swaps the declared set to the codemode one,
  one-way, once per session; the writer must sync the new request shape and accept exactly one cache
  reset.
- Predeclared triggers (any one, evaluated after a completed tool batch): ≥8 successful direct calls of
  the same kind; or a `search`/`ls` whose result count ≥40; or ≥6 `edit`/`write` calls to paths sharing
  a directory prefix. A hint is appended to the tool result either way; the promotion is separate.
- Measurement is round 4 with the same fixtures, plus a **third** fixture whose shape is deliberately
  ambiguous (a medium task: ~20 files, one join and two writes) — because that is where an escalation
  mechanism either earns its complexity or does not.
- Acceptance: promotion fires at most once (pinned by a seam test), the cache reset happens exactly
  once (pinned by counting request-message hashes across turns), and no run both promotes and reverts.

## 8. What this plan does not do

- It does not revisit the v4 numbers or re-derive the bands.
- It does not make codemode the default for any mode; `off` stays the default and `mixed` is opt-in.
- It does not unify the two write paths in a mixed session (E2 says so explicitly).
- It does not claim that adaptivity helps. That is the hypothesis round 3 tests, and "the model
  self-selects badly" is a perfectly good result that saves us building B.

## 9. Gates (every commit on this line)

`go build ./...`, `gofmt -l .` empty, `go vet ./...`, `go test ./... -race -count=1`,
`TestSchemasFrozen`, `TestOffPromptIsByteIdentical`, the three count pins, the ACP rehearsal (now
seventeen legs with `mixed-declares` and `mixed-both-work`), SPECS mirror byte-identical, and the
fixture selftests unchanged.

## 11. PR gate (blocking)

Before any PR that puts codemode on `main`, **ask the operator explicitly about the Windows file
locking**: the `LockFileEx` writer lock and `flock.TryLock` are cross-built and probed at runtime but
were never executed on a native Windows host. The question to ask is whether a native Windows smoke
(start → stage → apply → resume, plus a second process refused) has been run, and if not, whether the PR
ships with that gap documented or waits for one. Do not open the PR without that answer.

## 12. Cost and time

| phase | cost | wall time |
|---|---|---|
| P5.0 | $0 | minutes |
| P5.1 | $0 (no billed runs) | a day of implementation and gates |
| P5.2 | ~$5 | hours of machine time |
| P5.3 | ~$8 (three fixtures, two arms) | days |

The ceiling for this line is **$30**, of which $6.66 was spent on v4. P5.2 at ~$5 leaves the remainder
untouched, which is deliberate: B's round 4 should not be funded out of A's result.
