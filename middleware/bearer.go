package middleware

import (
	"context"
	"net/http"

	"github.com/krewire/services/auth/identity"
)

const patContextKey contextKey = "krewire_auth_pat"

// PATFromContext extracts the personal access token used to authenticate the
// request. It returns nil for cookie-session authenticated requests.
func PATFromContext(ctx context.Context) *identity.PersonalAccessToken {
	if p, ok := ctx.Value(patContextKey).(*identity.PersonalAccessToken); ok {
		return p
	}
	return nil
}

// AuthenticateBearer returns an HTTP middleware that authenticates requests
// carrying either a `kwp_` personal access token or a session token in the
// Authorization header (or session cookie).
//
// Personal access tokens are projected onto an identity.Session so downstream
// authorization middleware (RequirePermission, RequireRole) behaves identically
// for machine-to-machine and interactive callers. tokens may be nil, in which
// case personal access tokens are rejected.
func AuthenticateBearer(sessions identity.SessionStore, tokens *identity.TokenService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			credential := extractToken(r)
			if credential == "" {
				http.Error(w, `{"error":"unauthorized: missing token"}`, http.StatusUnauthorized)
				return
			}

			if identity.IsPAT(credential) {
				if tokens == nil {
					http.Error(w, `{"error":"unauthorized: personal access tokens are not enabled"}`, http.StatusUnauthorized)
					return
				}

				pat, err := tokens.Authenticate(r.Context(), credential)
				if err != nil {
					http.Error(w, `{"error":"unauthorized: invalid or expired token"}`, http.StatusUnauthorized)
					return
				}

				ctx := sessionContext(r.Context(), pat.Session())
				ctx = context.WithValue(ctx, patContextKey, pat)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			if sessions == nil {
				http.Error(w, `{"error":"unauthorized: session authentication is not enabled"}`, http.StatusUnauthorized)
				return
			}

			sess, err := sessions.Get(r.Context(), credential)
			if err != nil || sess.IsExpired() {
				http.Error(w, `{"error":"unauthorized: invalid or expired session"}`, http.StatusUnauthorized)
				return
			}

			next.ServeHTTP(w, r.WithContext(sessionContext(r.Context(), sess)))
		})
	}
}
