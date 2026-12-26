---
name: moca-repo-orient
description: Orient in the moca repo before work or commit — working tree, house-style commit titles, branch upstream, and make vet (go vet via mise).
auto: true
---

# moca repo orient

- **when**: Use `git status --short && git log --oneline -5 && git branch -vv | head -5 && make vet 2>&1 | tail -5`; bare `go vet` fails (`go: command not found`) — Go runs via `mise x go --` (×1, 2026-12-26)
