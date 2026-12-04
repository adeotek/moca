# A manual Windows check of the changeset journal's file locking and process
# containment: it builds the branch under test, drives it against a scratch
# project, and prints a per-check result table plus a final verdict (exit 1 on
# any failure). The specification it verifies is docs/specs/codemode.md; the CI
# job for the same code is the `windows` job in .github/workflows/ci.yml.
#
# Why this exists as a script and not prose: each check below is one a Linux
# cross-build cannot make. Byte-range locks are mandatory on Windows, handles
# need access rights a cross-build never exercises, and a killed process leaves
# its children unless a job object owns them. Running this on a native host is
# the only thing that proves those, and a procedure written down once goes stale.

param(
  [string]$TestProject = (Join-Path $env:USERPROFILE "moca-locklab")
)

$ErrorActionPreference = "Stop"

$mocaHome = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$moca     = Join-Path $mocaHome "bin\moca.exe"

# The whole check runs against its own data and config dirs: the real ones hold
# the operator's sessions and config, and "newest transcript under the user's
# data dir" is not this script's session — a concurrent moca, or an old run with
# no journal, can otherwise make a step green (or crash it) without the run
# under test. Created inside the scratch project and exported, so the child
# processes this script spawns inherit them.
New-Item -ItemType Directory -Force $TestProject | Out-Null
if (-not $env:MOCA_WINTEST_ISOLATED) {
  $iso = Join-Path $TestProject "iso"
  New-Item -ItemType Directory -Force (Join-Path $iso "data"), (Join-Path $iso "config"), (Join-Path $iso "state") | Out-Null
  $env:XDG_DATA_HOME   = Join-Path $iso "data"
  $env:XDG_CONFIG_HOME = Join-Path $iso "config"
  $env:XDG_STATE_HOME  = Join-Path $iso "state"
  $env:MOCA_WINTEST_ISOLATED = "1"
}

# where sessions live (DataDir()): %XDG_DATA_HOME%\moca else %USERPROFILE%\.local\share\moca
$dataHome = if ($env:XDG_DATA_HOME) { $env:XDG_DATA_HOME } else { Join-Path $env:USERPROFILE ".local\share" }
$sessions = Join-Path $dataHome "moca\sessions"

$results = [System.Collections.Generic.List[object]]::new()
$fatal   = $null

function Record {
  param([string]$Id, [string]$What, [bool]$Ok, [string]$Detail = "")
  $results.Add([pscustomobject]@{ Id = $Id; Check = $What; Result = $(if ($Ok) { "PASS" } else { "FAIL" }) })
  Write-Host ("[{0}] {1,-6} {2}{3}" -f $(if ($Ok) { "PASS" } else { "FAIL" }), $Id, $What, $(if ($Detail) { " - $Detail" } else { "" }))
}

# The newest transcript, or a loud stop: with a $null result every Test-Path
# below would resolve "$($null).changeset.journal" in the current directory and
# report False while checking nothing at all. The transcript must be non-empty:
# a zero-byte file is a failed invocation, not a session.
function Get-LatestSession {
  $s = Get-ChildItem (Join-Path $sessions "*.jsonl") -ErrorAction SilentlyContinue |
         Where-Object { $_.Length -gt 0 } |
         Sort-Object LastWriteTime | Select-Object -Last 1
  if (-not $s) { throw "no session transcript under $sessions - did the moca run above fail?" }
  $s
}

# The record types in a changeset journal, tolerating a torn last line: a crash
# can stop mid-write, which is exactly the case S4 provokes, and the torn tail is
# the journal's job to repair, not a reason to stop the probe.
function Get-JournalTypes([string]$Path) {
  if (-not $Path -or -not (Test-Path $Path)) { return @() }
  Get-Content $Path -ErrorAction SilentlyContinue | ForEach-Object {
    try { (ConvertFrom-Json $_).type } catch { 'unparseable' }
  }
}

try {
  ## Build moca
  Push-Location $mocaHome
  try { mise run build } finally { Pop-Location }
  if ($LASTEXITCODE -ne 0) { throw "mise run build failed - the checks below would test a stale binary" }

  ## Prepare a clean scratch project: S2 must prove creation, not find a file a
  ## previous run left behind (the first version of this script passed S2 without
  ## moca writing anything).
  New-Item -ItemType Directory -Force $TestProject | Out-Null
  Set-Location $TestProject
  Remove-Item (Join-Path $TestProject "out.txt"), (Join-Path $TestProject "crash.txt") -ErrorAction SilentlyContinue
  "hello" | Set-Content readme.md

  ## S1 - a read-only session leaves no journal and takes no lock
  Write-Host "`n== S1 read-only session`n"
  & $moca --approve -p "read readme.md and say what it is"
  $t = Get-LatestSession
  Write-Host "transcript: $($t.FullName)"
  Record "S1.journal" "no .changeset.journal for a read" (-not (Test-Path "$($t.FullName).changeset.journal"))
  Record "S1.lock"    "no .changeset.lock for a read"   (-not (Test-Path "$($t.FullName).changeset.lock"))
  Record "S1.dir"     "the sessions dir exists"         (Test-Path $sessions)

  ## S2 - a mutating session journals, then retires the evidence
  Write-Host "`n== S2 mutating session`n"
  & $moca --approve -p "create out.txt containing the word hello"
  $t2 = Get-LatestSession
  $outExists = Test-Path (Join-Path $TestProject "out.txt")
  $outText = if ($outExists) { (Get-Content (Join-Path $TestProject "out.txt") -Raw).Trim() } else { "" }
  Write-Host "out.txt: '$outText'"
  Record "S2.created" "out.txt was created with 'hello'" ($outExists -and $outText -match 'hello') $(if ($outExists) { "" } else { "missing" })
  Record "S2.retired" "its journal sidecar is retired"   (-not (Test-Path "$($t2.FullName).changeset.journal"))

  ## S3 - a lock held by another process refuses before dispatch
  Write-Host "`n== S3 a held lock refuses before dispatch`n"
  $t2 = Get-LatestSession
  $lock = "$($t2.FullName).changeset.lock"
  $before = if (Test-Path (Join-Path $TestProject "out.txt")) { (Get-Content (Join-Path $TestProject "out.txt") -Raw) } else { "" }
  $fs = [System.IO.File]::Open($lock, 'OpenOrCreate', 'ReadWrite', 'ReadWrite')
  try {
    $fs.Lock(0, 1)   # LockFileEx exclusive on byte 0 - the same mechanism moca uses
    $out3 = (& $moca --approve --resume last -p "append a line to out.txt" 2>&1 | Out-String)
  } finally {
    try { $fs.Unlock(0, 1) } finally { $fs.Close() }
  }
  Remove-Item $lock -ErrorAction SilentlyContinue
  Write-Host $out3
  $after = if (Test-Path (Join-Path $TestProject "out.txt")) { (Get-Content (Join-Path $TestProject "out.txt") -Raw) } else { "" }
  Record "S3.refused"   "the call was refused by journal ownership" ($out3 -match 'changeset journal is owned by another moca process')
  Record "S3.unchanged" "out.txt is byte-identical"                ($before -eq $after)

  ## S4 - a crash inside the honest window, then reconcile
  Write-Host "`n== S4 crash mid-effect`n"
  $resumePath = Get-LatestSession
  Remove-Item (Join-Path $TestProject "crash.txt") -ErrorAction SilentlyContinue
  # The prompt is quoted for Start-Process: -ArgumentList is joined with spaces
  # without quoting, so an unquoted prompt would reach moca as several positional
  # arguments and -p would take only "run:". -PassThru gives us this process only:
  # Stop-Process -Name moca -Force would kill every moca on the machine.
  $crash = Start-Process -FilePath $moca -PassThru -WorkingDirectory $TestProject `
    -ArgumentList '--approve', '-p', ('"run: Start-Sleep -Seconds 120; Set-Content crash.txt done # moca-win-test-{0}"' -f $PID)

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
  if ($crash.HasExited) { throw "the crashing run exited by itself ($($crash.ExitCode)) - there was nothing to kill" }
  if (-not $t3 -or -not (Test-Path $journal)) {
    $crash.Kill(); [void]$crash.WaitForExit(10000)
    throw "the run wrote no journal sidecar - there was nothing to inspect or kill"
  }

  $crash.Kill()
  if (-not $crash.WaitForExit(10000)) { throw "moca was still running 10s after the kill - the resume would find the session in use" }

  # Containment: a shell call's tree must die with moca. Without a job object the
  # PowerShell child survives the kill and finishes the command minutes later -
  # which the first version of this script reported as "crash.txt exists" and read
  # as a re-run. Observe it here, while an orphan would still be alive. The match
  # is this script's own marker, never a command fragment: a bare
  # 'Start-Sleep -Seconds 120' would also find (and then kill) an unrelated
  # shell on the machine.
  $marker = "moca-win-test-$PID"
  Start-Sleep -Seconds 5
  $orphans = @(Get-CimInstance Win32_Process -Filter "Name='powershell.exe' OR Name='pwsh.exe'" -ErrorAction SilentlyContinue |
    Where-Object { $_.CommandLine -and $_.CommandLine -like "*$marker*" })
  $orphans | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
  Record "S4c.contained" "no child still runs the killed command" ($orphans.Count -eq 0) $(if ($orphans.Count) { "$($orphans.Count) orphan(s)" } else { "" })

  # Read the journal after the kill: moca can no longer write, so this is its
  # final state, and the sidecar is gone once the resume retires it.
  $types = @(Get-JournalTypes $journal)
  $intent = $types -contains 'effect_intent'
  Write-Host "journal records: $($types -join ', ')"
  Get-Content $journal | Write-Host
  Record "S4a.window" "begin + effect_intent, no effect_outcome" (($types -contains 'begin') -and $intent -and -not ($types -contains 'effect_outcome'))

  & $moca --approve --resume last -p "what happened to the previous call?"
  $receipt = Select-String -Path $t3.FullName -Pattern "moca restarted before this call's result was recorded" |
               Select-Object -Last 1
  if ($receipt) { Write-Host $receipt.Line }
  Record "S4b.retired"  "the journal sidecar was retired"            (-not (Test-Path $journal))
  Record "S4b.noRerun"  "crash.txt is absent (nothing re-ran)"        (-not (Test-Path (Join-Path $TestProject "crash.txt")))
  Record "S4b.receipt"  "the transcript carries one recovery receipt" ([bool]$receipt)
  if ($receipt) {
    $line = $receipt.Line
    # The receipt ends with a disclaimer containing 'did not run' ("an unknown
    # outcome is not evidence that a command did not run"), so the lie check
    # excepts that sentence rather than matching the phrase.
    $claimsDidNotRun = ($line -match 'did not run') -and ($line -notmatch 'not evidence that a command did not run')
    $saysUnknown = $line -match 'outcome\s+(is\s+)?unknown'
    Record "S4b.honest" "the receipt does not claim the command did not run" (-not $claimsDidNotRun)
    if ($intent) {
      Record "S4b.verdict" "an admitted effect is reported as outcome unknown" $saysUnknown
    } else {
      Record "S4b.verdict" "a begin without an intent says nothing was dispatched" ($line -match 'no effect intent')
    }
  }
}
catch {
  $fatal = $_.Exception.Message
  Write-Host "[FAIL] ABORT   $fatal" -ForegroundColor Red
}
finally {
  Set-Location $mocaHome
  Write-Host "`n== Summary =="
  $results | Format-Table -AutoSize | Out-String | Write-Host
  $failed = @($results | Where-Object { $_.Result -ne "PASS" })
  if ($fatal) {
    Write-Host "VERDICT: FAIL - aborted: $fatal"
    exit 1
  }
  if ($failed.Count -gt 0) {
    Write-Host ("VERDICT: FAIL - {0} of {1} checks failed: {2}" -f $failed.Count, $results.Count, (($failed | ForEach-Object { $_.Id }) -join ', '))
    exit 1
  }
  Write-Host ("VERDICT: PASS - {0}/{0} checks on {1} with {2}" -f $results.Count, $env:COMPUTERNAME, (& $moca --version 2>$null))
  exit 0
}
