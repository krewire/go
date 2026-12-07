# Module `identity`

**Import path:** `github.com/krewire/services/auth/identity`

## Purpose & Security Role

The `identity` module is the core credential, user, session, and token engine of Krewire Auth. It manages user accounts, PBKDF2 password hashing, TOTP multi-factor authentication with replay protection and encrypted secrets, opaque server-side sessions, Personal Access Tokens (PATs), and single-use password-reset / email-verification tokens.

Key security invariants:

- **Bounded PBKDF2-HMAC-SHA256**: `HashPassword` enforces a minimum 8-character password and hashes with 600,000 iterations (`DefaultIterations`), 16-byte random salt, and 32-byte key (`$pbkdf2-sha256$i=600000$<salt>$<hash>`). `VerifyPassword` validates iteration bounds (`[10,000, 2,000,000]`), salt length (`[16, 64]`), and key length (`[32, 64]`) before invoking PBKDF2 to prevent CPU DoS, and compares digests in constant time. `NeedsRehash` detects outdated parameters for transparent upgrade on login.
- **Hashed Sessions at Rest**: `NewSessionID` generates 256-bit random hex tokens (64 chars). `SQLSessionStore` and `RedisSessionStore` key sessions by `HashSessionID` (`sha256:<hex>`), so read-only database/cache compromise never yields usable session tokens.
- **TOTP Replay Prevention & AES-256-GCM Secret Sealing**: `VerifyCodeStep` returns the matched 30-second time step; `TOTPReplayStore.ConsumeTOTPStep` atomically prevents reuse of a valid code within its drift window. `SQLUserStore.SetSecretKey` seals `mfa_secret` values at rest using AES-256-GCM (`enc:v1:...`) bound to the user ID as AAD.
- **Hashed Backup Codes & Single-Use Reset Tokens**: Recovery codes (`XXXXX-XXXXX`) are stored as normalized SHA-256 digests (`HashBackupCode`) and consumed atomically. `StateResetTokenStore` stores SHA-256 token digests in `state.KV` and consumes them atomically via `Take`.
- **PAT Lifecycle & Audit Hooks**: Personal Access Tokens (`kwp_<16-byte-id><32-byte-secret>`) store only SHA-256 digests, compare in constant time (`ResolvePAT`), and emit `TokenEvent`s via `TokenEventHook`.

## Architectural Position

- **Layer**: Layer 4 (IAM) core domain module.
- **Dependencies**:
  - `github.com/krewire/services/auth/state` (shared state for `StateResetTokenStore`)
  - `github.com/krewire/krewire/errs` (structured error types)
  - `github.com/krewire/krewire/orm` (SQLite & PostgreSQL dialect helpers)
  - `golang.org/x/crypto/pbkdf2` (PBKDF2 key derivation)
- **Layering & Lateral Decoupling**: Enforced by `conformance/layering_test.go`, `identity` must never import `middleware`, `cmd`, or `internal`.

## Core Concepts & APIs

### Users, MFA & Secret Sealing

- `User`: Identity record (`ID`, `TenantID`, `Email`, `Name`, `PasswordHash`, `MFAEnabled`, `MFASecret`, `Roles`, `Status` — `"active"`, `"suspended"`, `"pending"` — `CreatedAt`).
- `UserStore`: Persistence contract (`CreateUser`, `GetUserByID`, `GetUserByEmail`, `UpdateUser`, `UpdatePassword`, `SetMFA`, `ListUsers`, `DeleteUser`, `CountUsers`).
- `BackupCodeStore` (`SetBackupCodes`, `ConsumeBackupCode`) & `TOTPReplayStore` (`ConsumeTOTPStep`).
- `MemoryUserStore` (`NewMemoryUserStore`) & `SQLUserStore` (`NewSQLUserStore`, `SetSecretKey`, `EncryptMFASecrets`, `MigrateSQL`).
- TOTP helpers: `GenerateTOTPSecret`, `GenerateCode`, `VerifyCode`, `VerifyCodeStep`, `ProvisioningURI`, `GenerateBackupCodes`, `HashBackupCode`.

### Sessions

- `Session`: `{ID, UserID, TenantID, Roles, ExpiresAt, IPAddress, UserAgent}` with `IsExpired()`.
- `SessionStore`: `Create`, `Get`, `Delete`, `DeleteUserSessions`.
- Implementations: `MemorySessionStore` (`NewMemorySessionStore`), `SQLSessionStore` (`NewSQLSessionStore`, `Migrate`), `RedisSessionStore` (`NewRedisSessionStore(RedisOptions)`).

### Personal Access Tokens (PATs)

- `PersonalAccessToken`: Hashed machine-to-machine credential (`ID`, `TokenHash`, `Prefix`, `TenantID`, `UserID`, `Roles`, `ExpiresAt`, `CreatedAt`, `LastUsedAt`, `RevokedAt`) with `Session()` projection for middleware compatibility.
- `TokenStore`: `Create`, `GetByHash`, `ListByUser`, `Revoke`, `UpdateLastUsed`. Implemented by `MemoryTokenStore` and `SQLTokenStore`.
- `TokenService` (`NewTokenService(store, hook)`): `Generate`, `Revoke`, `Authenticate`, `Store`.
- Helpers: `GeneratePAT`, `ResolvePAT`, `IsPAT`, `HashToken`, `TokenPrefix`.

### Password Reset & Email Verification Tokens

- `ResetTokenStore` / `EmailVerificationTokenStore`: `CreateToken`, `VerifyToken`, `ConsumeToken`.
- Implementations: `MemoryResetTokenStore` (process-local) and `StateResetTokenStore` (`NewStateResetTokenStore(kv)` / `NewStateEmailVerificationStore(kv)` for multi-replica deployments).

## Realistic Usage Examples

### Issuing and Authenticating a Personal Access Token with Audit Hook

```go
package main

import (
	"context"
	"time"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
)

func mintAndVerifyPAT(ctx context.Context, store identity.TokenStore, ledger audit.Ledger) (*identity.PersonalAccessToken, error) {
	svc := identity.NewTokenService(store, audit.TokenEventHook(ledger))

	plain, _, err := svc.Generate(ctx, "usr_123", "ten_acme", []string{"developer"}, 30*24*time.Hour)
	if err != nil {
		return nil, err
	}

	// Authenticate verifies the SHA-256 digest in constant time and updates LastUsedAt.
	return svc.Authenticate(ctx, plain)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./identity
go vet ./identity/...
go test -v ./identity/...
CGO_ENABLED=0 go build ./identity/...
```
