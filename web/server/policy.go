package web

import (
	"net/http"

	"pkg.krewire.com/go/security/auth/authz"
)

// Policy is a before-gate: return an error (typically *HTTPError) to reject
// the request before it reaches the handler.
type Policy func(r *Request) error

// Require returns middleware running policies in order; the first failure is
// mapped through Error() so HTTPError policies control their status codes.
func Require(policies ...Policy) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			req := Wrap(r, nil)
			for _, p := range policies {
				if err := p(req); err != nil {
					Error(w, err)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// AfterRequest observes the finished response: fn receives the request and the
// final status (0 when the handler never wrote a status explicitly).
func AfterRequest(fn func(r *http.Request, status int)) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sw := &statusRecorder{ResponseWriter: w}
			next.ServeHTTP(sw, r)
			fn(r, sw.status)
		})
	}
}

// Authenticated requires any identity (401 otherwise).
func Authenticated() Policy {
	return func(r *Request) error {
		if IdentityFrom(r.Context()) == nil {
			return &HTTPError{Status: 401, Code: "unauthorized", Message: "authentication required"}
		}
		return nil
	}
}

// WithRoles requires the identity to carry at least one of roles (403
// otherwise, 401 when anonymous).
func WithRoles(roles ...string) Policy {
	return func(r *Request) error {
		id := IdentityFrom(r.Context())
		if id == nil {
			return &HTTPError{Status: 401, Code: "unauthorized", Message: "authentication required"}
		}
		for _, want := range roles {
			if id.HasRole(want) {
				return nil
			}
		}
		return &HTTPError{Status: 403, Code: "forbidden", Message: "insufficient role"}
	}
}

// PolicySet names policies once and references them declaratively:
//
//	var gates = web.PolicySet{"admin": web.WithRoles("admin")}
//	r.Group("/admin", jwtMW, gates.Require("admin"))
type PolicySet map[string]Policy

// Require resolves the named policies in order. Unknown names panic — a
// developer error fixed at first run, never a runtime path.
func (ps PolicySet) Require(names ...string) Middleware {
	policies := make([]Policy, len(names))
	for i, n := range names {
		p, ok := ps[n]
		if !ok {
			panic("web: unknown policy " + n)
		}
		policies[i] = p
	}
	return Require(policies...)
}

// Authorize returns a Policy enforcing resource-scoped authorization with
// the same Authorizer, and therefore the same decisions, as sec.Authorize.
// The resolver receives the wrapped request; on routes registered through
// Router, matched params are available via r.PathValue.
func Authorize(a *authz.Authorizer, action string, resolve func(*Request) (authz.Resource, error), opts ...authz.Option) Policy {
	return func(r *Request) error {
		var res authz.Resolver
		if resolve != nil {
			res = func(*http.Request) (authz.Resource, error) { return resolve(r) }
		}
		if he := authz.HTTPError(a.DecideHTTP(r.Request, action, res, opts...)); he != nil {
			return &HTTPError{Status: he.Status, Code: he.Code, Message: he.Message}
		}
		return nil
	}
}
