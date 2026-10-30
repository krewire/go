# Contributing to Krewire Cloud

This document outlines the workflow, conventions, and quality gates for contributing to **Krewire Cloud**.

## Development Workflow

1. **Issue Single Source of Truth**:
   - Check the issue tracker on `krewire/cloud`.
   - All non-trivial PRs must link to an existing issue.

2. **Branching & Commits**:
   - Use trunk-based branching: `main` $\rightarrow$ `feat/<name>` or `fix/<name>`.
   - Conventional Commits:
     ```text
     feat(gateway): add automatic sni domain routing support (ref #18)
     fix(supervisor): handle rapid process exit loop without panic
     test(secrets): assert constant-time envelope decryption
     ```
   - Atomic commits ($\le$ ~300 LOC per commit).

3. **Quality Gates**:
   Always run quality gates before submitting a PR:
   ```bash
   gofmt -l .        # must print nothing
   go vet ./...      # must pass
   go test -v ./...  # all tests must pass
   ```

## Development Guidelines

- **Robust Concurrency**: Supervisor and Gateway components operate under heavy concurrent load. Always use thread-safe primitives (`sync.RWMutex`, atomic counters, context cancellations) and run tests with `-race`.
- **Fault-Tolerant Operations**: Workloads will crash and restart. The supervisor must never exit or lose state due to child process failures.
- **English Language**: All code, documentation, and commits must be in English.
