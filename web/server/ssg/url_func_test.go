package ssg

import (
	"bytes"
	"html/template"
	"testing"
)

func TestConfigSiteURLFunc(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_URL", "https://example.com")
	t.Setenv("APP_BASE_DOMAIN", "example.com")
	t.Setenv("DOCS_URL", "")

	cfg := &Config{Title: "Test"}
	site, err := cfg.Site()
	if err != nil {
		t.Fatalf("cfg.Site() error = %v", err)
	}

	tmpl, err := template.New("p").Funcs(site.funcs).Parse(`<a href="{{url "docs" "/getting-started"}}">Docs</a>`)
	if err != nil {
		t.Fatalf("parse error = %v", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err != nil {
		t.Fatalf("execute error = %v", err)
	}
	want := `<a href="https://docs.example.com/getting-started">Docs</a>`
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	t.Setenv("DOCS_URL", "https://custom-docs.example")
	buf.Reset()
	if err := tmpl.Execute(&buf, nil); err != nil {
		t.Fatalf("execute override error = %v", err)
	}
	wantOverride := `<a href="https://custom-docs.example/getting-started">Docs</a>`
	if got := buf.String(); got != wantOverride {
		t.Errorf("override got %q, want %q", got, wantOverride)
	}

	t.Setenv("STORAGE_URL", "")
	sTmpl, err := template.New("s").Funcs(site.funcs).Parse(`<img src="{{storage "avatars/u1.png"}}">`)
	if err != nil {
		t.Fatalf("storage parse error = %v", err)
	}
	buf.Reset()
	if err := sTmpl.Execute(&buf, nil); err != nil {
		t.Fatalf("storage execute error = %v", err)
	}
	wantStorage := `<img src="https://example.com/storage/avatars/u1.png">`
	if got := buf.String(); got != wantStorage {
		t.Errorf("storage got %q, want %q", got, wantStorage)
	}
}
