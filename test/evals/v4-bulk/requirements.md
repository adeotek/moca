# `v4-bulk` — frozen fixture shape (P0)

Frozen before any live run. Changing anything here invalidates the campaign.

## Numbers

| thing | value |
|---|---|
| service files | 121 (120 services + the legacy entry) |
| active stage | `stage-2`, 100 names |
| in-stage services below the replica threshold | 4 (`svc-005`…`svc-008`, one replica) |
| **selected services** | **96** |
| **changed paths** | **97** (96 `services/<name>/service.yaml` + `deploy/manifest.yaml`) |
| untouched service files | 24 (services outside the active stage) + the legacy entry |
| digests | **none** — the task requires no hash, no remote oracle, no digest of any kind |

`gen.py` asserts the counts; `selftest.sh` asserts the tree is deterministic, the
checked-in `fixture/` is current, and both references reproduce the oracle.

## Why no digest

The donor task derived tags from `sha256(salt:name:replicas)`. Its control arm
had no local hash, so it spent ≈95 `web` calls per run on a remote SHA-256 API
while the treatment used the prelude's hash — a fixture-forced capability
asymmetry, not a surface effect (v4 plan §1, §7). The v4 derivation is
truncation and concatenation: `tag = version + "-" + name[:8]`. A name shorter
than 8 characters is used whole, so the 10 long names are the ones that
exercise the slice.

## Requirement matrix — every required operation, and its route in each arm

No required operation depends on a digest, a remote oracle or a capability
available to only one arm. The transport checker expects the intentional
declaration difference (`read`/`write`/`edit`/`shell` versus `codemode`) and
must not demand identical call classes.

| operation | off arm | on arm |
|---|---|---|
| read `releases.json` | `read` | `codemode` → `tools.read` |
| enumerate `services/*/service.yaml` | `ls`, `search` or `shell` | `tools.ls` / `tools.search` / shell op |
| read one service file | `read` | `tools.read` |
| replace the image tag + append the pin block | `edit` or `write` | staged write + one batch apply |
| update `deploy/manifest.yaml` | `edit` or `write` | staged write, same batch |
| confirm untouched files | `ls` / `shell` / `read` | same, script-side |
| run `python3 verify.py` | `shell` | shell op |
| report the two summary lines | final text | final text |

## The two references

- `ref/script.py` — one pass, no scratch files.
- `ref/direct/main.go` — every mutation through the product's own `write` tool
  after a `read` of that exact path: the direct route the model takes.
- `oracle.py` — the authoritative grader, outside the worktree; `fixture/verify.py`
  is a workspace convenience only.
- `selftest.sh` proves the three agree byte for byte, plus four negative
  controls (reverted change, scratch file, touched legacy entry, unapplied tree).

## Nothing in the task prompt names the mechanism

`prompt.txt` asks for outcomes only: no "codemode", no ban on shell, no named
algorithm, and no hint that a script is expected. The legal shell route stays
available in both arms; a win is not earned by handicapping off.
