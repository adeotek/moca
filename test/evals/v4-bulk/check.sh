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
python3 "$here/oracle.py" --fixture "$here/fixture" --candidate "$candidate"
