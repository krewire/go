package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
)

type proxyContextKey struct{}

// TrustProxy returns middleware that decides whether the chain in front of
// the server is trusted to rewrite client identity headers. When trusted,
// ClientIP honours X-Real-IP / X-Forwarded-For and IsSecure honours
// X-Forwarded-Proto. Headers are ignored for every request that did not
// pass this middleware, so they can never forge trust.
func TrustProxy(trusted bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), proxyContextKey{}, trusted)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// proxyTrusted reports whether the request passed the TrustProxy middleware.
func proxyTrusted(r *http.Request) bool {
	trusted, ok := r.Context().Value(proxyContextKey{}).(bool)
	return ok && trusted
}

// ClientIP resolves the connecting client's IP address. Trusted proxies may
// supply X-Real-IP or X-Forwarded-For; untrusted requests fall back to the
// transport peer address only.
func ClientIP(r *http.Request) string {
	if proxyTrusted(r) {
		if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
			return ip
		}
		if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
			if ip := strings.TrimSpace(strings.Split(forwarded, ",")[0]); ip != "" {
				return ip
			}
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

// IsSecure reports whether the original request reached the server over
// HTTPS, either through in-process TLS termination or through a trusted
// proxy's X-Forwarded-Proto header.
func IsSecure(r *http.Request) bool {
	return r.TLS != nil ||
		(proxyTrusted(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https"))
}
