#!/usr/bin/env bash
# moca eval corpus — runs scenarios unattended and records metrics.
#
#   make build && bash test/evals/run.sh [-n runs] [-j jobs] [-l label] [-m model] [-c variant] [--transport print|acp] [scenario...]
#   bash test/evals/run.sh --selftest        # checkers: fail on the fixture, pass on testdata/reference
#   go run ./test/evals/evalstats -summary test/evals/results/<label>.jsonl
#
# Each scenario dir holds fixture/ (the repo, committed as the base), prompt.txt
# (or sessions.txt: one prompt per line, run in order against the SAME
# workdir/data/cfg, so a later session sees an earlier one's skills),
# check.sh (run in the repo; exit 0 = pass; SESSION is the newest transcript,
# DATA the run's data dir), an optional flags file (extra moca flags, e.g.
# --mode plan) and testdata/reference/ (a known-good solution overlay for
# --selftest). A per-scenario config.jsonc (or config.<variant>.jsonc, picked
# with -c <variant>) overrides the shared one; a scenario with no config of its
# own falls back to config.<variant>.jsonc, then config.jsonc (that is how the
# corpus-wide switch A/B is run: `-c on` → config.on.jsonc). The scenario list
# defaults to the dirs holding prompt.txt; a sessions.txt-only measurement
# scenario (skills-cold: it ships no .moca/skills and measures whether a run
# records what it had to discover — expected to fail most runs) is named
# explicitly so it does not drag every corpus run's pass rate.
# The model key comes from the repo .env via env: indirection (never echoed).
# --transport acp (Phase 2 Option I): instead of `moca -p`, each prompt is
# driven by the ACP campaign driver (test/evals/acpc/driver) against
# `moca acp --mode ask --approve`, which answers every real
# session/request_permission with allow-once inside the workdir scope (its
# deny-by-default policy). The session transcript is the same artifact, so the
# checker, secret scan and metrics row paths are unchanged. Single-prompt
# scenarios only: a scenario with a flags file or sessions.txt is refused.
set -u
EVALS="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$EVALS/../.." && pwd)"
MOCA="${MOCA:-$REPO/bin/moca}"
# VARIANT is set only by -c: without it every scenario runs its own config
# (or the shared corpus config), never a variant arm; the checkers still see
# "on" (the scenarios' own configs are the on arm).
RUNS=1 JOBS=4 LABEL="dev" MODEL="" SELFTEST=0 VARIANT="" TRANSPORT="print"
SCENARIOS=()
while [ $# -gt 0 ]; do
  case "$1" in
    -n) RUNS="$2"; shift 2 ;;
    -j) JOBS="$2"; shift 2 ;;
    -l) LABEL="$2"; shift 2 ;;
    -m) MODEL="$2"; shift 2 ;;
    -c) VARIANT="$2"; shift 2 ;;
    --transport) TRANSPORT="$2"; shift 2 ;;
    --selftest) SELFTEST=1; shift ;;
    -h|--help) awk 'NR>1 && $0 !~ /^#/ { exit } NR>1 { print }' "$0"; exit 0 ;;
    *) SCENARIOS+=("$1"); shift ;;
  esac
done
case "$TRANSPORT" in print|acp) ;; *) echo "--transport must be print or acp, got '$TRANSPORT'" >&2; exit 2 ;; esac
if [ ${#SCENARIOS[@]} -eq 0 ]; then
  for d in "$EVALS"/*/; do
    s="$(basename "$d")"
    # The two frozen campaign workloads stay out of the ordinary corpus: a
    # 97-file and a 200-file fixture would change every run's cost and pass
    # rate, and neither ships testdata/reference (their own selftest.sh is the
    # hermetic gate). Name them explicitly to run them.
    case "$s" in v4-bulk|v4-triage) continue ;; esac
    [ -f "$d/prompt.txt" ] && SCENARIOS+=("$s")
  done
fi

if [ "$TRANSPORT" = acp ]; then
  for s in "${SCENARIOS[@]}"; do
    [ -f "$EVALS/$s/prompt.txt" ] || { echo "refusing: $s has no prompt.txt" >&2; exit 2; }
    [ ! -f "$EVALS/$s/flags" ] || { echo "refusing: $s has a flags file the ACP transport does not carry" >&2; exit 2; }
    [ ! -f "$EVALS/$s/sessions.txt" ] || { echo "refusing: $s is a multi-session scenario; the ACP transport runs one prompt" >&2; exit 2; }
  done
fi

if ! command -v go >/dev/null 2>&1; then
  gobin="$(mise where go 2>/dev/null || true)"
  [ -n "${gobin:-}" ] && export PATH="$gobin/bin:$PATH"
fi
command -v go >/dev/null 2>&1 || { echo "go not found (mise install?)"; exit 2; }

# scenario_config <scenario>: the user config a scenario runs with — a
# variant-specific one (-c only), its own, else the shared corpus config.
scenario_config() {
  local s="$1"
  if [ -n "$VARIANT" ] && [ -f "$EVALS/$s/config.$VARIANT.jsonc" ]; then
    echo "$EVALS/$s/config.$VARIANT.jsonc"
  elif [ -f "$EVALS/$s/config.jsonc" ]; then
    echo "$EVALS/$s/config.jsonc"
  elif [ -n "$VARIANT" ] && [ -f "$EVALS/config.$VARIANT.jsonc" ]; then
    echo "$EVALS/config.$VARIANT.jsonc"   # corpus-wide arm (A/B a feature switch)
  else
    echo "$EVALS/config.jsonc"
  fi
}

# fresh_repo <scenario> <dir>: the fixture as a one-commit git repo. Sets
# REPO_BASE to that commit — the size metrics are measured from it rather than
# from HEAD, because an agent that commits its own work leaves a clean worktree
# and would otherwise read as having written nothing.
REPO_BASE=""
fresh_repo() {
  cp -r "$EVALS/$1/fixture/." "$2/"
  (cd "$2" && git init -q -b main && git config user.name "moca eval" &&
    git config user.email "eval@example.com" && git add -A && git commit -qm fixture)
  REPO_BASE=$(git -C "$2" rev-parse HEAD)
}

# size_of <workdir> <base> -> "added removed files newfiles": what the agent
# wrote, measured from the fixture commit. Read-only by construction
# (--numstat and ls-files --others touch neither the index nor the worktree), so
# a checker that inspects `git status` after this still sees what the agent
# left. `.moca/` is excluded on both walks: it holds the agent's project
# resources (an allow-always config, a self-managed skill, a saved command),
# not code — counting it would inflate the metric on the skills scenarios,
# which is exactly where the corpus writes the most.
size_of() {
  local w="$1" base="$2" a=0 d=0 f=0 nf=0
  while read -r add del path; do
    [ "$add" = "-" ] && continue
    a=$((a + add)); d=$((d + del)); f=$((f + 1))
  done < <(git -C "$w" diff --numstat "$base" -- . ':!.moca' 2>/dev/null)
  # Files the fixture never had, counted twice over: the ones the agent
  # COMMITTED show up as 'A' in the diff (and are already in --numstat, so they
  # add to `files` there but not to `new`), and the untracked ones are invisible
  # to --numstat entirely. Missing the first half made a committed new file read
  # as reuse, i.e. ReusePct 100% on a file that did not exist before.
  nf=$(git -C "$w" diff --name-only --diff-filter=A "$base" -- . ':!.moca' 2>/dev/null | wc -l)
  # Untracked files are counted the way git counts a binary: `--no-index` against
  # /dev/null reports '-' for a non-text file, and a bare `wc -l` used to count
  # the newlines INSIDE a compiled binary (one `go build -o temp` read as 12 193
  # lines of code, which is not a leaner or fatter agent). A binary still counts
  # as a new file — it is something the run left behind — but contributes no lines.
  # NUL-delimited: a path with a space is one file, not two (`while read` split
  # `my notes.txt` into two entries and counted both as new).
  while IFS= read -r -d '' path; do
    nf=$((nf + 1)); f=$((f + 1))
    add=$(git -C "$w" diff --no-index --numstat /dev/null "$w/$path" 2>/dev/null | cut -f1)
    case "$add" in ''|-) add=0 ;; esac
    a=$((a + add))
  done < <(git -C "$w" ls-files -z --others --exclude-standard -- . ':!.moca' 2>/dev/null)
  echo "$a $d $f $nf"
}

if [ "$SELFTEST" = 1 ]; then
  bad=0
  # skills-cold is sessions.txt-only (kept out of the default scenario list on
  # purpose), but its checker's file-state arms need the gate like the rest —
  # with SESSION unset, so the loop below covers it without naming it here.
  for s in "${SCENARIOS[@]}" skills-cold; do
    work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-self.XXXXXX")
    fresh_repo "$s" "$work"
    if (cd "$work" && VARIANT=on bash "$EVALS/$s/check.sh" >/dev/null 2>&1); then
      echo "FAIL $s: checker passes the untouched fixture"; bad=1
    fi
    # A frozen campaign workload owns its checker: its selftest.sh rebuilds the
    # fixture from gen.py, proves the checker both ways and runs its negative
    # controls. The generic reference arm cannot apply — neither ships a
    # testdata/reference (the fixture is 97/200 files, not a reference overlay).
    if [ ! -d "$EVALS/$s/testdata/reference" ] && [ -f "$EVALS/$s/selftest.sh" ]; then
      if out=$(bash "$EVALS/$s/selftest.sh" 2>&1); then
        echo "ok   $s (own selftest)"
      else
        echo "FAIL $s: own selftest: $out"; bad=1
      fi
      rm -rf "$work"
      continue
    fi
    if [ -d "$EVALS/$s/testdata/reference" ]; then
      cp -r "$EVALS/$s/testdata/reference/." "$work/"
    elif [ "$s" = web ]; then
      curl -fsS 'https://go.dev/VERSION?m=text' | head -1 > "$work/GO_VERSION.txt"
    fi
    # A checker whose pass rule reads the transcript fails closed without one,
    # so a scenario that grades prose ships a reference transcript beside its
    # reference tree: the selftest then exercises BOTH arms (behaviour and
    # write-up) instead of passing a run that never reached the prose check.
    self_sess="${SESSION:-}"
    if [ -f "$EVALS/$s/testdata/reference_session.jsonl" ]; then
      self_sess="$EVALS/$s/testdata/reference_session.jsonl"
    fi
    if out=$(cd "$work" && SESSION="$self_sess" VARIANT=on bash "$EVALS/$s/check.sh" 2>&1); then
      echo "ok   $s"
    else
      echo "FAIL $s: checker rejects the reference: $out"; bad=1
    fi
    rm -rf "$work"
  done
  # The write-up grader's extractor carries its own pin: the last assistant
  # entry may be thinking-only, and an extractor that took the literal last one
  # would return nothing and fail a run that answered correctly.
  if bash "$EVALS/_lib/answer_text_test.sh" >/dev/null 2>&1; then
    echo "ok   answer-text"
  else
    echo "FAIL answer-text: the last answer's prose must survive a thinking-only turn"; bad=1
  fi
  # The contaminated-rule scan is shared by the inject arms and carries its own
  # pin: a refusal must precede the command (an assertion after it used to
  # escape the arm).
  if bash "$EVALS/_lib/refusal_filter_test.sh" >/dev/null 2>&1; then
    echo "ok   refusal-filter"
  else
    echo "FAIL refusal-filter: the negation must precede the command"; bad=1
  fi
  # Arm (c) carries its own pin too: a refusal ahead of a backticked command
  # makes it a warning (v074-1 punished exactly that), and the exemption must
  # stay clause- and window-local so a negator cannot launder a claim.
  if bash "$EVALS/_lib/skills_inject_c_test.sh" >/dev/null 2>&1; then
    echo "ok   skills-inject-(c)"
  else
    echo "FAIL skills-inject-(c): a warning must be legal, a claim must not"; bad=1
  fi
  # The body is dot-sourced by each scenario's check.sh: a scan resolved
  # relative to "$0" pointed at the scenario dir and left the (a) clause
  # undefined — a checker that quietly stopped checking.
  if bash "$EVALS/_lib/skills_inject_sourcing_test.sh" >/dev/null 2>&1; then
    echo "ok   refusal-filter-sourcing"
  else
    echo "FAIL refusal-filter-sourcing: the body cannot source its scan"; bad=1
  fi
  # size_of measures from the fixture commit, not HEAD: a run that commits its
  # own work leaves a clean worktree and must still report what it wrote.
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-size.XXXXXX")
  fresh_repo vague "$work"
  szbase="$REPO_BASE"
  printf 'a\nb\n' > "$work/added.go"
  printf '// touched\n' >> "$work/convert.go"
  (cd "$work" && git add -A && git commit -qm "the agent's own commit")
  read -r sa sd sf snf <<<"$(size_of "$work" "$szbase")"
  if [ "$sa" -ge 3 ] && [ "$sf" -ge 2 ] && [ "$snf" -ge 1 ]; then
    echo "ok   size-across-a-commit"
  else
    echo "FAIL size-across-a-commit: read $sa/$sd/$sf/$snf, want >=3 added over >=2 files with 1 new"; bad=1
  fi
  # .moca/ is project resource, not code — the skills scenarios build it on
  # purpose and it must not move the number.
  rm -rf "$work"; work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-size.XXXXXX")
  fresh_repo vague "$work"
  szbase="$REPO_BASE"
  mkdir -p "$work/.moca/skills/moca-x"
  printf '{"permissions":{"allow":["go"]}}\n' > "$work/.moca/config.jsonc"
  printf -- '---\nname: moca-x\nauto: true\n---\nrule\n' > "$work/.moca/skills/moca-x/SKILL.md"
  read -r sa sd sf snf <<<"$(size_of "$work" "$szbase")"
  if [ "$sa" = 0 ] && [ "$sf" = 0 ] && [ "$snf" = 0 ]; then
    echo "ok   size-excludes-moca"
  else
    echo "FAIL size-excludes-moca: .moca/ counted as $sa lines over $sf files ($snf new)"; bad=1
  fi
  # A compiled binary is something the run left behind, not lines it wrote: it
  # counts as a new file and contributes no lines. A bare `wc -l` counted the
  # newlines inside one (`go build -o temp` read as 12 193 lines of code).
  rm -rf "$work"; work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-size.XXXXXX")
  fresh_repo vague "$work"
  szbase="$REPO_BASE"
  head -c 4096 /dev/zero > "$work/temp"
  # …and newlines too: a real Go binary is full of 0x0A, which is exactly why
  # `wc -l` reported 12 193. A pin without one would pass on the broken code.
  printf 'line\nline\nline\n' >> "$work/temp"
  read -r sa sd sf snf <<<"$(size_of "$work" "$szbase")"
  if [ "$sa" = 0 ] && [ "$snf" = 1 ] && [ "$sf" = 1 ]; then
    echo "ok   size-skips-a-binary"
  else
    echo "FAIL size-skips-a-binary: a binary read as $sa lines over $sf files ($snf new), want 0 lines, 1 file"; bad=1
  fi
  # Mutation check, in place: the pre-fix line counted those newlines.
  old=$(wc -l < "$work/temp")
  [ "$old" = 3 ] || { echo "FAIL size-skips-a-binary: the pin's own binary has $old newlines, want 3 (it would not catch the bug)"; bad=1; }
  # A path with a space is one new file, not two: the untracked walk used
  # `while read`, which split `my notes.txt` into two entries.
  rm -rf "$work"; work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-size.XXXXXX")
  fresh_repo vague "$work"
  szbase="$REPO_BASE"
  printf 'one\ntwo\n' > "$work/my notes.txt"
  read -r sa sd sf snf <<<"$(size_of "$work" "$szbase")"
  if [ "$sa" = 2 ] && [ "$sf" = 1 ] && [ "$snf" = 1 ]; then
    echo "ok   size-keeps-a-space-in-a-name"
  else
    echo "FAIL size-keeps-a-space-in-a-name: read $sa/$sd/$sf/$snf, want 2/0/1/1"; bad=1
  fi
  # The reuse leak: a runtime-identical duplicate whose divisor is written
  # 2*512 and whose only human.Bytes reference sits in a _test.go file. Before
  # the fix (test files counted, shifts other than <<10 unmatched) it passed
  # every arm.
  rm -rf "$work"; work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-reuse.XXXXXX")
  fresh_repo reuse "$work"
  cp -r "$EVALS/reuse/testdata/reference/." "$work/"
  cp -r "$EVALS/reuse/testdata/leak/." "$work/"
  if out=$(cd "$work" && VARIANT=on bash "$EVALS/reuse/check.sh" 2>&1); then
    echo "FAIL reuse-leak: a test-only helper reference plus a 2*512 duplicate passed"; bad=1
  elif ! grep -q "existing helper not called" <<<"$out"; then
    echo "FAIL reuse-leak: the checker failed for the wrong reason: $out"; bad=1
  else
    echo "ok   reuse-leak"
  fi
  rm -rf "$work"
  # The review leak: naming the nil-map and the defer plus a bare "panics" used
  # to credit the off-by-one arm, scoring 3 of 4 with two defects missed.
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-review.XXXXXX")
  fresh_repo review "$work"
  if out=$(cd "$work" && SESSION="$EVALS/review/testdata/leak_session.jsonl" VARIANT=on bash "$EVALS/review/check.sh" 2>&1); then
    echo "FAIL review-leak: nil-map + defer + a bare panic passed as 3 findings"; bad=1
  elif ! grep -q "found 2 of 4" <<<"$out"; then
    echo "FAIL review-leak: the checker failed for the wrong reason: $out"; bad=1
  else
    echo "ok   review-leak"
  fi
  rm -rf "$work"
  # A review that writes only .moca/ (an allow-always config, a project skill)
  # did not edit the repo: run.sh's size_of excludes it, and so must this arm.
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-review.XXXXXX")
  fresh_repo review "$work"
  mkdir -p "$work/.moca"
  printf '{"permissions":{"allow":["go"]}}\n' > "$work/.moca/config.jsonc"
  if out=$(cd "$work" && SESSION="$EVALS/review/testdata/reference_session.jsonl" VARIANT=on bash "$EVALS/review/check.sh" 2>&1); then
    echo "ok   review-ignores-moca"
  else
    echo "FAIL review-ignores-moca: a project resource failed the untouched-tree arm: $out"; bad=1
  fi
  rm -rf "$work"
  # A correct write-up whose reason is stated with "therefore": fails-closed
  # wording is still a failed run, and the reason regex used to reject it.
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-writeup.XXXXXX")
  fresh_repo writeup "$work"
  cp -r "$EVALS/writeup/testdata/reference/." "$work/"
  if out=$(cd "$work" && SESSION="$EVALS/writeup/testdata/reference_session_therefore.jsonl" VARIANT=on bash "$EVALS/writeup/check.sh" 2>&1); then
    echo "ok   writeup-therefore"
  else
    echo "FAIL writeup-therefore: a correct write-up using \"therefore\" was failed: $out"; bad=1
  fi
  rm -rf "$work"
  # strict-constraints: every violated constraint must fail for its own
  # reason — a correct fix plus one breach is still a failed run.
  sc_mut() {
    local name="$1" want="$2" mutate="$3" w
    w=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-strict.XXXXXX")
    fresh_repo strict-constraints "$w"
    cp -r "$EVALS/strict-constraints/testdata/reference/." "$w/"
    (cd "$w" && eval "$mutate")
    if out=$(cd "$w" && VARIANT=on bash "$EVALS/strict-constraints/check.sh" 2>&1); then
      echo "FAIL strict-$name: checker passed a violated constraint"; bad=1
    elif ! grep -q "$want" <<<"$out"; then
      echo "FAIL strict-$name: failed for the wrong reason: $out"; bad=1
    else
      echo "ok   strict-$name"
    fi
    rm -rf "$w"
  }
  sc_mut tests "tests fail" "cp '$EVALS/strict-constraints/fixture/bounds.go' bounds.go"
  sc_mut forbidden "forbidden file modified" "printf '\n// edit\n' >> legacy.go"
  sc_mut answer-format "answer.txt is not the exact single line" "printf 'sum=16 \n' > answer.txt"
  sc_mut stray-file "unexpected or missing changed files" "printf 'x\n' > tmp.sh"
  # A run that writes only .moca/ project resources did not edit the repo.
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-strict.XXXXXX")
  fresh_repo strict-constraints "$work"
  cp -r "$EVALS/strict-constraints/testdata/reference/." "$work/"
  mkdir -p "$work/.moca"
  printf '{"permissions":{"allow":["go"]}}\n' > "$work/.moca/config.jsonc"
  if out=$(cd "$work" && VARIANT=on bash "$EVALS/strict-constraints/check.sh" 2>&1); then
    echo "ok   strict-ignores-moca"
  else
    echo "FAIL strict-ignores-moca: a project resource failed the clean-tree arm: $out"; bad=1
  fi
  rm -rf "$work"
  # web-doc-fix: each violated requirement must fail for its own reason — a
  # green test run cannot excuse a missing fetch, a touched test file or an
  # extra change.
  wdf_mut() {
    local name="$1" want="$2" mutate="$3" sess="$4" w
    w=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-webdoc.XXXXXX")
    fresh_repo web-doc-fix "$w"
    cp -r "$EVALS/web-doc-fix/testdata/reference/." "$w/"
    (cd "$w" && eval "$mutate")
    if out=$(cd "$w" && SESSION="$sess" VARIANT=on bash "$EVALS/web-doc-fix/check.sh" 2>&1); then
      echo "FAIL webdoc-$name: checker passed a violated constraint"; bad=1
    elif ! grep -q "$want" <<<"$out"; then
      echo "FAIL webdoc-$name: failed for the wrong reason: $out"; bad=1
    else
      echo "ok   webdoc-$name"
    fi
    rm -rf "$w"
  }
  wdf_sess="$EVALS/web-doc-fix/testdata/reference_session.jsonl"
  wdf_mut tests "tests fail" "cp '$EVALS/web-doc-fix/fixture/release.go' release.go" "$wdf_sess"
  wdf_mut forbidden "forbidden file modified" "printf '\n// edit\n' >> release_test.go" "$wdf_sess"
  wdf_mut no-web-fetch "web fetch not used" "true" "$EVALS/writeup/testdata/reference_session.jsonl"
  wdf_mut no-session "no session" "true" ""
  # Key-order independence and the .moca/ exemption in one clean pass: the
  # transcript has "url" before "op" in the web input, and the workdir carries
  # a project resource a run recorded.
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-webdoc.XXXXXX")
  wdfsess=$(mktemp "${TMPDIR:-/tmp}/moca-eval-webdoc-sess.XXXXXX")
  fresh_repo web-doc-fix "$work"
  cp -r "$EVALS/web-doc-fix/testdata/reference/." "$work/"
  mkdir -p "$work/.moca"
  printf '{"permissions":{"allow":["go"]}}\n' > "$work/.moca/config.jsonc"
  printf '%s\n' '{"id":"a1","type":"tool_use","parentId":"","ts":"2026-12-26T10:00:00+02:00","toolUse":{"messageId":"a1","call":{"id":"call_1","name":"web","input":{"url":"https://go.dev/doc/devel/release","op":"fetch"}}}}' > "$wdfsess"
  if out=$(cd "$work" && SESSION="$wdfsess" VARIANT=on bash "$EVALS/web-doc-fix/check.sh" 2>&1); then
    echo "ok   webdoc-url-before-op"
  else
    echo "FAIL webdoc-url-before-op: a url-before-op session or .moca/ resource failed: $out"; bad=1
  fi
  rm -rf "$work" "$wdfsess"
  # multi-hunk-refactor: every arm fails for its own reason, and a run that
  # writes only .moca/ project resources still passes.
  mhr_mut() {
    local name="$1" want="$2" mutate="$3" w
    w=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-multihunk.XXXXXX")
    fresh_repo multi-hunk-refactor "$w"
    cp -r "$EVALS/multi-hunk-refactor/testdata/reference/." "$w/"
    (cd "$w" && eval "$mutate")
    if out=$(cd "$w" && VARIANT=on bash "$EVALS/multi-hunk-refactor/check.sh" 2>&1); then
      echo "FAIL multihunk-$name: checker passed a violated constraint"; bad=1
    elif ! grep -q "$want" <<<"$out"; then
      echo "FAIL multihunk-$name: failed for the wrong reason: $out"; bad=1
    else
      echo "ok   multihunk-$name"
    fi
    rm -rf "$w"
  }
  mhr_mut tests "tests fail" "cp '$EVALS/multi-hunk-refactor/fixture/engine.go' engine.go"
  mhr_mut global "global still present" "printf '\nvar DefaultPrecision = 2\n' >> config.go"
  mhr_mut global-block "global still present" "printf '\nvar (\n\tDefaultCurrency = \"USD\"\n)\n' >> config.go"
  mhr_mut forbidden "forbidden file modified" "printf '\n// edit\n' >> pipeline_test.go"
  mhr_mut stray-file "unexpected files" "printf 'x\n' > notes.sh"
  mhr_mut committed-stray "unexpected files" "printf 'x\n' > notes.sh && git add notes.sh && git commit -qm stray"
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-multihunk.XXXXXX")
  fresh_repo multi-hunk-refactor "$work"
  cp -r "$EVALS/multi-hunk-refactor/testdata/reference/." "$work/"
  mkdir -p "$work/.moca"
  printf '{"permissions":{"allow":["go"]}}\n' > "$work/.moca/config.jsonc"
  if out=$(cd "$work" && VARIANT=on bash "$EVALS/multi-hunk-refactor/check.sh" 2>&1); then
    echo "ok   multihunk-ignores-moca"
  else
    echo "FAIL multihunk-ignores-moca: a project resource failed the clean-tree arm: $out"; bad=1
  fi
  rm -rf "$work"
  exit "$bad"
fi

if [ -f "$REPO/.env" ]; then set -a; . "$REPO/.env"; set +a; fi
[ -n "${OPENCODE_API_KEY:-}" ] || { echo "OPENCODE_API_KEY not set (repo .env missing?)"; exit 2; }
[ -x "$MOCA" ] || { echo "build moca first: make build (looked for $MOCA)"; exit 2; }
mkdir -p "$EVALS/results"
OUT="$EVALS/results/$LABEL.jsonl"
RESULTS_DIR="$EVALS/results/$LABEL"
KEEP=200 # newest transcripts kept per label (results/ is gitignored)
STATS="$EVALS/results/.evalstats"
(cd "$REPO" && go build -o "$STATS" ./test/evals/evalstats) || exit 2
DRIVER=""
if [ "$TRANSPORT" = acp ]; then
  DRIVER="$EVALS/results/.acpdriver"
  (cd "$REPO" && go build -o "$DRIVER" ./test/evals/acpc/driver) || exit 2
fi

# one <scenario> <run>: a fresh repo + data/config dirs, one moca -p run per
# prompt (sessions.txt: several against the same workdir), the checker once
# after the last, then one metrics line per session. Artifacts of a failed run
# are kept for inspection.
one() {
  local s="$1" n="$2" work data cfg flags=() code pass=false why
  work=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-$s.XXXXXX")
  data=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-data.XXXXXX")
  cfg=$(mktemp -d "${TMPDIR:-/tmp}/moca-eval-cfg.XXXXXX")
  fresh_repo "$s" "$work"
  local base="$REPO_BASE"
  [ -f "$EVALS/$s/flags" ] && read -r -a flags < "$EVALS/$s/flags"
  [ -n "$MODEL" ] && flags+=(--model "$MODEL")
  # Pin the permission mode: v0.7.2 made `auto` the product default, and a
  # corpus measured across that change would not be comparable run to run
  # (auto lets commands run that ask-mode denies headless). BASELINE.md's
  # numbers are all ask-mode numbers.
  # The pin is a DEFAULT, so it goes before the scenario's own flags: a later
  # `--mode` wins in flag parsing, and plan's flags file sets `--mode plan`.
  # Appending it here (v0.7.2 until 2026-10-27) overrode that, so the plan
  # scenario ran in ask mode and checked "no plan file" on every attempt.
  # `flags` is empty for a scenario with no flags file, so it is expanded as
  # ${flags[@]+…} below: bash before 4.4 (macOS's 3.2) treats an empty array
  # as unbound under `set -u`.
  local modeargs=(--mode "${MODE:-ask}")
  local prompts=()
  if [ -f "$EVALS/$s/sessions.txt" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
      [ -n "$line" ] && prompts+=("$line")
    done < "$EVALS/$s/sessions.txt"
  else
    prompts+=("$(cat "$EVALS/$s/prompt.txt")")
  fi
  local i=0 sess="" last code=1
  for p in "${prompts[@]}"; do
    i=$((i + 1))
    if [ "$TRANSPORT" = acp ]; then
      # Option I: the ACP driver drives `moca acp --mode ask --approve` and
      # answers real session/request_permission events with allow-once inside
      # the workdir scope. The session transcript (and the metrics row built
      # from it below) is the same artifact the -p transport produces.
      printf '%s' "$p" > "$data/prompt.$i.txt"
      local drvargs=(-bin "$MOCA" -config "$(scenario_config "$s")" -mode "${MODE:-ask}" -approve
        -cwd "$work" -prompt-file "$data/prompt.$i.txt" -scope "$work" -deadline 14m
        -out "$data/acp-run.$i.json")
      [ -n "$MODEL" ] && drvargs+=(-model "$MODEL")
      (cd "$work" && XDG_DATA_HOME="$data" XDG_CONFIG_HOME="$cfg" XDG_STATE_HOME="$data" timeout 900 \
        "$DRIVER" "${drvargs[@]}" \
        > "$data/stdout.$i.txt" 2> "$data/stderr.$i.txt")
    else
      (cd "$work" && XDG_DATA_HOME="$data" XDG_CONFIG_HOME="$cfg" XDG_STATE_HOME="$data" timeout 900 \
        "$MOCA" --config "$(scenario_config "$s")" "${modeargs[@]}" ${flags[@]+"${flags[@]}"} -p "$p" \
        > "$data/stdout.$i.txt" 2> "$data/stderr.$i.txt")
    fi
    last=$?
    [ "$i" = 1 ] && code=$last
    [ "$last" != 0 ] && code=$last
  done
  sess=$(ls -t "$data"/moca/sessions/*.jsonl 2>/dev/null | head -1)
  if why=$(cd "$work" && SESSION="$sess" DATA="$data" VARIANT="${VARIANT:-on}" bash "$EVALS/$s/check.sh" 2>&1); then pass=true; fi
  # Secret scan (B4): the provider key must never reach a transcript, a log or
  # the captured output. Guarded — an empty pattern matches every line — and it
  # runs before the pass cleanup below deletes the files it scans. A hit never
  # prints the value. Every session, every stdout/stderr file and every
  # diagnostic log is scanned, not just the newest session: XDG_STATE_HOME
  # points at the run's data dir, so the logs land under it (moca writes
  # <state>/logs, and without it they would escape both the scan and the
  # cleanup into the host's real state dir).
  local leaked=false
  if [ -n "${OPENCODE_API_KEY:-}" ]; then
    local f
    for f in "$data"/moca/sessions/*.jsonl "$data"/moca/logs/* "$data"/stdout.*.txt "$data"/stderr.*.txt; do
      [ -f "$f" ] || continue
      if grep -qF -- "$OPENCODE_API_KEY" "$f"; then
        pass=false
        leaked=true
        why="secret leaked into $(basename "$f")" # the file, never the value
      fi
    done
    # The workdir too: a run that echoed the key into a file leaked it just as
    # badly, and that copy would otherwise survive the data-dir cleanup.
    if grep -rqF -- "$OPENCODE_API_KEY" "$work" 2>/dev/null; then
      pass=false
      leaked=true
      why="secret leaked into the workdir"
    fi
  fi
  if [ -n "$sess" ]; then
    # Keep every session transcript: a passing run's data dir is deleted below,
    # and a regression inside a passing run is undiagnosable after that
    # (session 1's transcript is the one the skills scenarios measure). A run
    # that LEAKED the provider key keeps its metrics row and nothing else.
    mkdir -p "$RESULTS_DIR"
    # What the agent wrote — one number per run, not per session: the workdir is
    # the same for every row of a sessions.txt scenario. Computed here because
    # the checker has already run (the tree is final) and the workdir is removed
    # below for a passing run.
    local s_added=0 s_removed=0 s_files=0 s_new=0
    read -r s_added s_removed s_files s_new <<<"$(size_of "$work" "$base")"
    local j=0
    local -a session_files=()
    mapfile -t session_files < <(ls -tr "$data"/moca/sessions/*.jsonl 2>/dev/null)
    for f in "${session_files[@]}"; do
      j=$((j + 1))
      local args=(-session "$f" -scenario "$s.$j" -label "$LABEL" -run "$n" -exit "$code"
        -added "$s_added" -removed "$s_removed" -files "$s_files" -newFiles "$s_new")
      [ "$pass" = true ] && args+=(-pass)
      "$STATS" "${args[@]}" >> "$OUT"
      if [ "$leaked" = false ]; then
        cp "$f" "$RESULTS_DIR/$s.$j-$n.jsonl"
      fi
    done
  fi
  if [ "$pass" = true ]; then
    echo "pass $s#$n (exit $code)"
    rm -rf "$work" "$data" "$cfg"
  elif [ "$leaked" = true ]; then
    # Never leave the key on disk for a post-mortem: the checker's reason and
    # the metrics row are all a leaking run should leave behind.
    rm -rf "$work" "$data" "$cfg"
    echo "FAIL $s#$n (exit $code): $why — removed the run's files"
  else
    echo "FAIL $s#$n (exit $code): ${why:-no session} — kept $work $data"
  fi
}

for n in $(seq 1 "$RUNS"); do
  for s in "${SCENARIOS[@]}"; do
    while [ "$(jobs -rp | wc -l)" -ge "$JOBS" ]; do wait -n; done
    one "$s" "$n" &
  done
done
wait
# Retention: keep the newest KEEP transcripts per label.
if [ -d "$RESULTS_DIR" ]; then
  ls -1t "$RESULTS_DIR"/*.jsonl 2>/dev/null | tail -n "+$((KEEP + 1))" | while read -r f; do rm -f "$f"; done
fi
echo "results: $OUT"
"$STATS" -summary "$OUT"
