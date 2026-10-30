# Contributing to Krewire Auth

Thank you for contributing to **Krewire Auth**! This document explains the development standards, workflow, and quality gates required for submitting changes.

## Development Workflow

1. **GitHub Issues as SSOT**:
   - Every feature, fix, or refactor begins with or references an open GitHub Issue on `krewire/auth`.
   - Update issue checklists (`- [ ]` to `- [x]`) upon completing items.

2. **Branching Convention**:
   - Create short-lived branches off `main`:
     - `feat/<short-description>`: for new features.
     - `fix/<short-description>`: for bug fixes.
     - `docs/<short-description>`: for documentation changes.
     - `refactor/<short-description>`: for refactoring without behavior modification.

3. **Conventional Commits**:
   - Format commit messages using Conventional Commits:
     ```text
     feat(sso): add support for microsoft entra id oidc provider (ref #42)
     fix(rbac): prevent privilege escalation in inherited roles
     test(identity): add unit tests for token rotation edge cases
     ```
   - Keep commits atomic ($\le$ ~300 LOC per commit).

## Quality Gates

Before pushing or opening a pull request, run the quality gates locally:

```bash
# 1. Formatting check (must print nothing)
gofmt -l .

# 2. Static analysis
go vet ./...

# 3. Test execution
go test -v -race ./...
```

All three checks must pass with zero errors.

## Code Standards & Guidelines

- **Security First**: Authentication handles sensitive secrets. Never log plaintext passwords, API keys, or raw JWT secrets. Use constant-time comparisons (`subtle.ConstantTimeCompare`) when comparing security tokens.
- **Single Responsibility Principle (SRP)**: Keep functions and packages modular. Do not mix database query mechanics into HTTP handler definitions.
- **Language**: All code, comments, docstrings, and commit messages must be in English.
