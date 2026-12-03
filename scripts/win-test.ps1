# A manual Windows check of the changeset journal's file locking, mirroring
# docs/testing/windows-lock-manual.md (steps 1-4) in the moca repo: it builds the
# branch under test, then drives it against this scratch project. Nothing here
# asserts - the "expect:" lines are for the human reading the output, which is
# why a check that looks at the wrong file must fail loudly instead of printing.

$mocaHome = "D:\projects\_oss\moca"
$moca     = Join-Path $mocaHome "bin\moca.exe"
$testProj = "D:\projects\_oss\locklab"

# where sessions live (DataDir()): %XDG_DATA_HOME%\moca else %USERPROFILE%\.local\share\moca
$dataHome = if ($env:XDG_DATA_HOME) { $env:XDG_DATA_HOME } else { Join-Path $env:USERPROFILE ".local\share" }
$sessions = Join-Path $dataHome "moca\sessions"

# The newest transcript, or a loud stop: with a $null result every Test-Path
# below would resolve "$($null).changeset.journal" in the current directory and
# report False while checking nothing at all.
function Get-LatestSession {
  $s = Get-ChildItem (Join-Path $sessions "*.jsonl") -ErrorAction SilentlyContinue |
         Sort-Object LastWriteTime | Select-Object -Last 1
  if (-not $s) { throw "no session transcript under $sessions - did the moca run above fail?" }
  $s
}

# The record types in a changeset journal, tolerating a torn last line: a crash
# can stop mid-write, which is exactly the case Test 4 provokes, and the torn
# tail is the journal's job to repair, not a reason to stop the probe.
function Get-JournalTypes([string]$Path) {
  if (-not $Path -or -not (Test-Path $Path)) { return @() }
  Get-Content $Path -ErrorAction SilentlyContinue | ForEach-Object {
    try { (ConvertFrom-Json $_).type } catch { 'unparseable' }
  }
}

## Build moca
Push-Location $mocaHome
try { mise run build } finally { Pop-Location }
if ($LASTEXITCODE -ne 0) { throw "mise run build failed - the checks below would test a stale binary" }

## Prepare test project
New-Item -ItemType Directory -Force $testProj | Out-Null
Set-Location $testProj
if (-Not(Test-Path (Join-Path $testProj "readme.md"))) {
  "hello" | Set-Content readme.md
}

## Test 1
& $moca --approve -p "read readme.md and say what it is"
$t = Get-LatestSession
$t.FullName
Write-Host "----> S1 Results (False, False, True expected):"
Test-Path "$($t.FullName).changeset.journal"   # expect: False
Test-Path "$($t.FullName).changeset.lock"      # expect: False
Test-Path $sessions                            # must be True after the first run

## Test 2
& $moca --approve -p "create out.txt containing the word hello"
$t2 = Get-LatestSession
Write-Host "----> S2 Results (out.txt says hello, journal False expected):"
if (Test-Path out.txt) { Get-Content out.txt } else { Write-Host "MISSING: out.txt was never created" }
Test-Path "$($t2.FullName).changeset.journal"   # expect: False (retired after the durable result)

## Test 3
$t2 = Get-LatestSession
$lock = "$($t2.FullName).changeset.lock"
$before = @(if (Test-Path out.txt) { Get-Content out.txt })
$fs = [System.IO.File]::Open($lock, 'OpenOrCreate', 'ReadWrite', 'ReadWrite')
try {
  $fs.Lock(0, 1)        # LockFileEx exclusive on byte 0 - the same mechanism moca uses

  # in this same window (the lock is held by this PowerShell process):
  & $moca --approve --resume last -p "append a line to out.txt"
} finally {
  try { $fs.Unlock(0, 1) } finally { $fs.Close() }
}
Remove-Item $lock -ErrorAction SilentlyContinue

Write-Host "----> S3 Results (refusal text above, out.txt unchanged):"
$after = @(if (Test-Path out.txt) { Get-Content out.txt })
$after
if (Compare-Object $before $after) {
  Write-Host "FAIL: out.txt changed while the lock was held"
} else {
  Write-Host "out.txt unchanged"
}

## Test 4 - a crash is only interesting inside the honest window: after the
## effect was admitted and before its outcome was recorded.
$resumePath = Get-LatestSession
Remove-Item (Join-Path $testProj "crash.txt") -ErrorAction SilentlyContinue
# The prompt is quoted for Start-Process: -ArgumentList is joined with spaces
# without quoting, so an unquoted prompt would reach moca as several positional
# arguments and -p would take only "run:". -PassThru gives us this process only:
# Stop-Process -Name moca -Force would kill every moca on the machine.
$crash = Start-Process -FilePath $moca -PassThru -WorkingDirectory $testProj `
  -ArgumentList '--approve', '-p', '"run: Start-Sleep -Seconds 120; Set-Content crash.txt done"'

# Poll rather than sleep blind: the kill has to land after an effect was
# admitted, and the journal is the only proof of where the process is.
$t3 = $null
$deadline = (Get-Date).AddSeconds(90)
while ((Get-Date) -lt $deadline -and -not $crash.HasExited) {
  $t3 = Get-ChildItem (Join-Path $sessions "*.jsonl") -ErrorAction SilentlyContinue |
          Where-Object FullName -ne $resumePath.FullName |
          Sort-Object LastWriteTime | Select-Object -Last 1
  $journal = if ($t3) { "$($t3.FullName).changeset.journal" } else { $null }
  $types = @(Get-JournalTypes $journal)
  if ($types -contains 'effect_intent') { break }
  Start-Sleep -Milliseconds 500
}
if ($crash.HasExited) {
  throw "the crashing run exited by itself ($($crash.ExitCode)) - there was nothing to kill"
}
if (-not $t3 -or -not (Test-Path $journal)) {
  $crash.Kill(); [void]$crash.WaitForExit(10000)
  throw "the run wrote no journal sidecar - there was nothing to inspect or kill"
}

$crash.Kill()
if (-not $crash.WaitForExit(10000)) {
  throw "moca was still running 10s after the kill - the resume would find the session in use"
}

# Containment (the fix this script's first run demanded): a shell call's tree must
# die with moca. Without a job object the PowerShell child survives the kill and
# finishes the command minutes later - which is what S4b reported as "crash.txt
# exists". Observe it here, while an orphan would still be alive, instead of
# inferring it from a file that may appear long after the check has moved on.
Start-Sleep -Seconds 5
$orphans = @(Get-CimInstance Win32_Process -Filter "Name='powershell.exe' OR Name='pwsh.exe'" -ErrorAction SilentlyContinue |
  Where-Object { $_.CommandLine -and $_.CommandLine -match 'Start-Sleep -Seconds 120' })
Write-Host "----> S4c Containment (no process still running the killed command):"
if ($orphans.Count -gt 0) {
  Write-Host "FAIL: $($orphans.Count) child process(es) outlived moca - containment is not working"
  $orphans | ForEach-Object { Write-Host ("  pid " + $_.ProcessId) }
  $orphans | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
} else {
  Write-Host "no orphan: the shell tree died with moca"
}

# Read the journal after the kill: moca can no longer write, so this is its final
# state, and the sidecar is gone once the resume retires it.
$types = @(Get-JournalTypes $journal)
$intent = $types -contains 'effect_intent'
Write-Host "----> S4a Journal before the resume (begin + effect_intent, no effect_outcome):"
Get-Content $journal
Write-Host "  record types: $($types -join ', ')"
if ($types -contains 'effect_outcome') {
  Write-Host "FAIL: an outcome was already recorded - the kill landed outside the honest window"
}
if (-not $intent) {
  Write-Host "  the kill landed before dispatch: the receipt must say no effect intent, and must claim no effect row"
}

& $moca --approve --resume last -p "what happened to the previous call?"
Write-Host "----> S4b Results (journal retired, one factual receipt, crash.txt absent):"
Test-Path $journal                                    # expect: False (retired after the durable result)
Test-Path (Join-Path $testProj "crash.txt")           # expect: False (the command was never re-run)
# Every recovery receipt - file batch or live program, with or without an effect -
# opens with this sentence, so it identifies the entry without presuming its verdict.
$receipt = Select-String -Path $t3.FullName -Pattern "moca restarted before this call's result was recorded" |
             Select-Object -Last 1
$receipt

# "never did not run": an unknown outcome may have run, and a begin with no
# intent proves nothing was dispatched. Neither may be reported as "did not run".
if (Test-Path $journal) {
  Write-Host "FAIL: the journal sidecar is still there - the recovery result was never retired"
}
if (Test-Path (Join-Path $testProj "crash.txt")) {
  Write-Host "FAIL: crash.txt exists - either the command was re-run, or its child outlived moca (see S4c)"
}
if (-not $receipt) {
  Write-Host "FAIL: the resumed transcript in $($t3.FullName) carries no recovery receipt"
} elseif ($receipt.Line -match 'did not run' -and
          $receipt.Line -notmatch 'not evidence that a command did not run') {
  # The receipt ends with a disclaimer containing 'did not run' ('an unknown
  # outcome is not evidence that a command did not run'), so the plain substring
  # match fired on a correct receipt - twice, in two different checks.
  Write-Host "FAIL: the receipt claims the command did not run"
} elseif ($intent -and $receipt.Line -notmatch 'outcome\s+(is\s+)?unknown') {
  # The receipt renders the verdict in prose ('the outcome is unknown - it may
  # have run'), so a literal 'outcome unknown' match failed on a correct receipt.
  Write-Host "FAIL: an effect was admitted but the receipt does not say its outcome is unknown"
} elseif (-not $intent -and $receipt.Line -notmatch 'no effect intent') {
  Write-Host "FAIL: the receipt does not say that nothing was dispatched"
} else {
  Write-Host "receipt is honest"
}
