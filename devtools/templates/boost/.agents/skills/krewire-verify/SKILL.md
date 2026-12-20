---
name: krewire-verify
description: Standard Krewire quality gates using compact output to verify formatting, vetting, tests, and CGO-free builds.
---

# Krewire Verify Skill

Run these gates after edits:

```bash
gofmt -l .
krew compact go-vet
krew compact go-test
CGO_ENABLED=0 go build ./...
```
