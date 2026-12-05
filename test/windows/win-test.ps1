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
  [string]$TestProject = (Join-Path $env:USERPROFILE "moca-locklab"),
  # A model config is required: with empty isolated dirs the binary exits
  # "no model configured" before writing a transcript, which every check below
  # would then read as a failure. Defaults to the operator's own config, which
  # is copied into this run's isolated config dir (the provider's API key is
  # still read from the environment, never from the copy).
  [string]$Config = $env:MOCA_TEST_CONFIG,
  # The config's `env:` references are resolved at startup (an unset one is exit
  # 2). This switch lets the checks run with an inert value for endpoints they
  # never touch — web search, MCP servers — instead of demanding every key.
  [switch]$AllowPlaceholders,
  # Keep this run's isolated dir (transcripts, journals, the copied config) even
  # on success. A failed run keeps it anyway: the evidence is the point.
  [switch]$KeepScratch
)

$ErrorActionPreference = "Stop"

$mocaHome = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$moca     = Join-Path $mocaHome "bin\moca.exe"

# The config this run uses: -Config, else the operator's own, captured BEFORE
# the isolated dirs replace the paths it is read from. A missing config is a
# loud stop: an isolated run with no model exits "no model configured" before it
# writes anything, which every check below would read as a broken moca.
if (-not $Config) {
  $candidates = @()
  if ($env:XDG_CONFIG_HOME) { $candidates += (Join-Path $env:XDG_CONFIG_HOME "moca\config.jsonc") }
  if ($env:APPDATA)         { $candidates += (Join-Path $env:APPDATA "moca\config.jsonc") }
  $candidates += (Join-Path $env:USERPROFILE ".config\moca\config.jsonc")
  $Config = $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
}
if (-not $Config -or -not (Test-Path $Config)) {
  throw "no model config found - pass -Config <path to a moca config.jsonc> (or set MOCA_TEST_CONFIG)"
}

# Which copy of this file is running, before anything else: a stale checkout
# looks exactly like a regression — the checks fail on a defect that was already
# fixed, using the old version's wording — and the first version of this script
# shipped without any way to tell. Bump Rev on every change; the repo commit is
# printed beside it so the file and the branch can be compared at a glance.
$script:Rev = "4"
$repoRev = try { (& git -C $mocaHome rev-parse --short HEAD 2>$null) } catch { "unknown" }
Write-Host ("win-test.ps1 rev {0} · repo {1} · config {2}" -f $script:Rev, $repoRev, $Config)
# The whole check runs against its own data and config dirs: the real ones hold
# the operator's sessions and config, and "newest transcript under the user's
# data dir" is not this script's session — a concurrent moca, or an old run with
# no journal, can otherwise make a step green (or crash it) without the run
# under test. The dir is unique per invocation, so a repeated run cannot read a
# previous run's transcript as its own. Created inside the scratch project and
# exported, so the child processes this script spawns inherit them.
#
# The config is COPIED rather than read from the profile because the redirect is
# what makes the run isolated: with XDG_CONFIG_HOME pointed here, moca reads its
# config — and its global AGENTS.md instructions — from this dir, so without the
# copy the run exits "no model configured" before writing a transcript. Only
# `env:` references travel, never key material: the provider key still comes
# from the environment.
New-Item -ItemType Directory -Force $TestProject | Out-Null
if (-not $env:MOCA_WINTEST_ISOLATED) {
  $iso = Join-Path $TestProject ("iso-{0}-{1}" -f (Get-Date -Format "yyyyMMddTHHmmss"), $PID)
  New-Item -ItemType Directory -Force (Join-Path $iso "data"), (Join-Path $iso "config\moca"), (Join-Path $iso "state") | Out-Null
  $configCopy = Join-Path $iso "config\moca\config.jsonc"
  Copy-Item -Path $Config -Destination $configCopy
  # The isolated config dir is where moca reads <config>/AGENTS.md; losing it
  # would silently change the system prompt the run under test sees.
  $globalAgents = Join-Path (Split-Path -Parent $Config) "AGENTS.md"
  if (Test-Path $globalAgents) {
    Copy-Item -Path $globalAgents -Destination (Join-Path $iso "config\moca\AGENTS.md")
  }
  # The isolated config dir is a copy, but the operator's `.env` beside the
  # original is not: that is where an `env:` reference normally resolves from,
  # and moca only reads the `.env` that sits beside ITS config dir — now the
  # copy. Load it into this process's environment instead of copying the file:
  # the secret stays in one place, and moca's shell tool already strips these
  # names from the model's environment. An existing environment variable wins,
  # exactly as moca's own dotenv loader behaves.
  # Beside the config first, then the standard config dirs: a box where the
  # config and the .env were written by different installs — or where -Config
  # points outside the profile — still finds its keys, and the path that was
  # used is printed below so a miss is visible.
  $dotenvCandidates = @()
  $configDirs = @(Split-Path -Parent $Config)
  if ($env:XDG_CONFIG_HOME) { $configDirs += (Join-Path $env:XDG_CONFIG_HOME "moca") }
  if ($env:APPDATA)         { $configDirs += (Join-Path $env:APPDATA "moca") }
  if ($env:USERPROFILE)     { $configDirs += (Join-Path $env:USERPROFILE ".config\moca") }
  foreach ($dir in $configDirs) { $dotenvCandidates += (Join-Path $dir ".env") }
  $dotenvCandidates = @($dotenvCandidates | Select-Object -Unique)
  $dotenv = $dotenvCandidates | Where-Object { Test-Path $_ } | Select-Object -First 1
  $fromDotenv = @()
  if ($dotenv) {
    foreach ($line in Get-Content $dotenv) {
      $l = $line.Trim()
      if (-not $l -or $l.StartsWith("#")) { continue }
      if ($l -match '^export\s+') { $l = $l -replace '^export\s+', '' }
      $i = $l.IndexOf("=")
      if ($i -lt 1) { continue }
      $name = $l.Substring(0, $i).Trim()
      if ($name -notmatch '^[A-Za-z_][A-Za-z0-9_]*$') { continue }
      $value = $l.Substring($i + 1).Trim()
      if ($value.Length -ge 2 -and $value[0] -eq '"' -and $value[-1] -eq '"') {
        # moca's own dotenv parser unescapes \n, \r, \t, \\ and \" inside double
        # quotes (a multi-line PEM key depends on it); a stripped-but-still-
        # escaped value would arrive corrupted, so unescape here too.
        $value = [regex]::Unescape($value.Substring(1, $value.Length - 2))
      } elseif ($value.Length -ge 2 -and $value[0] -eq "'" -and $value[-1] -eq "'") {
        $value = $value.Substring(1, $value.Length - 2)   # single quotes are literal
      }
      if (-not [Environment]::GetEnvironmentVariable($name)) {
        Set-Item -Path "env:$name" -Value $value
        $fromDotenv += $name
      }
    }
  }
  # moca resolves every `env:` reference in its config at startup and an unset
  # one is exit 2 before a transcript exists (`web.search.apiKey` is the one
  # that blocks: "EXA_API_KEY is not set"). After the .env load, a reference
  # that still does not resolve is a real configuration gap, so say exactly
  # which one instead of letting the run die mid-start — unless the operator
  # says these checks, which exercise no web or MCP endpoint, may use an inert
  # value.
  # Every reference is reported before the run: the failure this guards against
  # ("web.search.apiKey: *** is not set") is otherwise visible only as a moca
  # error after the machine has already paid for a build, with no sign of where
  # the script looked.
  $refs = @([regex]::Matches((Get-Content -Raw $configCopy), 'env:([A-Za-z_][A-Za-z0-9_]*)') |
             ForEach-Object { $_.Groups[1].Value } | Select-Object -Unique)
  $missing = @($refs | Where-Object { -not [Environment]::GetEnvironmentVariable($_) })
  foreach ($name in $refs) {
    if ($fromDotenv -contains $name) { Write-Host ("env: {0} from {1}" -f $name, $dotenv) }
    elseif ($missing -contains $name) { Write-Host ("env: {0} UNRESOLVED - searched {1}" -f $name, ($dotenvCandidates -join ", ")) }
    else { Write-Host ("env: {0} from the shell" -f $name) }
  }
  if ($missing.Count -gt 0) {
    if (-not $AllowPlaceholders) {
      throw ("the config references {0}, which neither this shell nor any of these files sets: {1}. moca resolves them at startup and exits 2 without them. Export them, add them to one of those files, or pass -AllowPlaceholders (these checks use no web or MCP endpoint)." -f ($missing -join ", "), ($dotenvCandidates -join ", "))
    }
    foreach ($name in $missing) {
      Set-Item -Path "env:$name" -Value "win-test-placeholder"
      Write-Host "note: $name is unset; -AllowPlaceholders gave it an inert value (these checks do not use it)"
    }
  }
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

# A per-run transcript oracle: snapshot the session names before an invocation
# and require exactly one new non-empty file after it. The newest transcript can
# be an older run's file (a step that wrote nothing, a repeated invocation, a
# concurrent moca), and a zero-byte file is a failed invocation, not a session.
function Get-SessionNames {
  @(Get-ChildItem (Join-Path $sessions "*.jsonl") -ErrorAction SilentlyContinue |
      ForEach-Object { $_.Name })
}

function Get-NewSession([string[]]$Before) {
  $new = @(Get-ChildItem (Join-Path $sessions "*.jsonl") -ErrorAction SilentlyContinue |
             Where-Object { $_.Length -gt 0 -and ($Before -notcontains $_.Name) })
  if ($new.Count -ne 1) {
    throw "expected exactly one new non-empty transcript, found $($new.Count) - did the moca run above fail?"
  }
  $new[0]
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
  # The build runs OUTSIDE the isolated XDG dirs. With them set, mise installs
  # its toolchain into the scratch project (a fresh Go download on every run)
  # and go writes its telemetry config there: the isolation exists for moca's
  # sessions, not for the build, and a sandboxed toolchain makes the first run
  # minutes slower and the scratch dir enormous.
  Push-Location $mocaHome
  try {
    $xdg = @{ data = $env:XDG_DATA_HOME; config = $env:XDG_CONFIG_HOME; state = $env:XDG_STATE_HOME }
    Remove-Item Env:XDG_DATA_HOME, Env:XDG_CONFIG_HOME, Env:XDG_STATE_HOME -ErrorAction SilentlyContinue
    try { mise run build } finally {
      $env:XDG_DATA_HOME = $xdg.data; $env:XDG_CONFIG_HOME = $xdg.config; $env:XDG_STATE_HOME = $xdg.state
    }
  } finally { Pop-Location }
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
  $before = Get-SessionNames
  & $moca --approve -p "read readme.md and say what it is"
  $t = Get-NewSession $before
  Write-Host "transcript: $($t.FullName)"
  Record "S1.journal" "no .changeset.journal for a read" (-not (Test-Path "$($t.FullName).changeset.journal"))
  Record "S1.lock"    "no .changeset.lock for a read"   (-not (Test-Path "$($t.FullName).changeset.lock"))
  Record "S1.dir"     "the sessions dir exists"         (Test-Path $sessions)

  ## S2 - a mutating session journals, then retires the evidence
  Write-Host "`n== S2 mutating session`n"
  $before = Get-SessionNames
  & $moca --approve -p "create out.txt containing the word hello"
  $t2 = Get-NewSession $before
  $outExists = Test-Path (Join-Path $TestProject "out.txt")
  $outText = if ($outExists) { (Get-Content (Join-Path $TestProject "out.txt") -Raw).Trim() } else { "" }
  Write-Host "out.txt: '$outText'"
  Record "S2.created" "out.txt was created with 'hello'" ($outExists -and $outText -match 'hello') $(if ($outExists) { "" } else { "missing" })
  Record "S2.retired" "its journal sidecar is retired"   (-not (Test-Path "$($t2.FullName).changeset.journal"))

  ## S3 - a lock held by another process refuses before dispatch
  Write-Host "`n== S3 a held lock refuses before dispatch`n"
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
  $resumePath = $t2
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
  $receipts = @(Select-String -Path $t3.FullName -Pattern "moca restarted before this call's result was recorded")
  $receipt = if ($receipts.Count) { $receipts[-1] } else { $null }
  if ($receipt) { Write-Host $receipt.Line }
  Record "S4b.retired"  "the journal sidecar was retired"            (-not (Test-Path $journal))
  Record "S4b.noRerun"  "crash.txt is absent (nothing re-ran)"        (-not (Test-Path (Join-Path $TestProject "crash.txt")))
  # Exactly one: Select-Object -Last 1 would hide a duplicate receipt, and one
  # factual result per unanswered use is the contract.
  Record "S4b.receipt"  "the transcript carries exactly one recovery receipt" ($receipts.Count -eq 1)
  if ($receipt) {
    $line = $receipt.Line
    # The disclaimer's own "did not run" is not a claim about this command, so
    # it cannot be excepted from the whole line: a receipt that both claimed the
    # command did not run and carried the disclaimer would pass. Split into
    # statements, drop the disclaimer statement, and check each remaining one.
    $claimsDidNotRun = $false
    $saysUnknown = $false
    foreach ($stmt in ($line -split '(?<=[.;])\s+')) {
      if ($stmt -match 'not evidence that a command did not run') { continue }
      if ($stmt -match 'did not run') { $claimsDidNotRun = $true }
      if ($stmt -match 'outcome\s+(is\s+)?unknown') { $saysUnknown = $true }
    }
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
  $code = 0
  if ($fatal) {
    Write-Host "VERDICT: FAIL - aborted: $fatal"
    $code = 1
  } elseif ($failed.Count -gt 0) {
    Write-Host ("VERDICT: FAIL - {0} of {1} checks failed: {2}" -f $failed.Count, $results.Count, (($failed | ForEach-Object { $_.Id }) -join ', '))
    $code = 1
  } else {
    Write-Host ("VERDICT: PASS - {0}/{0} checks on {1} with {2}" -f $results.Count, $env:COMPUTERNAME, (& $moca --version 2>$null))
  }

  # Scratch cleanliness, in a finally so an aborted run tidies up too. A failed
  # run keeps its dir even without -KeepScratch: the transcripts and journals are
  # the evidence, and deleting them would leave a red verdict with nothing to
  # read. Removal retries once - a straggler the containment leg missed can hold
  # a file for a moment - and never throws, because a cleanup failure must not
  # replace the verdict.
  if ($iso) {
    if ($KeepScratch -or $code -ne 0) {
      Write-Host ("kept the isolated scratch dir: {0}{1}" -f $iso, $(if ($code -ne 0 -and -not $KeepScratch) { " (a failed run keeps its evidence; delete it when done)" } else { "" }))
    } else {
      $removed = $false
      foreach ($attempt in 1..2) {
        try { Remove-Item -Recurse -Force $iso -ErrorAction Stop; $removed = $true; break } catch { Start-Sleep -Milliseconds 500 }
      }
      if ($removed) { Write-Host "removed the isolated scratch dir: $iso" }
      else { Write-Host "could not remove $iso - something still holds a file; delete it by hand" }
    }
  }
  exit $code
}
