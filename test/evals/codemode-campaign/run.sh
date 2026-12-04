#!/usr/bin/env bash
# The campaign runner. Every billed session is pre-reserved in the ledger BEFORE
# it starts, the ceiling is a hard stop rather than a warning, and a session that
# cannot be recorded is not allowed to start. No top-ups, no retries of failed
# sessions (a failure is data), and no changing the plan after results.
#
#   bash run.sh --arm on|off [--runs N] [--scenario NAME]... [--tag NAME] [--smoke]
#
# --tag namespaces the cells (default: campaign), so a later measurement can use
# fresh cell ids instead of colliding with, or overwriting, a recorded campaign.
#
# --smoke records one session per scenario with smoke:true (excluded from
# analysis) and does not require the manifest's approval flag: it exists to prove
# the instrument records cost, tokens, cache and the codemode envelope before any
# funded run.
# No `set -e`: this is an orchestrator, and a command that returns non-zero
# (a grep that finds nothing, a subshell convenience) must not silently kill a
# multi-hour run. Every failure that matters is checked explicitly below.
set -uo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
evals=$(cd "$here/.." && pwd)
manifest="$here/manifest.json"
results="$evals/results"
ledger="$results/campaign-ledger.jsonl"
mkdir -p "$results"

arm=""; runs=""; smoke=0; selftest=0; scenarios=()
while [ $# -gt 0 ]; do
  case "$1" in
    --arm) arm=${2:?}; shift 2 ;;
    --runs) runs=${2:?}; shift 2 ;;
    --scenario) scenarios+=("${2:?}"); shift 2 ;;
    --tag) tag=${2:?}; shift 2 ;;
    --smoke) smoke=1; shift ;;
    --self-test) selftest=1; shift ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
tag=${tag:-campaign}
[ "$arm" = on ] || [ "$arm" = off ] || { echo "usage: run.sh --arm on|off [--runs N] [--scenario NAME]... [--smoke]" >&2; exit 2; }

# The arm is a config, and the config is checked before anything is billed: an
# arm that silently runs off (or on the wrong model) would turn the campaign into
# a comparison of off with itself. This guard exists because exactly that happened
# in the first smoke.
variant="codemode-$arm"
cfg="$evals/config.$variant.jsonc"
[ -f "$cfg" ] || { echo "refusing: $cfg does not exist (the arm config is the arm)" >&2; exit 7; }
grep -q 'opencode-go/deepseek-v4\.1-flash' "$cfg" || { echo "refusing: $cfg does not pin opencode-go/deepseek-v4.1-flash" >&2; exit 7; }
if [ "$arm" = on ]; then
  python3 - "$cfg" <<'PY' || { echo "refusing: the on arm's config does not set codemode.mode to \"on\"" >&2; exit 7; }
import json,re,sys
t=open(sys.argv[1]).read()
t=re.sub(r'^\s*//.*$','',t,flags=re.M)
sys.exit(0 if json.loads(t).get("codemode",{}).get("mode")=="on" else 1)
PY
fi

# The plan comes from the manifest, never from the command line's convenience.
read -r status per_arm expected ceiling nscen <<EOF
$(python3 - "$manifest" <<'PY'
import json,sys
m=json.load(open(sys.argv[1]))
d=m["design"]
print(m["status"], d["sessionsPerArmPerScenario"], d["expectedUSD"], d["ceilingUSD"], len(d["scenarios"]))
PY
)
EOF

if [ "$smoke" -eq 0 ] && [ "$status" != "approved-for-spend" ]; then
  echo "refusing: manifest status is '$status' — no billed session may start" >&2
  exit 3
fi
[ -n "$runs" ] || runs=$per_arm
[ ${#scenarios[@]} -gt 0 ] || mapfile -t scenarios < <(python3 -c 'import json,sys;print("\n".join(s["id"] for s in json.load(open(sys.argv[1]))["design"]["scenarios"]))' "$manifest")
[ ${#scenarios[@]} -gt 0 ] || { echo "no scenarios" >&2; exit 2; }

# ── Ledger accounting ────────────────────────────────────────────────────────
# The ceiling is a hard stop over money that may already have been spent: the
# completed cost PLUS every outstanding reservation (a reserve line with no
# result line for the same cell). A crash between a reservation and its result
# therefore cannot make the next start blind to a session that billed, and the
# same cell is never billed twice.
#
# One reservation covers one session, not one outbound attempt: this is a
# best-effort session budget, not a provider-side request cap, and the manifest
# says so. Smoke sessions bill real money and are bound by the same ceiling.
ledger_state() { # $1 = all|funded ; prints "<completed> <outstanding>"
  python3 - "$ledger" "$1" <<'PY'
import json, os, sys
ledger, scope = sys.argv[1], sys.argv[2]
done, outstanding = {}, {}
if os.path.exists(ledger):
    for line in open(ledger):
        try: r = json.loads(line)
        except Exception: continue
        if scope == "funded" and r.get("smoke"): continue
        key = (r.get("arm"), r.get("scenario"), int(r.get("run") or 0), bool(r.get("smoke")))
        if r.get("kind") == "result": done[key] = float(r.get("cost") or 0)
        elif r.get("kind") == "reserve": outstanding.setdefault(key, float(r.get("estimate") or 0))
for k in done: outstanding.pop(k, None)
print("%.6f %.6f" % (sum(done.values()), sum(outstanding.values())))
PY
}

# reserve: the per-session estimate. The manifest's expected per-session cost is
# the floor; the worst completed cost or the largest outstanding reservation
# raises it, so a runaway cannot hide behind a stale estimate.
reserve() {
  python3 - "$ledger" "$expected" "$per_arm" "$nscen" <<'PY'
import json, os, sys
ledger, expected, per_arm, nscen = sys.argv[1], float(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4])
base = expected / (per_arm * nscen * 2) if per_arm * nscen else 0.10
worst = 0.0
if os.path.exists(ledger):
    for line in open(ledger):
        try: r = json.loads(line)
        except Exception: continue
        if r.get("kind") == "result": worst = max(worst, float(r.get("cost") or 0))
        elif r.get("kind") == "reserve": worst = max(worst, float(r.get("estimate") or 0) / 2)
print(f"{max(base, 2 * worst, 0.02):.6f}")
PY
}

cell_state() { # tag arm scen run smoke -> result | reserved | none
  python3 - "$ledger" "$1" "$2" "$3" "$4" "$5" <<'PY'
import json, os, sys
ledger, tag, arm, scen, run, smoke = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4], int(sys.argv[5]), sys.argv[6] == "true"
if not os.path.exists(ledger): print("none"); sys.exit(0)
reserved = False
for line in open(ledger):
    try: r = json.loads(line)
    except Exception: continue
    if (r.get("tag") or "campaign", r.get("arm"), r.get("scenario"), int(r.get("run") or 0), bool(r.get("smoke"))) != (tag, arm, scen, run, smoke):
        continue
    if r.get("kind") == "result": print("result"); sys.exit(0)
    if r.get("kind") == "reserve": reserved = True
print("reserved" if reserved else "none")
PY
}

# record_row persists one row file's cost as the cell's ledger result. It is the
# only writer of "result" lines, used both after a run and to reconcile a row
# that exists without its ledger line (a crash between the two writes).
record_row() { # row arm scen run smoke tag
  python3 - "$1" "$ledger" "$2" "$3" "$4" "$5" "$6" <<'PY'
import json, sys
row = json.loads(open(sys.argv[1]).read().splitlines()[-1])
rec = {"kind": "result", "ts": __import__("datetime").datetime.utcnow().isoformat() + "Z",
       "tag": sys.argv[7], "arm": sys.argv[3], "scenario": sys.argv[4], "run": int(sys.argv[5]),
       "smoke": sys.argv[6] == "true", "cost": row.get("cost"), "pass": row.get("pass"),
       "input": row.get("input"), "output": row.get("output"),
       "cacheRead": row.get("cacheRead"), "cacheWrite": row.get("cacheWrite"),
       "cacheEff": row.get("cacheEff"), "steps": row.get("steps"),
       "seconds": row.get("seconds"), "files": row.get("files")}
with open(sys.argv[2], "a") as f:
    f.write(json.dumps(rec) + "\n")
print("   -> pass=%s cost=%s steps=%s cacheEff=%s" % (rec["pass"], rec["cost"], rec["steps"], rec["cacheEff"]))
PY
}

# claim reserves budget and appends the reserve line under one lock: two
# launchers cannot both spend the same headroom, and a ledger that cannot record
# the reservation refuses the session instead of running it unfunded.
claim() { # estimate smoke
  local est=$1 smokeflag=$2
  exec 9>>"$ledger.lock"
  if ! flock -x 9; then exec 9>&-; echo "refuse: cannot lock the ledger"; return 1; fi
  read -r done out <<<"$(ledger_state all)"
  if ! python3 -c 'import sys; sys.exit(0 if float(sys.argv[1])+float(sys.argv[2])+float(sys.argv[3])<=float(sys.argv[4]) else 1)' \
       "$done" "$out" "$est" "$ceiling"; then
    flock -u 9; exec 9>&-
    echo "refuse: spent $done + reserved $out + this $est exceeds the $ceiling ceiling"
    return 1
  fi
  if ! printf '{"kind":"reserve","ts":"%s","tag":"%s","arm":"%s","scenario":"%s","run":%d,"estimate":%s,"smoke":%s}\n' \
       "$(date -u +%FT%TZ)" "$tag" "$arm" "$scen" "$i" "$est" "$smokeflag" >> "$ledger"; then
    flock -u 9; exec 9>&-
    echo "refuse: the ledger could not record the reservation"
    return 1
  fi
  flock -u 9; exec 9>&-
  echo "ok $done $out"
}

# arm_live refuses an on-arm run whose transcript shows no codemode call: an
# arm that silently ran off would make the campaign a comparison of off with
# itself (the first smoke did exactly that). When the manifest declares an
# aggregate-consent transport it also requires a multi-target batch in at least
# one on run — conditional, because a `-p` arm structurally cannot have one.
arm_live() { # label scen
  local t="$results/$1/$2.1-1.jsonl"
  [ -f "$t" ] || { echo "no transcript at $t to prove the arm ran on" >&2; return 1; }
  python3 - "$t" "$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["instrumentation"].get("requiresMultiTargetCommit", False))' "$manifest")" <<'PY'
import json, sys
path, need_batch = sys.argv[1], sys.argv[2] == "True"
calls, batches = 0, 0
for line in open(path):
    try: e = json.loads(line)
    except Exception: continue
    tu = e.get("toolUse") or {}
    if (tu.get("call") or {}).get("name") == "codemode": calls += 1
    tr = e.get("toolResult") or {}
    body = tr.get("content") or ""
    if '"codemode"' in body and '"batch"' in body and '"applied":0' not in body and '"staged":' in body:
        batches += 1
if calls == 0:
    print("no codemode call in the transcript", file=sys.stderr)
    sys.exit(1)
if need_batch and batches == 0:
    print("no multi-target batch in the on arm's transcripts", file=sys.stderr)
    sys.exit(1)
PY
}

# ── Ledger self-test (hermetic, no spend) ────────────────────────────────────
#   bash run.sh --arm on --self-test
# Proves the three properties the ceiling's correctness rests on: an
# outstanding reservation counts as money, a recorded result closes it, and a
# claim that would cross the ceiling is refused without writing a reservation.
if [ "$selftest" -eq 1 ]; then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  ledger="$tmp/ledger.jsonl"
  ceiling=1.00
  arm=on scen=x i=1 tag=selftest
  check() { [ "$1" = "$2" ] || { echo "FAIL $3: got '$1', want '$2'" >&2; exit 1; }; }
  check "$(ledger_state all)" "0.000000 0.000000" "an empty ledger"
  claim 0.10 false >/dev/null || { echo "FAIL: the first claim was refused" >&2; exit 1; }
  check "$(ledger_state all)" "0.000000 0.100000" "an outstanding reservation"
  check "$(cell_state selftest on x 1 false)" "reserved" "a reserved cell"
  echo '{"pass":true,"cost":0.05}' > "$tmp/row.jsonl"
  record_row "$tmp/row.jsonl" on x 1 false selftest >/dev/null
  check "$(cell_state selftest on x 1 false)" "result" "a closed cell"
  read -r spent out <<<"$(ledger_state all)"
  check "$spent" "0.050000" "completed cost"
  check "$out" "0.000000" "closed reservations are not outstanding"
  i=2
  claim 0.80 false >/dev/null || { echo "FAIL: a claim inside the ceiling was refused" >&2; exit 1; }
  i=3
  if claim 0.20 false >/dev/null; then
    echo "FAIL: the ceiling accepted an over-budget claim" >&2; exit 1
  fi
  check "$(ledger_state all)" "0.050000 0.800000" "a refused claim leaves no reservation"
  echo "ok: ledger accounting (completed + outstanding under the ceiling, no double-bill)"
  exit 0
fi

for scen in "${scenarios[@]}"; do
  [ -f "$evals/$scen/prompt.txt" ] || { echo "refusing: $scen has no prompt.txt" >&2; exit 4; }
  [ -f "$evals/$scen/check.sh" ] || { echo "refusing: $scen has no check.sh" >&2; exit 4; }
  n=$runs
  [ "$smoke" -eq 1 ] && n=1
  for ((i=1; i<=n; i++)); do
    label="$tag-$arm-$scen-$i$([ "$smoke" -eq 1 ] && echo '-smoke')"
    row="$results/$label.jsonl"
    if [ "$smoke" -eq 0 ]; then
      # Resume is keyed on the ledger, not on the row file: a cell that billed
      # but whose (arm, scenario, run) has no result line is never re-billed.
      case "$(cell_state "$tag" "$arm" "$scen" "$i" false)" in
        result)
          echo "-- skip $label (the ledger records its result)"
          continue ;;
        reserved)
          if [ -f "$row" ]; then
            echo "-- reconcile $label (row exists, ledger line lost)"
            record_row "$row" "$arm" "$scen" "$i" false "$tag" || { echo "refusing: $label's row could not be reconciled" >&2; exit 6; }
            continue
          fi
          echo "refusing: $label holds a reservation with no result — reconcile $ledger before spending again" >&2
          exit 6 ;;
      esac
    fi
    est=$(reserve)
    if ! claimed=$(claim "$est" "$([ "$smoke" -eq 1 ] && echo true || echo false)"); then
      echo "${claimed#refuse: } — campaign stops here" >&2
      exit 5
    fi
    echo "== $label (reserve \$$est, ledger: ${claimed#ok })"
    if ! bash "$evals/run.sh" -n 1 -l "$label" -c "$variant" "$scen"; then
      echo "session $label exited non-zero — recorded as a failure, not retried" >&2
    fi
    [ -f "$row" ] || { echo "refusing to continue: $label produced no results row" >&2; exit 6; }
    record_row "$row" "$arm" "$scen" "$i" "$([ "$smoke" -eq 1 ] && echo true || echo false)" "$tag" || {
      echo "refusing: $label's result could not be recorded" >&2; exit 6; }
    # The arm must have run on: a mode-on transcript with no codemode call is an
    # off run wearing the on arm's name (H4/M18).
    if [ "$smoke" -eq 0 ] && [ "$arm" = on ]; then
      arm_live "$label" "$scen" || { echo "refusing: $label did not run on — the arm's liveness is not asserted" >&2; exit 8; }
    fi
  done
done

read -r funded _ <<<"$(ledger_state funded)"
echo "done: spent $funded of $ceiling (smoke sessions excluded)"
