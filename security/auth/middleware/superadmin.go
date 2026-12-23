package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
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

// RogueSuperAdminEvent describes an unauthorized superadmin account detected
// and quarantined by the system.
type RogueSuperAdminEvent struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Action string `json:"action"`
}

// SuperAdminConfig configures the global single-superadmin middleware.
type SuperAdminConfig struct {
	// Enabled acts as the global is_superadmin toggle. When false, superadmin
	// elevation is disabled system-wide regardless of database state.
	Enabled bool
	// SuperAdminEmail is the single designated superadmin email (case-insensitive).
	SuperAdminEmail string
	// SystemID binds the permanent superadmin license hash to this specific system.
	SystemID string
	// LicenseKey is the runtime permanent license key presented by this system.
	LicenseKey string
	// LicenseHash is the expected SHA-256 hash of the permanent superadmin license.
	LicenseHash string
	// RequireLicense enforces permanent license verification even if LicenseHash is unset.
	RequireLicense bool
	Users          identity.UserStore
	Sessions       identity.SessionStore
	CookieName     string
	// QuarantineOnTamper suspends rogue superadmin accounts and revokes their
	// sessions when manual DB tampering is detected (defaults to true).
	QuarantineOnTamper *bool
	// OnRogueDetected is invoked whenever an unauthorized superadmin is detected.
	OnRogueDetected func(RogueSuperAdminEvent)
}

func (c SuperAdminConfig) shouldQuarantine() bool {
	if c.QuarantineOnTamper == nil {
		return true
	}
	return *c.QuarantineOnTamper
}

// GlobalSuperAdmin is a global HTTP middleware that enforces the single-superadmin
// invariant using the runtime is_superadmin toggle and designated SuperAdminEmail
// rather than trusting DB-stored "superadmin" roles.
//
// If another user holds superadmin privileges (e.g., via manual DB tampering),
// GlobalSuperAdmin strips the privileges, suspends the rogue account, revokes
// its sessions, logs a security alert, and rejects the request with 403.
func GlobalSuperAdmin(cfg SuperAdminConfig) func(http.Handler) http.Handler {
	targetEmail := strings.ToLower(strings.TrimSpace(cfg.SuperAdminEmail))
	cookieName := cfg.CookieName
	if cookieName == "" {
		cookieName = "krewire_session"
	}
	quarantine := cfg.shouldQuarantine()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			sess := resolveSession(r, cfg.Sessions, cookieName)
			id := auth.IdentityFrom(ctx)

			isSuper := false
			var loadedUser *identity.User
			if sess != nil && cfg.Users != nil {
				if u, err := cfg.Users.GetUserByID(ctx, sess.UserID); err == nil && u != nil {
					loadedUser = u
					if cfg.Enabled && targetEmail != "" && strings.EqualFold(strings.TrimSpace(u.Email), targetEmail) {
						isSuper = true
					}
				}
			} else if cfg.Enabled && targetEmail != "" && id != nil && id.Claims != nil {
				if em, _ := id.Claims["email"].(string); strings.EqualFold(strings.TrimSpace(em), targetEmail) {
					isSuper = true
				}
			}

			// Verify permanent hashed superadmin license when configured or required.
			if isSuper {
				expectedHash := strings.TrimSpace(cfg.LicenseHash)
				if expectedHash == "" && loadedUser != nil {
					expectedHash = strings.TrimSpace(loadedUser.SuperAdminLicenseHash)
				}
				if cfg.RequireLicense || expectedHash != "" {
					em := targetEmail
					if loadedUser != nil && loadedUser.Email != "" {
						em = loadedUser.Email
					}
					if !identity.VerifySuperAdminLicense(em, cfg.SystemID, cfg.LicenseKey, expectedHash) {
						slog.Error("security: superadmin permanent license verification failed", "email", em, "system_id", cfg.SystemID)
						if sess != nil {
							sess.IsSuperAdmin = false
							sess.Roles = stripSuperAdminRole(sess.Roles)
						}
						if id != nil {
							id.IsSuperAdmin = false
							id.Roles = stripSuperAdminRole(id.Roles)
						}
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusForbidden)
						_, _ = w.Write([]byte(`{"code":"forbidden","message":"invalid or missing permanent superadmin license"}`))
						return
					}
				}
			}

			// Detect manual DB tampering: a non-designated user holding superadmin privileges.
			if !isSuper && targetEmail != "" && hasRogueSuperAdmin(loadedUser, sess, id) {
				if sess != nil {
					sess.IsSuperAdmin = false
					sess.Roles = stripSuperAdminRole(sess.Roles)
				}
				if id != nil {
					id.IsSuperAdmin = false
					id.Roles = stripSuperAdminRole(id.Roles)
				}
				if quarantine && loadedUser != nil {
					ev := quarantineRogueUser(ctx, cfg.Users, cfg.Sessions, loadedUser)
					if cfg.OnRogueDetected != nil {
						cfg.OnRogueDetected(ev)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"code":"forbidden","message":"unauthorized superadmin privileges detected; account quarantined"}`))
				return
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

// QuarantineRogueSuperAdmins scans users in the store and automatically strips
// superadmin privileges, suspends, and revokes sessions for any account other
// than the single designatedEmail.
func QuarantineRogueSuperAdmins(
	ctx context.Context,
	users identity.UserStore,
	sessions identity.SessionStore,
	designatedEmail string,
	onDetected func(RogueSuperAdminEvent),
) ([]RogueSuperAdminEvent, error) {
	targetEmail := strings.ToLower(strings.TrimSpace(designatedEmail))
	if users == nil || targetEmail == "" {
		return nil, nil
	}

	const pageSize = 500
	var events []RogueSuperAdminEvent
	for offset := 0; ; offset += pageSize {
		list, err := users.ListUsers(ctx, "", pageSize, offset)
		if err != nil {
			return events, err
		}
		for _, u := range list {
			if u == nil || strings.EqualFold(strings.TrimSpace(u.Email), targetEmail) {
				continue
			}
			if u.IsSuperAdmin || slices.Contains(u.Roles, rbac.RoleSuperAdmin.Name) {
				ev := quarantineRogueUser(ctx, users, sessions, u)
				events = append(events, ev)
				if onDetected != nil {
					onDetected(ev)
				}
			}
		}
		if len(list) < pageSize {
			break
		}
	}
	return events, nil
}

func hasRogueSuperAdmin(u *identity.User, sess *identity.Session, id *auth.Identity) bool {
	if u != nil && (u.IsSuperAdmin || slices.Contains(u.Roles, rbac.RoleSuperAdmin.Name)) {
		return true
	}
	if sess != nil && (sess.IsSuperAdmin || slices.Contains(sess.Roles, rbac.RoleSuperAdmin.Name)) {
		return true
	}
	if id != nil && (id.IsSuperAdmin || slices.Contains(id.Roles, rbac.RoleSuperAdmin.Name)) {
		return true
	}
	return false
}

func quarantineRogueUser(ctx context.Context, users identity.UserStore, sessions identity.SessionStore, u *identity.User) RogueSuperAdminEvent {
	u.IsSuperAdmin = false
	u.Roles = stripSuperAdminRole(u.Roles)
	u.Status = "suspended"
	if users != nil {
		if err := users.UpdateUser(ctx, u); err != nil {
			slog.Error("security: failed to persist quarantined rogue superadmin", "user_id", u.ID, "email", u.Email, "error", err)
		}
	}
	if sessions != nil {
		if err := sessions.DeleteUserSessions(ctx, u.ID); err != nil {
			slog.Error("security: failed to revoke rogue superadmin sessions", "user_id", u.ID, "email", u.Email, "error", err)
		}
	}
	slog.Error("security: rogue superadmin detected and quarantined", "user_id", u.ID, "email", u.Email)
	return RogueSuperAdminEvent{
		UserID: u.ID,
		Email:  u.Email,
		Action: "stripped_suspended_and_revoked",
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
