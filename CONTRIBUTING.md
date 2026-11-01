# Contributing to Krewire Auth

This guide covers the workflow, conventions, and quality gates for contributing to **Krewire Auth** (`github.com/krewire/auth`).

See also [docs/contributing.md](docs/contributing.md) and [docs/architecture.md](docs/architecture.md).

## Language & Communication

- All code, documentation, comments, commit messages, and issues must be in **English**.
- If communicating in Indonesian or another language in chat, reply in that language, but keep all repository files in English.

## Branching Model

- Trunk-based development: feature/bugfix branches are cut from `main`.
- Branch naming: `feat/<name>`, `fix/<name>`, `sec/<security-patch>`.
- One logical change per PR with atomic commits (≤~300 LOC).

## Conventional Commits

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/):
```text
feat(identity): add WebAuthn passkey credential store
fix(rbac): prevent privilege escalation on tenant boundary
sec(sso): validate OIDC issuer and state nonce
```

## Quality Gates

Before pushing changes or submitting a PR:
```bash
gofmt -l .                                    # must print nothing
go vet ./...                                  # must pass
go test -v ./...                              # must pass
go build -o bin/krewire-auth-server ./cmd/krewire-auth-server # must build
```
