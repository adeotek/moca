#!/usr/bin/env bash
# v4-triage fixture selftest — hermetic, deterministic, no model, no network,
# no spend. Proves the read-only join is well formed, exactly solvable, and
# leaves the tree untouched:
#
#   gen.py is deterministic and the checked-in catalog is current
#   ref/triage.py == oracle --emit, and the answer has one legal spelling
#   the worktree is byte-identical after the join
#   every negative control fails for its intended clause
#
#   bash test/evals/v4-triage/selftest.sh
set -u
# gen.py imports oracle.py to assert the frozen counts; a bytecode cache would
# land beside the fixture and show up as an untracked dir on every run.
export PYTHONDONTWRITEBYTECODE=1
SCEN="$(cd "$(dirname "$0")" && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok: $*"; }

python3 "$SCEN/gen.py" "$TMP/a" >/dev/null || fail "gen.py run 1"
python3 "$SCEN/gen.py" "$TMP/b" >/dev/null || fail "gen.py run 2"
diff -r "$TMP/a" "$TMP/b" >/dev/null || fail "gen.py is not deterministic"
diff -r "$TMP/a" "$SCEN/catalog" >/dev/null || fail "checked-in catalog drifted from gen.py"
pass "generation is deterministic; catalog is current"
[ "$(find "$SCEN/catalog" -name '*.yaml' | wc -l)" = 200 ] || fail "want 200 catalog files"
pass "200 catalog files"

cp -r "$SCEN/catalog" "$TMP/work"
python3 "$SCEN/ref/triage.py" "$TMP/work" >"$TMP/ref.txt" || fail "reference join"
python3 "$SCEN/oracle.py" --fixture "$SCEN/catalog" --emit >"$TMP/want.txt"
diff "$TMP/ref.txt" "$TMP/want.txt" >/dev/null || fail "reference and oracle disagree"
pass "reference and oracle agree"

python3 "$SCEN/oracle.py" --fixture "$SCEN/catalog" --answer "$TMP/ref.txt" || fail "oracle rejected the reference answer"
python3 "$SCEN/oracle.py" --fixture "$SCEN/catalog" --worktree "$TMP/work" || fail "the join changed the worktree"
pass "answer validates and the worktree is untouched"

n="$(head -1 "$TMP/want.txt" | sed 's/^matches=//')"
[ "$n" -eq 41 ] || fail "want exactly the frozen 41 matches, got $n"
pass "$n matches — the frozen answer, more than one page of results"

# The answer extractor is the pass rule's front door and carries its own pin:
# a malformed row must end the block, and a trailing header must not fail a
# correct answer (M15).
bash "$SCEN/extract_test.sh" || fail "the answer extractor's own pin"

# Negative controls: each must fail its own clause.
python3 - "$TMP" <<'PY'
import pathlib, sys
t = pathlib.Path(sys.argv[1])
want = (t / "want.txt").read_text().splitlines()
bad = dict(want=want)
# wrong total on one row
rows = list(want); rows[1] = rows[1].split(":")[0] + ":0"
(t / "neg-sum.txt").write_text("\n".join(rows) + "\n")
# dropped row
(t / "neg-missing.txt").write_text("\n".join(want[:-1]) + "\n")
# extra row
(t / "neg-extra.txt").write_text("\n".join(want + ["node-999:1"]) + "\n")
# wrong header
(t / "neg-header.txt").write_text("\n".join(["matches=1"] + want[1:]) + "\n")
# prose
(t / "neg-prose.txt").write_text("Here are the results:\n" + "\n".join(want) + "\n")
PY
for neg in sum missing extra header prose; do
  python3 "$SCEN/oracle.py" --fixture "$SCEN/catalog" --answer "$TMP/neg-$neg.txt" >/dev/null \
    && fail "negative control $neg was accepted"
  pass "negative control: $neg answer is rejected"
done

echo scratch >"$TMP/work/notes.txt"
python3 "$SCEN/oracle.py" --fixture "$SCEN/catalog" --worktree "$TMP/work" >/dev/null \
  && fail "a scratch file in the worktree was not caught"
pass "negative control: a written worktree is caught"

echo "v4-triage selftest: PASS"
