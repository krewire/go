---
name: krewire-compact
description: Token-efficient Krewire CLI wrappers (krew compact) for tests, vet, git status/diff, package mapping, and line slicing.
---

# Krewire Compact Skill

Prefer `krew compact` over verbose shell output:

```bash
krew compact go-test         # PASS: N ok, M cached (or failing lines)
krew compact go-vet          # VET: OK (or first 30 diagnostics)
krew compact git-status      # compact branch and dirty status
krew compact git-diff        # diff --stat + first 30 patch lines
krew compact map .           # Go/KIW package and cmd/ index
krew compact slice <file> 1 40
krew compact run -- <cmd>    # caps long output to head(15)+tail(15)
```
