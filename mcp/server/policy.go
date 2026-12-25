// Package server implements a security-first Model Context Protocol (MCP)
// server with authentication, SSO, license tiering, rate limiting, RBAC, and
// tamper-evident audit logging.
package server

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	"pkg.krewire.com/go/security/auth/rbac"
	"pkg.krewire.com/go/security/license"
)

var (
	// ErrUnauthenticated indicates the caller has no verified Principal.
	ErrUnauthenticated = errors.New("mcp/server: authentication required")
	// ErrForbidden indicates the caller's RBAC roles or tenant boundary deny access.
	ErrForbidden = errors.New("mcp/server: permission denied")
	// ErrTierRequired indicates the caller's license tier is below MinTier.
	ErrTierRequired = errors.New("mcp/server: higher license tier required")
	// ErrFeatureRequired indicates the caller's license lacks RequiredFeature.
	ErrFeatureRequired = errors.New("mcp/server: required license feature missing")
	// ErrRateLimited indicates the caller exceeded their tier's request quota.
	ErrRateLimited = errors.New("mcp/server: tier rate limit exceeded")
)

// Policy defines the tiering and RBAC requirements for an MCP tool, resource,
// or prompt.
type Policy struct {
	// MinTier is the minimum canonical license tier required (e.g. "free",
	// "pro", "team", "enterprise", "platform"). Empty defaults to "free".
	MinTier string

	// RequiredFeature is an optional license feature flag required to access
	// this capability (checked via license.Posture.HasFeature).
	RequiredFeature string

	// RequiredPermission is the RBAC permission checked against rbac.Evaluator.
	// If both Resource and Action are empty, a default permission is derived
	// from the capability type and name (e.g. "tools:<name>:execute").
	RequiredPermission rbac.Permission

	// AllowAnonymous permits unauthenticated access when Server.AllowAnonymous
	// is also enabled.
	AllowAnonymous bool
}

// TierQuota defines rate limits and session bounds for a license tier.
type TierQuota struct {
	RequestsPerMinute     int
	MaxConcurrentSessions int
}

// DefaultTierQuotas returns standard per-tier rate limits and session bounds.
func DefaultTierQuotas() map[string]TierQuota {
	return map[string]TierQuota{
		license.TierFree:       {RequestsPerMinute: 30, MaxConcurrentSessions: 2},
		license.TierPro:        {RequestsPerMinute: 120, MaxConcurrentSessions: 10},
		license.TierTeam:       {RequestsPerMinute: 300, MaxConcurrentSessions: 25},
		license.TierEnterprise: {RequestsPerMinute: 1000, MaxConcurrentSessions: 100},
		license.TierPlatform:   {RequestsPerMinute: 5000, MaxConcurrentSessions: 500},
	}
}

// TierLimiter enforces per-tenant/user sliding-window request quotas based on
// the caller's active license tier.
type TierLimiter struct {
	mu      sync.Mutex
	quotas  map[string]TierQuota
	window  time.Duration
	records map[string][]time.Time
}

// NewTierLimiter constructs a sliding-window TierLimiter with the given quotas.
func NewTierLimiter(quotas map[string]TierQuota, window time.Duration) *TierLimiter {
	if len(quotas) == 0 {
		quotas = DefaultTierQuotas()
	}
	if window <= 0 {
		window = time.Minute
	}
	cp := make(map[string]TierQuota, len(quotas))
	for k, v := range quotas {
		cp[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return &TierLimiter{
		quotas:  cp,
		window:  window,
		records: make(map[string][]time.Time),
	}
}

// QuotaFor returns the configured TierQuota for tier, falling back to TierFree.
func (l *TierLimiter) QuotaFor(tier string) TierQuota {
	t := strings.ToLower(strings.TrimSpace(tier))
	if q, ok := l.quotas[t]; ok {
		return q
	}
	if q, ok := l.quotas[license.TierFree]; ok {
		return q
	}
	return TierQuota{RequestsPerMinute: 30, MaxConcurrentSessions: 2}
}

// Allow checks and records one request for key under tier.
// A non-positive RequestsPerMinute disables rate limiting for that tier.
func (l *TierLimiter) Allow(key, tier string) (allowed bool, retryAfter time.Duration, remaining int) {
	q := l.QuotaFor(tier)
	if q.RequestsPerMinute <= 0 {
		return true, 0, -1
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-l.window)

	timestamps := l.records[key]
	valid := timestamps[:0]
	for _, ts := range timestamps {
		if ts.After(cutoff) {
			valid = append(valid, ts)
		}
	}

	if len(valid) >= q.RequestsPerMinute {
		l.records[key] = valid
		wait := valid[0].Add(l.window).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait, 0
	}

	valid = append(valid, now)
	l.records[key] = valid

	if len(l.records) > 2048 {
		for k, v := range l.records {
			if len(v) == 0 || v[len(v)-1].Before(cutoff) {
				delete(l.records, k)
			}
		}
	}

	return true, 0, q.RequestsPerMinute - len(valid)
}

// Authorize evaluates whether principal satisfies policy under evaluator.
func Authorize(evaluator *rbac.Evaluator, principal *mcpauth.Principal, targetTenant string, policy Policy, defaultPerm rbac.Permission) error {
	if principal == nil {
		if policy.AllowAnonymous {
			return nil
		}
		return ErrUnauthenticated
	}

	posture := principal.EffectivePosture()
	minTier := strings.ToLower(strings.TrimSpace(policy.MinTier))
	if minTier != "" && !posture.Allows(minTier) {
		return fmt.Errorf("%w: requires %s (active: %s)", ErrTierRequired, minTier, posture.Tier)
	}

	if feat := strings.TrimSpace(policy.RequiredFeature); feat != "" {
		if !posture.HasFeature(feat) && !hasFeature(principal.Features, feat) {
			return fmt.Errorf("%w: %s", ErrFeatureRequired, feat)
		}
	}

	perm := policy.RequiredPermission
	if perm.Resource == "" && perm.Action == "" {
		perm = defaultPerm
	}
	if perms, hasScopedPerms := extractPermissions(principal.Claims); hasScopedPerms {
		if !hasMatchingPermission(perms, perm) {
			return fmt.Errorf("%w: %s", ErrForbidden, perm.String())
		}
		return nil
	}

	if evaluator == nil {
		evaluator = rbac.NewEvaluator()
	}
	if !evaluator.Can(principal.TenantID, principal.Roles, targetTenant, perm.Action, perm.Resource) {
		return fmt.Errorf("%w: %s", ErrForbidden, perm.String())
	}

	return nil
}

func extractPermissions(claims map[string]any) ([]string, bool) {
	if len(claims) == 0 {
		return nil, false
	}
	raw, ok := claims["permissions"]
	if !ok || raw == nil {
		return nil, false
	}
	switch v := raw.(type) {
	case []string:
		return v, len(v) > 0
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out, len(out) > 0
	default:
		return nil, false
	}
}

func hasMatchingPermission(perms []string, target rbac.Permission) bool {
	for _, p := range perms {
		p = strings.TrimSpace(p)
		if p == "*" || p == "*:*" {
			return true
		}
		parts := strings.SplitN(p, ":", 2)
		if len(parts) != 2 {
			continue
		}
		resMatch := parts[0] == "*" || strings.EqualFold(parts[0], target.Resource)
		actMatch := parts[1] == "*" || strings.EqualFold(parts[1], target.Action)
		if resMatch && actMatch {
			return true
		}
	}
	return false
}

func hasFeature(features []string, target string) bool {
	for _, f := range features {
		if f == "*" || strings.EqualFold(f, target) {
			return true
		}
	}
	return false
}
