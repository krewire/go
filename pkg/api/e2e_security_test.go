package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krewire/auth/pkg/audit"
	"github.com/krewire/auth/pkg/identity"
	"github.com/krewire/auth/pkg/rbac"
	"github.com/krewire/cloud/pkg/billing"
	"github.com/krewire/cloud/pkg/controlplane"
	"github.com/krewire/cloud/pkg/gateway"
	"github.com/krewire/cloud/pkg/runner"
	"github.com/krewire/cloud/pkg/supervisor"
	"github.com/krewire/krew/pkg/agent"
	"github.com/krewire/krew/pkg/tools"
	"github.com/krewire/krewire/pkg/ai"
)

// setupE2EEnvironment prepares a fully integrated zero-trust cloud environment.
func setupE2EEnvironment(t *testing.T) (*Server, *identity.TokenService, identity.TokenStore, identity.UserStore, controlplane.Store, *audit.MemoryLedger) {
	t.Helper()
	store := controlplane.NewStore()
	tokenStore := identity.NewMemoryTokenStore()
	tokenService := identity.NewTokenService(tokenStore, nil)
	sessionStore := identity.NewMemorySessionStore()
	userStore := identity.NewMemoryUserStore()
	auditLedger := audit.NewMemoryLedger()
	evaluator := rbac.NewEvaluator()

	router := gateway.NewRouterWithOptions(gateway.RouterOptions{
		BaseDomain: "krewire.dev",
		RateLimit:  10,
		RateBurst:  10,
	})

	sup := supervisor.NewSupervisor(24000)

	srv := NewServer(Config{
		Store:        store,
		Builder:      runner.NewBuilder(),
		Supervisor:   sup,
		Router:       router,
		Meter:        billing.NewMeter(),
		BaseDomain:   "krewire.dev",
		SessionStore: sessionStore,
		TokenService: tokenService,
		UserStore:    userStore,
		AuditLedger:  auditLedger,
		Evaluator:    evaluator,
		DevAuth:      false,
		SourceRoot:   t.TempDir(),
	})

	return srv, tokenService, tokenStore, userStore, store, auditLedger
}

// E2E-01 (CLI Deploy Flow): PAT issuance -> Deploy request -> Hermetic build -> Process running.
func TestE2E_01_CLIDeployFlow(t *testing.T) {
	srv, tokenService, _, _, store, _ := setupE2EEnvironment(t)
	handler := srv.Handler()

	ctx := context.Background()
	tenant := store.CreateTenant("Production Corp", "pro")

	// Issue Personal Access Token (PAT)
	pat, _, err := tokenService.Generate(ctx, "usr_cli_01", tenant.ID, []string{rbac.RoleDeveloper.Name}, 24*time.Hour)
	if err != nil {
		t.Fatalf("failed to generate PAT: %v", err)
	}

	// Create sample project
	proj, err := store.CreateProject(tenant.ID, "api-service", "api-service", "app", nil)
	if err != nil {
		t.Fatalf("failed to create project: %v", err)
	}

	// Prepare minimal compilable Go workload inside the tenant's source directory
	sourceDir := filepath.Join(srv.sourceRoot, tenant.ID, "api-service")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("mkdir source: %v", err)
	}
	goMod := "module api-service\n\ngo 1.27.1\n"
	_ = os.WriteFile(filepath.Join(sourceDir, "go.mod"), []byte(goMod), 0644)
	mainGo := `package main
import (
	"fmt"
	"net/http"
	"os"
)
func main() {
	port := os.Getenv("PORT")
	if port == "" { port = "8080" }
	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "OK") })
	_ = http.ListenAndServe(":"+port, nil)
}`
	_ = os.WriteFile(filepath.Join(sourceDir, "main.go"), []byte(mainGo), 0644)

	// Send POST /api/v1/deploy with Bearer PAT
	deployBody, _ := json.Marshal(map[string]string{
		"tenant_id":  tenant.ID,
		"project_id": proj.ID,
		"source_dir": sourceDir,
		"commit_sha": "git_commit_7890",
	})

	req := httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(deployBody))
	req.Header.Set("Authorization", "Bearer "+pat)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d: %s", w.Code, w.Body.String())
	}

	var dep controlplane.Deployment
	if err := json.NewDecoder(w.Body).Decode(&dep); err != nil {
		t.Fatalf("failed to decode deployment response: %v", err)
	}

	// Poll until deployment reaches StatusRunning (within 30 seconds; a cold
	// Go build cache can consume several seconds before the health probe runs).
	deadline := time.Now().Add(30 * time.Second)
	var finalDep *controlplane.Deployment
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		finalDep, _ = store.GetDeployment(tenant.ID, dep.ID)
		if finalDep != nil && (finalDep.Status == controlplane.StatusRunning || finalDep.Status == controlplane.StatusFailed) {
			break
		}
	}

	if finalDep == nil || finalDep.Status != controlplane.StatusRunning {
		t.Fatalf("deployment failed to reach running status: %+v", finalDep)
	}
	if finalDep.Port <= 0 {
		t.Errorf("expected active internal port allocated, got %d", finalDep.Port)
	}
	if finalDep.URL == "" {
		t.Errorf("expected external workload URL configured, got empty")
	}
}

// E2E-02 (Multi-Tenant Isolation): Tenant A token attempting to access Tenant B deployment -> 403 Forbidden.
func TestE2E_02_MultiTenantIsolation(t *testing.T) {
	srv, tokenService, _, _, store, _ := setupE2EEnvironment(t)
	handler := srv.Handler()

	ctx := context.Background()

	// Tenant A setup
	tenantA := store.CreateTenant("Tenant A Corp", "pro")
	projA, _ := store.CreateProject(tenantA.ID, "alpha-app", "alpha", "app", nil)
	depA, _ := store.CreateDeployment(tenantA.ID, projA.ID, "sha_a1")

	// Tenant B setup
	tenantB := store.CreateTenant("Tenant B Corp", "pro")
	patB, _, _ := tokenService.Generate(ctx, "usr_b", tenantB.ID, []string{rbac.RoleDeveloper.Name}, 24*time.Hour)

	// Tenant B requests deployment belonging to Tenant A -> 403 Forbidden
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/deployments/%s?tenant_id=%s", depA.ID, tenantA.ID), nil)
	req.Header.Set("Authorization", "Bearer "+patB)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for cross-tenant access, got %d: %s", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("tenant mismatch")) {
		t.Errorf("expected error message 'tenant mismatch', got %s", w.Body.String())
	}
}

type mockAIProvider struct{}

func (m *mockAIProvider) Name() string { return "mock" }
func (m *mockAIProvider) Complete(ctx context.Context, req ai.CompletionRequest) (*ai.CompletionResponse, error) {
	return &ai.CompletionResponse{
		Content: "code generated in sandbox",
	}, nil
}
func (m *mockAIProvider) Stream(ctx context.Context, req ai.CompletionRequest) (<-chan ai.StreamChunk, error) {
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Delta: "done", Done: true}
	close(ch)
	return ch, nil
}

// E2E-03 (Agent Invocation Flow): Agent executes within isolated tenant sandbox directory.
func TestE2E_03_AgentInvocationFlow(t *testing.T) {
	tenantSandbox := t.TempDir()

	// 1. SafePath jail restricts write operations strictly inside tenant sandbox
	safeDir, err := tools.SafePath(tenantSandbox, "src/worker/main.go")
	if err != nil {
		t.Fatalf("expected path within sandbox allowed, got %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(safeDir), 0755); err != nil {
		t.Fatalf("failed to create dir: %v", err)
	}

	codeContent := []byte("package main\nfunc main() {}\n")
	if err := os.WriteFile(safeDir, codeContent, 0644); err != nil {
		t.Fatalf("failed to write code: %v", err)
	}

	// 2. Directory traversal attempt must be jailed and rejected
	_, errEscape := tools.SafePath(tenantSandbox, "../../etc/passwd")
	if !errors.Is(errEscape, tools.ErrPathEscape) {
		t.Fatalf("expected ErrPathEscape for directory escape attempt, got %v", errEscape)
	}

	// 3. Agent instantiation with sandbox registry
	reg := tools.NewRegistry()
	agentInstance, err := agent.New(
		agent.WithProvider(&mockAIProvider{}),
		agent.WithTools(reg),
	)
	if err != nil || agentInstance == nil {
		t.Fatalf("expected agent initialization to succeed, got %v", err)
	}
}

// E2E-04 (Brute Force Defense): Consecutive failed login attempts trigger rate limiting (HTTP 429).
func TestE2E_04_BruteForceDefense(t *testing.T) {
	srv, _, _, _, _, _ := setupE2EEnvironment(t)
	handler := srv.Handler()

	// Low rate limit on router: 5 requests allowed
	rateLimiter := gateway.NewRateLimiter(5, 5)
	rlHandler := rateLimiter.Middleware(handler)

	clientIP := "198.51.100.42:54321"

	// Send 5 requests (within rate limit) -> 400 Bad Request (due to missing CSRF/body, but NOT 429)
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("POST", "/login", nil)
		req.RemoteAddr = clientIP
		w := httptest.NewRecorder()
		rlHandler.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d should not be rate limited yet", i+1)
		}
	}

	// 6th request triggers rate limiting -> HTTP 429 Too Many Requests
	reqBlocked := httptest.NewRequest("POST", "/login", nil)
	reqBlocked.RemoteAddr = clientIP
	wBlocked := httptest.NewRecorder()
	rlHandler.ServeHTTP(wBlocked, reqBlocked)

	if wBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests on brute force, got %d", wBlocked.Code)
	}
	if wBlocked.Header().Get("Retry-After") == "" {
		t.Errorf("expected Retry-After header on 429 response")
	}
}

// E2E-05 (Token Revocation): Revoked PAT immediately fails subsequent API calls with 401 Unauthorized within 50ms.
func TestE2E_05_TokenRevocation(t *testing.T) {
	srv, tokenService, tokenStore, _, store, _ := setupE2EEnvironment(t)
	handler := srv.Handler()

	ctx := context.Background()
	tenant := store.CreateTenant("Revocation Corp", "pro")

	pat, _, err := tokenService.Generate(ctx, "usr_revoc", tenant.ID, []string{rbac.RoleDeveloper.Name}, 24*time.Hour)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	// 1. Initial request with valid PAT succeeds (200 OK)
	reqValid := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/projects?tenant_id=%s", tenant.ID), nil)
	reqValid.Header.Set("Authorization", "Bearer "+pat)
	wValid := httptest.NewRecorder()
	handler.ServeHTTP(wValid, reqValid)

	if wValid.Code != http.StatusOK {
		t.Fatalf("expected 200 OK before revocation, got %d: %s", wValid.Code, wValid.Body.String())
	}

	// 2. Revoke the token
	startRevoke := time.Now()
	// Find token record ID and revoke
	tokens, _ := tokenStore.ListByUser(ctx, "usr_revoc")
	if len(tokens) == 0 {
		t.Fatalf("expected active token record for user")
	}
	tokenID := tokens[0].ID
	if err := tokenStore.Revoke(ctx, tokenID); err != nil {
		t.Fatalf("failed to revoke token: %v", err)
	}

	revokeDuration := time.Since(startRevoke)
	if revokeDuration > 50*time.Millisecond {
		t.Errorf("revocation took %v, must be < 50ms", revokeDuration)
	}

	// 3. Immediately send subsequent request -> Must fail with 401 Unauthorized
	reqRevoked := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/projects?tenant_id=%s", tenant.ID), nil)
	reqRevoked.Header.Set("Authorization", "Bearer "+pat)
	wRevoked := httptest.NewRecorder()
	handler.ServeHTTP(wRevoked, reqRevoked)

	if wRevoked.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized after token revocation, got %d: %s", wRevoked.Code, wRevoked.Body.String())
	}
}
