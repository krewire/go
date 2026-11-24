// Package delegation represents the non-human principals of the unified
// developer toolchain — toolchain services and AI agents — and the bounded
// authority a human delegates to them.
//
// An agent never acts as an unrestricted user. A human (the delegator)
// issues a Grant naming one toolchain service and one agent, a tenant, an
// explicit list of permissions (rbac "resource:action" strings, never
// wildcards, each of which the delegator must hold), an expiry, and
// optionally the task, run and approver it belongs to. The agent presents
// the grant's bearer token for every tool execution; Service.Authorize
// re-checks revocation, expiry, tenant, principals and scope on each call,
// so a revoked or expired grant stops the very next execution. Every
// decision is written to the audit ledger with the human -> service ->
// agent -> action provenance chain.
package delegation

import (
	"errors"
	"time"
)

// PrincipalKind distinguishes the principals in an authorization decision.
type PrincipalKind string

const (
	// KindHuman is an interactive user authenticated by password, SSO or PAT.
	KindHuman PrincipalKind = "human"
	// KindService is a toolchain service identity that relays a human's
	// request (for example the CLI or the task orchestrator).
	KindService PrincipalKind = "service"
	// KindAgent is an AI agent that executes tools under a delegation.
	KindAgent PrincipalKind = "agent"
)

// Principal identifies one party in a delegated operation.
type Principal struct {
	Kind     PrincipalKind `json:"kind"`
	ID       string        `json:"id"`
	TenantID string        `json:"tenant_id"`
}

// Errors returned by Service. Authorization failures wrap ErrDenied.
var (
	ErrDenied            = errors.New("delegation: denied")
	ErrNotFound          = errors.New("delegation: grant not found")
	ErrRevoked           = errors.New("delegation: grant revoked")
	ErrExpired           = errors.New("delegation: grant expired")
	ErrTenantMismatch    = errors.New("delegation: grant belongs to another tenant")
	ErrPrincipalMismatch = errors.New("delegation: grant was issued to another service or agent")
	ErrScopeDenied       = errors.New("delegation: permission not delegated")
	ErrDelegatorInactive = errors.New("delegation: delegating user is no longer active")
	ErrInvalidGrant      = errors.New("delegation: invalid grant request")
	// ErrUnavailable wraps grant store and audit ledger failures; the
	// operation is refused rather than executed unchecked or unaudited.
	ErrUnavailable = errors.New("delegation: store unavailable")
)

// Grant is authority delegated by a human to a toolchain service and agent.
type Grant struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	// HumanID is the delegating user.
	HumanID string `json:"human_id"`
	// ServiceID is the toolchain service principal relaying the work.
	ServiceID string `json:"service_id"`
	// AgentID is the only agent allowed to execute under the grant.
	AgentID string `json:"agent_id"`
	// ApproverID is the actor who approved the delegation, if any.
	ApproverID string `json:"approver_id,omitempty"`
	TaskID     string `json:"task_id,omitempty"`
	RunID      string `json:"run_id,omitempty"`
	// Scopes are rbac permission strings ("tools:exec", "apps:deploy").
	Scopes    []string  `json:"scopes"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	// RevokedAt is zero while the grant is not revoked.
	RevokedAt time.Time `json:"revoked_at,omitempty"`
	RevokedBy string    `json:"revoked_by,omitempty"`
	// TokenHash is the SHA-256 of the bearer token; the token itself is
	// never stored.
	TokenHash string `json:"-"`
}

// Principals returns the human, service and agent principals of the grant.
func (g *Grant) Principals() []Principal {
	return []Principal{
		{Kind: KindHuman, ID: g.HumanID, TenantID: g.TenantID},
		{Kind: KindService, ID: g.ServiceID, TenantID: g.TenantID},
		{Kind: KindAgent, ID: g.AgentID, TenantID: g.TenantID},
	}
}

// Active reports why the grant cannot be used at now, or nil.
func (g *Grant) Active(now time.Time) error {
	if !g.RevokedAt.IsZero() {
		return ErrRevoked
	}
	if !now.Before(g.ExpiresAt) {
		return ErrExpired
	}
	return nil
}

func (g *Grant) clone() *Grant {
	c := *g
	c.Scopes = append([]string(nil), g.Scopes...)
	return &c
}
