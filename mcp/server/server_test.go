package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	"pkg.krewire.com/go/mcp/server"
	secauth "pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/rbac"
	"pkg.krewire.com/go/security/license"
)

var testSecret = []byte("fedcba9876543210fedcba9876543210")

func mintJWT(t *testing.T, sub, tenant, tier string, roles, features []string) string {
	t.Helper()
	claims := secauth.DefaultClaims(sub, time.Hour)
	claims["tenant_id"] = tenant
	claims["tier"] = tier
	claims["roles"] = roles
	if len(features) > 0 {
		claims["features"] = features
	}
	tok, err := secauth.SignJWT(testSecret, claims)
	if err != nil {
		t.Fatalf("SignJWT: %v", err)
	}
	return tok
}

func setupTestServer(t *testing.T) (*server.HTTPHandler, *audit.MemoryLedger) {
	t.Helper()
	ledger := audit.NewMemoryLedger()
	auth := &mcpauth.CompositeAuthenticator{
		Authenticators: []mcpauth.Authenticator{
			&mcpauth.JWTAuthenticator{Secret: testSecret},
		},
	}

	quotas := map[string]server.TierQuota{
		license.TierFree:       {RequestsPerMinute: 3, MaxConcurrentSessions: 1},
		license.TierPro:        {RequestsPerMinute: 10, MaxConcurrentSessions: 5},
		license.TierEnterprise: {RequestsPerMinute: 100, MaxConcurrentSessions: 20},
	}

	srv := server.New(
		server.WithAuthenticator(auth),
		server.WithRBAC(rbac.NewEvaluator()),
		server.WithTierQuotas(quotas),
		server.WithAuditLedger(ledger),
	)

	srv.RegisterTool(server.Tool{
		Name:        "read_docs",
		Description: "Read documentation",
		Policy: server.Policy{
			MinTier:            license.TierFree,
			RequiredPermission: rbac.Permission{Resource: "docs", Action: "read"},
		},
		Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
			return "docs-ok", nil
		},
	})

	srv.RegisterTool(server.Tool{
		Name:        "exec_cmd",
		Description: "Execute workspace command",
		Policy: server.Policy{
			MinTier:            license.TierPro,
			RequiredPermission: rbac.PermToolsExec,
		},
		Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
			return "exec-ok", nil
		},
	})

	srv.RegisterTool(server.Tool{
		Name:        "audit_export",
		Description: "Export enterprise audit logs",
		Policy: server.Policy{
			MinTier:            license.TierEnterprise,
			RequiredFeature:    "sso_audit",
			RequiredPermission: rbac.Permission{Resource: "audit", Action: "read"},
		},
		Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
			return "audit-ok", nil
		},
	})

	srv.RegisterResource(server.Resource{
		URI:      "krewire://config",
		Name:     "Config",
		MimeType: "application/json",
		Policy: server.Policy{
			MinTier:            license.TierPro,
			RequiredPermission: rbac.PermToolsFSRead,
		},
		Handler: func(_ context.Context, _ string) (string, string, error) {
			return `{"env":"prod"}`, "application/json", nil
		},
	})

	return server.NewHTTPHandler(srv, server.HTTPOptions{}), ledger
}

func doRPC(h http.Handler, token, method string, params any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTPAuthenticationAndRBAC(t *testing.T) {
	h, ledger := setupTestServer(t)

	// 1. Unauthenticated request fails closed with 401.
	rec := doRPC(h, "", "tools/list", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 2. Viewer on Pro tier sees read_docs, not exec_cmd (RBAC) or audit_export (Tier).
	viewerTok := mintJWT(t, "u_viewer", "t1", license.TierPro, []string{"viewer"}, nil)
	listRec := doRPC(h, viewerTok, "tools/list", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200 tools/list, got %d: %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if len(listResp.Result.Tools) != 1 || listResp.Result.Tools[0].Name != "read_docs" {
		t.Fatalf("expected only read_docs for viewer, got %+v", listResp.Result.Tools)
	}

	// Viewer calling exec_cmd directly gets 403 Forbidden.
	callRec := doRPC(h, viewerTok, "tools/call", map[string]any{"name": "exec_cmd"})
	if callRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer calling exec_cmd, got %d", callRec.Code)
	}

	// 3. Developer on Pro tier can call exec_cmd in own tenant, denied in t2.
	devTok := mintJWT(t, "u_dev", "t1", license.TierPro, []string{"developer"}, nil)
	okRec := doRPC(h, devTok, "tools/call", map[string]any{"name": "exec_cmd"})
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for developer exec_cmd, got %d: %s", okRec.Code, okRec.Body.String())
	}
	crossRec := doRPC(h, devTok, "tools/call", map[string]any{"name": "exec_cmd", "tenant_id": "t2"})
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-tenant call, got %d", crossRec.Code)
	}

	// 4. Verify tamper-evident audit chain recorded events.
	report, err := ledger.Verify(context.Background())
	if err != nil || report.Checked == 0 {
		t.Fatalf("expected valid non-empty audit chain, got report=%+v err=%v", report, err)
	}
}

func TestTieringFeaturesAndRateLimiting(t *testing.T) {
	h, _ := setupTestServer(t)

	// Free tier developer cannot call Pro tool (402 Payment Required).
	freeDev := mintJWT(t, "u_free", "t_free", license.TierFree, []string{"developer", "viewer"}, nil)
	rec := doRPC(h, freeDev, "tools/call", map[string]any{"name": "exec_cmd"})
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for free tier calling pro tool, got %d: %s", rec.Code, rec.Body.String())
	}

	// Free tier rate limit is 3 req/min; we already used 1 above.
	for i := 0; i < 2; i++ {
		r := doRPC(h, freeDev, "tools/call", map[string]any{"name": "read_docs"})
		if r.Code != http.StatusOK {
			t.Fatalf("expected 200 within free quota, got %d", r.Code)
		}
	}
	limited := doRPC(h, freeDev, "tools/call", map[string]any{"name": "read_docs"})
	if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After on quota exceeded, got %d", limited.Code)
	}

	// Enterprise org_admin without sso_audit feature is denied; with sso_audit succeeds.
	entNoFeat := mintJWT(t, "u_ent1", "t_ent1", license.TierEnterprise, []string{"org_admin"}, nil)
	if r := doRPC(h, entNoFeat, "tools/call", map[string]any{"name": "audit_export"}); r.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 when RequiredFeature missing, got %d", r.Code)
	}

	entWithFeat := mintJWT(t, "u_ent2", "t_ent2", license.TierEnterprise, []string{"org_admin"}, []string{"sso_audit"})
	if r := doRPC(h, entWithFeat, "tools/call", map[string]any{"name": "audit_export"}); r.Code != http.StatusOK {
		t.Fatalf("expected 200 for enterprise with sso_audit, got %d: %s", r.Code, r.Body.String())
	}

	// Resources read respects tier & RBAC.
	if r := doRPC(h, entWithFeat, "resources/read", map[string]any{"uri": "krewire://config"}); r.Code != http.StatusOK {
		t.Fatalf("expected 200 resources/read, got %d", r.Code)
	}
}

func TestAuthorizeClaimPermissions(t *testing.T) {
	wildcard := &mcpauth.Principal{
		UserID:   "usr_1",
		TenantID: "default",
		Roles:    []string{"developer"},
		Tier:     license.TierPlatform,
		Claims:   map[string]any{"permissions": []string{"*:*"}},
	}
	if err := server.Authorize(nil, wildcard, "", server.Policy{
		MinTier:            license.TierFree,
		RequiredPermission: rbac.Permission{Resource: "docs", Action: "read"},
	}, rbac.Permission{}); err != nil {
		t.Fatalf("expected wildcard permission to allow docs:read, got %v", err)
	}

	scoped := &mcpauth.Principal{
		UserID:   "usr_2",
		TenantID: "default",
		Roles:    []string{"org_admin"},
		Tier:     license.TierPro,
		Claims:   map[string]any{"permissions": []string{"dash:read"}},
	}
	if err := server.Authorize(nil, scoped, "", server.Policy{
		RequiredPermission: rbac.Permission{Resource: "dash", Action: "read"},
	}, rbac.Permission{}); err != nil {
		t.Fatalf("expected scoped dash:read to allow dash:read, got %v", err)
	}
	if err := server.Authorize(nil, scoped, "", server.Policy{
		RequiredPermission: rbac.Permission{Resource: "dash", Action: "write"},
	}, rbac.Permission{}); err == nil {
		t.Fatalf("expected scoped dash:read to deny dash:write")
	}
}
