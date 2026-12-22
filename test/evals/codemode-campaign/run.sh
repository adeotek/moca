#!/usr/bin/env bash
# The campaign runner. Every billed session is pre-reserved in the ledger BEFORE
# it starts, the ceiling is a hard stop rather than a warning, and a session that
# cannot be recorded is not allowed to start. No top-ups, no retries of failed
# sessions (a failure is data), and no changing the plan after results.
#
#   bash run.sh --arm on|off|mixed [--manifest PATH] [--tier 1|2] [--runs N]
#               [--scenario NAME]... [--tag NAME] [--smoke]
#
# --manifest selects the campaign manifest (default: manifest.json next to this
# script); manifest-mixed.json (mixed-r1) and manifest-mixed-r2.json (Phase 2)
# carry their own tag default and per-scenario n. Its transport block decides
# the transport: chosen "I" drives every session through test/evals/run.sh
# --transport acp (the ACP driver, real allow-once answers); a manifest without
# a transport block keeps the legacy -p runner.
#
# --tier selects the manifest's tier block (default 1): Tier 1 is the top-level
# design + status/model, Tier 2 is tier2Pilot (its own status/model/arms,
# expected/ceiling and tag mixed-r2-tier2). The selected tier supplies the
# expected / ceiling / planned sessions and the default tag; the selected arm's
# config path and -c variant come from that tier's arm entry (legacy manifests
# without an arm table fall back to test/evals/config.codemode-$arm.jsonc).
# The config is parsed before anything is billed: its model field must equal
# the tier's model exactly and its codemode.mode must match on/mixed/off.
# Tier 2 requires tier2Pilot.status == approved-for-spend with numeric
# expectedUSD/ceilingUSD and a named model; no Tier-2 run starts while pending.
#
# --tag namespaces the cells (default: the selected tier's tag, else campaign),
# so a later measurement can use fresh cell ids instead of colliding with, or
# overwriting, a recorded campaign.
#
# --smoke records one session per scenario with smoke:true (excluded from
# analysis) and does not require the Tier-1 approval flag: it exists to prove
# the instrument records cost, tokens, cache and the codemode envelope before any
# funded run. Smoke rows are recorded under the tag and excluded from the funded
# ceiling (ledger_state tagFunded).
#
# The ceiling is estimate-based, never provider-enforced: one reservation covers
# one session and its estimate is what the ledger knows. A provider that bills
# more than its session's estimate moves the accounting only once the result row
# records the real cost.
#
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

arm=""; runs=""; tag=""; tier=1; smoke=0; selftest=0; scenarios=()
while [ $# -gt 0 ]; do
  case "$1" in
    --arm) arm=${2:?}; shift 2 ;;
    --manifest) manifest=${2:?}; shift 2 ;;
    --tier) tier=${2:?}; shift 2 ;;
    --runs) runs=${2:?}; shift 2 ;;
    --scenario) scenarios+=("${2:?}"); shift 2 ;;
    --tag) tag=${2:?}; shift 2 ;;
    --smoke) smoke=1; shift ;;
    --self-test) selftest=1; shift ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
case "$tier" in 1|2) ;; *) echo "--tier must be 1 or 2, got '$tier'" >&2; exit 2 ;; esac

# --self-test builds its own inline fixture and exits before any billed
# path: it reads no manifest and no arm config, because the historical
# codemode arm configs carry the removed codemode.mode key and stay
# immutable as record. It also needs no --arm.
if [ "$selftest" -eq 0 ]; then
[ "$arm" = on ] || [ "$arm" = off ] || [ "$arm" = mixed ] || { echo "usage: run.sh --arm on|off|mixed [--manifest PATH] [--tier 1|2] [--runs N] [--scenario NAME]... [--tag NAME] [--smoke]" >&2; exit 2; }
# The manifest is read first: the selected tier supplies status, model,
# expected/ceiling/planned sessions and the default tag; the selected arm's
# config path and -c variant come from that tier's arm entry. Nothing is
# hardcoded to one model or one config filename.
[ -f "$manifest" ] || { echo "refusing: manifest $manifest not found" >&2; exit 2; }
if ! manifest_info=$(python3 - "$manifest" "$tier" <<'PY'
import json, sys
path, tier = sys.argv[1], int(sys.argv[2])
m = json.load(open(path))
if tier == 1:
    d = m.get("design") or {}
    status = m.get("status")
    model = m.get("model")
    expected = d.get("expectedUSD")
    ceiling = d.get("ceilingUSD")
    planned = d.get("plannedSessions") or 0
    tag = (m.get("instrumentation") or {}).get("tag") or "campaign"
    if status not in ("unapproved-for-spend", "approved-for-spend"):
        print(f"refusing: manifest tier 1 status is {status!r}, not unapproved-for-spend/approved-for-spend", file=sys.stderr)
        sys.exit(3)
elif tier == 2:
    t = m.get("tier2Pilot") or {}
    status = t.get("status")
    model = t.get("model")
    expected = t.get("expectedUSD")
    ceiling = t.get("ceilingUSD")
    planned = t.get("plannedSessions") or 0
    tag = t.get("tag") or "mixed-r2-tier2"
    if status not in ("pending-operator-model-choice", "approved-for-spend"):
        print(f"refusing: tier2Pilot.status is {status!r}, not pending-operator-model-choice/approved-for-spend", file=sys.stderr)
        sys.exit(3)
    if status != "approved-for-spend":
        print("refusing: Tier 2 billed runs require tier2Pilot.status == approved-for-spend", file=sys.stderr)
        sys.exit(3)
else:
    print("refusing: --tier must be 1 or 2", file=sys.stderr)
    sys.exit(2)
if not isinstance(model, str) or not model:
    print(f"refusing: manifest tier {tier} has no model", file=sys.stderr)
    sys.exit(3)
if not (isinstance(expected, (int, float)) and not isinstance(expected, bool) and
        isinstance(ceiling, (int, float)) and not isinstance(ceiling, bool)):
    print(f"refusing: manifest tier {tier} needs numeric expectedUSD and ceilingUSD", file=sys.stderr)
    sys.exit(3)
if tier == 2 and ceiling <= expected:
    print("refusing: tier2Pilot ceilingUSD must exceed expectedUSD", file=sys.stderr)
    sys.exit(3)
if not isinstance(planned, (int, float)) or isinstance(planned, bool) or planned <= 0:
    print(f"refusing: manifest tier {tier} has no numeric plannedSessions", file=sys.stderr)
    sys.exit(3)
tr = m.get("transport")
if tr is None:
    route = "legacy"
elif tr.get("chosen"):
    route = "chosen:" + str(tr["chosen"])
else:
    route = "unchosen"
print(status, model, expected, ceiling, int(planned), tag, route)
PY
); then
  exit 3
fi
read -r status model expected ceiling planned default_tag route <<<"$manifest_info"
[ -n "$tag" ] || tag=$default_tag

# The arm is a config, and the config is checked before anything is billed: an
# arm that silently runs off (or on the wrong model) would turn the campaign into
# a comparison of off with itself. The selected tier's arm table is the source
# of the path; a manifest with no arm table keeps the legacy config.codemode-$arm
# fallback. The -c variant is derived from the config basename.
if ! arm_info=$(python3 - "$manifest" "$tier" "$arm" <<'PY'
import json, sys
m = json.load(open(sys.argv[1]))
tier, arm = int(sys.argv[2]), sys.argv[3]
if tier == 1:
    arms = (m.get("design") or {}).get("arms") or []
    model = m.get("model")
else:
    t = m.get("tier2Pilot") or {}
    arms = t.get("arms") or []
    model = t.get("model")
if not isinstance(model, str) or not model:
    print(f"refusing: manifest tier {tier} has no model", file=sys.stderr)
    sys.exit(7)
if arms:
    match = [a for a in arms if a.get("id") == arm]
    if not match:
        print(f"refusing: arm {arm!r} is not declared in manifest tier {tier} arms", file=sys.stderr)
        sys.exit(7)
    cfg_rel = match[0].get("config")
    if not cfg_rel:
        print(f"refusing: arm {arm!r} has no config in manifest tier {tier}", file=sys.stderr)
        sys.exit(7)
else:
    cfg_rel = f"test/evals/config.codemode-{arm}.jsonc"  # legacy manifest without an arm table
base = cfg_rel.rsplit("/", 1)[-1]
if not (base.startswith("config.") and base.endswith(".jsonc")) or cfg_rel != f"test/evals/{base}":
    print(f"refusing: arm config {cfg_rel!r} is not a flat test/evals/config.*.jsonc file", file=sys.stderr)
    sys.exit(7)
variant = base[len("config."):-len(".jsonc")]
print(variant, cfg_rel)
PY
); then
  exit 7
fi
read -r variant cfg_rel <<<"$arm_info"
repo=$(cd "$evals/../.." && pwd)
cfg="$repo/$cfg_rel"
[ -f "$cfg" ] || { echo "refusing: $cfg does not exist (the arm config is the arm)" >&2; exit 7; }
if ! python3 - "$cfg" "$arm" "$model" <<'PY'
import json, re, sys
t = open(sys.argv[1]).read()
t = re.sub(r'^\s*//.*$', '', t, flags=re.M)
cfg = json.loads(t)
want_arm, want_model = sys.argv[2], sys.argv[3]
if cfg.get("model") != want_model:
    print(f"refusing: {sys.argv[1]} model {cfg.get('model')!r} != manifest tier model {want_model!r}", file=sys.stderr)
    sys.exit(1)
mode = (cfg.get("codemode") or {}).get("mode")
if mode != want_arm:
    print(f"refusing: the {want_arm} arm's config sets codemode.mode to {mode!r}, want {want_arm!r}", file=sys.stderr)
    sys.exit(1)
PY
then
  exit 7
fi

# The transport is the manifest's, never the command line's. A manifest without
# a transport block keeps the legacy -p runner; Option I drives every session
# through the ACP driver (real allow-once answers) via run.sh --transport acp.
transport_flag=()
case "$route" in
  legacy) ;;
  chosen:I) transport_flag=(--transport acp) ;;
  chosen:*) echo "refusing: manifest transport.chosen is '${route#chosen:}' — only Option I (ACP allow-once) is implemented" >&2; exit 9 ;;
  unchosen) echo "refusing: the manifest records no transport choice (transport.chosen is empty) — record it in the plan's Decision Log and freeze the manifest first" >&2; exit 9 ;;
  *) echo "refusing: unrecognized transport route '$route'" >&2; exit 9 ;;
esac

if [ "$smoke" -eq 0 ] && [ "$selftest" -eq 0 ] && [ "$status" != "approved-for-spend" ]; then
  echo "refusing: manifest status is '$status' — no billed session may start" >&2
  exit 3
fi
[ ${#scenarios[@]} -gt 0 ] || mapfile -t scenarios < <(python3 -c 'import json,sys;print("\n".join(s["id"] for s in json.load(open(sys.argv[1]))["design"]["scenarios"]))' "$manifest")
[ ${#scenarios[@]} -gt 0 ] || { echo "no scenarios" >&2; exit 2; }
fi

# sessions_for <scenario>: the selected tier's planned n per arm for that
# scenario — Tier 1 reads the scenario's sessionsPerArm (else the legacy
# design.sessionsPerArmPerScenario); Tier 2 reads tier2Pilot.sessionsPerArm
# (v4-bulk, v4-triage, everydayPerScenario for the everyday scenarios).
sessions_for() {
  python3 - "$manifest" "$1" "$tier" <<'PY'
import json, sys
m = json.load(open(sys.argv[1]))
sid = sys.argv[2]
tier = int(sys.argv[3])
d = m["design"]
if tier == 2:
    sp = (m.get("tier2Pilot") or {}).get("sessionsPerArm") or {}
    if sid in ("v4-bulk", "v4-triage"):
        print(sp.get(sid, ""))
        sys.exit(0)
    for s in d["scenarios"]:
        if s["id"] == sid and s.get("bucket") == "everyday":
            print(sp.get("everydayPerScenario", ""))
            sys.exit(0)
    print("")
    sys.exit(0)
for s in d["scenarios"]:
    if s["id"] == sid:
        print(s.get("sessionsPerArm") or d.get("sessionsPerArmPerScenario") or "")
        sys.exit(0)
PY
}

# ── Ledger accounting ────────────────────────────────────────────────────────
# One cell identity everywhere: (tag, arm, scenario, run, smoke, seq). The tag
# always participates — a reservation under campaign A and one under campaign B
# are two sessions, not one — and seq keeps every smoke invocation a distinct,
# immutable billing identity (a repeat smoke is a new session, never a free
# replay of an old one). Accounting that dropped the tag reported two $0.30
# reservations as one $0.30.
#
# The ceiling is a hard stop over money that may already have been spent: the
# completed funded cost PLUS every outstanding funded reservation (a reserve line with no
# result line for the same identity). A crash between a reservation and its
# result therefore cannot make the next start blind to a session that billed.
# It is also the campaign's own budget: the claim checks the tagFunded scope,
# so smoke rows under the same tag (Plan §6.2) and completed spend from an
# earlier campaign in the shared ledger — the finished v4 campaign shares this
# file — cannot eat it.
ledger_state() { # $1 = all|funded|tag|tagFunded ; prints "<completed> <outstanding>"
  python3 - "$ledger" "$1" "${tag:-campaign}" <<'PY'
import json, os, sys
ledger, scope, tag = sys.argv[1], sys.argv[2], sys.argv[3]
done, outstanding = {}, {}
if os.path.exists(ledger):
    for line in open(ledger):
        try: r = json.loads(line)
        except Exception: continue
        if scope in ("tag", "tagFunded") and (r.get("tag") or "campaign") != tag: continue
        if scope in ("funded", "tagFunded") and r.get("smoke"): continue
        key = (r.get("tag") or "campaign", r.get("arm"), r.get("scenario"),
               int(r.get("run") or 0), bool(r.get("smoke")), int(r.get("seq") or 0))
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
  python3 - "$ledger" "$expected" "$planned" <<'PY'
import json, os, sys
ledger, expected, planned = sys.argv[1], float(sys.argv[2]), int(sys.argv[3])
base = expected / planned if planned else 0.10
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

cell_state() { # tag arm scen run smoke -> "result|reserved|none" and the maximum seq
  python3 - "$ledger" "$1" "$2" "$3" "$4" "$5" <<'PY'
import json, os, sys
ledger, tag, arm, scen, run, smoke = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4], int(sys.argv[5]), sys.argv[6] == "true"
state, seq, done = "none", 0, False
if not os.path.exists(ledger):
    print("none 0"); sys.exit(0)
# Scan the whole cell: a later repeat smoke's reservation or result can carry a
# higher seq than the first result. Returning at the first match handed every
# later repeat the same stale seq, so three completed smokes shared two billing
# identities and the completed sum undercounted them.
for line in open(ledger):
    try: r = json.loads(line)
    except Exception: continue
    if (r.get("tag") or "campaign", r.get("arm"), r.get("scenario"), int(r.get("run") or 0), bool(r.get("smoke"))) != (tag, arm, scen, run, smoke):
        continue
    seq = max(seq, int(r.get("seq") or 0))
    if r.get("kind") == "result": done = True
    elif r.get("kind") == "reserve": state = "reserved"
if done: state = "result"
print("%s %d" % (state, seq))
PY
}

# record_row persists one row file's cost as the cell's ledger result. It is the
# only writer of "result" lines, used both after a run and to reconcile a row
# that exists without its ledger line (a crash between the two writes).
record_row() { # row arm scen run smoke tag seq
  python3 - "$1" "$ledger" "$2" "$3" "$4" "$5" "$6" "$7" <<'PY'
import json, sys
row = json.loads(open(sys.argv[1]).read().splitlines()[-1])
rec = {"kind": "result", "ts": __import__("time").strftime("%Y-%m-%dT%H:%M:%SZ", __import__("time").gmtime()),
       "tag": sys.argv[7], "arm": sys.argv[3], "scenario": sys.argv[4], "run": int(sys.argv[5]),
       "smoke": sys.argv[6] == "true", "seq": int(sys.argv[8]),
       "cost": row.get("cost"), "pass": row.get("pass"),
       "input": row.get("input"), "output": row.get("output"),
       "cacheRead": row.get("cacheRead"), "cacheWrite": row.get("cacheWrite"),
       "cacheEff": row.get("cacheEff"), "steps": row.get("steps"),
       "seconds": row.get("seconds"), "files": row.get("files")}
with open(sys.argv[2], "a") as f:
    f.write(json.dumps(rec) + "\n")
print("   -> pass=%s cost=%s steps=%s cacheEff=%s" % (rec["pass"], rec["cost"], rec["steps"], rec["cacheEff"]))
PY
}

# claim is the one atomic check-and-claim: under the ledger lock it looks up the
# cell, refuses a funded cell that already has a result or a reservation, checks
# the ceiling and appends the reservation. The lookup used to run outside the
# lock, so two launchers that both observed "none" could both reserve and both
# bill; smoke skipped the check entirely and could replay a cell for free.
#
# Funded cells have exactly one attempt (seq 0): a reserved cell is "held" and
# the caller reconciles or stops. A smoke invocation always takes the next seq,
# so every smoke is its own immutable billing identity.
#
# Prints "done", "held <seq>", "ok <done> <out> <seq>" or "refuse: ..." (and
# returns 1 on a refusal).
claim() { # estimate smokeflag
  local est=$1 smokeflag=$2
  exec 9>>"$ledger.lock"
  if ! flock -x 9; then exec 9>&-; echo "refuse: cannot lock the ledger"; return 1; fi
  local state seq status
  state=$(cell_state "$tag" "$arm" "$scen" "$i" "$smokeflag")
  status=${state% *}; seq=${state#* }
  if [ "$smokeflag" = false ] && [ "$status" = result ]; then
    flock -u 9; exec 9>&-
    echo "done"
    return 0
  fi
  if [ "$smokeflag" = false ] && [ "$status" = reserved ]; then
    flock -u 9; exec 9>&-
    echo "held $seq"
    return 0
  fi
  local next=$seq
  [ "$smokeflag" = true ] && next=$((seq + 1))
  local spent out
  read -r spent out <<<"$(ledger_state tagFunded)"
  if ! python3 -c 'import sys; sys.exit(0 if float(sys.argv[1])+float(sys.argv[2])+float(sys.argv[3])<=float(sys.argv[4]) else 1)' \
       "$spent" "$out" "$est" "$ceiling"; then
    flock -u 9; exec 9>&-
    echo "refuse: funded spent $spent + reserved $out + this $est exceeds the $ceiling ceiling"
    return 1
  fi
  if ! printf '{"kind":"reserve","ts":"%s","tag":"%s","arm":"%s","scenario":"%s","run":%d,"seq":%d,"estimate":%s,"smoke":%s}\n' \
       "$(date -u +%FT%TZ)" "$tag" "$arm" "$scen" "$i" "$next" "$est" "$smokeflag" >> "$ledger"; then
    flock -u 9; exec 9>&-
    echo "refuse: the ledger could not record the reservation"
    return 1
  fi
  flock -u 9; exec 9>&-
  echo "ok $spent $out $next"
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

# arm_surface refuses a mixed-arm run whose transcript does not carry the mixed
# surface in its session header: the config guard proves the config says mixed,
# this proves the run really started on mixed-stage-surface/1. An arm that
# silently ran off (or on) would make the campaign a comparison of off with
# itself — the mixed analogue of arm_live, which cannot be used as-is because a
# mixed run legitimately solves through the direct tools alone.
arm_surface() { # label scen
  local t="$results/$1/$2.1-1.jsonl"
  [ -f "$t" ] || { echo "no transcript at $t to prove the mixed surface" >&2; return 1; }
  python3 - "$t" <<'PY'
import json, sys
try:
    first = json.loads(open(sys.argv[1]).readline())
except Exception as e:
    print(f"unreadable session header: {e}", file=sys.stderr)
    sys.exit(1)
surf = (first.get("session") or {}).get("codemodeSurface")
if surf != "mixed-stage-surface/1":
    print(f"transcript surface is {surf!r}, want 'mixed-stage-surface/1'", file=sys.stderr)
    sys.exit(1)
PY
}

# ── Ledger self-test (hermetic, no spend) ────────────────────────────────────
#   bash run.sh --arm off --self-test   (inline fixture: no manifest, no arm config)
# Proves the properties the ceiling's correctness rests on: an outstanding
# reservation counts as money, a recorded result closes it, a second launcher for
# the same cell is held without a second reservation, two tags are two sessions,
# each smoke is a new identity, and a claim that would cross the ceiling is
# refused without writing a reservation.
if [ "$selftest" -eq 1 ]; then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  ledger="$tmp/ledger.jsonl"
  ceiling=1.00
  arm=on scen=x i=1 tag=selftest
  check() { [ "$1" = "$2" ] || { echo "FAIL $3: got '$1', want '$2'" >&2; exit 1; }; }
  claim_state() { local out; out=$(claim "$1" "${2:-false}") || { echo "FAIL: claim refused: ${out#refuse: }" >&2; exit 1; }; echo "$out"; }
  check "$(ledger_state all)" "0.000000 0.000000" "an empty ledger"
  check "$(claim_state 0.10)" "ok 0.000000 0.000000 0" "the first claim"
  check "$(ledger_state all)" "0.000000 0.100000" "an outstanding reservation"
  check "$(cell_state selftest on x 1 false)" "reserved 0" "a reserved cell"
  check "$(claim_state 0.10)" "held 0" "a second launcher for the same cell"
  check "$(ledger_state all)" "0.000000 0.100000" "the held cell was not reserved twice"
  echo '{"pass":true,"cost":0.05}' > "$tmp/row.jsonl"
  record_row "$tmp/row.jsonl" on x 1 false selftest 0 >/dev/null
  check "$(cell_state selftest on x 1 false)" "result 0" "a closed cell"
  check "$(claim_state 0.10)" "done" "a cell with a result is not re-billed"
  read -r spent out <<<"$(ledger_state all)"
  check "$spent" "0.050000" "completed cost"
  check "$out" "0.000000" "closed reservations are not outstanding"
  tag=other
  check "$(claim_state 0.10)" "ok 0.000000 0.000000 0" "a claim under another tag sees its own (empty) campaign"
  check "$(ledger_state all)" "0.050000 0.100000" "two tags are two sessions"
  check "$(ledger_state tag)" "0.000000 0.100000" "the other tag's own scope holds its reservation"
  check "$(ledger_state funded)" "0.050000 0.100000" "the open funded cell is outstanding"
  tag=selftest
  check "$(ledger_state tag)" "0.050000 0.000000" "this campaign's scope excludes another tag's reservation"
  # Three successive completed smokes: each is its own billing identity, and
  # the completed sum is the full 0.15 of smoke money — the previous selftest
  # reserved two without completing either, so a stale-seq bug that reused
  # identities stayed invisible.
  i=1
  check "$(claim_state 0.05 true)" "ok 0.050000 0.000000 1" "the first smoke"
  echo '{"pass":true,"cost":0.05}' > "$tmp/row.jsonl"
  record_row "$tmp/row.jsonl" on x 1 true selftest 1 >/dev/null
  check "$(claim_state 0.05 true)" "ok 0.050000 0.000000 2" "a second smoke takes the next identity"
  echo '{"pass":true,"cost":0.05}' > "$tmp/row.jsonl"
  record_row "$tmp/row.jsonl" on x 1 true selftest 2 >/dev/null
  check "$(claim_state 0.05 true)" "ok 0.050000 0.000000 3" "a third smoke takes the next identity"
  echo '{"pass":true,"cost":0.05}' > "$tmp/row.jsonl"
  record_row "$tmp/row.jsonl" on x 1 true selftest 3 >/dev/null
  check "$(cell_state selftest on x 1 true)" "result 3" "the completed cell keeps its maximum sequence"
  check "$(ledger_state all)" "0.200000 0.100000" "all three completed smokes are counted"
  check "$(ledger_state funded)" "0.050000 0.100000" "smoke sessions are outside the funded total"
  check "$(ledger_state tag)" "0.200000 0.000000" "the tag scope includes smoke spend"
  check "$(ledger_state tagFunded)" "0.050000 0.000000" "smoke spend stays outside the funded campaign scope"
  i=2
  check "$(claim_state 0.90)" "ok 0.050000 0.000000 0" "a claim inside the funded ceiling ignores smoke spend (0.05 + 0.15 smoke + 0.90 would exceed 1.00)"
  i=3
  if claim 0.10 false >/dev/null; then
    echo "FAIL: the ceiling accepted an over-budget funded claim" >&2; exit 1
  fi
  check "$(ledger_state all)" "0.200000 1.000000" "a refused claim leaves no reservation"
  check "$(ledger_state tag)" "0.200000 0.900000" "the tag scope includes smoke spend and keeps the open funded reservation"
  check "$(ledger_state tagFunded)" "0.050000 0.900000" "the funded campaign scope keeps only funded work"
  echo "ok: ledger accounting (one cell identity, atomic claim, tag and smoke identity, smoke excluded from the funded ceiling, completed + outstanding under the ceiling)"
  exit 0
fi

for scen in "${scenarios[@]}"; do
  [ -f "$evals/$scen/prompt.txt" ] || { echo "refusing: $scen has no prompt.txt" >&2; exit 4; }
  [ -f "$evals/$scen/check.sh" ] || { echo "refusing: $scen has no check.sh" >&2; exit 4; }
  n=${runs:-$(sessions_for "$scen")}
  [ -n "$n" ] || { echo "refusing: $scen has no planned sessions in $manifest" >&2; exit 4; }
  [ "$smoke" -eq 1 ] && n=1
  for ((i=1; i<=n; i++)); do
    label="$tag-$arm-$scen-$i$([ "$smoke" -eq 1 ] && echo '-smoke')"
    row="$results/$label.jsonl"
    smokeflag=$([ "$smoke" -eq 1 ] && echo true || echo false)
    est=$(reserve)
    if ! claimed=$(claim "$est" "$smokeflag"); then
      echo "${claimed#refuse: } — campaign stops here" >&2
      exit 5
    fi
    case "$claimed" in
      done)
        echo "-- skip $label (the ledger records its result)"
        continue ;;
      "held "*)
        # A reservation with no result is a session that billed but was not
        # accepted: reconcile (revalidating first) or stop. It is never re-run.
        held_seq=${claimed#held }
        if [ -f "$row" ]; then
          echo "-- reconcile $label (row exists, ledger line lost or result never accepted)"
          if [ "$arm" = on ]; then
            arm_live "$label" "$scen" || {
              echo "quarantine: $label's row exists but it did not run on — not recorded; inspect $row, delete it to rebill" >&2
              exit 8; }
          fi
          if [ "$arm" = mixed ]; then
            arm_surface "$label" "$scen" || {
              echo "quarantine: $label's row exists but it did not run on the mixed surface — not recorded; inspect $row, delete it to rebill" >&2
              exit 8; }
          fi
          record_row "$row" "$arm" "$scen" "$i" "$smokeflag" "$tag" "$held_seq" || {
            echo "refusing: $label's row could not be reconciled" >&2; exit 6; }
          continue
        fi
        echo "refusing: $label holds a reservation with no result — reconcile $ledger before spending again" >&2
        exit 6 ;;
      "ok "*)
        read -r _ spent out seq <<<"$claimed" ;;
      *)
        echo "refusing: unrecognized claim reply '$claimed'" >&2
        exit 6 ;;
    esac
    echo "== $label (reserve \$$est, ledger: spent $spent + reserved $out)"
    if ! bash "$evals/run.sh" -n 1 -l "$label" -c "$variant" -m "$model" ${transport_flag[@]+"${transport_flag[@]}"} "$scen"; then
      echo "session $label exited non-zero — recorded as a failure, not retried" >&2
    fi
    [ -f "$row" ] || { echo "refusing to continue: $label produced no results row" >&2; exit 6; }
    if [ "$smoke" -eq 1 ]; then
      # The corpus runner does not know about smoke; the campaign row does, so
      # the §6.2 smoke gate can find rows recorded with smoke:true.
      python3 - "$row" <<'PY' || { echo "refusing: $label's row could not be marked smoke:true" >&2; exit 6; }
import json, pathlib, sys
p = pathlib.Path(sys.argv[1])
out = []
for line in p.read_text().splitlines():
    if not line.strip():
        continue
    row = json.loads(line)
    row["smoke"] = True
    out.append(json.dumps(row))
p.write_text("\n".join(out) + "\n")
PY
    fi
    # Acceptance is decided before the result is recorded: an on-arm session that
    # never called codemode is an off run wearing the on arm's name (H4/M18), and
    # recording it would permanently mark the measurement complete while the
    # money it spent is still real. It stays "held": kept for inspection, no
    # rebill, and the next resume quarantines it again.
    if [ "$arm" = on ]; then
      arm_live "$label" "$scen" || {
        echo "quarantine: $label did not run on — its reservation stays outstanding and its row is kept for inspection (no rebill, no automatic retry)" >&2
        exit 8; }
    fi
    if [ "$arm" = mixed ]; then
      arm_surface "$label" "$scen" || {
        echo "quarantine: $label did not run on the mixed surface — its reservation stays outstanding and its row is kept for inspection (no rebill, no automatic retry)" >&2
        exit 8; }
    fi
    record_row "$row" "$arm" "$scen" "$i" "$smokeflag" "$tag" "$seq" || {
      echo "refusing: $label's result could not be recorded" >&2; exit 6; }
  done
done

read -r funded _ <<<"$(ledger_state tagFunded)"
echo "done: spent $funded of $ceiling (smoke sessions excluded; estimates, not a provider cap)"
