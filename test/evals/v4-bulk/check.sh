#!/usr/bin/env bash
# v4-bulk: the tree is the answer. The oracle is authoritative and lives outside
# the worktree (fixture/verify.py is a workspace convenience only), so this
# checker runs no grading logic of its own — it compares the candidate tree with
# the frozen fixture's expected tree, byte for byte, and fails on anything else.
#
# MOCA_EVAL_REFERENCE=<dir> grades another tree instead of $PWD: the scenario's
# own selftest.sh uses it to prove the checker accepts both references, which the
# generic harness selftest cannot do because it grades runs, not trees.
set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
src=${MOCA_EVAL_REFERENCE:-$PWD}
# The harness workdir is a git repo (fresh_repo commits the fixture); .git is the
# harness's artifact, not the agent's writing, so compare a copy without it. Every
# other stray file still shows up as a difference.
candidate=$(mktemp -d "${TMPDIR:-/tmp}/v4-bulk-tree.XXXXXX")
trap 'rm -rf "$candidate"' EXIT
tar -C "$src" --exclude=.git -cf - . | tar -C "$candidate" -xf -
# The task ships verify.py and requires it to pass; the oracle excludes it from
# the expected tree (it is the workspace's own convenience, not part of the
# answer), so a deleted or rewritten verifier would otherwise pass under a
# correct tree. It must still be there, byte-identical.
if [ ! -f "$candidate/verify.py" ] || ! cmp -s "$here/fixture/verify.py" "$candidate/verify.py"; then
  echo "FAIL verify.py is missing or changed (the task requires python3 verify.py to pass)"
  exit 1
fi
python3 "$here/oracle.py" --fixture "$here/fixture" --candidate "$candidate" || exit 1
# The task's final shape: exactly the two declared summary lines, last. Their
# numbers are not re-derived here — the frozen reference answers disagree with
# the prompt's own counting rule on `untouched`, and resolving that is a
# campaign-shape decision for a new predeclared cohort. A missing or malformed
# pair is a defect this arm catches; the tree oracle remains the authority for
# the answer's content.
if [ -n "${SESSION:-}" ] && [ -r "${SESSION:-}" ]; then
  text=$(bash -c '. "$1"; answer_text "$2"' _ "$here/../_lib/answer_text.sh" "$SESSION") || text=""
  printf '%s\n' "$text" | awk '
    { lines[NR] = $0 }
    END {
      n = 0
      for (i = NR; i >= 1 && n < 2; i--) if (lines[i] != "") last[2 - n++] = lines[i]
      if (n < 2) { print "FAIL the answer has no summary pair"; exit 1 }
      if (last[1] !~ /^updated=[0-9]+ services,[0-9]+ manifest tags$/) {
        print "FAIL the first summary line is not `updated=<n> services,<n> manifest tags`: " last[1]; exit 1
      }
      if (last[2] !~ /^untouched=[0-9]+ services,[0-9]+ legacy entries$/) {
        print "FAIL the second summary line is not `untouched=<n> services,<n> legacy entries`: " last[2]; exit 1
      }
    }' || exit 1
fi
