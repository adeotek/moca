# Branch review: `feat/codemode-v4` vs `main`

**Recommendation: request changes.** Fix session compatibility and file-commit correctness before merging. Treat the archived token ratios as measurements of the recorded runs, not proof that the advertised ACP approval/batching mechanism produced them. The default Go suite is green; the repository's ordinary eval selftest is not.

**Scope:** local `main` and its merge base were both `f2809553e95b27a9e0f896179652cd7e07601324`; reviewed head `58a13eda805a532bc0af06d4a762204b5d84aa79`, 2026-12-04. The starting worktree was clean. The range is 52 commits, 470 changed paths (+30,242/−744), including generated fixture trees, the embedded reactor, the knowledge graph and documentation mirrors. References are to this head unless marked otherwise. Findings below propose changes; none was applied. Four parallel read-only review passes (session/agent, tools/mcp, codemode engine, docs/records) ran alongside this review; their confirmed findings are integrated below with per-finding verification tags.

## Product correctness

### R1 · High — valid sessions with a large system prompt stop resuming, even with codemode off

`internal/agent/resume.go:62–65` adds a second header reader to every resume. `internal/session/header.go:27–30` uses the default 64 KiB scanner and turns *any* scan failure into “empty session file”. The header contains the frozen prompt; global and project instructions alone can each contribute 32,000 bytes (`internal/skills/instructions.go:10–39`). The journal refuses any header line over 1 MiB (`internal/session/journal.go:213–218`), also on the direct-tool path. A scratch probe created valid transcripts with the production writer. At 70,000 prompt bytes `session.ReadFile` succeeded but `ReadRawHeader` reported “empty session file”; at 1,100,000 bytes the journal also refused “header line is too long”.

**Fix and test:** share a header reader with a limit consistent with the normal transcript reader, preserve underlying I/O errors, and extract the typed and raw fields from the same bytes. Round-trip a pre-feature off session with a >64 KiB header through resume and a >1 MiB header through a journaled call; malformed/truncated input must still fail with the right reason.

### R2 · High — singleton staged edits can resurrect a file another process deleted

`internal/tools/stage.go:1190–1228,1257–1264` skips the batch's captured-preimage revalidation and calls the ordinary upsert. `ReadTracker.Check` accepts a currently absent file (`internal/tools/readtracker.go:85–89`); `publish` then uses `os.WriteFile` (`internal/tools/filechange.go:101–110`). In a scratch directory I staged an edit to an existing `a.txt`, removed it before `apply`, and got success: the file was recreated with `new`, and the receipt said `Created:false`. This isn't merely an inaccurate message: the user's concurrent deletion was undone.

The singleton path also never uses the batch's `O_EXCL` create: a staged **create** whose target appeared between stage and apply is refused only if the appeared bytes were never read this session — a file whose bytes match an earlier read in the same session sails through `Check` and is overwritten by `w.commit` (`stage.go:1209,1225`), the exact case `commitCreate` exists to prevent on the batch path (`stage.go:1160–1161`).

The same path also skips the batch's parent revalidation and the edit investigation guard: a parent directory swapped for a symlink between stage and apply writes through the stale string path, and a staged `stageEdit` lands while `investigationRefusal` applies — a state where the direct `edit` tool refuses (`stage.go:1190–1243` vs the batch's `revalidate`/`checkParents` at `:907–922,1150` and `internal/tools/edit.go:50–55`).

**Fix and test:** revalidate the captured identity/absence at the singleton commit boundary; use exclusive creation for an absent target and refuse a disappeared or replaced edit target. Verify the actual postimage before writing `Landed` or returning its digest, as the batch and direct journal paths do. Test a deletion, an intervening creation, and a postimage mismatch; none should yield a confirmed receipt for bytes that weren't verified.

### R3 · Medium — mode on lists built-in and global skills its own read tool cannot open

`internal/agent/start.go:140–178,227–232` registers the approved read roots, and `internal/agent/prompt.go:142–152` tells the model to open the listed paths with `tools.read`. But `internal/tools/codemode.go:140–147,348–355` substitutes a workdir-only backend; `internal/codemode/local.go:524–542` refuses everything else. In an isolated `Start`, the prompt listed the built-in `audit/SKILL.md`, `Env.Paths.Resolve(path,false)` accepted it, and the real reactor returned `class:"refused"` for the same path. The same discrepancy affects the session's overflow directory.

**Fix and test:** resolve guest reads through the session's actual read policy, preserving descriptor checks and the separate write policy. If the narrower policy is intentional, remove unreachable roster entries and provide a supported way to load skills and spill output. Exercise a listed built-in, an allowed overflow file and a disallowed sibling through the declared tool.

### R4 · Medium — the advertised investigation steps cannot unblock a multi-file repair

A failing verification can arm `TestFailed` (`internal/tools/shell.go:286–310`). Direct read/search update `TestSeen` and `Searched`; nested reads/searches only call `local.Dispatch` (`internal/tools/codemode.go:348–355`). `stageLane.validateAll` still enforces the direct edit gate (`internal/tools/stage.go:914–919`). Starting with the failed-test state, I ran the real guest read of `x_test.go`, searched for the cause, then staged a two-file repair: both flags remained false and the batch discarded both files, telling the model to perform the steps it just took.

**Fix and test:** share the successful-read/search bookkeeping with nested calls, including `batchRead` elements. Keep failed lookups from satisfying the gate. Pin a failing verification → investigation → successful batch repair sequence through the outer registry. Keep hints inside a structured field for codemode; `internal/tools/tool.go:663–688` otherwise appends prose after a JSON receipt.

### R5 · Medium — nested search ignores the user's exclusions

`internal/codemode/local.go:388–425` skips dot names but never loads `.ignore` or `.gitignore`; compare `internal/tools/search.go:67–95,104–122` and the promised parity in `docs/specs/codemode.md:117`. Generated or vendor files that ordinary search omits can consume all the guest hits, and the nested answer's coverage is what the program reports on. (`Complete:true` in `local.go:455–469` means only that the collected set was not truncated at 5 000; the skipped-file reasons are attached, but a program that reads only `complete` still misses what the ignores removed.)

**Fix and test:** share the direct ignore matcher/walker and define `complete` in terms of what the guest actually received. Compare nested and direct search over a fixture with nested ignores and negations; assert coverage for 101 hits, skipped files and a clean exhaustive search.

### R6 · Medium — diagnostics emitted before a script failure are lost

`internal/codemode/host.go:290–305` retains accepted `text` and `log` events, but `internal/tools/codemode.go:287–315` drops both from ordinary failures; the stopped path at lines 267–277 drops logs. A real program that emitted `text("before")` and `log("diagnostic")` then threw returned only `status:"failed", class:"script", message:"later", calls:2` and timing. This contradicts `docs/specs/codemode.md:165–167` and removes precisely the evidence useful for diagnosing a failed bulk job.

**Fix and test:** serialize the bounded, host-accepted events on success, failure and stop. If cross-kind ordering is contractual, use an ordered event list rather than reconstructing it from separate slices. Assert published outer receipts, not only the engine's internal result.

### R7 · Medium — plan mode and timeout instructions contradict the declared tool surface

- **Plan/execute.** The new registry exposes only `[codemode, web]`, but the plan envelope tells the model to write the deliverable with `write` (`internal/agent/plan.go:79–83,91–95`); execution tells it to tick a box with `edit` (`internal/agent/execplan.go:29–33`). These calls return “unknown tool”. Select the instructions and nudges by frozen surface; exercise plan creation and plan execution against a recorded mode-on provider request. Preserve off-mode prompt bytes.
- **Timeout (Low).** The schema's 1–30,000 ms band (`internal/tools/codemode.go:54–58`) and the engine's clamp (`internal/codemode/engine.go:31–34,71–75`) agree, but the spec says `timeout_ms` "can only lower the configured one" (`docs/specs/codemode.md:88–90,169`) while the code raises a sub-second request to the 1 s floor and resets a nonpositive value to the 10 s default. Fix the spec wording or enforce true lowering before the duration conversion, and pin the four boundary shapes (omitted, zero, subsecond, above-band) in a test.

## Verification and measurement

### R8 · High — the campaign runner does not exercise the transport or consent mechanism credited with the saving

The manifest and spec describe isolated ACP runs with real `allow-once` answers (`test/evals/codemode-campaign/manifest.json:102–109`; `docs/specs/codemode.md:474–484`). The checked-in campaign runner calls `test/evals/run.sh` (`codemode-campaign/run.sh:151–159`), which launches `moca … --mode ask -p` (`test/evals/run.sh:327–341`), not the ACP driver. Headless ask has no aggregate approver — and the billed records prove the consequence, not just the possibility: the on-arm bulk transcripts contain the multi-file refusal `this is a -p run: a multi-file stage needs one approval question and there is no one to ask` with `class:"ineligible"`, `staged:20, applied:0` (e.g. `test/evals/results/campaign-on-v4-bulk-1/v4-bulk.1-1.jsonl`), after which the model falls back to singleton applies. **The aggregate-consent path the measurement is credited to was never exercised once in the billed cohort.** Furthermore, the bulk checker at `test/evals/v4-bulk/check.sh:13–19` only grades the final tree, not whether the requested verification ran or whether any aggregate commit occurred. The manifest also still points its two arms at `codemode-campaign/arms/off.jsonc` / `arms/on.jsonc` — files that do not exist (the runner actually uses `test/evals/config.codemode-<arm>.jsonc`), and `validate.py` never checks an arm config's existence, so the manifest's instrument description has silently drifted from the one that ran. `ROUND1.md`'s "97 files through one program and one aggregate consent" and `README.md:280`'s "one call replaces a hundred" describe a mechanism the records contradict. A separate green ACP rehearsal proves the feature works there, **not** which mechanism the billed cohort used. The recorded totals and ratios do reproduce; their causal explanation does not follow from these artifacts.

**Fix and test:** identify and archive the actual invocation, policy, binary and per-session mechanism evidence. Correct the public interpretation where that evidence is absent. If measuring the ACP mechanism, wire the campaign to the ACP driver and require a solved bulk transcript with a confirmed batch and subsequent verification, plus the triage batch evidence the manifest specifies. First verify the runner with a scripted provider; a new paid cohort is a separate operator decision.

### R9 · High for funded runs — the purported hard spending ceiling fails open

`test/evals/codemode-campaign/run.sh:97–106,141–171` counts only completed non-smoke result costs. Outstanding reservations are ignored, simultaneous launchers can both spend the same headroom, and both ledger writes can fail without stopping the loop (`set -uo pipefail`, no explicit write-status check). After a crash a row file can also exist without its cost having reached the ledger: `has_result` skips it rather than reconciling it. One reservation covers a whole session, not each outbound attempt as the spec claims. And every `--smoke` session bypasses the ceiling check entirely (`run.sh:147`) while still billing real money. A previous cost estimate isn't an upper bound on the next bill.

**Fix and test:** atomically claim a unique `(campaign/tag, arm, scenario, run)` and reserve budget under a shared lock; refuse to dispatch if recording fails. Reconcile outstanding cells and persist costs before more spend, including a deliberate policy for smoke charges. Enforce an actual provider/request cap if promising one; otherwise call it a best-effort session budget. Use a zero-cost fake launcher to test concurrent claims, a failed ledger append and restart on both sides of result persistence.

### R10 · Medium — adding the campaign fixtures breaks the ordinary eval gate and changes its default workload

`test/evals/run.sh:45,122–145` discovers any directory with `prompt.txt` and expects a generic reference tree/transcript. The two new scenarios have neither kind of generic reference. `bash test/evals/run.sh --selftest` exits **1**: `v4-bulk` reports 97 differences and `v4-triage` reports `FAIL no answer text`. Both purpose-built `selftest.sh` scripts pass. The same discovery also silently includes the costly bulk/triage workloads in an ordinary billed corpus run.

**Fix and test:** make campaign fixtures explicitly opt-in (or register each scenario's selftest), so ordinary runs and baseline comparisons retain the documented corpus. Gate both default discovery and explicit campaign invocation.

### R11 · Medium — the Windows manual check can inspect or stop the wrong process/session

`test/windows/win-test.ps1:22–42,71–96,119–146,157–173` searches the real user session directory by newest timestamp, resumes `last`, and kills every PowerShell process matching a common command fragment. A concurrent moca session or unrelated shell can become a test subject. An old transcript can make the read-only test green after a failed invocation. The claimed **one** receipt is checked only for presence (`Select-Object -Last 1`); the disclaimer can also mask a separate contradictory phrase on the same line.

**Fix and test:** give each invocation fresh data and workspace directories, check every native exit code, capture the exact session ID, and track only the test-owned descendant PID or a unique marker. Parse JSONL results and count the receipt for the interrupted occurrence. Test concurrently with an unrelated session/process; neither should be read, resumed or stopped. Make `TestProject` refuse non-scratch directories before it removes or overwrites pre-existing files (lines 61–67).

### R12 · Low — the range also removes an unrelated OpenCode integration

The only commit touching `.opencode/plugins/graphify.js` is `f8ed3c8` (“temp win-test.ps1 added”); it removes the entire graph reminder from `main` alongside the Windows test addition. The project still instructs contributors to use the graph. No replacement project hook is in the diff. **Proposed change:** confirm that removing the contributor integration was intended. Otherwise restore it unchanged; if it was intentional, document the replacement or rationale separately. This is a scope decision, not a request to reinstall tooling.

## Engine, journal and verification integrity

### R13 · High — an unowned journal handle can unlink another process's lock, and the resume probe contends with a live session

`internal/session/journal.go:291–299` (`releaseLock`) removes `<transcript>.changeset.lock` whenever the journal path is absent, even when this handle never held the lock (`j.release == nil`). Every non-journaled handle's `Close` (`internal/agent/agent.go:626–655` — read-only codemode calls, and mutating calls whose `Begin` was refused) reaches it, so a peer's lock file can be unlinked. The same unlink race makes `claim`'s second-descriptor probe open a fresh file and succeed, producing a false `ErrJournalNoExclusion` ("this platform cannot verify exclusive journal ownership"). Separately, `internal/agent/resume.go:86–93` runs `ProbeJournalOwnership` (which takes the real lock, `journal.go:1009–1026`) **before** `session.Open` (`:140`), so a second `moca --resume` on a live mode-on session can briefly hold the journal lock a live `Journal.Begin` needs: a stress run of live `Begin`/`Retire` against `ProbeJournalOwnership` recorded live writes refused with `ErrJournalHeld` and with false `ErrJournalNoExclusion` while a resume merely probed.

**Fix and test:** unlink the lock only while this handle owns it, before releasing, and never on an unowned `Close` (same for `ProbeJournalOwnership`, `Retire`, `DeleteChangesetJournal`); run the ownership probe after `session.Open` (a live session then returns `ErrInUse`) or against a private path; retry `claim` once when the second-descriptor probe succeeds right after the journal was absent. Pin with a deterministic unowned-`Close` test and a resume-vs-live-session test.

### R14 · High — the bulk run's required verification and summary were never executed or graded

`test/evals/v4-bulk/prompt.txt:17` requires `python3 verify.py` to pass, and `requirements.md:45–46` makes the two summary lines required. But `test/evals/run.sh:327,340` pins `--mode ask -p` with no approver, and the allowlist accepts `python`, not `python3` (`internal/config/config.go:22–25`) — all 140 non-smoke bulk transcripts contain the `python3 … not allowlisted` refusal. The checker (`check.sh:19`) grades only the tree oracle, so `manifest.json:32`'s `requiresSuccessfulVerification:true` and the summary lines are enforced by nothing: a run with the right tree and a missing/lying summary passes.

**Fix and test:** allow `python3 *` in both arm configs (or change the prompt to `python verify.py`), and add an answer-text arm to `check.sh` asserting the two summary lines and a successful verify call. Add negative controls: a correct tree with a missing or wrong summary must fail.

### R15 · High — the Windows CI permissions step is a no-op

`.github/workflows/ci.yml:140–141` runs `go test ./internal/permissions -run 'TestWindowsParseLive'`, but the test skips unless `MOCA_WINPARSE=1` (`internal/permissions/psparse_live_windows_test.go:15–18`), which CI never sets — every run is a silent SKIP while `docs/specs/codemode.md:596` presents the step as a running gate.

**Fix and test:** set `env: MOCA_WINPARSE: "1"` on that step; verify with `-v` that the run reports `--- PASS: TestWindowsParseLive`, never `--- SKIP`.

### R16 · High — a settled refusal after an admitted effect writes an outcome with no intent, and resume then refuses to reconcile

`internal/tools/codemode.go:493–495` calls `recordOutcome` for every settled shell, including refusals and invalid arguments; `recordOutcome` (`:521–528`) writes whenever `journalBegun` is true. But a refusal never runs the `before` hook (`:463–485`) that writes `EffectIntent` — so after one admitted effect, a denied second shell produces an `effect_outcome` for sequence 2 with no `effect_intent` 2. `internal/session/journal.go:740–747` reads that as `ErrJournalMismatch`, reproduced with `session.JournalUses` ("entry use-1 records an outcome for effect 2, which has no intent"). The existing test `TestLiveShellLaterDenialKeepsTheEarlierEffect` (`internal/tools/shell_test.go:600–627`) passes only because its fake journal does not enforce intent-before-outcome; a real crash before the outer result commits leaves the session unresumable until the sidecar is deleted.

**Fix and test:** track per-sequence whether `EffectIntent` succeeded and skip `EffectOutcome` when it did not; round-trip through a real `session.Journal`, and make the existing denial test use one.

### R17 · High — the "private" completion object is forgeable

`internal/codemode/engine.go:474–486` interpolates model source into the trusted wrapper, `__done` serialises with the guest-mutable `JSON.stringify`/`JSON.parse`, and `moca_host.c:322` re-stringifies the completion object through the guest's `Object.prototype.toJSON`. A program can therefore set `Object.prototype.toJSON` or override `JSON.stringify` to return a forged `{moca:1,status:"ok",value:…}` — turning an `unserializable` (or even crashing) program into a **successful** one, which is the only path that applies staged files (`codemode.md:161–162` says the completion object "cannot … be forged"; `:265–266` ties the apply to a successful return).

**Fix and test:** capture the intrinsics before any model code runs, serialise from the trusted `JSON.stringify` result instead of re-stringifying a guest object, and compile the model program separately so a `});` cannot escape the wrapper. Pin all three vectors and assert a staged file stays unapplied when the program returns a BigInt under a forged `toJSON`.

### R18 · High — a refused local frame consumes its frame id and desynchronizes the bridge permanently

`internal/codemode/prelude.js:118–129` increments `id` before encoding, the 64 KiB size check and `__invoke`. A local `limit` refusal (or a `JSON.stringify` throw on cyclic/BigInt arguments) consumes an id the host never saw; the next ordinary `tools.read` then gets `mismatch: frame id 2 arrived where 1 was due`, and **every later call in the program fails** — a program that catches the oversize error cannot continue.

**Fix and test:** compute a candidate id, encode and size-check first, and assign `id` only immediately before a successful `__invoke` (treat `__invoke == -2` as "the host did not consume it"). Pin the catch-then-normal-read sequence.

### R19 · High — two guest ABI contracts return the wrong wire shape

- `tools.mcp.search` returns a bare array (`internal/tools/codemode.go:740–744`), but `internal/codemode/abi.json:277` and `docs/specs/codemode.md:124` specify `{hits:[{server,tool,description}]}` and the ABI's own example reads `s.hits` — a model following the catalog gets `undefined`. Existing tests pin the wrong shape (`codemode_mcpindex_test.go:118–130,226–236`).
- `tools.web.search` marshals `webResult` (`internal/tools/web.go:298`) which has no JSON tags, so the wire carries `Title`/`URL`/`Snippet` instead of the ABI's `title`/`url`/`snippet` (`abi.json:361`) — every documented field access misses. The mapped snippets are also uncapped, unlike the direct renderer's `webSnippetMax`.

**Fix and test:** wrap the MCP result as `{hits:…}`, add the three JSON tags (and cap the snippets), and update the tests that codify the wrong shapes.

### Further findings (parallel review passes)

Tagged [✓] where this review re-verified them against the tree, [R] where the reporting pass reproduced them in a scratch copy, [r] reported with code refs unprobed:

- [R] **Read coverage flags lie at the edges.** `Local.read` sets `complete:true` for a window whose only line was clipped (`internal/codemode/local.go:328–357` vs `codemode.md:188–193`); `Local.search` reports `complete:true` while files over 4 MiB were skipped (`:455–468`).
- [R] **The read stamp is not the bytes that produced the rows, and reads are uninterruptible.** `local.go:239–279` hashes the whole file, then re-seeks and renders — a same-size in-place change between the passes attests the earlier version; `Dispatch`/`read` ignore `ctx`, so a 256 MiB read cannot be cancelled by the budget or a steer.
- [R] **Nested non-JSON values are silently dropped instead of `unserializable`.** `engine.go:474–481` uses plain `JSON.stringify`: functions vanish (`[function,1]` → `[null,1]`), `undefined` fields drop, `NaN` becomes null — the spec names a function as the `unserializable` case (`codemode.md:159–166`).
- [✓→R2] The singleton path skips `revalidate`/`checkParents` and the investigation guard (folded into R2 above).
- [r] **A multi-file stage asks the user before checking the required journal exists** — `batchEligible` (`stage.go:644–678`) never preflights `JournalRequired && Journal == nil`; the refusal lands after consent (`:1138`).
- [r] **Read-only `mcp` search/describe is classified as a mutating call** (`internal/tools/directjournal.go:28–34`), so a read-only index search is refused when the journal is merely unavailable, and every search takes the sidecar lock.
- [R] **Durability ordering: the journal's `begin` is fsynced before the `tool_use` entry it names is durable** (`internal/agent/agent.go:587` unsynced append, `changeset_journal.go:128–149`, `journal.go:480–492`); a power-loss window leaves a durable journal naming an absent entry, and resume hard-refuses (`ErrJournalMismatch`, `changeset_journal.go:179–182`) until the sidecar is deleted by hand.
- [r] **After an in-process journal write error every later mutating call is wedged until restart, with the wrong remedy** — `AppendWithJournal` closes without a terminal record (`journal.go:1034–1047`), the next `Begin` gets `ErrJournalPending`, and the wrapper text tells the user to find "another moca process" (`directjournal.go:98–100`).
- [r] **`session.Delete` removes the journal before the transcript** (`internal/session/delete.go:39–47`): a failed final unlink leaves a session whose next resume cannot reconcile and falls back to generic `Interrupted`.
- [r] **Error line numbers are always zero and thrown primitives lose their message** (`moca_host.c:188–191` reads a property quickjs-ng defines only on functions; `classify` reads only `.message`), and even a parsed stack would need the ~283-line prelude offset subtracted (`engine.go:498–502`).
- [r] **The failure-class vocabulary contradicts the spec**: the engine emits `oom`, and host/Local errors emit `not_found`, `not_regular`, `outside`, `denied`, `changed`, `budget`, `outcome_unknown`, `network_disabled` (`host.go:95–105`, `local.go:580–588`) — none in `codemode.md:163–166`'s closed list; `unserializable` is also written into the `class` field although the spec calls it a status.
- [✓] **Corpus counts are stale**: `run.sh:44–45` now discovers 17 scenarios (the two campaign fixtures included, uninvited), while `README.md:435`, `AGENTS.md:32` and `docs/specs/SPECS.md:50` (and their mirrors) still say fifteen; `README.md:435` also under-counts the harnesses.
- [✓] **`docs/specs/SPECS.md:7,22,57` is stale** (v0.8.5 header and date vs v0.9.0 content and `CHANGELOG.md:3`).
- [r] **The read-budget unit is wrong**: "50,000 characters" in `codemode.md:116` / `SPECS.md:374` / `read.go:30` is actually 50,000 bytes (`local.go:331–336` counts encoded bytes).
- [✓] **The triage fixture's frozen 41 is not pinned**: `v4-triage/selftest.sh:38` asserts only `n >= 25`, and `gen.py` has no assertions at all despite `requirements.md:43` claiming it "asserts the counts".
- [✓] **`README.md:284`'s codemode example is not valid for the documented API** (`.map` called on the search record, not on `.hits`).
- [r] **Campaign artifacts are internally inconsistent beyond the arm paths**: `ROUND3-JOURNAL.md:8`'s command reuses the default tag and would skip all 70 bulk cells; `progress.sh` neither filters the round-3 tag nor knows the round-2 extension (reports 406/280 with a negative estimate); the campaign `README.md`/`WORKORDER.md` still carry pre-approval status lines.
- [r] **The reactor CI job's path filter conflicts with its required-check instruction** (`.github/workflows/reactor.yml:1–22`): PRs not touching `reactor/**` skip it forever if it is required, or a reactor change merges unverified if it is not.
- [r] Low: `reactor/build.sh:106` and `BUILD.md` cite a nonexistent `TestReactorIsEmbedded` (the real pin is `TestReactorPin`, and a missing artifact is a compile failure, not a skip); `moca_host.c:368–372` treats `moca_alloc`'s NULL as pointer 0; error replies bypass the inspection-byte budget (`host.go:371–376` adds to `st.charged` without `charge`); `codemode.md:740–741` claims six CI cross-builds, `ci.yml:73–77` builds two; MCP index reads lose the timeout class (`manager.go:160–164,303–313`); `shellrun_contain_unix.go:7–10`'s comment claims normal-exit containment the code does not implement; stale comments in `entry.go:58–64` and a dead MCP-roster branch in `prompt.go:183–200`; test gaps — no Windows `flock.TryLock` test, `TestDeleteRefusesAJournalHeldByALiveBatch` trips the writer lock before exercising its mapping.

Findings R13–R19 and the Further list come from four parallel read-only review passes (session/agent, tools/mcp, codemode engine/reactor, docs-and-records); each pass's full evidence trail is in its delegation log. Items this review did not independently re-run are tagged, and every [✓] was re-checked against the tree at HEAD.

## Checks run

| Check | Result at reviewed head |
|---|---|
| `make vet`, `make build`, `make test` | Passed on Linux/amd64, Go 1.27.4 (including the race suite). |
| Windows/amd64 and Darwin/amd64 `go build ./...` | Passed; cross-compilation is not native execution. |
| ACP rehearsal (`test/evals/acpc/run.sh`); ACP, context, goal and skill gates | Passed. The rehearsal ran all 17 legs. |
| Bulk and triage fixture selftests; campaign manifest validator | Passed separately. Generic eval selftest failed as described in R10. |
| Archived `evalstats -compare` | Reproduced bulk `0.74 [0.66, 0.83]`, triage `1.25 [1.14, 1.38]`, overall `0.80 [0.73, 0.88]`; passes `166→164`. No new billed inference. |
| Local inspection | Scratch-only Go overlays exercised R1–R4 and R6. The three self-knowledge mirrors are byte-identical to their source files; the reactor SHA-256 is `ca1cc9cbb0efae25cd4a01e09bd17553227cfbf4b2356db40f0ca08a19ac8d72`. The PR authorship check passed for all 52 commits. Billed campaign transcripts re-inspected directly (R8, R14). |
| Four parallel review passes | session/agent, tools/mcp, codemode engine/reactor, docs-and-records — all read-only, all suite-green on their scoped packages; their confirmed findings are R13–R19 and the Further list, tagged [✓]/[R]/[r] by how each was checked. |
| `git diff --check main...HEAD` | Two whitespace diagnostics: `internal/codemode/reactor/LICENSE.quickjs-ng:2` and `test/evals/codemode-campaign/ROUND2.md:71`. Trim the authored Markdown; preserve an exact upstream licence copy if required. |

Not independently exercised: a native Windows or Darwin runtime, a clean rebuild with the pinned WASI SDK, GitHub-hosted CI, and paid model/ship gates. Archived measurements, a binary hash and a cross-build are not substitutes for those checks.
