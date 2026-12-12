package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func testResolver() *HostTenantResolver {
	known := map[string]bool{"shop": true, "acme": true, "brand": true}
	return &HostTenantResolver{
		BaseDomains:  []string{"example.com", "localhost"},
		PathFallback: true,
		Known: func(_ context.Context, t string) (bool, error) {
			if t == "boom" {
				return false, errors.New("db down: secret dsn")
			}
			return known[t], nil
		},
		CustomDomain: func(_ context.Context, host string) (string, bool, error) {
			switch host {
			case "shop.com", "www.shop.com":
				return "shop", true, nil
			case "broken.com":
				return "", false, errors.New("lookup failed")
			case "evil.com":
				return "Admin!", true, nil
			}
			return "", false, nil
		},
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	}
}

func TestHostTenantResolver(t *testing.T) {
	cases := []struct {
		name, host, fwd, remote, path string
		outcome                       TenantOutcome
		tenant, source, prefix        string
	}{
		{name: "subdomain", host: "shop.example.com", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
		{name: "www is main site", host: "www.example.com", path: "/", outcome: TenantNone},
		{name: "apex is main site", host: "example.com", path: "/", outcome: TenantNone},
		{name: "path fallback", host: "example.com", path: "/shop/products/1", outcome: TenantResolved, tenant: "shop", source: TenantFromPath, prefix: "/shop"},
		{name: "path fallback on www", host: "www.example.com", path: "/acme", outcome: TenantResolved, tenant: "acme", source: TenantFromPath, prefix: "/acme"},
		{name: "host beats path", host: "acme.example.com", path: "/shop/x", outcome: TenantResolved, tenant: "acme", source: TenantFromSubdomain},
		{name: "unknown path segment is main site", host: "example.com", path: "/about", outcome: TenantNone},
		{name: "reserved path segment", host: "example.com", path: "/api/shop", outcome: TenantNone},
		{name: "mixed case", host: "ShOp.Example.COM", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
		{name: "port", host: "shop.example.com:8443", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
		{name: "trailing dot", host: "shop.example.com.", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
		{name: "trailing dot and port", host: "SHOP.example.com.:8443", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
		{name: "localhost dev", host: "shop.localhost:3000", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
		{name: "unknown subdomain", host: "nope.example.com", path: "/shop/x", outcome: TenantUnknown},
		{name: "nested subdomain", host: "a.shop.example.com", path: "/", outcome: TenantUnknown},
		{name: "lookup error", host: "boom.example.com", path: "/", outcome: TenantError},
		{name: "malformed host", host: "sh_op.example.com", path: "/", outcome: TenantInvalid},
		{name: "empty host", host: "", path: "/", outcome: TenantInvalid},
		{name: "ip literal", host: "127.0.0.1:8080", path: "/", outcome: TenantNone},
		{name: "ip literal path fallback", host: "[::1]:8080", path: "/shop", outcome: TenantResolved, tenant: "shop", source: TenantFromPath, prefix: "/shop"},
		{name: "custom domain", host: "Shop.COM.", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromCustomDomain},
		{name: "custom domain unmapped", host: "other.com", path: "/shop", outcome: TenantUnknown},
		{name: "custom domain failing lookup", host: "broken.com", path: "/shop", outcome: TenantError},
		{name: "custom domain invalid id", host: "evil.com", path: "/", outcome: TenantError},
		{name: "forged forwarded host from untrusted peer", host: "acme.example.com", fwd: "shop.example.com", remote: "203.0.113.9:5555", path: "/", outcome: TenantResolved, tenant: "acme", source: TenantFromSubdomain},
		{name: "forwarded host from trusted proxy", host: "internal:8080", fwd: "shop.example.com", remote: "10.1.2.3:5555", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
		{name: "trusted proxy uses last forwarded value", host: "internal", fwd: "acme.example.com, shop.example.com", remote: "10.1.2.3:1", path: "/", outcome: TenantResolved, tenant: "shop", source: TenantFromSubdomain},
	}
	for _, reserved := range DefaultReservedLabels() {
		if reserved == "www" {
			continue
		}
		cases = append(cases, struct {
			name, host, fwd, remote, path string
			outcome                       TenantOutcome
			tenant, source, prefix        string
		}{name: "reserved " + reserved, host: reserved + ".example.com", path: "/shop", outcome: TenantNone})
	}
	r := testResolver()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := r.Resolve(context.Background(), TenantQuery{Host: tc.host, ForwardedHost: tc.fwd, RemoteAddr: tc.remote, Path: tc.path})
			if d.Outcome != tc.outcome || d.Tenant != tc.tenant || d.Source != tc.source || d.Prefix != tc.prefix {
				t.Fatalf("got %+v", d)
			}
			if d.Reason == "" {
				t.Fatal("decision has no reason")
			}
			if strings.Contains(d.Reason, "secret") || strings.Contains(d.Reason, "db down") {
				t.Fatalf("reason leaks lookup error: %q", d.Reason)
			}
		})
	}
}

func TestHostTenantResolverWithoutKnown(t *testing.T) {
	r := &HostTenantResolver{BaseDomains: []string{"example.com"}}
	if d := r.Resolve(context.Background(), TenantQuery{Host: "anything.example.com"}); d.Tenant != "anything" {
		t.Fatalf("got %+v", d)
	}
	if d := r.Resolve(context.Background(), TenantQuery{Host: "shop.com"}); d.Outcome != TenantUnknown {
		t.Fatalf("no hook must be unknown, got %+v", d)
	}
	r.PathFallback, r.PathPrefix = true, "/s/"
	d := r.Resolve(context.Background(), TenantQuery{Host: "example.com", Path: "/s/shop/cart"})
	if d.Tenant != "shop" || d.Prefix != "/s/shop" {
		t.Fatalf("got %+v", d)
	}
	if d := r.Resolve(context.Background(), TenantQuery{Host: "example.com", Path: "/shop/cart"}); d.Outcome != TenantNone {
		t.Fatalf("outside prefix must be main site, got %+v", d)
	}
}

func TestTenantExplainIsJSON(t *testing.T) {
	d := testResolver().Explain(context.Background(), TenantQuery{Host: "nope.example.com", Path: "/"})
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"outcome":"unknown"`, `"host":"nope.example.com"`, `"reason":"subdomain nope is not a known tenant"`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("explain %s missing %s", b, want)
		}
	}
}

func TestResolveTenantMiddleware(t *testing.T) {
	var seen Tenant
	var had bool
	h := ResolveTenant(testResolver())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, had = TenantFrom(r.Context())
		_, _ = w.Write([]byte(seen.Meta()))
	}))
	cases := []struct {
		host, fwd, remote string
		status            int
		tenant            string
	}{
		{host: "shop.example.com", status: 200, tenant: "shop"},
		{host: "nope.example.com", status: 404},
		{host: "boom.example.com", status: 503},
		{host: "bad_host", status: 400},
		{host: "nope.example.com", fwd: "shop.example.com", remote: "198.51.100.1:1", status: 404},
		{host: "internal", fwd: "acme.example.com", remote: "10.0.0.1:1", status: 200, tenant: "acme"},
	}
	for _, tc := range cases {
		seen, had = Tenant{}, false
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = tc.host
		if tc.fwd != "" {
			req.Header.Set("X-Forwarded-Host", tc.fwd)
		}
		if tc.remote != "" {
			req.RemoteAddr = tc.remote
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.status || seen.ID != tc.tenant || had != (tc.tenant != "") {
			t.Fatalf("%s: status %d tenant %q", tc.host, rec.Code, seen.ID)
		}
		if tc.status != 200 && strings.Contains(rec.Body.String(), "shop") {
			t.Fatalf("%s: unresolved response names a tenant: %s", tc.host, rec.Body)
		}
		if tc.tenant != "" && !strings.Contains(rec.Body.String(), `<meta name="krewire-tenant" content="`+tc.tenant+`"`) {
			t.Fatalf("meta tag missing: %s", rec.Body)
		}
	}
}

func TestResolveTenantNoneAndCustomResponse(t *testing.T) {
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if _, ok := TenantFrom(r.Context()); ok {
			t.Fatal("main site must carry no tenant")
		}
	})
	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "www.example.com"
	ResolveTenant(testResolver())(next).ServeHTTP(httptest.NewRecorder(), req)
	if !called {
		t.Fatal("main site must reach the handler")
	}
	called = false
	rec := httptest.NewRecorder()
	ResolveTenant(testResolver(), TenantOptions{Required: true, OnUnresolved: func(w http.ResponseWriter, _ *http.Request, d TenantDecision) {
		w.WriteHeader(http.StatusTeapot)
	}})(next).ServeHTTP(rec, req)
	if called || rec.Code != http.StatusTeapot {
		t.Fatalf("required tenant: called=%v code=%d", called, rec.Code)
	}
}

func TestTenantHelpers(t *testing.T) {
	tn := Tenant{ID: "shop", Source: TenantFromPath, Prefix: "/shop"}
	if tn.Path("/cart") != "/shop/cart" || (Tenant{ID: "shop"}).Path("/cart") != "/cart" {
		t.Fatal("Path")
	}
	if got := (Tenant{ID: `"><script>`}).Meta(); strings.Contains(string(got), "<script>") {
		t.Fatalf("meta not escaped: %s", got)
	}
	req := Wrap(httptest.NewRequest("GET", "/", nil).WithContext(WithTenant(context.Background(), tn)), nil)
	if got, ok := req.Tenant(); !ok || got != tn {
		t.Fatal("Request.Tenant")
	}
	for in, want := range map[string]string{"A.B.": "a.b", "[::1]": "::1", "x.y:80": "x.y"} {
		if got, ok := NormalizeHost(in); !ok || got != want {
			t.Fatalf("NormalizeHost(%q)=%q", in, got)
		}
	}
	for _, bad := range []string{"-a.b", "a..b", "a b", strings.Repeat("a", 64) + ".com"} {
		if _, ok := NormalizeHost(bad); ok {
			t.Fatalf("NormalizeHost(%q) accepted", bad)
		}
	}
}
