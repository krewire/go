package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
)

const (
	// CSRFCookieName is the standard cookie name for double-submit CSRF tokens.
	CSRFCookieName = "krewire_csrf"
	// CSRFFormField is the standard form input name for CSRF tokens.
	CSRFFormField = "csrf_token"
	// CSRFHeaderName is the standard HTTP header for AJAX/Fetch CSRF tokens.
	CSRFHeaderName = "X-CSRF-Token"
)

// GenerateCSRFToken generates a cryptographically secure random token.
func GenerateCSRFToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// CSRFOptions configures the double-submit CSRF protection middleware.
type CSRFOptions struct {
	CookieName string
	FormField  string
	HeaderName string
	Secure     bool
}

// CSRF returns an HTTP middleware enforcing double-submit cookie CSRF validation per ADR-D1F3N.
func CSRF(opts ...CSRFOptions) func(http.Handler) http.Handler {
	cookieName := CSRFCookieName
	formField := CSRFFormField
	headerName := CSRFHeaderName
	secure := false

	if len(opts) > 0 {
		if opts[0].CookieName != "" {
			cookieName = opts[0].CookieName
		}
		if opts[0].FormField != "" {
			formField = opts[0].FormField
		}
		if opts[0].HeaderName != "" {
			headerName = opts[0].HeaderName
		}
		secure = opts[0].Secure
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(cookieName)
			var cookieToken string
			if err == nil {
				cookieToken = cookie.Value
			}

			// If no cookie exists, generate one for the client
			if cookieToken == "" {
				cookieToken = GenerateCSRFToken()
				http.SetCookie(w, &http.Cookie{
					Name:     cookieName,
					Value:    cookieToken,
					Path:     "/",
					HttpOnly: false, // Accessible to client scripts/forms for submission
					Secure:   secure || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
					SameSite: http.SameSiteLaxMode,
				})
			}

			// Safe HTTP methods do not require CSRF token validation
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
				next.ServeHTTP(w, r)
				return
			}

			// State-changing methods (POST, PUT, DELETE, PATCH): validate token
			token := r.Header.Get(headerName)
			if token == "" {
				// Fallback to form parameter
				if err := r.ParseForm(); err == nil {
					token = r.FormValue(formField)
				}
			}

			if token == "" || cookieToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(cookieToken)) != 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"bad_request","message":"CSRF token missing or mismatch"}`))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
