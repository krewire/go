package storeaccess

import (
	"context"
	"errors"
	"net/http"
	"time"

	"pkg.krewire.com/go/security/auth/authz"
)

// Access names the path through which a principal reached a store.
type Access string

const (
	AccessNone    Access = "none"    // no membership and no support grant
	AccessMember  Access = "member"  // active human membership
	AccessAgent   Access = "agent"   // active agent membership under a live delegator
	AccessSupport Access = "support" // platform operator with an active SupportGrant
)

// Reasons added on top of the authz reasons.
const (
	ReasonAuditUnavailable authz.Reason = "audit_unavailable"
	ReasonStoreUnavailable authz.Reason = "store_unavailable"
)

// Target is the resource being accessed. Store must be the store that owns
// the record (resolved from the record itself, not from the URL); ID empty
// addresses the collection, as list and create do.
type Target struct {
	Store Store
	Type  string
	ID    string
}

// Decision is the authz decision plus the store context it was made in.
type Decision struct {
	authz.Decision
	Store   string `json:"store_id,omitempty"`
	Access  Access `json:"access"`
	Role    Role   `json:"role,omitempty"`
	Support string `json:"support_grant,omitempty"`
	// NotFound marks denials where the caller has no relationship to the
	// store (or asserted a different store): they answer 404 so store
	// existence is not disclosed.
	NotFound bool `json:"not_found,omitempty"`
}

// HTTPStatus maps d onto HTTP: 200 allowed, 401 unauthenticated, 404 when
// the caller has no access path to the store, 403 otherwise.
func (d Decision) HTTPStatus() int {
	switch {
	case d.Allowed():
		return http.StatusOK
	case d.Reason == authz.ReasonUnauthenticated:
		return http.StatusUnauthorized
	case d.NotFound:
		return http.StatusNotFound
	}
	return http.StatusForbidden
}

// Err returns nil when allowed and a *DeniedError otherwise.
func (d Decision) Err() error {
	if d.Allowed() {
		return nil
	}
	return &DeniedError{Code: string(d.Reason), Decision: &d}
}

// ErrDenied matches every store-access denial via errors.Is. It is the
// core authz sentinel, so callers can treat both layers alike.
var ErrDenied = authz.ErrDenied

// DeniedError carries the denial code and, for access checks, the decision.
type DeniedError struct {
	Code     string
	Decision *Decision
}

func (e *DeniedError) Error() string { return "storeaccess: denied (" + e.Code + ")" }

// Unwrap lets errors.Is(err, ErrDenied) match.
func (e *DeniedError) Unwrap() error { return ErrDenied }

// DenialCode returns the code of a *DeniedError in err's chain, or "".
func DenialCode(err error) string {
	var de *DeniedError
	if errors.As(err, &de) {
		return de.Code
	}
	return ""
}

// Option refines one decision.
type Option func(*options)

type options struct{ store string }

// InStore asserts the store the caller addressed (typically the route's
// {store} segment). A different Target.Store denies as not found, which
// closes "store A in the URL, record of store B in the body" IDOR.
func InStore(id string) Option { return func(o *options) { o.store = id } }

// Guard evaluates store access. It reads the membership (and support grant)
// on every call and caches nothing. Safe for concurrent use.
type Guard struct {
	members MembershipStore
	support SupportStore
	ev      *authz.Evaluator
	// Audit receives one event per support-path decision; an error denies
	// the request (support access is never unaudited).
	Audit func(context.Context, Event) error
	// OnDecision, when set, receives every decision.
	OnDecision func(context.Context, Decision)
	// Now overrides the clock (tests).
	Now func() time.Time
}

// NewGuard compiles the Matrix and binds the stores. support may be nil,
// which disables the break-glass path.
func NewGuard(members MembershipStore, support SupportStore) (*Guard, error) {
	if members == nil {
		return nil, errors.New("storeaccess: membership store is required")
	}
	ev, err := authz.New(Policy())
	if err != nil {
		return nil, err
	}
	return &Guard{members: members, support: support, ev: ev}, nil
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Check is Decide returning nil when allowed and a *DeniedError otherwise.
func (g *Guard) Check(ctx context.Context, p authz.Principal, action string, t Target, opts ...Option) error {
	return g.Decide(ctx, p, action, t, opts...).Err()
}

// Decide authorizes p (a verified principal: authz.Mapper output or trusted
// server code) to perform action on t. The store principal is rebuilt from
// the live membership: p's own roles and permissions never apply to store
// data, and platform authority only through an active SupportGrant.
func (g *Guard) Decide(ctx context.Context, p authz.Principal, action string, t Target, opts ...Option) Decision {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	req := authz.Request{
		Principal: authz.Principal{Subject: p.Subject, Kind: p.Kind, TenantID: p.TenantID, Method: p.Method},
		Action:    action,
		Resource:  authz.Resource{Type: t.Type, ID: t.ID, TenantID: t.Store.TenantID},
		Time:      g.now(),
	}
	d := Decision{Store: t.Store.ID, Access: AccessNone}
	switch {
	case !p.Authenticated():
		// evaluated below: unauthenticated
	case !t.Store.valid():
		return g.finish(ctx, d, g.forced(req, authz.ReasonIncompleteResource))
	case o.store != "" && o.store != t.Store.ID:
		d.NotFound = true
		return g.finish(ctx, d, g.forced(req, authz.ReasonScopeMismatch))
	default:
		var err error
		if d, err = g.bind(ctx, p, action, t, &req, d); err != nil {
			return g.finish(ctx, d, g.forced(req, ReasonStoreUnavailable))
		}
	}
	ad := g.ev.Evaluate(req)
	if d.Access == AccessSupport && g.Audit != nil {
		ev := newEvent(EventSupportAccess, req.Principal, t.Store, req.Time)
		ev.Outcome, ev.Denial, ev.SupportGrant = outcome(ad), denial(ad), d.Support
		ev.Resource, ev.ResourceID, ev.Action, ev.CrossTenant = t.Type, t.ID, action, ad.CrossTenant
		if err := g.Audit(ctx, ev); err != nil {
			ad = g.forced(req, ReasonAuditUnavailable)
		}
	} else if d.Access == AccessSupport {
		ad = g.forced(req, ReasonAuditUnavailable)
	}
	return g.finish(ctx, d, ad)
}

// bind resolves the access path and fills req.Principal with the store
// principal. A lookup failure other than ErrNotFound is returned.
func (g *Guard) bind(ctx context.Context, p authz.Principal, action string, t Target, req *authz.Request, d Decision) (Decision, error) {
	sp := &req.Principal
	m, err := g.members.Get(ctx, t.Store.ID, p.Subject)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return d, err
	}
	usable := err == nil && m.Status == StatusActive && m.TenantID == t.Store.TenantID && m.Role.Valid()
	switch {
	case usable && p.Kind == authz.KindAgent && m.Kind == MemberAgent:
		dm, derr := g.members.Get(ctx, t.Store.ID, m.DelegatedBy)
		if derr != nil && !errors.Is(derr, ErrNotFound) {
			return d, derr
		}
		live := derr == nil && m.DelegatedBy != "" && dm.Kind == MemberUser && dm.Status == StatusActive &&
			dm.TenantID == t.Store.TenantID && dm.Role.Valid()
		if !live || (p.Delegation != nil && p.Delegation.Delegator != m.DelegatedBy) {
			d.NotFound = true // agent stays without delegation: delegation_invalid
			return d, nil
		}
		exp := m.ExpiresAt
		scope := dm.Role.Permissions()
		if pd := p.Delegation; pd != nil {
			if pd.ExpiresAt.Before(exp) {
				exp = pd.ExpiresAt
			}
			if !anyGrants(pd.Scope, action, t.Type) {
				scope = nil // the caller's own delegation is narrower still
			}
		}
		sp.Roles, sp.Permissions = []string{m.Role.Claim()}, m.Role.Permissions()
		sp.Delegation = &authz.Delegation{Delegator: m.DelegatedBy, Scope: scope, ExpiresAt: exp}
		d.Access, d.Role = AccessAgent, m.Role
	case usable && p.Kind == authz.KindUser && m.Kind == MemberUser && p.Delegation == nil:
		sp.Roles, sp.Permissions = []string{m.Role.Claim()}, m.Role.Permissions()
		d.Access, d.Role = AccessMember, m.Role
	case p.Platform && p.Kind == authz.KindUser && p.Delegation == nil && g.support != nil:
		sg, ok, serr := g.support.ActiveSupport(ctx, p.Subject, t.Store.ID, req.Time)
		if serr != nil {
			return d, serr
		}
		if !ok || sg.TenantID != t.Store.TenantID {
			d.NotFound = true
			return d, nil
		}
		sp.Roles, sp.Permissions, sp.Platform = []string{RoleSupport.Claim()}, RoleSupport.Permissions(), true
		d.Access, d.Role, d.Support = AccessSupport, RoleSupport, sg.ID
	default:
		d.NotFound = true
	}
	return d, nil
}

func (g *Guard) finish(ctx context.Context, d Decision, ad authz.Decision) Decision {
	d.Decision = ad
	if !ad.Allowed() && ad.Reason == authz.ReasonCrossTenant && d.Access != AccessSupport {
		d.NotFound = true
	}
	if g.OnDecision != nil {
		g.OnDecision(ctx, d)
	}
	return d
}

func (g *Guard) forced(req authz.Request, r authz.Reason) authz.Decision {
	p := req.Principal
	return authz.Decision{
		Contract: authz.ContractVersion, Policy: g.ev.ID(), Effect: authz.Deny, Reason: r,
		Subject: p.Subject, Kind: p.Kind, OnBehalfOf: p.OnBehalfOf(), PrincipalTenant: p.TenantID,
		Action: req.Action, ResourceType: req.Resource.Type, ResourceID: req.Resource.ID,
		ResourceTenant: req.Resource.TenantID, Time: req.Time,
	}
}

func anyGrants(perms []authz.Permission, action, resource string) bool {
	for _, p := range perms {
		if p.Matches(action, resource) {
			return true
		}
	}
	return false
}

// Scope is the mandatory filter for a list query: bind both fields in the
// WHERE clause (store_id = ? AND tenant_id = ?). It exists only after an
// allowed "list" decision.
type Scope struct {
	StoreID  string
	TenantID string
}

// ListScope authorizes "list" on resourceType in store and returns the
// query scope. List endpoints must call it (not a single-record check) and
// build their query from the returned Scope only.
func (g *Guard) ListScope(ctx context.Context, p authz.Principal, resourceType string, store Store, opts ...Option) (Scope, error) {
	d := g.Decide(ctx, p, ActList, Target{Store: store, Type: resourceType}, opts...)
	if err := d.Err(); err != nil {
		return Scope{}, err
	}
	return Scope{StoreID: store.ID, TenantID: store.TenantID}, nil
}

// Filter drops every item that does not belong to s: defense in depth for
// list results after the scoped query. A zero Scope returns nothing.
func Filter[T any](s Scope, items []T, storeOf func(T) Store) []T {
	if s.StoreID == "" || s.TenantID == "" {
		return nil
	}
	out := make([]T, 0, len(items))
	for _, it := range items {
		if st := storeOf(it); st.ID == s.StoreID && st.TenantID == s.TenantID {
			out = append(out, it)
		}
	}
	return out
}

// Stores returns the active memberships through which p may reach stores
// (for a store switcher). It is a listing aid; Decide stays the boundary.
func (g *Guard) Stores(ctx context.Context, p authz.Principal) ([]Membership, error) {
	if !p.Authenticated() {
		return nil, nil
	}
	all, err := g.members.ListForUser(ctx, p.Subject)
	if err != nil {
		return nil, err
	}
	want := MemberUser
	if p.Kind == authz.KindAgent {
		want = MemberAgent
	}
	var out []Membership
	for _, m := range all {
		if m.Status == StatusActive && m.Kind == want && m.TenantID == p.TenantID && m.Role.Valid() {
			out = append(out, m)
		}
	}
	return out, nil
}
