---
name: moca-code-locate
description: Locate Go symbols and call sites in moca with compound grep -n -A/-B via shell, trimmed output, read before edit.
auto: true
---

# moca code locate

- **when**: locating a Go func or call site: one shell call, `grep -n "func (a *Agent) elide" -B3 -A 40 internal/agent/*.go; echo ===; grep -n "SoftTarget" internal/agent/*_test.go | cut -c1-200 | head -40` (×1, 2026-12-30)
- **when**: reading that grep output: `-n` gives read offsets, `echo ===` labels sections, and `cut -c1-200 | head -40` keeps output under the pruning threshold (×1, 2026-12-30)
- **when**: grepping a test helper in one file returns empty: grep `internal/agent/*_test.go` — helpers live in sibling files (`foldAgent` was absent from `elision_test.go`) (×1, 2026-12-30)
- **when**: about to `edit` a file: `read` it in this session first; otherwise `edit` refuses with "has not been read in this session" (×1, 2026-12-30)
