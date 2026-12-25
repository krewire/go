// Package mcp provides a unified entry point for Krewire MCP servers,
// authentication, tier quotas, and transport sessions. Subpackages remain
// available for backward compatibility.
package mcp

import (
	mcpauth "pkg.krewire.com/go/mcp/auth"
	"pkg.krewire.com/go/mcp/server"
	"pkg.krewire.com/go/mcp/transport"
)

// Server & policy.
type (
	Server      = server.Server
	HTTPHandler = server.HTTPHandler
	HTTPOptions = server.HTTPOptions
	Policy      = server.Policy
	TierQuota   = server.TierQuota
	TierLimiter = server.TierLimiter
)

var (
	NewHTTPHandler    = server.NewHTTPHandler
	DefaultTierQuotas = server.DefaultTierQuotas
	NewTierLimiter    = server.NewTierLimiter
	Authorize         = server.Authorize
)

// Auth.
type (
	KrewireAuthenticator = mcpauth.KrewireAuthenticator
	Principal            = mcpauth.Principal
)

var (
	NewKrewireAuthenticator = mcpauth.NewKrewireAuthenticator
	WithPrincipal           = mcpauth.WithPrincipal
	PrincipalFromContext    = mcpauth.PrincipalFromContext
)

// Transport.
type Session = transport.Session

var (
	SessionFromContext = transport.SessionFromContext
	TenantFromContext  = transport.TenantFromContext
	UserFromContext    = transport.UserFromContext
)
