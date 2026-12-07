# Module `delegation`

**Import path:** `github.com/krewire/services/auth/delegation`

## Purpose & Security Role

The `delegation` module models non-human principals in the Krewire unified developer toolchain — **toolchain services** (`KindService`) and **AI agents** (`KindAgent`) — and the bounded, revocable authority a **human** (`KindHuman`) delegates to them.

An AI agent never operates as an unrestricted user. Instead, a human issues a time-bounded `Grant` scoped to one `ServiceID`, one `AgentID`, one `TenantID`, and an explicit list of non-wildcard `rbac` permissions. Every tool execution presents the grant's `kwd_` bearer token to `Service.Authorize`, enforcing the following security invariants:

- **No Wildcard Scopes**: `Issue` rejects `*` in resource or action names; every delegated permission must name a concrete `resource:action`.
- **Delegator Authority Cap**: A human can only delegate permissions they themselves hold in `TenantID` (`rbac.Evaluator.Can`), and cannot delegate to themselves (`AgentID == d.ID || ServiceID == d.ID`).
- **Continuous Per-Call Re-Verification**: `Authorize` re-checks revocation, expiry, tenant match, principal match (`AgentID`/`ServiceID`), scope match, and (when `Config.Users` is set) that the delegator user is still active and still holds the requested permission.
- **Hashed Token Storage**: Bearer tokens (`kwd_` + 32 random bytes base64url-encoded) are returned once by `Issue`; only their SHA-256 hex digest (`HashToken`) is stored.
- **Fail-Closed Auditing**: When `Config.Audit` is configured, if an `Issue` audit event fails to persist, the newly created grant is immediately revoked; if an `Authorize` decision cannot be audited, `Authorize` refuses execution with `ErrUnavailable`.

## Architectural Position

- **Layer**: Layer 4 (IAM) domain service.
- **Dependencies**:
  - `github.com/krewire/services/auth/audit` (provenance-linked audit trail)
  - `github.com/krewire/services/auth/identity` (`User`, `UserStore`)
  - `github.com/krewire/services/auth/rbac` (`Evaluator`, `ParsePermission`)
  - `github.com/krewire/krewire/orm` (SQL dialect support)
- **Layering & Lateral Decoupling**: Sits above `identity`, `rbac`, and `audit`, and below transport layers. Enforced by `conformance/layering_test.go`, `delegation` must never import `middleware`, `webauth`, `cmd`, or `internal`.

## Core Concepts & APIs

### Principals & Grants

- `PrincipalKind` (`KindHuman`, `KindService`, `KindAgent`) & `Principal`: Identifies each party in a delegated operation.
- `Grant`: Represents a delegated authority record (`ID`, `TenantID`, `HumanID`, `ServiceID`, `AgentID`, `ApproverID`, `TaskID`, `RunID`, `Scopes`, `CreatedAt`, `ExpiresAt`, `RevokedAt`, `RevokedBy`, `TokenHash`). `Grant.Principals()` returns all three principals; `Grant.Active(now)` checks revocation and expiration.
- `TokenPrefix` (`"kwd_"`), `DefaultMaxTTL` (`8 * time.Hour`), `AuditSource` (`"delegation"`).

### Service & Authorization

- `Config` & `NewService(cfg Config) (*Service, error)`: Requires `Store`; optionally accepts `Audit` (`audit.Ledger`), `Users` (`identity.UserStore`), `Evaluator` (`*rbac.Evaluator`), `MaxTTL`, and `Now`.
- `(*Service).Issue(ctx, IssueRequest) (string, *Grant, error)`: Validates the delegator, scopes, and TTL, mints a `kwd_` token, persists the grant, and records `"delegation.issue"`.
- `(*Service).Authorize(ctx, token string, req Request) (*Grant, error)`: Evaluates `Request` (`TenantID`, `AgentID`, `ServiceID`, `Action`, `Resource`, `TargetID`) against the token and records `"delegation.authorize"` with `Provenance(g)`.
- `(*Service).Revoke(ctx, grantID, by string) error`: Marks a grant revoked; revocation stands even if audit recording fails.
- `(*Service).List(ctx, tenantID, humanID string) ([]*Grant, error)`: Lists tenant grants newest-first.
- Error sentinels: `ErrDenied` (wrapped by `ErrNotFound`, `ErrRevoked`, `ErrExpired`, `ErrTenantMismatch`, `ErrPrincipalMismatch`, `ErrScopeDenied`, `ErrDelegatorInactive`), `ErrInvalidGrant`, and `ErrUnavailable`.

### Persistence

- `Store`: Interface (`Create`, `Get`, `GetByTokenHash`, `Revoke`, `List`).
- `MemoryStore` (`NewMemoryStore`): Process-local store for development and tests.
- `SQLStore` (`NewSQLStore(db, driver)`, `Migrate(ctx)`): Durable PostgreSQL and SQLite store (`auth_delegations` table) ensuring revocations take effect immediately across all replicas.

## Realistic Usage Examples

### Issuing and Authorizing an Agent Tool Execution

```go
package main

import (
	"context"
	"time"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/delegation"
	"github.com/krewire/services/auth/identity"
)

func runDelegatedTool(ctx context.Context, store delegation.Store, users identity.UserStore, ledger audit.Ledger, human *identity.User) error {
	svc, err := delegation.NewService(delegation.Config{
		Store:  store,
		Audit:  ledger,
		Users:  users,
		MaxTTL: 2 * time.Hour,
	})
	if err != nil {
		return err
	}

	token, grant, err := svc.Issue(ctx, delegation.IssueRequest{
		Delegator: human,
		ServiceID: "svc_krew_cli",
		AgentID:   "agt_coder_01",
		TaskID:    "task_42",
		Scopes:    []string{"tools:fs:read", "tools:exec"},
		TTL:       30 * time.Minute,
	})
	if err != nil {
		return err
	}
	defer func() { _ = svc.Revoke(ctx, grant.ID, human.ID) }()

	_, err = svc.Authorize(ctx, token, delegation.Request{
		TenantID:  human.TenantID,
		ServiceID: "svc_krew_cli",
		AgentID:   "agt_coder_01",
		Resource:  "tools",
		Action:    "exec",
		TargetID:  "go test ./...",
	})
	return err
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./delegation
go vet ./delegation/...
go test -v ./delegation/...
CGO_ENABLED=0 go build ./delegation/...
```
