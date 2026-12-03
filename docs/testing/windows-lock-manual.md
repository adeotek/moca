# Manual Windows check for the changeset journal's file locking

Purpose: prove, on a native Windows host, the three properties the Linux/macOS gate exercises but
Windows only cross-compiles: **exclusive ownership is actually exclusive**, **a refused ownership fails
closed before any effect**, and **a crash leaves a journal the next process can turn into a fact**.

The mechanism is `LockFileEx` (exclusive, `FAIL_IMMEDIATELY`, **1 byte at offset 0**) on
`<transcript>.changeset.lock`. Nothing here needs the network except the model calls.

## 0. Setup

```powershell
# a build of the branch under test, and a scratch project
cd $env:USERPROFILE\projects\moca
go build -o bin\moca.exe .\cmd\moca

$proj = "$env:USERPROFILE\locklab"
New-Item -ItemType Directory -Force $proj | Out-Null
Set-Location $proj
"hello" | Set-Content readme.md

# where sessions live (DataDir()): %XDG_DATA_HOME%\moca else %USERPROFILE%\.local\share\moca
$sessions = Join-Path $env:USERPROFILE ".local\share\moca\sessions"
if ($env:XDG_DATA_HOME) { $sessions = Join-Path $env:XDG_DATA_HOME "moca\sessions" }
Test-Path $sessions      # must be True after the first run
```

The provider key comes from your normal config (`env:VAR` indirection). Every command below runs with
`--approve` so the scratch project counts as trusted for the run.

**Flag order matters.** `-p` is a string flag: it takes the *next token* as its value, even when that
token looks like a flag. `-p --approve "do a thing"` therefore sets the prompt to `--approve` and leaves
`do a thing` as a positional argument, and moca answers `unknown command "do a thing"`. Put `-p` and its
prompt last, or keep every other flag before it — the commands below already do.

## 1. A read-only session must leave no sidecar (lazy open)

```powershell
& $env:USERPROFILE\projects\moca\bin\moca.exe --approve -p "read readme.md and say what it is"
$t = Get-ChildItem $sessions\*.jsonl | Sort-Object LastWriteTime | Select-Object -Last 1
$t.FullName
Test-Path "$($t.FullName).changeset.journal"   # expect: False
Test-Path "$($t.FullName).changeset.lock"      # expect: False
```

**Pass:** both `False`. Reads journal nothing, so no lock and no sidecar exist at all.

## 2. A mutating session journals, then retires the evidence

```powershell
& $env:USERPROFILE\projects\moca\bin\moca.exe --approve -p "create out.txt containing the word hello"
Get-Content out.txt
$t2 = Get-ChildItem $sessions\*.jsonl | Sort-Object LastWriteTime | Select-Object -Last 1
Test-Path "$($t2.FullName).changeset.journal"   # expect: False (retired after the durable result)
```

**Pass:** `out.txt` exists and the journal sidecar is gone. If a journal is still there, the result never
became durable — that is a finding, not a pass.

## 3. The exclusion test — the one that matters

Hold the lock from another process, then make moca try to mutate that same session.

```powershell
$t2 = Get-ChildItem $sessions\*.jsonl | Sort-Object LastWriteTime | Select-Object -Last 1
$lock = "$($t2.FullName).changeset.lock"
$fs = [System.IO.File]::Open($lock, 'OpenOrCreate', 'ReadWrite', 'ReadWrite')
$fs.Lock(0, 1)          # LockFileEx exclusive on byte 0 — the same mechanism moca uses

# in this same window (the lock is held by this PowerShell process):
& $env:USERPROFILE\projects\moca\bin\moca.exe --approve --resume last -p "append a line to out.txt"
```

**Pass:** the tool result is a refusal that names the lock and says nothing was written. Two
shapes exist and both count — the direct-tool one, which is what a `write`/`edit`/`shell`/`mcp`
call produces:

```
edit refused: the crash journal could not record this edit before it changed anything
(…jsonl.changeset.lock: the changeset journal is owned by another moca process);
nothing was written (only one moca process can own a session's journal — close any other
moca process using this session (or resume a copy of the transcript) and retry)
```

and the codemode one, for a program's batch:

```
refused: the changeset journal could not be opened with verified exclusive ownership
(the changeset journal is owned by another moca process); the edit call was not dispatched
and nothing was written. Remedy: only one moca process can own a session's journal — …
```

and `out.txt` is **unchanged** (same line count and content as before the run).

A `…has not been read in this session; read it first` refusal before it is the ordinary freshness
rule, not a failure of this step — the run reads, retries, and then hits the journal.

```powershell
$fs.Unlock(0, 1); $fs.Close()
Remove-Item $lock -ErrorAction SilentlyContinue
```

**Fail signals:** the write lands anyway; the message says something else; moca hangs. Any of those is
the bug this check exists to find.

> If `FileStream.Lock` throws `NotSupportedException` on your PowerShell/.NET build, use a second
> `moca` process as the holder instead (start a run whose shell call sleeps, then resume the first
> session while it is running) — but the `Lock(0,1)` form is the deterministic one.

## 4. Crash mid-effect, then resume

A crash is only interesting if it lands after the effect was admitted and before its outcome was
recorded. Use a shell call that sleeps, and kill the process inside that window.

```powershell
Start-Process -FilePath "$env:USERPROFILE\projects\moca\bin\moca.exe" `
  -ArgumentList '--approve','-p','run: Start-Sleep -Seconds 120; Set-Content crash.txt done' `
  -WorkingDirectory $proj
Start-Sleep -Seconds 20
$t3 = Get-ChildItem $sessions\*.jsonl | Sort-Object LastWriteTime | Select-Object -Last 1
Get-Content "$($t3.FullName).changeset.journal"      # begin + effect_intent, and NO outcome line
Stop-Process -Name moca -Force

& $env:USERPROFILE\projects\moca\bin\moca.exe --approve --resume last -p "what happened to the previous call?"
```

**Pass, part one:** the journal before the kill contains the `begin` and the `effect_intent` and no
`effect_outcome` — the process died in the honest window.

**Pass, part two** — three separate facts, and `crash.txt` absent is **not** one of them:

- **Exactly one `shell` dispatch** for the killed call in the transcript. Resume must not dispatch it
  again; a second `tool_use` for the same command is the failure.
- **One factual receipt** saying the outcome is unknown (look for `outcome unknown` /
  `recovered an interrupted`), and the journal sidecar retired.
- **`crash.txt`'s timestamp**, read against the kill. If the file exists, its timestamp must be
  consistent with the **orphaned PowerShell child finishing** after moca died — roughly the kill plus
  the rest of the 120 s sleep. Before the containment fix the child outlived moca and wrote it, so
  that timestamp is the original dispatch's orphan finishing, not a re-run; a file written just after
  the resume would instead mean the command was dispatched a second time, which is a journal failure.
  A build with the job-object containment (§10) kills the child with moca, so absence (or a pre-kill
  timestamp) is expected there — do not fail this step for it.

If the kill lands before the intent (nothing was dispatched), the receipt must say so and must **not**
claim an effect row — "never `did not run`" is the rule.

## 5. Second live process (optional, racy)

Two `moca` processes on the same session only collide inside a mutating call, so this is timing-
dependent. If you try it: keep one process in a long shell call, resume the same session from another
window, and expect the same refusal as step 3. Step 3 is the deterministic proof; this one is a
sanity check of the real-world timing.

## 6. What to report back

Paste, verbatim, from the Windows run:

1. Step 1's two `Test-Path` results.
2. Step 2's `out.txt` content and journal `Test-Path`.
3. Step 3's **entire refusal text** and whether `out.txt` changed.
4. Step 4's journal contents before the kill, the recovered result line after the resume, and
   `crash.txt`'s timestamp — or its absence, on a build with the containment fix.
5. `PSVersionTable.PSVersion` and the `moca --version` output.

That is enough to convert "cross-built, fails closed" into "verified on a native Windows host", which is
the open item blocking the PR.

## Verified on a native Windows host

Recorded v0.8.5-37 (`v0.8.5-37-g11e98a5`), PowerShell 7, Windows 11 on
ASUSSTRIXG. Steps 1–3 passed; step 4 was still outstanding at the time of writing.

| step | result |
|---|---|
| 1 (read-only leaves no sidecar) | pass — no `.changeset.journal`, no `.changeset.lock` |
| 2 (mutating session retires its journal) | pass — `out.txt` written, sidecar gone |
| 3 (held lock refuses before dispatch) | pass — refusal quoted above, `out.txt` byte-identical |
| 4 (kill mid-effect, resume reconciles) | pass — `begin`+`effect_intent`, no outcome; retired on resume; one `outcome unknown` receipt naming the **shell call**; `crash.txt` absent |
| 4c (containment) | pass — five seconds after the kill, no process still ran the killed command |

Four defects were found and fixed by this run, none of which the Linux gate or a cross-build could see:
the transcript handle lost `GENERIC_WRITE` to `O_APPEND` so `LockFileEx` answered `ERROR_ACCESS_DENIED`
(every session failed to materialize); the writer's mandatory byte-range lock covered byte 0, so the
journal's own header read and resume's `ReadFile` were refused; a killed moca left its shell children
running, which alone kept mutating the workdir after the crash (now a job object with kill-on-close per
call); and the manual itself put `-p` before `--approve`. The receipt also named a direct shell call an
"interrupted live program" — the journal's begin record now carries the owning tool, with the old
wording kept for journals written before the field existed. `.github/workflows/ci.yml` now runs the windows-tagged lock and containment tests plus `flock` and the
PowerShell parser test on `windows-latest` — the only place those files execute, since a cross-build only
compiles them. `scripts/win-test.ps1` reproduces this procedure end to end.

The CI job deliberately runs one session test, not the package: the rest of that suite still carries
POSIX fixtures. The dispatch that found this listed them, for the follow-up shakedown: mode-bit
assertions (`TestTrustStore`, `TestSnapshotUndoEditAndCreate`), workdir roots
(`TestListPreviewsAndFilters`, `TestListAll`), a lazy writer that leaves a path record
(`TestCreateLazyLeavesNoFile`), and open handles at cleanup
(`TestCreateAppendRead`, `TestJournalPathFollowsTheMaterializedTranscript`) that Linux unlinks and
Windows refuses. None of them are lock defects; all of them are why a cross-build proves nothing.

