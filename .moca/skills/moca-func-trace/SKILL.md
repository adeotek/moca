---
name: moca-func-trace
description: Trace a Go func in moca: body (-A 30) plus call sites in one shell call; a plain grep -n stops at the decl.
auto: true
---

# moca func trace

- **when**: tracing a Go func: `grep -n "softTargetWarmDeferred" -A 30 internal/agent/compaction.go | cut -c1-200; echo ===; grep -rn "softTargetWarmDeferred" internal/agent/*.go | cut -c1-200` — plain grep misses body (×1, 2026-12-30)
