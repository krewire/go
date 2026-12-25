package server

import "testing"

func TestHTTPHandlerOriginAllowed(t *testing.T) {
	h := &HTTPHandler{}

	allowed := []string{
		"http://localhost",
		"http://localhost:3000",
		"http://LOCALHOST:8080",
		"http://127.0.0.1",
		"http://127.0.0.1:9000",
	}
	for _, origin := range allowed {
		if !h.originAllowed(origin) {
			t.Errorf("originAllowed(%q) = false, want true", origin)
		}
	}

	denied := []string{
		"",
		"https://localhost",
		"http://localhost.evil.com",
		"http://localhost@evil.com",
		"http://127.0.0.1.evil.com",
		"http://127.0.0.1@evil.com",
		"http://evil.com/http://localhost",
		"javascript:alert(1)",
	}
	for _, origin := range denied {
		if h.originAllowed(origin) {
			t.Errorf("originAllowed(%q) = true, want false", origin)
		}
	}

	custom := &HTTPHandler{opts: HTTPOptions{AllowedOrigins: []string{"https://app.example.com"}}}
	if !custom.originAllowed("https://APP.example.com") {
		t.Error("expected configured origin match (case-insensitive)")
	}
	if custom.originAllowed("http://localhost:3000") {
		t.Error("expected localhost denied when AllowedOrigins is explicitly configured")
	}
}
