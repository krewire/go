# Module `sso`

**Import path:** `github.com/krewire/services/auth/sso`

## Purpose & Security Role

The `sso` module provides standalone, library-only federation building blocks for **OAuth 2.0 / OpenID Connect (OIDC)** relying parties and **SAML 2.0** Service Providers (SPs). Note that `krewire-auth-server` does not mount SSO routes directly; embedding products (such as `cloud`) wire `sso` into their own HTTP handlers.

Security invariants enforced by `sso`:

- **Cryptographic ID Token Verification (`VerifyIDToken`)**: Validates JWS signatures against the provider's JWKS (`RS256/384/512`, `PS256/384/512`, `ES256/384/512`), explicitly rejecting `"none"` and symmetric HMAC algorithms. Enforces minimum 2048-bit RSA keys, `iss` matching `OIDCConfig.Issuer`, `aud` (and `azp`) matching `ClientID`, `exp`/`iat`/`nbf` within `ClockSkew` (default 2 minutes), and a required `expectedNonce`.
- **Signature-Wrapping Hardening for SAML 2.0 (`ParseSAMLResponseForRequest`)**: Uses a strict `xml.NewDecoder` (`RawToken`) tree (`xmltree.go`) with exact namespace-prefix tracking and Exclusive XML Canonicalization 1.0 (`excC14N`). Rejects DTDs, comments, CDATA, processing instructions, duplicate IDs, markup in attribute values, and multiple assertions.
- **Unambiguous XML-DSig Verification (`xmldsig.go`)**: Enforces enveloped signatures referencing `#<ID>` of the parent `Response` or `Assertion` with Exclusive C14N and RSA-SHA256/384/512 (SHA-1 rejected unless `AllowSHA1` is explicitly enabled). Embedded `KeyInfo` material is ignored; verification uses only the configured `IdPCertificate` / `IdPMetadata`.
- **Fail-Closed SAML Replay Protection**: Consumed assertion IDs are claimed once via `ReplayStore` (e.g., `state.Redis` or `state.SQL` for multi-replica deployments) or bounded `SAMLReplayCache` (`DefaultMaxReplayCacheEntries = 10000`, returning `ErrReplayCacheExhausted` if full). Store errors reject the assertion.
- **SP-Initiated Enforcement**: `ParseSAMLResponseForRequest` requires `InResponseTo == requestID`; unsolicited IdP-initiated responses (`ParseSAMLResponse`) are rejected unless `AllowIdPInitiated` is true.

## Architectural Position

- **Layer**: Layer 4 (IAM) standalone federation library.
- **Dependencies**:
  - `github.com/krewire/krewire/errs` (structured error types)
  - Go standard library (`crypto/*`, `encoding/xml`, `net/http`, etc.)
- **Layering & Lateral Decoupling**: Has no dependency on `identity`, `middleware`, `webauth`, or `server`.

## Core Concepts & APIs

### OAuth 2.0 / OIDC Client

- `Provider`: Interface (`Name`, `AuthCodeURL`, `Exchange`, `UserInfo`).
- `SSOUser` & `TokenResponse`: Normalized identity claims and token exchange output.
- `OIDCConfig` & `OIDCProvider` (`NewOIDCProvider(cfg)`): Configurable OIDC client with JWKS caching (1-hour TTL, 1-minute minimum refresh on unknown `kid`).
- Presets: `GoogleProvider`, `GitHubProvider` (OAuth2/UserInfo only), `MicrosoftAzureProvider`.
- PKCE & Nonce helpers: `GeneratePKCE() (verifier, challenge string, err error)`, `WithPKCE(challenge, method)`, `WithScope(scope)`, `GenerateNonce()`, `WithNonce(nonce)`, `(*OIDCProvider).VerifyIDToken(ctx, rawIDToken, expectedNonce) (*IDTokenClaims, error)`.

### SAML 2.0 Service Provider

- `SAMLConfig`: Configures `EntityID`, `ACSURL`, `IdPEntityID`, `IdPCertificate` / `IdPMetadata`, `ClockSkew`, `AllowSHA1`, `AllowIdPInitiated`, `ReplayStore`, `ReplayCache`, and `RequireSharedReplayStore`.
- `SAMLUser`: `{NameID, Email, FirstName, LastName, Attributes}`.
- `GenerateSPMetadata(cfg SAMLConfig) string`: Emits standard SAML 2.0 SP metadata XML.
- `ParseSAMLResponseForRequest(rawBase64 string, cfg SAMLConfig, requestID string) (*SAMLUser, error)` & `ParseSAMLResponse(rawBase64 string, cfg SAMLConfig) (*SAMLUser, error)`.
- `SignSAMLResponse(rawXML string, privKey *rsa.PrivateKey, certPEM string) (string, error)`: Helper for tests and IdP simulators.
- `ReplayStore`, `SAMLReplayCache` (`NewSAMLReplayCache`, `NewBoundedSAMLReplayCache`, `ExhaustionCount`, `ErrReplayCacheExhausted`).

## Realistic Usage Examples

### OIDC Authorization Code Flow with PKCE and ID Token Verification

```go
package main

import (
	"context"

	"github.com/krewire/services/auth/sso"
)

func startAndFinishOIDC(ctx context.Context, clientID, clientSecret, redirectURL, stateParam, code, expectedNonce string) (*sso.SSOUser, error) {
	provider, err := sso.GoogleProvider(clientID, clientSecret, redirectURL)
	if err != nil {
		return nil, err
	}

	_, challenge, err := sso.GeneratePKCE()
	if err != nil {
		return nil, err
	}
	_ = provider.AuthCodeURL(stateParam, sso.WithPKCE(challenge, "S256"), sso.WithNonce(expectedNonce))

	tok, err := provider.Exchange(ctx, code)
	if err != nil {
		return nil, err
	}
	claims, err := provider.VerifyIDToken(ctx, tok.IDToken, expectedNonce)
	if err != nil {
		return nil, err
	}
	return claims.SSOUser(provider.Name()), nil
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./sso
go vet ./sso/...
go test -v ./sso/...
CGO_ENABLED=0 go build ./sso/...
```
