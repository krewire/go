package middleware

import (
	"context"
	"net/http"
	"strings"

	"pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
)

type superAdminCtxKey struct{}

// WithSuperAdmin stores the verified runtime is_superadmin toggle in ctx.
func WithSuperAdmin(ctx context.Context, isSuperAdmin bool) context.Context {
	return context.WithValue(ctx, superAdminCtxKey{}, isSuperAdmin)
}

// IsSuperAdmin reports whether the current request caller is the single
// designated superadmin verified by GlobalSuperAdmin middleware.
func IsSuperAdmin(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(superAdminCtxKey{}).(bool)
	return v
}

// SuperAdminConfig configures the global single-superadmin middleware.
type SuperAdminConfig struct {
	// Enabled acts as the global is_superadmin toggle. When false, superadmin
	// elevation is disabled system-wide regardless of database state.
	Enabled bool
	// SuperAdminEmail is the single designated superadmin email (case-insensitive).
	SuperAdminEmail string
	Users           identity.UserStore
	Sessions        identity.SessionStore
	CookieName      string
}

// GlobalSuperAdmin is a global HTTP middleware that enforces the single-superadmin
// invariant using the runtime is_superadmin toggle and designated SuperAdminEmail
// rather than trusting DB-stored "superadmin" roles.
//
// For the single designated account (when Enabled is true), it sets
// IsSuperAdmin(ctx)=true, sess.IsSuperAdmin=true, and id.IsSuperAdmin=true.
// For all other accounts (or when Enabled is false), it strips any "superadmin"
// role from session/identity and forces IsSuperAdmin=false.
func GlobalSuperAdmin(cfg SuperAdminConfig) func(http.Handler) http.Handler {
	targetEmail := strings.ToLower(strings.TrimSpace(cfg.SuperAdminEmail))
	cookieName := cfg.CookieName
	if cookieName == "" {
		cookieName = "krewire_session"
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			sess := resolveSession(r, cfg.Sessions, cookieName)
			id := auth.IdentityFrom(ctx)

			isSuper := false
			if cfg.Enabled && targetEmail != "" && sess != nil && cfg.Users != nil {
				if u, err := cfg.Users.GetUserByID(ctx, sess.UserID); err == nil && u != nil {
					if strings.EqualFold(strings.TrimSpace(u.Email), targetEmail) {
						isSuper = true
					}
				}
			} else if cfg.Enabled && targetEmail != "" && id != nil && id.Claims != nil {
				if em, _ := id.Claims["email"].(string); strings.EqualFold(strings.TrimSpace(em), targetEmail) {
					isSuper = true
				}
			}

			if sess != nil {
				sess.IsSuperAdmin = isSuper
				if !isSuper {
					sess.Roles = stripSuperAdminRole(sess.Roles)
				}
			}
			if id != nil {
				id.IsSuperAdmin = isSuper
				if !isSuper {
					id.Roles = stripSuperAdminRole(id.Roles)
				}
			}

			ctx = WithSuperAdmin(ctx, isSuper)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func stripSuperAdminRole(roles []string) []string {
	if len(roles) == 0 {
		return roles
	}
	out := make([]string, 0, len(roles))
	for _, role := range roles {
		if role == rbac.RoleSuperAdmin.Name {
			continue
		}
		out = append(out, role)
	}
	return out
}
