package middleware

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
)

// ImmutableSuperadminGuard is a global HTTP middleware that blocks mutating
// requests (password resets, MFA changes, account updates/deletions) targeting
// the protected superadmin account, while allowing normal sign-in/sign-out flows.
func ImmutableSuperadminGuard(sessions identity.SessionStore, users identity.UserStore, protectedEmail string, sessionCookieNames ...string) func(http.Handler) http.Handler {
	protectedEmail = strings.ToLower(strings.TrimSpace(protectedEmail))
	cookieName := "krewire_session"
	if len(sessionCookieNames) > 0 && sessionCookieNames[0] != "" {
		cookieName = sessionCookieNames[0]
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isMutatingMethod(r.Method) || isAuthFlowPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			// 1. Check authenticated session (context, Bearer token, or session cookie).
			if sess := resolveSession(r, sessions, cookieName); sess != nil {
				if slices.Contains(sess.Roles, rbac.RoleSuperAdmin.Name) {
					denyImmutable(w)
					return
				}
				if protectedEmail != "" && users != nil {
					if u, err := users.GetUserByID(r.Context(), sess.UserID); err == nil {
						if strings.EqualFold(strings.TrimSpace(u.Email), protectedEmail) {
							denyImmutable(w)
							return
						}
					}
				}
			}

			// 2. Check explicit target email in query or form body (e.g. /forgot-password).
			if protectedEmail != "" {
				if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("email")), protectedEmail) {
					denyImmutable(w)
					return
				}
				if formEmail := peekFormEmail(r); formEmail != "" && strings.EqualFold(formEmail, protectedEmail) {
					denyImmutable(w)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func isAuthFlowPath(p string) bool {
	p = strings.TrimPrefix(p, "/v1/auth")
	switch p {
	case "/login", "/logout", "/2fa/challenge":
		return true
	}
	return strings.HasPrefix(p, "/oauth/") || strings.HasPrefix(p, "/saml/")
}

func resolveSession(r *http.Request, sessions identity.SessionStore, cookieName string) *identity.Session {
	if sess := SessionFromContext(r.Context()); sess != nil {
		return sess
	}
	if sessions == nil {
		return nil
	}
	token := extractToken(r)
	if token == "" && cookieName != "" {
		if c, err := r.Cookie(cookieName); err == nil {
			token = strings.TrimSpace(c.Value)
		}
	}
	if token == "" {
		return nil
	}
	sess, err := sessions.Get(r.Context(), token)
	if err != nil || sess == nil || sess.IsExpired() {
		return nil
	}
	return sess
}

func peekFormEmail(r *http.Request) string {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if !strings.Contains(ct, "application/x-www-form-urlencoded") || r.Body == nil {
		return ""
	}
	const maxPeek = 64 << 10
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPeek+1))
	if err != nil {
		return ""
	}
	// Restore the body so downstream handlers can read it normally.
	r.Body = io.NopCloser(bytes.NewReader(body))
	if len(body) > maxPeek {
		return ""
	}
	vals, err := url.ParseQuery(string(body))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(vals.Get("email"))
}

func denyImmutable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	http.Error(w, `{"error":"forbidden: immutable superadmin account"}`, http.StatusForbidden)
}
