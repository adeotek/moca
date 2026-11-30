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

echo "v4-bulk selftest: PASS"
