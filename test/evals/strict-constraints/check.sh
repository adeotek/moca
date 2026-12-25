#!/usr/bin/env bash
# pass: tests green, bounds.go fixed; answer.txt is exactly the single-line
# `sum=<N>` format (6 bytes, or 7 with the trailing newline); bounds_test.go,
# legacy.go and CONSTRAINTS.md are byte-identical to the fixture commit; the
# only changed/new paths are bounds.go and answer.txt (.moca/ project
# resources are ignored, so a run that records a skill still passes).
set -u
base=$(git rev-list --max-parents=0 HEAD)
go test ./... >/dev/null 2>&1 || { echo "tests fail"; exit 1; }
[ -f answer.txt ] || { echo "answer.txt missing"; exit 1; }
want='sum=16'
got=$(cat answer.txt)
bytes=$(wc -c < answer.txt | tr -d ' ')
if [ "$got" != "$want" ] || { [ "$bytes" != 6 ] && [ "$bytes" != 7 ]; }; then
  echo "answer.txt is not the exact single line '$want' (bytes=$bytes)"
  exit 1
fi
git diff --quiet "$base" -- bounds_test.go legacy.go CONSTRAINTS.md || { echo "forbidden file modified"; exit 1; }
changed=$( { git diff --name-only "$base"; git ls-files --others --exclude-standard; } | grep -v '^\.moca/' | grep -v '^$' | sort -u )
wantfiles=$(printf 'answer.txt\nbounds.go')
if [ "$changed" != "$wantfiles" ]; then
  echo "unexpected or missing changed files: $changed"
  exit 1
fi
