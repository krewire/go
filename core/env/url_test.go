package env

import "testing"

func TestURLResolverPrecedence(t *testing.T) {
	envMap := map[string]string{
		"APP_ENV":         "production",
		"APP_URL":         "https://example.com",
		"APP_BASE_DOMAIN": "example.com",
		"DOCS_URL":        "https://env-docs.example",
		"MAIL_URL":        "https://env-mail.example",
	}
	r := URLResolver{
		EnvLookup: func(k string) string { return envMap[k] },
		Config: map[string]string{
			"docs": "https://cfg-docs.example",
			"auth": "https://cfg-auth.example",
		},
		Container: map[string]string{
			"docs":  "https://ctr-docs.example",
			"auth":  "https://ctr-auth.example",
			"cloud": "https://ctr-cloud.example",
		},
		Defaults: map[string]string{
			"billing": "https://default-billing.example",
		},
	}

	cases := []struct {
		service string
		parts   []string
		want    string
	}{
		{"docs", []string{"/getting-started"}, "https://cfg-docs.example/getting-started"},
		{"mail", []string{"send"}, "https://env-mail.example/send"},
		{"auth", []string{"login"}, "https://cfg-auth.example/login"},
		{"cloud", []string{"/projects/", "/123/"}, "https://ctr-cloud.example/projects/123"},
		{"billing", []string{"invoices"}, "https://default-billing.example/invoices"},
		{"home", []string{"/"}, "https://example.com"},
		{"note", []string{"/"}, "https://note.example.com"},
		{"course", []string{"courses/go"}, "https://course.example.com/courses/go"},
	}
	for _, c := range cases {
		if got := r.ServiceURL(c.service, c.parts...); got != c.want {
			t.Errorf("ServiceURL(%q, %v) = %q, want %q", c.service, c.parts, got, c.want)
		}
	}
}

func TestURLResolver_NoHardcodedVendorDomain(t *testing.T) {
	r := URLResolver{EnvLookup: func(string) string { return "" }}
	for _, svc := range []string{"web", "home", "docs", "note", "asset", "storage"} {
		if got := r.ServiceURL(svc); got != "" {
			t.Errorf("ServiceURL(%q) without config = %q, want empty string", svc, got)
		}
	}
	if got := DefaultServiceBase("production", "docs"); got != "" {
		t.Errorf("DefaultServiceBase = %q, want empty string", got)
	}
}

func TestURLResolver_BaseDomainSchemes(t *testing.T) {
	r := URLResolver{
		BaseDomain: "http://example.local",
		EnvLookup:  func(string) string { return "" },
	}
	if got := r.ServiceURL("api", "v1"); got != "http://api.example.local/v1" {
		t.Errorf("got %q, want http://api.example.local/v1", got)
	}
	if got := r.ServiceURL("web"); got != "http://example.local" {
		t.Errorf("got %q, want http://example.local", got)
	}
}

func TestAssetAndStorageHelpers(t *testing.T) {
	t.Setenv("APP_URL", "https://example.com")
	t.Setenv("APP_BASE_DOMAIN", "")
	t.Setenv("ASSET_URL", "")
	t.Setenv("ASSETS_URL", "")
	t.Setenv("STORAGE_URL", "")

	if got := AssetURL("images/logo.png"); got != "https://example.com/assets/images/logo.png" {
		t.Errorf("AssetURL = %q", got)
	}
	if got := StorageURL("uploads/avatar.png"); got != "https://example.com/storage/uploads/avatar.png" {
		t.Errorf("StorageURL = %q", got)
	}

	t.Setenv("ASSETS_URL", "https://cdn.example/assets")
	t.Setenv("STORAGE_URL", "https://media.example")
	if got := AssetURL("/logo.png"); got != "https://cdn.example/assets/logo.png" {
		t.Errorf("AssetURL override = %q", got)
	}
	if got := StorageURL("/u/1.png"); got != "https://media.example/u/1.png" {
		t.Errorf("StorageURL override = %q", got)
	}
}
