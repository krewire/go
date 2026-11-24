# Contributing to Krewire Auth

Thank you for contributing to **Krewire Auth** (`github.com/krewire/auth`), the private enterprise identity, Single Sign-On (OIDC/SAML2), MFA (TOTP), and RBAC platform for the Krewire digital SDLC ecosystem!

This document explains the development standards, security practices, workflow, and quality gates for contributors.

---

## Language & Communication Standards

- All code, documentation, comments, commit messages, and issues must be in **English**.
- If communicating in Indonesian or another language in chat, reply in that language, but keep all repository files and code artifacts strictly in English.

---

## Development Workflow

1. **GitHub Issues as Single Source of Truth**:
   - Every feature, fix, or refactor begins with or references an open GitHub Issue on `krewire/auth` (`ref #<IssueNumber>`).
   - Update issue checklists (`- [ ]` to `- [x]`) upon completing items.

2. **Branching Convention**:
   - Create short-lived branches off `main`:
     - `feat/<short-description>`: for new features.
     - `fix/<short-description>`: for bug fixes.
     - `sec/<security-patch>`: for security improvements.
     - `docs/<short-description>`: for documentation changes.
     - `refactor/<short-description>`: for refactoring without behavior modification.
   - Keep commits atomic ($\le$ ~300 LOC per commit).

3. **Conventional Commits**:
   Format commit messages using [Conventional Commits](https://www.conventionalcommits.org/):
   ```text
   feat(identity): add WebAuthn passkey credential store
   fix(rbac): prevent privilege escalation in inherited roles
   sec(sso): validate OIDC issuer and state nonce
   test(identity): add unit tests for token rotation edge cases
   ```

---

## Code Standards & Guidelines

- **Security First**: Authentication handles sensitive credentials. Never log plaintext passwords, API keys, or raw JWT secrets. Use constant-time comparisons (`crypto/subtle.ConstantTimeCompare`) when comparing security tokens and digests.
- **Single Responsibility Principle (SRP)**: Keep functions and packages modular. Do not mix database query mechanics into HTTP handler definitions.
- **Pure Go (`CGO_ENABLED=0`)**: The authentication server and domain libraries must compile cleanly without CGO.

---

## Quality Gates

Before pushing or opening a pull request, run the quality gates locally:

```bash
# 1. Formatting check (must print nothing)
gofmt -l .

# 2. Static analysis
go vet ./...

# 3. Unit and race tests
go test -v -race ./...

# 4. Server build verification
CGO_ENABLED=0 go build -o bin/krewire-auth-server ./cmd/krewire-auth-server
```

### Integration Testing Matrix (SQL & Redis)

Auth persists state to SQLite, PostgreSQL, and Redis. While unit tests run fast in-memory without external services, full backend integration tests are automatically executed when the environment variables are provided:

- `AUTH_TEST_POSTGRES_DSN`: e.g. `postgres://postgres:password@127.0.0.1:5432/auth_test?sslmode=disable`
- `AUTH_TEST_REDIS_ADDR`: e.g. `127.0.0.1:6379`

When unset, integration suites skip external service runs and test local SQLite/mock Redis without failure. In CI, ephemeral service containers automatically back all test suites.
