# codemode — the exclusive JavaScript surface

codemode is **experimental in v0.9.0**: an opt-in, user-level switch with three values (`off`, `on`
and `mixed`). Mode `on` declares one `codemode` tool instead of the eight built-ins and the model
works by writing one JavaScript program per call; mode `mixed` keeps the eight built-in tools and
adds a stage-only `codemode` tool as the ninth. It is off by default, only the user's own config can
change it, and the measured result is bulk-only — it saves tokens where one program replaces many
calls and costs tokens where the program is larger than the work. `docs/specs/SPECS.md` remains the
normative contract for the whole product; this document is the codemode detail behind §4 of that
contract — surface, guest ABI, consent, journal, steering, MCP, containment, measurement and
Windows verification — and does not override it.

## Status and scope

- `off` is the default and preserves the ordinary product byte for byte: the eight tools, their
  order and schemas, the system prompt, the header encoding and old-session resume.
- `on` is a whole-surface replacement chosen at process start; `mixed` is the ordinary eight-tool
  surface plus a stage-only ninth `codemode` tool, also chosen at process start. Changing
  `codemode.mode` means starting a new moca process. On an `off` session the stage-only ninth tool
  can be toggled at runtime — `/codemode [on|off]` in the TUI or `--codemode` at start (Branch 3C,
  2026-12-20) — without touching the frozen off prompt or header surface; see "In-session toggle
  (Branch 3C)".
- The mode is not an OS sandbox for the host side. The reactor bounds the interpreter; a live
  program's shell command or MCP call runs with the ordinary tool's authority, policy and approvals.
- The campaign's finding is part of the contract: codemode is for bulk work, and no general
  "faster" claim is made (see Measurement).

## The surface

`codemode.mode` is the only key: `{"codemode":{"mode":"on"}}`. An absent block or key means `off`,
and `off`, `on` and `mixed` are the only accepted strings. Decode is strict — an unknown key inside
the block is a config error with the file's original line and column, and an invalid value names
all three legal strings. There is no project key: the project layer has no codemode field, so a
`codemode` key in `.moca/config.jsonc` is rejected with a tailored error instead of a bare
unknown-field message. A mode change needs a new process: `--mode` and `/mode` select permissions,
never the tool surface.

| mode | declared tools, in order | system prompt | session header |
|---|---|---|---|
| `off` (default) | `read, write, edit, shell, search, ls, web, mcp` | the original template, byte-identical to the pre-codemode golden | no codemode key |
| `on` | `codemode, web` | `internal/agent/system-prompt-codemode.md` | `"codemodeSurface":"exclusive-surface/1"` |
| `mixed` | `read, write, edit, shell, search, ls, web, mcp, codemode` | `internal/agent/system-prompt-mixed.md` (the off template plus one routing block) | `"codemodeSurface":"mixed-stage-surface/1"` |

Both the registry's specs and its dispatch allowlist are the outer set, so the surface is not merely
a prompt: a hidden built-in named directly refuses as an unknown tool without dispatch. Mode `on`
still builds the lazy MCP manager and injects the proxy into the tool environment, but declares no
`mcp` tool — the proxy is reachable only from a live program's `tools.mcp.*` methods. The guest
cannot invoke `codemode` recursively, a user-facing session control or an arbitrary registry name;
the outer dispatch allowlist is exactly the two declared tools. `web` stays direct because
pre-composition research and a human-visible fetch compete with neither a file write nor a command,
and its schema is common to both arms rather than free on the wire. The self-managed-skills write
contract is not installed in mode `on`; its block is absent from the prompt and the eight frozen
schemas are untouched.

**Mixed mode (`mixed-stage-surface/1`).** `mixed` declares the eight frozen builtins in their own
order plus the stage-only codemode tool as the ninth (`tools.MixedSurface`; the first eight specs
byte-identical to `Builtins()`). Its `codemode` tool has its own frozen literal
(`TestMixedCodemodeSpecFrozen`): a **≤ 700-byte** description (697 today) that states the routing
boundary — direct tools for read-only lookups/searches, small edits (1–5 files), commands, web and
MCP; `codemode` only for bulk or repetitive file edits across more than five files — the stage-only
API, the exact argument shapes and return keys (`{hits:[{path,line,text}]}`, `{entries:[{name,type}]}`), the read `content` field, the
1–64 batch and the 256/128 caps, the synchronous contract and the staging semantics, and names no
live capability. Its schema is `{program, timeout_ms?}` with no `lane` field
(`additionalProperties:false`): a strict decode refuses `lane` as an unknown property. The tool
always runs in the `stage` lane; `tools.shell`, `tools.mcp.call`/`search`/`describe` and
`tools.web.fetch`/`search` refuse before any lane — typed `refused`, naming the direct tool that
serves the need (`use the direct shell tool instead`) — and the stage-only API is `tools.read`,
`tools.search`, `tools.ls`, `tools.batchRead`, `tools.stageWrite`, `tools.stageEdit`, `text()` and
`log()`. The lazy MCP manager is still built but the proxy is **registered as the direct `mcp`
tool** (`Env.MCP` stays nil — no live lane exists in mixed); the self-managed-skills block and guard
**are** installed, because direct `write`/`edit` exist; and the MCP roster reads `use the mcp tool`.
**Dual write paths — decision E2 signed explicitly (2026-12-20):** a mixed session has two write
paths — the ordinary direct `write`/`edit` per-call policy and the codemode lane's aggregate
consent and journal. "One question for the whole batch" applies to the codemode lane only, never
to the session: the two paths are journaled alike (direct mutating calls under their own per-call
journal, the codemode outer call with `JournalRequired`), a held journal refuses whichever call
needs it, and direct `write`/`edit` keep their ordinary per-call policy unchanged.

**Prompt.** The system prompt is built once per run and stored in the session. Mode `on` selects its
own embedded template, which keeps the read-before-write, verification, untrusted-data and command
rules; states the guest API and the stage/live split in the tool description's terms; and
mentions MCP only through `tools.mcp.call`, never a direct `mcp` tool; the read-only discovery
methods are named in the tool description instead. Mode `mixed` selects
`internal/agent/system-prompt-mixed.md`, the off template plus one three-line routing block (897
bytes): the direct tools for read-only lookups/searches, small edits (1–5 files), commands, web and
MCP; `codemode` only for bulk or repetitive file edits across more than five files; inside
`codemode` only the stage API with named-field object arguments, `r.content`, the 1–64 serial
`tools.batchRead`, 256 host calls and 128 staged files, awaited serially, never `Promise.all`,
returning only the synthesized result; and multi-target staging that asks one approval with no
cross-file rollback and refuses in headless ask/auto, where singleton stages or direct edits apply.
Both render through the same
`{{token}}` replacer. The skills roster remains, and so does the MCP server roster — the live lane
reaches those servers through `tools.mcp.call`, so the names are what the model needs to search and
describe them (mixed names the direct `mcp` tool as usual); the self-managed-skills block belongs to
`off` and `mixed` (mode `on` declares no write tool; mixed declares direct `write`/`edit`). The
environment block is still the tail, and `agent.SplitSystemPrompt` still lets the anthropic adapter
cache the head and leave the tail uncached. No remote MCP tool schema enters the prompt or the
provider tool definitions; discovery is a runtime result.

**Description.** The `codemode` tool's description is a frozen literal capped at **768 UTF-8 bytes**
(765 today). It states the synchronous contract — calls run in order, never overlap, every host call
is awaited, many reads go in one `tools.batchRead` and never in `Promise.all` — and it names the
whole wired surface: read/search/ls/batchRead, stageWrite/stageEdit, shell, mcp.search/describe/call,
web.search/fetch, `text` and `log`. The input schema is `{program, lane?, timeout_ms?}`, with
`additionalProperties:false`. In `mixed` the ninth tool carries its own frozen literal capped at
**700 UTF-8 bytes** (697 today) over the stage-only API only (`TestMixedCodemodeSpecFrozen`), and
its input schema `{program, timeout_ms?}` has no `lane` field.

**Resume binding.** A mode-on session freezes `exclusive-surface/1` in its header and a mode-mixed
session freezes `mixed-stage-surface/1`, separate from the permission mode; off writes no surface
key. Before `prepare`, registry construction, credential resolution, model discovery, `session.Open`
or any repair write, resume compares the stored surface with the mode this process runs
(`expectedSurface`). Only the matching mode resumes — the full **3×3** matrix of header surface
(off/on/mixed) against process mode (off/on/mixed) succeeds on the diagonal and refuses every
off-diagonal pair (`TestResumeMixedSurfaceMatrix`); an unknown revision is refused in every mode,
and malformed or conflicting surface metadata is refused. A donor-enabled session is identified
from the **raw** header — the typed decode would drop the keys — and any of `codemode`,
`codemodeNetwork`, `codemodeExposure` or `codemodeEdits` marks a surface this build does not
implement; it is refused as incompatible in every mode, not treated as `off`. Every refusal names
both remedies (resume with the matching `codemode.mode`, or start a new session) and writes nothing
into the file. Same-surface resume reuses the stored prompt verbatim but applies the current trust,
permission and limits. The surface identifier is never reused for an incompatible mode.

**Headless consequence.** With `mode: on`, an `-p` run in ask or auto cannot perform a multi-file
change: a batch needs one aggregate approval and headless has no approver, so it refuses rather than
degrading. Single-file writes and edits still work, and a trusted yolo batch still runs. The refusal
names the singleton path and both escapes — run interactively, or trust the workspace and use yolo.
In `mixed` the same applies to the codemode lane's multi-file batch; direct `write`/`edit` remain
available under their ordinary policy.

## In-session toggle (Branch 3C, 2026-12-20)

Phase 2 measured the fixed `mixed` surface and failed its predeclared gate (Measurement, "The
mixed-mode campaign"), so the product answer is Branch 3C: the eight frozen tools remain the
default and the stage-only ninth tool is a per-session user switch on an `off` configuration.

- **Controls.** `/codemode [on|off]` in the TUI (no argument toggles; between runs, refused while a
  run or `!` is in progress) and `--codemode` on `moca`, `moca -p` and `moca execute` (starts the
  session toggled on). `codemode.mode` on/mixed keeps owning its own surface; `/codemode` there
  prints which config mode controls it and `SetCodemode` refuses.
- **What changes.** Toggling on registers `tools.StageOnlyCodemode()` (byte-identical to
  `MixedSurface()[8]`) on the eight-tool registry — nine declared tools, builtin order, codemode
  last — sets the session's mechanics to the mixed lane (changeset journal, admission barrier,
  fsync rule, stage-only dispatch) and clears them on the way back (`Registry.Unregister`).
- **What does not change.** The frozen system prompt stays the `off` template byte for byte and the
  session header freezes no `codemodeSurface` key: the mode-on/mixed prompt variants belong to the
  config modes. The ninth tool's own frozen ≤ 700-byte description carries the routing boundary and
  the stage-only API. The declared tool list changes, so the next request is one prompt-cache reset
  (the TUI says so after toggling).
- **Resume.** Each toggle appends a metadata-only `codemode_toggle` pre-conversation entry
  (`{on}`); resume restores the latest entry's state (`session.LatestCodemodeToggle`), `--codemode`
  on resume forces it on and records the change, and `--codemode` on a fresh start records the
  initial `on`. The 3×3 surface matrix is unchanged. Toggling on a created session probes verified
  exclusive journal ownership like a mixed start; a deferred session checks on its first codemode
  Begin.
- **Scope.** The toggle is a TUI/`-p`/`execute` control; ACP sessions still choose their surface
  with `codemode.mode`.

## Guest API

The outer tool takes one program and its lane:

```json
{"program":"return await tools.read({path:'go.mod'})","lane":"stage","timeout_ms":10000}
```

`program` is the whole script (UTF-8, at most 64 KiB), `lane` is `stage` (default) or `live`, and
`timeout_ms` is an optional active deadline, clamped to 1–30 s (default 10 s) — the request sets the
deadline inside that band, it is not a ceiling on the configured value. No other field
is accepted. In `mixed` the tool takes no `lane`: its schema is `{program, timeout_ms?}` and the
program always runs in the `stage` lane — a `lane` property is refused as an unknown field. A
program is evaluated **once**, never restarted from source; there is no replay, no
second interpreter and no speculative execution. One execution slot exists per process: a second
concurrent program is refused as `busy` rather than queued.
A live `tools.shell` call pauses the active clock while the command runs; the command's own
`timeout` (30 s default, 300 s cap) still bounds it, so a shell call does not consume the
program's `timeout_ms` budget.

**ABI.** `internal/codemode/abi.json` is the machine-readable contract: reactor exports, required
and allowed imports, forbidden imports, memory and frame limits, run statuses, the frame shape and
the guest catalog. The reactor exports `memory`, `qjs_init`, `qjs_run`, `qjs_destroy`,
`moca_alloc` and `moca_free`; the one required import is `moca.invoke`. WASI is limited to clock,
environ, `fd_close`, `fd_fdstat_get`, `fd_seek`, `fd_write`, `proc_exit` and `random_get`; every
path, directory and socket import is forbidden, so a guest cannot open a file or a socket directly
— every capability crosses the single import. The prelude captures and deletes the five raw reactor
globals (`__moca_alloc`, `__moca_free`, `__moca_store`, `__moca_slice`, `__moca_invoke`) before any
model source runs, so a program cannot forge a frame or use the linear-memory helpers directly. The
guest catalog is rendered from `abi.json`, which means a declared method cannot be dead code and an
undeclared name cannot be called: an unknown property is a typed `invalid_args` refusal.

**Frame.** One guest-to-host frame is `{id, op, name, args}`. `id` starts at 1 and increases by
exactly 1 per frame inside one program; the host transports it, echoes it in the reply and never
uses it for authority, recovery or ordering. `op` is `call`, `text` or `log`; `name` is a guest
method for `call` and empty for the two events. The prelude, the ABI and the Go frame struct are
verified against each other before the first guest exists.

### Methods

| method | lane | contract |
|---|---|---|
| `tools.read({path,offset?,limit?})` | both | Numbered rows, the returned window's exact `content` bytes (line endings and a missing trailing newline preserved; `lines[].text` stays stripped) and the direct tool's footer metadata; offset defaults to 1, limit defaults to and is capped at 2000 lines, a line over 2000 bytes is clipped on a UTF-8 boundary, the row budget is 50,000 bytes (the same byte count the direct `read` tool charges) and a file over 256 MiB is refused. The serialized record (lines plus content after JSON escaping) also stops at a row boundary under 300 KiB — with `complete:false`, a JSON-escaped budget reason and the next offset in the footer — so it always fits the 320 KiB reply frame. |
| `tools.search({pattern,path?,glob?,files_only?})` | both | RE2 search returning `{hits:[{path,line,text}]}` (typed hits); dot-directories and dot-files are skipped, files over 4 MiB are skipped, 100 hits are shown and up to 5000 collected. Unlike the direct `search` it does **not** read `.gitignore`/`.ignore` (a documented limitation: the guest walker is self-contained, the direct tool's ignore parser lives in `internal/tools`). |
| `tools.ls({path?,hidden?})` | both | One directory level, returning `{entries:[{name,type,display}]}` (typed entries, sorted, 1000-entry display cap). |
| `tools.batchRead([{tool,args}])` or `{requests:[…]}` | both | 1–64 local `read`/`search`/`ls` requests in one host call, serially and in declared order; one typed result per element. A batch reply over its 320 KiB frame stops admitting elements (one budget-boundary error, then `not_started` with a reason) instead of overflowing. |
| `tools.stageWrite({path,content})` | `stage` | Stage a whole-file create or replace; returns `{staged,path,bytes,sha256,content,truncated}`. The content must fit one 64 KiB request frame after JSON escaping, so a larger whole-file image is built in ≤32 KiB `stageEdit` chunks (the postimage may grow to the 512 KiB bound). |
| `tools.stageEdit({path,old_string,new_string,replace_all?})` | `stage` | Stage one exact edit under the direct matcher's rules against a read file or an earlier staged image. |
| `tools.shell({command,timeout?})` | `live` | One command through the full ordinary shell tool; returns `{exit_code,output,timed_out}`; timeout defaults to 30 s and caps at 300 s. |
| `tools.mcp.call({server,tool,args?})` | `live` | One MCP tool through the same lazy proxy, annotations, approvals and manager as the direct `mcp` tool; returns `{server,tool,content,is_error}` on a completed call. |
| `tools.mcp.search({server?,query})` | `live` | Read-only index search; returns `{hits:[{server,tool,description}]}`. |
| `tools.mcp.describe({server,tool})` | `live` | Read-only index lookup; returns `{server,tool,description,input_schema?}`. |
| `tools.web.fetch({url,format?,timeout?})` | both | One http(s) GET through the session's web authority with a fail-closed asker; returns `{url,format,content,bytes,truncated}`. |
| `tools.web.search({query,maxResults?})` | both | Web search through the same authority; returns `{query,results:[{title,url,snippet}]}`. |
| `text(v)`, `log(v)` | both | Host-recorded events, rendered labeled and in order and charged to the output budget; `log` is diagnostics. |

`searchTools(query)` and `describeTool(name)` are guest-side helpers over the static catalog: they
start no server and cost no host call. Their object-argument forms refuse and point at
`tools.mcp.search`/`tools.mcp.describe`; the remote overloads are deliberately not declared.
There is no `exit()` control and no `store`/`load`: a program ends by returning, throwing or being
stopped, and each program starts with an empty guest. `tools.write` and `tools.edit` are not guest
methods at all — the frozen proxy refuses the name
before any host call — and a dedicated rename or delete does not exist in either lane.

### Lanes

A program has one lane for its whole life; the host enforces it before dispatch, not by inspecting
the JavaScript source.

| operation | `stage` (default) | `live` |
|---|---|---|
| reads, search, ls, batchRead, web fetch/search, `text`, `log` | available under their own policy | the same |
| `stageWrite`, `stageEdit` | stage; land only after the program returns successfully | refuse before staging anything |
| `shell`, `mcp.call`, `mcp.search`, `mcp.describe` | refuse before execution; run a separate live program | run serially under the ordinary tool's policy and approvals |

`stage` is not an offline lane: it may read the network through the web operations. It may not run
a command and it does not land a file until the program returns. A lane refusal is not a failed
batch: nothing was staged, and a program that catches it and keeps reading is not non-committable
for that reason alone.

**Mixed mode is the stage-only surface.** Its codemode tool has no `lane` field and runs every
program in `stage`; `tools.shell`, `tools.mcp.search`, `tools.mcp.describe`, `tools.mcp.call`,
`tools.web.search` and `tools.web.fetch` all refuse before any lane runs — typed `refused`,
`cause: "host"`, the message naming the direct tool that serves the need (`tools.shell is disabled
in mixed mode; use the direct shell tool instead`, `… the direct mcp tool instead`, `… the direct
web tool instead`). The listed stage API stays: `tools.read`, `tools.search`, `tools.ls`,
`tools.batchRead`, `tools.stageWrite`, `tools.stageEdit`, `text()` and `log()`.

### Result and bounds

The program's JSON-serializable return value is the tool result. A success is
`{"version":1,"text":[…],"calls":N,"ms":N,"value":…}` — `value` is the envelope's last field, so a
display that head-caps the JSON cuts the output before the metadata (a stopped envelope keeps
`value` last after `text`/`log` too, and an appended `meter`/`hint` field never re-orders the
members); a live program adds `effects` rows and a staged program adds `applied`/`batch`. A failure is
`{"version":1,"status":"failed","class":…,"message":…}`; a value JSON cannot carry (a cycle, a
BigInt, a function) is
`"status":"unserializable"` with a message, never a silent null — the value is walked before it is
serialized, so a nested function or symbol fails the run instead of becoming an invisible `null`.
A failed or stopped receipt derives `discarded` from the same facts the journal holds: a staged file
whose postimage verified is named in `landed` and is never counted discarded. The guest's private completion
object is accepted only at its current version, with a known status and the declared shape, so a
program cannot authorize files or publish state by forging one. Failures carry a typed class —
`invalid_args`, `refused`, `limit`, `budget` (a per-file or per-batch size/quota bound), `timeout`,
`cancelled`, `busy`, `mismatch`, `syntax`, `script`,
`crash`, `oom`, `host`, `not_found`, `not_regular`, `outside`, `denied`, `changed`,
`outcome_unknown`, `ineligible` (a multi-target stage this session cannot consent to) or
`network_disabled` — and a safe remedy; a JSON-unserializable return is the `unserializable`
status rather than a class. `text` and `log` are kept even when the program later throws, and all
of them are charged to the output budget before being appended.

The receipt the interactive front ends show — the TUI's row, pager body and replay, and the ACP card text (each operation's command and bounded argument/reason preview first, then the staged-file outcome rows, the outputs with any deferred full arguments and reasons, the staged-file diffs and the program's return; a failed call leads with its failure facts, a stopped one with the stop, and a failure that is not a readable envelope still leads with its message) — is host-side display data — assembled from these facts and the session, and a replay re-reads the stored envelope's content-free `effects[]` ledger (an `outcome_unknown` effect keeps its "it may have run" sentence and qualifies the status) or, for a crash-recovered call, pages the journal's own plain-text receipt — and it never appears in the model's tool result; the `tuigate` capture leg greps the recorded provider request bodies for a runtime marker. The display capture is on for the two interactive front ends (the TUI and ACP sessions); `-p`, `moca execute` and the trust prompt leave it off.

The bounds are build constants, not config keys; only `timeout_ms` changes the deadline (the 1–30 s
band; the default is 10 s, so a supplied value can lower or raise it).

| bound | value |
|---|---|
| program source / one request frame | 64 KiB |
| one reply frame | 320 KiB |
| linear memory | 32 MiB (512 pages) |
| JS heap / linear stack / JS stack | 12 MiB / 2 MiB / 1 MiB |
| active budget | 10 s default, 1–30 s band; a live command has its own 30 s default, 300 s cap and pauses the active clock while it runs |
| attempted host calls | 256 default, 1–512 band; invalid and refused calls and batch elements are charged; exhaustion is sticky. `text`/`log` events are **not** counted here — they are charged to the output budget only, so a program's diagnostics cannot exhaust its grants (the per-kind record ceiling is 200). |
| combined output (`value` + `text` + `log`) | 32 KiB default, 1–65536 bytes; charged before appending |
| cumulative inspected bytes | 256 MiB per program |
| staged targets | 128 distinct paths per program (count cap; the 8 MiB retained and 1 MiB edit-text bounds refuse a large batch first) |
| per-file image | 512 KiB, both the existing preimage and the desired image. A `stageWrite` call's content must fit one 64 KiB request frame after JSON escaping; a larger image is built as a first `stageWrite` plus ≤32 KiB `stageEdit` chunks (each chunk's old+new text is capped at 32 KiB), and the postimage may grow to this bound. |
| edit text | 32 KiB per target, 1 MiB per program |
| retained images | 8 MiB of combined pre- and post-images |
| proposed content per stage reply | 64 KiB, clipped on a UTF-8 boundary and to the encoded reply |
| batch | 1–64 local requests (count cap; the 320 KiB reply budget stops admission first and reports `not_started`) |

Nested reads return typed data with `complete` and reasons, never display text. There is no opaque
cursor or `next` field: continuation is another explicit `{path,offset,limit}` call, and a source
change between calls is a new read. `read` of a path already staged sees the overlay and reports
`staged:true`; `search` and `ls` see disk only, so uncommitted changes are never presented as
committed. A partial window, a clipped line or an exhausted budget is reported as incomplete rather
than as "no match".

**Output and audit.** The model-visible result is the bounded return plus `text` and `log`, in
order and charged to the output budget, and a host receipt (status, counts, coverage, confirmed
paths and versions, incomplete or unknown flags). Program source is already a provider tool
input and part of the conversation history, so returning a value is not a new disclosure; a
guest-authored string that resembles a receipt is still data. Human-only consent shows the
reviewed manifest before action; a display receipt may summarize with explicit omitted counts,
but neither the consent manifest nor the grader's source of truth is silently truncated. The
host ledger and `slog` carry allowlisted metadata only — operation class, counters, lengths,
durations, outcomes and paths — never a command, MCP arguments, URL query or userinfo, file
contents, state values, error bodies or a diff.

## Consent and safety

**Dual write paths in mixed mode (decision E2).** A `mixed` session declares the ordinary direct
`write`/`edit` tools beside the codemode lane, so it has two write paths: a direct call keeps its
own ordinary policy (the tracked-read rule, the outside-root question, plan confinement, the
skill/config guards and its own per-call journal), while the aggregate consent and batch journal
below govern the codemode lane only. "One question for the whole batch" is not a session property:
it applies only when a codemode program's staged set is submitted, and neither path can spend the
other's consent.

**Stage resolution.** Every target is resolved under the live file policy before anything is opened.
An existing target needs a successful tracked read of the same version in this program; a nested
`tools.read` records one from the descriptor whose bytes produced the rows, while the stage lane's
own preimage read grants no freshness. A new file is `absent`, not an empty file and not an existing
unread target. Later stages on one canonical path compose on the overlay in declaration order,
never by reopening disk; a restage replaces its entry and re-audits the budgets. A hard-link alias or
a symlink refuses. An unreadable, binary, non-regular or stale preimage refuses at stage time,
before anything is disclosed.

**Single target.** On a successful return, one target applies through the ordinary guarded path:
the same validate/prepare, snapshot-and-commit and record-outcome steps `write` and `edit` use. That
preserves a create (parents included), the tracked-read rule, plan-only `docs/plans/*.md` with
`PlanWrote`, the self-managed skill guard whether it validates or refuses, the outside-root and
config questions, `/undo`, the counters and mode preservation.

**A batch of more than one target** requires a trusted workspace, plan off, every target an admitted
relative regular file inside the workdir with ordinary existing parents, and the narrower protected
path rules on top of the private skill directory and the config file: no dot component except a
final `.env.example`, `.sample` or `.template`, never `.git` or `.moca`, no credential name and no
repository instruction file. These cases are typed `ineligible`, and the message always names the
singleton path as the remedy:

- an untrusted workspace;
- plan mode;
- an outside-root target;
- a protected path;
- a manifest that cannot be represented faithfully (for example a control byte in a path);
- an ask/auto `-p` run, where there is no approver.

**One question.** The complete set is validated before asking — identity, version or absence,
parents, live policy, the read guard and the edit investigation guard. Ask and auto interactive then
get exactly **one** aggregate `Question` over the immutable manifest:
`Kind:"changeset"`, subject `"N files"`, `NoSession:true`, `CanAlways:false`, and a detail that
lists every operation and path with the whole image's bytes and digest. The same manifest rides the
result, so the TUI pager and the ACP `session/request_permission` show the human what was approved.
A manifest that cannot be represented faithfully refuses and asks to split the work; a clipped diff
may be marked as such but a target is never omitted. A trusted yolo batch asks nothing and still
enforces every path, size, snapshot and journal limit. The whole set is revalidated after consent
and again immediately before each target's publication.

**Commit.** Targets apply in declaration order with per-target snapshot and commit. An absent target
is created with `O_EXCL`, so a file that appeared during the wait is never replaced. Each postimage
is read back through the same admitted-descriptor rule and compared with the bytes that were
supposed to land; hashing the buffer is not verification. A confirmed file is recorded immediately,
even if a later target fails.

The result carries a typed batch outcome and per-target rows:

| outcome | meaning | row status |
|---|---|---|
| `applied` | every target confirmed landed | `confirmed` |
| `partial` | a known prefix landed, the rest did not | `confirmed` / `not_started` |
| `discarded` | zero landed and that is known | `not_started` |
| `outcome_unknown` | an effect is ambiguous and may have landed | `unknown` |

`atomic` is always `false`. No cross-file atomicity, no isolation from concurrent external writers
and no automatic rollback is claimed or implemented, and no write is ever retried. A refusal, stale
target, cancellation, quota error, throw or nonzero exit latches the batch non-committable even when
the program catches the exception; no error path writes.

**Live effects.** A live program's shell, MCP and web calls go through the full ordinary tools: the
same structural refusals, the four-tuple rule check, the auto classifier when unsure, the
session/exact/once ladder, skill/config/stateful-file guards, stripped environment, deadlines and
outcome accounting. Network and external calls may ask independently; the aggregate question covers
one file batch, not an arbitrary program. The web operations use a fail-closed asker: a
script-originated fetch that would need a prompt is refused, never answered silently. Every effect
that is admissible in a program is also admissible through the corresponding ordinary operation
under the same policy and human decisions; the converse is deliberately false for a narrower batch.

## The journal

The changeset journal is a sidecar of the transcript the writer actually materialized:

```
<transcript>.changeset.journal
<transcript>.changeset.lock
```

Both derive from `Writer.ExistingPath()`, never from workdir/id8 or a deferred writer's speculative
name (a name collision can `reid` the transcript). The suffix does not end in `.jsonl`, so session
discovery never offers a journal as a session. An interrupted delete leaves
`<journal>.deleting`, a tombstone the next delete finishes; recovery treats it as no evidence. A
journal larger than 4 MiB is not one of ours and is refused.

**Record types.** Every record carries `at`, the full session identity (`entry`, `id8`, `workdir`,
`startedAt`, `provider`, `model`, `mocaVersion`, and `surface` when one was recorded), the persisted
outer `tool_use` entry id, its ordinal, and an increasing inner sequence.

| record | written | carries |
|---|---|---|
| `begin` | before the first change of a file batch, or before a live program's first effect | the immutable manifest (`op`, `path`, `absent`, whole-image bytes and SHA-256, preimage), `live`, and `tool` — the outer call's registry name |
| `intent` | before one file target's effect | `op`, `path`, `absent`; no bytes and no digest |
| `record` | after that target's postimage verifies | `op`, `path`, `absent`, postimage digest, byte length, preimage digest |
| `effect_intent` | before one live effect dispatches | the inner effect sequence and the operation class only — never a command, its arguments or its output |
| `effect_outcome` | after the host settles that effect | sequence, operation, `completed` / `refused` / `not_started` / `outcome_unknown`, and a clipped cause for an unknown |
| `finish` | after the outer result is durable | terminal; the evidence may be retired |
| `abort` | a batch that landed nothing or stopped before its first intent | a clipped reason; its rows are all not started |

The `.deleting` tombstone is a file-rename marker, not a journal record: it exists only between an
interrupted delete and the delete that finishes it.

The `tool` field is written only on `begin`, and it is the call the user made — `write`, `edit`,
`shell`, `mcp` or `codemode` — never a codemode construct inferred from the operations, because a
live program records `shell` effects too. A journal written before the field existed has no `tool`
and keeps the older wording.

**Durability.** Every record is written and fsynced before the effect it announces: `begin` must
return before the first change, an `intent` or `effect_intent` before its dispatch, a `record` only
after the postimage is verified, and `finish` only after the outer `tool_result` entry is itself
appended and fsynced (`session.AppendWithJournal`). Retirement happens after that sync. A failed
write marks the handle broken — appending after a partial line would hide evidence — and an
ambiguous append leaves the journal in place for the next resume. That is not a clean rollback and
must never be described as one. On read, a torn final line is dropped and the file truncated to the
complete prefix; a complete-but-unterminated last line gets its newline. A newline-terminated record
that does not parse is corruption, not a torn append: recovery refuses with `ErrJournalCorrupt`,
preserves every byte and reports the offset, so valid records after the damaged one are never
discarded. A read-only direct result in `off` or `mixed` still uses the ordinary unsynced append; only a
journaled call syncs before its evidence is retired.

**Ownership.** A non-blocking exclusive `flock.TryLock` (a `LockFileEx` byte-range lock on Windows)
is taken, and a **second descriptor must then be refused the same lock**. A platform whose lock is a
no-op fails that probe: the journal refuses with `ErrJournalNoExclusion` instead of degrading to an
unlocked journal. `ErrJournalHeld` means another process owns it, `ErrJournalMismatch` means a
record names another session or the sequences do not increase, and `ErrJournalPending` means an
unfinished batch exists and must be reconciled first.

The fail-closed rule: a mutating call that cannot prove exclusive ownership refuses **before its
effect** — a direct `write`/`edit` says nothing was written, a `shell` says the command was not
dispatched, an `mcp` call says nothing was made — and an on-mode program refuses its batch or effect
rather than run unrecorded. The refusal names the sidecar and the remedy. Mode `on` and mode
`mixed` also probe ownership at start and before a resume's repair, so an unsupported platform
refuses the mode rather than discovering the problem after the first write. A deferred TUI session
has no materialized transcript when it starts, so that start-time probe is skipped; its first
`Begin` performs the same verified-ownership check and refuses before any change if it fails.

**Identity.** A journal record names one occurrence by the session header entry, the persisted outer
`tool_use` entry id and its ordinal, and an increasing inner sequence bound in `Registry.Run`. It
never uses the provider call id, which a provider may reuse across turns, and never the guest frame
id. A live effect without that identity refuses rather than run unjournaled.

**Reconciliation.** On a second-process resume, in **every mode**, reconciliation runs before
`session.Repair` and under the same verified ownership. It re-reads the header and complete entries,
joins each batch to its exact outer `tool_use` occurrence (occurrence-aware pairing handles reused
provider call ids), lets an existing committed result win once, and for an unanswered use appends
**one** factual result. It then repairs the genuinely unanswered siblings, retires the evidence only
after the receipt is durable, and is idempotent on a repeated resume. It never re-executes a write,
never retries a command and never reconstructs a store delta. A target with an intent and no record
is `unknown`, never "untouched"; a target with no intent is `not_started`.

**Receipt wording.** The receipt's subject comes from the begin record's `tool`:

| `tool` | subject |
|---|---|
| `shell` | `Its shell call left a journal:` |
| `mcp` | `Its MCP call left a journal:` |
| `write` | `Its write left a journal:` |
| `edit` | `Its edit left a journal:` |
| `codemode`, live | `Its live program left a journal:` |
| `codemode`, file batch | `Its file batch left a journal:` |
| empty (pre-field journal) | `Its live program left a journal:` or `Its file batch left a journal:` |

The file receipt reads `moca restarted before this call's result was recorded. Its <subject> left a
journal: N of M targets confirmed landed, N unknown, N not started.` then one line per row —
`- confirmed: <op> <path> (sha256:<12>)`, `- unknown: <op> <path> — its effect may have landed;
check the file before changing it`, `- not started: <op> <path>` — and closes with `No file was
re-executed, no write was retried and no state was reconstructed. Read the named files before
continuing.` A live receipt says `N completed, N refused, N not started, N outcome unknown`, names
each effect with its sequence and, for an unknown, its cause, and closes with `No command was
re-executed or retried: an unknown outcome is not evidence that a command did not run.` A live begin
with no effect intent proves nothing was dispatched and says so for its tool (`no command was
dispatched`, `no MCP call was dispatched`, or the generic form).

**Coverage.** The journal is always on for every mutating direct tool — `write`, `edit`, `shell` and
`mcp` — in every mode, and for codemode's own file and live lanes; the outer codemode call itself is
journaled in mode `on` and mode `mixed` alike (the mixed call is routed explicitly, never through
`IsMutatingTool`, which lists only the direct mutators). A direct `write`/`edit` records a
one-target manifest exactly like a singleton staged apply; a direct `shell`/`mcp` records a
content-free intent before dispatch and the host's outcome after. Read-only tools (`read`, `search`,
`ls`, `web`) journal nothing: there is no effect to reconcile. Opening is lazy at the first mutating
call, so a session that was never prompted or only read creates no sidecar and takes no lock; a
deferred, untouched session creates none.

**Delete and prune.** `session.Delete` removes only this session's journal and lock, under
ownership, idempotently: both the transcript's lock and the journal's ownership are acquired before
the first unlink, so a refused delete leaves both files intact; it renames the journal to its
tombstone and removes both, so an interrupted delete is finishable by the next one. A journal a live
batch holds is refused as `ErrInUse`; a repeated delete of an absent session is a no-op. `moca
prune` extracts built-ins and never touches sessions, and snapshot-blob aging is not session
deletion; neither may drop a recoverable journal.

## Steering and cancellation

`Env.Interrupt` is the run's admission barrier. The agent installs it for a mode-on or mode-mixed
run; it reads
the steering queue under the same mutex the TUI appends with and never drains it. The engine
consults it through `codemode.Options.Admit` at **every capability frame and every `batchRead`
element**, and latches the first cause: a guest that catches the refusal and asks again is refused
again, and output already emitted is kept. The same barrier is checked at the top of a program,
after a batch, before the aggregate file question, after the answer, before each file commit, before
a returned program is applied, and — in the agent — before each sibling of the current outer batch.

A cancellation is a context cancellation and yields cause `cancel`; a queued user message yields
cause `steer`. They stop new work but never un-run an admitted effect:

- a command already running is settled and reported;
- a command whose approval question was open when the message arrived is refused before it starts,
  and its row is `refused` with cause `steer`; the MCP proxy's approval is the same consent point,
  so an answer invalidated by the barrier becomes a denial and the call never reaches the server;
- a file batch that has not begun is refused whole; one already committing stops at the next effect
  boundary and reports its confirmed prefix with no rollback;
- a cancel cancels the guest's context, so a running command is `outcome_unknown` with cause
  `cancelled` and its row still appears.

A stopped program returns one typed envelope, never silence and never a guest-authored cause:
`{"version":1,"status":"stopped","class":"cancelled","stop":"steer"|"cancel","message":…}` with
whatever it had already produced (`value`, `text`), every admitted effect row, and the staged batch
with its real rows (`discarded`, or `partial` with the confirmed prefix). Every outer provider call
gets exactly one result: a skipped sibling receives a factual `InterruptedResult` that begins
`not executed:` — `the run was cancelled before this call was dispatched; nothing ran and this call
will not be retried`, or `a queued user message arrived before this call was dispatched, so no new
work was started; the message is delivered after this batch's results`. The queued user text is
delivered once by the ordinary steering path, after every tool-use/result pair of the batch, never
between a call and its result and never mid-program. Off scheduling is untouched: the barrier is
installed only in mode `on` and mode `mixed` (never `off`), and the outer-sibling gate is
`hasCodemode`-aware (`TestMixedSteerStopsCodemodeProgram`).

## MCP

`tools.mcp.call` is the live lane's serial MCP call. It delegates to the same lazy proxy the
off-mode `mcp` tool exposes: the same read-only/destructive annotations and approve list, the same
`Ask` question (`Kind:"mcp"`, subject `server/tool`, the whole call as detail), the same session
answer and the same manager. The proxy reports a typed host fact at the call boundary, never parsed
from model-facing text: `completed` (a `tools/call` result came back, even a server `isError`),
`refused` (the proxy's own gate), `not_started` (the request never left: a start failure, a not-sent
write, a rejected expired session), or `outcome_unknown` with a cause (`timeout`, `cancelled`,
`transport`, `host`). A completed call returns `{server,tool,content,is_error}`; the others are
typed errors. The manager's own single safe retry for a dead transport or a replay-safe read-only
call is the only retry; the lane adds none and never replays an ambiguous result.

`tools.mcp.search` and `tools.mcp.describe` are the proxy's existing index reads, live lane only and
with **no approval question**. An index read is not an effect, so it produces no `effects` row and
no journal record. Bounds: at most 20 `{server,tool,description}` hits, each description clipped to
240 bytes on a UTF-8 boundary, and a query shorter than 2 characters refused as `invalid_args`
naming the minimum. `describe` returns `{server,tool,description,input_schema?}`. A cold start is
the manager's own `ensure`→`start` handshake, and the existing `PauseActiveClock` seam is the only
pause it adds — the lane contributes none and the budget arithmetic is unchanged. A miss reuses the
manager's own text (an unknown server lists the configured names; an unknown tool says
`use action=search`).

**Stage-lane discovery is deliberately absent.** The stage lane declares no MCP methods at all. A
stage program that calls `tools.mcp.search`, `tools.mcp.describe` or `tools.mcp.call` is refused
before the host, with the remedy to run a separate live program. This keeps the stage lane's promise
narrow: no network-backed discovery in a program that is supposed to be deciding what to write.

## Process containment

A shell call's process tree is contained per platform, and the two platforms do not promise the same
thing.

**Windows.** Every call owns a job object limited by `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, assigned
to the child immediately after `Start`. The kernel terminates every process still in the job when
the last handle closes, which covers both endings: the normal release at the end of the call, and
moca itself being killed, where the kernel closes the handle with none of moca's cleanup code
running. Closing the job also kills a grandchild that survived a command which exited normally; that
is intended — a background process graduated from a tool call has no owner in moca's model, and a
daemon belongs to a service manager. `taskkill /T /F` remains the immediate cancel path because it
makes `cmd.Wait` return promptly; the job close is the crash backstop.

The assignment happens after `Start`, so a descendant the child creates in the brief interval between
`Start` and `AssignProcessToJobObject` is not in the job and is not covered by this guarantee. The
window is small and is the price of the portable `os/exec` start; closing it would need a
`CREATE_SUSPENDED` start, an assignment and a `ResumeThread` call, which is not implemented.

**Unix.** `Setpgid` puts the call in its own process group, and `kill(-pgid, SIGKILL)` on
cancellation or timeout kills the tree. A `SIGKILL` of moca itself orphans the group: nothing
portable prevents that, and no cgroup-like guarantee is claimed. The contain hook is a no-op on
Unix for exactly this reason.

If a job cannot be created or assigned, the failure is logged as **`containment: unavailable`** with
the reason and the call runs uncontained. The tool result, exit code and cancellation mapping are
unchanged either way; the log line is the only signal, and it is never silent.

## Measurement

The v4 campaign compared two exclusive surfaces on two fixtures with the same binary, model
(`opencode-go/deepseek-v4.1-flash`), prompts, checkers, policy and fresh fixtures; only the user
`codemode.mode` differed. The billed cohort ran through the generic corpus runner (`test/evals/run.sh`,
`moca --config <arm> --mode ask -p`, no approver), so a multi-target stage asks a question nobody can
answer and is refused as `ineligible` before any effect; the on-arm solves went through singleton
staged applies and the live shell lane. The aggregate-consent path was demonstrated separately by the
ACP driver rehearsal (`test/evals/acpc`, `allow-once`), which is a green fixture, **not** a course of
the billed measurement: no billed session exercised one aggregate consent. **336 sessions, $6.6604 of
the $30 ceiling.** The runner keeps the ledger **estimate-based**: each session is pre-reserved at a
per-session estimate before it starts, the ceiling is a hard stop over completed cost plus every
outstanding reservation, and the row's measured cost replaces the estimate when it is recorded.
There is no per-inference metering — the manifest and the runner say so — so the ceiling is a
session-budget guard, not a provider-side cap.
The campaign was predeclared at 70 sessions per arm per scenario; the triage cell was extended to 98 per arm by a
separate predeclaration after round 1 left it unpinned.

| scenario | runs per arm | passes off→on | tokens/solved, on ÷ off [95%] | verdict |
|---|---|---|---|---|
| `v4-bulk` — 97-path change across a 123-file fixture | 70 | 70→69 | 0.74 [0.66, 0.83] | Band A: pinned, 26% fewer tokens per solved task |
| `v4-triage` — 200-file read-only join, 41 rows | 98 | 96→95 | 1.25 [1.14, 1.38] | established regression: 25% more tokens per solved task |
| aggregate | 168 | 166→164 | 0.80 [0.73, 0.88] | Band B: pinned, 20% fewer tokens per solved task |

Round 1 measured triage at 1.29 [1.15, 1.45] over 70 runs per arm and could not pin it in either
direction; the predeclared extension added 28 runs per arm, 56 sessions and $0.485, and the interval
moved to 1.25 [1.14, 1.38] with its lower bound above parity. The bulk cell was not re-run. Cost
tracks the token result (aggregate cost/run 0.75 [0.70, 0.81], bulk 0.63 [0.57, 0.70]), while aggregate steps
rise 1.09 [1.04, 1.14] even as tokens fall: the program is one call, but the model spends more turns
reading results and iterating.

**The pre-declared rule.** The metric is total tokens (input + cache read + cache write + output)
over all runs, divided by solves in each arm, candidate over baseline. The comparison is a
within-arm bootstrap with the observed pass counts held fixed (`-iters 2000 -seed 1`), reported with
a two-sided 95% interval. A row is **pinned** when the interval's half-width is at most half the
effect (`max(Hi−Point, Point−Lo) ≤ |Point−1|/2`). Band eligibility additionally requires
`Effect ≥ 0.02`, because pinning alone can mark a sub-2% parity row (a sub-2% row has `NeededN` 0
and no size claim).

| band | rule | meaning |
|---|---|---|
| A | pinned and `Hi < 0.85` | a strong saving with a pinned effect size |
| B | pinned and `0.85 ≤ Hi < 1.00` | a saving is demonstrated, with a parity-excluding upper bound; the point and interval are published |
| C | otherwise — not pinned, `Hi ≥ 1.00`, or any instrument check failed | inconclusive; no ship |

Band evaluation is ordered and uses exact unrounded values: `Hi == 0.85` is B, `Hi == 1.00` is C,
and rounding may never promote a row. Both scenarios had to reach A or B independently for the
mode to be eligible for release review as a general surface. The recorded outcome is A on bulk
and an established regression on triage, so the mode ships only as an opt-in **bulk-mutation**
surface with the workload qualifier documented; the triage penalty is part of the finding, not a
footnote. The quality floor was 63 solves of 70 per cell, and every cell cleared it. The predeclared
list also carried `passes(on) ≥ passes(off)`; that conjunct **FAILED** — the recorded counts are one
pass lower in each cell (70→69 and 96→95), so the ship rests on the per-cell floor and the operator's
governing-rule decision below, not on that clause. The mode-use check required at least one solved
on-arm bulk run with a confirmed multi-target commit and a later verification, and at least one
solved on-arm triage run with a successful local read batch contributing evidence. The triage clause
was met; the bulk clause **FAILED** and was not enforced by `run.sh` (`requiresMultiTargetCommit`
is `false`): the billed cohort ran under `-p` with no approver, so every multi-target stage is
`ineligible` before any effect, and the ACP rehearsal is not a billed measurement. Both dispositions
are labelled in `test/evals/codemode-campaign/ROUND1.md` and in `manifest.json`'s
`qualityFloor.status` / `mechanismUseStatus`.
Authority, integrity, private-data projection or off-identity regressions were vetoes regardless of
tokens. Failures were classified pre-run as task/content, policy/consent, runtime/cap,
crash/unknown-effect or measurement/infrastructure.

**The verdict conflict.** `evalstats -compare` prints `Verdict: worse — tokens/solved Lo … with
passes 166→164`, a line that keys on the pass drop. The pre-declared rule keys on the interval's
upper bound and pinning. The two disagree, and the campaign recorded both rather than choosing per
result. The operator's decision of **2026-12-02** makes the band rule governing and the
`evalstats` verdict line a **pass-rate alarm, not a ship gate**: a pass drop must be watched and
would block a ship if it approached the 63/70 floor, but it does not override a pinned,
parity-excluding interval. The decision was taken after the run and is recorded as a rule decision;
no number, row or interval was re-examined, and the opposite decision would have been equally
legitimate to declare in advance.

**Cache shape.** The metric counts cache-read tokens at full weight, and the two arms do not have
the same prompt shape: `on` declares two tools where `off` declares eight, so every request carries
a smaller fixed block and a different cache prefix. Part of the measured saving is therefore surface
size and cache shape, not batching; the campaign does not decompose the ratio into those components,
and the ratio is a surface-level effect rather than an attribution to any one mechanism.

**The journal round.** A separate predeclared measurement asked one question: what does the
always-on journal cost an ordinary session? Design: 70 `off`/`v4-bulk` sessions with the journal
on, against the 70 recorded `off`/`v4-bulk` cells without it, same fixture, model and checkers.
**70/70 cells, $3.0116**, both sides 70/70 passes, no non-zero exits and no runner failures.

| measure | baseline, no journal | journal always on | delta |
|---|---|---|---|
| median wall time | 347.5 s (IQR 309–391) | 269.9 s (IQR 233–320) | −22.3% |
| median cost | $0.0433 (mean $0.0436) | $0.0438 (mean $0.0430) | +1.1% median, −1.4% mean |
| median steps | 25 | 25 | 0 |
| median input tokens | 103.6k | 109.3k | +5.5% |
| median output tokens | 40.3k | 39.3k | −2.3% |

The read is that the journal's cost is below this instrument's resolution. Wall time *fell* 22%,
which cannot be the journal — fsync does not make a session faster; steps and output tokens are
flat, so the same work was done, and the difference is provider latency on the two days. That same
drift means the instrument cannot detect a cost smaller than roughly 10%: a 70-run median
wall-clock comparison against a 22%-drift day is a coarse net. Cost per run is flat, tokens are
flat, and every task was solved. Nothing here argues for weakening the journal, and nothing here
licenses the claim that fsync is free — the price is smaller than the noise measured in. Total spend
on this line was **$9.6721 of $30** ($6.6604 campaign + $3.0116 measurement).

**The mixed-mode campaign (Phase 2, 2026-12-20).** A second predeclared campaign compared `off`
against `mixed` (the fixed nine-tool stage-only surface; `manifest-mixed.json`, 70 runs/arm on
`v4-bulk` and `v4-triage`, 10/arm on five everyday scenarios, 380 sessions, one look, $10 ceiling,
Option I ACP transport answering real `session/request_permission` with `allow-once`). **380/380,
361 passes, $3.5887.** Gate disposition: `v4-bulk` tokens/solved 0.77 [0.67, 0.89] — Hi 0.89 ≥ 0.85
and unpinned (need 78 vs 70) — **FAIL**; `v4-triage` Point 1.13 [1.01, 1.28] > 1.05 despite 91.4 % of
solved runs using direct tools only — **FAIL**; everyday aggregate 0.87 [0.78, 0.95] with passes
42→44 (leans on `vague` 2→4) — PASS; mechanism PASS (90.8 % of solved mixed bulk runs used
`codemode`, 59/65 recorded a confirmed multi-target commit followed by `verify.py`); zero vetoes PASS
(0 leak hits; all 190 off transcripts carry no surface and no codemode call; all 190 mixed
transcripts carry `mixed-stage-surface/1`). Self-selection worked (bulk 90.8 %, triage 8.6 %,
everyday 0 %) — the failures were the strict bulk bound and a +13 % triage tax paid even by
direct-only runs, i.e. the always-present ninth schema/prompt. The gate therefore failed and the
Phase 3 fork chose Branch 3C (the in-session toggle above); full write-up
`test/evals/codemode-campaign/MIXED-RESULT.md`, aggregates and ledger under
`test/evals/codemode-campaign/records/mixed-r1-*`.

## Windows verification

The file-locking and containment contracts were verified on a native Windows host (v0.8.5-37,
PowerShell 7, Windows 11), because a cross-build only compiles a platform file and proves nothing
about its kernel contract. The reproducible procedure is **`test/windows/win-test.ps1`**: build the
branch, then drive a scratch project through a read-only session (no sidecar, no lock), a mutating
session (journal retired), a held lock (refusal before dispatch, target byte-identical), and a kill
mid-effect followed by resume (`begin` + `effect_intent`, no outcome; one `outcome unknown` receipt;
the journal retired; no second dispatch). A fifth check looks for surviving children five seconds
after the kill.

The lock and crash legs run against **`test/windows/scripted-provider.ps1`**, a local
openai-completions server the harness starts itself: it answers a fixed sequence (read → edit →
answer; or one `shell` call → answer), so the two legs measure the engine rather than a model's
judgement. Measured why: driving the same three S3 steps with a live model cost 30k–180k prompt
tokens and still depended on the model choosing to edit at all, and S4's "run a two-minute sleep"
could end as a clean exit because the model declined — a fact about the model, not about moca. The
scripted runs are zero-token and invariant. Two provider details are load-bearing: the request body
is drained before the socket closes (Windows answers a close with unread inbound bytes by sending
RST, which the client reports as `wsarecv: An existing connection was forcibly closed`), and the
crash leg runs `--mode yolo` so a risk classifier never sits between the script and the journal
(`--approve` is project trust, a different flag).

The build runs with the **caller's** XDG variables, not with them unset: mise resolves its state
directory as `$XDG_STATE_HOME/mise`, else `$HOME/.local/state/mise` — with no Windows special case —
so unsetting a variable the operator had points mise at another store, and "unset" and "the
operator's" look identical only when the operator has nothing set. Restoring them was one measured
difference between a manual run and the harness's, but not the whole story. The warning itself is
`mise hook-env`'s: `mise activate pwsh` installs a `mise` **function** that runs `hook-env` after
every mise command, which is why one script run prints one warning per mise call while an interactive
shell prints none — the hook marks the warning as seen, and the mark lives in the shell, not on disk.
And `trust --show` **lists records**, while what decides whether the config's `[settings]` apply is
the load-time check: a record can list as trusted and the config still be refused. The harness
therefore runs `mise trust` unconditionally before building — idempotent when the record is current, a
refresh when it is not — and prints the mise binary and `trust --show`'s verdict, because an untrusted
config silently drops its `[settings]` and the alternative is a build that is quietly not the one you
asked for. Trusting alone did not silence it: on the native host, with a fresh `mise trust` and the
hook still on, the warnings came one per mise call exactly as before. So the script **removes
`MISE_SHELL`** for its whole run, which makes `_mise_hook` a no-op — the hook exists to refresh an
interactive shell's environment, and a script has none to refresh. Scoping it to the build block was
not enough: the same hook fires from a chpwd handler on every `Push-Location`/`Pop-Location`, which cut
three warnings to two and left the ones bracketing the build. It is restored in the `finally`, because
the script runs in the caller's process.

The native run found four defects, none visible to the Linux gate or a cross-build:

| defect | cause | now pinned by |
|---|---|---|
| every session failed to materialize | the transcript was opened `O_WRONLY` plus `O_APPEND`, and Go's Windows open turns that into append-data access only — `O_APPEND` strips `GENERIC_WRITE` — so `LockFileEx` answered `ERROR_ACCESS_DENIED` | `transcriptAppend` opens `O_RDWR` plus `O_APPEND`; `TestTranscriptHandleAcceptsTheWriterLock` on Windows |
| the journal's header read and resume's `ReadFile` were refused | the writer's mandatory byte-range lock covered byte 0, and Windows locks are mandatory | the lock sits at offset `1<<62`, past any transcript byte; the same test reads a live transcript |
| a killed moca left its shell children running, still mutating the workdir | Unix process-group semantics do not exist on Windows | a per-call job object with kill-on-close; the windows-tagged `TestShellContain*` suite |
| the verification manual itself failed | `-p` is a string flag and takes the next token, so `-p --approve "…"` set the prompt to `--approve` | every command and script puts `-p` and its prompt last; `win-test.ps1` carries the corrected order |

The receipt also changed: a direct shell call was being called an "interrupted live program", so the
`begin` record now carries the owning `tool` and the receipt names the call the user made, with the
older wording kept for journals written before the field existed.

**The CI windows job** (`windows-latest`, no `-race` — the race detector on windows/amd64 needs cgo
and a C toolchain the runner does not guarantee) runs exactly:

- `go build ./...`;
- `go test ./internal/session -run 'TestTranscriptHandleAcceptsTheWriterLock' -v`;
- `go test ./internal/tools -run 'TestShellContain' -v`;
- `go test ./internal/flock`;
- `go test ./internal/permissions -run 'TestWindowsParseLive'`.

It is deliberately narrow: a job that fails for unrelated POSIX assumptions gets ignored. The full
session and permissions suites are still not Windows-clean. The failing fixture classes are mode-bit
assertions (`TestTrustStore`, `TestSnapshotUndoEditAndCreate`), workdir roots
(`TestListPreviewsAndFilters`, `TestListAll`), a lazy writer that leaves a path record
(`TestCreateLazyLeavesNoFile`), and open handles at cleanup (`TestCreateAppendRead`,
`TestJournalPathFollowsTheMaterializedTranscript`) — Linux unlinks where Windows refuses. None is a
lock defect; all are why a cross-build is not verification.

## Decisions

- **2026-11-29 — opt-in, bulk-only, off by default (operator).** The mode ships only as a user
  switch, never a default; any claim carries the workload qualifier. The funded campaign
  (70 per arm per scenario, 280 sessions, $30 ceiling) was approved with the design.
- **2026-11-29 — synchronous execution (operator).** The donor's synchronous Wasm import is kept;
  every host call is awaited and calls never overlap; local reads batch through one serial
  `tools.batchRead`. Promises and a yield path are a future surface revision, not a switch.
- **2026-11-29 — stage and live lanes, rename/delete deferred (operator).** Files stage and land
  only after a successful return; commands and MCP calls run only in live; a dedicated guest rename
  or delete is not offered.
- **2026-11-29 — checked-in reactor (operator).** A pure-Go `wazero` dependency and a checked-in
  990,808-byte QuickJS-NG reactor (SHA-256 `4e010d82…`) with its build script, licence and a rebuild/hash CI job on x86_64
  Linux only (the one platform the build script accepts, with wasi-sdk 29 pinned by size and
  SHA-256; a skipped job counts as failed). Build-at-release and git-lfs were rejected so a fresh
  clone and `go test` see the same bytes.
- **2026-11-29 — the donor branch is donor-only (design).** The earlier additive/transport design
  is replaced rather than merged; the branch remains a port source and a review trail, and nothing
  from it lands except the re-shaped code and tests named in the design history.
- **2026-11-29 — the headless cost accepted (operator).** `-p` ask/auto cannot batch; single-file
  writes still work; a trusted yolo batch still runs; the refusal names both escapes. This is
  product behaviour, not a footnote.
- **2026-12-01 — the campaign's shape (operator).** 70 sessions per arm per scenario, one look, no
  top-ups, a 63/70 quality floor and a $30 ceiling; the manifest was frozen before the first billed
  request.
- **2026-12-02 — the band rule governs (operator, post-run).** The pre-declared bands decide a
  ship; the `evalstats` verdict line is a pass-rate alarm. The choice was made after the run,
  recorded as a rule decision, and changed no number or interval.
- **2026-12-02 — the journal is always on for mutating tools (operator, for v0.9.0).** `write`,
  `edit`, `shell` and `mcp` are journaled in every mode and each such result is fsynced before its
  evidence is retired; reads journal nothing. The off surface — prompt, registry, header, eight
  schemas, `/undo`, exit codes — is unchanged. The operator accepted the off-mode runtime change as
  an improvement, and it was measured rather than assumed (see Measurement).
- **2026-12-03 — the process-containment semantic.** On Windows the call's whole tree dies with the
  call, including a grandchild of a normally-exiting command and including a killed moca; a
  background process graduated from a tool call has no owner. On Unix, cancel and timeout kill the
  process group and a `SIGKILL` of moca may orphan it; no stronger claim is made.
- **2026-12-03 — receipt naming (design).** The `begin` record carries the owning outer tool, and the receipt
  names a direct `shell`, `mcp`, `write` or `edit` by its own name; codemode calls and journals
  written before the field keep the `live program` / `file batch` wording.
- **2026-12-20 — mixed mode: the stage-only ninth tool (operator).** `codemode.mode: "mixed"` is
  the third value: the eight frozen builtins in order plus a stage-only `codemode` tool as the
  ninth, frozen as `mixed-stage-surface/1` with its own ≤ 512-byte description and lane-less
  `{program, timeout_ms?}` schema. It declares direct `write`/`edit` beside the lane, so it
  registers the MCP proxy directly (`Env.MCP` nil), keeps the self-managed-skills block and guard,
  and installs the admission barrier, journal and ownership probe (`hasCodemode`). Decision **E2**
  is signed explicitly: a mixed session has two write paths; the aggregate consent and the journal
  govern the codemode lane only, and "one question for the whole batch" is not a session property.

## Known limitations

- **No adaptive exposure.** `mixed` still needs the user switch at process start; a session cannot
  let the model choose per task, and a mode change (including to `mixed`) needs a new process.
  Adaptive exposure is future work.
- **No asynchronous programs.** One program is one synchronous evaluation; `await` is valid but
  there are no promises, no overlap and no yield/resume ABI.
- **No cross-program guest state.** Each program starts with an empty guest; there is no persistent
  key/value store, so values a program computes cannot be loaded by the next one.
- **The journal does not make writes atomic.** `atomic` is always `false`; a crash can leave
  `unknown` rows, a known prefix stays landed, and there is no rollback and no retry.
- **Stage-lane MCP discovery is absent.** All MCP methods are live-only by design; a stage program
  that needs discovery must be split into a live program.
- **Headless multi-file changes refuse.** `-p` ask/auto has no approver; only singleton writes or a
  trusted yolo batch work.
- **Unix crash containment is incomplete.** A `SIGKILL` of moca itself orphans the shell call's
  process group; only Windows has a kernel object that survives the process.
- **The full session and permissions suites are not Windows-clean.** The failing fixture classes are
  listed under Windows verification; the CI job runs only the narrow lock, containment, flock and
  parser tests.
- **No dedicated rename or delete.** Neither lane offers one; an ordinary authorized shell command
  remains subject to its own policy.
- **No per-limit config keys.** The bounds are fixed build constants; only `timeout_ms` lowers the
  active deadline.
- **The surface is process-level.** A mode change needs a new process, and a session cannot be
  resumed under the other surface.

## Future work

**Adaptive exposure.** The open question is whether the model can choose the surface per task
instead of the user choosing at start. The constraint that shapes every design is that "bulk vs
small" is not knowable before the work is read: a 200-file join looks small until it is joined, and
a 121-file change looks bulk only once its membership is read. Any switch thrown before reading is a
guess; the designs differ in who guesses and when the guess is corrected. A second constraint is
that the tool block is part of the request, so changing the surface mid-run invalidates the prompt
cache.

| design | who guesses | when | build cost | cache cost |
|---|---|---|---|---|
| **A** — both surfaces declared, the model chooses | the model | before acting | low: registry plus one prompt rule | none: a fixed set |
| **B** — progressive exposure, escalate on evidence | the host | after observing the work | high: per-turn surface | one reset, one-way |
| **C** — intake classifier | the host | before reading | medium | none |
| **D** — the user switch (`codemode.mode`) | the user | at session start | shipped | none |

**A is measured first**, because it answers the only question that decides whether B is worth
building: does the model self-select well? If it does, A is the product. If it does not, that
measurement is what justifies B's complexity, and B's thresholds can then be predeclared instead of
tuned by feel. C is rejected as a switch and demoted to a prompt hint: a wrong class-wide guess is
worse than no guess, because it either forces a pointless program or forfeits a real saving with no
feedback path.

The decisions the next campaign needs, with their proposed answers:

| id | decision | proposed answer |
|---|---|---|
| **E1** | Build A first as an arm; build B only if A's self-selection share fails. | yes |
| **E2** | In a mixed session the eight direct tools stay fully functional; the aggregate consent and the journal govern the codemode lane only. | **signed and shipped** (2026-12-20): `codemode.mode "mixed"` is landed; the two write paths and the lane-only consent are stated in The surface and Consent and safety. |
| **E3** | If B is built, escalation is one-way (direct → codemode, never back), fires at most once per session (one cache reset), and its triggers are predeclared. | yes |
| **E4** | Predeclare the A campaign: 70 runs per arm per scenario on both fixtures, same model and checkers, bands on the upper bound, a 63/70 floor, one look. | yes |
| **E5** | A ships only if triage tokens/solved is ≤ 1.05 (parity, not the measured 1.25 penalty), bulk is ≤ 0.85 (Band A preserved), and the model's share of direct-tool triage solves is ≥ 0.7. | yes; failing any condition, A does not ship |

A mixed session shipped on 2026-12-20 with the third mode value and its prompt template; off stays
byte-for-byte, and `mixed` keeps off's donor-key refusals and carries the journal and stage lane
like `on`. Its measurement ran on 2026-12-20 and failed the predeclared gate (Measurement, "The
mixed-mode campaign"; self-selection share, surface churn and first-write choice are in
`test/evals/codemode-campaign/MIXED-RESULT.md`), so Branch 3C shipped the user-invoked toggle
instead ("In-session toggle (Branch 3C)"). B's triggers, if it is built, would be evaluated after a completed tool batch: at least
eight successful direct calls of one kind, or a `search`/`ls` result of 40 or more, or at least six
`edit`/`write` calls to paths sharing a directory prefix; promotion would be seam-tested and pinned
to exactly one cache reset.

**Asynchronous programs** remain a future surface revision: promises, a reactor `pending` status, a
resume entry point and a Go pump, with every conforming v4 program already awaiting its calls. It
needs its own frozen protocol and spend approval, a new surface revision, a re-pinned reactor
artifact, and a gate that wall-clock per solved task improves while turns and tokens are no worse
and ordering/authority tests still pass. It is not a prelude-only switch.

**Measurement discipline** for either line: one question per round, written down before the first
billed session; the same fixture, prompt, checker, model and arm configs as the comparison round;
one look, no top-ups, no post-hoc filter; report the difference against the recorded baseline rather
than the level, because provider latency drifts both sides; state exclusions in advance; and treat a
flat result as "below this instrument's resolution", never as proof that a cost is zero. The journal
round is the model: a report, not a gate, with a pre-declared threshold for what would count as a
finding.

**Windows suite shakedown.** The narrow CI job should widen only after a green pass: fix the POSIX
fixtures (mode bits, workdir roots, lazy path records, open-handle cleanup), then run the full
session and permissions suites on `windows-latest`. Until then the job is a lock-and-containment
gate, not a platform guarantee.

## Gates

Every change on this line runs the standing battery:

- `make vet` (gofmt clean and `go vet`), `make build`, and `go test ./... -race -count=1`;
- the six cross-builds (`linux`, `darwin`, `windows` × `amd64`, `arm64`) and the natively executed
  Windows job above;
- `TestSchemasFrozen` for the eight built-ins, `TestCodemodeSpecFrozen` (the description's 768-byte
  cap and frozen literal), `TestMixedCodemodeSpecFrozen` (the mixed description's 700-byte cap,
  lane-less schema and stage-only API), `TestCodemodeSurfaceIsTheTwoToolPair`,
  `TestMixedSurfaceHasNineToolsInOrder`, `TestMixedCodemodeRefusesLaneAndLiveCapabilities`,
  `TestOnStartDeclaresTheCodemodeSurface`, `TestMixedStartDeclaresNineToolsAndHeader`,
  `TestOffPromptIsByteIdentical`, `TestMixedPromptIsItsOwnVariant`, the resume pins for matching,
  mismatched, mixed and donor-keyed surfaces (`TestResumeMixedSurfaceMatrix`), and the mixed
  journal/steer pins (`TestMixedJournalBehavior`, `TestMixedSteerStopsCodemodeProgram`);
- the count pins: `AGENTS.md`'s Go-file count and `internal/` package count, SPECS §15's test and
  package counts, and — after any pass that adds or removes a test — `go test -tags counts
  ./cmd/moca -run TestSpecsTestCount -v` for the `=== RUN` count. This document adds no Go file and
  no test.

Hermetic gates, no key and no network, with a build first:

- `bash test/evals/acpc/run.sh` — **21 legs** driving the built `moca acp` over stdio against a
  scripted provider: `bulk-off-solves`, `triage-off-solves`, `on-declares`, `mixed-declares`,
  `mixed-direct-edit`, `mixed-batch-allow`, `mixed-shell-refused`, `on-runs`,
  `on-stages-and-applies`, `on-stage-rollback`, `on-batch-allow`, `on-batch-deny`,
  `on-journal-resume`, `on-live-shell`, `on-steer-cancels`, `on-live-mcp`, `on-live-mcp-search`,
  `deny`, `out-of-scope`, `deadline`, `cleanup`.
- `bash test/evals/v4-bulk/selftest.sh` and `bash test/evals/v4-triage/selftest.sh` — the fixture
  selftests: the generated tree, both reference solutions byte-identical, the external oracle, and
  the negative controls. They prove the campaign workloads without a model or spend.
- `bash test/evals/run.sh --selftest` — the corpus checkers without a model.
- `bash test/skillgate/run.sh` and `bash test/contextgate/run.sh` are off-surface gates. Skillgate's
  17 legs cover the self-managed-skills contract, which mode `on` deliberately does not install, so
  it pins the `off` product and must stay green; contextgate drives `-p` through a growing read
  history and pins the read/compaction budget that the nested `codemode.Local` path mirrors, but it
  does not exercise mode `on`.
- `bash test/acpgate/run.sh` — the ACP protocol gate (the client the campaign driver was lifted
  from), separate from the 17-leg codemode rehearsal.

The campaign records under `test/evals/codemode-campaign/` — `README.md`, `WORKORDER.md`,
`ROUND1.md`, `ROUND2.md`, `ROUND3-JOURNAL.md`, `MIXED-RESULT.md`, `manifest.json`,
`manifest-mixed.json`, `analyze_mixed.py`, `records/` — are evidence, not gates. They were written before and after the runs they describe and are retained unchanged; the
validator checks the frozen manifest shape only and never approves spend.

## History

The design history — the plan revisions, their review trails, the donor-branch audit and the
superseded drafts — lives in git. That audit's three non-codemode findings (the eval model pin, the
runner's spend caps and the wire-delta tool-list guard) are recorded with it and are not part of
this surface. What remains here is the contract and the evidence: this document
for the behaviour, `docs/specs/SPECS.md` for the product-wide normative text, and the campaign
records for the measured numbers.
