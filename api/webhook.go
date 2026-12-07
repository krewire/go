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
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/krewire/services/cloud/controlplane"
)

var commitSHAPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$|^head$`)

// IsValidCommitSHA checks whether a commit SHA is a valid hexadecimal git hash or "head".
func IsValidCommitSHA(sha string) bool {
	return commitSHAPattern.MatchString(sha)
}

// DefaultAllowedGitHosts lists trusted public Git hosts accepted by default.
var DefaultAllowedGitHosts = map[string]bool{
	"github.com":    true,
	"gitlab.com":    true,
	"bitbucket.org": true,
}

// LookupIPFunc performs DNS IP lookup for Git host verification and can be overridden in tests.
var LookupIPFunc = func(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// isPrivateOrBlockedIP returns true if the IP address is loopback, private, link-local, multicast, or unspecified.
func isPrivateOrBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4.IsLoopback() || ip4.IsPrivate() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsMulticast() || ip4.IsUnspecified() {
			return true
		}
	}
	return false
}

// ValidateCloneURL validates that a Git clone URL uses HTTPS, targets an allowed Git host,
// has no embedded credentials, and does not resolve to private/loopback/link-local addresses.
func ValidateCloneURL(ctx context.Context, rawURL string) (*url.URL, error) {
	if strings.HasPrefix(rawURL, "-") {
		return nil, errors.New("repository URL must not begin with a hyphen")
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid repository URL: %w", err)
	}

	if u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported repository protocol %q: only https is permitted", u.Scheme)
	}

	if u.User != nil {
		return nil, errors.New("credential-bearing repository URLs are not permitted")
	}

	host := u.Hostname()
	if host == "" {
		return nil, errors.New("empty hostname in repository URL")
	}

	// Reject IP literals
	if ip := net.ParseIP(host); ip != nil {
		return nil, errors.New("ip literal repository URLs are not permitted")
	}

	// Check against allowed host list
	hostLower := strings.ToLower(host)
	allowed := DefaultAllowedGitHosts[hostLower]
	if custom := os.Getenv("CLOUD_ALLOWED_GIT_HOSTS"); custom != "" {
		for _, h := range strings.Split(custom, ",") {
			if strings.EqualFold(strings.TrimSpace(h), hostLower) {
				allowed = true
				break
			}
		}
	}
	if !allowed {
		return nil, fmt.Errorf("git host %q is not in the allowed Git hosts list", host)
	}

	// Resolve destination IP addresses to prevent DNS rebinding and internal network routing
	addrs, err := LookupIPFunc(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("dns resolution failed for %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("no IP addresses resolved for %q", host)
	}
	for _, addr := range addrs {
		if isPrivateOrBlockedIP(addr.IP) {
			return nil, fmt.Errorf("git host %q resolved to blocked IP address %s", host, addr.IP.String())
		}
	}

	return u, nil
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

// GitCloneRunner performs a shallow git clone into targetDir using a minimal, controlled environment.
var GitCloneRunner = func(ctx context.Context, repoURL, branch, targetDir string) error {
	branch = strings.TrimSpace(branch)
	repoURL = strings.TrimSpace(repoURL)

	if strings.HasPrefix(branch, "-") || strings.HasPrefix(repoURL, "-") {
		return fmt.Errorf("invalid git parameter: branch or repository URL must not begin with a hyphen")
	}

	if _, err := ValidateCloneURL(ctx, repoURL); err != nil {
		return fmt.Errorf("refusing to clone: %w", err)
	}

	_ = os.RemoveAll(targetDir)
	if err := os.MkdirAll(filepath.Dir(targetDir), 0755); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "git",
		"-c", "protocol.file.allow=never",
		"-c", "protocol.ext.allow=never",
		"-c", "credential.helper=",
		"-c", "http.followRedirects=false",
		"clone",
		"--depth", "1",
		"-b", branch,
		"--", repoURL, targetDir,
	)

	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"HOME=" + os.TempDir(),
	}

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

	// 5. Verify canonical repository binding
	if proj.GitRepo == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "project does not have a configured git repository"})
		return
	}

	normProj := normalizeRepoName(proj.GitRepo)
	if payload.Repository.CloneURL != "" {
		normClone := normalizeRepoName(payload.Repository.CloneURL)
		if normClone != normProj {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "webhook repository clone_url mismatch: does not match configured project repository",
			})
			return
		}
	}
	if payload.Repository.FullName != "" {
		normFullName := normalizeRepoName(payload.Repository.FullName)
		if !strings.HasSuffix(normProj, normFullName) {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "webhook repository full_name mismatch: does not match configured project repository",
			})
			return
		}
	}

	// Canonical repository source: always clone proj.GitRepo, never the payload-supplied clone URL
	repoURL := proj.GitRepo
	if _, err := ValidateCloneURL(r.Context(), repoURL); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error":   "invalid or restricted git repository",
			"details": err.Error(),
		})
		return
	}

	baseDir := filepath.Join(os.TempDir(), "krewire-cd", filepath.Clean(proj.ID))
	cloneDir := filepath.Join(baseDir, commitSHA)
	if err := GitCloneRunner(r.Context(), repoURL, branch, cloneDir); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error":   "git clone failed",
			"details": err.Error(),
		})
		return
	}

	// 6. Trigger deployment pipeline asynchronously with full provenance
	dep, err := s.executeDeploy(r.Context(), proj, cloneDir, commitSHA, &controlplane.LaunchProvenance{
		Origin:  controlplane.OriginGitWebhook,
		ActorID: "git-webhook",
		Client:  r.Header.Get("User-Agent"),
		PolicyContext: map[string]string{
			"repository": proj.GitRepo,
			"commit_sha": commitSHA,
		},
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
