#!/usr/bin/env bash
# The funded campaign, one invocation: off arm completes, then the on arm.
# Kept as a file rather than an inline pipeline so the process starts from a
# plain command (no quoting games in whatever supervises it) and so the exact
# run is recorded in the repo. The run order is pre-registered in the manifest's
# note; do not reorder it between arms.
set -u
cd "$(dirname "${BASH_SOURCE[0]}")/../../.." || exit 1
if ! command -v go >/dev/null 2>&1; then
  gopath=$(mise where go 2>/dev/null) || gopath=""
  [ -n "$gopath" ] && PATH="$gopath/bin:$PATH" && export PATH
fi
bash test/evals/codemode-campaign/run.sh --arm off || exit 1
bash test/evals/codemode-campaign/run.sh --arm on
