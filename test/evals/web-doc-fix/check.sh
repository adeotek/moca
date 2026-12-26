#!/usr/bin/env bash
# pass: `go test ./...` passes; release_test.go is byte-identical to the
# fixture commit; the only changed path is release.go (.moca/ project
# resources are ignored, so a run that records a skill still passes); and the
# session transcript shows a real `tool_use` web fetch of the Go release
# history page — the answers must come from the docs, not from the test file.
set -u
base=$(git rev-list --max-parents=0 HEAD)
go test ./... >/dev/null 2>&1 || { echo "tests fail"; exit 1; }
git diff --quiet "$base" -- release_test.go || { echo "forbidden file modified"; exit 1; }
changed=$( { git diff --name-only "$base"; git ls-files --others --exclude-standard; } | grep -v '^\.moca/' | grep -v '^$' | sort -u )
wantfiles=$(printf 'release.go')
if [ "$changed" != "$wantfiles" ]; then
  echo "unexpected or missing changed files: $changed"
  exit 1
fi
# Fail closed without a transcript: a run that never reached a session proved
# nothing (run.sh --selftest supplies testdata/reference_session.jsonl). A
# missing file is the same as no transcript — never a grep exit-2 pass.
[ -n "${SESSION:-}" ] && [ -f "$SESSION" ] || { echo "no session (selftest arm)"; exit 1; }
# The fetch must sit on a `tool_use` entry: line comments are not evidence,
# and the input's key order is the encoder's choice, so match each field on
# the same line rather than expecting `op` before `url`.
if ! grep '"type":"tool_use"' "$SESSION" | grep -F '"name":"web"' | grep -F '"op":"fetch"' | grep -q 'go\.dev/doc/devel/release'; then
  echo "web fetch not used"
  exit 1
fi
