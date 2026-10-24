package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/krewire/auth/pkg/identity"
	"github.com/krewire/auth/pkg/rbac"
)

type contextKey string

const (
	sessionContextKey contextKey = "krewire_auth_session"
	tenantContextKey  contextKey = "krewire_auth_tenant"
)

// SessionFromContext extracts the authenticated Session from request context.
func SessionFromContext(ctx context.Context) *identity.Session {
	if s, ok := ctx.Value(sessionContextKey).(*identity.Session); ok {
		return s
	}
	return nil
}

// TenantFromContext extracts the active TenantID from request context.
func TenantFromContext(ctx context.Context) string {
	if t, ok := ctx.Value(tenantContextKey).(string); ok {
		return t
	}
	return ""
}

// Authenticate returns an HTTP middleware that resolves sessions from Bearer tokens or Cookies.
func Authenticate(store identity.SessionStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := extractToken(r)
			if token == "" {
				http.Error(w, `{"error":"unauthorized: missing token"}`, http.StatusUnauthorized)
				return
			}

			sess, err := store.Get(r.Context(), token)
			if err != nil || sess.IsExpired() {
				http.Error(w, `{"error":"unauthorized: invalid or expired session"}`, http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), sessionContextKey, sess)
			ctx = context.WithValue(ctx, tenantContextKey, sess.TenantID)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequirePermission verifies the authenticated user possesses the permission within the tenant.
func RequirePermission(eval *rbac.Evaluator, action, resource string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sess := SessionFromContext(r.Context())
			if sess == nil {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}

			// Target tenant may come from request header X-Tenant-ID or default to session tenant
			targetTenant := r.Header.Get("X-Tenant-ID")
			if targetTenant == "" {
				targetTenant = sess.TenantID
			}

			if !eval.Can(sess.TenantID, sess.Roles, targetTenant, action, resource) {
				http.Error(w, `{"error":"forbidden: insufficient permissions"}`, http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequireRole ensures the user possesses at least one of the specified roles.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	allowedRoles := make(map[string]bool)
	for _, r := range roles {
		allowedRoles[r] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sess := SessionFromContext(r.Context())
			if sess == nil {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}

			for _, userRole := range sess.Roles {
				if userRole == rbac.RoleSuperAdmin.Name || allowedRoles[userRole] {
					next.ServeHTTP(w, r)
					return
				}
			}

			http.Error(w, `{"error":"forbidden: role not permitted"}`, http.StatusForbidden)
		})
	}
}

func extractToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}

	if cookie, err := r.Cookie("krewire_session"); err == nil {
		return cookie.Value
	}

	return ""
}
