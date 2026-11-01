# Contributing to Krewire Cloud

This guide covers the workflow, conventions, and quality gates for contributing to **Krewire Cloud** (`github.com/krewire/cloud`).

See also [docs/contributing.md](docs/contributing.md) and [docs/architecture.md](docs/architecture.md).

## Language & Communication

- All code, documentation, comments, commit messages, and issues must be in **English**.
- If communicating in Indonesian or another language in chat, reply in that language, but keep all repository files in English.

## Branching Model

- Trunk-based development: branches are cut from `main`.
- Branch naming convention: `feat/<feature-name>`, `fix/<bug-name>`, `perf/<improvement>`.
- One logical change per PR with atomic commits (≤~300 LOC).

## Conventional Commits

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/):
```text
feat(gateway): add automatic sni domain routing support (ref #18)
fix(supervisor): handle rapid process exit loop without panic (ref #12)
perf(controlplane): batch deployment log insertions (ref #15)
test(secrets): assert constant-time envelope decryption
```

## Quality Gates

Before pushing changes or submitting a PR:
```bash
gofmt -l .                                      # must print nothing
go vet ./...                                    # must pass
go test -v ./...                                # must pass
go build -o bin/krewire-cloud-server ./cmd/krewire-cloud-server # must build
```
