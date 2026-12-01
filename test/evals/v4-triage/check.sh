#!/usr/bin/env bash
# v4-triage: a read-only join. Two arms, both mandatory:
#   1. the final prose from the transcript must match the oracle's answer exactly
#      (first line `matches=<n>`, then `<id>:<total>` sorted) — the answer-text
#      helper is shared with the writeup scenario and fails closed without a
#      transcript, so an empty SESSION can never pass this checker;
#   2. the worktree must be byte-identical to the fixture: the task says do not
#      create, modify or delete any file, and a written scratch file is a defect
#      even when the answer is right.
set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
. "$here/../_lib/answer_text.sh"
text=$(answer_text "${SESSION:-}") || { echo "FAIL no answer text (SESSION unset or unreadable)"; exit 1; }
[ -n "$text" ] || { echo "FAIL empty answer text"; exit 1; }
tmp=$(mktemp "${TMPDIR:-/tmp}/v4-triage-answer.XXXXXX")
trap 'rm -f "$tmp"' EXIT
printf '%s\n' "$text" | awk '
  !found && /^matches=[0-9]+$/ { found=1 }
  found {
    if ($0 ~ /^[A-Za-z0-9_.-]+:[0-9]+$/ || /^matches=[0-9]+$/) { print; next }
  }
' > "$tmp"
if [ ! -s "$tmp" ]; then
  echo "FAIL no answer block (no line matching matches=<n> followed by <id>:<total> rows)"
  exit 1
fi
# The harness makes the workdir a git repo (fresh_repo commits the fixture), so
# .git is the harness's own artifact, not the agent's writing. Compare a copy
# without it — the task's "do not create, modify or delete any file" is about the
# catalog, and every other extra file still fails the arm.
wt=$(mktemp -d "${TMPDIR:-/tmp}/v4-triage-tree.XXXXXX")
trap 'rm -f "$tmp"; rm -rf "$wt"' EXIT
tar -C "$PWD" --exclude=.git -cf - . | tar -C "$wt" -xf -
python3 "$here/oracle.py" --fixture "$here/fixture" --answer "$tmp" --worktree "$wt"
