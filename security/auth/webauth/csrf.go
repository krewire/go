package webauth

import (
	"crypto/subtle"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"pkg.krewire.com/go/security/auth/middleware"
)

// maxFormBytes bounds the size of a form body accepted by the sign-in routes.
const maxFormBytes = 64 << 10

// maxCSRFTokenLen bounds the CSRF cookie value accepted from a client.
const maxCSRFTokenLen = 256

// csrfToken returns the CSRF token for the current browser, issuing a new
// double-submit cookie when the request carries none. When an outer layer
// (for example middleware.CSRF) has already issued a cookie of the same name
// on this response, that value is reused so both layers accept one token.
func (h *Handler) csrfToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(h.csrfCookieName); err == nil && validCSRFValue(c.Value) {
		return c.Value
	}
	for _, line := range w.Header().Values("Set-Cookie") {
		if c, err := http.ParseSetCookie(line); err == nil && c.Name == h.csrfCookieName && validCSRFValue(c.Value) {
			return c.Value
		}
	}
	token := middleware.GenerateCSRFToken()
	http.SetCookie(w, &http.Cookie{
		Name:     h.csrfCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secure(r),
		SameSite: http.SameSiteLaxMode,
	})
	return token
}

func validCSRFValue(v string) bool {
	return v != "" && len(v) <= maxCSRFTokenLen
}

// csrfProtect guards a state-changing form handler. A request is accepted
// only when
//
//   - its Origin header (or, when Origin is absent, its Referer) names this
//     host, the configured Issuer, or a configured trusted origin; requests
//     with neither header come from non-browser clients and fall through to
//     the token check; and
//   - the csrf_token form field (or X-CSRF-Token header) equals the CSRF
//     cookie (double submit).
//
// The Origin check stops sibling subdomains, which count as same-site and
// can plant cookies, from forging submissions; the token check covers
// clients that omit Origin.
func (h *Handler) csrfProtect(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		if !h.validRequestOrigin(r) || !h.validCSRFToken(r) {
			h.recordAudit(r, "auth.csrf", "failure", "", nil, map[string]any{"path": r.URL.Path})
			http.Error(w, "Permintaan ditolak: token formulir tidak valid atau kedaluwarsa. Muat ulang halaman lalu coba lagi.", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (h *Handler) validCSRFToken(r *http.Request) bool {
	cookie, err := r.Cookie(h.csrfCookieName)
	if err != nil || !validCSRFValue(cookie.Value) {
		return false
	}
	token := r.Header.Get(middleware.CSRFHeaderName)
	if token == "" {
		token = r.PostFormValue(middleware.CSRFFormField)
	}
	return token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(cookie.Value)) == 1
}

// validRequestOrigin applies the Origin/Referer half of csrfProtect.
func (h *Handler) validRequestOrigin(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		return h.allowedOrigin(r, origin)
	}
	if referer := r.Header.Get("Referer"); referer != "" {
		return h.allowedOrigin(r, referer)
	}
	return true
}

func (h *Handler) allowedOrigin(r *http.Request, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false // includes the opaque "null" origin
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	return h.trustedOrigins[strings.ToLower(u.Scheme+"://"+u.Host)]
}

// originOf normalises an absolute URL to its lower-cased scheme://host form.
func originOf(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	return strings.ToLower(u.Scheme + "://" + u.Host), true
}

// render writes an HTML page with the CSRF token and defensive headers set.
func (h *Handler) render(w http.ResponseWriter, r *http.Request, tmpl *template.Template, status int, data PageData) {
	data.CSRFToken = h.csrfToken(w, r)
	if data.BrandName == "" {
		data.BrandName = h.brandName
	}
	data.SignupDisabled = h.disableSignup
	hdr := w.Header()
	hdr.Set("Content-Type", "text/html; charset=utf-8")
	hdr.Set("Cache-Control", "no-store")
	hdr.Set("X-Frame-Options", "DENY")
	hdr.Set("Content-Security-Policy", "frame-ancestors 'none'")
	hdr.Set("Referrer-Policy", "same-origin")
	if status != 0 && status != http.StatusOK {
		w.WriteHeader(status)
	}
	_ = tmpl.Execute(w, data)
}
