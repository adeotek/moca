# Codemode activity receipts, numbered-item navigation and keyboard help — Implementation Plan (consolidated contract)

> **For Hermes:** use the `subagent-driven-development` skill to implement this plan task-by-task. Steps use `- [ ]`; `moca execute docs/plans/<this file>` can walk it too. This is a proposal, not approval to implement, commit or release.

**Status: implementation contract.** This file consolidates revisions 1–4 and the three same-day predecessors into one operative plan. The review record — every finding the four revision passes raised, with its evidence and the revision that fixed it — is **Appendix A**: it is history, and where one of its lines disagrees with the text above, the operative text wins (cells that would read as current fact are annotated in place). Two implementation-shape decisions are Ben's and marked in the text: whether the generated file diffs are redacted (V4-4) and the direct `github.com/atotto/clipboard` require (V3-8). The superseded files are deleted in the final implementing PR (see Global Constraints).

**Goal:** a codemode call says in one scrollback line what the host actually did, the pager shows every command with its full arguments and result, `[`/`]` move between numbered items, and one complete key reference is reachable from `Ctrl+/` or `/help` without losing a draft or a place.

**Architecture:** the host records what it observed — one collector per outer `codemode` call, created by `Registry.Run`, reachable by the dispatcher through `tools.Env`, attached to a non-serialized `Result` field. The TUI derives two views from that record: a one-row preview and a lazily built full-document pager. Numbered navigation resolves neighbours through the existing `Items`. Both help surfaces render one catalog defined in `internal/tui/keybindings.go`.

**Tech Stack:** Go 1.27.4. `github.com/charmbracelet/x/ansi` v0.12.0 — already a direct require in `go.mod` — supplies the grapheme walk (`FirstGraphemeCluster`, `ByteToGraphemeRange`; UAX #29 via clipperhouse/uax29) and the **cell** fits (`StringWidth`, `Truncate`). The last two measure cells, not clusters: `Truncate` is `truncate(GraphemeWidth, …)`, so a 128-cell cut holds fewer than 128 CJK clusters — the 128-cluster budget must be counted, never truncated (V3-6). UI deps under the `charm.land/` vanity paths: Bubble Tea v2.2.0, Bubbles v2.2.2, Lip Gloss v2.1.1. No new module: Task 5 row 4 promotes `github.com/atotto/clipboard` from Bubbles' indirect require (`go.mod:19`) to a direct one for the app-owned `Ctrl+V` reader (V3-8) — the module graph does not change, the require block does.

**Spec:** `docs/specs/SPECS.md` is normative — §3.5 and §3.5.1 (TUI), §4 (codemode), §15 (counts). `docs/specs/codemode.md` §"Result and bounds" gets one sentence stating that the display trace is not part of the model receipt and is not persisted. Each PR carries its own SPECS edit.

**Baseline:** `fix/codemode-scrollback`, code at `9874c40` (`114385f` and `b395263` add only plan docs — verified, no code delta). Every anchor in this contract was re-verified at `b395263`, and the call sites, status values and line arithmetic the new signatures touch were re-derived on the last pass; Appendix A records both passes (V2-6, V3-10, V4-1…V4-12). Anchors drift with edits — re-locate on implementation.

**Sequencing:** PR A (capture + views) → PR B (navigation + help; B's acceptance test navigates codemode items, so it lands after A). PR C (independent defects) may land before A, between A and B, or after — but **rows 2 and 6b** must land no later than B — row 2 is the visible-layer precedence fix, whose minimal form Task 3 Step 3 covers, and 6b is the alt-screen view flags Task 4's overlay reuses; the other High rows (1, 3, 4, 5) are independent of B (V2-4). **The gate harness ships with the PR it gates** (V2-3): Task 6's harness plus its capture, restart and codemode-off legs land in PR A; its nav, help and decoder legs in PR B. The capture leg asserts rows, pager bodies, arguments and the model payload only — every `[`/`]` assertion belongs to the nav leg, because `[`/`]` is Task 3's PR-B work (V3-2). **The doc counts move with the PR that moves them** (V3-1): every PR that adds a tracked `.go` file bumps AGENTS.md's opening count in the same commit, because `TestAgentsGoFileCount` runs in the ordinary suite; the final implementing PR carries the `counts`-tag test recount and the family deletion. PR D (polish) is optional and last. No version bump: several PRs share the next release pass.

## Global Constraints

- **Presentation only.** No change to permissions, execution budgets, call bounds, tool schemas, prompt text, model-facing `Result.Content`/`Summary`, session format, journals, sidecars, `slog`, ACP tool-call cards or `-p` output. The eight frozen schemas and `internal/tools/testdata/schemas.golden.json` stay byte-identical; `TestCodemodeSpecFrozen` stays green untouched.
- **Retention (confirmed):** the execution trace lives in memory only, for the interactive TUI only. Not in transcripts, sidecars, journals, logs, caches, spill files or the overflow directory — not even temporarily. Closing and reopening the pager in the same session preserves it; `/clear`, `/resume` or exit releases it. Cross-restart full traces would be a separate opt-in privacy decision (out of scope).
- Capture is **off by default** and enabled only by `tui.Run`. `-p`, ACP, `moca execute`, the trust prompt and setup-before-agent do not enable it.
- **One numbered item per outer tool call.** No per-subcall items, no renumbering of existing history.
- **Observation, not inference.** Display facts come from host-observed dispatch and settle points — never from the JS source, `ExecutedSegments`, guest-returned text, guest `value`/`text`/`log`, or a reconstructed argv.
- Every PR: `make vet` + `make test` green (`-race -count=1`); AGENTS.md's Go-file count and SPECS §15's headline updated for what the PR adds — `cmd/moca/counts_test.go` pins both in the **ordinary** suite, so a PR that adds a tracked `.go` file and skips the bump is red before review (V3-1) — CHANGELOG entry, `graphify update .` after code changes. Commits only with explicit approval; `main` is PR-only; subjects `[{type}:{category}] short description`. The whole 2026-12-08 plan family — this contract, v1–v4 and the three consolidated predecessors — is deleted in the final implementing PR, before the graph refresh (house precedent `d166676` dropped retired plans wholesale; V2-12).
- Untrusted text goes through `tui.Sanitize` before styling in both views; the trace is display data and never carries terminal control bytes into a styled string unescaped.

## Review Focus

| Decision | Rationale | Veto point (Ben may prefer otherwise) |
|---|---|---|
| Capture is TUI-only and in-memory; the model never sees it and nothing persists it | Keeps the model receipt, cache behaviour and transcripts untouched; the privacy trade-off is explicit: terminal scrollback/recording can still retain what was displayed | If ACP clients need the same detail, that is a separate ACP-surface decision (and a different retention question) |
| One collector per outer `codemode` call at `Registry.Run`, handed via `Env` | Covers normal, error, stop, panic and session-repair paths with one handoff; no process-global; mirrors the existing per-call `env.bindEffectCall()` pattern | A `codemodeTool`-local collector is smaller but misses the panic/recovery paths |
| A "command" = one shell invocation the host observed start; `a && b` stays one; a nonzero exit still ran | The host cannot claim which shell branches or children ran; refused/never-started calls must not inflate the count | Counting `ExecutedSegments` would be cheaper but is a display lie (F3) |
| Preview budget: 128 grapheme clusters for the joined operands, ellipsis **inside** the budget; cells are a second fit | Width and wrapping must never make the last argument inaccessible; the pager has no preview limit | A byte-based cap would split multibyte text and mismatch what the user perceives |
| Row elapsed time covers the whole outer call, approval and apply included; labelled | Apply is often the slow part of a stage call; reusing the receipt's `ms` would hide it (F13: `ms` is measured around `Execute` only) | The model receipt's `ms` keeps its current meaning — never redefined for the UI |
| Item numbers stay unique for the whole process; `/clear` and `/resume` continue the counter; `/show` and `[`/`]` address live items only | Visible `#n` restart at #1 while old `#n` rows remain on screen makes every reference ambiguous | Restarting is acceptable only if old rows are marked stale — rejected as noisier |
| `ctrl+c` in the pager closes the pager only; composer quit/clear semantics unchanged | Today it routes to `ctrlC()` and silently destroys an invisible draft (F6) | None proposed; this is a verified defect fix |
| One keybinding catalog behind `Ctrl+/` (bindings only) and the end of `/help` | Two hand-maintained lists drift; context labels explain reused keys | Full dispatch refactor into catalog-declared bindings is out of scope; a parity test pins the inventory instead |
| Session delete requires an explicit `y`/`Y`; Enter cancels | Today Enter deletes a session while the legend says `[y] delete · [n] back` (verified in source) | None proposed; Enter-to-delete is unsafe |
| Redaction is producer-side, best-effort, never alters the executed command | One choke point before any TUI surface; recognized shapes + sensitive field names only, explicitly not a guarantee against arbitrary user secrets | Stronger claims need a secrets model this project does not have |
| Live detail is a live-session feature: resume shows the stored receipt's facts plus a not-saved notice | Avoids inventing commands from JS and avoids a command-history database | Persisting raw commands would be a separate opt-in retention feature |

## Findings (why this design)

- **F1 — the generic row is built before rendering.** `internal/tools/codemode.go:229–243` marshals `codemodeOutput` and sets `Summary` to `codemode: program ok (N calls, Mms)` / `applied …`. `internal/tui/items.go:42–54` prepends the tool name and uses `Detail` else `Content` as the body. `cmd/moca/oneshot.go:90–95` also prints `Summary` to stderr — commands there would widen disclosure beyond the TUI.
- **F2 — the host facts exist at dispatch/settle time.** `liveLane.shell` (`internal/tools/codemode.go:562–628`) decodes the submitted command, gets `shellRun` back from `(shellTool{}).run` and settles it with `settleShell` (`:660–682`). `shellRun` (`internal/tools/shell.go:137–150`) carries `Started`, `ExitCode`, `TimedOut`, `Output` (pre-truncation), `CtxErr`, `Err`, `Class`. The guest reply is truncated at `:615` (`Truncate(rep.Output, shellMaxOutput)`, `shellMaxOutput = 12_000`); the runner itself keeps the first and last half of 64 KiB with a visible `[… N bytes omitted]` marker (`internal/tools/shellrun.go:102–139`).
- **F3 — attempts and batch suffixes are not execution evidence.** `internal/codemode/host.go:256–258` increments `st.calls` on admission, and `:506–524` admits a batch before its elements run; the unstarted suffix is not an observation. `ExecutedSegments` (`internal/tools/runstate.go:135–169`) splits at `;`/`&&`/`||`/`|`, strips `rtk` and env assignments — correct as *policy evidence*, wrong as a display source.
- **F4 — live and replay are different, and replay's join is broken for reused IDs.** `internal/agent/agent.go:654/658` emits the complete `Result` to `ToolEnd`; the synthetic recovery results at `:677/:692` carry only `Content` and `IsError`. Replay builds `results map[string]llm.ToolResult` keyed by `CallID` (`internal/tui/replay.go:64–71`) and attaches by ID (`:112`) — two uses of one ID make the later result overwrite both (a probe reported in one predecessor produced the second receipt in both items; the overwrite is visible at `:64–71`).
- **F5 — navigation needs a number, not a title.** `Items.Get` is positional today — it bounds-checks `1..len(list)` and returns `list[n-1]` (`internal/tui/items.go:57–63`), `add` numbers `len(list)+1` (`:25`) and `/show N` resolves through it (`app.go:929–933`), all fine only while `N == position`; `newPager` keeps only `title`/`body` (`internal/tui/pager.go:14–34`); the approval pager builds a synthetic unnumbered `Item` (`internal/tui/app.go:746`).
- **F6 — current pager/modal defects (source-verified).** `ctrl+c` in the pager branch routes to `m.ctrlC()` (`app.go:696–697`), which clears the draft or arms quit (`:792–801`) — an invisible draft is destroyed; `TestPagerCtrlCClearsTextarea` (`polish_test.go:42`) pins the old meaning inside the pager and must be repinned. `search()` sets `cur = 0` and never scrolls (`pager.go:65–72`), while `n`/`N` step the viewport and `cur` independently (`:103–113`) — counter and visible match diverge. Case folding falls back to case-*sensitive* search when lowercasing changes byte length (`:47–50`). `tea.PasteMsg` is dropped whenever a pager or picker is open (`app.go:561`), so a paste into pager search never lands. The pager header appends an unbounded suffix and truncates the title to whatever is left, with no minimum budget (`pager.go:132–151`). The alt-screen `tea.View` returns without `KeyboardEnhancements`/`ReportFocus` (`app.go:1538–1542`) while the composer view sets both (`:1592–1594`).
- **F7 — item numbers restart.** `m.items = Items{}` on `/clear` (`app.go:1301`) and on resume (`replay.go:211`) while earlier `#n` rows remain in scrollback.
- **F8 — help is a one-liner, and modals get keys first.** `renderHelp` ends with a hand-written partial key line (`internal/tui/commands.go:238–241`). The help commands/templates/skills blocks are real `HelpText`/`StyledHelpText` (`commands.go:148–159`); only the key inventory is missing. Login and pickers receive keys before `handleKey` (`app.go:569–575`).
- **F9 — the decoder's actual wire spellings (measured this session, Bubble Tea's own decoder).** `ESC[47;5u` → `ctrl+/`; `ESC[95;5u` → `ctrl+_`; legacy byte `0x1f` → `ctrl+_`; plain `/` → `/`; `?` → `?`; `_` → `_`; `ESC[47;2u` → `/`. Bind `ctrl+/` and `ctrl+_`, never bare `/`, `?` or `_`. Existing wire-test pattern: `internal/tui/keyboard_test.go:24–38` (`decodeKey`). The spellings were re-measured independently at v2 through the same decoder and held (V2-8).
- **F10 — modal precedence is inverted.** `Update` routes keys to `login` → `pick` → `handleKey` (`app.go:569–575`) while `View` draws the pager before pickers (`:1538–1552`). A late `modelsRefreshedMsg` opens a model picker with no pager guard (`:597–612`), producing an invisible modal that owns the keyboard; `q` then goes to the picker and the visible pager stays open.
- **F11 — stage facts are richer than the receipt.** `stageTargetRow` carries `Op` (`create|replace|edit`), `Path`, `Status`, `Bytes`, `SHA256`, `Created` (`internal/tools/stage.go:517–524`); `stageBatch` carries `Staged/Applied/Discarded/Unknown` (`:529–538`); the lane retains pre/post images under `maxStageRetained = 2<<20` (`:46`), `maxStageFile = 512<<10`, `maxStageTargets = 32`, `maxStageEdit = 32<<10`; `landed` and `singleStatus` are the confirmed outcomes (`:105–110`); a unified-diff **hunk** renderer already exists (`formatDiff`, `internal/tools/editapply.go:213`) — it renders hunks (`hunk` is a start line plus old/new slices, `:12–15`), and a pre/post-image pair supplies none, so the pair needs a hunk builder as well (V3-7; Task 1 names it).
- **F12 — the credential recognizer returns a class, not offsets.** `internal/secret.Match` (`internal/secret/secret.go:81–101`) returns `(class, ok)` and deliberately skips variable references (`${VAR}`, `$VAR`, `env:VAR`) and prose. `secret` is a leaf package that imports nothing internal; `tools → secret` respects the import direction. A span redactor and a sensitive-key predicate are additive exports.
- **F13 — the timing split.** `codemodeTool.Run` measures `ms` around `Execute` only (`internal/tools/codemode.go:191–193`); `lane.apply` runs afterwards (`:211`). The display elapsed must be measured outside that, around the whole outer call.
- **F14 — the tests that exist and will be repinned or extended.** `TestPagerCtrlCClearsTextarea` (`polish_test.go:42`), `TestSessionsDeleteFlow` (`sessions_test.go:104`), `TestMatchRanges`/`TestPagerSearch` (`nav_test.go:307/317`), `TestCodemodeSpecFrozen` (`codemode_spec_test.go:17`), `TestSelfKnowledgeReferencesAreByteIdentical` (`sync_test.go:19`), `TestSpecsTestCount` (`cmd/moca/counts_run_test.go:21`), `TestHelpTextAlignsWideRuneNames` (`commands_test.go:244`).

**Keep as-is:** the model-facing codemode envelope and journal; direct `edit`/`write` inline diffs; off-mode ordinary tool rows; pager `n`/`N` as *match* steps (not item steps); `q`/`esc` close; `/help` command order and column alignment; the composer's own `ctrl+c` clear/quit; the runner's 64 KiB capture and omission marker; every existing per-call bound.

**Rejected:**

- `ExecutedSegments` as a display source — splits operators, strips `rtk`, loses quoting (F3).
- Parsing JavaScript or guessing from the guest source — the live receipt exists precisely because the source does not prove execution.
- One top-level item per nested command — renumbers `/show`, thinking and tool history.
- Persisting raw commands by default — a privacy decision that needs its own opt-in.
- Writing traces to a spill/overflow file so a long session "fits" — puts display data where the model can read it.
- Rerunning a command or expanding its environment to fill display gaps — creates new effects to serve a UI.
- A per-surface key list — drift by construction.
- A process-global collector — leaks across sessions and frontends; the per-call seam already exists.
- Asking the model to summarize what it ran — model-authored evidence is not host observation.

**PR grouping**

| PR | Branch | Tasks | Behaviour change | Gate |
|---|---|---|---|---|
| A | `fix/codemode-scrollback` (existing) | 1–2 + Task 6 (harness, capture/restart/off legs) | Yes: codemode row + pager + replay receipt | unit race + `tuigate` harness + capture/restart/codemode-off legs |
| B | `fix/tui-navigation` | 3–4 + Task 6 (nav/help/decoder legs) | Yes: `[`/`]`, header/search fixes, `Ctrl+/`, `/help` suffix | unit race + `tuigate` nav/help legs |
| C | `fix/tui-defect-fixes` | 5 | Yes: independent correctness fixes (C may land first) | each row's regression + unit race |
| D (optional) | `chore/tui-polish` | 7 | Yes, cosmetic only | unit race |

## Design

### What the user sees

Expected UI, not captured output:

| Host observations | Numbered row on a sufficiently wide terminal |
|---|---|
| Two shell invocations completed | `▸ #90 codemode ran 2 commands (rtk grep -n TODO internal; ls -la docs) (4840ms)` |
| A read followed by a confirmed two-file apply | `▸ #91 codemode applied 2 files (config.go; config_test.go) (28ms)` |
| Only local inspections | `▸ #92 codemode inspected 2 items (read go.mod; ls internal) (6ms)` |
| Pure JS, no capability calls | `▸ #93 codemode computed locally (0 host calls) (3ms)` |
| First command completed, second refused and not caught | `✗ #94 codemode refused · ran 1 command (ls docs) (18ms)` |
| Mixed: one apply, one command, one read | `▸ #95 codemode applied 1 file · ran 1 command (note.txt) (147ms)` |

**Row rules.** The headline picks the highest-priority kind: confirmed file applies → started shell commands → other operations. Other kinds appear as counts (`· ran 1 command`), not as extra operands. The parenthesized operand list holds the leading kind's operands **in dispatch order**, joined with `; `. A nonzero exit is still a command that ran. A started command with an uncertain settle reads `started · outcome unknown`, never success. Refused and never-started calls do not enter the count; a refused or unknown inner call is shown and labelled as such even when the guest caught the error, while the outer `IsError` alone owns the `✗` mark. Partial/unknown/stopped/refused outcomes outrank any success-sounding headline; the outer `IsError` still owns the `✗` mark. Never infer files changed by a shell command. Pure computation with no host calls says so; a program rejected before dispatch says why.

**Preview algorithm (exact).**
1. Expand tabs; render newlines/tabs visibly in the one-line form; keep quoted spaces and `rtk`.
2. Join operands with `; `.
3. If the joined string is ≤ 128 grapheme clusters, keep all; otherwise keep the first 127 and append `…` (the ellipsis is inside the 128 budget). Count clusters with `ansi.FirstGraphemeCluster` in a loop (or `ansi.ByteToGraphemeRange`): `ansi.Truncate` and `ansi.StringWidth` are **cell** budgets — grapheme-safe, not grapheme-counting — and a 128-cell cut holds fewer than 128 wide clusters (V3-6).
4. Fit to terminal **cells** via `ansi.StringWidth`/`ansi.Truncate`: shrink the preview first; if number/count/outcome/time still do not fit, drop the parentheses and the operand list; never wrap the item and never build the pager body from this string. The fit needs a width **and the `mark #n ` prefix every item line carries**, so it is made once, inside `add`: it assigns `n`, measures `prefix := mark + " #" + n + " "`, and builds the text with `codemodeRow(rec, width - ansi.StringWidth(prefix))`; `AddTool(call, r, width)` threads the width and `printItem` prints the finished row, its clamp a no-op (V4-1). `width == 0` (no `WindowSizeMsg` yet, or a unit test) means unbounded: the 128-cluster budget applies and the cell fit is skipped.

**Pager (full receipt).** Header: `#N · codemode · <lane> · <status> · <elapsed>` plus a width-aware suffix (`[/] prev/next · / find · q back`). Body, in order:
1. One numbered block per **host operation in dispatch order**: shell blocks carry the complete command line as submitted (quoting, flags, redirections, multiline text preserved), effective cwd, effective timeout, observed outcome, exit code when known, per-op elapsed, and the full captured combined stdout/stderr (including the runner's `[… N bytes omitted]` marker). Refused/unstarted blocks say `not run — refused` with the reason and carry no exit code. Repeated commands get separate blocks.
2. Non-shell blocks (read/search/ls/web/MCP/batch elements) carry the operation, the supplied arguments, and the host reply/error — structured fields, not labels.
3. A **file outcomes** section from confirmed stage rows: `created|replaced|edited <path>` (from `Op`/`Created`), `applied|not_started|unknown`, bytes, and one unified before→after diff per applied text change, generated from the retained pre/post images through `stageHunks` and `formatDiff` (V3-7). A discarded proposal is not an applied diff; non-text or newline-only changes say so instead of faking a diff. Diff text is capped at 64 KiB per file and 256 KiB per program with a visible `… omitted` marker.
4. The program's return: guest `text`, `log`, `value` and diagnostics under distinct labels — data, never operation rows.

`/` searches the whole body including arguments; `n`/`N` keep their match meaning. The body is built only when the pager opens.

### Capture record

```go
// internal/tools — package tools
type CodemodeDisplay struct {
    Lane    string
    Elapsed time.Duration // around the whole outer call: approval + apply included
    Stop    string        // "" | the barrier cause (steer/cancel/timeout)
    Ops     []DisplayOp   // dispatch order
    Files   []DisplayFile // confirmed outcomes, landing order
}
type DisplayOp struct {
    Kind    string // "shell" | "read" | "search" | "ls" | "web" | "mcp" | "batch"
    Target  string // mcp: server/tool; else the operation's target
    Command string // shell: the complete submitted command line, redaction applied to the display copy only
    Cwd     string
    Timeout time.Duration
    Outcome string // the effect rows' stored values: completed | refused | not_started | outcome_unknown (V4-12)
    Cause   string // timeout | cancelled | host | journal | steer
    Exit    *int
    Output  string // shell: rep.Output as captured (bounded by the runner)
    Args    json.RawMessage // non-shell: the supplied arguments — values redacted first, then capped at 8 KiB per op with a visible truncation mark; the order is the contract, because a truncated RawMessage no longer parses (V2-9, V4-5)
    Reply   string          // non-shell: the host reply or typed error, redacted, capped at 64 KiB per op (the runner's shell capture budget) with a visible truncation mark
    Elapsed time.Duration
}
type DisplayFile struct {
    Op, Path, Status string // Status: applied | not_started | unknown
    Created          bool
    Bytes            int
    Diff             string // generated at finalize, capped
}
```

`Result` gains `CodemodeDisplay *CodemodeDisplay` with `json:"-"` (field name and type may share the name). `Env` gains `CaptureCodemodeDisplay bool` and one per-call collector field, set and cleared by `Registry.Run` exactly like `env.bindEffectCall()`/`clearEffectCall()` (`tool.go:656–657`; V3-10). `agent.StartOptions` gains the same flag and passes it into the `tools.Env` literal at `start.go:397–403`; `tui.Run` sets it once beside the `o.Start.Emit`/`o.Start.Ask` assignments (`app.go:1786–1787`) so `/clear` and `/resume` inherit it through `m.start`.

**Collector lifecycle.** `Registry.Run` creates the collector for `call.Name == "codemode"` when the flag is on, around `runRecovered`; every return path (normal, error, stopped, panic, session repair) attaches whatever was observed plus `Elapsed = time.Since(start)`. One collector per outer call is also the right granularity for refusals: the dispatcher's own `Interrupted` barrier (`codemode.go:420–422`) and its unknown-name error return **before** any lane, so `codemodeDispatcher` records those as a refused block for the capability the guest asked for (`Outcome` = `effectRefused`, the reason in `Cause`) and each lane records what it settles (V3-9). A call rejected before dispatch has **no record**, not an empty successful one. `webTool` produces none.

### Redaction

Producer-side, one policy, applied when the display copy is built (never to the executed string):
- **Value spans** by the existing recognition classes (`internal/secret`), adapted to return span offsets; replacement `[redacted:<class>]`.
- **Structural fields**: an argument key matching the sensitive-key table (`secret.Key` — the `key|token|secret|password|auth` table, already exported) has its value replaced with `[redacted]`; a value that cannot be separated is `[redacted]`.
- Applies to commands, non-shell args, replies, error text, output **and the generated file diffs** — a diff is a display copy of file content, and a staged config file can carry a credential; skipping it would make "one choke point before any record reaches the TUI" false (V4-4). Keeps option names, paths, unrelated arguments and variable references (`${VAR}`, `$VAR`, `env:VAR`) visible.
- Stated plainly in SPECS and the docs: best-effort recognition of *known credential shapes*, not a guarantee against arbitrary user secrets. The pager is local; terminal scrollback/recording can retain what was displayed.

### Item numbering and navigation

`Items` gains a monotonic `next` counter: `add` uses `next++`, and a new `Reset()` clears the list while keeping `next`; `/clear` (`app.go:1301`) and resume (`replay.go:211`) call `Reset()` instead of assigning `Items{}`. `pagerModel` gains `n int` (0 = unnumbered). `[` = previous (older), `]` = next (newer), resolved in the pager branch of `handleKey` only when the search field is not active, via `m.items.Get(current ± 1)`. `Items.Get` is redefined number-keyed — it resolves the item whose `N` matches the argument (a linear scan over the live list), and `Last()` reads the list tail directly instead of `Get(len)`; the counter `Reset()` preserves makes every post-reset `N` exceed the positional list, and the current `Get` (`items.go:57–63`, also `/show`'s resolver at `app.go:929–933`) would refuse them (V2-2). A switch reuses `openPager`, keeps the alt screen, resets query/highlights, starts at the top, and does not release held prints; a boundary or an unnumbered approval pager is a no-op with scroll/search state intact. No wrap, no filtering by kind; items appended while open become reachable. `ctrl+c` in the pager closes it like `esc`/`q` (never `m.ctrlC()`); the pager view carries the same `KeyboardEnhancements` and `ReportFocus` flags as the composer view.

### Help: one catalog, two surfaces

New `internal/tui/keybindings.go` defines scoped rows (`Context`, accepted keys/aliases, action label, conditions) and a renderer. Contexts: composer editing/newline/history, run interrupt/quit, `/` dropdown and `@` completion, pickers and delete confirmation, approvals (including gated choices and the idle/draft guards), login/setup, numbered pager (scroll/search/item nav), and help itself. Effective widget entries are derived from the live textarea/viewport keymaps, aliases are grouped on one line, and shadowed bindings are excluded.

- `/help` keeps commands, prompt templates, skills, auto-skills and `!`/`!!` first, then appends the complete grouped **Key bindings** section in place of the current one-liner. `HelpText`/`StyledHelpText` stay text-equivalent after stripping styles.
- `Ctrl+/` (and legacy `ctrl+_`) toggles an **unnumbered** overlay: alt screen, own viewport, `/` search, `n`/`N`, `q`/`esc` close, `esc` cancels search input first. It is intercepted in `Update` **before** modal dispatch, never steals bare `/`, `?`, `_` or `Ctrl+O`, carries static binding data only (never draft, login or approval content), and restores the underlying item offset, query, draft/caret, picker selection or approval on close. While it is open, `hold` also holds scrollback prints.
- If an approval arrives behind help, the overlay shows `approval pending — ctrl+/ or q returns`; nothing is answered. A help overlay in the pre-trust prompt is out of scope (two-option prompt, static data, little value).

## Tasks

### Task 1: Capture display-only activity at the host

**Files:**
- Create: `internal/tools/codemode_display.go`, `internal/tools/codemode_display_test.go`
- Modify: `internal/tools/tool.go` (`Result`, `Env`, `Registry.Run`), `internal/tools/codemode.go` (dispatcher, `liveLane.shell` — including the per-op elapsed around the run, `mcpCall`, stage finalize), `internal/tools/stage.go` (retain outcome facts + final images for the display diff), `internal/secret/secret.go` (span redactor + sensitive-key predicate), `internal/agent/start.go` (`StartOptions` → `tools.Env`), `internal/tui/app.go` (`Run` sets the flag)
- Tests: `internal/tools/codemode_display_test.go`, `internal/tools/shell_test.go`, `internal/tools/stage_test.go`, `internal/secret/secret_test.go`

**Interfaces:**
- Produces: `tools.CodemodeDisplay`, `DisplayOp`, `DisplayFile`, `Result.CodemodeDisplay`, `Env.CaptureCodemodeDisplay`, `secret.RedactSpans(text) (string, int)` — the int is the count of spans replaced, the number tests assert on (V2-10) — and the sensitive-key predicate is the existing `secret.Key` (`secret.go:54`): reuse it, never add a second one for the same table (V4-3). The shapes above are the contract.

- [ ] **Step 1: Write failing producer tests first.** Use the real codemode registry and a scripted provider/host journal: a loop generates two actual command strings (`rtk grep …` and a runtime-assembled `ls …`); a dead JS branch, a denied command, a timed-out start and a later throw do not inflate or erase the ran list; duplicate invocations get separate blocks; a nonzero exit stays `completed`. For stage: restaging the same path, an applied two-file batch, a discarded proposal and a partially confirmed batch (rows `applied`/`not_started`/`unknown`).
- [ ] **Step 2: Run** `go test -race -count=1 ./internal/tools ./internal/secret`. Expected: FAIL (fields/types absent).
- [ ] **Step 3: Implement the seam.** `Registry.Run` creates the collector for `codemode` when `env.CaptureCodemodeDisplay`, stores it on `Env` for the call, and attaches the result on every return path; `defer` clears it. `liveLane.shell` records the decoded command, cwd, effective timeout, `settleShell` outcome, exit, `rep.Output`, and elapsed around `(shellTool{}).run`. `mcpCall` records the proxy fact, not the remote text. Non-shell lanes record `Kind`, `Target`, bounded supplied args and bounded reply/error. Stage finalize records confirmed `landed`/`singleStatus`/batch rows, `Op`, `Created`, bytes, and generates one final diff per applied path from the retained pre/post images (capped) — through `stageHunks(orig, upd []string) []hunk` (one hunk per contiguous run of differing lines — adjacent changes merge, hunks stay ordered and never overlap — in `stage.go`) feeding `formatDiff`: `formatDiff` renders hunks and a whole-file replace has none (V3-7). The dispatcher records its own refusals before any lane runs: the `Interrupted` barrier (`codemode.go:420–422`) and the unknown-name error become refused blocks for the requested capability, reason in `Cause` (V3-9).
- [ ] **Step 4: Redaction and sanitization.** Build the display copy through the span redactor and the sensitive-key predicate; escape terminal controls with `tui.Sanitize` at render time (Task 2), not by mutating the record. Order for `Args`: redact the parsed values, re-marshal, then cap — a cap applied first leaves invalid JSON and the key-based pass cannot run (V4-5). Never modify the executed command or the model result.
- [ ] **Step 5: Prove off-by-default and containment.** With the flag off, `Result.CodemodeDisplay` is nil everywhere; `-p`, ACP and `agent` recovery results never carry it. Assert the record is absent from `Content`, `Summary`, journal payloads and `slog` (a runtime-built marker string reaches the record but none of those).
- [ ] **Step 6: Run** `go test -race -count=1 ./internal/tools ./internal/secret ./internal/agent ./cmd/moca`. Green; `make vet`.

### Task 2: Preview row, full pager body and replay receipt

**Files:**
- Create: `internal/tui/codemode_item.go`
- Modify: `internal/tui/items.go` (`add` takes the record **and** the width, numbers, measures the prefix and builds the row; `AddThinking` passes `nil, 0`; `AddTool` fills from the result and threads the width), `internal/tui/pager.go` (`newPager` resolves a codemode body), `internal/tui/message_style.go` (`printItem` prints the already-fitted codemode line, one clamp only), `internal/tui/replay.go` (occurrence join; receipt-only fallback and row), `internal/tui/app.go` (`openPager` call sites)
- Tests: `internal/tui/items_test.go`, `internal/tui/nav_test.go`, `internal/tui/polish_test.go`

**Interfaces:**
- Consumes: `tools.CodemodeDisplay`.
- Produces: `func codemodeRow(rec *tools.CodemodeDisplay, avail int) (text string, ok bool)` — the text **after** the `mark #n ` prefix, fitted to `avail` cells, duration and operand list included (V3-3; `avail` is not the terminal width — V4-1) — `func codemodeBody(rec *tools.CodemodeDisplay) string`, `Item.Display *tools.CodemodeDisplay`, `func (s *Items) add(kind, mark, text, body string, rec *tools.CodemodeDisplay, width int) Item` and `func (s *Items) AddTool(call llm.ToolCall, r tools.Result, width int) Item` (V3-4, V4-1).
- Call sites the signature change touches, all of them (V4-6): `AddThinking` calls `add(…, nil, 0)`; `AddTool` at `internal/tui/app.go:1401` (pass `m.width`), `internal/tui/replay.go:112`, `internal/tui/activity_test.go:247` and `internal/tui/items_test.go:17/21/34/53`.

- [ ] **Step 1: Fail-first render tests through `agent.ToolEnd`/`Items.AddTool`**, not a bare string helper. Pin every row in the Design table (singular/plural, order, duration), the mixed-row rule, and 127/128/129 graphemes including multibyte text and the `…` inside the budget. Test newlines, tabs, escapes, and widths 20/40/80/120 through `AddTool(call, r, width)` — the path the TUI actually takes — assert `lipgloss.Width(it.Line) <= width` at each (prefix included — V4-1), and assert `printItem` leaves the line untouched (one clamp, not two — V3-3).
- [ ] **Step 2: Implement the preview.** Single-line each operand, sanitize before styling, apply the grapheme budget (counted, V3-6) then the cell fit (preview first, parentheses second) inside `codemodeRow(rec, avail)`, with `avail = width - ansi.StringWidth(mark+" #"+n+" ")` computed by `add` after it assigns `n` (V4-1). Thread the record through `add`, which appends its own copy: an `AddTool` that sets `Display` on the returned value leaves the stored item empty, and `Get` hands back the stored value (V3-4). Never build the body from the preview or `Result.Summary`.
- [ ] **Step 3: Implement the pager body.** Ordered blocks per the Design section; file outcomes from the record's pre-rendered `Diff` (Task 1's `stageHunks`→`formatDiff` pair); guest text/log/value under distinct labels; search covers arguments and output; body built on open only, then sanitized with `tui.Sanitize` before `vp.SetContent` (V4-10). `/show N` and `ctrl+o` must produce the identical body.
- [ ] **Step 4: Fix replay.** Replace the `map[CallID]` join with an occurrence join in transcript order within the displayed window; a reused ID pairs with its own use. A replayed codemode item shows the stored receipt facts (status, counts, confirmed paths, duration) plus `Full command details were not saved.`, and its one-line row reads `codemode · receipt only (N calls, Mms)` — `toolArgSummary` has no `codemode` case and leaves the row's tail empty today (V3-12) — so row and pager agree. The receipt body rides `Item.Body` through `Result.Detail` — `Display` is nil on replay, and `AddTool` falls back to `Content`, which on replay is the raw envelope JSON — so the replay path builds it with `codemodeReceiptBody(content string) string` (V4-2). Missing, malformed or older receipts say `details unavailable`; never borrow another turn's result. New calls after resume get their own live detail.
- [ ] **Step 5: Tests for replay and ordinary rows.** Two uses of one provider ID get their own results; recovery results (no display) fall back neutrally; ordinary tool/thinking rows and the existing direct-edit diff body are byte-unchanged.
- [ ] **Step 6: Run** `go test -race -count=1 ./internal/tui ./internal/tools ./internal/agent`.

### Task 3: Pager navigation, header, search and visible-layer precedence

**Files:**
- Modify: `internal/tui/pager.go` (item number, `[`/`]`, header budget, search ranges), `internal/tui/app.go` (pager branch, `ctrl+c`, paste routing), `internal/tui/items.go` (monotonic `next`/`Reset`), `internal/tui/dropdown.go` (`/show` hints), `internal/tui/replay.go` (`Reset` on resume)
- Tests: `internal/tui/nav_test.go`, `internal/tui/activity_test.go`, `internal/tui/polish_test.go`

- [ ] **Step 1: Fail-first `TestPagerAdjacentItems`.** Real numbered items: codemode output → thinking → edit diff. Open from `/show N`, `ctrl+o` and `alt+t`; assert title/body after both directions, including a Task-2 marker found when navigating back. Cover first/last/single, an item appended while open, an approval-only pager, and a search active (brackets literal).
- [ ] **Step 2: Implement navigation and numbering.** `Item.N` in `pagerModel`; `[`/`]` only when not typing; `Items.Get` at keypress time; reset query/highlights and `GotoTop`; no wrap; keep the alt screen and held prints; `Items.Reset()` keeps the counter on `/clear` and resume. `Items.Get` resolves by `Item.N` — number-keyed, not positional (V2-2) — and `Last()` reads the list tail; add a post-`/clear` leg: `/show` with a number above the list length resolves the right item, `[` from the oldest live item is a no-op — the reset's numbers are gone and the live list restarts at the preserved counter, so there is no predecessor to step to (V3-11) — and `]` then walks the post-reset items in order.
- [ ] **Step 3: Keep the pager topmost for input.** Keys must reach a visible pager even if a modal state exists behind it — that is Task 5 row 2's fix. If PR C has not landed when B is implemented, apply the minimal form here (route the pager branch before `pick`/`login`); C then keeps the request tagging and the guard. Test: picker state + pager open ⇒ `q` closes the pager.
- [ ] **Step 4: Fix `ctrl+c` in the pager.** Close the pager, never `m.ctrlC()`; repin `TestPagerCtrlCClearsTextarea` to the new contract and add: pager open + draft `x` + `ctrl+c` ⇒ pager closed, draft still `x`; composer `ctrl+c` clear/quit unchanged.
- [ ] **Step 5: Fix search.** Rune-wise case folding with an offset table back to original byte ranges (never a case-sensitive fallback); every match highlighted; a new query starts at the first match from the top and scrolls to it: set `YOffset(0)`, then `SetHighlights(ranges)` — that picks the first match at or below the new offset and its `showHighlight` calls `EnsureVisible`, so match 0 scrolls into view. **The pager owns the counter**: `cur` indexes the match list and is the only thing rendered as `n/N`. `n`/`N` call `HighlightNext`/`HighlightPrevious` and step `cur` in the same statement — the viewport moves its selection without scrolling an already-visible match, so a counter derived from `YOffset` would revert to the first on-screen match while the second stayed selected (V3-5); after `g`/`G`, which do move `YOffset`, recompute `cur` as the first range with `lineStart >= YOffset` (`viewport.go:578–592`; V4-7). Paste while `typing` appends the sanitized one-line query. Test from a scrolled start, with case-only matches (`HELLO`/`hello` beside `K`), and a pasted query.
- [ ] **Step 6: Header budget.** The header renders `#N` **once**: `newPager` strips the leading `mark #N ` from `it.Line` for the title (every item line carries one — `items.go:26`) and draws the number itself (V4-9). Build the suffix from richest to poorest (pending approval → item number → close → search state → nav hint) with a minimum title budget; exactly one row at widths 12/20/30/40, with and without a query; `g`/`G` then `n` keeps counter and selection aligned.
- [ ] **Step 7: Run** `go test -race -count=1 ./internal/tui`. Deliver a real `ToolEnd` while the pager is open; `]` reaches the new item while its scrollback print stays held until the normal close/release.

### Task 4: One keybinding catalog, `Ctrl+/` and the `/help` suffix

**Files:**
- Create: `internal/tui/keybindings.go`, `internal/tui/keybindings_test.go`
- Modify: `internal/tui/app.go` (intercept, overlay state, `hold`, View), `internal/tui/commands.go` (`renderHelp` suffix), `internal/tui/pager.go` (nav hint), inventory only: `internal/tui/approval.go`, `dropdown.go`, `picker.go`, `login.go`, `mention.go`
- Tests: `internal/tui/keyboard_test.go`, `internal/tui/commands_test.go`, `internal/tui/nav_test.go`

- [ ] **Step 1: Coverage fixture first, renderer-independent.** Every routed action with context, keys/aliases and conditions; reusable keys listed per context; shadowed bindings excluded; widget entries derived from the live keymaps (not copied defaults).
- [ ] **Step 2: Catalog + renderer**, headed **Key bindings**; `/help` appends it after commands/templates/skills/`!`/`!!`; `Ctrl+/` shows only it in a scrollable, searchable, unnumbered overlay. One maintained list.
- [ ] **Step 3: Intercept the chord** before modal dispatch, matching both wire spellings (F9); never bare `/`, `?`, `_`; `/help` remains the fallback where a terminal/multiplexer eats the chord. Pin both spellings with `decodeKey`.
- [ ] **Step 4: Overlay safety.** Static data only; no draft/login/approval content; `esc` cancels search first; `ctrl+c` closes the overlay like `q`, never `m.ctrlC()` (V2-11); close restores the origin (offset, query, draft/caret, picker selection, approval); pending-approval hint; resize handled; held prints released only on exiting the last alt-screen view.
- [ ] **Step 5: Tests.** Compare the standalone text to the complete ANSI-stripped `/help` suffix; for **every** catalog row, send its keys through `Update` in its context and assert the documented action — presence alone is not parity, and the numbered pager's keys are a switch in `pagerModel.update`, not a keymap the catalog can be derived from (V4-8) — including `[`/`]`, `n`/`N` and `Ctrl+/` itself; modal open/return with no side effects; help longer than one screen; existing alignment/color/control-byte tests stay green.
- [ ] **Step 6: Run** `go test -race -count=1 ./internal/tui`.

### Task 5: Independent defect fixes (PR C — may land first)

Each row lands with its named regression; rows marked **(verified)** are source-confirmed above, the rest need a reproduction before implementation. Anchors are for `9874c40`.

| # | Severity | Defect | Fix | Regression |
|---|---|---|---|---|
| 1 | High **(verified)** | Session deletion confirms on bare Enter while the legend says `[y] delete · [n] back` (`picker.go:60,137`) | Explicit `y`/`Y` only; Enter/`n`/`Esc`/`Ctrl+C` cancel | `TestSessionsDeleteFlow`: file survives Enter; `y` deletes; current/locked protected |
| 2 | High **(verified)** | Invisible picker owns the keyboard over the pager (`app.go:572–574` vs `:1538`; guard `:599`) | Keys route to the visible pager before `pick`/`login`; `modelsRefreshedMsg` guards on `m.pager != nil`; the picker request is deferred until the pager closes and discarded when superseded | Late refresh + `q` closes the pager; Enter does not choose an unseen model |
| 3 | High **(verified)** | `/copy` crosses sessions: `lastAssistant` survives `/clear` and resume (`app.go:921–925,1421–1424,1301`; `replay.go` resume), and "chars" counts bytes | Reset on `/clear`; on resume seed from the active history's last nonempty assistant text (independent of the 3-turn display cutoff); failed switch preserves old; `utf8.RuneCountInString` | Two distinct sessions; empty new session copies nothing |
| 4 | High **(verified)** | Composer `Ctrl+V` loses the clipboard read: Bubbles' private paste reply never reaches the app's paste path (`app.go:548–567`; Bubbles v2.2.2) | Own `Ctrl+V`: a package-var `readClipboard func() (string, error)` defaulting to `atotto/clipboard.ReadAll` (the reader Bubbles' textarea already uses; promoted to a direct require — V3-8) → app-owned message → insert at cursor through `input.Prepare`/paste-chip path; stale-guard on focus/session change; failure keeps draft + suggests terminal paste | Fake reader: controls, multiline, modal opening mid-read; real clipboard never touched |
| 5 | High **(verified)** | `FmtWindow` tests binary divisors first: `128_000 → "125k"`, `1_050_000 → "1050k"` (`format.go:29–41`) | Exact decimal millions → `M`; exact decimal thousands → decimal scale (`128k`, `1.05M`); exact binary multiples → `k`/`M`; else rounded `k`. Keep `131_072 → 128k` | `128_000→128k`, `1_050_000→1.05M`, `131_072→128k`, `1_048_576→1M`, existing rows |
| 6 | Medium **(verified)** | Dropdown renders/consumes keys under an approval panel (`dropdown.go:145`; `approvalMsg` at `app.go:585`) | Add `m.approval != nil` to the guard; clear `histSearch` on `approvalMsg` | Approval + `/mo` draft + `tab` leaves the draft untouched |
| 6b | Medium **(verified)** | The alt-screen pager view drops `KeyboardEnhancements`/`ReportFocus`, so `shift+enter` disambiguation and focus reports are off while the pager is open (`app.go:1538–1542` vs `:1592–1594`) | Set both on every alt-screen view (pager now, help in Task 4) | Same flags on the composer view and the pager view; `TestViewRequestsAlternateKeys` extended |
| 7 | Medium **(verified)** | `submit` clears the composer and appends history before refusals, destroying a refused draft and paste chips (`app.go:809–841`) | Classify first; clear/append only on an accepted commit | Refusal during `/compact` and during a `!` command keeps the draft |
| 8 | Medium **(verified)** | `/undo` is the only worktree writer without `refuseRunning()` (`app.go:1095–1106`) | Add the guard + a refusal-table row | `/undo` mid-run refuses |
| 9 | Medium **(verified)** | The streamed live response has no row budget: one long delta renders past the screen and hides the head (`app.go:1544–1547`) | Clamp the live region to the rows above the chrome | One 6000-char delta ⇒ `View` rows ≤ height |
| 10 | Medium | No frame-height budget for panels; a tall draft + any panel overflows; the login provider list is unwindowed (`app.go:1528+`, `login.go:579–584`) | One frame budget in `View`; window the login list like `pickerPanel` | Tall draft + each panel at heights 12/24/40 |
| 11 | Medium **(verified)** | `@` dropdown keys off the buffer's last word, not the caret (`mention.go:40–48`) | Gate on the caret; keep the email-address exclusion | Caret mid-buffer with a trailing word does not open `@` |
| 12 | Low **(verified)** | Tabs are measured as zero cells before the terminal expands them; two clamp helpers with different units (`message_style.go:107–117`; `clampRunes` `dropdown.go:402`, `truncCells` `status.go:258`) | Expand tabs before measuring; one `clampCells` helper on `x/ansi` (`StringWidth`/`Truncate` — V2-5) | Tab-bearing item line fits; existing clamp cases |
| 13 | Low **(verified)** | `ctrl+r` with zero history: the `no history matches` row is unreachable (`dropdown()` returns nil at `dropdown.go:166`; renderer at `:367–369`) and `esc` falls through to interrupt | Render the empty state; `esc` cancels | Empty history + `ctrl+r` shows the row; `esc` does not interrupt |
| 14 | Low **(verified)** | `/show` completions print the number twice (`dropdown.go:249–255`: name `N`, hint `▸ #N …`) | Strip the leading mark/number from the hint | Completion hint has one number |
| 15 | Low **(verified)** | `AbbrevHome` never fires on Windows (`format.go:49–53` uses `home+"/"`) | Use the platform separator | Windows-path unit case |
| 16 | Low **(verified)** | Markdown heading levels collapse to one bold style (`markdown.go:126–128`) | Level-aware styling (or drop the level claim) | `#`/`##`/`###` render distinctly |
| 17 | Low | Duplicate `compacting…` transient (status field `app.go:1080` + activity row `:1651`); status shows `0/0 · $0.0000` before the first request (`status.go:139–167`); pressure/compaction notices print raw integers; the diff preview can show deletions only (`diff.go:38–41`) | Reproduce each; then: one surface for `compacting`; `—` for unstarted usage/cost; `FmtTokens` in notices; reserve the first add and del when both exist | One row per finding |
| 18 | Low | Approval keys not in a column; three list widgets with two visual grammars; panel chrome uses SGR faint instead of the theme's muted role; `/help` has no command heading and no wrapped rows | One visual pass, one grammar; reproduce before changing | Rendered snapshots at two widths |
| 19 | Low | `hints.json` read-modify-write without a lock (`hints.go:25–42`) | Document as intentionally unlocked (worst case: a once-per-machine hint repeats) instead of adding a lock | Doc note only |
| 20 | Low | Silent `ctrl+o`/`alt+t` on empty lists (`app.go:743–757`) | Muted one-liner (`No tool output yet`, `No thinking block in this session`); never replaces an approval or the mode badge | Empty-state legs, no flood on repeat |
| 21 | Low | Legend vocabulary drift, mode-surface disagreement, copy nits (`/copy` "chars" covered in #3; badge/legend wording elsewhere) | Reproduce, then one wording table | Text assertions |

- [ ] Run `make vet && make test`; every regression joins the table that already pins neighbouring behaviour.

### Task 6: Hermetic gate and docs close-out

The gate ships with the PR it gates (V2-3): the harness plus the capture, restart and codemode-off legs land in PR A; the nav/help and decoder legs in PR B; the docs close-out with the final implementing PR — except the doc counts, which move with each PR that moves them (V3-1). Each leg's negative control ships with its leg.

**Files:**
- Create: `test/tuigate/tuigate_test.go` (`//go:build tuigate`), `test/tuigate/run.sh`
- Modify: `README.md` (TUI keys table at `:246`, codemode section at `:274`), `docs/specs/SPECS.md` (§3.5, §3.5.1, §4, §15), `docs/specs/codemode.md` ("Result and bounds"), `CHANGELOG.md`, `AGENTS.md` (Go-file count — bumped by each implementing PR, not only here, V3-1), the three `internal/skills/builtin/self-knowledge/references/{readme,specs,changelog}.md` mirrors

- [ ] **Gate harness.** Pattern from `test/goalgate/goalgate_test.go:152–170`: private tmux session, isolated home/workdir/XDG, scripted loopback provider, pane-id targets, capture-pane reads. `make build && bash test/tuigate/run.sh`; run with the named `-run` and require the test's own `PASS` line.
- [ ] **Capture leg.** Drive the built **TUI** (not ACP) with a scripted provider: two shell calls (one compound with a long runtime-built tail, one refused), a read and a confirmed two-file stage. Assert the short row, the last full argument and a shell-output marker **past the guest cap** discoverable in the pager, the staged bytes, and the provider tool-result payload free of the runtime marker. (`[`/`]` across codemode → thinking → diff is the nav leg's, PR B — V3-2.) No installed `rtk`, key, paid run or external network.
- [ ] **Nav and help legs.** Walk `[`/`]` across codemode → thinking → diff (moved off the capture leg, V3-2). Then open `Ctrl+/` over a pager search, search the bindings, close back to the same match; from the composer toggle help without losing a draft; run `/help` and verify commands precede the binding groups and both surfaces agree.
- [ ] **Restart leg.** Quit, reopen the same session in a fresh process and pane: the replayed pager shows the receipt facts and the not-saved notice, never the runtime marker. Grep moca's isolated session/data/log files for the marker (absence there is the proof, not absence from the screen).
- [ ] **Codemode-off leg and decoder legs.** Ordinary tools render as before with codemode off; both `ctrl+/` spellings drive the overlay; plain `/`, `?`, `_` still type.
- [ ] **Negative controls:** clipping the pager at the preview length; dropping the last command; disabling `[`/`]`; removing one binding group from one surface; leaving the marker in the model payload — each must fail its own assertion.
- [ ] **Docs.** README keys/example; SPECS §3.5/§3.5.1 (preview, pager, nav, help, retention, redaction), §4 (trace is not part of the model envelope), §15 headline; codemode.md one sentence; CHANGELOG per PR; re-copy the three mirrors **after** the last doc edit and run `TestSelfKnowledgeReferencesAreByteIdentical`; AGENTS.md's file count is bumped by **each** PR that adds a tracked `.go` file, not here (`TestAgentsGoFileCount` is in the ordinary suite — V3-1); `go test -tags counts ./cmd/moca -run '^TestSpecsTestCount$' -count=1 -v`; `graphify update .`; delete the eight files of the 2026-12-08 plan family — this contract, v1–v4 and the three consolidated predecessors — in the final implementing PR before the graph refresh (V2-12);

### Task 7 (optional, separately reviewable): polish

Each is a proposal, not a bug, and needs sign-off; keep inline-compact, no new permanent composer row.

1. Type-to-filter in the `/model`, `/resume`, `/sessions`, `/mode` pickers (the `/model` argument dropdown already filters).
2. Retry visibility in the activity row (`retrying 2/5 in 8s · esc to interrupt`) instead of overwriting cost.
3. Paste/`@` discoverability: once-per-machine hint, a pastes counter on the lower rule, a placeholder naming `/`, `@`, `!`.
4. Approval context: an `in <workdir> · shell` row and an optional `Question.Reason` under the question.
5. Goal state in the status bar (`goal 3/8`, muted when paused).
6. Dropdown page keys (`pgup/pgdn/home/end`, mirroring the picker) and a truthful `enter` verb (`run` vs `complete`).
7. Copy from the pager (`y` → OSC 52, feedback in the title suffix while held).
8. Keep the cwd longer in the status bar: shrink to `…/moca` before dropping; move the version's drop rank first.
9. One accent rule around the input, not two identical loud rules.
10. `/login` on a local provider offers `No key — this server needs none` instead of a dead-end key prompt.
11. Bare `/model` mid-run prints a header explaining the refusal and how to switch later.
12. Tool duration ≥ 2 s on the item line (thinking items already carry `· 3s`).
13. Bare `/show` opens a filterable newest-first list (ID, tool, displayed command or path; Enter opens the stable ID); `/show N` stays the fast path. Search only visible item metadata, never hidden arguments.
14. A short `Changes · Needs attention` index at the top of a long receipt, pointing to numbered rows; the chronological list stays intact.

## Verification (whole plan)

- Baseline checks: `go test -race -count=1 ./internal/tools ./internal/codemode ./internal/agent ./internal/session ./internal/tui ./internal/acp ./cmd/moca`, then `make vet && make build && make test`.
- Gate: `make build && bash test/tuigate/run.sh` (all legs + negative controls). Keep wide/narrow captures on failure.
- Counts: `go test -tags counts ./cmd/moca -run '^TestSpecsTestCount$' -count=1 -v`; AGENTS.md file count; `TestCodemodeSpecFrozen` and the off-mode golden untouched; `TestSelfKnowledgeReferencesAreByteIdentical` green after the mirror copy.
- Doc pins are part of every PR's `make test` (`TestAgentsGoFileCount`, `TestSpecsPackageCount`): run the suite after adding files, not only at the end (V3-1).
- Memory: a max-call fixture with capture on/off (32 stage targets, 40 shell ops, repeated pager opens) — record retained heap and pager-open allocation; opening the same item ten times must not retain ten bodies; session replacement must drop all references. No silent truncation or disk spill to pass it.
- No model benchmark: there is intentionally no model-visible change.
- Manual smoke (not inferred from tmux): native macOS/Windows terminals for `shift+enter`-class key handling and the `Ctrl+/` chord; `/help` is the documented fallback.

## Out of scope

- Persisting raw commands, a command-history database, or cross-restart full traces — a separate opt-in privacy feature; trigger: a user request that survives the notice.
- Per-subcall scrollback items or a renumbering of history — would break `/show`, thinking and tool addresses.
- `Ctrl+/` inside the pre-trust prompt — two-option modal, static data, negligible value.
- Configurable keymaps or a key-remapping language — no measured demand.
- Tracing child-process argv after shell expansion — the host observes the invocation it started, not every process a shell spawns.
- ACP display of the trace — separate surface and retention decision.
- Live progress/spinner changes, generating new codemode diffs for the model, rerunning commands to fill display gaps.
- Parsing JavaScript or shell source to infer execution — `ExecutedSegments` exists for policy evidence, not display.

## Risks / decisions

| Risk | Mitigation in this plan |
|---|---|
| Trace memory grows with a long session | One bounded record per call (runner's 64 KiB shell cap, `maxStageRetained = 2 MiB`, diff caps 64 KiB/file and 256 KiB/program), released on session replacement; max-call benchmark in Verification |
| Display data leaks into model-readable places | Capture is TUI-only; `json:"-"`; redaction at the producer; the gate's marker scan over session/data/log/provider payload |
| Redaction over-promises | SPECS and docs state best-effort known shapes; variable references stay visible; the pager is local and scrollback still retains what was shown |
| A stale picker or help overlay steals keys | Visible-layer precedence + deferred/superseded requests; identical flags on every alt-screen view; gate legs for late refresh and help-over-search |
| Two hand-maintained help lists drift | One catalog; the parity test compares the `Ctrl+/` text to the `/help` suffix and drives real routed keys |
| Preview truncation hides the argument the user needs | 128-grapheme preview is display-only; the pager is complete; the gate asserts a tail marker past the preview and past the guest output cap |
| Line anchors drift during implementation | Anchors are for `9874c40` and marked as such; every task starts by re-locating its cited lines |
| Defect fixes block the feature PRs | PR C is independent and may land first; B needs C's visibility rows (Task 5 rows 2 and 6b) or their minimal form, which Task 3 Step 3 covers |
| A new `.go` file turns `make test` red before the docs close-out | each PR bumps AGENTS.md's count in its own commit; the ordinary `counts_test.go` pins do not wait for the final PR (V3-1) |
| The preview row is fitted twice (in `AddTool` and again in `printItem`) | one width-aware builder (`codemodeRow`), printed as given (V3-3) |

## Appendix A — review record (not part of the contract)

### How to read this appendix

IDs (`V2-n`, `V3-n`, `V4-n`) are stable references: an ID in the text above resolves to a row here. These tables record what each revision found **at the time**, against the tree at `b395263` — including findings a later revision replaced, and cells corrected later (annotated in place). Do not implement from this appendix; where it disagrees with the contract above, **the contract wins**.

### The three predecessors this contract absorbed

**Absorbed:** `2026-12-08-codemode-activity-navigation-and-help-v3.md` (revision 3), through it v2, v1 and three same-day predecessors (baseline `9874c40`):

| File | What it contributed to this consolidation |
|---|---|
| `2026-12-08-mix-codemode-scrollback-and-pager.md` | The observation-vs-inference capture contract; the 128-character preview rule and cell fit; `[`/`]` navigation by item ID; one keybinding catalog behind two help surfaces; the pager `ctrl+c` draft-loss defect (verified); the unified defect schedule; memory/retention discipline; the docs + self-knowledge mirror close-out. |
| `2026-12-08-ds-codemode-command-receipts-and-tui-navigation.md` | The collector at `Registry.Run` (covers normal, error, panic and recovery paths); the code-anchored evidence set; the independent High/Medium defect table (session delete, `/copy`, hidden picker, pager search, `Ctrl+V`); the staged delivery order; the hermetic gate shape. |
| `2026-12-08-gpt-codemode-activity-and-inspection.md` | The replay duplicate-ID join defect; the receipt-only resume notice; the explicit rejections; the narrow-terminal findings; the optional polish set (filterable `/show`, exception index, dead-end hints). |

### Consolidation deltas (what the merge itself changed)

**What this consolidation changed (deltas, not restatements):**

1. **Four premises corrected** (see "Premise verification"): the referenced `.hermes/plans/tui-review-*.md` files do not exist in this repo; the `pagergate` tag never existed (the directory it was said to live in does — V2-1, V3-13); `docs/specs/codemode.md` has no "Output and audit" section; the receipt's `ms` covers only program execution, not approval or apply.
2. **Capture seam closed** — one collector per outer `codemode` call, created and attached by `Registry.Run`, handed to the tool through `Env`. Not `codemodeTool.Run`, not a process-global, not a context value.
3. **Timing fork closed** — the row's elapsed time is measured around the whole outer call (approval + apply included) and labelled as such; the model receipt's `ms` is untouched.
4. **Pager `ctrl+c` fork closed** — it closes the pager and never touches the draft. The pre-existing semantics *is* the defect (see F6).
5. **Gate path closed** — a new `test/tuigate/` (`//go:build tuigate` + `run.sh`), modelled on `test/goalgate`. No plan uses `test/evals/acpc` — which does exist (the v4-train ACP client harness; v1's premise table wrongly denied it — V2-1); the TUI gate needs goalgate's tmux driver, not an ACP stdio client.
6. **Three findings restored** that only the older two plans carried: session delete on Enter, the invisible-picker-over-pager precedence bug, and the composer `Ctrl+V` / pager-search-paste gaps. The dangling `D#`/`P#`/`I#` IDs are dropped (their report files are absent); findings are named by behaviour + `file:line`.
7. **Preview unit fixed** — 128 user-perceived characters (grapheme clusters) *including* the ellipsis; terminal cells are a separate, second fit.
8. **Redaction single-owned at the producer** — one policy (recognized credential shapes + sensitive field names), applied before the record reaches the TUI; no second renderer-side policy.

### Revision findings

**What revision 2 changes** (a review of v1 against the tree at plan head `b395263` — code at `9874c40`, both doc commits carry no code delta; findings V2-1…V2-12 are revision-local IDs; every other premise and anchor was re-verified and held, including F9's wire spellings, re-measured independently — V2-8):

| ID | Finding | Measured reason | Where |
|---|---|---|---|
| V2-1 | v1's premise table denied `test/evals/acpc/` out of existence | the directory exists: `acpc.go`, `acprehearsal_test.go` (`//go:build acprehearsal`), `driver/`, `run.sh` — the v4-train ACP client harness; only the `pagergate` tag never existed (`grep -rn pagergate test/` → no match) | Premise table; consolidation delta #5. The tuigate decision stands: acpc drives ACP over stdio, the TUI gate needs goalgate's tmux driver |
| V2-2 | Monotonic item numbers break the positional `Items.Get` | `Get` bounds-checks `1..len(list)` and returns `list[n-1]` (`items.go:57–63`); `add` numbers `len(list)+1` (`:31`, corrected to `:25` — V3-10); `/show N` and `Last()` resolve through it (`app.go:929–933`, `items.go:64`) — after the first `Reset()` every `N` exceeds the list length | F5; Design "Item numbering and navigation"; Task 3 Step 2 |
| V2-3 | The PR table gates A and B on tuigate legs, but Task 6 (which creates the harness) maps to no PR | as written, PR A's gate cannot run | Sequencing; PR grouping; Task 6 preamble |
| V2-4 | The sequencing sentence named the wrong rows | Task 5 has five High rows; the two B builds on are row 2 (High) and row 6b (Medium), exactly what the Risks table's last row already says | Sequencing |
| V2-5 | "Stdlib only" is false and hides the real mechanism | `github.com/charmbracelet/x/ansi` v0.12.0 is already a direct require in `go.mod`, grapheme-cluster-aware (`StringWidth`, `Truncate`, `FirstGraphemeCluster`, `ByteToGraphemeRange`; UAX #29 segmentation via clipperhouse/uax29) — note `StringWidth`/`Truncate` are **cell** budgets, not cluster counters (V3-6) | Tech Stack; Preview algorithm step 4; Task 5 row 12 |
| V2-6 | Three anchors were wrong at `9874c40` | verified at that tree: `shellRun` sits at `shell.go:137–150` (v2 wrote `137–146` — V3-10 corrects it); `secret.Match` at `secret.go:81–101`; recover sits inside `runRecovered` (`tool.go:730`, recover `:732`, called from `Registry.Run:659`); the replay items reset is `replay.go:211` | F2, F7, F12, premise table |
| V2-7 | v1's header named the obra `superpowers:` skill family, not this setup's name | the repo's own predecessor plans use the "For Hermes: subagent-driven-development" form. (A first review draft also called the `moca execute` citation nonexistent — **retracted**: `TestParseArgsExecuteUsageErrors` and `o.Execute` → `RunPlan` at `cmd/moca/cli_test.go:632–653`, `cmd/moca/oneshot.go:177` prove the plan-walking form is real) | Header |
| V2-8 | F9's wire spellings re-measured and confirmed | probe through bubbletea v2.2.0's own decoder (the `keyboard_test.go:26` helper's `uv.EventDecoder`): `ESC[47;5u`→`ctrl+/`, `ESC[95;5u` and legacy `0x1f`→`ctrl+_`, bare `/`/`?`/`_` stay literal | F9 (no change; recorded so the next reader need not re-probe) |
| V2-9 | Non-shell display caps were unnamed | every other bound in this plan is a number; leaving two as "bounded" hands the implementer an arbitrary choice | Design "Capture record" (`Args`/`Reply`); Task 1 Step 3 |
| V2-10 | `RedactSpans`'s second return value was unexplained | a count nobody asserts on is a count nobody tests | Task 1 Interfaces |
| V2-11 | The help overlay's `ctrl+c` was unspecified | the pager's `ctrl+c` was exactly this defect (F6); leaving the new surface unstated rebuilds it one screen over | Task 4 Step 4 |
| V2-12 | The close-out deleted one file of a five-document family | house precedent `d166676` dropped retired plans wholesale; half-deleting leaves stale authorities behind | Global constraints; Task 6 Docs |

**What revision 3 changes** (a review of v2 against the tree at plan head `b395263`, 2026-12-09; findings V3-1…V3-13):

| ID | Finding | Measured reason | Where |
|---|---|---|---|
| V3-1 | The Go-file count pin runs in the **ordinary** suite, so it goes red in the PR that adds the files — but v2 edits AGENTS.md only in the final PR's docs close-out | `TestAgentsGoFileCount` (`cmd/moca/counts_test.go:79`) compares AGENTS.md's "N Go files" with `git ls-files '*.go'`; Tasks 1, 2, 4 and 6 add tracked `.go` files in PR A and PR B. The package half is unaffected: every hermetic gate file sits behind a build tag, so `go list ./...` still skips `test/tuigate` | Sequencing; Global constraints; Task 6 Docs |
| V3-2 | The Capture leg ships with PR A but asserts `[`/`]`, which Task 3 delivers in PR B | the V2-3 defect class one level down: a leg mapped to A cannot test a B feature | Sequencing; Task 6 Capture and Help legs |
| V3-3 | `codemodePreview(rec)` has no width, but the row's cell fit and its "drop the parentheses" degradation need one, and `printItem` re-truncates whatever it receives | `Items.AddTool` runs before any render; `printItem` (`message_style.go:107–117`) clamps to `m.width` with `truncCells` — so the width-20 pin would show a hard cut, not the designed row | Design "Preview algorithm"; Task 2 Interfaces, Steps 1–2 |
| V3-4 | `Items.add` appends its own copy; setting `Display` on the returned value leaves the **stored** item without the record, and `/show`/`ctrl+o` read the stored copy | `items.go:24–29` builds `it` and appends it; `Get` (`:57–62`) returns the stored value | Task 2 Files, Step 2 |
| V3-5 | The proposed search counter ("first range at or below `YOffset`") is not the viewport's rule after `n`: `HighlightNext` moves its own selection and scrolls only when the match is off-screen, so two matches on screen reproduce the 1/2-while-match-2-selected defect | `GotoTop`/`GotoBottom` recompute the selection (`viewport.go:578–592`); `HighlightNext` (`:626–631`) changes it without scrolling | Task 3 Step 5 |
| V3-6 | "128 grapheme clusters" is not what `ansi.Truncate`/`ansi.StringWidth` measure: both are **cell** budgets, grapheme-safe but not grapheme-counting | `Truncate` is `truncate(GraphemeWidth, …)` (`x/ansi truncate.go:53`), `StringWidth` returns cells (`width.go:66`); a 128-cell cut holds fewer than 128 CJK clusters and fails the 127/128/129 pin | Tech Stack; Design "Preview algorithm" |
| V3-7 | F11's "a unified-diff renderer already exists" overstates reuse: `formatDiff` renders hunks, and a whole-file replacement has none | `formatDiff(path, orig, upd []string, hunks []hunk)` (`editapply.go:213`); `hunk` is a start line plus old/new slices (`:12–15`) | F11; Task 1 Step 3 |
| V3-8 | Row 4's "injectable clipboard reader" is the only mechanism in the plan with no named implementation, and the reader is a new **direct** require | Bubbles' textarea reads the clipboard through `github.com/atotto/clipboard`, an indirect require (`go.mod:19`) — which is why `Ctrl+V` never reaches the app's paste path | Tech Stack; Task 5 row 4 |
| V3-9 | Task 1's lane-scoped recording misses the two refusals that happen before any lane: the dispatcher's `Interrupted` barrier and its unknown-name error | `codemode.go:420–422` returns before dispatch; the row rule promises a refused inner call is shown even when the guest caught it | Design "Collector lifecycle"; Task 1 Step 3 |
| V3-10 | Six anchors are wrong at `b395263`, after v2 claimed every anchor had been re-verified | `bindEffectCall`/`clearEffectCall` `tool.go:656–657` (v2: 664–667); the `tools.Env` literal `start.go:397–403` (v2: 405); `tui.Run`'s assignments `app.go:1786–1787` (v2: 1775); `shellRun` `shell.go:137–150` (v2: 137–146); `ExecutedSegments` `runstate.go:135–169` (v2: 160–185); `add`'s numbering `items.go:25` (v2: :31) | Design "Capture record"; F2, F3, F5 |
| V3-11 | "`[`/`]` steps across the reset boundary" contradicts "address live items only": after a reset the live list restarts **at** the preserved counter, so the oldest live item has no predecessor to step to | numbering is dense inside a reset epoch; the gap is exactly the cleared range | Design "Item numbering and navigation"; Task 3 Step 2 |
| V3-12 | The replay step never says what the one-line **row** reads; today a replayed codemode row is `▸ #n codemode ` with an empty tail | `toolArgSummary` (`toolsummary.go:28–58`) lists shell/read/write/edit/ls/search/web/mcp and has no `codemode` case | Task 2 Step 4 |
| V3-13 | The consolidation list still called `test/evals/acpc/` a premise that "does not exist", while the premise table and V2-1 record that the directory exists — two protocols in one document | `ls test/evals/acpc` → `acpc.go`, `acprehearsal_test.go`, `driver/`, `run.sh`; what was corrected is the `pagergate` **tag** (`grep -rn pagergate test/` → no match) | Consolidation delta #1; premise table |

**Corrections vs design calls.** V3-1, V3-2, V3-5, V3-6, V3-9, V3-10 and V3-13 are verified defects with a mechanical fix. V3-3, V3-4, V3-7, V3-8, V3-11 and V3-12 name a defect and then choose the remedy: the `codemodeRow` signature, the `stageHunks` name, the clipboard reader, the replayed row text and the reset-boundary wording are this revision's design calls, and Ben can veto any of them without re-opening the finding.

**What revision 4 changes** (a review of v3 against the tree at `b395263`, 2026-12-09; findings V4-1…V4-12):

| ID | Finding | Measured reason | Where |
|---|---|---|---|
| V4-1 | The row's cell fit ignores the `mark #n ` prefix every item line carries, so `printItem` re-clamps a codemode line **every time** and the duration at the tail is what gets cut | `add` builds `Line = mark + " #" + n + " " + text` (`items.go:26`) and `printItem` clamps at `m.width` (`message_style.go:110`): a text fitted to `m.width` makes the line `m.width + 6`, cut to `m.width-1` + `…` | Design "Preview algorithm" step 4; Task 2 Interfaces, Steps 1–2 |
| V4-2 | The replayed receipt has no carrier: `Display` is nil on replay, and `AddTool` builds the body from `Detail` else `Content` — which on replay is the raw envelope JSON | `items.go:43–45`; `newPager` uses `it.Body` (`pager.go:33`) | Task 2 Step 4 |
| V4-3 | `secret.SensitiveKey(name)` would duplicate the existing `secret.Key` | `func Key(name string) bool { return secretKey.MatchString(name) }` (`secret.go:54`) is exactly the `key\|token\|secret\|password\|auth` predicate | Design "Redaction"; Task 1 Interfaces |
| V4-4 | The generated file diffs bypass the producer-side redaction while every other display string goes through it | Redaction's own list is "commands, non-shell args, replies, error text and output"; `DisplayFile.Diff` is file content, and the Review Focus promises "one choke point before any TUI surface" | Design "Redaction", "Capture record" (`DisplayFile`) |
| V4-5 | `Args` is redacted **by key**, which needs parseable JSON — but the field is capped at 8 KiB, and a truncated `RawMessage` no longer parses | `Args json.RawMessage // … capped at 8 KiB` with no stated order | Design "Capture record"; Task 1 Step 4 |
| V4-6 | The `add`/`AddTool` signature change touches seven call sites plus `AddThinking`, none of them named | `AddTool` at `app.go:1401`, `replay.go:112`, `activity_test.go:247`, `items_test.go:17/21/34/53`; `add` at `items.go:39/52/54` | Task 2 Files, Interfaces |
| V4-7 | "the viewport is re-driven to it" names no mechanism: the selection index is unexported, and `SetHighlights` recomputes it from `YOffset` | `hiIdx` is unexported; `SetHighlights` (`viewport.go:602–609`) calls `findNearestMatch` (`:643–650`); `HighlightNext` (`:626–631`) | Task 3 Step 5 |
| V4-8 | The parity test compares text, not behaviour — and the pager's own keys are a switch, not a keymap the catalog could be derived from | `pagerModel.update` switches on `k.String()` (`pager.go:75–123`); unhandled keys fall through to `p.vp.Update` (`:124`) | Task 4 Steps 1, 5 |
| V4-9 | Every item title already carries `#N`, so the header's number segment repeats it for non-codemode items | `Line = mark + " #" + n + " " + text` (`items.go:26`); Task 3 Step 6 puts an "item number" in the suffix | Task 3 Step 6; Design "Pager" |
| V4-10 | Task 2 builds the pager body from untrusted text but never says to sanitize it; the constraint lives only in Task 1 Step 4 and the global list | `tui.Sanitize` (`sanitize.go:9`); `newPager` → `vp.SetContent(it.Body)` (`pager.go:32`) | Task 2 Step 3 |
| V4-11 | `stageHunks`' spec "one contiguous changed region per run" does not say per run of **what** | the generator is new; `formatDiff` renders each hunk as its own `@@` block with ±3 context (`editapply.go:213–249`) | Task 1 Step 3; F11 |
| V4-12 | `DisplayOp.Outcome`'s comment lists Go identifiers, not the strings the effect rows actually store | `effectCompleted = "completed"`, `effectRefused = "refused"`, `effectNotStarted = "not_started"`, `effectUnknown = "outcome_unknown"` (`codemode.go:486–491`) | Design "Capture record" |

**Corrections vs design calls.** V4-1, V4-2, V4-3, V4-5, V4-6, V4-9 and V4-12 are verified defects with a mechanical fix. V4-4, V4-7, V4-8, V4-10 and V4-11 name a defect and then choose the remedy: redacting diffs (rather than exempting them), the selection recipe, driving every catalog row, the `Step 3` sanitize pass, and the hunk-granularity wording are this revision's design calls, and Ben can veto any of them without re-opening the finding.

### Premise verification (what revisions 1–4 checked against the tree)

| Claim in a predecessor | State | Evidence |
|---|---|---|
| `.hermes/plans/tui-review-defects.md` / `-polish.md` hold the D/P/I findings | **Absent** — no such directory | `ls .hermes/plans` → not found; findings are inlined here, IDs dropped |
| Smoke gate at `test/evals/acpc/` with tags `acprehearsal && pagergate` | **Directory exists; the tag never did** (v1 wrongly denied the directory — V2-1) | `test/evals/acpc/` holds `acpc.go`, `acprehearsal_test.go` (`//go:build acprehearsal`), `driver/`, `run.sh` — the v4-train ACP client harness; `grep -rn pagergate test/` → no match. `test/tuigate/` is still new work: acpc drives ACP over stdio, the TUI gate needs goalgate's tmux driver |
| `docs/specs/codemode.md` has an "Output and audit" section | **False** | headings: Result and bounds (§157), Measurement (§496), Gates (§802) — amend "Result and bounds" instead |
| Reuse the outer receipt's `ms` for the row's total | **Wrong** — `ms` covers `Execute` only | `codemode.go:191–193` vs `:211` |
| `Registry.Run` can own a collector around `runRecovered` | **True** | `tool.go:654–669` calls `runRecovered` (`:730`, recover at `:732`) at `:659` |
| `Item.N` is not stored on the pager | **True** | `pager.go:14–34` |
| Item numbers restart on both session switches | **True** | `app.go:1301`, `replay.go:211` |
| `ctrl+c` in the pager destroys an invisible draft | **True** | `app.go:696–697` → `:792–801` |
| Session delete confirms on Enter | **True** | `picker.go:60` (`"y","Y","enter"`) vs legend `:137–139` |
| A late model refresh can open an invisible picker over the pager | **True** | `modelsRefreshedMsg` guard `app.go:599`; precedence `:572–574` vs `:1538` |
| Pager search falls back to case-sensitive matching | **True** | `pager.go:47–50` |
| Paste into pager search is swallowed | **True** | `app.go:561` (`m.pager == nil && m.pick == nil`) |
| `secret.Match` returns a class, not offsets | **True** | `secret.go:81–101` |
| `Ctrl+/` has two wire spellings | **True, measured** | probe via `keyboard_test.go`'s `decodeKey`: `ESC[47;5u`→`ctrl+/`, `0x1f`/`ESC[95;5u`→`ctrl+_` — re-measured at v2 (V2-8) |
| Shell output is bounded before the guest sees it | **True** | `shellCaptureMax = 64<<10` (`shellrun.go:105`), `shellMaxOutput = 12_000` (`shell.go:16`) |
| Bubbles version for the `Ctrl+V` path | **v2.2.2** (ds correct; the older skill note says 2.2.1 — go.mod wins) | `go.mod:8–10` |
