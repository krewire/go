package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestErrorFor_HTMLAndJSONContentNegotiationAndLogFile(t *testing.T) {
	dir := t.TempDir()
	SetErrorLogDir(dir)
	defer SetErrorLogDir("")

	// 1. Browser Accept: text/html gets a user-friendly HTML page + Log ID + persisted .log file
	reqHTML := httptest.NewRequest(http.MethodPost, "/login", nil)
	reqHTML.Header.Set("Accept", "text/html,application/xhtml+xml")
	recHTML := httptest.NewRecorder()

	ErrorFor(recHTML, reqHTML, Forbidden("csrf token mismatch"))

	if recHTML.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recHTML.Code)
	}
	if ct := recHTML.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", ct)
	}
	body := recHTML.Body.String()
	if !strings.Contains(body, "Security Check Failed") || !strings.Contains(body, "Log ID: log_") {
		t.Fatalf("expected friendly HTML error page with Log ID, got: %s", body)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 log file in %s, got %d", dir, len(entries))
	}
	name := entries[0].Name()
	if !strings.HasPrefix(name, "krewire_") || !strings.HasSuffix(name, ".log") {
		t.Fatalf("unexpected log filename %q", name)
	}
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(raw), "csrf token mismatch") || !strings.Contains(string(raw), "status=403") {
		t.Fatalf("unexpected log file contents: %s", string(raw))
	}

	// 2. API client Accept: application/json gets JSON with log_id
	reqJSON := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	reqJSON.Header.Set("Accept", "application/json")
	recJSON := httptest.NewRecorder()

	ErrorFor(recJSON, reqJSON, Forbidden("csrf token mismatch"))

	if recJSON.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recJSON.Code)
	}
	if ct := recJSON.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if !strings.Contains(recJSON.Body.String(), `"log_id":"log_`) {
		t.Fatalf("expected log_id in JSON error response, got: %s", recJSON.Body.String())
	}
}
