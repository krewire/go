package authz

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"pkg.krewire.com/go/security/auth"
)

// Mapper turns a verified auth.Identity into a Principal. It is the single
// place a product states how verified claims become authority.
type Mapper struct {
	// RolePermissions is the product-owned role-to-permission catalog in
	// Krewire Auth permission format. Malformed entries grant nothing.
	RolePermissions map[string][]string
	// PlatformRoles lists verified roles that confer platform-operator
	// authority. Empty (the default) means nobody has it: a role such as
	// "superadmin" alone never crosses tenants unless opted in here.
	PlatformRoles []string
}

// FromIdentity maps id. A nil identity or one without a subject yields the
// anonymous Principal. Only typed, verified fields are read (Subject,
// TenantID, Roles, Method); the untyped Claims map is ignored.
func (m Mapper) FromIdentity(id *auth.Identity) Principal {
	if id == nil || id.Subject == "" {
		return Principal{}
	}
	p := Principal{Subject: id.Subject, Kind: KindUser, TenantID: id.TenantID,
		Roles: slices.Clone(id.Roles), Method: id.Method}
	for _, role := range id.Roles {
		for _, s := range m.RolePermissions[role] {
			if pm, err := ParsePermission(s); err == nil {
				p.Permissions = append(p.Permissions, pm)
			}
		}
		if slices.Contains(m.PlatformRoles, role) {
			p.Platform = true
		}
	}
	return p
}

type principalKey struct{}

// WithPrincipal binds a principal built by trusted server code (an agent
// run, a background job, a service-to-service call) to ctx. It takes
// precedence over the auth.Identity in ctx. Never build the principal from
// request data.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// Authorizer binds an Evaluator to principal resolution, a clock and an
// audit hook. A zero or nil Authorizer denies everything.
type Authorizer struct {
	Evaluator *Evaluator
	Mapper    Mapper
	// Audit, when set, receives every decision (allow and deny).
	Audit func(context.Context, Decision)
	// Now overrides the clock (tests); nil means time.Now.
	Now func() time.Time
}

// Option refines a single authorization request.
type Option func(*settings)

type settings struct {
	scope     string
	scopePath string
}

// InScope asserts the tenant the caller claims to operate in. It can only
// narrow: a mismatch with the resource's tenant denies with
// ReasonScopeMismatch.
func InScope(tenant string) Option { return func(s *settings) { s.scope = tenant } }

// ScopeFromPath is InScope with the tenant read from the named route
// parameter (http.Request.PathValue) by DecideHTTP, Middleware and the
// sec/web adapters. A route without that parameter denies.
func ScopeFromPath(param string) Option { return func(s *settings) { s.scopePath = param } }

// Principal returns the principal bound to ctx: a WithPrincipal value if
// present, else the mapped auth.Identity, else anonymous.
func (a *Authorizer) Principal(ctx context.Context) Principal {
	if p, ok := ctx.Value(principalKey{}).(Principal); ok {
		return p
	}
	if a == nil {
		return Principal{}
	}
	return a.Mapper.FromIdentity(auth.IdentityFrom(ctx))
}

// Decide evaluates action on res for the principal in ctx and reports the
// decision to the audit hook. Use it in service code, event and WebSocket
// handlers, and jobs, before both reads and mutations.
func (a *Authorizer) Decide(ctx context.Context, action string, res Resource, opts ...Option) Decision {
	return a.decide(ctx, a.request(ctx, action, res, opts), "")
}

// Check is Decide returning nil when allowed and a *DeniedError otherwise.
func (a *Authorizer) Check(ctx context.Context, action string, res Resource, opts ...Option) error {
	return a.Decide(ctx, action, res, opts...).Err()
}

// Resolver loads the target's facts server-side for an HTTP request, e.g.
// by looking up the ID from the path in the product's store. Returning an
// error (not found, store failure) denies the request.
type Resolver func(*http.Request) (Resource, error)

// DecideHTTP resolves the resource for r and decides action. Anonymous
// callers are denied before the resolver runs, so no lookup is spent on
// them and nothing about the resource leaks.
func (a *Authorizer) DecideHTTP(r *http.Request, action string, resolve Resolver, opts ...Option) Decision {
	ctx := r.Context()
	req := a.request(ctx, action, Resource{}, opts)
	if !req.Principal.Authenticated() {
		return a.decide(ctx, req, "")
	}
	if param := apply(opts).scopePath; param != "" {
		if req.ScopeTenant = r.PathValue(param); req.ScopeTenant == "" {
			return a.decide(ctx, req, ReasonScopeMismatch)
		}
	}
	if resolve == nil {
		return a.decide(ctx, req, ReasonUnresolvedResource)
	}
	res, err := resolve(r)
	if err != nil {
		return a.decide(ctx, req, ReasonUnresolvedResource)
	}
	req.Resource = res
	return a.decide(ctx, req, "")
}

// Middleware enforces action on the resolved resource for plain net/http
// stacks, writing 401/403 through auth.Error on denial.
func (a *Authorizer) Middleware(action string, resolve Resolver, opts ...Option) auth.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if he := HTTPError(a.DecideHTTP(r, action, resolve, opts...)); he != nil {
				auth.Error(w, he)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HTTPError maps a denial onto the shared auth.HTTPError, or nil when
// allowed. Messages are generic: the reason stays in the audit record.
func HTTPError(d Decision) *auth.HTTPError {
	switch d.HTTPStatus() {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return auth.Unauthorized("authentication required")
	default:
		return auth.Forbidden("access denied")
	}
}

func (a *Authorizer) request(ctx context.Context, action string, res Resource, opts []Option) Request {
	req := Request{Principal: a.Principal(ctx), Action: action, Resource: res}
	if a != nil && a.Now != nil {
		req.Time = a.Now()
	} else {
		req.Time = time.Now()
	}
	req.ScopeTenant = apply(opts).scope
	return req
}

func apply(opts []Option) settings {
	var s settings
	for _, o := range opts {
		o(&s)
	}
	return s
}

// decide evaluates req, or denies with forced when set, then audits.
func (a *Authorizer) decide(ctx context.Context, req Request, forced Reason) Decision {
	var d Decision
	switch {
	case a == nil:
		d = (*Evaluator)(nil).Evaluate(req)
	case forced != "":
		d = newDecision(req).deny(forced, "")
		if a.Evaluator != nil {
			d.Policy = a.Evaluator.id
		}
	default:
		d = a.Evaluator.Evaluate(req)
	}
	if a != nil && a.Audit != nil {
		a.Audit(ctx, d)
	}
	return d
}

// ErrDenied matches every authorization denial via errors.Is.
var ErrDenied = errors.New("authz: access denied")

// DeniedError carries the denial decision for service-layer callers.
type DeniedError struct{ Decision Decision }

func (e *DeniedError) Error() string {
	return ErrDenied.Error() + " (" + string(e.Decision.Reason) + ")"
}

// Unwrap lets errors.Is(err, ErrDenied) match.
func (e *DeniedError) Unwrap() error { return ErrDenied }

// Err returns nil when allowed and a *DeniedError otherwise.
func (d Decision) Err() error {
	if d.Allowed() {
		return nil
	}
	return &DeniedError{Decision: d}
}
