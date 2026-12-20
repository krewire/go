package delegation

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
)

// Request is one tool execution an agent asks to perform.
type Request struct {
	// TenantID is the tenant the execution targets; it must equal the
	// grant's tenant.
	TenantID string
	// AgentID and ServiceID are the presenting principals; when set they
	// must match the grant.
	AgentID   string
	ServiceID string
	// Action and Resource name the permission ("exec" on "tools").
	Action   string
	Resource string
	// TargetID optionally names the object acted on, for the audit trail.
	TargetID string
}

// Authorize checks token for req on every call: the grant must exist, be
// unrevoked and unexpired, belong to req's tenant and principals, and
// delegate the permission; with Config.Users the delegator must still be
// active and hold it. Store or audit failures refuse the execution with
// ErrUnavailable. Every decision is audited with full provenance.
func (s *Service) Authorize(ctx context.Context, token string, req Request) (*Grant, error) {
	g, err := s.decide(ctx, token, req)
	perm := rbac.Permission{Resource: req.Resource, Action: req.Action}.String()
	meta := map[string]any{"permission": perm}
	subject := g
	if subject == nil {
		subject = &Grant{TenantID: req.TenantID, AgentID: req.AgentID, ServiceID: req.ServiceID}
	}
	outcome := audit.OutcomeSuccess
	if err != nil {
		outcome = audit.OutcomeDenied
		if errors.Is(err, ErrUnavailable) {
			outcome = audit.OutcomeFailure
		}
		meta["reason"] = err.Error()
	}
	if aerr := s.recordFor(ctx, "delegation.authorize", outcome, subject, req, meta); aerr != nil && err == nil {
		return nil, aerr
	}
	if err != nil {
		return nil, err
	}
	return g, nil
}

func (s *Service) decide(ctx context.Context, token string, req Request) (*Grant, error) {
	if !strings.HasPrefix(token, TokenPrefix) {
		return nil, fmt.Errorf("%w: %w", ErrDenied, ErrNotFound)
	}
	g, err := s.store.GetByTokenHash(ctx, HashToken(token))
	if errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("%w: %w", ErrDenied, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	deny := func(reason error) (*Grant, error) { return g, fmt.Errorf("%w: %w", ErrDenied, reason) }
	if err := g.Active(s.now()); err != nil {
		return deny(err)
	}
	if req.TenantID == "" || req.TenantID != g.TenantID {
		return deny(ErrTenantMismatch)
	}
	if (req.AgentID != "" && req.AgentID != g.AgentID) || (req.ServiceID != "" && req.ServiceID != g.ServiceID) {
		return deny(ErrPrincipalMismatch)
	}
	if !grants(g.Scopes, req.Action, req.Resource) {
		return deny(ErrScopeDenied)
	}
	if s.users != nil {
		u, err := s.users.GetUserByID(ctx, g.HumanID)
		if errors.Is(err, identity.ErrUserNotFound) {
			return deny(ErrDelegatorInactive)
		}
		if err != nil {
			return g, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		if u.Status != "" && u.Status != "active" {
			return deny(ErrDelegatorInactive)
		}
		if !s.eval.Can(u.TenantID, u.Roles, g.TenantID, req.Action, req.Resource) {
			return deny(ErrScopeDenied)
		}
	}
	return g, nil
}

func grants(scopes []string, action, resource string) bool {
	if action == "" || resource == "" {
		return false
	}
	for _, sc := range scopes {
		if rbac.ParsePermission(sc).Matches(action, resource) {
			return true
		}
	}
	return false
}

// Revoke revokes a grant; subsequent Authorize calls on any replica sharing
// the store are denied. by is the revoking actor.
func (s *Service) Revoke(ctx context.Context, grantID, by string) error {
	g, err := s.store.Get(ctx, grantID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return err
		}
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := s.store.Revoke(ctx, grantID, by, s.now()); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	// The revocation stands even if it cannot be audited.
	_ = s.record(ctx, "delegation.revoke", audit.OutcomeSuccess, g, by, nil)
	return nil
}

// List returns a tenant's grants, optionally for one delegator.
func (s *Service) List(ctx context.Context, tenantID, humanID string) ([]*Grant, error) {
	return s.store.List(ctx, tenantID, humanID)
}

// Provenance returns the audit provenance of a grant.
func Provenance(g *Grant) *audit.Provenance {
	return &audit.Provenance{
		HumanID: g.HumanID, ServiceID: g.ServiceID, AgentID: g.AgentID, ApproverID: g.ApproverID,
		DelegationID: g.ID, TaskID: g.TaskID, RunID: g.RunID,
	}
}

func (s *Service) record(ctx context.Context, action, outcome string, g *Grant, actor string, meta map[string]any) error {
	if actor == "" {
		actor = g.HumanID
	}
	return s.write(ctx, &audit.Event{
		ActorID: actor, TenantID: g.TenantID, Action: action, Resource: "delegations",
		TargetID: g.ID, Status: outcome, Metadata: meta,
	}, g)
}

func (s *Service) recordFor(ctx context.Context, action, outcome string, g *Grant, req Request, meta map[string]any) error {
	actor := g.AgentID
	if actor == "" {
		actor = req.AgentID
	}
	return s.write(ctx, &audit.Event{
		ActorID: actor, TenantID: req.TenantID, Action: action, Resource: req.Resource,
		TargetID: req.TargetID, Status: outcome, Metadata: meta,
	}, g)
}

func (s *Service) write(ctx context.Context, ev *audit.Event, g *Grant) error {
	if s.ledger == nil {
		return nil
	}
	ev.Source = AuditSource
	ev.Provenance = Provenance(g)
	if err := s.ledger.Record(ctx, ev); err != nil {
		return fmt.Errorf("%w: audit ledger: %v", ErrUnavailable, err)
	}
	return nil
}
