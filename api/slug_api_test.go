package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/krewire/services/auth/rbac"
)

func TestAPI_CreateProject_SlugRules(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	handler := srv.Handler()
	a := store.CreateTenant("A", "free")
	b := store.CreateTenant("B", "free")
	sessA := createTestSession(t, sessionStore, "sess_slug_a", a.ID, rbac.RoleDeveloper.Name)
	sessB := createTestSession(t, sessionStore, "sess_slug_b", b.ID, rbac.RoleDeveloper.Name)

	post := func(sess, body string) int {
		req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+sess)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}

	if code := post(sessA.ID, `{"name":"Shop","slug":"shop","kind":"app"}`); code != http.StatusCreated {
		t.Fatalf("tenant A create: %d", code)
	}
	if code := post(sessB.ID, `{"name":"Shop","slug":"shop","kind":"app"}`); code != http.StatusConflict {
		t.Fatalf("tenant B reusing A's slug: expected 409, got %d", code)
	}
	for _, slug := range []string{"", "Shop", "a.b", "-x", "x-", "has space", "x_y"} {
		if code := post(sessA.ID, `{"name":"x","slug":"`+slug+`","kind":"app"}`); code != http.StatusBadRequest {
			t.Errorf("slug %q: expected 400, got %d", slug, code)
		}
	}
}
