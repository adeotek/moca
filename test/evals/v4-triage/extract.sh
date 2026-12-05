#!/usr/bin/env bash
# The v4-triage answer extractor: one `matches=<n>` header followed by the
# contiguous block of `<id>:<total>` rows. Prose may precede the header; the
# block ends at the first line that is neither a row nor a header, and nothing
# after it is read. That is what the task declares, and it is deliberately not
# a filter: a malformed row (a negative total) ends the block instead of being
# silently dropped, and a stray trailing header or row-shaped line outside the
# block is not the answer (it must not fail a correct one either).
set -u
awk '
  !found && /^matches=[0-9]+$/ { found=1; print; next }
  found && !done && /^[A-Za-z0-9_.-]+:[0-9]+$/ { print; next }
  found { done=1 }
'
