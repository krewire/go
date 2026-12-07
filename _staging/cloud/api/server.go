package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	kauth "github.com/krewire/krewire/auth"
	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/auth/rbac"
	"github.com/krewire/services/auth/sso"
	"github.com/krewire/services/auth/webauth"
	"github.com/krewire/services/cloud/billing"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/gateway"
	"github.com/krewire/services/cloud/runner"
	"github.com/krewire/services/cloud/supervisor"
)

// SSEWriteTimeout bounds each write of a deployment log stream. It replaces
// the server's WriteTimeout for that response, which would otherwise end
// long-running streams.
const SSEWriteTimeout = 30 * time.Second

// RBAC action and resource required to create tenants. None of Auth's
// built-in roles except superadmin grant it.
const (
	PermCreateTenantAction = "create"
	PermTenantsResource    = "tenants"
)

// Server coordinates HTTP API endpoints for Krewire Cloud.
type Server struct {
	store        controlplane.Store
	builder      *runner.Builder
	supervisor   *supervisor.Supervisor
	router       *gateway.Router
	meter        *billing.Meter
	baseDomain   string
	sessionStore identity.SessionStore
	tokenService *identity.TokenService
	userStore    identity.UserStore
	auditLedger  audit.Ledger
	evaluator    *rbac.Evaluator
	broadcaster  *controlplane.LogBroadcaster
	webauth      *webauth.Handler
	authClient   *kauth.Client
	landingDir   string
	ssoMu        sync.RWMutex
	ssoProviders map[string]sso.Provider
	ssoStates    *ssoStateTracker
	devAuth      bool
	devTenantID  string
	sourceRoot   string
	projectLocks sync.Map // project ID -> *sync.Mutex
}

// Config configures the Cloud API Server.
type Config struct {
	Store        controlplane.Store
	Builder      *runner.Builder
	Supervisor   *supervisor.Supervisor
	Router       *gateway.Router
	Meter        *billing.Meter
	BaseDomain   string
	SessionStore identity.SessionStore
	TokenService *identity.TokenService
	UserStore    identity.UserStore
	AuditLedger  audit.Ledger
	Evaluator    *rbac.Evaluator
	Broadcaster  *controlplane.LogBroadcaster
	SSOProviders map[string]sso.Provider
	AuthClient   *kauth.Client
	AuthURL      string
	LandingDir   string
	DevAuth      bool
	// SourceRoot is the only directory tree POST /api/v1/deploy may build
	// from. Each tenant's sources live in SourceRoot/<tenant_id>. When empty,
	// NewServer falls back to CLOUD_SOURCE_ROOT; if that is empty too, API
	// deploys with source_dir are refused.
	SourceRoot string
}

// NewServer initializes the API server.
func NewServer(cfg Config) *Server {
	if cfg.BaseDomain == "" {
		cfg.BaseDomain = "krewire.dev"
	}
	if cfg.Evaluator == nil {
		cfg.Evaluator = rbac.NewEvaluator()
	}
	broadcaster := cfg.Broadcaster
	if broadcaster == nil {
		broadcaster = controlplane.NewLogBroadcaster()
	}
	userStore := cfg.UserStore
	if userStore == nil {
		userStore = identity.NewMemoryUserStore()
	}
	auditLedger := cfg.AuditLedger
	if auditLedger == nil {
		auditLedger = audit.NewMemoryLedger()
	}
	devAuth := cfg.DevAuth || os.Getenv("CLOUD_DEV_AUTH") == "true"
	var devTenantID string
	if devAuth && cfg.Store != nil {
		devTenant := cfg.Store.CreateTenant("Development Tenant", "pro")
		devTenantID = devTenant.ID
	}

	var webauthHandler *webauth.Handler
	if cfg.SessionStore != nil && userStore != nil {
		webauthHandler = webauth.NewHandler(webauth.Config{
			BrandName:       "Krewire Cloud",
			DefaultTenantID: devTenantID,
			UserStore:       userStore,
			SessionStore:    cfg.SessionStore,
			CookieName:      "krewire_session",
			CookieSecure:    !devAuth,
			LoginRedirect:   "/console",
			Audit:           auditLedger,
			SecureFrom: func(r *http.Request) bool {
				return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
			},
		})
	}

	ssoProviders := cfg.SSOProviders
	if ssoProviders == nil {
		ssoProviders = make(map[string]sso.Provider)
	}

	authClient := cfg.AuthClient
	if authClient == nil && cfg.AuthURL != "" {
		authClient = kauth.NewClient(cfg.AuthURL)
	}

	landingDir := cfg.LandingDir
	if landingDir == "" {
		landingDir = os.Getenv("CLOUD_LANDING_DIR")
	}

	sourceRoot := cfg.SourceRoot
	if sourceRoot == "" {
		sourceRoot = os.Getenv("CLOUD_SOURCE_ROOT")
	}

	return &Server{
		sourceRoot:   sourceRoot,
		store:        cfg.Store,
		builder:      cfg.Builder,
		supervisor:   cfg.Supervisor,
		router:       cfg.Router,
		meter:        cfg.Meter,
		baseDomain:   cfg.BaseDomain,
		sessionStore: cfg.SessionStore,
		tokenService: cfg.TokenService,
		userStore:    userStore,
		auditLedger:  auditLedger,
		evaluator:    cfg.Evaluator,
		broadcaster:  broadcaster,
		webauth:      webauthHandler,
		authClient:   authClient,
		landingDir:   landingDir,
		ssoProviders: ssoProviders,
		ssoStates:    newSSOStateTracker(),
		devAuth:      devAuth,
		devTenantID:  devTenantID,
	}
}

// RegisterSSOProvider registers or updates an external SSO provider (e.g. Google, GitHub).
func (s *Server) RegisterSSOProvider(name string, provider sso.Provider) {
	s.ssoMu.Lock()
	defer s.ssoMu.Unlock()
	s.ssoProviders[name] = provider
}

// Handler returns the HTTP handler multiplexer for the API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	if s.authClient != nil && !s.devAuth {
		mux.HandleFunc("GET /login", s.handleDelegatedLogin)
		mux.HandleFunc("GET /register", s.handleDelegatedRegister)
		mux.HandleFunc("GET /logout", s.handleCloudLogout)
		mux.HandleFunc("POST /logout", s.handleCloudLogout)
	} else if s.webauth != nil {
		csrfMw := middleware.CSRF()
		webauthMux := http.NewServeMux()
		s.webauth.RegisterRoutes(webauthMux)

		// Form routes with double-submit CSRF protection per ADR-D1F3N
		mux.Handle("GET /login", csrfMw(webauthMux))
		mux.Handle("POST /login", csrfMw(webauthMux))
		mux.Handle("GET /register", csrfMw(webauthMux))
		mux.Handle("POST /register", csrfMw(webauthMux))
		mux.Handle("GET /forgot-password", csrfMw(webauthMux))
		mux.Handle("POST /forgot-password", csrfMw(webauthMux))
		mux.Handle("GET /reset-password", csrfMw(webauthMux))
		mux.Handle("POST /reset-password", csrfMw(webauthMux))
		mux.Handle("GET /2fa/challenge", csrfMw(webauthMux))
		mux.Handle("POST /2fa/challenge", csrfMw(webauthMux))
		mux.Handle("GET /2fa/setup", csrfMw(webauthMux))
		mux.Handle("POST /2fa/setup", csrfMw(webauthMux))
		mux.Handle("GET /logout", webauthMux)
		mux.Handle("POST /logout", csrfMw(webauthMux))
		mux.Handle("GET /api/userinfo", webauthMux)
		mux.Handle("GET /.well-known/openid-configuration", webauthMux)
	}
	mux.HandleFunc("GET /console", s.handleConsole)
	mux.HandleFunc("GET /console/", s.handleConsole)
	mux.HandleFunc("GET /auth/sso/{provider}", s.handleSSORedirect)
	mux.HandleFunc("GET /auth/sso/{provider}/callback", s.handleSSOCallback)

	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("POST /api/v1/webhooks/git", s.handleGitWebhook)
	// Tenants are platform-level resources: only roles that grant
	// create on tenants (in practice superadmin, "*" on "*") may add them.
	mux.Handle("POST /api/v1/tenants", s.wrapAuth(PermCreateTenantAction, PermTenantsResource, s.handleCreateTenant))
	mux.Handle("PUT /api/v1/tenants/{id}/trust", s.wrapAuth(PermCreateTenantAction, PermTenantsResource, s.handleSetTenantTrust))
	mux.Handle("POST /api/v1/projects", s.wrapAuth("create", "apps", s.handleCreateProject))
	mux.Handle("GET /api/v1/projects", s.wrapAuth("read", "apps", s.handleListProjects))
	mux.Handle("POST /api/v1/deploy", s.wrapAuth("deploy", "apps", s.handleDeploy))
	mux.Handle("GET /api/v1/deployments/{id}/logs", s.wrapAuth("read", "apps", s.handleStreamDeploymentLogs))
	mux.Handle("GET /api/v1/deployments/{id}/usage", s.wrapAuth("read", "apps", s.handleDeploymentUsage))
	mux.Handle("GET /api/v1/deployments/", s.wrapAuth("read", "apps", s.handleGetDeployment))

	// Serve static landing page application if landing directory is configured.
	if s.landingDir != "" {
		if fi, err := os.Stat(s.landingDir); err == nil && fi.IsDir() {
			mux.Handle("/", http.FileServer(http.Dir(s.landingDir)))
		}
	}

	return mux
}

func (s *Server) authEnabled() bool {
	return s.sessionStore != nil || s.tokenService != nil
}

func (s *Server) wrapAuth(action, resource string, handler http.HandlerFunc) http.Handler {
	if !s.authEnabled() {
		return handler
	}

	h := http.Handler(handler)
	if action != "" && resource != "" {
		h = middleware.RequirePermission(s.evaluator, action, resource)(h)
	}

	authMw := middleware.AuthenticateBearer(s.sessionStore, s.tokenService)
	if s.devAuth {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				devSess := &identity.Session{
					ID:        "sess_dev",
					TenantID:  s.devTenantID,
					UserID:    "user_dev",
					Roles:     []string{rbac.RoleDeveloper.Name},
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
				ctx := middleware.WithSession(r.Context(), devSess)
				h.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			authMw(h).ServeHTTP(w, r)
		})
	}

	return authMw(h)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "healthy",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}

type createTenantReq struct {
	Name string `json:"name"`
	Plan string `json:"plan"`
}

func (s *Server) handleCreateTenant(w http.ResponseWriter, r *http.Request) {
	var req createTenantReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.Plan == "" {
		req.Plan = "free"
	}

	t := s.store.CreateTenant(req.Name, req.Plan)
	writeJSON(w, http.StatusCreated, t)
}

type setTenantTrustReq struct {
	Trusted bool `json:"trusted"`
}

func (s *Server) handleSetTenantTrust(w http.ResponseWriter, r *http.Request) {
	tenantID := r.PathValue("id")
	if tenantID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tenant id is required"})
		return
	}
	var req setTenantTrustReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.store.SetTenantTrusted(tenantID, req.Trusted); err != nil {
		if errors.Is(err, controlplane.ErrTenantNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "tenant not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": tenantID, "is_trusted": req.Trusted})
}

type createProjectReq struct {
	TenantID string            `json:"tenant_id"`
	Name     string            `json:"name"`
	Slug     string            `json:"slug"`
	Kind     string            `json:"kind"`
	Env      map[string]string `json:"env"`
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req createProjectReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	sess := middleware.SessionFromContext(r.Context())
	if sess != nil {
		if req.TenantID == "" {
			req.TenantID = sess.TenantID
		} else if req.TenantID != sess.TenantID && !s.evaluator.HasPermission(sess.Roles, "*", "*") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: tenant mismatch"})
			return
		}
	}

	if !validSlug(req.Slug) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid slug: use 1-63 lowercase letters, digits, or hyphens, not starting or ending with a hyphen"})
		return
	}

	proj, err := s.store.CreateProject(req.TenantID, req.Name, req.Slug, req.Kind, req.Env)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, controlplane.ErrSlugTaken) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, proj)
}

// slugPattern matches a single DNS label, because the slug becomes the
// workload host <slug>.<CLOUD_DOMAIN>.
var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validSlug(slug string) bool {
	return slugPattern.MatchString(slug)
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	sess := middleware.SessionFromContext(r.Context())
	tenantID := r.URL.Query().Get("tenant_id")
	if sess != nil {
		if tenantID == "" {
			tenantID = sess.TenantID
		} else if tenantID != sess.TenantID && !s.evaluator.HasPermission(sess.Roles, "*", "*") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: tenant mismatch"})
			return
		}
	} else if tenantID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing tenant_id parameter"})
		return
	}

	projects := s.store.ListProjects(tenantID)
	writeJSON(w, http.StatusOK, projects)
}

type deployReq struct {
	TenantID  string `json:"tenant_id"`
	ProjectID string `json:"project_id"`
	SourceDir string `json:"source_dir"`
	CommitSHA string `json:"commit_sha"`
	// Provenance identifies toolchain- and agent-initiated launches. It
	// never changes authorization or isolation, only the audit record.
	Provenance *provenanceReq `json:"provenance,omitempty"`
}

func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request) {
	var req deployReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	sess := middleware.SessionFromContext(r.Context())
	if sess != nil {
		if req.TenantID == "" {
			req.TenantID = sess.TenantID
		} else if req.TenantID != sess.TenantID && !s.evaluator.HasPermission(sess.Roles, "*", "*") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: tenant mismatch"})
			return
		}
	}
	prov, err := buildProvenance(req.Provenance, sess)
	if err != nil {
		writeJSON(w, launchErrorStatus(err), map[string]string{"error": err.Error()})
		return
	}

	proj, err := s.store.GetProject(req.TenantID, req.ProjectID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	sourceDir, err := resolveSourceDir(s.sourceRoot, proj.TenantID, req.SourceDir)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrSourceDeployDisabled) || errors.Is(err, ErrSourceOutsideRoot) {
			status = http.StatusForbidden
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}

	dep, err := s.executeDeploy(r.Context(), proj, sourceDir, req.CommitSHA, prov)
	if err != nil {
		writeJSON(w, launchErrorStatus(err), map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusAccepted, dep)
}

// executeDeploy admits, audits and starts a deployment. It is the only
// deploy path: API, toolchain and agent requests and Git webhooks all use
// it, so they share one admission policy (tenant trust and isolation mode),
// one audit record format and one launch path.
func (s *Server) executeDeploy(ctx context.Context, proj *controlplane.Project, sourceDir, commitSHA string, prov *controlplane.LaunchProvenance) (*controlplane.Deployment, error) {
	if prov == nil || prov.Origin == "" {
		return nil, fmt.Errorf("%w: missing origin", ErrInvalidProvenance)
	}
	if err := s.admitLaunch(proj, prov); err != nil {
		if aerr := s.auditLaunch(ctx, proj, "", prov, "denied", err); aerr != nil {
			return nil, aerr
		}
		return nil, err
	}

	dep, err := s.store.CreateDeployment(proj.TenantID, proj.ID, commitSHA)
	if err != nil {
		return nil, err
	}
	if err := s.store.SetDeploymentProvenance(dep.ID, prov); err != nil {
		_ = s.store.FailDeployment(dep.ID, "cannot record launch provenance")
		return nil, err
	}
	if err := s.auditLaunch(ctx, proj, dep.ID, prov, "success", nil); err != nil {
		_ = s.store.FailDeployment(dep.ID, "launch audit unavailable")
		return nil, err
	}
	dep.Provenance = prov
	labels := provenanceLabels(prov)

	// Execute build and deployment in background
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		dl := s.newDeployLog(dep.ID)
		defer dl.close()

		_ = s.store.UpdateDeploymentStatus(dep.ID, controlplane.StatusBuilding, 0, "", 0)
		dl.publish("info", fmt.Sprintf("Building workload for %s...", proj.Slug))

		buildWriter := controlplane.NewLineWriter(func(line string) {
			dl.publish("info", line)
		})

		// Each deployment gets its own artifact directory, so a later build
		// never overwrites the binary that the active deployment (and a
		// restore after a restart) runs.
		outputDir := filepath.Join(sourceDir, filepath.FromSlash(runner.DefaultDistSubdir), dep.ID)
		buildRes, err := s.builder.Build(ctx, runner.BuildOptions{
			SourceDir:  sourceDir,
			OutputDir:  outputDir,
			BinaryName: proj.Slug,
			Env:        proj.Env,
			LogWriter:  buildWriter,
			// The build runs on the host; for sandboxed workloads it must
			// not read outside the tenant's source tree either.
			Confine: prov.IsolationProfile == string(supervisor.ProfileNamespaceSandbox),
		})
		buildWriter.Flush()

		if err != nil || !buildRes.Success {
			errMsg := "build failed"
			if err != nil {
				errMsg = err.Error()
			} else if buildRes != nil {
				errMsg = buildRes.ErrorMessage
			}
			_ = os.RemoveAll(outputDir)
			dl.fail("build failed: "+errMsg, errMsg)
			return
		}

		artifact, sum, err := recordArtifact(buildRes.BinaryPath)
		if err == nil {
			err = s.store.SetDeploymentArtifact(dep.ID, artifact, sum)
		}
		if err != nil {
			_ = os.RemoveAll(outputDir)
			dl.fail("cannot record build artifact", fmt.Sprintf("Cannot record build artifact: %v", err))
			return
		}

		dl.publish("info", fmt.Sprintf("Build completed in %v. Starting process...", buildRes.Duration))

		supWriter := controlplane.NewLineWriter(func(line string) {
			dl.publish("info", line)
		})

		// The project lock orders this swap against a concurrent restore of
		// the same project.
		lock := s.projectLock(proj.ID)
		lock.Lock()
		inst, err := s.startWorkload(ctx, proj, dep.ID, artifact, supWriter, labels)
		if err != nil {
			lock.Unlock()
			_ = os.RemoveAll(outputDir)
			dl.fail("launch failed: "+err.Error(), fmt.Sprintf("Failed to launch supervisor instance: %v", err))
			return
		}

		appURL := fmt.Sprintf("https://%s.%s", proj.Slug, s.baseDomain)
		dl.publish("info", fmt.Sprintf("Workload running at %s (internal port %d)", appURL, inst.Port))
		// Persist the tail of the log before publishing the terminal status so
		// readers that observe "running" also observe every line.
		_ = dl.batcher.Flush()
		previous, _ := s.store.ActivateDeployment(dep.ID, inst.Port, appURL)
		lock.Unlock()
		s.broadcaster.CloseDeployment(dep.ID, controlplane.StatusRunning)

		if previous != "" {
			if prev, err := s.store.GetDeployment(proj.TenantID, previous); err == nil {
				removeDeploymentArtifact(prev.ArtifactPath, prev.ID)
			}
		}
	}()

	return dep, nil
}

// startWorkload starts binaryPath for proj with the supervisor's isolation,
// waits for its health probe, and only then routes the project's hosts to it.
// Deploy and restore share it, so a restored workload runs exactly like a
// freshly deployed one.
func (s *Server) startWorkload(ctx context.Context, proj *controlplane.Project, depID, binaryPath string, logWriter io.Writer, labels map[string]string) (*supervisor.Instance, error) {
	return s.supervisor.Swap(ctx, supervisor.StartOptions{
		Labels:       labels,
		ID:           depID,
		ProjectID:    proj.ID,
		BinaryPath:   binaryPath,
		Env:          proj.Env,
		AutoRestart:  true,
		ProbeTimeout: 10 * time.Second,
		DrainTimeout: 15 * time.Second,
		LogWriter:    logWriter,
	}, func(newPort int) error {
		// Routes are owned by the project, so a project of another tenant
		// with the same slug (possible in databases created before slugs
		// were globally unique) cannot overwrite them.
		return s.router.RegisterOwned(proj.ID, newPort, s.projectHosts(proj)...)
	})
}

func (s *Server) projectHosts(proj *controlplane.Project) []string {
	hosts := []string{fmt.Sprintf("%s.%s", proj.Slug, s.baseDomain)}
	if proj.CustomDomain != "" {
		hosts = append(hosts, proj.CustomDomain)
	}
	return hosts
}

// projectLock serialises workload swaps for one project.
func (s *Server) projectLock(projectID string) *sync.Mutex {
	l, _ := s.projectLocks.LoadOrStore(projectID, &sync.Mutex{})
	return l.(*sync.Mutex)
}

// deployLog persists and broadcasts the log of one deployment.
type deployLog struct {
	s       *Server
	depID   string
	batcher *controlplane.LogBatcher
}

func (s *Server) newDeployLog(depID string) *deployLog {
	// Persist log lines in chunks to avoid one SQL transaction per line.
	return &deployLog{s: s, depID: depID, batcher: controlplane.NewLogBatcher(s.store, depID)}
}

func (l *deployLog) publish(level, msg string) {
	_ = l.batcher.Write(msg)
	l.s.broadcaster.Publish(controlplane.LogEntry{
		DeploymentID: l.depID,
		Timestamp:    time.Now().UTC(),
		Level:        level,
		Message:      msg,
	})
}

// fail logs msg, records reason, and ends the deployment's log stream.
func (l *deployLog) fail(reason, msg string) {
	l.publish("error", msg)
	_ = l.batcher.Flush()
	_ = l.s.store.FailDeployment(l.depID, reason)
	l.s.broadcaster.CloseDeployment(l.depID, controlplane.StatusFailed)
}

func (l *deployLog) close() { _ = l.batcher.Close() }

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	depID := r.PathValue("id")
	if depID == "" {
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) >= 5 {
			depID = parts[4]
		}
	}
	if depID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid deployment id"})
		return
	}
	tenantID := r.URL.Query().Get("tenant_id")
	sess := middleware.SessionFromContext(r.Context())
	if sess != nil {
		if tenantID == "" {
			tenantID = sess.TenantID
		} else if tenantID != sess.TenantID && !s.evaluator.HasPermission(sess.Roles, "*", "*") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: tenant mismatch"})
			return
		}
	}

	dep, err := s.store.GetDeployment(tenantID, depID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, dep)
}

func (s *Server) handleStreamDeploymentLogs(w http.ResponseWriter, r *http.Request) {
	depID := r.PathValue("id")
	if depID == "" {
		parts := strings.Split(r.URL.Path, "/")
		for i, part := range parts {
			if part == "deployments" && i+1 < len(parts) {
				depID = parts[i+1]
				break
			}
		}
	}
	if depID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing deployment id"})
		return
	}

	tenantID := r.URL.Query().Get("tenant_id")
	sess := middleware.SessionFromContext(r.Context())
	if sess != nil {
		if tenantID == "" {
			tenantID = sess.TenantID
		} else if tenantID != sess.TenantID && !s.evaluator.HasPermission(sess.Roles, "*", "*") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: tenant mismatch"})
			return
		}
	}

	dep, err := s.store.GetDeployment(tenantID, depID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	accept := r.Header.Get("Accept")
	isSSE := strings.Contains(accept, "text/event-stream") || r.URL.Query().Get("stream") == "true"

	if !isSSE {
		limit := parseQueryInt(r.URL.Query().Get("limit"), controlplane.DefaultDeploymentLogsLimit)
		offset := parseQueryInt(r.URL.Query().Get("offset"), 0)
		afterID := parseQueryInt64(r.URL.Query().Get("after_id"), 0)

		res, err := s.store.GetDeploymentLogs(tenantID, depID, controlplane.LogQueryOptions{
			Limit:   limit,
			Offset:  offset,
			AfterID: afterID,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"deployment_id": depID,
			"status":        dep.Status,
			"total":         res.Total,
			"limit":         res.Limit,
			"offset":        res.Offset,
			"has_more":      res.HasMore,
			"logs":          res.Logs,
			"records":       res.Records,
		})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming not supported"})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// The server-wide WriteTimeout would end the stream after a fixed time.
	// Instead, give every event its own write deadline: a live stream can
	// run as long as the deployment, while a stalled client still times out.
	rc := http.NewResponseController(w)
	sendEvent := func(entry controlplane.LogEntry) {
		_ = rc.SetWriteDeadline(time.Now().Add(SSEWriteTimeout))
		data, _ := json.Marshal(entry)
		fmt.Fprintf(w, "data: %s\n\n", data)
	}

	// 1. Replay historical logs
	for _, line := range dep.Logs {
		sendEvent(controlplane.LogEntry{
			DeploymentID: depID,
			Timestamp:    dep.StartedAt,
			Level:        "info",
			Message:      line,
		})
	}
	flusher.Flush()

	// 2. If deployment has concluded, send final event and return
	if dep.Status == controlplane.StatusRunning || dep.Status == controlplane.StatusFailed {
		sendEvent(controlplane.LogEntry{
			DeploymentID: depID,
			Timestamp:    time.Now().UTC(),
			Level:        "info",
			Message:      "Deployment finished: " + string(dep.Status),
			Final:        true,
		})
		flusher.Flush()
		return
	}

	// 3. Otherwise subscribe to live stream
	ch := s.broadcaster.Subscribe(depID)
	defer s.broadcaster.Unsubscribe(depID, ch)

	for {
		select {
		case <-r.Context().Done():
			return
		case entry, ok := <-ch:
			if !ok {
				return
			}
			sendEvent(entry)
			flusher.Flush()
			if entry.Final {
				return
			}
		}
	}
}

func parseQueryInt(s string, def int) int {
	if s == "" {
		return def
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return v
}

func parseQueryInt64(s string, def int64) int64 {
	if s == "" {
		return def
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return def
	}
	return v
}

func (s *Server) handleDelegatedLogin(w http.ResponseWriter, r *http.Request) {
	returnTo := r.URL.Query().Get("return_to")
	if returnTo == "" {
		scheme := "https"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" && (r.Host == "localhost" || strings.HasPrefix(r.Host, "127.0.0.1")) {
			scheme = "http"
		}
		returnTo = fmt.Sprintf("%s://%s/console", scheme, r.Host)
	}
	http.Redirect(w, r, s.authClient.LoginURL(returnTo), http.StatusFound)
}

func (s *Server) handleDelegatedRegister(w http.ResponseWriter, r *http.Request) {
	returnTo := r.URL.Query().Get("return_to")
	if returnTo == "" {
		scheme := "https"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" && (r.Host == "localhost" || strings.HasPrefix(r.Host, "127.0.0.1")) {
			scheme = "http"
		}
		returnTo = fmt.Sprintf("%s://%s/console", scheme, r.Host)
	}
	http.Redirect(w, r, s.authClient.RegisterURL(returnTo), http.StatusFound)
}

func (s *Server) handleCloudLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "krewire_session",
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" && (r.Host == "localhost" || strings.HasPrefix(r.Host, "127.0.0.1")) {
		scheme = "http"
	}
	returnTo := fmt.Sprintf("%s://%s/", scheme, r.Host)
	if s.authClient != nil {
		http.Redirect(w, r, s.authClient.LogoutURL(returnTo), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}
