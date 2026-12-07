package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kauth "github.com/krewire/krewire/auth"
	"github.com/krewire/services/cloud/api"
	"github.com/krewire/services/cloud/controlplane"
)

func TestDelegatedAuth_ConsoleAndLoginFlow(t *testing.T) {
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

	// Test B: GET /console when unauthenticated redirects to central auth login
	reqConsole := httptest.NewRequest(http.MethodGet, "https://cloud.krewire.com/console", nil)
	recConsole := httptest.NewRecorder()
	handler.ServeHTTP(recConsole, reqConsole)

	if recConsole.Code != http.StatusFound {
		t.Fatalf("expected redirect 302, got %d", recConsole.Code)
	}
	locConsole := recConsole.Header().Get("Location")
	expectedLoginPrefix := mockAuthServer.URL + "/login?return_to="
	if !strings.HasPrefix(locConsole, expectedLoginPrefix) {
		t.Errorf("expected redirect to central login with return_to, got: %s", locConsole)
	}

	// Test B2: GET /console when authenticated with valid session returns 200 OK and renders console
	reqConsoleAuth := httptest.NewRequest(http.MethodGet, "https://cloud.krewire.com/console", nil)
	reqConsoleAuth.AddCookie(&http.Cookie{
		Name:  "krewire_session",
		Value: "tok_valid_user",
	})
	recConsoleAuth := httptest.NewRecorder()
	handler.ServeHTTP(recConsoleAuth, reqConsoleAuth)

	if recConsoleAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for authenticated console, got %d", recConsoleAuth.Code)
	}
	body := recConsoleAuth.Body.String()
	if !strings.Contains(body, "Krewire Cloud Console") {
		t.Errorf("expected console title in body")
	}
	if !strings.Contains(body, "alex@krewire.com") {
		t.Errorf("expected user email in body")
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
