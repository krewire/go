package vanity

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDefaultKrewireVanityGoGet(t *testing.T) {
	h := DefaultKrewireHandler()

	// Core module request: go.krewire.com/orm?go-get=1
	req := httptest.NewRequest(http.MethodGet, "https://go.krewire.com/orm?go-get=1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	want := `<meta name="go-import" content="go.krewire.com git https://github.com/krewire/krewire">`
	if !strings.Contains(body, want) {
		t.Fatalf("body missing %q:\n%s", want, body)
	}

	// Hub submodule request: go.krewire.com/hub/sqlite?go-get=1
	reqHub := httptest.NewRequest(http.MethodGet, "https://go.krewire.com/hub/sqlite?go-get=1", nil)
	recHub := httptest.NewRecorder()
	h.ServeHTTP(recHub, reqHub)
	wantHub := `<meta name="go-import" content="go.krewire.com/hub git https://github.com/krewire/hub">`
	if !strings.Contains(recHub.Body.String(), wantHub) {
		t.Fatalf("hub body missing %q:\n%s", wantHub, recHub.Body.String())
	}

	// Browser visit without ?go-get=1 redirects to pkg.go.dev.
	reqBrowser := httptest.NewRequest(http.MethodGet, "https://go.krewire.com/orm", nil)
	recBrowser := httptest.NewRecorder()
	h.ServeHTTP(recBrowser, reqBrowser)
	if recBrowser.Code != http.StatusFound {
		t.Fatalf("browser status = %d, want 302", recBrowser.Code)
	}
	if loc := recBrowser.Header().Get("Location"); loc != "https://pkg.go.dev/go.krewire.com/orm" {
		t.Fatalf("Location = %q", loc)
	}
}
