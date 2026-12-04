#!/usr/bin/env bash
# The answer extractor's own pin (M15): the pass rule is "the first contiguous
# block", not "every row-shaped line anywhere". Two defects are held here — a
# malformed row was silently dropped instead of ending the block, and a stray
# trailing `matches=` made a correct answer fail.
set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
bad=0
fail() { echo "FAIL $*" >&2; bad=1; }

got=$(printf 'matches=2\naaaaaaaa-1:3\nbbbbbbbb-2:4\n' | bash "$here/extract.sh")
want=$(printf 'matches=2\naaaaaaaa-1:3\nbbbbbbbb-2:4')
[ "$got" = "$want" ] || fail "a correct block changed: $(printf '%q' "$got")"

got=$(printf 'Here is the join:\n\nmatches=1\naaaaaaaa-1:3\n' | bash "$here/extract.sh")
want=$(printf 'matches=1\naaaaaaaa-1:3')
[ "$got" = "$want" ] || fail "prose before the header was not skipped"

# A malformed row ends the block: it is not printed and nothing after it is.
got=$(printf 'matches=1\naaaaaaaa-1:3\nnode-999:-5\nbbbbbbbb-2:4\n' | bash "$here/extract.sh")
want=$(printf 'matches=1\naaaaaaaa-1:3')
[ "$got" = "$want" ] || fail "a malformed row did not end the block: $(printf '%q' "$got")"

# A stray trailing header (or a row-shaped line) outside the block is ignored.
got=$(printf 'matches=1\naaaaaaaa-1:3\n\nmatches=41\n' | bash "$here/extract.sh")
want=$(printf 'matches=1\naaaaaaaa-1:3')
[ "$got" = "$want" ] || fail "a trailing header changed the answer: $(printf '%q' "$got")"

# A row-shaped line before the header is not the answer.
got=$(printf 'node-000:-1\nmatches=1\naaaaaaaa-1:3\n' | bash "$here/extract.sh")
want=$(printf 'matches=1\naaaaaaaa-1:3')
[ "$got" = "$want" ] || fail "a row before the header changed the answer"

# No header, no answer.
got=$(printf 'prose only\naaaaaaaa-1:3\n' | bash "$here/extract.sh")
[ -z "$got" ] || fail "a headerless answer extracted $(printf '%q' "$got")"

if [ "$bad" = 0 ]; then echo "ok   extractor"; fi
exit "$bad"
