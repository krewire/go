package api

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// oversizedJSON builds a syntactically valid JSON object whose body exceeds cap.
func oversizedJSON(cap int64) []byte {
	padding := strings.Repeat("a", int(cap)+1024)
	return []byte(`{"name":"` + padding + `"}`)
}

func TestDecodeJSONBody_RejectsOversizedPayload(t *testing.T) {
	body := oversizedJSON(MaxJSONBodyBytes)
	req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader(body))
	w := httptest.NewRecorder()

	var dst createProjectReq
	err := decodeJSONBody(w, req, &dst)
	if !errors.Is(err, ErrRequestTooLarge) {
		t.Fatalf("expected ErrRequestTooLarge, got %v", err)
	}

	writeDecodeError(w, err)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Payload Too Large, got %d: %s", w.Code, w.Body.String())
	}
}

func TestDecodeJSONBody_AcceptsPayloadWithinLimit(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader([]byte(`{"name":"small","slug":"small"}`)))
	w := httptest.NewRecorder()

	var dst createProjectReq
	if err := decodeJSONBody(w, req, &dst); err != nil {
		t.Fatalf("expected small payload to decode, got %v", err)
	}
	if dst.Name != "small" || dst.Slug != "small" {
		t.Errorf("unexpected decoded payload: %+v", dst)
	}
}

func TestAPI_OversizedJSONBodyReturns413(t *testing.T) {
	srv, sessionStore, _, _ := setupAuthServer(t, true)
	handler := srv.Handler()
	// Tenant creation needs a role beyond the implicit developer session.
	admin := createTestSession(t, sessionStore, "sess_body_admin", srv.devTenantID, "superadmin")

	endpoints := []string{
		"/api/v1/projects",
		"/api/v1/tenants",
		"/api/v1/deploy",
	}
	for _, endpoint := range endpoints {
		t.Run(endpoint, func(t *testing.T) {
			req := httptest.NewRequest("POST", endpoint, bytes.NewReader(oversizedJSON(MaxJSONBodyBytes)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+admin.ID)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("expected 413 for oversized body on %s, got %d: %s", endpoint, w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), "request body too large") {
				t.Errorf("expected explicit body-too-large error, got %s", w.Body.String())
			}
		})
	}
}

func TestAPI_WebhookOversizedBodyReturns413(t *testing.T) {
	srv, _, _, _ := setupAuthServer(t, true)
	handler := srv.Handler()

	body := bytes.Repeat([]byte("x"), int(MaxWebhookBodyBytes)+1024)
	req := httptest.NewRequest("POST", "/api/v1/webhooks/git", bytes.NewReader(body))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized webhook body, got %d: %s", w.Code, w.Body.String())
	}
}
