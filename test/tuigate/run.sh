#!/usr/bin/env bash
# TUI gate — drives the built moca TUI in tmux against a scripted provider and
# asserts the codemode activity, navigation, help, restart and codemode-off
# contracts end to end (the codemode activity/navigation/help plan, Task 6 —
# its implementation plan is deleted per the repo rule; `git log -- docs/plans/`
# keeps it). Hermetic: no key, no rtk on the child's PATH, no network beyond
# loopback. Requires tmux (a clear prerequisite failure, never a skip).
#
#   make build && bash test/tuigate/run.sh              # every leg
#   bash test/tuigate/run.sh capture                    # one leg, by name
#   bash test/tuigate/run.sh negative                   # the negative controls
#
# The test's own PASS line is required: `go test -run` alone exits 0 when it
# matches nothing, and a skipped leg is not a passing one.
#
# Overrides: MOCA=<binary> · GATE_DIR=<scratch dir, kept on failure>
#            GATE_LOG=<log path>
set -u
GATE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$GATE/../.." && pwd)"
MOCA="${MOCA:-$REPO/bin/moca}"
GATE_DIR="${GATE_DIR:-${TMPDIR:-/tmp}/moca-tuigate-$$}"
LOG="${GATE_LOG:-$GATE_DIR/run.log}"
if ! command -v go >/dev/null 2>&1; then
  gobin="$(mise where go 2>/dev/null || true)"
  [ -n "${gobin:-}" ] && export PATH="$gobin/bin:$PATH"
fi
if ! command -v go >/dev/null 2>&1; then
  echo "go not found (the mise fallback failed): run mise install and export PATH=\"\$(mise where go)/bin:\$PATH\"" >&2
  exit 2
fi
case "$MOCA" in
  /*) ;;
  *) MOCA="$REPO/$MOCA" ;; # the TUI is launched from a fixture workdir, so a relative path must not survive
esac
[ -x "$MOCA" ] || { echo "build moca first: make build (looked for $MOCA)"; exit 2; }
# A stale binary silently gates the wrong tree: compare bin/moca with the
# sources, the embedded assets (system prompts, the sample config, the builtin
# skills, the codemode runtime) and the module files. *_test.go and testdata
# never enter the binary.
newer="$(find "$REPO/cmd" "$REPO/internal" -type f ! -name '*_test.go' ! -path '*/testdata/*' -newer "$MOCA" -print 2>/dev/null | head -n 1)"
if [ -z "$newer" ]; then
  for f in "$REPO/go.mod" "$REPO/go.sum"; do
    if [ -f "$f" ] && [ "$f" -nt "$MOCA" ]; then newer="$f"; break; fi
  done
fi
if [ -n "$newer" ]; then
  echo "bin/moca is older than the tree ($newer is newer): run make build" >&2
  exit 2
fi
command -v tmux >/dev/null 2>&1 || { echo "tuigate requires tmux (install it; the gate never skips silently)"; exit 2; }

# Every tmux session this run owns starts with this token: the test threads it
# through every session name, and the trap reaps exactly those sessions after
# an abort or a killed test binary (SIGKILL on this script is the one case
# nothing can clean). The token is pid + randomness + time, so concurrent runs
# never share a name and the pre-kill in the harness only reaps a crashed
# earlier process that held the same token.
TUIGATE_SESSION_TOKEN="$$-${RANDOM}${RANDOM}-$(date +%s)"
export TUIGATE_SESSION_TOKEN
SESSION_PREFIX="tuigate-$TUIGATE_SESSION_TOKEN-"
cleanup() {
  tmux list-sessions -F '#{session_name}' 2>/dev/null |
    grep -F -- "$SESSION_PREFIX" |
    while IFS= read -r s; do tmux kill-session -t "$s" 2>/dev/null; done
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -p "$GATE_DIR"

LEG="${1:-}"
case "$LEG" in
  ""|capture|nav|help|restart|off|negative) ;;
  *) echo "unknown leg: $LEG (want capture, nav, help, restart, off or negative)" >&2; exit 2 ;;
esac
if [ -n "$LEG" ]; then
  PATTERN="TestTuigate/$LEG"
else
  PATTERN="TestTuigate"
fi

echo "tuigate: artifacts under $GATE_DIR (log: $LOG)"
cd "$REPO" || exit 2
GATE_DIR="$GATE_DIR" go test -tags tuigate -race -count=1 -v -timeout 900s -run "^$PATTERN$" \
  ./test/tuigate -args -moca "$MOCA" -gatedir "$GATE_DIR" 2>&1 | tee "$LOG"
status=${PIPESTATUS[0]}

if ! grep -qE -- "^[[:space:]]*--- PASS: $PATTERN( |$)" "$LOG"; then
  echo "FAIL: no PASS line for $PATTERN (see $LOG)" >&2
  exit 1
fi
if [ "$status" -ne 0 ]; then
  echo "FAIL: $PATTERN exited $status (see $LOG)" >&2
  exit "$status"
fi
echo "ok: $PATTERN passed"
