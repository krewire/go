# Module `audit`

**Import path:** `github.com/krewire/services/auth/audit`

## Purpose & Security Role

The `audit` module provides a tamper-evident, append-only security audit trail and centralized credential redaction utilities for Krewire Auth. Every authentication, token lifecycle, delegation, and administrative event records **who** (`ActorID` and optional `Provenance`), **what** (`Action`, `Resource`, `TargetID`), **which tenant** (`TenantID`), **when** (`Timestamp`), **where** (`Source`, `IPAddress`, `UserAgent`), and **outcome** (`OutcomeSuccess`, `OutcomeFailure`, `OutcomeDenied`).

Security invariants enforced by `audit`:

- **Cryptographic Hash Chaining**: Each recorded `Event` is assigned a monotonic `Seq` (starting at `1`), linked to its predecessor via `PrevHash`, and sealed with a canonical JSON-serialized `Hash` (`v1:sha256:<hex>` or `v1:hmac-sha256:<hex>`).
- **HMAC Keying & Downgrade Protection**: When keyed via `SetHMACKey`, rewriting or forging history requires both database write access and the external HMAC key. `Verify` rejects any unkeyed `sha256` event appearing after a keyed `hmac-sha256` event as a downgrade attack.
- **Database-Level Append-Only Enforcement**: `SQLAuditLedger.Migrate` installs SQLite `BEFORE UPDATE` / `BEFORE DELETE` triggers and PostgreSQL `BEFORE UPDATE OR DELETE` / `BEFORE TRUNCATE` triggers on `auth_audit_events` so mutations are rejected by the database engine itself.
- **External Checkpoint Verification**: `Verify(ctx, checkpoints...)` detects tail truncation when compared against checkpoints stored outside the database.
- **Credential Redaction**: `RedactingLogger`, `RedactingWarnErrorLogger`, `SanitizeLogArgs`, and `SanitizeMetadata` strip reset links, verification links, query `token=` parameters, recovery codes, and sensitive keys (`password`, `token`, `secret`, `cookie`, etc.) before data reaches logs or audit metadata.

## Architectural Position

- **Layer**: Layer 4 (IAM) leaf domain module.
- **Dependencies**:
  - `github.com/krewire/services/auth/identity` (for `TokenEventHook` integration)
  - `github.com/krewire/krewire/errs` (structured error types)
  - `github.com/krewire/krewire/orm` (SQL dialect placeholder abstraction)
- **Layering & Lateral Decoupling**: Enforced by `conformance/layering_test.go`, `audit` must never import `middleware`, `cmd`, or `internal`, and never imports lateral peers (`cloud`, `dash`, `krew`).

## Core Concepts & APIs

### Event Model & Provenance

- `Event`: Core audit record containing `ID`, `Timestamp`, `ActorID`, `TenantID`, `Action`, `Resource`, `TargetID`, `Status`, `IPAddress`, `UserAgent`, `Metadata`, `Source`, `Provenance`, `Seq`, `PrevHash`, and `Hash`.
- `Provenance`: Captures the `HumanID -> ServiceID -> AgentID -> ApproverID` chain along with `DelegationID`, `TaskID`, and `RunID` for delegated toolchain operations.
- Outcome constants: `OutcomeSuccess` (`"success"`), `OutcomeFailure` (`"failure"`), `OutcomeDenied` (`"denied"`).
- `Filter`: Query parameters (`TenantID`, `ActorID`, `Action`, `Since`, `Limit`) returning matching events newest-first.

### Ledger Contracts & Implementations

- `Ledger`: Minimal `Record(ctx, event)` and `Query(ctx, filter)` interface.
- `AuditLogger`: Write-only `Record(ctx, event)` contract.
- `ChainedLedger`: Extends `Ledger` with `Head(ctx) (Checkpoint, error)` and `Verify(ctx, checkpoints...) (VerifyReport, error)`.
- `MemoryLedger` (`NewMemoryLedger`, `SetHMACKey`): Process-local `ChainedLedger` for development and single-process testing.
- `SQLAuditLedger` (`NewSQLAuditLedger(db, driver)`, `SetHMACKey(key)`, `Migrate(ctx)`): Persistent `ChainedLedger` for SQLite and PostgreSQL (`auth_audit_events`). Uses PostgreSQL advisory lock (`0x6b77617564`) or SQLite unique `seq` index retries (`maxAppendAttempts = 64`) to serialize concurrent writers across replicas without forking the chain.
- `Checkpoint` & `VerifyReport`: External anchor (`Seq`, `Hash`) and verification summary (`Checked`, `Legacy`, `Unkeyed`, `Head`). Verification failures wrap `ErrIntegrity` via `*IntegrityError`.

### PAT & Redaction Helpers

- `TokenEventHook(ledger Ledger) identity.TokenEventHook`: Bridges `identity.TokenService` lifecycle events (`TokenActionCreate`, `TokenActionRevoke`, `TokenActionAuthenticate`) into `ledger` under resource `TokenResource` (`"tokens"`).
- `MaskEmail(email)`, `HashRecipient(email)`, `RedactString(s)`, `IsSensitiveField(key)`, `SanitizeLogArgs(args...)`, `SanitizeMetadata(m)`: Privacy and secret-scrubbing utilities.
- `NewRedactingLogger(l Logger)` / `NewRedactingWarnErrorLogger(l WarnErrorLogger)`: Idempotent wrappers around structured loggers.

## Realistic Usage Examples

### Recording and Verifying an HMAC-Keyed SQL Audit Ledger

```go
package main

import (
	"context"
	"database/sql"
	"log"

	"github.com/krewire/services/auth/audit"
)

func setupAudit(ctx context.Context, db *sql.DB, hmacKey []byte) (*audit.SQLAuditLedger, error) {
	ledger, err := audit.NewSQLAuditLedger(db, "postgres")
	if err != nil {
		return nil, err
	}
	if err := ledger.SetHMACKey(hmacKey); err != nil {
		return nil, err
	}
	if err := ledger.Migrate(ctx); err != nil {
		return nil, err
	}

	err = ledger.Record(ctx, &audit.Event{
		ActorID:  "usr_123",
		TenantID: "ten_acme",
		Action:   "auth.login",
		Resource: "auth",
		Status:   audit.OutcomeSuccess,
		Source:   "webauth",
	})
	if err != nil {
		return nil, err
	}

	report, err := ledger.Verify(ctx)
	if err != nil {
		log.Fatalf("audit chain compromised: %v", err)
	}
	log.Printf("verified %d events, head seq=%d", report.Checked, report.Head.Seq)
	return ledger, nil
}
```

### Wrapping a Logger with Automatic Redaction

```go
safeLog := audit.NewRedactingLogger(rawLogger)
// Sensitive keys ("token", "password", "body") and embedded reset URLs are scrubbed automatically.
safeLog.Info("password reset requested", "email", audit.MaskEmail("alice@example.com"), "token", rawToken)
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./audit
go vet ./audit/...
go test -v ./audit/...
CGO_ENABLED=0 go build ./audit/...
```
