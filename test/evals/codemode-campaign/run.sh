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

arm=""; runs=""; smoke=0; scenarios=()
while [ $# -gt 0 ]; do
  case "$1" in
    --arm) arm=${2:?}; shift 2 ;;
    --runs) runs=${2:?}; shift 2 ;;
    --scenario) scenarios+=("${2:?}"); shift 2 ;;
    --tag) tag=${2:?}; shift 2 ;;
    --smoke) smoke=1; shift ;;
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

# The reservation: what we must be able to afford before a session starts. The
# manifest's expected per-session cost is the floor; a session that has already
# cost more than that raises the reservation to twice the worst seen, so a
# runaway cannot be hidden behind a stale estimate.
reserve() {
  python3 - "$ledger" "$expected" "$per_arm" "$nscen" <<'PY'
import json,os,sys
ledger,expected,per_arm,nscen=sys.argv[1],float(sys.argv[2]),int(sys.argv[3]),int(sys.argv[4])
base=expected/(per_arm*nscen*2) if per_arm*nscen else 0.10
worst=0.0
if os.path.exists(ledger):
    for line in open(ledger):
        try: r=json.loads(line)
        except Exception: continue
        if r.get("kind")=="result": worst=max(worst,float(r.get("cost") or 0))
print(f"{max(base, 2*worst, 0.02):.6f}")
PY
}

spent() {
  python3 - "$ledger" <<'PY'
import json,os,sys
t=0.0
if os.path.exists(sys.argv[1]):
    for line in open(sys.argv[1]):
        try: r=json.loads(line)
        except Exception: continue
        if r.get("kind")=="result" and not r.get("smoke"): t+=float(r.get("cost") or 0)
print(f"{t:.6f}")
PY
}

# Resume: a session that already has a result line is never re-run. Without this
# a restart after an interruption would silently duplicate cells and inflate n
# past the pre-registered 70 — the one thing a funded campaign must never do.
# A recorded cell is a row file named by its label, so the tag is part of the
# identity: two measurements of the same arm/scenario/run cannot collide, and a
# restart skips exactly the cells it already ran.
has_result() {
  [ -f "$results/$1.jsonl" ]
}

has_result_ledger() {
  python3 - "$ledger" "$1" "$2" "$3" <<'PY'
import json,os,sys
ledger,arm,scen,run=sys.argv[1],sys.argv[2],sys.argv[3],int(sys.argv[4])
if not os.path.exists(ledger): sys.exit(1)
for line in open(ledger):
    try: r=json.loads(line)
    except Exception: continue
    if (r.get("kind")=="result" and r.get("arm")==arm and r.get("scenario")==scen
            and int(r.get("run") or 0)==run and not r.get("smoke")):
        sys.exit(0)
sys.exit(1)
PY
}

for scen in "${scenarios[@]}"; do
  [ -f "$evals/$scen/prompt.txt" ] || { echo "refusing: $scen has no prompt.txt" >&2; exit 4; }
  [ -f "$evals/$scen/check.sh" ] || { echo "refusing: $scen has no check.sh" >&2; exit 4; }
  n=$runs
  [ "$smoke" -eq 1 ] && n=1
  for ((i=1; i<=n; i++)); do
    label="$tag-$arm-$scen-$i$([ "$smoke" -eq 1 ] && echo '-smoke')"
    if [ "$smoke" -eq 0 ] && has_result "$label"; then
      echo "-- skip $label (already recorded)"
      continue
    fi
    est=$(reserve); already=$(spent)
    if [ "$smoke" -eq 0 ] && python3 -c "import sys; sys.exit(0 if float(sys.argv[1])+float(sys.argv[2])>float(sys.argv[3]) else 1)" "$already" "$est" "$ceiling"; then
      echo "refusing: spent $already + reserve $est exceeds the $ceiling ceiling — campaign stops here" >&2
      exit 5
    fi
    printf '{"kind":"reserve","ts":"%s","arm":"%s","scenario":"%s","run":%d,"estimate":%s,"smoke":%s}\n' \
      "$(date -u +%FT%TZ)" "$arm" "$scen" "$i" "$est" "$([ "$smoke" -eq 1 ] && echo true || echo false)" >> "$ledger"
    echo "== $label (reserve \$$est, spent \$$already)"
    if ! bash "$evals/run.sh" -n 1 -l "$label" -c "$variant" "$scen"; then
      echo "session $label exited non-zero — recorded as a failure, not retried" >&2
    fi
    row="$results/$label.jsonl"
    [ -f "$row" ] || { echo "refusing to continue: $label produced no results row" >&2; exit 6; }
    python3 - "$row" "$ledger" "$arm" "$scen" "$i" "$([ "$smoke" -eq 1 ] && echo true || echo false)" <<'PY'
import json,sys
row=json.loads(open(sys.argv[1]).read().splitlines()[-1])
rec={"kind":"result","ts":__import__("datetime").datetime.utcnow().isoformat()+"Z",
     "arm":sys.argv[3],"scenario":sys.argv[4],"run":int(sys.argv[5]),
     "smoke":sys.argv[6]=="true","cost":row.get("cost"),"pass":row.get("pass"),
     "input":row.get("input"),"output":row.get("output"),
     "cacheRead":row.get("cacheRead"),"cacheWrite":row.get("cacheWrite"),
     "cacheEff":row.get("cacheEff"),"steps":row.get("steps"),
     "seconds":row.get("seconds"),"files":row.get("files")}
open(sys.argv[2],"a").write(json.dumps(rec)+"\n")
print("   -> pass=%s cost=%s steps=%s cacheEff=%s" % (rec["pass"],rec["cost"],rec["steps"],rec["cacheEff"]))
PY
  done
done

echo "done: spent $(spent) of $ceiling (smoke sessions excluded)"
