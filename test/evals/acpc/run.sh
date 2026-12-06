#!/usr/bin/env bash
# ACP rehearsal gate (P0b) — drives the built `moca acp` over stdio against a
# scripted provider (hermetic: no key, no network) and grades the off arm with
# the out-of-worktree v4-bulk / v4-triage oracles.
#
#   make build && bash test/evals/acpc/run.sh
#
# Overrides: MOCA=<binary> to point at a different build.
set -u
GATE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$GATE/../../.." && pwd)"
MOCA="${MOCA:-$REPO/bin/moca}"
if ! command -v go >/dev/null 2>&1; then
  gobin="$(mise where go 2>/dev/null || true)"
  [ -n "${gobin:-}" ] && export PATH="$gobin/bin:$PATH"
fi
command -v python3 >/dev/null 2>&1 || { echo "python3 is required by the v4 fixtures"; exit 2; }
[ -x "$MOCA" ] || { echo "build moca first: make build (looked for $MOCA)"; exit 2; }
cd "$REPO" && go test -tags acprehearsal -count=1 -race -v ./test/evals/acpc -args -moca "$MOCA"
