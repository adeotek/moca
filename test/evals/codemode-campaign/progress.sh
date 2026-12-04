#!/usr/bin/env bash
# Progress and remaining work for the codemode campaign, computed from the same
# ledger the runner writes — no separate state, so it cannot drift.
#   bash test/evals/codemode-campaign/progress.sh [--tag NAME]
# The ledger is shared across rounds, so progress is per tag: the cells of one
# measurement are the rows that carry its tag (rows written before tags existed
# are the default `campaign` tag). A round that reuses another's tag is
# invisible to this tool and indistinguishable in the ledger — pass a fresh
# --tag to run.sh for a new measurement.
set -uo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tag=campaign
[ "${1:-}" = "--tag" ] && tag=${2:?}
python3 - "$here" "$tag" <<'PY'
import json, os, sys, datetime, subprocess

here = sys.argv[1]
tag = sys.argv[2]
m = json.load(open(os.path.join(here, 'manifest.json')))
d = m['design']
n = int(d['sessionsPerArmPerScenario'])
scen = [s['id'] for s in d['scenarios']]
arms = [a['id'] for a in d['arms']]
ledger = os.path.normpath(os.path.join(here, '..', 'results', 'campaign-ledger.jsonl'))

rows, reserves = [], 0
if os.path.exists(ledger):
    for line in open(ledger):
        try: r = json.loads(line)
        except Exception: continue
        if (r.get('tag') or 'campaign') != tag: continue
        if r.get('kind') == 'result' and not r.get('smoke'): rows.append(r)
        elif r.get('kind') == 'reserve' and not r.get('smoke'): reserves += 1

def parse(ts):
    try: return datetime.datetime.fromisoformat(ts.replace('Z', '+00:00'))
    except Exception: return None

# Per cell: done, passed, mean seconds, mean cost.
cells = {}
for a in arms:
    for s in scen:
        rr = [r for r in rows if r.get('arm') == a and r.get('scenario') == s]
        secs = [float(r.get('seconds') or 0) for r in rr if r.get('seconds')]
        cost = sum(float(r.get('cost') or 0) for r in rr)
        cells[(a, s)] = dict(done=len(rr), passed=sum(1 for r in rr if r.get('pass')),
                             secs=(sum(secs) / len(secs)) if secs else None, cost=cost)

target = len(arms) * len(scen) * n
done = len(rows)
spend = sum(float(r.get('cost') or 0) for r in rows)
ceiling = float(d['ceilingUSD'])

print(f"campaign {m.get('campaign')}  status={m.get('status')}  tag={tag}  cell size={n}")
print(f"{'cell':22} {'done':>6} {'of':>4} {'pass':>8} {'s/session':>10} {'spend $':>9}")
remaining_seconds = 0.0
seen_secs = [c['secs'] for c in cells.values() if c['secs']]
fallback = (sum(seen_secs) / len(seen_secs)) if seen_secs else None
for (a, s), c in cells.items():
    left = max(0, n - c['done'])
    per = c['secs'] if c['secs'] else fallback
    if per: remaining_seconds += left * per
    print(f"{a + '/' + s:22} {c['done']:>6} {n:>4} {str(c['passed']) + '/' + str(c['done']):>8} "
          f"{(f'{per:.0f}' if per else '-'):>10} {c['cost']:>9.4f}")

print(f"\ntotal {done}/{target} sessions for tag {tag} ({min(100.0, 100.0 * done / target):.1f}%)  "
      f"spend ${spend:.4f} of ${ceiling:.0f} ({100.0 * spend / ceiling:.2f}%)")
if done > target:
    print(f"note: the ledger holds more rows than the current plan for tag {tag} ({done} > {target}) — "
          f"the tag mixes rounds or a cell size changed; this tool does not reinterpret recorded outcomes. "
          f"Pass a fresh --tag to run.sh for a new measurement.")
if fallback:
    h = remaining_seconds / 3600.0
    print(f"remaining ~{h:.1f} h at the observed mean ({fallback:.0f} s/session), "
          f"~${(spend / done) * max(0, target - done):.2f} more")
else:
    print("remaining: unknown (no completed session yet)")

# Liveness and staleness, so a stall is visible rather than inferred.
alive = subprocess.run(['pgrep', '-f', 'codemode-campaign/(go|run)[.]sh'],
                       capture_output=True, text=True).returncode == 0
stamps = [parse(r.get('ts')) for r in rows]
stamps = [t for t in stamps if t]
if stamps:
    age = (datetime.datetime.now(datetime.timezone.utc) - max(stamps)).total_seconds()
    print(f"process running: {'yes' if alive else 'NO'}   "
          f"last result: {age / 60:.1f} min ago"
          + ("   <-- looks stalled: check the window it runs in" if alive and age > 900 else ""))
else:
    print(f"process running: {'yes' if alive else 'NO'}   no results yet")
PY
