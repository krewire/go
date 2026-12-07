package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krewire/services/cloud/controlplane"
)

func generateGitHubSignature(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestAPI_Webhook_SignatureVerification(t *testing.T) {
	secret := "super-secure-webhook-secret-12345"
	payload := []byte(`{"ref":"refs/heads/main","after":"c0ffee123"}`)

	validSig := generateGitHubSignature(payload, secret)
	if !VerifyGitHubSignature(payload, validSig, secret) {
		t.Fatal("expected VerifyGitHubSignature to return true for valid signature")
	}

	invalidSig := "sha256=badbadbadbadbadbadbadbadbadbadbadbadbadbadbadbadbadbadbadbadbadb"
	if VerifyGitHubSignature(payload, invalidSig, secret) {
		t.Fatal("expected VerifyGitHubSignature to return false for invalid signature")
	}

	if VerifyGitHubSignature(payload, validSig, "wrong-secret") {
		t.Fatal("expected VerifyGitHubSignature to return false for mismatched secret")
	}
}

func TestAPI_Webhook_PushTriggerDeployment(t *testing.T) {
	srv, _, _, store := setupAuthServer(t, false)
	handler := srv.Handler()

	tenant := store.CreateTenant("Webhook Tenant", "pro")
	proj, err := store.CreateProject(tenant.ID, "webhook-app", "webhook-app", "app", nil)
	if err != nil {
		t.Fatalf("failed to create project: %v", err)
	}

	secret := "test-secret-key"
	proj.WebhookSecret = secret
	proj.GitRepo = "https://github.com/krewire/example-app.git"
	proj.GitBranch = "main"

	// Mock GitCloneRunner to create a dummy valid Go workload in targetDir
	oldRunner := GitCloneRunner
	defer func() { GitCloneRunner = oldRunner }()

	GitCloneRunner = func(ctx context.Context, repoURL, branch, targetDir string) error {
		_ = os.MkdirAll(targetDir, 0755)
		goMod := "module example-app\n\ngo 1.27.1\n"
		_ = os.WriteFile(filepath.Join(targetDir, "go.mod"), []byte(goMod), 0644)
		mainGo := `package main
import (
	"fmt"
	"net/http"
	"os"
)
func main() {
	port := os.Getenv("PORT")
	if port == "" { port = "8080" }
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "OK") })
	_ = http.ListenAndServe(":"+port, nil)
}`
		return os.WriteFile(filepath.Join(targetDir, "main.go"), []byte(mainGo), 0644)
	}

	pushPayload := map[string]interface{}{
		"ref":   "refs/heads/main",
		"after": "deadbeef12345678",
		"repository": map[string]string{
			"name":      "example-app",
			"full_name": "krewire/example-app",
			"clone_url": "https://github.com/krewire/example-app.git",
		},
		"head_commit": map[string]string{
			"id":      "deadbeef12345678",
			"message": "feat: continuous delivery webhook",
		},
	}
	payloadBytes, _ := json.Marshal(pushPayload)

	// 1. Invalid signature -> 401 Unauthorized
	{
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/webhooks/git?project_id=%s&tenant_id=%s", proj.ID, tenant.ID), bytes.NewReader(payloadBytes))
		req.Header.Set("X-Hub-Signature-256", "sha256=invalid")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 2. Push to different branch (e.g. dev branch when project tracks main) -> Ignored 200 OK
	{
		devPayload := map[string]interface{}{
			"ref":   "refs/heads/feat/some-feature",
			"after": "aaaabbbb11112222",
			"repository": map[string]string{
				"clone_url": "https://github.com/krewire/example-app.git",
			},
		}
		devBytes, _ := json.Marshal(devPayload)
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/webhooks/git?project_id=%s&tenant_id=%s", proj.ID, tenant.ID), bytes.NewReader(devBytes))
		req.Header.Set("X-Hub-Signature-256", generateGitHubSignature(devBytes, secret))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for ignored branch, got %d: %s", w.Code, w.Body.String())
		}
		if !bytes.Contains(w.Body.Bytes(), []byte("ignored")) {
			t.Errorf("expected response to indicate ignored branch, got %s", w.Body.String())
		}
	}

	// 3. Valid signature & matching branch -> 202 Accepted and triggers deployment
	{
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/webhooks/git?project_id=%s&tenant_id=%s", proj.ID, tenant.ID), bytes.NewReader(payloadBytes))
		req.Header.Set("X-Hub-Signature-256", generateGitHubSignature(payloadBytes, secret))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusAccepted {
			t.Fatalf("expected 202 Accepted, got %d: %s", w.Code, w.Body.String())
		}

		var resp struct {
			Status       string `json:"status"`
			DeploymentID string `json:"deployment_id"`
			CommitSHA    string `json:"commit_sha"`
		}
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}

		if resp.Status != "queued" {
			t.Errorf("expected status queued, got %q", resp.Status)
		}
		if resp.CommitSHA != "deadbeef12345678" {
			t.Errorf("expected commit SHA deadbeef12345678, got %q", resp.CommitSHA)
		}

		// Wait briefly and verify deployment state transition
		time.Sleep(50 * time.Millisecond)
		dep, err := store.GetDeployment(tenant.ID, resp.DeploymentID)
		if err != nil {
			t.Fatalf("failed to retrieve deployment: %v", err)
		}
		if dep.Status != controlplane.StatusQueued && dep.Status != controlplane.StatusBuilding && dep.Status != controlplane.StatusRunning {
			t.Errorf("unexpected deployment status %s", dep.Status)
		}
	}

	// 4. Path traversal commit SHA -> 400 Bad Request
	{
		traversalPayload := map[string]interface{}{
			"ref":   "refs/heads/main",
			"after": "../../etc/shadow",
			"repository": map[string]string{
				"clone_url": "https://github.com/krewire/example-app.git",
			},
		}
		travBytes, _ := json.Marshal(traversalPayload)
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/webhooks/git?project_id=%s&tenant_id=%s", proj.ID, tenant.ID), bytes.NewReader(travBytes))
		req.Header.Set("X-Hub-Signature-256", generateGitHubSignature(travBytes, secret))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for path traversal commit SHA, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 5. Flag-like branch name injection -> 400 Bad Request
	{
		flagBranchPayload := map[string]interface{}{
			"ref":   "refs/heads/--upload-pack=evil",
			"after": "deadbeef12345678",
			"repository": map[string]string{
				"clone_url": "https://github.com/krewire/example-app.git",
			},
		}
		flagBytes, _ := json.Marshal(flagBranchPayload)
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/webhooks/git?project_id=%s&tenant_id=%s", proj.ID, tenant.ID), bytes.NewReader(flagBytes))
		req.Header.Set("X-Hub-Signature-256", generateGitHubSignature(flagBytes, secret))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for flag-like branch name, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 6. Mismatched clone_url in payload -> 400 Bad Request
	{
		mismatchPayload := map[string]interface{}{
			"ref":   "refs/heads/main",
			"after": "deadbeef12345678",
			"repository": map[string]string{
				"clone_url": "https://github.com/attacker/malicious-repo.git",
			},
		}
		misBytes, _ := json.Marshal(mismatchPayload)
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/webhooks/git?project_id=%s&tenant_id=%s", proj.ID, tenant.ID), bytes.NewReader(misBytes))
		req.Header.Set("X-Hub-Signature-256", generateGitHubSignature(misBytes, secret))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for mismatched clone_url, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 7. Mismatched full_name in payload -> 400 Bad Request
	{
		mismatchPayload := map[string]interface{}{
			"ref":   "refs/heads/main",
			"after": "deadbeef12345678",
			"repository": map[string]string{
				"full_name": "attacker/malicious-repo",
			},
		}
		misBytes, _ := json.Marshal(mismatchPayload)
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/webhooks/git?project_id=%s&tenant_id=%s", proj.ID, tenant.ID), bytes.NewReader(misBytes))
		req.Header.Set("X-Hub-Signature-256", generateGitHubSignature(misBytes, secret))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for mismatched full_name, got %d: %s", w.Code, w.Body.String())
		}
	}
}

func TestValidateCloneURL_SecurityRestrictions(t *testing.T) {
	ctx := context.Background()

	// 1. Non-HTTPS schemes rejected
	for _, raw := range []string{
		"file:///etc/passwd",
		"http://github.com/krewire/app.git",
		"ssh://git@github.com/krewire/app.git",
		"git://github.com/krewire/app.git",
		"ext::sh -c evil",
	} {
		if _, err := ValidateCloneURL(ctx, raw); err == nil {
			t.Errorf("expected ValidateCloneURL to reject %q", raw)
		}
	}

	// 2. Credential-bearing URLs rejected
	if _, err := ValidateCloneURL(ctx, "https://user:password@github.com/krewire/app.git"); err == nil {
		t.Error("expected ValidateCloneURL to reject credential-bearing URL")
	}

	// 3. IP literals rejected
	if _, err := ValidateCloneURL(ctx, "https://192.168.1.1/repo.git"); err == nil {
		t.Error("expected ValidateCloneURL to reject IPv4 literal")
	}

	// 4. Unapproved Git host rejected
	if _, err := ValidateCloneURL(ctx, "https://evil-unapproved.com/repo.git"); err == nil {
		t.Error("expected ValidateCloneURL to reject unapproved Git host")
	}

	// 5. Approved public Git host accepted
	if _, err := ValidateCloneURL(ctx, "https://github.com/krewire/example.git"); err != nil {
		t.Errorf("expected ValidateCloneURL to accept https://github.com/krewire/example.git, got %v", err)
	}
}

func TestValidateCloneURL_DNSRebindingAndPrivateIPs(t *testing.T) {
	ctx := context.Background()

	oldLookup := LookupIPFunc
	defer func() { LookupIPFunc = oldLookup }()

	// Mock DNS lookup returning private IP address (SSRF attempt)
	LookupIPFunc = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}

	if _, err := ValidateCloneURL(ctx, "https://github.com/krewire/example.git"); err == nil {
		t.Error("expected ValidateCloneURL to reject host resolving to loopback IP 127.0.0.1")
	}

	// Mock DNS lookup returning AWS/GCP metadata address (169.254.169.254)
	LookupIPFunc = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("169.254.169.254")}}, nil
	}

	if _, err := ValidateCloneURL(ctx, "https://github.com/krewire/example.git"); err == nil {
		t.Error("expected ValidateCloneURL to reject host resolving to link-local IP 169.254.169.254")
	}
}

func TestGitCloneRunner_RejectsArgumentInjection(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	// Branch beginning with hyphen
	err := GitCloneRunner(ctx, "https://github.com/krewire/test.git", "--upload-pack=echo", tmp)
	if err == nil {
		t.Fatal("expected GitCloneRunner to reject branch beginning with hyphen")
	}

	// RepoURL beginning with hyphen
	err = GitCloneRunner(ctx, "--config=core.gitProxy=echo", "main", tmp)
	if err == nil {
		t.Fatal("expected GitCloneRunner to reject repoURL beginning with hyphen")
	}
}
