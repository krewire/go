package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/auth/rbac"
)

func TestMiddleware_Pipeline(t *testing.T) {
	store := identity.NewMemorySessionStore()
	eval := rbac.NewEvaluator()

	// Seed session
	sess := &identity.Session{
		ID:        "token_supersecret_123",
		UserID:    "user_100",
		TenantID:  "tenant_corp",
		Roles:     []string{"developer"},
		ExpiresAt: time.Now().Add(1 * time.Hour),
	}
	_ = store.Create(context.Background(), sess)

	// Handler protected by Authenticate and RequirePermission("deploy", "apps")
	handlerReached := false
	protectedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerReached = true
		w.WriteHeader(http.StatusOK)
	})

	stack := middleware.Authenticate(store)(
		middleware.RequirePermission(eval, "deploy", "apps")(protectedHandler),
	)

	// 1. Unauthenticated request -> 401
	reqUnauth := httptest.NewRequest(http.MethodPost, "/deploy", nil)
	recUnauth := httptest.NewRecorder()
	stack.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", recUnauth.Code)
	}

	// 2. Authenticated valid request -> 200
	reqAuth := httptest.NewRequest(http.MethodPost, "/deploy", nil)
	reqAuth.Header.Set("Authorization", "Bearer token_supersecret_123")
	recAuth := httptest.NewRecorder()
	stack.ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK || !handlerReached {
		t.Errorf("expected 200 OK, got %d", recAuth.Code)
	}

	// 3. Requesting forbidden action (billing:manage) -> 403
	forbiddenStack := middleware.Authenticate(store)(
		middleware.RequirePermission(eval, "manage", "billing")(protectedHandler),
	)
	recForbidden := httptest.NewRecorder()
	forbiddenStack.ServeHTTP(recForbidden, reqAuth)
	if recForbidden.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden, got %d", recForbidden.Code)
	}

	// 4. Cross-tenant tampering -> 403
	reqTamper := httptest.NewRequest(http.MethodPost, "/deploy", nil)
	reqTamper.Header.Set("Authorization", "Bearer token_supersecret_123")
	reqTamper.Header.Set("X-Tenant-ID", "tenant_different_hacker")
	recTamper := httptest.NewRecorder()
	stack.ServeHTTP(recTamper, reqTamper)
	if recTamper.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden on tenant tampering, got %d", recTamper.Code)
	}
}
