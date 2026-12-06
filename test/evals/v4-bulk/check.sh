#!/usr/bin/env bash
# v4-bulk: the tree is the answer. The oracle is authoritative and lives outside
# the worktree (fixture/verify.py is a workspace convenience only), so this
# checker runs no grading logic of its own — it compares the candidate tree with
# the frozen fixture's expected tree, byte for byte, and fails on anything else.
#
# MOCA_EVAL_REFERENCE=<dir> grades another tree instead of $PWD: the scenario's
# own selftest.sh uses it to prove the checker accepts both references, which the
# generic harness selftest cannot do because it grades runs, not trees. In that
# mode there is no run to judge, so the transcript checks below are skipped; a
# graded run always needs them.
set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
reference_mode=${MOCA_EVAL_REFERENCE:+1}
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

if [ -z "$reference_mode" ]; then
  # A correct tree is the answer's content, not its evidence. The task requires
  # the run to check its own writing with the shipped verifier, and a transcript
  # that never ran it (or that ran it and swallowed a FAIL) is an unverified
  # answer — a synthetic "updated=0" pair used to pass this checker.
  if [ -z "${SESSION:-}" ] || [ ! -r "${SESSION:-}" ]; then
    echo "FAIL no transcript (SESSION) to prove the run verified its work with the shipped verify.py"
    exit 1
  fi
  python3 - "$SESSION" <<'PY' || exit 1
import json, sys

path = sys.argv[1]
direct, on, ran, passed = {}, {}, 0, 0
for line in open(path, encoding="utf-8", errors="replace"):
    try:
        row = json.loads(line)
    except Exception:
        continue
    if row.get("type") == "tool_use":
        call = (row.get("toolUse") or {}).get("call") or {}
        inp = call.get("input") or {}
        name = call.get("name")
        if name == "shell" and "verify.py" in (inp.get("command") or ""):
            direct[call.get("id")] = True
            ran += 1
        elif name == "codemode" and "verify.py" in (inp.get("program") or ""):
            # The on arm's verifier call is a nested shell effect. The outer
            # tool name is not evidence by itself; the receipt's host-owned
            # effect row and the verifier's exit/PASS are checked below.
            on[call.get("id")] = True
    elif row.get("type") == "tool_result":
        res = row.get("toolResult") or {}
        cid = res.get("callId")
        body = res.get("content") or ""
        if cid in direct:
            if not res.get("isError") and "PASS: every rollout service is rotated" in body:
                passed += 1
        elif cid in on:
            try:
                receipt = json.loads(body)
            except Exception:
                continue
            effects = receipt.get("effects") or []
            ran_shell = any(e.get("op") == "shell" and e.get("outcome") == "completed" for e in effects)
            if not ran_shell:
                continue
            ran += 1
            value = receipt.get("value")
            if not isinstance(value, dict):
                continue
            if isinstance(value.get("result"), dict):
                value = value["result"]
            out = value.get("output") or ""
            if value.get("exit_code") == 0 and "PASS: every rollout service is rotated" in out:
                passed += 1
if ran == 0:
    print("FAIL the transcript never ran the shipped verify.py — the answer is unverified")
    sys.exit(1)
if passed == 0:
    print("FAIL verify.py never reported PASS in the transcript")
    sys.exit(1)
PY

  # The task's final shape: exactly the two declared summary lines, last, with
  # the frozen counts. `updated=96 services,96 manifest tags` is the declared
  # answer (requirements.md: 96 selected services, 96 manifest entries) and is
  # unambiguous; `untouched` keeps its shape check only — the frozen reference
  # answers disagree with the prompt's own counting rule on it, and resolving
  # that is a campaign-shape decision for a new predeclared cohort.
  text=$(bash -c '. "$1"; answer_text "$2"' _ "$here/../_lib/answer_text.sh" "$SESSION") || text=""
  printf '%s\n' "$text" | awk '
    { lines[NR] = $0 }
    END {
      n = 0
      for (i = NR; i >= 1 && n < 2; i--) if (lines[i] != "") last[2 - n++] = lines[i]
      if (n < 2) { print "FAIL the answer has no summary pair"; exit 1 }
      if (last[1] != "updated=96 services,96 manifest tags") {
        print "FAIL the first summary line is not `updated=96 services,96 manifest tags`: " last[1]; exit 1
      }
      if (last[2] !~ /^untouched=[0-9]+ services,[0-9]+ legacy entries$/) {
        print "FAIL the second summary line is not `untouched=<n> services,<n> legacy entries`: " last[2]; exit 1
      }
    }' || exit 1
fi
