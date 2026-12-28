package web

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

// MountService registers a service's routes cleanly at both root ("/") and
// "/<service>" so requests work identically behind https://api.krewire.com/<service>/
// (prefix-stripped by gateway) and on direct internal calls. It also registers
// GET /healthz returning {"status":"healthy","service":"krewire-<service>"}.
func MountService(r *Router, service string, register func(grp *Router)) {
	svc := strings.Trim(strings.ToLower(strings.TrimSpace(service)), "/")
	health := func(w http.ResponseWriter, _ *http.Request, _ Params) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":  "healthy",
			"service": "krewire-" + svc,
		})
	}
	r.Get("/healthz", health)
	if register != nil {
		register(r)
	}
	if svc != "" {
		grp := r.Group("/" + svc)
		grp.Get("/healthz", health)
		if register != nil {
			register(grp)
		}
	}
}

// APIKeyAuth returns middleware that validates X-API-Key or Authorization: Bearer
// against the KREWIRE_API_KEY environment variable using constant-time comparison.
func APIKeyAuth() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			expected := strings.TrimSpace(os.Getenv("KREWIRE_API_KEY"))
			provided := strings.TrimSpace(r.Header.Get("X-API-Key"))
			if provided == "" {
				if authz := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
					provided = strings.TrimSpace(authz[7:])
				}
			}
			if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid or missing api key"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ForService returns an HTTP Client pre-configured for a Krewire service.
// It resolves <SERVICE>_API_URL when set (e.g. for internal Docker networking)
// or defaults to https://api.krewire.com/<service>, and automatically attaches
// X-API-Key from KREWIRE_API_KEY when present.
func ForService(service string, opts ...ClientOption) *Client {
	svc := strings.Trim(strings.ToLower(strings.TrimSpace(service)), "/")
	envKey := strings.ToUpper(strings.ReplaceAll(svc, "-", "_")) + "_API_URL"
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv(envKey)), "/")
	if baseURL == "" {
		baseURL = "https://api.krewire.com/" + svc
	}
	defaults := []ClientOption{WithBaseURL(baseURL)}
	if key := strings.TrimSpace(os.Getenv("KREWIRE_API_KEY")); key != "" {
		defaults = append(defaults, WithHeader("X-API-Key", key))
	}
	defaults = append(defaults, opts...)
	return NewClient(defaults...)
}
