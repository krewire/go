# Krewire Auth — Architecture & Internal Design

This document details the internal design and core packages within `github.com/krewire/auth`.

## Subsystem Architecture

```text
                                Krewire Auth
                                     │
       ┌──────────────────┬──────────┴────────┬──────────────────┬─────────────────┐
       ▼                  ▼                   ▼                  ▼                 ▼
[pkg/identity]        [pkg/rbac]          [pkg/sso]         [pkg/webauth]     [pkg/audit]
- Passwords (Argon2id)- Role Hierarchy    - OIDC / OAuth2   - Login/Register  - Append-only Log
- JWT & Session Store - Matrix Resolution - SAML 2.0        - TOTP MFA Flows  - Security Events
- Multi-tenancy       - Policy Check      - Federation      - Cookie Handler  - Compliance Audit
```

## Package Overview

- **`pkg/identity`**:
  - Implements user records, credential storage, and password hashing algorithms (Argon2id default, bcrypt fallback).
  - Handles JWT issuance, validation, rotation, and revocation.
  - Multi-tenant workspace scoping ensuring tenant users cannot access data across account boundaries.

- **`pkg/rbac`**:
  - Role-Based Access Control supporting standard roles (`owner`, `admin`, `member`, `viewer`, `billing`) and granular permissions (`org:write`, `app:deploy`, `secret:read`).
  - Supports inheritance trees (e.g., `admin` inherits `member` and `viewer`).

- **`pkg/sso`**:
  - Enterprise federation engine supporting standard OpenID Connect (OIDC) identity providers (Google, GitHub, Okta, Microsoft Entra ID).
  - SAML 2.0 assertion validation and metadata exchange for enterprise SSO setups.

- **`pkg/webauth`**:
  - Self-contained web presentation layer serving clean, accessible HTML/CSS authentication forms.
  - Built-in two-factor authentication (2FA) via Time-based One-Time Password (TOTP, RFC 6238).

- **`pkg/audit`**:
  - Structured, append-only security auditing. Logs timestamp, tenant ID, subject, event action, IP address, and status.

- **`pkg/middleware`**:
  - HTTP middleware for validating bearer tokens and cookies, injecting tenant and user claims into the Go `context.Context`.

## Data Flow: Authentication Request

1. Client sends request with Bearer token or session cookie.
2. `pkg/middleware` intercepts the request and verifies the signature using `pkg/identity`.
3. Claims are parsed into a typed `identity.Subject` and stored in the request context.
4. If accessing protected routes, `pkg/rbac.Enforce` checks if the subject holds required permissions.
5. `pkg/audit` records security-critical actions (logins, failed attempts, privilege elevations).
