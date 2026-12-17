package web

import (
	"context"
	"html/template"
	"net/http"
)

// Tenant is a validated tenant placed in the request context by
// ResolveTenant. Handlers pass it explicitly to rendering instead of
// re-deriving it from the URL, so server and client always agree.
type Tenant struct {
	ID     string `json:"id"`
	Source string `json:"source"` // subdomain, custom-domain or path
	Host   string `json:"host"`
	// Prefix is "/<tenant>" (or "<PathPrefix>/<tenant>") for path-resolved
	// tenants and empty otherwise.
	Prefix string `json:"prefix,omitempty"`
}

// Path returns p as a tenant-local URL path: Prefix+p for a path-resolved
// tenant, p unchanged for host-resolved tenants.
func (t Tenant) Path(p string) string { return t.Prefix + p }

// TenantMetaName is the <meta> name of the hydration contract.
const TenantMetaName = "krewire-tenant"

// Meta renders the hydration contract: a <meta name="krewire-tenant"> tag
// carrying the tenant id, source and path prefix. Client code reads the
// tenant from this tag and never re-derives it from location.hostname.
func (t Tenant) Meta() template.HTML {
	esc := template.HTMLEscapeString
	return template.HTML(`<meta name="` + TenantMetaName + `" content="` + esc(t.ID) +
		`" data-source="` + esc(t.Source) + `" data-prefix="` + esc(t.Prefix) + `">`)
}

type tenantCtxKey struct{}

// WithTenant returns ctx carrying t.
func WithTenant(ctx context.Context, t Tenant) context.Context {
	return context.WithValue(ctx, tenantCtxKey{}, t)
}

// TenantFrom returns the tenant resolved for the request, if any.
func TenantFrom(ctx context.Context) (Tenant, bool) {
	t, ok := ctx.Value(tenantCtxKey{}).(Tenant)
	return t, ok
}

// Tenant returns the tenant resolved for the request, if any.
func (r *Request) Tenant() (Tenant, bool) { return TenantFrom(r.Context()) }

// TenantOptions configures ResolveTenant.
type TenantOptions struct {
	// Required answers TenantNone (main site) with OnUnresolved as well.
	Required bool
	// OnUnresolved writes the response for every outcome other than
	// TenantResolved (and TenantNone unless Required). The default writes
	// a problem response: 404 for unknown/none, 400 for invalid, 503 for a
	// failed lookup. It never names another tenant.
	OnUnresolved func(w http.ResponseWriter, r *http.Request, d TenantDecision)
}

// ResolveTenant returns middleware that resolves the tenant with res and
// places it in the request context. Unknown hosts never fall through to the
// handler, so a request cannot be served under another tenant's name.
func ResolveTenant(res TenantResolver, opts ...TenantOptions) Middleware {
	var o TenantOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	if o.OnUnresolved == nil {
		o.OnUnresolved = defaultTenantUnresolved
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d := res.Resolve(r.Context(), TenantQueryFrom(r))
			if d.HostFrom == "x-forwarded-host" {
				w.Header().Add("Vary", "X-Forwarded-Host")
			}
			switch {
			case d.Outcome == TenantResolved:
				t, _ := d.Value()
				next.ServeHTTP(w, r.WithContext(WithTenant(r.Context(), t)))
			case d.Outcome == TenantNone && !o.Required:
				next.ServeHTTP(w, r)
			default:
				o.OnUnresolved(w, r, d)
			}
		})
	}
}

func defaultTenantUnresolved(w http.ResponseWriter, _ *http.Request, d TenantDecision) {
	switch d.Outcome {
	case TenantInvalid:
		WriteProblem(w, http.StatusBadRequest, "invalid host")
	case TenantError:
		WriteProblem(w, http.StatusServiceUnavailable, "store temporarily unavailable")
	default:
		WriteProblem(w, http.StatusNotFound, "store not found")
	}
}
