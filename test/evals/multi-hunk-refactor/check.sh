#!/usr/bin/env bash
# pass: `go test -race ./...` passes; pipeline_test.go is byte-identical to the
# fixture commit; no `DefaultPrecision` / `DefaultCurrency` package-level
# identifier remains in any .go file (a standalone `var` or a grouped `var`
# block; comments do not count); and the run added or left no files outside
# .moca/ (project resources a run may record are ignored).
set -u
base=$(git rev-list --max-parents=0 HEAD)
go test -race ./... >/dev/null 2>&1 || { echo "tests fail"; exit 1; }
git diff --quiet "$base" -- pipeline_test.go || { echo "forbidden file modified"; exit 1; }
# Strip line comments and check whether DefaultPrecision or DefaultCurrency
# still appears as a package-level identifier (standalone or grouped var).
if find . -path './.moca' -prune -o -name '*.go' -print0 | xargs -0 sed 's|//.*||' | grep -qE '\b(DefaultPrecision|DefaultCurrency)\b'; then
  echo "global still present"
  exit 1
fi
# A stray file the run committed is just as much a clean-tree breach as an
# untracked one: both an added committed path and an untracked path fail.
stray=$( { git diff --name-only --diff-filter=A "$base"; git ls-files --others --exclude-standard; } | grep -v '^\.moca/' | grep -v '^$' | sort -u )
if [ -n "$stray" ]; then
  echo "unexpected files: $stray"
  exit 1
fi
