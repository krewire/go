package vanity

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDefaultKrewireVanityGoGet(t *testing.T) {
	h := DefaultKrewireHandler().WithModules([]ModuleEntry{
		{Path: "pkg.krewire.com/go/data/orm", Category: "data", Version: "0.2.0"},
		{Path: "pkg.krewire.com/go/core/errors", Category: "core", Version: "0.2.0"},
	})

	// Core module request: pkg.krewire.com/go/data/orm?go-get=1
	req := httptest.NewRequest(http.MethodGet, "https://pkg.krewire.com/go/data/orm?go-get=1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	want := `<meta name="go-import" content="pkg.krewire.com/go git https://github.com/krewire/go">`
	if !strings.Contains(body, want) {
		t.Fatalf("body missing %q:\n%s", want, body)
	}

	// Browser visit to root serves registry index.
	reqIndex := httptest.NewRequest(http.MethodGet, "https://pkg.krewire.com/", nil)
	recIndex := httptest.NewRecorder()
	h.ServeHTTP(recIndex, reqIndex)
	if recIndex.Code != http.StatusOK {
		t.Fatalf("index status = %d, want 200", recIndex.Code)
	}
	if !strings.Contains(recIndex.Body.String(), "pkg.krewire.com/go/data/orm") {
		t.Fatalf("index missing module entry:\n%s", recIndex.Body.String())
	}

	// JSON modules endpoint.
	reqJSON := httptest.NewRequest(http.MethodGet, "https://pkg.krewire.com/api/v1/modules", nil)
	recJSON := httptest.NewRecorder()
	h.ServeHTTP(recJSON, reqJSON)
	if recJSON.Code != http.StatusOK {
		t.Fatalf("json status = %d, want 200", recJSON.Code)
	}
	var payload struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(recJSON.Body.Bytes(), &payload); err != nil || payload.Count != 2 {
		t.Fatalf("unexpected json response: %s (err=%v)", recJSON.Body.String(), err)
	}

	// Healthcheck endpoint.
	reqHealth := httptest.NewRequest(http.MethodGet, "https://pkg.krewire.com/healthz", nil)
	recHealth := httptest.NewRecorder()
	h.ServeHTTP(recHealth, reqHealth)
	if recHealth.Code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", recHealth.Code)
	}

	// Browser visit without ?go-get=1 redirects to pkg.go.dev.
	reqBrowser := httptest.NewRequest(http.MethodGet, "https://pkg.krewire.com/go/data/orm", nil)
	recBrowser := httptest.NewRecorder()
	h.ServeHTTP(recBrowser, reqBrowser)
	if recBrowser.Code != http.StatusFound {
		t.Fatalf("browser status = %d, want 302", recBrowser.Code)
	}
	if loc := recBrowser.Header().Get("Location"); loc != "https://pkg.go.dev/pkg.krewire.com/go/data/orm" {
		t.Fatalf("Location = %q", loc)
	}
}
