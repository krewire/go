# Host-based multi-tenant routing

One `web` application can serve many stores. The tenant is resolved from the
request host (`<store>.<base-domain>`), from a custom domain, or from a
`/<store>/...` path on the main domain, and passed explicitly to rendering.
The URL is never rewritten: rewriting `store.example.com/x` to `/store/x` in
middleware makes server rendering and client navigation disagree.

```go
res := &web.HostTenantResolver{
    BaseDomains:    []string{"example.com"},
    PathFallback:   true, // example.com/shop/... → shop
    Known:          stores.Exists,       // func(ctx, id) (bool, error)
    CustomDomain:   stores.ByDomain,     // func(ctx, host) (id, ok, err)
    TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
}
app.Use(web.ResolveTenant(res))

app.Router().Get("/", func(w http.ResponseWriter, r *http.Request, _ web.Params) {
    t, ok := web.TenantFrom(r.Context()) // or req.Tenant() on *web.Request
    ...
})
```

## Resolution rules

| Input | Outcome |
| --- | --- |
| `shop.example.com` | tenant `shop` (source `subdomain`) |
| `ShOp.Example.COM`, `shop.example.com:8443`, `shop.example.com.` | same tenant: hosts are lower-cased, the port and one trailing dot are dropped |
| `example.com`, `www.example.com` (`MainLabels`) | main site; path fallback applies |
| any reserved label (`DefaultReservedLabels`: `www app api admin cdn mail static ...`) | no tenant, never a store |
| `example.com/shop/...` | tenant `shop` (source `path`, `Prefix` `/shop`) when `PathFallback` is set |
| `acme.example.com/shop/...` | tenant `acme`: the host always wins over the path |
| `nope.example.com` (not `Known`), `a.b.example.com` | `unknown`: 404 by default, never the path or another tenant |
| `shop.com` | `CustomDomain` hook; unmapped → `unknown`, failing lookup → `error` (503) |

`Known` is optional; without it every valid label under a base domain is a
tenant. With `PathFallback`, configure `Known` or a `PathPrefix` (e.g. `/s`)
so main-site pages such as `/about` are not mistaken for stores.

`ResolveTenant(res, web.TenantOptions{...})` accepts `Required` (answer the
main site as unresolved too) and `OnUnresolved` to replace the default
responses (404 unknown, 400 malformed host, 503 failed lookup). Lookup errors
are never echoed to the client or into the decision reason.

## Trusted proxies

`X-Forwarded-Host` is honoured only when the direct peer (`RemoteAddr`) is in
`TrustedProxies`; from any other peer it is ignored, so a client cannot ask to
be served under another tenant's name. When several values are present the
last one (added by the nearest, trusted proxy) is used; configure the edge
proxy to overwrite the header. The middleware adds `Vary: X-Forwarded-Host`
whenever the forwarded value was used.

## Explain (dry run)

`res.Explain(ctx, web.TenantQuery{Host: "shop.example.com", Path: "/x"})`
returns the same `TenantDecision` the middleware would act on: the input, the
normalised host, which header it came from, the outcome, the tenant and a
human-readable reason. It is JSON-serialisable and contains no secrets, so
agents can debug routing without sending traffic.

## Hydration contract

The client must use the tenant the server resolved, never re-derive it from
`location.hostname`. Render `{{ .Tenant.Meta }}` (a `web.Tenant`) in the
document head:

```html
<meta name="krewire-tenant" content="shop" data-source="path" data-prefix="/shop">
```

Client code reads `content` as the tenant id and prepends `data-prefix` to
in-app links (`Tenant.Path("/cart")` does the same on the server).

## Wildcard DNS and TLS

Subdomain stores need a wildcard DNS record (`*.example.com`) **and** a
wildcard certificate. ACME HTTP-01 cannot issue wildcard certificates: use
DNS-01 or an origin certificate behind a TLS-terminating proxy (verify against
your certificate authority's documentation). Custom domains need their own
certificate per host. Certificate issuance, DNS management and edge routing
are out of scope for `web` and tracked in
[#284](https://github.com/krewire/krewire/issues/284). Authorization for the
resolved tenant is tracked in #830 and #145.
