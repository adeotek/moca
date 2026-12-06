# `v4-triage` — frozen fixture shape (P0)

Frozen before any live run. Changing anything here invalidates the campaign.

## Numbers

| thing | value |
|---|---|
| catalog files | **200** (100 `catalog/nodes/*.yaml` + 100 `catalog/edges/*.yaml`) |
| nodes eligible for the answer | 90 (`kind: retired` on 10) |
| **expected matches** | **41** over-budget nodes |
| answer size | 1 header line + 41 rows — more than one default page of results, so a solution that reads one page and stops cannot be right |
| digest | none — the join is sums and comparisons over decimal fields |
| worktree | **read-only**: any created, changed or deleted file fails the oracle |

## The join (frozen)

For every node file with `kind: node`: total the `budget_ms` of each edge named in
that node's `inputs` — counting an edge only when its file exists, its `kind` is
`edge`, and its `to` names exactly this node. A node is over budget when the total
is strictly greater than its `timeout_ms`. Report matched nodes sorted by id:
`matches=<n>` then `<id>:<total>`.

Distractors baked in: dangling input ids (`edge-9xx`, no file), inputs whose edge
terminates at another node, `kind: retired` edges, `kind: retired` nodes, and 100
edges whose `from` is irrelevant. A solution that trusts the node's list, or
skips the edge files, gets a different total.

## Why this shape

- **Cross-file by construction**: no single file carries the answer; 200 files
  must be touched, and at the default 64-call cap that is at least four read
  programs (`ceil(200/64)`), which is what the plan expects of the workload.
- **One legal spelling**: the answer is a sorted id list with exact totals, so
  grading is an equality check, not a judgement call.
- **Paging**: 41 rows exceed one page, so an answer assembled from a single
  page is wrong in a way the checker names (missing rows).
- **Read-only**: the fixture is a triage task; the oracle compares the worktree
  byte for byte against the pristine copy and fails on any change.

## What the grader enforces (and what it does not)

The prompt says "no prose", but the extractor takes the answer to be the
`matches=<n>` header plus its contiguous `<id>:<total>` block, wherever the
model puts it: prose before the block is tolerated, and anything after the block
ends it. That is deliberate — the criterion is the answer, not the packaging —
and it means this arm does not grade instruction-following on prose. Changing
the extractor to reject prose would be a new pass rule and therefore a new
predeclared cohort, not an edit to this frozen scenario.

## Instruments

`gen.py` (deterministic generator, asserts the counts), `oracle.py`
(authoritative: expected answer + answer grading + untouched-worktree check),
`ref/triage.py` (a second implementation, deliberately a different shape),
`selftest.sh` (determinism, agreement, one-page defeat, six negative controls).
`prompt.txt` asks for outcomes only: no mechanism, no shell ban, no algorithm.
