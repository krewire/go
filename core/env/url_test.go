package env

import "testing"

func TestURLResolverPrecedence(t *testing.T) {
	envMap := map[string]string{
		"APP_ENV":  "staging",
		"DOCS_URL": "https://env-docs.example",
	}
	r := URLResolver{
		EnvLookup: func(k string) string { return envMap[k] },
		YAML: map[string]string{
			"docs": "https://yaml-docs.example",
			"auth": "https://yaml-auth.example",
		},
		Config: map[string]string{
			"docs":  "https://cfg-docs.example",
			"auth":  "https://cfg-auth.example",
			"cloud": "https://cfg-cloud.example",
		},
		Container: map[string]string{
			"docs":  "https://ctr-docs.example",
			"auth":  "https://ctr-auth.example",
			"cloud": "https://ctr-cloud.example",
			"dash":  "https://ctr-dash.example",
		},
	}

	cases := []struct {
		service string
		parts   []string
		want    string
	}{
		{"docs", []string{"/getting-started"}, "https://env-docs.example/getting-started"},
		{"auth", []string{"login"}, "https://yaml-auth.example/login"},
		{"cloud", nil, "https://cfg-cloud.example"},
		{"dash", []string{"/projects/", "/123/"}, "https://ctr-dash.example/projects/123"},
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
}
