package assets

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAutoBundle_AutoInjectsAndServesImmutableAssets(t *testing.T) {
	bundle := NewAutoBundle([]byte("body{color:#fff}"), []byte("console.log(1)"))
	if !strings.HasPrefix(bundle.CSSPath(), "/assets/krewire.") || !strings.HasSuffix(bundle.CSSPath(), ".css") {
		t.Fatalf("unexpected css path: %s", bundle.CSSPath())
	}
	if !strings.HasPrefix(bundle.JSPath(), "/assets/krewire.") || !strings.HasSuffix(bundle.JSPath(), ".js") {
		t.Fatalf("unexpected js path: %s", bundle.JSPath())
	}

	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!DOCTYPE html><html><head><title>Test</title></head><body>Hi</body></html>"))
	})
	h := bundle.Middleware(app)

	// 1. HTML response automatically receives hashed <link> and <script> before </head>
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET / = %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, bundle.CSSPath()) || !strings.Contains(body, bundle.JSPath()) {
		t.Fatalf("expected injected asset tags in HTML: %s", body)
	}

	// 2. Fingerprinted CSS asset served with immutable Cache-Control & ETag
	req = httptest.NewRequest(http.MethodGet, bundle.CSSPath(), nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("GET css = %d cc=%q", w.Code, w.Header().Get("Cache-Control"))
	}

	// 3. Conditional ETag returns 304
	req = httptest.NewRequest(http.MethodGet, bundle.CSSPath(), nil)
	req.Header.Set("If-None-Match", w.Header().Get("ETag"))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNotModified {
		t.Fatalf("conditional GET css = %d, want 304", w.Code)
	}
}
