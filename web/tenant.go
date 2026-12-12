package web

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
)

// TenantOutcome classifies a tenant resolution.
type TenantOutcome string

const (
	// TenantResolved means a tenant was resolved and validated.
	TenantResolved TenantOutcome = "resolved"
	// TenantNone means the request targets the main site: no tenant, not an error.
	TenantNone TenantOutcome = "none"
	// TenantUnknown means the host names no known tenant. It is answered with
	// the unresolved response (404 by default) and never falls back to the
	// path or to another tenant.
	TenantUnknown TenantOutcome = "unknown"
	// TenantInvalid means the host is malformed.
	TenantInvalid TenantOutcome = "invalid"
	// TenantError means a lookup hook failed; no tenant is served.
	TenantError TenantOutcome = "error"
)

// Tenant sources.
const (
	TenantFromSubdomain    = "subdomain"
	TenantFromCustomDomain = "custom-domain"
	TenantFromPath         = "path"
)

// TenantQuery is the input of a resolution. TenantQueryFrom builds it from a
// request; agents and tests can build it by hand for a dry run.
type TenantQuery struct {
	Host          string `json:"host"`
	ForwardedHost string `json:"forwarded_host,omitempty"`
	RemoteAddr    string `json:"remote_addr,omitempty"`
	Path          string `json:"path"`
}

// TenantQueryFrom extracts the resolution input from r. Every
// X-Forwarded-Host line is kept; the resolver decides whether to trust it.
func TenantQueryFrom(r *http.Request) TenantQuery {
	return TenantQuery{
		Host:          r.Host,
		ForwardedHost: strings.Join(r.Header.Values("X-Forwarded-Host"), ","),
		RemoteAddr:    r.RemoteAddr,
		Path:          r.URL.Path,
	}
}

// TenantDecision is the result of a resolution, including the reason. It
// carries no secrets and is safe to log or return from a debug endpoint.
type TenantDecision struct {
	Query    TenantQuery   `json:"query"`
	Outcome  TenantOutcome `json:"outcome"`
	Tenant   string        `json:"tenant,omitempty"`
	Source   string        `json:"source,omitempty"`
	Host     string        `json:"host"`      // normalised effective host
	HostFrom string        `json:"host_from"` // "host" or "x-forwarded-host"
	Prefix   string        `json:"prefix,omitempty"`
	Reason   string        `json:"reason"`
}

// Value returns the resolved tenant, if any.
func (d TenantDecision) Value() (Tenant, bool) {
	if d.Outcome != TenantResolved {
		return Tenant{}, false
	}
	return Tenant{ID: d.Tenant, Source: d.Source, Host: d.Host, Prefix: d.Prefix}, true
}

// TenantResolver maps a request to a tenant. Resolve must be side-effect
// free so it doubles as a dry run ("explain") for debugging.
type TenantResolver interface {
	Resolve(ctx context.Context, q TenantQuery) TenantDecision
}

// DefaultReservedLabels returns the labels that never resolve to a tenant.
func DefaultReservedLabels() []string {
	return []string{"www", "app", "api", "admin", "cdn", "mail", "static",
		"assets", "auth", "ftp", "smtp", "imap", "pop", "ns1", "ns2", "status"}
}

// HostTenantResolver resolves "<tenant>.<base-domain>" hosts, optional custom
// domains, and an optional "/<tenant>/..." path fallback on the main domain.
type HostTenantResolver struct {
	// BaseDomains are the domains whose single-label subdomains are tenants.
	BaseDomains []string
	// Reserved labels never resolve to a tenant, as subdomain or path
	// segment. Nil means DefaultReservedLabels().
	Reserved []string
	// MainLabels are subdomains treated as the main site (path fallback
	// applies). Nil means {"www"}.
	MainLabels []string
	// Known, when set, validates a candidate tenant. A subdomain that is
	// not known is TenantUnknown; a path segment that is not known is the
	// main site.
	Known func(ctx context.Context, tenant string) (bool, error)
	// CustomDomain maps a host outside BaseDomains to a tenant.
	CustomDomain func(ctx context.Context, host string) (tenant string, ok bool, err error)
	// PathFallback enables "/<tenant>/..." on the main domain. PathPrefix
	// (e.g. "/s") moves it to "/s/<tenant>/...".
	PathFallback bool
	PathPrefix   string
	// TrustedProxies are the peers whose X-Forwarded-Host is honoured.
	// Forwarded headers from any other peer are ignored.
	TrustedProxies []netip.Prefix
}

// Explain is a dry-run alias of Resolve: host and path in, tenant and reason
// out, without sending traffic.
func (h *HostTenantResolver) Explain(ctx context.Context, q TenantQuery) TenantDecision {
	return h.Resolve(ctx, q)
}

// Resolve implements TenantResolver.
func (h *HostTenantResolver) Resolve(ctx context.Context, q TenantQuery) TenantDecision {
	d := TenantDecision{Query: q, HostFrom: "host"}
	raw := q.Host
	if fh := lastListValue(q.ForwardedHost); fh != "" {
		if h.trusted(q.RemoteAddr) {
			raw, d.HostFrom = fh, "x-forwarded-host"
		}
	}
	host, ok := NormalizeHost(raw)
	d.Host = host
	if !ok {
		return d.with(TenantInvalid, "malformed host")
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return h.pathFallback(ctx, d, "ip-literal host is the main site")
	}
	for _, base := range h.bases() {
		if host == base {
			return h.pathFallback(ctx, d, "host is base domain "+base)
		}
		sub, found := strings.CutSuffix(host, "."+base)
		if !found {
			continue
		}
		if strings.Contains(sub, ".") {
			return d.with(TenantUnknown, "nested subdomain of "+base+" is not a tenant")
		}
		if labelIn(h.mainLabels(), sub) {
			return h.pathFallback(ctx, d, "label "+sub+" is a main-site label")
		}
		if labelIn(h.reserved(), sub) {
			return d.with(TenantNone, "label "+sub+" is reserved")
		}
		if !validLabel(sub) {
			return d.with(TenantUnknown, "label is not a valid tenant id")
		}
		if h.Known != nil {
			known, err := h.Known(ctx, sub)
			if err != nil {
				return d.with(TenantError, "tenant lookup failed")
			}
			if !known {
				return d.with(TenantUnknown, "subdomain "+sub+" is not a known tenant")
			}
		}
		d.Tenant, d.Source = sub, TenantFromSubdomain
		return d.with(TenantResolved, "subdomain of "+base)
	}
	if h.CustomDomain == nil {
		return d.with(TenantUnknown, "host matches no base domain and no custom-domain hook is set")
	}
	tenant, found, err := h.CustomDomain(ctx, host)
	switch {
	case err != nil:
		return d.with(TenantError, "custom-domain lookup failed")
	case !found:
		return d.with(TenantUnknown, "custom domain is not mapped")
	case !validLabel(tenant) || labelIn(h.reserved(), tenant):
		return d.with(TenantError, "custom-domain hook returned an invalid tenant id")
	}
	d.Tenant, d.Source = tenant, TenantFromCustomDomain
	return d.with(TenantResolved, "custom domain mapping")
}

func (h *HostTenantResolver) pathFallback(ctx context.Context, d TenantDecision, why string) TenantDecision {
	if !h.PathFallback {
		return d.with(TenantNone, why+"; path fallback disabled")
	}
	prefix := "/" + strings.Trim(h.PathPrefix, "/")
	if prefix == "/" {
		prefix = ""
	}
	rest, ok := strings.CutPrefix(d.Query.Path, prefix+"/")
	if !ok {
		return d.with(TenantNone, why+"; path is outside the fallback prefix")
	}
	seg, _, _ := strings.Cut(rest, "/")
	seg = strings.ToLower(seg)
	if !validLabel(seg) || labelIn(h.reserved(), seg) {
		return d.with(TenantNone, why+"; first path segment is not a tenant id")
	}
	if h.Known != nil {
		known, err := h.Known(ctx, seg)
		if err != nil {
			return d.with(TenantError, "tenant lookup failed")
		}
		if !known {
			return d.with(TenantNone, why+"; path segment is not a known tenant")
		}
	}
	d.Tenant, d.Source, d.Prefix = seg, TenantFromPath, prefix+"/"+seg
	return d.with(TenantResolved, why+"; path fallback")
}

func (d TenantDecision) with(o TenantOutcome, reason string) TenantDecision {
	d.Outcome, d.Reason = o, reason
	if o != TenantResolved {
		d.Tenant, d.Source, d.Prefix = "", "", ""
	}
	return d
}

func (h *HostTenantResolver) trusted(remote string) bool {
	if len(h.TrustedProxies) == 0 {
		return false
	}
	hostPart := remote
	if hp, _, err := net.SplitHostPort(remote); err == nil {
		hostPart = hp
	}
	ip, err := netip.ParseAddr(hostPart)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, p := range h.TrustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// bases returns normalised base domains, longest first so the most specific
// base wins.
func (h *HostTenantResolver) bases() []string {
	out := make([]string, 0, len(h.BaseDomains))
	for _, b := range h.BaseDomains {
		if n, ok := NormalizeHost(b); ok {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func (h *HostTenantResolver) reserved() []string {
	if h.Reserved == nil {
		return DefaultReservedLabels()
	}
	return h.Reserved
}

func (h *HostTenantResolver) mainLabels() []string {
	if h.MainLabels == nil {
		return []string{"www"}
	}
	return h.MainLabels
}

// NormalizeHost lower-cases host and strips the port and one trailing dot.
// It reports false for empty or syntactically invalid hosts.
func NormalizeHost(host string) (string, bool) {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || len(host) > 253 {
		return "", false
	}
	if strings.Contains(host, ":") { // bare IPv6 literal
		if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err != nil {
			return "", false
		}
		return strings.Trim(host, "[]"), true
	}
	for _, label := range strings.Split(host, ".") {
		if !validLabel(label) {
			return "", false
		}
	}
	return host, true
}

// validLabel reports whether s is an LDH DNS label (RFC 1123).
func validLabel(s string) bool {
	if s == "" || len(s) > 63 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func lastListValue(v string) string {
	if i := strings.LastIndexByte(v, ','); i >= 0 {
		v = v[i+1:]
	}
	return strings.TrimSpace(v)
}

func labelIn(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
