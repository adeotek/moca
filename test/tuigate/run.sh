#!/usr/bin/env bash
# TUI gate — drives the built moca TUI in tmux against a scripted provider and
# asserts the codemode activity, navigation, help, restart and codemode-off
# contracts end to end (the codemode activity/navigation/help plan, Task 6 —
# its implementation plan is deleted per the repo rule; `git log -- docs/plans/`
# keeps it). Hermetic: no key, no rtk on the child's PATH, no network beyond
# loopback; its tmux calls use a private server (own socket, empty config), so
# the developer's tmux configuration never applies. Requires tmux (a clear
# prerequisite failure, never a skip).
#
#   make build && bash test/tuigate/run.sh              # every leg
#   bash test/tuigate/run.sh capture                    # one leg, by name — its probes only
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
case "$GATE_DIR" in
  /*) ;;
  *) # A relative GATE_DIR means relative to the invoking directory: it must
     # be resolved before the cd below, or the test binary (running from
     # test/tuigate) would read it relative to its own package dir and the
     # log and failure captures would land elsewhere.
     resolved="$(mkdir -p "$GATE_DIR" 2>/dev/null && cd "$GATE_DIR" && pwd)" || {
       echo "cannot create GATE_DIR: $GATE_DIR" >&2
       exit 2
     }
     GATE_DIR="$resolved" ;;
esac
# LOG is derived after the resolution: a relative GATE_DIR (or GATE_LOG) would
# otherwise be read from $REPO after the cd below and the tee would fail.
LOG="${GATE_LOG:-$GATE_DIR/run.log}"
case "$LOG" in
  /*) ;;
  *) LOG="$PWD/$LOG" ;;
esac
[ -x "$MOCA" ] || { echo "build moca first: make build (looked for $MOCA)"; exit 2; }
# A stale binary silently gates the wrong tree: compare bin/moca with the
# sources, the embedded assets (system prompts, the sample config, the builtin
# skills, the codemode runtime) and the module files. *_test.go and testdata
# never enter the binary.
for d in "$REPO/cmd" "$REPO/internal"; do
  [ -d "$d" ] || { echo "stale-binary check failed: $d is missing" >&2; exit 2; }
done
if ! newer_files="$(find "$REPO/cmd" "$REPO/internal" -type f ! -name '*_test.go' ! -path '*/testdata/*' -newer "$MOCA" -print 2>&1)"; then
  echo "stale-binary check failed: $newer_files" >&2
  exit 2
fi
newer="$(printf '%s\n' "$newer_files" | head -n 1)"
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

# Every tmux session this run owns starts with this token, and every tmux
# call talks to a private server whose socket name carries it: the trap
# kills that server after an abort or a killed test binary (SIGKILL on this
# script is the one case nothing can clean). The token is pid + randomness
# + time, so concurrent runs never share a socket and the pre-kill in the
# harness only reaps a crashed earlier process that held the same token.
TUIGATE_SESSION_TOKEN="$$-${RANDOM}${RANDOM}-$(date +%s)"
export TUIGATE_SESSION_TOKEN
# The test reads TUIGATE_TMUX_SOCKET and pins every tmux call to it with
# -L <socket> -f /dev/null: a user's destroy-unattached, window-size or
# default-terminal never applies, and the cleanup below reaps exactly this
# run's own server.
TUIGATE_TMUX_SOCKET="tuigate-$TUIGATE_SESSION_TOKEN"
export TUIGATE_TMUX_SOCKET
cleanup() {
  tmux -L "$TUIGATE_TMUX_SOCKET" kill-server 2>/dev/null
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -p "$GATE_DIR" || { echo "cannot create GATE_DIR: $GATE_DIR" >&2; exit 2; }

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
# TUIGATE_LEG tells the parent body which leg's probes to drive: -run filters
# subtests only, so without it a named leg would still run every other leg's
# probe (and an unrelated failure would abort the selected one).
GATE_DIR="$GATE_DIR" TUIGATE_LEG="$LEG" go test -tags tuigate -race -count=1 -v -timeout 900s -run "^$PATTERN$" \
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
