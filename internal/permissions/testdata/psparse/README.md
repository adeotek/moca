# PowerShell AST payloads — provenance

Fixtures for `internal/permissions/psparse.go` (Layer D). Each `ast-<case>.json` is the
exact stdout of `wrapper.ps1` for one script, and nothing here is hand-written: the
point of Layer D is to stop guessing.

## Engines

Captured twice on 2026-11-21, in the spike that chose the sidecar transport for
v0.8.5 (PR #129), on Windows 11 Pro 26300 with Defender realtime on:

- **`powershell.exe` 5.1.26100** — seven cases recorded: `one_line`, `forty_lines`,
  `two_hundred`, `params`, `provider`, `destructive`, `broken`.
- **`pwsh` 7** — same host, and Linux `pwsh` 7 for the rest.

The seven shared cases are **byte-identical** between the two engines, and so are the
payloads for a 400-command script; the only wire difference is 5.1 escaping `'` as
`\u0027`, which decodes to the same string. So the committed payloads are
engine-neutral, and the decoder needs no per-engine branch. The remaining cases were
recorded on `pwsh` 7 only; a `/u0027`-only difference is the expected failure mode if
one is ever diffed against 5.1.

The parse executes nothing: a `Remove-Item -Recurse -Force` against a directory with a
canary was parsed on both engines, and the canary survived.

## Transport

Measured on the same host (p50 unless noted):

| | `powershell.exe` 5.1 | `pwsh` 7 |
|---|---|---|
| child spawn, 1-line command | 292.9 ms | 329.6 ms |
| child spawn, 200-line script | 396.7 ms | 403.9 ms |
| sidecar, 200-line script | **66.7 / 70.1 ms** (p50 / p95) | **40.9 / 49.0 ms** (p50 / p95) |
| sidecar startup, once | 442 ms | 389 ms |
| first call after a cold start | 406 ms | 392 ms |

The sidecar is 4.4–8× cheaper on the hot path than a child per parse, so the transport
is one long-lived parser child per run, with child-spawn as the fallback — at the price
of ~60–100 MB resident while a run is active.

## Contract

`e` errors, `dyn` any scriptblock/subexpression/array/variable in the script, `w`
file-redirect targets, `c` commands with a per-command `k` ("every element is a plain
parameter or a plain constant") and `a` elements of `{p,v}`, `{v,q,n}` or `{d}`.

Three contract bugs the spike found — all fixed in the committed wrapper, each one a
silent fail-open or a false prompt had it shipped:

1. **`CommandAst.Redirections` is always empty for `> file`** — redirections hang off
   `PipelineAst.PipelineElements[]`. The first wrapper reported "no redirect" for
   `Get-ChildItem > out.txt`, which would have judged every PowerShell redirect write
   as a read, with green tests, because the wrapper was the thing that was wrong. The
   payload now carries a flat `w` list of file-redirect targets (`{t,a}`); stream
   merges (`2>&1`) are excluded.
2. **A script-level `dynamic` flag is not enough.** `Get-Content $env:APPDATA\x.ini`
   came back `dyn:false` with a `VariableExpressionAst` argument; a mapper keying on
   the script flag would have allowed a read of a path it cannot know. Every element
   that is not a plain parameter or a plain string now sets a per-command `k:false`,
   and `k` — not `dyn` — is the mapper's gate. `dyn` survives only as the ask-once
   signal.
3. **`Get-Content -Path go.mod -Tail 5` produced `k:false`** (the `5` is a
   `ConstantExpressionAst`), which would have prompted on a common read. Numeric
   constants are emitted as values (`{v:"5",n:true}`).

Two more payload facts worth keeping: `-Path:C:\Windows\win.ini` arrives as a
parameter with its value attached (`{p:"Path",v:"…"}`), and a dynamic command name
(`& $cmd`) arrives as `n:"$cmd", k:false` — the table must treat that as unknown, not
as a command named `$cmd`.

## Regenerating

`wrapper.ps1` is the source of truth — it is `//go:embed`ed into the binary, so a change
here must be mirrored there. On any host with PowerShell:

```powershell
$b64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes('Get-ChildItem > out.txt'))
$enc = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes((Get-Content -Raw .\wrapper.ps1)))
$b64 | pwsh -NoProfile -NonInteractive -EncodedCommand $enc
```

## Cases worth reading

| fixture | what it pins |
|---|---|
| `params` | a parameter followed by its own value, and the `-Path`/`-Destination` role split |
| `redirect_out`, `redirect_append`, `redirect_two` | `w`, and `a` for `>>` — the bug that made every redirect write look like a read |
| `redirect_merge` | `2>&1` is not a file write |
| `redirect_null` | `> $null` yields `dyn:true` with a `$null` target (the caller asks) |
| `variable`, `expandable`, `subexpression`, `array_expr` | `{d}` elements and `k:false` |
| `array_inline` | `a.txt,b.txt` expands to two exact values |
| `colon_value` | `-Path:C:\Windows\win.ini` carries its value on the parameter |
| `dynamic_name` | `& $cmd` arrives as `n:"$cmd", k:false` — never a command named `$cmd` |
| `call_operator`, `dot_source` | a script path as the command name: the table cannot know it |
| `broken` | non-empty `e` with partially-parsed commands — the caller must fall back |
| `empty`, `comment_only` | zero commands: nothing to judge, nothing to ask |
