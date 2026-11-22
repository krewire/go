# Contributing to Krewire Cloud

This guide covers the workflow, conventions, engineering standards, and quality gates for contributing to **Krewire Cloud** (`github.com/krewire/cloud`).

---

## Language & Communication Standards

- All code, documentation, comments, commit messages, and issues must be in **English**.
- If communicating in Indonesian or another language in chat, reply in that language, but keep all repository files and code artifacts strictly in English.

---

## Development Workflow

1. **Issue Single Source of Truth**:
   - Check the issue tracker on `krewire/cloud`.
   - All non-trivial PRs must link to an existing issue (`ref #<IssueNumber>`).

2. **Branching Model**:
   - Trunk-based development: feature and bugfix branches are cut directly from `main`.
   - Branch naming convention: `feat/<name>`, `fix/<name>`, `perf/<improvement>`.
   - One logical change per PR with atomic commits ($\le$ ~300 LOC per commit).

3. **Conventional Commits**:
   Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/):
   ```text
   feat(gateway): add automatic sni domain routing support (ref #18)
   fix(supervisor): handle rapid process exit loop without panic (ref #12)
   perf(controlplane): batch deployment log insertions (ref #15)
   test(secrets): assert constant-time envelope decryption
   ```

---

## Development Guidelines

- **Robust Concurrency**: Supervisor and Gateway components operate under heavy concurrent load. Always use thread-safe primitives (`sync.RWMutex`, atomic counters, context cancellations) and run tests with `-race`.
- **Fault-Tolerant Operations**: Workloads will crash and restart. The supervisor must never exit or lose state due to child process failures.
- **Pure Go (`CGO_ENABLED=0`)**: The control plane daemon and gateway compile cleanly without CGO.

---

## Quality Gates

Before pushing changes or submitting a PR:

```bash
# 1. Format check (must print nothing)
gofmt -l .

# 2. Static analysis
go vet ./...

# 3. Unit and race tests
go test -v -race ./...

# 4. Server build verification
CGO_ENABLED=0 go build -o bin/krewire-cloud-server ./cmd/krewire-cloud-server
```
