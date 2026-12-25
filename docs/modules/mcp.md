# `mcp` (`pkg.krewire.com/go/mcp`)

Domain module for Model Context Protocol (MCP) servers, authentication, SSO, license tiering, RBAC, and transports.

## Submodules

- `auth` — Authentication, SSO (OIDC + PKCE and SAML 2.0), Personal Access Token (PAT) / API key verification, JWT validation, and license tier resolution (`pkg.krewire.com/go/mcp/auth`).
- `server` — JSON-RPC 2.0 MCP server and HTTP/SSE transport with per-tool/resource RBAC enforcement, license tier & feature gating, sliding-window per-tier rate limiting, and tamper-evident audit logging (`pkg.krewire.com/go/mcp/server`).
- `transport` — Stdio and HTTP/SSE MCP transport adapters (`pkg.krewire.com/go/mcp/transport`).

## Usage

### Authentication & SSO (`pkg.krewire.com/go/mcp/auth`)

Compose multiple credential verifiers with `CompositeAuthenticator`:

```go
authenticator := &mcpauth.CompositeAuthenticator{
	Authenticators: []mcpauth.Authenticator{
		mcpauth.NewKrewireAuthenticator(authURL), // Verifies unified KREWIRE_API_KEY via Krewire Auth /api/userinfo
		&mcpauth.JWTAuthenticator{Secret: jwtSecret, Issuer: "https://auth.krewire.com"},
		&mcpauth.PATAuthenticator{Service: patService},
		&mcpauth.OIDCAuthenticator{Provider: oidcProvider},
	},
	TierResolver: mcpauth.StaticLicenseTierResolver{Posture: posture},
}
```

Expose OIDC or SAML 2.0 SSO login flows that mint MCP session JWTs via `SessionIssuer`:

- `OIDCSSOHandler`: `HandleLogin` (`/mcp/sso/oidc/login`) and `HandleCallback` (`/mcp/sso/oidc/callback`)
- `SAMLSSOHandler`: `HandleMetadata` (`/mcp/sso/saml/metadata`) and `HandleACS` (`/mcp/sso/saml/acs`)

### Tiering, RBAC & Server (`pkg.krewire.com/go/mcp/server`)

Register tools and resources with `Policy` (`MinTier`, `RequiredFeature`, `RequiredPermission`):

```go
srv := server.New(
	server.WithAuthenticator(authenticator),
	server.WithRBAC(rbac.NewEvaluator()),
	server.WithTierQuotas(server.DefaultTierQuotas()),
	server.WithAuditLedger(audit.NewMemoryLedger()),
)

srv.RegisterTool(server.Tool{
	Name: "audit_export",
	Policy: server.Policy{
		MinTier:            license.TierEnterprise,
		RequiredFeature:    "sso_audit",
		RequiredPermission: rbac.Permission{Resource: "audit", Action: "read"},
	},
	Handler: exportHandler,
})

httpHandler := server.NewHTTPHandler(srv, server.HTTPOptions{
	OIDCSSO: oidcHandler,
	SAMLSSO: samlHandler,
})
```
