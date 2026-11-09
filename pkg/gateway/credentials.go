package gateway

import (
	"net/http"
	"strings"
)

// Platform credentials that must never reach a tenant workload. A browser
// sends the Krewire session cookie to every host the cookie's Domain covers,
// which can include <slug>.<CLOUD_DOMAIN>, and a workload that received it
// could act as the visitor on the Cloud API.
var (
	// DefaultStripCookies names the cookies removed before proxying: the
	// Krewire session cookie and the double-submit CSRF cookie set by Auth.
	DefaultStripCookies = []string{"krewire_session", "krewire_csrf"}
	// DefaultStripBearerPrefixes lists token prefixes of platform bearer
	// credentials. "kwp_" is Auth's personal access token prefix
	// (identity.PATPrefix).
	DefaultStripBearerPrefixes = []string{"kwp_"}
)

// credentialFilter removes platform credentials from proxied requests.
type credentialFilter struct {
	cookies            map[string]bool
	bearerPrefixes     []string
	stripAuthorization bool
}

func newCredentialFilter(opts RouterOptions) credentialFilter {
	names := opts.StripCookies
	if names == nil {
		names = DefaultStripCookies
	}
	prefixes := opts.StripBearerPrefixes
	if prefixes == nil {
		prefixes = DefaultStripBearerPrefixes
	}
	f := credentialFilter{
		cookies:            make(map[string]bool, len(names)),
		stripAuthorization: opts.StripAuthorization,
	}
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			f.cookies[n] = true
		}
	}
	for _, p := range prefixes {
		if p = strings.TrimSpace(p); p != "" {
			f.bearerPrefixes = append(f.bearerPrefixes, p)
		}
	}
	return f
}

// apply edits h in place.
func (f credentialFilter) apply(h http.Header) {
	if len(f.cookies) > 0 {
		f.stripCookies(h)
	}
	if f.stripAuthorization {
		h.Del("Authorization")
		return
	}
	if len(f.bearerPrefixes) > 0 {
		f.stripPlatformBearer(h)
	}
}

// stripCookies drops the configured cookie pairs from every Cookie header and
// keeps the remaining pairs byte-for-byte.
func (f credentialFilter) stripCookies(h http.Header) {
	lines := h.Values("Cookie")
	if len(lines) == 0 {
		return
	}
	var kept []string
	for _, line := range lines {
		var pairs []string
		for _, pair := range strings.Split(line, ";") {
			trimmed := strings.TrimSpace(pair)
			if trimmed == "" {
				continue
			}
			name, _, _ := strings.Cut(trimmed, "=")
			if f.cookies[strings.TrimSpace(name)] {
				continue
			}
			pairs = append(pairs, trimmed)
		}
		if len(pairs) > 0 {
			kept = append(kept, strings.Join(pairs, "; "))
		}
	}
	h.Del("Cookie")
	for _, line := range kept {
		h.Add("Cookie", line)
	}
}

func (f credentialFilter) stripPlatformBearer(h http.Header) {
	for _, v := range h.Values("Authorization") {
		scheme, token, ok := strings.Cut(strings.TrimSpace(v), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			continue
		}
		token = strings.TrimSpace(token)
		for _, p := range f.bearerPrefixes {
			if strings.HasPrefix(token, p) {
				h.Del("Authorization")
				return
			}
		}
	}
}
