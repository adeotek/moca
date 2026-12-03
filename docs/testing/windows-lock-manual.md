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

**Pass:** the tool result is a refusal of the shape

```
refused: the changeset journal could not be opened with verified exclusive ownership
(the changeset journal is owned by another moca process); the edit call was not dispatched
and nothing was written. Remedy: only one moca process can own a session's journal — close
any other moca process using this session (or resume a copy of the transcript) and retry
```

and `out.txt` is **unchanged** (same line count and content as before the run).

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

**Pass, part two:** after resume the transcript carries **one** factual result for that call saying the
outcome is unknown (look for `outcome unknown` / `recovered an interrupted`), the command is **not**
re-run, `crash.txt` reflects only what actually happened, and the journal sidecar is retired.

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
4. Step 4's journal contents before the kill, and the recovered result line after the resume.
5. `PSVersionTable.PSVersion` and the `moca --version` output.

That is enough to convert "cross-built, fails closed" into "verified on a native Windows host", which is
the open item blocking the PR.
