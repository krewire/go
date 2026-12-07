package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kauth "github.com/krewire/krewire/auth"
	"github.com/krewire/krewire/cloud/api"
	"github.com/krewire/krewire/cloud/controlplane"
)

func TestDelegatedAuth_LoginFlow(t *testing.T) {
	// 1. Mock central auth server
	mockAuthServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/userinfo" {
			authHdr := r.Header.Get("Authorization")
			if authHdr == "Bearer tok_valid_user" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"sub":       "usr_central_99",
					"email":     "alex@krewire.com",
					"name":      "Alex",
					"tenant_id": "ten_alex_corp",
					"roles":     []string{"admin"},
				})
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	defer mockAuthServer.Close()

	// 2. Setup Cloud API server with AuthClient pointing to mockAuthServer
	store := controlplane.NewStore()
	authClient := kauth.NewClient(mockAuthServer.URL)

	srv := api.NewServer(api.Config{
		Store:      store,
		BaseDomain: "cloud.krewire.com",
		AuthClient: authClient,
		DevAuth:    false,
	})
	handler := srv.Handler()

	// Test A: GET /login redirects to central auth login
	reqLogin := httptest.NewRequest(http.MethodGet, "https://cloud.krewire.com/login", nil)
	recLogin := httptest.NewRecorder()
	handler.ServeHTTP(recLogin, reqLogin)

	if recLogin.Code != http.StatusFound {
		t.Fatalf("expected redirect 302, got %d", recLogin.Code)
	}
	locLogin := recLogin.Header().Get("Location")
	if !strings.HasPrefix(locLogin, mockAuthServer.URL+"/login?return_to=") {
		t.Errorf("unexpected redirect location: %s", locLogin)
	}

	// Test B: the API is backend-only; the former HTML console route is gone.
	reqConsole := httptest.NewRequest(http.MethodGet, "https://cloud.krewire.com/console", nil)
	recConsole := httptest.NewRecorder()
	handler.ServeHTTP(recConsole, reqConsole)

	if recConsole.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for removed console route, got %d", recConsole.Code)
	}

	// Test C: GET /logout clears cookie and redirects to central auth logout
	reqLogout := httptest.NewRequest(http.MethodGet, "https://cloud.krewire.com/logout", nil)
	recLogout := httptest.NewRecorder()
	handler.ServeHTTP(recLogout, reqLogout)

	if recLogout.Code != http.StatusFound {
		t.Fatalf("expected redirect 302, got %d", recLogout.Code)
	}
	locLogout := recLogout.Header().Get("Location")
	if !strings.HasPrefix(locLogout, mockAuthServer.URL+"/logout?return_to=") {
		t.Errorf("unexpected logout redirect: %s", locLogout)
	}
}
