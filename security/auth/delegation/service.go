package delegation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
)

// TokenPrefix marks delegation bearer tokens.
const TokenPrefix = "kwd_"

// DefaultMaxTTL caps how long a grant may live when Config.MaxTTL is zero.
const DefaultMaxTTL = 8 * time.Hour

// AuditSource is the audit Event.Source of delegation events.
const AuditSource = "delegation"

// Config configures a Service.
type Config struct {
	// Store persists grants. Use SQLStore when running several replicas.
	Store Store
	// Audit records every issue, revoke and authorization decision. When
	// set, a decision that cannot be recorded is refused (ErrUnavailable).
	Audit audit.Ledger
	// Users, when set, is consulted on every Authorize: the delegator must
	// still exist, be active and hold the requested permission.
	Users identity.UserStore
	// Evaluator resolves role permissions; nil uses rbac.NewEvaluator().
	Evaluator *rbac.Evaluator
	// MaxTTL caps grant lifetimes; zero means DefaultMaxTTL.
	MaxTTL time.Duration
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
}

// Service issues, revokes and enforces delegation grants.
type Service struct {
	store  Store
	ledger audit.Ledger
	users  identity.UserStore
	eval   *rbac.Evaluator
	maxTTL time.Duration
	now    func() time.Time
}

// NewService returns a Service; cfg.Store is required.
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, fmt.Errorf("%w: a grant store is required", ErrInvalidGrant)
	}
	s := &Service{store: cfg.Store, ledger: cfg.Audit, users: cfg.Users, eval: cfg.Evaluator, maxTTL: cfg.MaxTTL, now: cfg.Now}
	if s.eval == nil {
		s.eval = rbac.NewEvaluator()
	}
	if s.maxTTL <= 0 {
		s.maxTTL = DefaultMaxTTL
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s, nil
}

// IssueRequest describes a delegation from an authenticated human.
type IssueRequest struct {
	// Delegator is the signed-in human granting authority.
	Delegator *identity.User
	// TenantID binds the grant; empty means the delegator's tenant.
	TenantID   string
	ServiceID  string
	AgentID    string
	ApproverID string
	TaskID     string
	RunID      string
	// Scopes lists rbac permissions ("tools:exec"). Wildcards are refused.
	Scopes []string
	// TTL is the grant lifetime, at most Config.MaxTTL.
	TTL time.Duration
}

// Issue validates req and stores a grant, returning its bearer token (shown
// once; only its hash is stored).
func (s *Service) Issue(ctx context.Context, req IssueRequest) (string, *Grant, error) {
	g, err := s.validate(req)
	if err != nil {
		s.record(ctx, "delegation.issue", audit.OutcomeDenied, issueDraft(req), "", map[string]any{"reason": err.Error()})
		return "", nil, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := TokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	g.ID = "dlg_" + hex.EncodeToString(id)
	g.TokenHash = HashToken(token)
	if err := s.store.Create(ctx, g); err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := s.record(ctx, "delegation.issue", audit.OutcomeSuccess, g, "", map[string]any{
		"scopes": strings.Join(g.Scopes, " "), "expires_at": g.ExpiresAt.Format(time.RFC3339),
	}); err != nil {
		_ = s.store.Revoke(ctx, g.ID, "system:audit-unavailable", s.now())
		return "", nil, err
	}
	return token, g, nil
}

func issueDraft(req IssueRequest) *Grant {
	g := &Grant{TenantID: req.TenantID, ServiceID: req.ServiceID, AgentID: req.AgentID,
		ApproverID: req.ApproverID, TaskID: req.TaskID, RunID: req.RunID}
	if req.Delegator != nil {
		g.HumanID = req.Delegator.ID
		if g.TenantID == "" {
			g.TenantID = req.Delegator.TenantID
		}
	}
	return g
}

func (s *Service) validate(req IssueRequest) (*Grant, error) {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidGrant, fmt.Sprintf(format, a...))
	}
	d := req.Delegator
	if d == nil || d.ID == "" {
		return nil, bad("an authenticated delegating user is required")
	}
	if d.Status != "" && d.Status != "active" {
		return nil, ErrDelegatorInactive
	}
	g := issueDraft(req)
	switch {
	case g.TenantID == "":
		return nil, bad("tenant is required")
	case strings.TrimSpace(req.ServiceID) == "":
		return nil, bad("toolchain service principal is required")
	case strings.TrimSpace(req.AgentID) == "":
		return nil, bad("agent principal is required")
	case req.AgentID == d.ID || req.ServiceID == d.ID:
		return nil, bad("an agent or service cannot be the delegating user")
	case req.TTL <= 0:
		return nil, bad("ttl must be positive")
	case req.TTL > s.maxTTL:
		return nil, bad("ttl %s exceeds the maximum %s", req.TTL, s.maxTTL)
	case len(req.Scopes) == 0:
		return nil, bad("at least one scope is required")
	}
	for _, sc := range req.Scopes {
		p := rbac.ParsePermission(sc)
		if p.Resource == "" || p.Action == "" || p.Resource == "*" || p.Action == "*" || strings.Contains(sc, "*") {
			return nil, bad("scope %q must name one resource and action (no wildcards)", sc)
		}
		if !s.eval.Can(d.TenantID, d.Roles, g.TenantID, p.Action, p.Resource) {
			return nil, fmt.Errorf("%w: delegator does not hold %q in tenant %s", ErrScopeDenied, sc, g.TenantID)
		}
		g.Scopes = append(g.Scopes, p.String())
	}
	now := s.now().UTC()
	g.CreatedAt = now
	g.ExpiresAt = now.Add(req.TTL)
	return g, nil
}

// HashToken returns the stored digest of a delegation token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
