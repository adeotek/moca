# Codemode scrollback, full pager details and keyboard help — Implementation Plan

> **For Hermes:** use the `subagent-driven-development` skill if delegated for implementation. This is a proposal, not approval to implement or commit.

> **TUI review (2026-12-08):** two read-only review passes ran on `internal/tui` — defect findings `D1–D14` (`.hermes/plans/tui-review-defects.md`, runtime-probed) and polish/UX findings `P1–P22` + proposals `I1–I12` (`.hermes/plans/tui-review-polish.md`, static). Findings that sit in the pager path are folded into Task 3; the confirmed defects land as Task 6; the improvements are listed but not scheduled.

**Goal:** Show what codemode actually ran: a 128-character preview in scrollback, every executed command with its full arguments and execution details in the pager. Let users move between numbered items with `[`/`]` and discover all TUI shortcuts from either `Ctrl+/` or `/help`.

**Architecture:** Keep one item per outer tool call. Derive two views from one in-memory execution record: a short row and a searchable full detail view. Use the existing numbered `Items` for navigation. Render one binding catalog in two places: a bindings-only help pager and the final section of `/help`.

**Tech stack:** Go 1.27.4, Bubble Tea v2, Bubbles viewport, Lip Gloss; no new dependencies. **Spec:** `docs/specs/SPECS.md` §3.5 (TUI), §4 (codemode), §15 (verification); `docs/specs/codemode.md`, “Output and audit.” **Baseline:** `fix/codemode-scrollback` at `9874c40`.

## Global Constraints

- Presentation only: do not change permissions, execution budgets, schemas, prompts, model-facing `Result.Content`, session format, journal, diagnostic logging, ACP cards or `-p` output. No new settings. Only an interactive TUI requests the extra execution record.
- **Retention (confirmed):** Keep the pager's execution trace in memory only. Do not write it to transcripts, sidecars, logs, caches or spill files, even temporarily. Closing and reopening the pager in the same session preserves it; clearing or switching sessions, or exiting moca, discards it. Existing transcript inputs and ordinary tool results are unchanged.
- Keep the existing `▸`/`✗` marks, item numbers, one-row scrollback, and full output/diff in the pager. Navigation applies to all numbered items, with codemode on **or** off.

## Review Focus

| Proposed default | Reason |
|---|---|
| Count a command once per shell invocation that actually started. Keep its command string, including arguments, quoting and `rtk`. | One shell invocation is observable. For `a && b`, the host cannot claim that `b` ran. Two separate `tools.shell` calls can produce `ran 2 commands`; a compound string stays intact as one. |
| Cap only the scrollback's **joined preview** at **128 Unicode code points**, ellipsis included. No pager cutoff on the command list or its arguments. | Width, wrapping, and the length of earlier output must not make the last command or the tail of an argument inaccessible. Existing runner output limits still apply and must be visible. |
| `[` previous (older), `]` next (newer); stop at the ends. | `n`/`N` already mean next/previous **search match**. Brackets do not take a key away from search or scrolling. |
| `Ctrl+/` shows **Key bindings** only; `/help` shows commands first, then the **same complete bindings section**. | The shortcut works without replacing or submitting the current draft. Context labels explain why, for example, `n` finds a match in a pager but cancels a picker confirmation. |
| `ctrl+c` in the pager closes the pager and never touches the composer draft (D1). Quit stays `ctrl+c` twice in the composer. | Today the pager routes `ctrl+c` to `ctrlC()`, which silently destroys an invisible draft (`app.go:695-698`) — verified. The existing sync test must be repinned to the new meaning. |
| Item numbers stay unique for the whole process: `/clear` and `/resume` continue the counter (D8, verified) — they do not restart at #1 while old `#n` lines are still on screen. `/show` and `[`/`]` address the live `Items` only. | Visible numbers that restart make the pager titles, `/show n` and the planned `[`/`]` navigation ambiguous against the immutable scrollback. |

## Findings (why this design)

- **F1 — the generic row is produced before rendering.** `internal/tools/codemode.go:229–243` builds `codemode: program ok` or an applied-file summary. `internal/tui/items.go:42–54` prepends the tool name and chooses `Detail`, else `Content`, for the body. `cmd/moca/oneshot.go:90–95` also prints `Summary` to stderr: putting commands there would expand the disclosure beyond the TUI.
- **F2 — use the execution facts, not the source or `calls`.** `internal/tools/codemode.go:605–615` knows `rep.Started`; `settleShell` at `:657–682` distinguishes completed, refused, not started and unknown. `internal/tools/stage.go:514–546` separates confirmed targets from intent. Batch elements can consume call budget without starting (`internal/codemode/host.go:517–529`). Reject `ExecutedSegments` as a display source: it splits at operators and strips `rtk`, quoting context and navigation (`internal/tools/runstate.go:132–168`).
- **F3 — live and replay are different.** The agent persists `Content` and `IsError` but passes the complete `Result` to `ToolEnd` (`internal/agent/agent.go:626–654`). Replay reconstructs an item from the stored result and outer arguments (`internal/tui/replay.go:107–114`). Neither an unexecuted JS branch nor a guest return value is evidence for a command.
- **F4 — navigation needs an item number, not a pager stack.** `Items.Get` already bounds-checks one-based numbers (`internal/tui/items.go:57–69`); `newPager` currently keeps only title/body, not `Item.N` (`internal/tui/pager.go:14–34`). A pending approval opens a synthetic **unnumbered** item (`internal/tui/app.go:743–756`).
- **F5 — the full shell details exist before the guest reply is shortened.** `shellRun` carries `Started`, `ExitCode`, `TimedOut`, `Err` and combined `Output` (`internal/tools/shell.go:134–149`). `liveLane.shell` truncates output for the guest (`internal/tools/codemode.go:605–619`). Use the former for the pager; neither the guest reply nor the direct shell's shortened `Summary`/`Detail` can recover the full command. The runner itself keeps head and tail with a byte-omission marker (`internal/tools/shellrun.go:102–108,133–139`).
- **F6 — today's help is a hint, not an inventory.** `renderHelp` ends with a hand-written one-liner (`internal/tui/commands.go:238–241`); login and pickers receive keys before `handleKey` (`internal/tui/app.go:568–575`). A probe against the pinned decoder produced `ctrl+/` for CSI-u `ESC[47;5u` and `ctrl+_` for legacy byte `0x1f`; plain `/` and `_` were separate printable events. Binding just the first spelling misses legacy terminals.

**PR grouping:** one proposed PR on the existing branch for Tasks 1–5 (the codemode/pager/help work); Task 6 (review defect fixes) lands as its own PR — or joins it if small — and is independent of the feature decisions. The improvements section is proposals only, not scheduled. No version bump or commit as part of planning.

## Design

Examples below are expected UI, not captured output:

| Host observations | Numbered row on a sufficiently wide terminal |
|---|---|
| Two shell invocations completed | `▸ #90 codemode ran 2 commands (rtk grep <args>; ls <args>) (4840ms)` |
| A read followed by a confirmed two-file apply | `▸ #91 codemode applied 2 files (config.go; config_test.go) (28ms)` |
| Only local inspections | `▸ #92 codemode inspected 2 items (read go.mod; ls internal) (6ms)` |
| Pure JS, no capability calls | `▸ #93 codemode computed locally (0 host calls) (3ms)` |
| First command completed, second denied and not caught | `✗ #94 codemode refused · ran 1 command (ls docs) (18ms)` |

For mixed programs, lead with confirmed file applies, then started shell commands, then other operations, in that priority order; show the other activity as a count. In the pager, keep **execution order**, not the summary priority. Never infer files changed by a shell command. A nonzero exit is still a command that ran. A started command with uncertain completion is **started · outcome unknown**, not successful. Give partial/unknown/stopped/refused results precedence over a success-sounding headline, even if the guest caught an inner failure; the outer `IsError` still owns the item mark.

**What opening #90 shows:** a numbered block for each invocation, with the actual command line in place of `<args>` (including quoting, flags, redirections and multiline text), its working directory, timeout, measured duration, outcome/exit status, and captured stdout/stderr. A repeated command gets a separate block. If the second command was refused instead, its block says **not run — refused** with the reason; it is not counted as executed. After the blocks come any confirmed file changes and the original tool result/diff. `/` can find a flag at the end of the last command even when it never appeared in the row.

### Task 1: Capture display-only activity at the host

**Files:** `internal/tools/tool.go` (`Result`, `Env`), `internal/tools/codemode.go` (dispatcher, lanes, all result exits), `internal/tools/shell.go` (`shellRun`/`RunShell` call site), `internal/agent/start.go` (`StartOptions` → `tools.Env`), `internal/tui/app.go` (`Run`), `internal/secret/secret.go`; new `internal/tools/codemode_display.go`. Tests: `internal/tools/shell_test.go`, `internal/tools/stage_test.go`, `internal/tools/codemode_spec_test.go`.

- [ ] Add failing producer tests first. Use the real codemode registry and live-lane test journal: a loop generates two actual command strings; a dead branch and a denied command do not enter the ran list. Cover duplicate invocations, a nonzero exit, a later throw/stop, a failed start and a timeout. For stage, cover restaging the same path, an applied batch, a discard and a partially confirmed batch.
- [ ] Enable capture from `tui.Run` through start/resume options, default off for other frontends. Add an optional `Result.CodemodeDisplay` (`json:"-"`), owned by **one** `codemodeTool.Run`. Record actual dispatch order and arguments, not outer JS source or a reconstructed argv. For shell keep the complete `command` passed to the runner, working directory and effective timeout; obtain elapsed time around `RunShell` (not the approval wait), combined output from `rep.Output`, and exit status only when known. Preserve the runner's omission marker; never rerun a command to fill gaps or expand its environment for display.
- [ ] Represent read/search/ls, dispatched `batchRead` elements, stage, web and MCP as named **tool operations** with their supplied arguments and available result/error details, not just labels and not additional shell commands. Use admitted/bounded host returns; never fetch extra data for the UI. Keep `text`/`log` in the original result, not the execution count. Finalize on success, error and interruption. Only `Started` shell calls count as ran; mark refused/unstarted attempts and unknown outcomes explicitly. Attribute files to a confirmed `applied`/`landed` or batch row, not a staging request. Reuse the outer receipt's `ms` for the total.
- [ ] **No aggregate detail truncation.** Keep one structured, display-safe copy per live item; apply the preview limit only when formatting the row. The existing per-call input, call-count and output bounds still apply. Format detail on opening, not on every `View()` or for both frontends. Release with the item collection on clear/session switch/exit. Stress-test a long session for duplicate copies and pager-open cost; do not silently evict earlier commands or write traces into the model-readable overflow directory to make that test pass.
- [ ] Mask recognized credential **values**, keeping the command, option names and unrelated arguments visible; also cover nested argument fields, output, error text and the pager's display copy of the receipt. `internal/secret.Match` returns a class, not match offsets: reuse its recognition rules with a value/span redactor for text and redact sensitive fields structurally. If a sensitive field cannot be safely separated, mark that field `[redacted]`. Pin neighboring non-secret arguments and variable references in `internal/secret/secret_test.go`. Do not modify the command actually executed or claim arbitrary secrets can be recognized.
- [ ] Run `go test -race -count=1 ./internal/secret ./internal/tools ./internal/agent` red then green. Use a runtime-generated marker absent from source and not returned by the guest: it reaches the TUI display payload, not model content, effect rows, journal or debug log. With capture off there is no display record. Assert captured output includes data past the guest-facing cap and that over-capture output still carries the runner's omission marker.

### Task 2: Render the 128-character preview and the full command pager

**Files:** `internal/tui/items.go:22–55`, `internal/tui/pager.go:25–34`, `internal/tui/app.go:1394–1409`, `internal/tui/message_style.go:104–116`, `internal/tui/replay.go:64–71,107–114`; new `internal/tui/codemode_item.go`. Tests: `internal/tui/items_test.go`, `internal/tui/nav_test.go`, `internal/tui/polish_test.go`.

- [ ] Add fail-first tests through `agent.ToolEnd`/`Items.AddTool`, not just a string helper. Pin the example row (one `codemode`, correct singular/plural, order and duration) and the table above. At 127/128/129 characters, including multibyte text, expect the first two unchanged and the last to be the first 127 plus `…`. Count the `; ` separators. Test newlines, tabs, escapes and a narrow terminal.
- [ ] Format the preview from the record: make each label single-line (show line breaks visibly; keep quoted spaces), run `tui.Sanitize` before styling and the character cap. Apply the terminal-cell limit separately: shrink the preview first if number/count/time fit; otherwise use the ordinary one-row clamp. Never build the body from this preview, the shortened item title or shared `Result.Summary`.
- [ ] For codemode items, retain the record alongside the existing body; have `newPager` resolve it to the full ordered command blocks described above, followed by the original result/diff. Reuse soft wrapping and full-body search. Only safety redaction and visible escaping of terminal controls alter supplied arguments; preserve ordinary newlines and quoting. Test `/show` and latest-item `ctrl+o` against the **same body**. Use a fixture with repeated calls, a multiline command, an argument past 128 characters, combined detail past 16 KiB, and a unique final argument/output marker. Assert each command appears in order, the final marker is searchable, and credentials/control sequences do not leak through a second section.
- [ ] On restart or `/resume`, show only facts already in the matched, versioned host receipt (e.g. status, counts, confirmed paths and duration). For a replayed item say **Full command details were not saved.** Do not recreate commands from JS, `value`, `text`, or error prose. Missing, ambiguous or unsupported receipts get a neutral fallback; never borrow another turn's result if a call ID was reused. New calls after resume get their own live details.
- [ ] Run `go test -race -count=1 ./internal/tui`. Pin unchanged ordinary tool/thinking rows, existing diff body, and replay for both a recorded receipt and a missing result.

### Task 3: Move between items inside the pager

**Files:** `internal/tui/pager.go:14–38,74–125,132–151`, `internal/tui/app.go:694–707,743–756,804–806,924–934`, `internal/tui/commands.go:240`. Tests: `internal/tui/nav_test.go`, `internal/tui/activity_test.go`, `internal/tui/commands_test.go`.

- [ ] Write `TestPagerAdjacentItems` (new) first. Use real numbered items: codemode output → thinking → edit diff. Open from `/show <n>`, `ctrl+o` and `alt+t`; assert the actual body/title after both directions, including Task 2's final argument/output marker when navigating back to codemode. Check first/last/single item, a newly appended item, and an unnumbered approval pager.
- [ ] Store `Item.N` in `pagerModel`. Inside the existing pager branch of `handleKey`, handle `[`/`]` only when **not typing a search**. For a numbered item, resolve `m.items.Get(current ± 1)` at keypress time. If found, call `m.openPager(neighbour)` directly: stay in the alt screen, start the new body at the top, reset query/highlights, do not release held prints. At a boundary or on an approval-only pager, do nothing and leave scroll/search state intact. Do not filter by item kind or wrap around.
- [ ] Change `ctrl+c` in the pager branch (D1, verified): close the pager like `esc`/`q` and return — never call `m.ctrlC()`, so the invisible draft and the armed-quit state are untouched. Repin `TestPagerCtrlCClearsTextarea` to the new contract (the composer keeps its own quit/clear semantics) and add: pager open + draft `x` + `ctrl+c` ⇒ pager closed, draft still `x`.
- [ ] Make the match counter and the header width single-sourced (D2, D3 — verified): derive the shown match index from the viewport's own selection (mirror its first-match-at-or-below-`YOffset` rule over the stored ranges) instead of `p.cur`, and build the suffix from richest to poorest — search + count + hints → count + `q` → `q` — so the title always keeps a minimum budget and the header is one row on any width. Test `g`/`G` then `n`, and widths 12/20/30 with and without a query.
- [ ] Add a compact `[/] prev/next` hint to numbered pagers; document the pair in Task 4's catalog rather than another help string. Keep the header one row; on small widths drop the hint before the item number or pending-approval warning. While typing `/`, brackets remain literal; `n`/`N`, scrolling, `q`/`esc` and pending-approval handling keep their meanings — `ctrl+c` follows this task's D1 change (closes the pager, composer untouched).
- [ ] Run `go test -race -count=1 ./internal/tui`. Deliver a real `ToolEnd` while the pager is open; verify `]` reaches its item immediately, while its scrollback print remains held until the normal close/release path.

### Task 4: Show every key binding from `Ctrl+/` and after commands in `/help`

**Files:** `internal/tui/commands.go` (`renderHelp`), `internal/tui/app.go` (`Update`, `handleKey`, `View`, hold/release), `internal/tui/pager.go`; new `internal/tui/keybindings.go`. Inventory `internal/tui/approval.go`, `dropdown.go`, `picker.go`, `login.go` and the effective Bubbles textarea/viewport keymaps. Tests: `internal/tui/keyboard_test.go`, `internal/tui/commands_test.go`, `internal/tui/nav_test.go`.

- [ ] Start with a coverage fixture independent of the renderer. Inventory by **context, keys/aliases, action and conditions**: composer editing/newlines/history, run interruption/quit/mode/effort, slash/file/history dropdowns, pickers and delete confirmations, approval choices and their idle/draft guards, login/setup, numbered/approval pagers, pager scrolling/search input/matches, and the help view itself. Include reachable editing/viewport aliases from the active widget keymaps, not just their short-help labels; exclude shadowed bindings in that context and terminal/OS shortcuts moca doesn't handle.
- [ ] Define a single catalog/renderer headed **Key bindings**. Use its key definitions in the application-owned handlers as they are cataloged; derive effective widget entries from their keymaps. List reused keys under each applicable context. Replace the short hint in `renderHelp` with the full section **after** all slash commands, templates, skills and `!cmd`/`!!cmd`. Preserve command order, cell alignment, styling and plain/styled parity. `Ctrl+/` shows only that same section in a scrollable, searchable read-only help pager, never a partial cheat sheet or a second maintained list.
- [ ] Intercept the help chord in `Update` **before** modal dispatch. Match enhanced `ctrl+/` and its legacy `ctrl+_` alias (`0x1f`), never bare `/`, `_`, `?` or Backspace. Apply the existing keyboard-enhancement request to both inline and alt-screen views. Where a terminal intercepts the chord or sends no distinguishable event, `/help` remains the fallback.
- [ ] Make help an unnumbered overlay with one return target, not a new scrollback item. From the composer, a pending approval, picker/login or an item pager (even mid-search), opening it neither consumes the draft nor answers the underlying prompt. Route keys/paste to the overlay first; its body contains **static binding data only**, never draft/login data. `Ctrl+/` toggles back; `q`/`Esc` close in browse mode (`Esc` first cancels help search input). Restore the original item's offset, query, highlights or the underlying panel selection; do not resurrect a panel that closed asynchronously. Handle resize and pending-approval hints; release held prints only on exiting the last alt-screen view.
- [ ] Test both actual decoder spellings, ordinary slash/underscore input, modal open/return without side effects, and help spanning more than one screen. Compare the standalone text to the **complete suffix** of ANSI-stripped `/help`; independently assert every inventory entry is present under the right context, including `[`/`]`, `n`/`N`, and `Ctrl+/` itself. Run `go test -race -count=1 ./internal/tui` and keep existing help alignment, color, and control-byte tests green.

### Task 5: Verify the user path and document it

- [ ] Add one opt-in tmux smoke test, `test/evals/acpc/codemode_pager_test.go` (new; tags `acprehearsal && pagergate`). Reuse the scripted provider and isolated sandbox; drive the built **TUI**, not ACP. Produce multiple shell calls, long arguments and a confirmed staged file. Assert the short row, navigate with `[`/`]`, then find the last full argument and its captured output in the pager. Open `Ctrl+/` over that match, search the bindings, close back to the same match; from the composer toggle help without losing a draft, then run `/help` and verify commands precede the binding groups. Check the staged file and actual provider tool-result payload. No installed `rtk`, API key, paid run or external network needed.
- [ ] Add a restart leg to the same smoke test. Use a short command with a unique runtime-built argument echoed in its output but absent from the program source and guest return. Confirm the marker in the live pager. Quit, then open the same session in a **fresh process and terminal pane**. The replayed pager must show the receipt and the not-saved notice, not the marker. Check moca's isolated session/data/log files for the marker too: not displaying a trace is not proof that it was never written.
- [ ] Update `README.md` (key table, preview vs full-pager example), `docs/specs/SPECS.md` (§3.5/§4 and measured §15 counts), `docs/specs/codemode.md` (“Output and audit”) and `CHANGELOG.md` in the implementation PR. Document `Ctrl+/`, the `/help` order, `[`/`]`, output capture limits and live-vs-resume behavior. Sync the corresponding `readme.md`, `specs.md`, `changelog.md` under `internal/skills/builtin/self-knowledge/references/`; update `AGENTS.md`'s Go-file count for new files. No normative docs change before implementation.

### Task 6: TUI defect fixes from the 2026-12-08 review

Each fix lands with the regression test its finding names; reproduce any not marked **verified** before implementing (the reports carry the probe details). Severity labels are the reviewers'.

**Files:** `internal/tui/{format,dropdown,app,input,status,message_style,markdown,diff,login,picker,approval,mention,replay}.go`.

- [ ] **P1 (High, verified):** `FmtWindow` tests the binary divisor first, so a decimal window prints wrong: `128000 → "125k"`, `1_050_000 → "1050k"` (`format.go:30-40`). Reorder — exact millions, then `n%1000 == 0` whole thousands, binary last — and pin `128_000 → 128k`, `1_050_000 → 1.05M` plus every existing case.
- [ ] **P2 (High, verified):** `dropdown()` guards login/picker/pager/run/compaction/shell but not `m.approval`, so a hidden slash dropdown consumes `tab`/`up`/`down` and rewrites the draft while an approval panel covers it (`dropdown.go:142`, `app.go:1548-1562`). Add `m.approval != nil` to the guard, clear `histSearch` on `approvalMsg`, and test: approval up + `/mo` draft + `tab` leaves the draft untouched.
- [ ] **D5 (Med):** the streamed live response has no row budget — one 6000-char delta renders 86 View rows on a 24-row screen and the head of the reply is invisible (`app.go:1544-1547`). Clamp the live region to the rows above the chrome; probe: one long delta ⇒ `View` rows ≤ height.
- [ ] **D6 (Med, verified):** `submit` clears the composer and appends history before checking refusals, so text refused during `/compact` or a `!` command is destroyed — paste chips included (`app.go:809-841`). Classify first; clear only on an accepted commit.
- [ ] **D7 (Med, verified):** `/undo` is the only worktree/transcript writer without `refuseRunning()` (`app.go:1095`). Add the guard and a refusal-table row.
- [ ] **D11/D12 (Low):** the `@` dropdown keys off the buffer's last word, not the caret, and steals `↑`/`↓` (`mention.go:39-45`); gate it on the caret. List modals (picker/login) draw the caret while discarding every key and paste; blur the textarea and re-focus on close.
- [ ] **D13 (Low):** no frame-height budget for panels — a tall draft plus any panel overflows the terminal, and the login provider list is unwindowed (`app.go:494,1552-1558`, `login.go:579-584`). One frame budget in `View`; window the login list like `pickerPanel`.
- [ ] **D9/D10 (Low, verified paths):** silent `ctrl+o`/`alt+t` on empty lists get a muted one-liner; `/copy` counts bytes and calls them chars (`app.go:923`) — `utf8.RuneCountInString` plus the P20 reword.
- [ ] **D14/P13 (Low):** tabs measure 0 cells before `Render` expands them to 4 (`message_style.go:107-117` vs `printItem`, pager title); expand tabs before measuring. One `clampCells` helper replaces `clampRunes`/byte-cut `firstLine`.
- [ ] **P3 (Med):** `ctrl+r` with zero history is invisible — the `no history matches` row is unreachable dead code and `esc` falls through to interrupt (`dropdown.go:166,367-369`). Render the empty state and keep `esc` cancelling.
- [ ] **P4 (Med, verified):** `lastAssistant` survives `/clear` and `/resume`, so the first `/copy` in a new session copies the old conversation (`app.go:1275-1309`). Clear it in both paths.
- [ ] **P5–P8 (Med):** approval keys not in a column; three list widgets with two visual grammars; panel chrome uses SGR faint instead of the theme's muted; `/help` has no command heading and unwrapped rows.
- [ ] **P9–P11 (Med):** the status bar shows `0/0 · $0.0000` before the first request; the pressure/compaction notices print raw token integers; the diff preview can show seven deletions and no additions.
- [ ] **P12, P14–P22 (Low):** duplicate `compacting…` transients; `/show` completions print the number twice; `enter` case sensitivity in the dropdown; heading levels collapse in markdown; `AbbrevHome` never fires on Windows; legend vocabulary drift; mode-surface disagreement; copy nits; the invisible armed-quit inside the pager (pairs with Task 3's `ctrl+c`); `hints.json` read-modify-write without flock (fix or document the exception).
- [ ] Run `make vet && make test`; each finding's test joins the table that already pins neighbouring behaviour. Line anchors are for `9874c40` and drift with edits — re-locate on implementation.

## Proposed improvements (from the polish review — proposals, need sign-off)

Ranked by user value (`I1–I12` in `.hermes/plans/tui-review-polish.md`); none scheduled. Cross-cutting refactors the review also named — one secondary grey, one legend builder, one copy owner — are cleanup-PR material, not feature work.

1. **I1** — type-to-filter in the `/model`, `/resume`, `/sessions`, `/mode` pickers (the `/model <arg>` dropdown already filters; the picker makes you arrow through 100+ rows).
2. **I2** — retries in the activity row (`retrying 2/5 in 8s · esc to interrupt`), not overwriting the cost field while the spinner says "working".
3. **I3** — make paste chips and `@` mentions discoverable: once-per-machine hint, a pastes counter on the lower rule, a placeholder that names `/`, `@`, `!`.
4. **I4** — approval context: a `in ~/projects/moca-dev · shell` row, and an optional `Question.Reason` ("because: rm always asks") rendered under the question.
5. **I5** — goal state in the status bar (`goal 3/8`, muted when paused) so an autonomous or restart-paused goal is visible without typing `/goal`.
6. **I6** — dropdown page keys (`pgup/pgdn/home/end`, mirroring the picker) and a truthful `enter` verb (`run` vs `complete`).
7. **I7** — copy from the pager (`y` → OSC 52, feedback in the title suffix while held).
8. **I8** — keep the cwd longer in the status bar: shrink to `…/moca` before dropping; move the version's drop rank first.
9. **I9** — one accent rule around the input, not two identical loud rules.
10. **I10** — `/login` on a local provider offers `No key — this server needs none` instead of a dead-end key prompt.
11. **I11** — bare `/model` mid-run prints a header explaining the switch is refused and how to get there.
12. **I12** — show tool duration ≥2s on the item line (thinking items already carry `· 3s`).

## Verification (whole plan)

- Baseline check during planning: **9 existing tests passed across `internal/tools` and `internal/tui`** with `-race -count=1`, covering serial shell execution, later denial, partial apply, replay, pager search/approval, delayed release and width. These are baseline checks, not tests of the proposed features.
- Implementation gate: `make build && make vet && make test`; `go test -tags counts ./cmd/moca -run '^TestSpecsTestCount$' -count=1 -v`. Existing schema/off-prompt and self-knowledge mirror tests must stay green. Run `graphify update .` after code changes. No model benchmark: there is intentionally no model-visible change.
- New smoke gate, after building: `go test -tags 'acprehearsal,pagergate' -run '^TestCodemodeScrollbackPager$' -count=1 -v ./test/evals/acpc -args -moca "$PWD/bin/moca"`. Require the named test's PASS line. Keep wide/narrow captures on failure. Negative controls: clipping the pager at the preview length, dropping the last command, disabling navigation, or removing a binding group from one help surface must each fail its own assertion.

## Out of scope (v1)

Live progress/spinner changes; per-subcall scrollback items; generating new codemode diffs; tracing child-process argv after shell expansion; configurable keymaps; persistent command/output history. Existing diffs remain pageable. A full command means the host-observed invocation, not every subprocess a shell might have spawned.

## Risks / decisions

Full output means all output the runner actually captured, not bytes it already discarded. The command count is host invocations that started, not syntactic shell segments.
