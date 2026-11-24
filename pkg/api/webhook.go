package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/krewire/cloud/services/controlplane"
)

var commitSHAPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$|^head$`)

// IsValidCommitSHA checks whether a commit SHA is a valid hexadecimal git hash or "head".
func IsValidCommitSHA(sha string) bool {
	return commitSHAPattern.MatchString(sha)
}

// GitHubPushPayload represents the webhook payload dispatched on a git push.
type GitHubPushPayload struct {
	Ref        string `json:"ref"`   // e.g. "refs/heads/main"
	After      string `json:"after"` // e.g. "c0ffee1234567890abcdef"
	Repository struct {
		Name     string `json:"name"`
		FullName string `json:"full_name"` // e.g. "krewire/my-app"
		CloneURL string `json:"clone_url"` // e.g. "https://github.com/krewire/my-app.git"
		HTMLURL  string `json:"html_url"`  // e.g. "https://github.com/krewire/my-app"
	} `json:"repository"`
	HeadCommit struct {
		ID        string `json:"id"`
		Message   string `json:"message"`
		Timestamp string `json:"timestamp"`
	} `json:"head_commit"`
}

// VerifyGitHubSignature verifies the X-Hub-Signature-256 header against the request payload.
func VerifyGitHubSignature(payload []byte, signature, secret string) bool {
	if secret == "" {
		return false
	}
	signature = strings.TrimSpace(signature)
	signature = strings.TrimPrefix(signature, "sha256=")

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(signature), []byte(expectedSig))
}

// GitCloneRunner performs a shallow git clone into targetDir.
var GitCloneRunner = func(ctx context.Context, repoURL, branch, targetDir string) error {
	branch = strings.TrimSpace(branch)
	repoURL = strings.TrimSpace(repoURL)

	if strings.HasPrefix(branch, "-") || strings.HasPrefix(repoURL, "-") {
		return fmt.Errorf("invalid git parameter: branch or repository URL must not begin with a hyphen")
	}

	_ = os.RemoveAll(targetDir)
	if err := os.MkdirAll(filepath.Dir(targetDir), 0755); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", "-b", branch, "--", repoURL, targetDir)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git clone failed: %s: %w", strings.TrimSpace(errBuf.String()), err)
	}
	return nil
}

// normalizeRepoName strips scheme and .git suffix for fuzzy matching.
func normalizeRepoName(repo string) string {
	repo = strings.ToLower(repo)
	repo = strings.TrimSuffix(repo, ".git")
	repo = strings.TrimPrefix(repo, "https://")
	repo = strings.TrimPrefix(repo, "http://")
	repo = strings.TrimPrefix(repo, "git@")
	repo = strings.ReplaceAll(repo, ":", "/")
	return repo
}

// handleGitWebhook processes automated push-to-deploy webhooks from GitHub / GitLab.
func (s *Server) handleGitWebhook(w http.ResponseWriter, r *http.Request) {
	// Limit request body to 2MB to prevent memory exhaustion
	r.Body = http.MaxBytesReader(w, r.Body, MaxWebhookBodyBytes)
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read request body"})
		return
	}

	var payload GitHubPushPayload
	if err := json.Unmarshal(bodyBytes, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	// 1. Locate matching project
	projectID := r.URL.Query().Get("project_id")
	tenantID := r.URL.Query().Get("tenant_id")
	projectSlug := r.URL.Query().Get("project_slug")

	var proj *controlplane.Project
	if projectID != "" && tenantID != "" {
		proj, _ = s.store.GetProject(tenantID, projectID)
	} else if projectSlug != "" {
		proj, _ = s.store.GetProjectBySlug(projectSlug)
	}

	// If not identified via query parameter, find by repository URL
	if proj == nil {
		normRepo := normalizeRepoName(payload.Repository.CloneURL)
		if normRepo == "" {
			normRepo = normalizeRepoName(payload.Repository.FullName)
		}

		if tenantID != "" {
			for _, p := range s.store.ListProjects(tenantID) {
				if p.GitRepo != "" && normalizeRepoName(p.GitRepo) == normRepo {
					proj = p
					break
				}
			}
		}
	}

	if proj == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found for webhook repository"})
		return
	}

	// 2. Resolve secret and verify HMAC-SHA256 signature
	secret := proj.WebhookSecret
	if secret == "" {
		if tenant, err := s.store.GetTenant(proj.TenantID); err == nil && tenant.WebhookSecret != "" {
			secret = tenant.WebhookSecret
		}
	}
	if secret == "" {
		secret = os.Getenv("CLOUD_WEBHOOK_SECRET")
	}

	sigHeader := r.Header.Get("X-Hub-Signature-256")
	if !VerifyGitHubSignature(bodyBytes, sigHeader, secret) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized: invalid webhook signature"})
		return
	}

	// 3. Match Git branch
	branch := strings.TrimPrefix(payload.Ref, "refs/heads/")
	if strings.HasPrefix(branch, "-") || strings.Contains(branch, "..") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid git branch reference"})
		return
	}
	if proj.GitBranch != "" && branch != proj.GitBranch {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "ignored",
			"message": fmt.Sprintf("push to branch %q ignored; project tracks branch %q", branch, proj.GitBranch),
		})
		return
	}

	// 4. Resolve Commit SHA
	commitSHA := payload.After
	if commitSHA == "" || commitSHA == "0000000000000000000000000000000000000000" {
		commitSHA = payload.HeadCommit.ID
	}
	if commitSHA == "" {
		commitSHA = "head"
	}
	if !IsValidCommitSHA(commitSHA) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid commit sha: must be a valid git hex sha or head"})
		return
	}

	// 5. Shallow clone into runner cache directory
	repoURL := payload.Repository.CloneURL
	if repoURL == "" {
		repoURL = proj.GitRepo
	}

	baseDir := filepath.Join(os.TempDir(), "krewire-cd", filepath.Clean(proj.ID))
	cloneDir := filepath.Join(baseDir, commitSHA)
	if repoURL != "" {
		if err := GitCloneRunner(r.Context(), repoURL, branch, cloneDir); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error":   "git clone failed",
				"details": err.Error(),
			})
			return
		}
	}

	// 6. Trigger deployment pipeline asynchronously
	dep, err := s.executeDeploy(r.Context(), proj, cloneDir, commitSHA, &controlplane.LaunchProvenance{
		Origin:  controlplane.OriginGitWebhook,
		ActorID: "git-webhook",
		Client:  r.Header.Get("User-Agent"),
	})
	if err != nil {
		writeJSON(w, launchErrorStatus(err), map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"status":        "queued",
		"deployment_id": dep.ID,
		"project_id":    proj.ID,
		"commit_sha":    commitSHA,
		"branch":        branch,
	})
}
