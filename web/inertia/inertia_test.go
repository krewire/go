package inertia

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInertiaHTMLAndPartialJSON(t *testing.T) {
	rn := New(Config{
		Version:   "v1",
		RootTitle: "My App",
		Share: func(r *http.Request) Props {
			return Props{"appName": "Krewire"}
		},
	})

	// Initial HTML load.
	reqHTML := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	recHTML := httptest.NewRecorder()
	if err := rn.Render(recHTML, reqHTML, "Dashboard", Props{"count": 5}); err != nil {
		t.Fatalf("Render HTML: %v", err)
	}
	if !strings.Contains(recHTML.Body.String(), "data-page=") {
		t.Fatalf("expected data-page attribute in HTML: %s", recHTML.Body.String())
	}

	// Partial Inertia XHR reload.
	reqXHR := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	reqXHR.Header.Set("X-Inertia", "true")
	reqXHR.Header.Set("X-Inertia-Partial-Component", "Dashboard")
	reqXHR.Header.Set("X-Inertia-Partial-Data", "count")
	recXHR := httptest.NewRecorder()
	if err := rn.Render(recXHR, reqXHR, "Dashboard", Props{"count": 5, "heavy": "skip"}); err != nil {
		t.Fatalf("Render XHR: %v", err)
	}
	if recXHR.Header().Get("X-Inertia") != "true" {
		t.Fatal("expected X-Inertia: true response header")
	}
	var page Page
	if err := json.Unmarshal(recXHR.Body.Bytes(), &page); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if _, hasHeavy := page.Props["heavy"]; hasHeavy || page.Props["count"] != float64(5) {
		t.Fatalf("unexpected partial props: %+v", page.Props)
	}
}
