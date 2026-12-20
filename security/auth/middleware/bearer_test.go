package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/middleware"
	"pkg.krewire.com/go/security/auth/rbac"
)

func TestAuthenticateBearer_PersonalAccessToken(t *testing.T) {
	ctx := context.Background()
	ledger := audit.NewMemoryLedger()
	tokens := identity.NewTokenService(identity.NewMemoryTokenStore(), audit.TokenEventHook(ledger))

	plain, pat, err := tokens.Generate(ctx, "usr_1", "ten_1", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	eval := rbac.NewEvaluator()

	var (
		handlerReached bool
		seenTenant     string
		seenUser       string
		seenTokenID    string
	)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerReached = true

		sess := middleware.SessionFromContext(r.Context())
		if sess == nil {
			t.Error("expected session in context")
		} else {
			seenTenant = sess.TenantID
			seenUser = sess.UserID
		}
		seenTenant = middleware.TenantFromContext(r.Context())

		pat := middleware.PATFromContext(r.Context())
		if pat == nil {
			t.Error("expected personal access token in context")
		} else {
			seenTokenID = pat.ID
		}

		w.WriteHeader(http.StatusOK)
	})

	stack := middleware.AuthenticateBearer(nil, tokens)(
		middleware.RequirePermission(eval, "deploy", "apps")(
			middleware.RequireRole("developer")(handler),
		),
	)

	req := httptest.NewRequest(http.MethodPost, "/deploy", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	stack.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !handlerReached {
		t.Fatalf("expected 200 OK, got %d (body: %s)", rec.Code, rec.Body.String())
	}
	if seenTenant != "ten_1" {
		t.Errorf("expected tenant ten_1 in context, got %q", seenTenant)
	}
	if seenUser != "usr_1" {
		t.Errorf("expected user usr_1 in context, got %q", seenUser)
	}
	if seenTokenID != pat.ID {
		t.Errorf("expected token %q in context, got %q", pat.ID, seenTokenID)
	}

	// The token must be recoverable for listing and revocation flows.
	stored, err := tokens.Store().GetByHash(ctx, identity.HashToken(plain))
	if err != nil {
		t.Fatalf("GetByHash failed: %v", err)
	}
	if stored.LastUsedAt == nil {
		t.Error("expected middleware authentication to record last-used time")
	}
}

func TestAuthenticateBearer_Rejections(t *testing.T) {
	ctx := context.Background()
	ledger := audit.NewMemoryLedger()
	tokens := identity.NewTokenService(identity.NewMemoryTokenStore(), audit.TokenEventHook(ledger))

	plain, pat, err := tokens.Generate(ctx, "usr_1", "ten_1", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	stack := middleware.AuthenticateBearer(nil, tokens)(handler)

	tests := []struct {
		name   string
		header string
	}{
		{"missing credential", ""},
		{"malformed PAT", "kwp_tooshort"},
		{"unknown PAT", "kwp_0000000000000000000000000000000000000000000000000000000000000000000000000000"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/deploy", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", "Bearer "+tc.header)
			}
			rec := httptest.NewRecorder()
			stack.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("expected 401, got %d", rec.Code)
			}
		})
	}

	t.Run("revoked", func(t *testing.T) {
		before, _ := ledger.Query(ctx, audit.Filter{Action: identity.TokenActionAuthenticate})
		if err := tokens.Revoke(ctx, pat.ID); err != nil {
			t.Fatalf("Revoke failed: %v", err)
		}

		req := httptest.NewRequest(http.MethodPost, "/deploy", nil)
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		stack.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for revoked token, got %d", rec.Code)
		}

		events, err := ledger.Query(ctx, audit.Filter{Action: identity.TokenActionAuthenticate})
		if err != nil {
			t.Fatalf("Query failed: %v", err)
		}
		if len(events) <= len(before) {
			t.Fatal("expected a failed authentication audit event for the revoked token")
		}
		if events[0].Status != identity.TokenStatusFailure {
			t.Errorf("expected failure status, got %q", events[0].Status)
		}
		if events[0].Resource != audit.TokenResource {
			t.Errorf("expected resource %q, got %q", audit.TokenResource, events[0].Resource)
		}
	})

	t.Run("tokens disabled", func(t *testing.T) {
		disabled := middleware.AuthenticateBearer(nil, nil)(handler)
		req := httptest.NewRequest(http.MethodPost, "/deploy", nil)
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		disabled.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 when tokens are not configured, got %d", rec.Code)
		}
	})
}

func TestAuthenticateBearer_SessionFallback(t *testing.T) {
	sessions := identity.NewMemorySessionStore()
	sess := &identity.Session{
		ID:        "session_token_abc",
		UserID:    "user_200",
		TenantID:  "tenant_corp",
		Roles:     []string{"developer"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := sessions.Create(context.Background(), sess); err != nil {
		t.Fatalf("Create session failed: %v", err)
	}

	tokens := identity.NewTokenService(identity.NewMemoryTokenStore(), nil)

	reached := false
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		if middleware.PATFromContext(r.Context()) != nil {
			t.Error("session requests must not expose a personal access token")
		}
		if middleware.TenantFromContext(r.Context()) != "tenant_corp" {
			t.Error("expected tenant from session")
		}
		w.WriteHeader(http.StatusOK)
	})

	stack := middleware.AuthenticateBearer(sessions, tokens)(handler)
	req := httptest.NewRequest(http.MethodGet, "/profile", nil)
	req.Header.Set("Authorization", "Bearer session_token_abc")
	rec := httptest.NewRecorder()
	stack.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !reached {
		t.Fatalf("expected 200 OK for session token, got %d", rec.Code)
	}
}
