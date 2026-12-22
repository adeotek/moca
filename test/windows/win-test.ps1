# A manual Windows check of the changeset journal's file locking and process
# containment: it builds the branch under test, drives it against a scratch
# project, and prints a per-check result table plus a final verdict (exit 1 on
# any failure). The specification it verifies is docs/specs/SPECS.md §4/§10; the CI
# job for the same code is the `windows` job in .github/workflows/ci.yml.
#
# Why this exists as a script and not prose: each check below is one a Linux
# cross-build cannot make. Byte-range locks are mandatory on Windows, handles
# need access rights a cross-build never exercises, and a killed process leaves
# its children unless a job object owns them. Running this on a native host is
# the only thing that proves those, and a procedure written down once goes stale.

param(
  [string]$TestProject = (Join-Path $(if ($env:USERPROFILE) { $env:USERPROFILE } else { $HOME }) "moca-locklab"),
  # The binary under test. Defaults to the Windows build; overriding it lets the
  # harness itself be smoke-run off Windows (the job, CIM and job-object checks
  # still need a native host — this only proves the wiring).
  [string]$Moca = "",
  # Passed through as moca's own --config flag (dev/test): the run reads that
  # file where it lies, never a copy. Unset means moca resolves its own config
  # exactly as an interactive run does, so the model, auth.json and the .env
  # that `env:` references resolve from all come from the profile.
  [string]$Config = $env:MOCA_TEST_CONFIG,
  # Keep this run's isolated dir (transcripts, journals) even on success. A
  # failed run keeps it anyway: the evidence is the point.
  [switch]$KeepScratch
)

$ErrorActionPreference = "Stop"

$mocaHome = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$moca     = if ($Moca) { $Moca } else { Join-Path $mocaHome "bin\moca.exe" }

# No config discovery: moca resolves its own config (and the .env beside it)
# exactly as an interactive run does, which is the point — a guessed path is how
# an earlier version ended up handing moca a file with no model in it. -Config
# exists only to point the run at a different file explicitly.
if ($Config -and -not (Test-Path $Config)) {
  throw "the -Config file does not exist: $Config"
}

# Which copy of this file is running, before anything else: a stale checkout
# looks exactly like a regression — the checks fail on a defect that was already
# fixed, using the old version's wording — and the first version of this script
# shipped without any way to tell. Bump Rev on every change; the repo commit is
# printed beside it so the file and the branch can be compared at a glance.
$script:Rev = "17"
$repoRev = try { (& git -C $mocaHome rev-parse --short HEAD 2>$null) } catch { "unknown" }
$configNote = if ($Config) { $Config } else { "moca's own" }
Write-Host ("win-test.ps1 rev {0} · repo {1} · config {2}" -f $script:Rev, $repoRev, $configNote)
# This script runs in the CALLER's process, so every $env: write outlives it.
# An earlier revision both redirected XDG_CONFIG_HOME and used
# MOCA_WINTEST_ISOLATED as a "someone above me already isolated" guard: the two
# together leaked out of a console, so every later run saw the guard set and
# read a config dir that had already been deleted with the scratch tree -
# "no model configured", naming a path from an hour earlier. Nothing here is
# allowed to rely on inherited state, and everything is put back in the finally.
$savedXdg = @{ data = $env:XDG_DATA_HOME; config = $env:XDG_CONFIG_HOME; state = $env:XDG_STATE_HOME }
# Put an XDG triple in place: a null value means "unset", anything else is set.
# Used for the caller's values and for this run's isolated ones, so the restore
# source is never implicit.
function Set-XdgEnv([hashtable]$Values) {
  foreach ($name in @("XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME")) {
    $key = ($name -replace '^XDG_', '' -replace '_HOME$', '').ToLower()
    if ($null -eq $Values[$key]) { Remove-Item ("Env:" + $name) -ErrorAction SilentlyContinue }
    else { Set-Item -Path ("Env:" + $name) -Value $Values[$key] }
  }
}
$isoPattern = '[\\/]iso-\d{8}T\d{6}-\d+([\\/]|$)'
foreach ($name in @("XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME")) {
  $value = [Environment]::GetEnvironmentVariable($name)
  if ($value -and $value -match $isoPattern) {
    Write-Host ("note: dropping {0} left behind by an earlier run: {1}" -f $name, $value)
    Remove-Item ("Env:" + $name) -ErrorAction SilentlyContinue
    $savedXdg[($name -replace '^XDG_', '' -replace '_HOME$', '').ToLower()] = $null
  }
}
# Only this script ever set it, so a value here is always a leftover.
Remove-Item Env:MOCA_WINTEST_ISOLATED -ErrorAction SilentlyContinue
# Turn mise's shell hook off for this process, for the whole run. `mise activate
# pwsh` defines a `mise` function (that is why `(Get-Command mise).Source` is
# empty) and a chpwd handler; both run `mise hook-env` - after every mise call
# and on every Set-Location - and hook-env is the only mise path that *warns*
# about an untrusted config: it skips one instead of failing (explicit commands)
# or trusting it (task-running commands). The hook exists to refresh an
# interactive shell's environment and a script has nothing to refresh it with;
# `_mise_hook` is a no-op unless MISE_SHELL is pwsh. Measured on the native host:
# with it on, one run printed a warning per mise call plus one per Push-Location/
# Pop-Location, all naming a config `mise trust --show` called trusted.
$savedMiseShell = $env:MISE_SHELL
Remove-Item Env:MISE_SHELL -ErrorAction SilentlyContinue

# The checks need moca's SESSIONS to belong to this run, and nothing else.
# Redirecting the data and state dirs does that: transcripts and the journals
# beside them land here, so a concurrent moca or an older run cannot satisfy a
# check (the first version read "newest transcript under the user's data dir",
# which was often not this run's at all). The dir is unique per invocation, so
# a repeated run cannot read a previous run's transcript as its own, and it is
# exported so the child processes this script spawns inherit it.
#
# The CONFIG dir is deliberately left alone. It is where moca reads the model,
# the credential store (auth.json), the `.env` that `env:` references resolve
# from and the global AGENTS.md. An earlier version redirected it and copied a
# config in so the run would "own" its settings — which made the run read
# whichever file the copy came from, and failed as "no model configured" (or
# with no auth.json, or with an env reference nothing could resolve) for
# reasons that have nothing to do with these checks.
New-Item -ItemType Directory -Force $TestProject | Out-Null
# The scratch tree lives OUTSIDE the workdir. Inside it, the model can see the
# run's own transcripts and data dirs — in the first full Windows run it read
# them, quoted the recovery receipt back into the transcript, and spent tokens
# reasoning about directories that are test scaffolding, not project content.
$isoRoot = Join-Path ([IO.Path]::GetTempPath()) "moca-win-test"
New-Item -ItemType Directory -Force $isoRoot | Out-Null
$iso = Join-Path $isoRoot ("iso-{0}-{1}" -f (Get-Date -Format "yyyyMMddTHHmmss"), $PID)
New-Item -ItemType Directory -Force (Join-Path $iso "data"), (Join-Path $iso "state") | Out-Null
$env:XDG_DATA_HOME  = Join-Path $iso "data"
$env:XDG_STATE_HOME = Join-Path $iso "state"

# -Config is moca's own --config flag, passed through: the file is read where it
# lies, never copied, so the model and credentials are what moca resolves for a
# normal run. Unset means moca picks its config itself.
$configArgs = if ($Config) { @("--config", $Config) } else { @() }

# S3's scripted provider: a local openai-completions server that answers with a
# fixed read → edit → answer sequence (test/windows/scripted-provider.ps1). It
# exists so that the lock check measures the engine instead of the model — see
# the S3 comment below for the measurement that motivated it.
$scriptedProvider = $null
$fullProvider = $null
$scriptedConfig = Join-Path $iso "scripted.jsonc"
function Start-ScriptedProvider {
  param([string]$Scenario = "s3", [string]$Command = "")
  $probe = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
  $probe.Start(); $port = $probe.LocalEndpoint.Port; $probe.Stop()
  # UTF8 without a BOM: a BOM would make moca's strict config decode fail.
  [IO.File]::WriteAllText($scriptedConfig, @"
{
  "model": "scripted/scripted",
  "providers": {
    "scripted": {
      "baseUrl": "http://127.0.0.1:$port/v1",
      "protocol": "openai-completions",
      "auth": "api_key",
      "apiKey": "env:MOCA_WINTEST_SCRIPTED_KEY",
      "models": { "scripted": { "contextWindow": 131072 } }
    }
  }
}
"@)
  $env:MOCA_WINTEST_SCRIPTED_KEY = "scripted"
  $exe = (Get-Process -Id $PID).Path
  $spArgs = @{
    FilePath     = $exe
    PassThru     = $true
    ArgumentList = @("-NoProfile", "-File", (Join-Path $PSScriptRoot "scripted-provider.ps1"), "-Port", "$port", "-Scenario", $Scenario) +
                   $(if ($Command) { @("-CommandB64", [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($Command))) } else { @() })
  }
  # -WindowStyle is Windows-only; the harness still smoke-runs elsewhere.
  if ($env:OS -eq "Windows_NT") { $spArgs["WindowStyle"] = "Hidden" }
  $p = Start-Process @spArgs
  # Readiness is a real connection, not a sleep: the first request arrives
  # immediately and would otherwise race the listener.
  $deadline = (Get-Date).AddSeconds(20)
  while ((Get-Date) -lt $deadline) {
    $c = New-Object System.Net.Sockets.TcpClient
    try { $c.Connect("127.0.0.1", $port); $c.Close(); return $p } catch { $c.Close(); Start-Sleep -Milliseconds 200 }
  }
  Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
  throw "the scripted provider did not start on 127.0.0.1:$port"
}

# where sessions live (DataDir()): %XDG_DATA_HOME%\moca else %USERPROFILE%\.local\share\moca
$dataHome = if ($env:XDG_DATA_HOME) { $env:XDG_DATA_HOME } else { Join-Path $env:USERPROFILE ".local\share" }
$sessions = Join-Path $dataHome "moca\sessions"

$results = [System.Collections.Generic.List[object]]::new()
$fatal   = $null

function Record {
  param([string]$Id, [string]$What, [bool]$Ok, [string]$Detail = "", [switch]$Skip)
  if ($Skip) {
    $results.Add([pscustomobject]@{ Id = $Id; Check = $What; Result = "SKIP" })
    Write-Host ("[SKIP] {0,-6} {1}{2}" -f $Id, $What, $(if ($Detail) { " - $Detail" } else { "" }))
    return
  }
  $results.Add([pscustomobject]@{ Id = $Id; Check = $What; Result = $(if ($Ok) { "PASS" } else { "FAIL" }) })
  Write-Host ("[{0}] {1,-6} {2}{3}" -f $(if ($Ok) { "PASS" } else { "FAIL" }), $Id, $What, $(if ($Detail) { " - $Detail" } else { "" }))
}

# File identity for the byte-identity checks: a hash over the raw bytes, never a
# decoded string. PowerShell's -eq is case-insensitive, so comparing file text
# with it accepted `hello` before `HELLO` after.
function Get-FileSHA256([string]$Path) {
  if (-not (Test-Path -LiteralPath $Path)) { return "<absent>" }
  (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash
}

# One transcript's parsed rows: every check below reads structure, not text.
function Get-TranscriptRows([string]$Path) {
  @(Get-Content -LiteralPath $Path -ErrorAction SilentlyContinue | ForEach-Object {
      try { $_ | ConvertFrom-Json } catch { $null }
    }) | Where-Object { $_ }
}

# The call ids of one tool's uses whose input matches a predicate.
function Get-ToolUseIds($Rows, [string]$Name, [scriptblock]$Match) {
  @($Rows | Where-Object {
      $_.type -eq 'tool_use' -and $_.toolUse -and $_.toolUse.call -and
      $_.toolUse.call.name -eq $Name -and (& $Match $_.toolUse.call.input)
    } | ForEach-Object { $_.toolUse.call.id })
}

# The successful results answering those call ids.
function Get-OkResults($Rows, [string[]]$Ids) {
  @($Rows | Where-Object {
      $_.type -eq 'tool_result' -and $_.toolResult -and ($Ids -contains $_.toolResult.callId) -and -not $_.toolResult.isError
    })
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
    if (-not (Get-Command mise -ErrorAction SilentlyContinue)) {
      # The Makefile falls back to `go` when mise is absent; this harness used
      # to hard-require mise and abort a perfectly buildable checkout.
      Write-Host "[build] mise is not installed; building bin/$(Split-Path -Leaf $moca) with go directly"
      Set-XdgEnv $savedXdg
      $version = try { ((& git describe --tags --always --dirty 2>$null) | Select-Object -First 1) } catch { "dev" }
      & go build -trimpath -ldflags "-s -w -X github.com/adeotek/moca/internal/config.Version=$version" -o $moca ./cmd/moca
      if ($LASTEXITCODE -ne 0) { throw "go build failed - the checks below would test a stale binary" }
    } else {
      # The build runs OUTSIDE the isolated XDG dirs, with the CALLER's values -
      # not with all three unset. "Unset" is not "the operator's": mise keeps its
      # trust store under the state dir ($XDG_STATE_HOME/mise, else
      # ~/.local/state/mise), so dropping a variable the caller had points mise at
      # a different store. Measured on Windows: `mise trust --show` in the
      # operator's shell said "trusted" while the build printed "mise.toml is not
      # trusted" for every mise invocation and silently skipped the config's
      # [settings] - the two processes were reading different trust stores.
      $isoXdg = @{ data = $env:XDG_DATA_HOME; config = $env:XDG_CONFIG_HOME; state = $env:XDG_STATE_HOME }
      Set-XdgEnv $savedXdg
      # Refresh the trust record: `trust --show` lists records, while the load-time
      # check decides whether the config's [settings] apply, and an untrusted config
      # silently drops them. Idempotent when the record is current, a refresh when
      # it is not. (The shell hook that prints the warning is already off - see the
      # top of the script - so nothing here re-triggers it.)
      $trustOut = try { (& mise trust 2>&1 | Out-String).Trim() } catch { "$_" }
      if ($LASTEXITCODE -ne 0) {
        Write-Host "[build] mise trust exited $LASTEXITCODE - continuing; the build may run without the config's [settings]: $trustOut"
      } elseif ($trustOut -and $trustOut -notmatch 'No untrusted config') {
        Write-Host ("[build] {0}" -f ($trustOut -replace "`r?`n", " | "))
      }
      # Then say what mise sees, so a recurrence is explained rather than guessed:
      # the binary (a profile function prints an empty path) and trust --show's
      # verdict for this directory.
      $miseExe = (Get-Command mise -ErrorAction SilentlyContinue).Source
      $miseVer = try { (& mise --version 2>$null | Select-Object -First 1) } catch { "unknown" }
      $trustShow = try { ((& mise trust --show 2>&1) -join " ").Trim() } catch { "unknown" }
      Write-Host ("[build] {0} at {1}`n[build] trust: {2}" -f $miseVer, $miseExe, $trustShow)
      try { mise run build } finally { Set-XdgEnv $isoXdg }
      if ($LASTEXITCODE -ne 0) { throw "mise run build failed - the checks below would test a stale binary" }
    }
  } finally { Pop-Location }

  ## Prepare a clean scratch project: S2 must prove creation, not find a file a
  ## previous run left behind (the first version of this script passed S2 without
  ## moca writing anything).
  New-Item -ItemType Directory -Force $TestProject | Out-Null
  Set-Location $TestProject
  Remove-Item (Join-Path $TestProject "out.txt"), (Join-Path $TestProject "crash.txt") -ErrorAction SilentlyContinue
  "hello" | Set-Content readme.md

  ## S1 - a read-only session leaves no journal and takes no lock.
  ## S2 - a mutating session journals, then retires the evidence.
  ## Both run against the scripted provider's `full` chain (read, answer, write,
  ## answer): one deterministic model serves the two separate sessions in order.
  ## With a live model S2's exact output was model judgement, and S3's scripted
  ## edit (old_string "hello") then failed when the model wrote "Hello" — a
  ## failure of the harness's coupling, not of the journal it claims to measure.
  $fullProvider = Start-ScriptedProvider -Scenario full
  $fullArgs = @("--config", $scriptedConfig, "--model", "scripted/scripted")
  Write-Host "`n== S1 read-only session`n"
  $before = Get-SessionNames
  & $moca @fullArgs --approve -p "read readme.md and say what it is"
  $t = Get-NewSession $before
  Write-Host "transcript: $($t.FullName)"
  $s1Rows = Get-TranscriptRows $t.FullName
  $readIds = Get-ToolUseIds $s1Rows 'read' { param($i) $i.path -eq 'readme.md' }
  $readOk = Get-OkResults $s1Rows $readIds
  Record "S1.read"    "the run performed the read, not just a transcript" ($readIds.Count -ge 1 -and $readOk.Count -ge 1)
  Record "S1.journal" "no .changeset.journal for a read" (-not (Test-Path "$($t.FullName).changeset.journal"))
  Record "S1.lock"    "no .changeset.lock for a read"   (-not (Test-Path "$($t.FullName).changeset.lock"))
  Record "S1.dir"     "the sessions dir exists"         (Test-Path $sessions)

  Write-Host "`n== S2 mutating session`n"
  $before = Get-SessionNames
  & $moca @fullArgs --approve -p "create out.txt containing the word hello"
  $t2 = Get-NewSession $before
  $outExists = Test-Path (Join-Path $TestProject "out.txt")
  $outText = if ($outExists) { (Get-Content (Join-Path $TestProject "out.txt") -Raw).Trim() } else { "" }
  Write-Host "out.txt: '$outText'"
  $s2Rows = Get-TranscriptRows $t2.FullName
  $writeIds = Get-ToolUseIds $s2Rows 'write' { param($i) $i.path -eq 'out.txt' }
  $writeOk = Get-OkResults $s2Rows $writeIds
  Record "S2.created" "out.txt was created with 'hello'" ($outExists -and $outText -ceq 'hello' -and $writeOk.Count -ge 1) $(if (-not $outExists) { "missing" } else { "" })
  # A retired sidecar is only evidence of retirement when the write that owns it
  # is confirmed: an earlier version passed when no journal was ever created.
  Record "S2.retired" "the confirmed write's journal sidecar is retired" ((-not (Test-Path "$($t2.FullName).changeset.journal")) -and $writeOk.Count -ge 1)
  if ($fullProvider) { Stop-Process -Id $fullProvider.Id -Force -ErrorAction SilentlyContinue; $fullProvider = $null }

  ## S3 - a lock held by another process refuses before dispatch
  Write-Host "`n== S3 a held lock refuses before dispatch`n"
  # This step asks for a specific three-call sequence (read, edit, answer),
  # which is engine behaviour, not model judgement — so it runs against a
  # scripted provider. With a live model the same steps measured 30k-180k
  # prompt tokens (the model retries a refusal that cannot succeed and then
  # writes an essay about it), and the check's outcome depended on it deciding
  # to edit at all. Scripted: one request per step, no tokens, no variance.
  $scriptedProvider = Start-ScriptedProvider
  $scriptedArgs = @("--config", $scriptedConfig, "--model", "scripted/scripted")
  $lock = "$($t2.FullName).changeset.lock"
  $before = Get-FileSHA256 (Join-Path $TestProject "out.txt")
  $fs = [System.IO.File]::Open($lock, 'OpenOrCreate', 'ReadWrite', 'ReadWrite')
  try {
    $fs.Lock(0, 1)   # LockFileEx exclusive on byte 0 - the same mechanism moca uses
    $out3 = (& $moca @scriptedArgs --approve --resume last -p "append a line to out.txt" 2>&1 | Out-String)
  } finally {
    try { $fs.Unlock(0, 1) } finally { $fs.Close() }
    if ($scriptedProvider) { Stop-Process -Id $scriptedProvider.Id -Force -ErrorAction SilentlyContinue; $scriptedProvider = $null }
  }
  Remove-Item $lock -ErrorAction SilentlyContinue
  Write-Host $out3
  $after = Get-FileSHA256 (Join-Path $TestProject "out.txt")
  Record "S3.refused"   "the call was refused by journal ownership" ($out3 -match 'changeset journal is owned by another moca process')
  # A SHA-256 over the bytes, compared case-sensitively: decoded text with -eq
  # is case-insensitive and accepted `hello` before `HELLO`.
  Record "S3.unchanged" "out.txt is byte-identical"                ($before -ceq $after)

  ## S4 - a crash inside the honest window, then reconcile
  Write-Host "`n== S4 crash mid-effect`n"
  $resumePath = $t2
  Remove-Item (Join-Path $TestProject "crash.txt") -ErrorAction SilentlyContinue
  # Scripted, like S3 and for the same reason: whether a live model agrees to
  # run a two-minute Start-Sleep is its judgement, and a run that declines ends
  # with "the crashing run exited by itself (0) - there was nothing to kill" —
  # a fact about the model, not about moca. The provider emits exactly one
  # shell call, so the kill always lands after an admitted effect.
  # -PassThru gives us this process only: Stop-Process -Name moca -Force would
  # kill every moca on the machine. The -p prompt is quoted because
  # -ArgumentList is joined with spaces without quoting.
  # The command has to be one this host's shell runs: the harness also smoke-runs
  # off Windows for the wiring, and a bash host would fail `Start-Sleep` instantly
  # (no window to crash inside).
  $crashCmd = if ($IsWindows -or $env:OS -eq "Windows_NT") {
    'Start-Sleep -Seconds 120; Set-Content crash.txt done # moca-win-test-{0}' -f $PID
  } else {
    'sleep 120; echo done > crash.txt # moca-win-test-{0}' -f $PID
  }
  $crashProvider = Start-ScriptedProvider -Scenario crash -Command $crashCmd
  $crashArgs = @("--config", $scriptedConfig, "--model", "scripted/scripted")
  # -ArgumentList joins with spaces without quoting, so every path that can hold
  # one is quoted in the Start-Process copy only. A quoted element in the direct
  # invocation's array would reach moca with literal quote characters.
  $crashLaunch = @("--config", "`"$scriptedConfig`"", "--model", "scripted/scripted")
  # --mode yolo is the run's permission mode: the crash window is what this leg
  # tests, and a risk classifier deciding whether `sleep`/`Start-Sleep` may run
  # would put a second judgement between the script and the journal. --approve
  # (project trust) is a different thing and stays.
  $crash = Start-Process -FilePath $moca -PassThru -WorkingDirectory $TestProject `
    -ArgumentList ($crashLaunch + @('--mode', 'yolo', '--approve', '-p', '"write crash.txt when the wait ends"'))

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

  # Containment: a shell call's tree must die with moca. Without a job object the
  # PowerShell child survives the kill and finishes the command minutes later -
  # which the first version of this script reported as "crash.txt exists" and read
  # as a re-run. The match is this script's own marker, never a command fragment:
  # a bare 'Start-Sleep -Seconds 120' would also find (and then kill) an
  # unrelated shell on the machine. Observe the marked child BEFORE the kill as
  # a positive control: an empty list after the kill proves containment only if
  # this same query could see the child while it was alive.
  $marker = "moca-win-test-$PID"
  $isWinHost = [bool]($IsWindows -or $env:OS -eq "Windows_NT")
  $haveCim = [bool](Get-Command Get-CimInstance -ErrorAction SilentlyContinue)
  if (-not $isWinHost) {
    Record "S4c.observer" "the marked child is visible before the kill" $false -Skip "not a native Windows host: not evaluated"
  } elseif (-not $haveCim) {
    Record "S4c.observer" "the marked child is visible before the kill" $false "Get-CimInstance is unavailable"
  } else {
    try {
      $seen = @(Get-CimInstance Win32_Process -Filter "Name='powershell.exe' OR Name='pwsh.exe'" -ErrorAction Stop |
        Where-Object { $_.CommandLine -and $_.CommandLine -like "*$marker*" })
      Record "S4c.observer" "the marked child is visible before the kill" ($seen.Count -ge 1) $(if (-not $seen.Count) { "the observer found no marked process" } else { "" })
    } catch {
      Record "S4c.observer" "the marked child is visible before the kill" $false "the CIM query failed: $_"
    }
  }

  $crash.Kill()
  if (-not $crash.WaitForExit(10000)) { throw "moca was still running 10s after the kill - the resume would find the session in use" }

  Start-Sleep -Seconds 5
  $orphans = @()
  if (-not $isWinHost) {
    # Off Windows this leg proves nothing and the harness is a wiring smoke, not
    # a containment proof (said so in the header). Keep it out of the count.
    Record "S4c.contained" "no child still runs the killed command" $false -Skip "not a native Windows host: not evaluated"
  } elseif (-not $haveCim) {
    Record "S4c.contained" "no child still runs the killed command" $false "Get-CimInstance is unavailable - containment was not observed"
  } else {
    $queryOK = $true
    try {
      $orphans = @(Get-CimInstance Win32_Process -Filter "Name='powershell.exe' OR Name='pwsh.exe'" -ErrorAction Stop |
        Where-Object { $_.CommandLine -and $_.CommandLine -like "*$marker*" })
    } catch {
      $queryOK = $false
    }
    $orphans | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
    if (-not $queryOK) {
      Record "S4c.contained" "no child still runs the killed command" $false "the CIM query failed - absence was not observed"
    } else {
      Record "S4c.contained" "no child still runs the killed command" ($orphans.Count -eq 0) $(if ($orphans.Count) { "$($orphans.Count) orphan(s)" } else { "" })
    }
  }

  # Read the journal after the kill: moca can no longer write, so this is its
  # final state, and the sidecar is gone once the resume retires it.
  $types = @(Get-JournalTypes $journal)
  $intent = $types -contains 'effect_intent'
  Write-Host "journal records: $($types -join ', ')"
  Get-Content $journal | Write-Host
  Record "S4a.window" "begin + effect_intent, no effect_outcome" (($types -contains 'begin') -and $intent -and -not ($types -contains 'effect_outcome'))

  & $moca @crashArgs --approve --resume last -p "what happened to the previous call?"
  if ($crashProvider) { Stop-Process -Id $crashProvider.Id -Force -ErrorAction SilentlyContinue; $crashProvider = $null }
  # Count receipts as structured entries, not text matches. The transcript is a
  # file the model can read, and in the first full Windows run it did: the
  # receipt sentence came back a second time inside that read's tool result, so
  # Select-String saw two and the check failed on a transcript that was correct.
  # A receipt is a tool_result whose content BEGINS with the sentence moca
  # writes; a quoted copy never does, because it starts mid-line with the file's
  # own numbering.
  $receiptText = "moca restarted before this call's result was recorded"
  $receipts = @(Get-Content $t3.FullName | ForEach-Object {
      $entry = try { $_ | ConvertFrom-Json } catch { $null }
      if ($entry -and $entry.type -eq 'tool_result' -and $entry.toolResult -and
          $entry.toolResult.content -and
          $entry.toolResult.content.TrimStart().StartsWith($receiptText)) { $entry }
    })
  $receipt = if ($receipts.Count) { $receipts[-1] } else { $null }
  if ($receipt) { Write-Host $receipt.toolResult.content }
  Record "S4b.retired"  "the journal sidecar was retired"            (-not (Test-Path $journal))
  Record "S4b.noRerun"  "crash.txt is absent (nothing re-ran)"        (-not (Test-Path (Join-Path $TestProject "crash.txt")))
  # Exactly one: a duplicate receipt must not be hidden behind "take the last",
  # and one factual result per unanswered use is the contract.
  Record "S4b.receipt"  "the transcript carries exactly one recovery receipt" ($receipts.Count -eq 1)
  if ($receipt) {
    $line = $receipt.toolResult.content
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
  $failed = @($results | Where-Object { $_.Result -eq "FAIL" })
  $passed = @($results | Where-Object { $_.Result -eq "PASS" })
  $skipped = @($results | Where-Object { $_.Result -eq "SKIP" })
  $code = 0
  if ($fatal) {
    Write-Host "VERDICT: FAIL - aborted: $fatal"
    $code = 1
  } elseif ($failed.Count -gt 0) {
    $total = $passed.Count + $failed.Count
    Write-Host ("VERDICT: FAIL - {0} of {1} checks failed: {2}" -f $failed.Count, $total, (($failed | ForEach-Object { $_.Id }) -join ', '))
    $code = 1
  } else {
    Write-Host ("VERDICT: PASS - {0}/{0} checks on {1} with {2}{3}" -f $passed.Count, $env:COMPUTERNAME, (& $moca --version 2>$null),
      $(if ($skipped.Count) { " ($($skipped.Count) skipped: $(($skipped | ForEach-Object { $_.Id }) -join ', '))" } else { "" }))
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
  # A provider left running would hold a port and a process; S3's own finally
  # stops it on the normal path, this covers an abort before that.
  if ($scriptedProvider) { Stop-Process -Id $scriptedProvider.Id -Force -ErrorAction SilentlyContinue }
  if ($fullProvider) { Stop-Process -Id $fullProvider.Id -Force -ErrorAction SilentlyContinue }
  if ($crashProvider) { Stop-Process -Id $crashProvider.Id -Force -ErrorAction SilentlyContinue }
  # Only this script sets it; a value here is always ours, so drop it rather than
  # leave a credential-shaped variable in the caller's console.
  Remove-Item Env:MOCA_WINTEST_SCRIPTED_KEY -ErrorAction SilentlyContinue
  # Put the caller's environment back: this script runs in their process, so a
  # redirect left behind poisons every later run in the same console — which is
  # how the XDG_CONFIG_HOME leak produced "no model configured" an hour later.
  Set-XdgEnv $savedXdg
  if ($null -ne $savedMiseShell) { $env:MISE_SHELL = $savedMiseShell }
  exit $code
}
