#!/usr/bin/env bash
# Trajectory-replay gate: build the binary, then replay one synthetic session
# twice on it — identical request bytes, zero prefix breaks, no divergence.
set -euo pipefail
REPO="$(cd "$(dirname "$0")/../../.." && pwd)"
cd "$REPO"
make build >/dev/null
if ! command -v go >/dev/null 2>&1; then
  gobin="$(mise where go 2>/dev/null || true)"
  [ -n "${gobin:-}" ] && export PATH="$gobin/bin:$PATH"
fi
command -v go >/dev/null 2>&1 || { echo "go not found (mise install?)"; exit 2; }
go test -tags replay ./test/evals/replay -count=1
