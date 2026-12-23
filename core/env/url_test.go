package env

import "testing"

func TestURLResolverPrecedence(t *testing.T) {
	envMap := map[string]string{
		"APP_ENV":  "staging",
		"DOCS_URL": "https://env-docs.example",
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
	}

	cases := []struct {
		service string
		parts   []string
		want    string
	}{
		{"docs", []string{"/getting-started"}, "https://env-docs.example/getting-started"},
		{"auth", []string{"login"}, "https://cfg-auth.example/login"},
		{"cloud", []string{"/projects/", "/123/"}, "https://ctr-cloud.example/projects/123"},
		{"home", []string{"/"}, "https://staging.krewire.com"},
		{"course", []string{"courses/go"}, "https://staging.krewire.com/course/courses/go"},
	}
	for _, c := range cases {
		if got := r.ServiceURL(c.service, c.parts...); got != c.want {
			t.Errorf("ServiceURL(%q, %v) = %q, want %q", c.service, c.parts, got, c.want)
		}
	}
}

func TestDefaultServiceBase(t *testing.T) {
	if got := DefaultServiceBase("staging", "web"); got != "https://staging.krewire.com" {
		t.Errorf("staging web = %q", got)
	}
	if got := DefaultServiceBase("staging", "docs"); got != "https://staging.krewire.com/docs" {
		t.Errorf("staging docs = %q", got)
	}
	if got := DefaultServiceBase("production", "docs"); got != "https://docs.krewire.com" {
		t.Errorf("production docs = %q", got)
	}
	if got := DefaultServiceBase("", "home"); got != "https://krewire.com" {
		t.Errorf("default home = %q", got)
	}
	if got := DefaultServiceBase("staging", "asset"); got != "https://staging.krewire.com/assets" {
		t.Errorf("staging asset = %q", got)
	}
	if got := DefaultServiceBase("production", "asset"); got != "https://krewire.com/assets" {
		t.Errorf("production asset = %q", got)
	}
	if got := DefaultServiceBase("staging", "storage"); got != "https://staging.krewire.com/storage" {
		t.Errorf("staging storage = %q", got)
	}
	if got := DefaultServiceBase("production", "storage"); got != "https://krewire.com/storage" {
		t.Errorf("production storage = %q", got)
	}
}

func TestAssetAndStorageHelpers(t *testing.T) {
	t.Setenv("APP_ENV", "staging")
	t.Setenv("ASSET_URL", "")
	t.Setenv("ASSETS_URL", "")
	t.Setenv("STORAGE_URL", "")

	if got := AssetURL("images/logo.png"); got != "https://staging.krewire.com/assets/images/logo.png" {
		t.Errorf("AssetURL staging = %q", got)
	}
	if got := StorageURL("uploads/avatar.png"); got != "https://staging.krewire.com/storage/uploads/avatar.png" {
		t.Errorf("StorageURL staging = %q", got)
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
