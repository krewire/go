package pages

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestNamesAndLookup(t *testing.T) {
	names := Names()
	want := []string{"401", "403", "404", "419", "429", "500", "503", "redirect"}
	if len(names) != len(want) {
		t.Fatalf("Names() = %v, want %v", names, want)
	}
	for i, k := range want {
		if names[i] != k {
			t.Errorf("Names()[%d] = %q, want %q", i, names[i], k)
		}
		p, ok := Lookup(k)
		if !ok {
			t.Errorf("Lookup(%q) = false, want true", k)
		}
		if p.Title == "" || p.Message == "" || p.Badge == "" {
			t.Errorf("Lookup(%q) returned incomplete metadata: %+v", k, p)
		}
	}
	if _, ok := Lookup("404.kiw"); !ok {
		t.Errorf("Lookup(404.kiw) = false, want true")
	}
	if _, ok := Lookup("unknown"); ok {
		t.Errorf("Lookup(unknown) = true, want false")
	}
}

func TestLoadBuiltInAndOverride(t *testing.T) {
	// Built-in default
	src, err := Load("404")
	if err != nil {
		t.Fatalf("Load(404) error: %v", err)
	}
	if !strings.Contains(src, "Page Not Found") {
		t.Errorf("built-in 404 missing expected title: %s", src)
	}

	// Override precedence (pages/<key>.kiw)
	custom := fstest.MapFS{
		"pages/404.kiw": {Data: []byte("<h1>Custom Not Found</h1>")},
	}
	got, err := Load("404", custom)
	if err != nil {
		t.Fatalf("Load(404, override) error: %v", err)
	}
	if got != "<h1>Custom Not Found</h1>" {
		t.Errorf("Load(404, override) = %q, want custom override", got)
	}

	// Override precedence (views/pages/<key>.kiw)
	customViews := fstest.MapFS{
		"views/pages/401.kiw": {Data: []byte("<h1>Custom Unauthorized</h1>")},
	}
	got401, err := Load("401", customViews)
	if err != nil {
		t.Fatalf("Load(401, override) error: %v", err)
	}
	if got401 != "<h1>Custom Unauthorized</h1>" {
		t.Errorf("Load(401, override) = %q, want custom override", got401)
	}

	// Fallback to built-in when override FS lacks the key
	got500, err := Load("500", custom)
	if err != nil {
		t.Fatalf("Load(500, fallback) error: %v", err)
	}
	if !strings.Contains(got500, "Something Went Wrong") {
		t.Errorf("fallback 500 missing expected title: %s", got500)
	}

	// Unknown key returns error
	if _, err := Load("does-not-exist"); err == nil {
		t.Errorf("Load(does-not-exist) expected error, got nil")
	}
}
