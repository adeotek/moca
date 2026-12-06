# Codemode v4 re-review against main — 2026-12-06

**Verdict: request changes.** Fix the recovery, receipt and return-value defects before merge. Do not spend money on a new bulk comparison until the same verified solution passes the grader on both tool surfaces, the ledger accounts for completed repeat smokes, and the unmet predeclared campaign clauses are labelled.

**Scope:** `main` (`f280955`) to `feat/codemode-v4` (`2716505`), 68 commits and 486 changed paths. This is a review of the branch, not just of the last fix. Citations are to `2716505`. The experiments below used scratch files, Go test overlays or a loopback scripted provider. No source fixes or changes to the earlier reviews are included. Four independent read-only review passes (session/journal lifecycle, Windows/CI/skills, campaign instruments, codemode surface) corroborated the product findings and produced F9–F17; the parent re-verified the highest-risk ones (F9, F10, F11, plus F2/F3/F4/F5 earlier) with scratch probes and overlays, and spot-checked the citations of the rest in the current tree.

## Product findings

### F1 · High — recovery can discard valid evidence after a damaged interior record

`internal/session/journal.go:393–401` classifies a malformed **newline-terminated** record as a torn tail, even when valid records follow it. `readLocked` truncates the sidecar before validating the retained records (`internal/session/journal.go:330–356`). That is different from repairing an interrupted final append as specified at `docs/specs/codemode.md:322–330`.

**Observed:** a session-package test wrote `begin`, `intent`, `landed` through the real journal API, damaged the middle line in the scratch sidecar, then reopened it. Open succeeded, shortened the sidecar to one record and rendered `0 of 3 targets confirmed landed, 0 unknown, 3 not started`. The intact record confirming the first target was lost. This is not a claim that a normal crash produces interior corruption; it is what recovery does if it encounters it.

**Fix and pin:** distinguish an unterminated partial tail from corruption in the interior. On interior corruption, refuse reconciliation, preserve the original bytes and report the path. Keep the positive test for a genuinely torn final record; add a valid–damaged–valid case that checks both the error and byte preservation.

### F2 · Medium — a refused session delete can still remove the transcript

`internal/session/delete.go:39–60` unlinks the transcript **before** `DeleteChangesetJournal` tries to acquire the sidecar lock (`internal/session/journal.go:995–1005`). When only the journal is held, the caller gets `ErrInUse` after the transcript has gone. This also reaches ACP via `internal/acp/history.go:156–157`.

**Observed:** with the transcript writer closed and a journal handle holding a real `Begin`, `Delete` returned `inUse=true transcriptExists=false journalExists=true`. The existing test (`internal/session/journal_test.go:593–611`) keeps the writer open, so the *transcript* lock rejects the delete before the journal lock is tested. A normal live writer still has that protection; the failing case is independent sidecar contention.

**Fix and pin:** acquire both relevant ownership checks before the first unlink. Keep the transcript-first removal order *after* obtaining ownership, so a failed transcript unlink also preserves the journal. Repeat the test with only the journal held and assert that both files survive; release it and verify an ordinary delete succeeds.

### F3 · High — a singleton receipt can tell the user that an actual write did not happen

`internal/tools/stage.go:1279–1302` distinguishes confirmed, not started and unknown after a publication error. The receipt loses that distinction: `internal/tools/codemode.go:343–349` counts any singleton not in `landed` as discarded, and `:207–214,276–286` replaces the error with “the staged file was not applied” if a steer/cancel is pending. The batch equivalent already has three states (`internal/tools/stage.go:595–619`).

**Observed through the stage tool:** a scratch post-write bookkeeping hook changed the postimage before returning an error. The receipt said `class:"outcome_unknown"` **and** `discarded:1`. In a second run the hook queued a steer and returned an error without changing the postimage. The receipt said “the staged file was not applied” **and** `landed:["notes.txt"]`; disk contained the staged bytes. The earlier fix for an ordinary, confirmed post-write error is present. These are different branches.

**Fix and pin:** retain one per-target outcome even for a singleton. Derive the prose and counters from it; a stop can explain why work ended, not overwrite the facts of work already done. Cover confirmed and unknown outcomes with and without a pending stop. Likewise, do not summarize a stopped multi-target `outcome_unknown` via the “no staged file was applied” default (`internal/tools/codemode.go:265–275`).

### F4 · Medium — a read can skip an interior line and report complete coverage

`internal/codemode/local.go:338–362` skips a row that does not fit the byte budget but then accepts shorter rows. Completeness and the continuation footer depend only on whether the *last* row reached EOF. Both a disk read and a staged-image read use this function (`:278,305`).

**Observed:** a 27-line text file yielded 26 rows, ending with line numbers `25,27`, `complete=true`, no reasons and the footer `[lines 1-27 of 27]`. A script trusting the footer never asks for line 26. The direct reader also uses skip-and-continue (`internal/tools/read.go:118–123`); duplicating its behavior in a structured API does not satisfy the explicit coverage promise at `docs/specs/codemode.md:196–201`.

**Fix and pin:** end the returned page at the first row that cannot fit, continue scanning only for the total, and point the next offset at that row. Test the returned line numbers and the next page, not just the footer. A clipped line should not imply complete content coverage either.

### F5 · Medium — the completion serializer evaluates getters twice

`internal/codemode/engine.go:485–508` walks member values to reject nested non-JSON data and subsequently stringifies the original object. These are two observations, not one. **Observed:** returning an object whose `count` getter increments a counter produced `{"count":2}`. A second object with a BigInt member and a `toJSON` method returning its decimal string was rejected as `unserializable`, although ordinary `JSON.stringify` on the same shape succeeded. Rejecting an *unconverted* nested function or BigInt remains intentional.

**Fix and pin:** validate and capture the data that is actually serialized in one pass, or explicitly restrict the return contract to plain data and reject accessors without invoking them. Test access counts and `toJSON` alongside the existing plain-object and nested-function fixtures.

## Evaluation and platform verification

### F6 · High for evaluation — `v4-bulk` rejects verified codemode-on solutions

`test/evals/v4-bulk/check.sh:51–66` recognizes only an outer tool named `shell`. The on surface exposes `codemode` and `web`: its verifier invocation is a nested shell effect. The positive selftest authors only the direct `shell` shape (`test/evals/v4-bulk/selftest.sh:84–103`).

**Observed with the built binary:** supplied identical reference-solved trees and the same two-line final answer to both arms. A loopback provider asked each to run the real `python3 verify.py` using its own tool surface. Both runs exited 0, both returned the verifier's PASS, and the tree oracle accepted both. The direct checker exited **0**; the codemode checker exited **1** with `FAIL the transcript never ran the shipped verify.py`. The on receipt included `exit_code:0` and a completed `shell` effect. The checker, not the agent, produced the difference.

**Fix and pin:** give the grader arm-independent evidence of the verifier process and its result (for example, runner-owned verification instrumentation), not just an outer tool name or model-returned text. Retain the independent tree oracle, reject non-execution and verifier failure, and add real-transcript positive and negative controls for *both* arms. This prevents a fair **new** comparison; it does not recalculate or invalidate an archived ratio by itself.

### F7 · Medium — the third completed repeat smoke reuses a billing identity

`test/evals/codemode-campaign/run.sh:142–150` returns at the **first** matching result; it never learns the maximum later `seq`. `claim` increments that stale value (`:191–205`), while `ledger_state` collapses identical result keys (`:101–112`). The selftest reserves two smokes without completing either (`:286–290`).

**Observed without spend:** four sequential claim/result cycles for one smoke cell, each recording a synthetic $0.20 completion, allocated `1,2,2,2` and reported `$0.400000` completed rather than `$0.80`. The budget check therefore sees less spend than was recorded. The fixed cross-tag identity and funded-cell locking are not the problem here.

**Fix and pin:** scan the entire cell before returning its state and maximum sequence, under the existing claim lock. Complete at least three successive smokes and assert distinct identities, the full completed sum and refusal of the next over-ceiling claim.

### F8 · Medium — Windows gate holes: three false positives, one false failure, one dead smoke path

- **S3 byte identity:** `test/windows/win-test.ps1:294–307` decodes the target as text and compares with PowerShell `-eq`, which is case-insensitive. Running the predicate with `hello` before and `HELLO` after returned `True`. Compare raw bytes or file hashes, not decoded strings.
- **S4c containment:** `test/windows/win-test.ps1:371–378` starts with an empty orphan list, suppresses CIM query errors and marks an empty list PASS. Even absence of the observer prints PASS with a "not evaluated" detail. An unavailable observation is not evidence that the killed child exited. Require a successful query on Windows; report SKIP off Windows and keep it out of the verified count. Ideally observe the marked process before the kill as a positive control.
- **S2/S3 are coupled through the live model's exact output:** S2 accepts any case-insensitive `hello` (`win-test.ps1:275–280`) while S3's scripted edit needs exactly one case-sensitive `hello` (`scripted-provider.ps1:74`), so a model that writes `Hello` makes S3 fail with `old_string not found` instead of the journal refusal it claims to measure. The `full` scenario built to remove the model from the loop (`scripted-provider.ps1:19–21,54–62`) is never started — the harness runs only `s3` and `crash` (`win-test.ps1:291,329`).
- **S1 cannot distinguish "read, no journal" from "did nothing":** `win-test.ps1:262–270` asserts only sidecar absence and that a transcript materialized; a run that errors after the prompt still passes. Likewise `S2.retired` passes when the journal was never created at all (S3/S4 catch a fully disabled journal, S2 alone does not).
- **S4 quoting is incomplete:** the script notes `-ArgumentList` joins with spaces (`win-test.ps1:318–320`) and quotes only the `-p` prompt; `$scriptedConfig` lives under `[IO.Path]::GetTempPath()` (`:113,130`) and is passed unquoted in `$crashArgs`, so a TEMP path containing a space aborts the leg — a false failure.

These are defects in the **test verdict**, not demonstrations that the Windows kernel behavior is wrong. The PowerShell predicates were checked on Linux; the native run was not repeated for this review.

## Second-pass findings (F9–F17)

### F9 · High — a non-finite return becomes a successful `null` and the batch still lands

`internal/codemode/engine.go:485–493` (`__bad`) rejects `function`, `symbol`, `bigint` and cycles before serialization, but not `NaN`/`Infinity`; `JSON.stringify` renders them `null`, so `__done` reports `status:"ok", value:null` — the "never a silent null" contract at `docs/specs/codemode.md:162–166` is broken, and because a `null` return is a successful program, staged work still commits.

**Observed through the real engine:** `return 0/0` after `tools.stageWrite({path:"nan.txt",…})` returned `isError:false, "value":null` **and** `applied:[nan.txt]` with the postimage on disk. `NaN`, `Infinity`, `-Infinity` and `1/0` all behave the same; the existing tests cover cycles, BigInt and functions but not non-finite numbers.

**Fix and pin:** treat a non-finite number as unserializable in the completion walk (or in `decodeCompletion`'s Go-side validation), and cover `NaN`/`±Infinity` both alone and with a staged batch.

### F10 · High — one failed journal sync wedges every later mutating call, with the wrong remedy

A `Landed`/`EffectOutcome` write failure marks the journal `broken` (`internal/session/journal.go:567–568`); the tool logs it and returns success (`internal/tools/write.go:74–76`); `AppendWithJournal` then appends the durable result but its failed `Finish` closes the journal (`internal/session/journal.go:1062–1066`); and the outer `Retire` no-ops because the handle holds no lock (`internal/session/journal.go:613–615`, `internal/agent/agent.go:641–648`). The non-terminal sidecar stays on disk, so the next mutating call's `Begin` refuses `ErrJournalPending` (`internal/session/journal.go:475–481`) with the remedy "another process holds this one" — which is false; there is no other process.

**Observed with the `journalSync` failure seam:** `Landed` failed, the result appended durably, `Retire` no-oped, and the next `Begin` returned `an unfinished changeset journal exists for this session`.

**Fix and pin:** when the outer result is durable, retire the journal even if `Finish` failed; make the refusal remedy cause-specific (broken local write vs another process). Pin it with the `journalSync` seam on `Landed`.

### F11 · Medium — the stage frame cap makes the documented 512 KiB whole-file image unreachable

The guest request frame is 65,536 bytes (`internal/codemode/abi.json:49`, `internal/codemode/prelude.js:129`) while the per-file stage image bound is 512 KiB (`internal/tools/stage.go`; `docs/specs/codemode.md:190`). The 512 KiB test calls `lane.stageWrite` directly (`internal/tools/stage_test.go:241–247`), bypassing the frame, so the advertised whole-file bound cannot be reached through the documented `stageWrite({path,content})` API.

**Observed:** a 70,000-byte `stageWrite` returned `class:"limit", "the request frame is 70083 bytes; the limit is 65536"`; 60,000 bytes staged fine.

**Fix and pin:** either raise the frame limit for stage calls or document that whole-file images must be chained (`stageWrite` for the first 64 KiB, then `stageEdit`), and add a real guest-frame test at the advertised bound.

### F12 · Medium — mode on + yolo drops the guest's read-only roots

`permissions.Unjailed` implements only `Resolve` (`internal/permissions/yolo.go:15–29`); `ExtraRoots` is populated only when `Env.Paths` implements `ReadRoots` (`internal/tools/codemode.go:156–160`), and `applyMode` swaps `Paths` to `Unjailed` under yolo (`internal/agent/mode.go:89–92`). The mode-on prompt names skill/prompt/spill paths (`internal/agent/system-prompt-env.md`), so under yolo the guest's `tools.read` refuses exactly the paths its own prompt lists (`internal/codemode/local.go:546–559`), while the direct read tool still reaches them.

**Fix and pin:** give `Unjailed` the same read-root capability as `Jail` (or fall back to the session roots in `codemodeTool.Run`), and pin a yolo mode-on read of a skill file.

### F13 · Medium — an existing ask-write target cannot be stage-edited even though direct edit can

`preimage` refuses any **existing** `outside` target before the tracked-read check (`internal/tools/stage.go:242–245`), so an existing file under an ask-write root never becomes a stage target. The singleton path does ask (`askOutsideWrite`, `internal/tools/tool.go:282–323`) — but only for absent files, because `preimage` never returns one. Probed on both paths: the direct `edit` applied with one approval; `stageEdit` refused with "exists outside the workdir; a stage target there needs a tracked read".

This contradicts the singleton promise that the ordinary outside-root and config questions are preserved (`docs/specs/codemode.md:225–229`).

**Fix and pin:** allow an existing ask-write target through the same tracked-read + approval the direct tool enforces, or narrow the spec text to "only new outside files can be staged".

### F14 · Low — the CI flock step can pass without running a test

`.github/workflows/ci.yml:146–147` runs `go test ./internal/flock` with no `-v`/PASS-line guard, unlike its three neighbours whose comment says each named step asserts the test's own PASS line (`ci.yml:125–127`). Renaming or build-tagging `internal/flock/lock_test.go` makes the step print `? … [no test files]` and stay green. None of the four steps pass `-count=1`, so a cached result replays its PASS line.

**Fix and pin:** add the PASS-line grep and `-count=1` to all four named steps.

### F15 · Low — the containment guarantee has a narrow pre-assignment gap

`containProcess` runs only after `cmd.Start()` (`internal/tools/shellrun.go:60–70`, `internal/tools/shellrun_contain_windows.go:91–118`), so a child's descendants created in the Start→assignment window are not in the job and are never killed, without even the `containment: unavailable` log that `docs/specs/codemode.md:478–480` uses to disclose the assignment-failure path. The claim "the call's whole tree never outlives the call" (`codemode.md:464–468`) is slightly stronger than the code. Both Go tests and S4 exercise only a slow-starting parent.

**Fix and pin:** suspend-assign-resume, or document the gap; a test that spawns during the window would pin the chosen behavior.

### F16 · Medium — two predeclared campaign clauses remain unmet and unlabelled

The manifest's mechanism check requires "a confirmed multi-target commit and a later verification" (`test/evals/codemode-campaign/manifest.json:84–87`), but `requiresMultiTargetCommit:false` (`:106`) means the runner never enforces it — and the billed `-p` cohort exercised no aggregate consent at all (`docs/specs/codemode.md:488–491`, `ROUND1.md:29–34`). The predeclared quality-floor rule is "both arms >= 63/70 **and** passes(on) >= passes(off)" (`manifest.json:48–52`); the recorded counts fail the second conjunct (70→69 and 96→95). `codemode.md:532–534` records the reliance on the floor and the operator's rule decision, but neither the unenforced mechanism check nor the failed conjunct is labelled as failed anywhere.

The archived token ratios remain valid as surface-level measurements; this is about the campaign record matching its own predeclaration.

**Fix and pin:** label both clauses failed (or explicitly waived by the operator) in the campaign records, and either enforce `mechanismUse` in `run.sh` or remove it from the manifest.

### F17 · Low — docs, config and message drift

- `docs/specs/SPECS.md:7` still says "Last updated: 2026-11-21 · current version v0.8.5" against v0.9.0 content and `CHANGELOG.md:3`.
- `README.md:279–280` says `write`/`edit` are reachable "inside the program"; `codemode.md:137–139` correctly says they are not guest methods.
- `codemode.md:177` says only `timeout_ms` can *lower* the deadline, while the band is 1–30 s and a supplied 30 s raises the 10 s default (`codemode.md:185`; `internal/codemode/engine.go:71–75`).
- An unknown config key's error carries no `line:col`: `withPosition` handles only `*json.SyntaxError`/`*json.UnmarshalTypeError` (`internal/config/config.go:669–687`), while the codemode spec promises positions (`codemode.md:25–26`) and `internal/config/codemode_test.go:52–54`'s comment claims one without asserting it.
- The `budget` class is host-accepted (`internal/codemode/host.go:95–105`) and raised by the stage lane (`stage.go:250,272`) but absent from the documented class enumeration (`codemode.md:169–173`).
- Resume wording: the donor-header message says "this build has no codemode surface" (`internal/agent/resume.go:69`) although this build declares `exclusive-surface/1`; the mode-mismatch message says "Restore the build" where "resume with codemode.mode on" fits (`resume.go:79–81`).
- `Local.search` maps any context error to class `timeout` (`internal/codemode/local.go:456–459`), so a user cancellation reads as a deadline.
- A steered/cancelled program that catches the stop and returns an unserializable value is reported failed rather than stopped (`engine.go:583–600`; `internal/tools/codemode.go:194–202`).
- On-mode journal refusals omit the shared no-retry remedy that direct calls carry (`stage.go:996`, `codemode.go:522` vs `directjournal.go:79`).
- A deferred TUI session skips the start-time journal-ownership probe (`internal/agent/start.go:508–517`, `cmd/moca/tui.go:126–131`); the first `Begin` still fails closed, so this is contract drift, not data loss.
- A multi-file stage asks the user before checking that the required journal exists (`stage.go:644–679` preflight vs the question at `:1128–1137` and the refusal at `:1153–1155`).
- `win-test.ps1` hard-requires `mise` (`mise trust`, `mise run build`); the Makefile's no-mise fallback is not honored there.

## What the fix wave did resolve

- The ACP mode-on MCP-search rehearsal now passes. The previously failing fixture is no longer a blocker.
- Both header readers accepted a real writer-created **1,100,000-byte** prompt at this head; the narrower journal limit from the earlier review is gone (`internal/session/journal.go:206–221`).
- Failed receipts now name confirmed singleton writes and no longer count those writes as discarded in the ordinary failure path. `unserializable` is now a status rather than also being emitted as the error class (`internal/tools/codemode.go:320–349`).
- The Windows lock opener now requests delete sharing (`internal/flock/lock_windows.go:33–46`). That addresses the source-level cause of the earlier remove-while-open failure; cross-compilation is not native execution.
- The funded claim is now locked, the ledger key includes the tag, and on-arm reconciliation rechecks the transcript before accepting the measurement (`test/evals/codemode-campaign/run.sh:101–112,187–215,320–333`).

## Checks run and limits

| Check | Result at `2716505` |
|---|---|
| `make test` (race suite), `make vet`, `make build` | Passed |
| `bash test/evals/acpc/run.sh` and ACP, context, skill and goal gates | Passed |
| Windows cross-vet/build, Darwin cross-build, counts-tag test | Passed; not native Windows execution |
| Ordinary eval checker selftests, `v4-bulk` and `v4-triage` selftests | Passed; F6 is outside their positive-control coverage |
| `bash test/evals/codemode-campaign/run.sh --arm on --self-test` and `python3 test/evals/codemode-campaign/validate.py` | Passed (the runner requires `--arm`; a bare `run.sh --self-test` prints usage and exits 2, which is harness misuse, not a defect) |
| Four independent read-only subagent review passes over the same range | Completed; corroborated F1–F8 and produced F9–F17 |
| Targeted subagent test runs (session/agent/tools/skills/flock packages, selected patterns) | Passed |
| Ledger re-derivation (gitignored `test/evals/results/campaign-ledger.jsonl`) | 406 result rows, funded completed `$9.672081`; per unique identity `$6.620189` over 336 keys — the F7 undercount reproduced independently |
| `python3 scripts/ci/check-agent-authors.py --range main..HEAD` | Passed for all 68 commits |
| `git diff --check main...HEAD` | Two whitespace findings only: `internal/codemode/reactor/LICENSE.quickjs-ng:2` and `test/evals/codemode-campaign/ROUND2.md:71` |

Not independently exercised: a native Windows job-object/lock run, a clean rebuild with the pinned reactor SDK, or the real-key ship gate. No billed model calls or campaign reruns. This report does not imply a release sign-off.
