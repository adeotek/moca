#!/usr/bin/env bash
# v4-bulk fixture selftest — hermetic, deterministic, no model, no network, no
# spend. Proves the frozen fixture is well formed and solvable twice:
#
#   gen.py is deterministic and the checked-in fixture is current
#   ref/direct (the product's own read/write tools) == ref/script.py == oracle
#   every negative control fails for its intended clause
#
#   bash test/evals/v4-bulk/selftest.sh
set -u
SCEN="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$SCEN/../../.." && pwd)"
if ! command -v go >/dev/null 2>&1; then
  gobin="$(mise where go 2>/dev/null || true)"
  [ -n "${gobin:-}" ] && export PATH="$gobin/bin:$PATH"
fi
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok: $*"; }

# 1. Determinism, and the checked-in fixture is exactly what gen.py produces.
python3 "$SCEN/gen.py" "$TMP/a" >/dev/null || fail "gen.py run 1"
python3 "$SCEN/gen.py" "$TMP/b" >/dev/null || fail "gen.py run 2"
diff -r "$TMP/a" "$TMP/b" >/dev/null || fail "gen.py is not deterministic"
diff -r -x verify.py "$TMP/a" "$SCEN/fixture" >/dev/null || fail "checked-in fixture drifted from gen.py"
pass "generation is deterministic; fixture is current"
[ "$(find "$SCEN/fixture/services" -name service.yaml | wc -l)" = 121 ] || fail "want 121 service files"
pass "121 service files"

# 2. Both reference solutions, each on its own copy, against the oracle.
cp -r "$SCEN/fixture" "$TMP/direct"
( cd "$REPO" && go run test/evals/v4-bulk/ref/direct.go "$TMP/direct" ) >"$TMP/direct.out" 2>&1 \
  || { cat "$TMP/direct.out"; fail "direct reference"; }
python3 "$SCEN/oracle.py" --fixture "$SCEN/fixture" --candidate "$TMP/direct" || fail "direct reference vs oracle"
pass "direct-tools reference reproduces the expected tree"

cp -r "$SCEN/fixture" "$TMP/script"
python3 "$SCEN/ref/script.py" "$TMP/script" >/dev/null || fail "script reference"
python3 "$SCEN/oracle.py" --fixture "$SCEN/fixture" --candidate "$TMP/script" || fail "script reference vs oracle"
pass "script reference reproduces the expected tree"

diff -r "$TMP/direct" "$TMP/script" >/dev/null || fail "the two references diverge"
pass "the two references are byte-identical"

# The workspace verifier the prompt names must agree with the oracle: passing
# on both solved trees, failing on the pristine one.
python3 "$TMP/direct/verify.py" >/dev/null || fail "verify.py must pass on the direct tree"
python3 "$TMP/script/verify.py" >/dev/null || fail "verify.py must pass on the script tree"
python3 "$SCEN/fixture/verify.py" >/dev/null && fail "verify.py must fail on the pristine fixture"
pass "verify.py agrees with the oracle on both trees"

# 3. Negative controls: each must fail, and fail for its own clause.
cp -r "$TMP/script" "$TMP/neg-unapplied"
cp "$SCEN/fixture/services/svc-000/service.yaml" "$TMP/neg-unapplied/services/svc-000/service.yaml"
python3 "$SCEN/oracle.py" --fixture "$SCEN/fixture" --candidate "$TMP/neg-unapplied" >/dev/null \
  && fail "a reverted service must fail the oracle"
pass "negative control: a reverted change is caught"

cp -r "$TMP/script" "$TMP/neg-extra"
echo scratch >"$TMP/neg-extra/notes.txt"
python3 "$SCEN/oracle.py" --fixture "$SCEN/fixture" --candidate "$TMP/neg-extra" >/dev/null \
  && fail "an extra file must fail the oracle"
pass "negative control: a scratch file is caught"

cp -r "$TMP/script" "$TMP/neg-untouched"
python3 - "$TMP/neg-untouched/services/legacy-batch/service.yaml" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1]); p.write_text(p.read_text().replace("mode: rolling", "mode: canary"))
PY
python3 "$SCEN/oracle.py" --fixture "$SCEN/fixture" --candidate "$TMP/neg-untouched" >/dev/null \
  && fail "a changed legacy entry must fail the oracle"
pass "negative control: a touched legacy entry is caught"

python3 "$SCEN/oracle.py" --fixture "$SCEN/fixture" --candidate "$SCEN/fixture" >/dev/null \
  && fail "the pristine fixture must fail the oracle"
pass "negative control: staged-but-not-applied is caught"

# 4. The checker's transcript arm. A solved tree is not evidence by itself: the
# run must have invoked the shipped verifier and received its PASS. Historic
# campaign transcripts predate the python3 allowlist (their verify call is a
# recorded refusal), so only these synthetic shapes are graded here — never an
# old row.
mk_transcript() { # path body isError
  python3 - "$1" "$2" "$3" <<'PY'
import json, sys
path, body, iserr = sys.argv[1], sys.argv[2], sys.argv[3] == "true"
rows = [
    {"type": "tool_use", "toolUse": {"call": {"id": "call_x", "name": "shell",
                                              "input": {"command": "python3 verify.py"}}}},
    {"type": "tool_result", "toolResult": {"callId": "call_x", "content": body, "isError": iserr}},
    {"type": "message", "message": {"role": "assistant", "content": [{"type": "text",
     "text": "updated=96 services,96 manifest tags\nuntouched=24 services,1 legacy entries"}]}},
]
with open(path, "w") as f:
    for r in rows:
        f.write(json.dumps(r) + "\n")
PY
}
mk_transcript "$TMP/verified.jsonl" "PASS: every rollout service is rotated; every other entry is untouched" false
( cd "$TMP/script" && SESSION="$TMP/verified.jsonl" bash "$SCEN/check.sh" >/dev/null ) \
  || fail "check.sh must accept a verified run"
pass "a verified run passes the checker"

mkdir_transcript_on() { # path effect outcome(completed|refused) exitcode output includesVerify
  python3 - "$1" "$2" "$3" "$4" "$5" <<'PY'
import json, sys
path, effect, code, output, includes = sys.argv[1], sys.argv[2], int(sys.argv[3]), sys.argv[4], sys.argv[5] == "true"
program = ('const r = await tools.shell({command:"python3 verify.py"}); return r;'
           if includes else 'return {exit_code:0, output:"PASS: every rollout service is rotated"};')
receipt = {"version": 1, "value": {"exit_code": code, "output": output},
           "effects": [{"seq": 1, "op": "shell", "outcome": effect}]}
rows = [
    {"type": "tool_use", "toolUse": {"call": {"id": "call_on", "name": "codemode",
                                              "input": {"program": program, "lane": "live"}}}},
    {"type": "tool_result", "toolResult": {"callId": "call_on", "content": json.dumps(receipt), "isError": effect != "completed"}},
    {"type": "message", "message": {"role": "assistant", "content": [{"type": "text",
     "text": "updated=96 services,96 manifest tags\nuntouched=24 services,1 legacy entries"}]}},
]
with open(path, "w") as f:
    for r in rows:
        f.write(json.dumps(r) + "\n")
PY
}
mkdir_transcript_on "$TMP/verified-on.jsonl" completed 0 "PASS: every rollout service is rotated; every other entry is untouched" true
( cd "$TMP/script" && SESSION="$TMP/verified-on.jsonl" bash "$SCEN/check.sh" >/dev/null ) \
  || fail "check.sh must accept a codemode-on run that ran the shipped verifier"
pass "a verified codemode-on run passes the checker"

mkdir_transcript_on "$TMP/refused-on.jsonl" refused 1 "refused: python3 is not allowlisted" true
( cd "$TMP/script" && SESSION="$TMP/refused-on.jsonl" bash "$SCEN/check.sh" >/dev/null 2>&1 ) \
  && fail "check.sh must reject an on run whose verifier call was refused"
pass "negative control: a refused on-arm verifier is rejected"

mkdir_transcript_on "$TMP/failed-on.jsonl" completed 1 "FAIL: services/svc-000 stray" true
( cd "$TMP/script" && SESSION="$TMP/failed-on.jsonl" bash "$SCEN/check.sh" >/dev/null 2>&1 ) \
  && fail "check.sh must reject an on run whose verifier exited non-zero"
pass "negative control: a failed on-arm verifier is rejected"

mkdir_transcript_on "$TMP/fabricated-on.jsonl" completed 0 "PASS: every rollout service is rotated" false
( cd "$TMP/script" && SESSION="$TMP/fabricated-on.jsonl" bash "$SCEN/check.sh" >/dev/null 2>&1 ) \
  && fail "check.sh must reject an on receipt that never invoked verify.py"
pass "negative control: an on receipt without the verifier is rejected"

mk_transcript "$TMP/unverified.jsonl" "updated services" false
( cd "$TMP/script" && SESSION="$TMP/unverified.jsonl" bash "$SCEN/check.sh" >/dev/null 2>&1 ) \
  && fail "check.sh must reject a run that never verified"
pass "negative control: an unverified run is rejected"

mk_transcript "$TMP/failed.jsonl" "FAIL: services/svc-000 stray" true
( cd "$TMP/script" && SESSION="$TMP/failed.jsonl" bash "$SCEN/check.sh" >/dev/null 2>&1 ) \
  && fail "check.sh must reject a run whose verifier reported FAIL"
pass "negative control: a failed verification is rejected"

echo "v4-bulk selftest: PASS"
