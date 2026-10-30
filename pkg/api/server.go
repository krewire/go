package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/krewire/auth/pkg/identity"
	"github.com/krewire/auth/pkg/middleware"
	"github.com/krewire/auth/pkg/rbac"
	"github.com/krewire/cloud/pkg/billing"
	"github.com/krewire/cloud/pkg/controlplane"
	"github.com/krewire/cloud/pkg/gateway"
	"github.com/krewire/cloud/pkg/runner"
	"github.com/krewire/cloud/pkg/supervisor"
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
	evaluator    *rbac.Evaluator
	devAuth      bool
	devTenantID  string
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
	Evaluator    *rbac.Evaluator
	DevAuth      bool
}

// NewServer initializes the API server.
func NewServer(cfg Config) *Server {
	if cfg.BaseDomain == "" {
		cfg.BaseDomain = "krewire.dev"
	}
	if cfg.Evaluator == nil {
		cfg.Evaluator = rbac.NewEvaluator()
	}
	devAuth := cfg.DevAuth || os.Getenv("CLOUD_DEV_AUTH") == "true"
	var devTenantID string
	if devAuth && cfg.Store != nil {
		devTenant := cfg.Store.CreateTenant("Development Tenant", "pro")
		devTenantID = devTenant.ID
	}
	return &Server{
		store:        cfg.Store,
		builder:      cfg.Builder,
		supervisor:   cfg.Supervisor,
		router:       cfg.Router,
		meter:        cfg.Meter,
		baseDomain:   cfg.BaseDomain,
		sessionStore: cfg.SessionStore,
		tokenService: cfg.TokenService,
		evaluator:    cfg.Evaluator,
		devAuth:      devAuth,
		devTenantID:  devTenantID,
	}
}

// Handler returns the HTTP handler multiplexer for the API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.Handle("POST /api/v1/tenants", s.wrapAuth("", "", s.handleCreateTenant))
	mux.Handle("POST /api/v1/projects", s.wrapAuth("create", "apps", s.handleCreateProject))
	mux.Handle("GET /api/v1/projects", s.wrapAuth("read", "apps", s.handleListProjects))
	mux.Handle("POST /api/v1/deploy", s.wrapAuth("deploy", "apps", s.handleDeploy))
	mux.Handle("GET /api/v1/deployments/", s.wrapAuth("read", "apps", s.handleGetDeployment))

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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if req.Plan == "" {
		req.Plan = "free"
	}

	t := s.store.CreateTenant(req.Name, req.Plan)
	writeJSON(w, http.StatusCreated, t)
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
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

	proj, err := s.store.CreateProject(req.TenantID, req.Name, req.Slug, req.Kind, req.Env)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, proj)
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
}

func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request) {
	var req deployReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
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

	proj, err := s.store.GetProject(req.TenantID, req.ProjectID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	dep, err := s.store.CreateDeployment(req.TenantID, req.ProjectID, req.CommitSHA)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	// Execute build and deployment in background or synchronously
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		_ = s.store.UpdateDeploymentStatus(dep.ID, controlplane.StatusBuilding, 0, "", 0)
		_ = s.store.AppendDeploymentLog(dep.ID, fmt.Sprintf("Building workload for %s...", proj.Slug))

		buildRes, err := s.builder.Build(ctx, runner.BuildOptions{
			SourceDir:  req.SourceDir,
			BinaryName: proj.Slug,
			Env:        proj.Env,
		})

		if err != nil || !buildRes.Success {
			errMsg := "build failed"
			if err != nil {
				errMsg = err.Error()
			} else if buildRes != nil {
				errMsg = buildRes.ErrorMessage
			}
			_ = s.store.AppendDeploymentLog(dep.ID, errMsg)
			_ = s.store.UpdateDeploymentStatus(dep.ID, controlplane.StatusFailed, 0, "", 1)
			return
		}

		_ = s.store.AppendDeploymentLog(dep.ID, fmt.Sprintf("Build completed in %v. Starting process...", buildRes.Duration))

		inst, err := s.supervisor.Swap(ctx, supervisor.StartOptions{
			ID:           dep.ID,
			ProjectID:    proj.ID,
			BinaryPath:   buildRes.BinaryPath,
			Env:          proj.Env,
			AutoRestart:  true,
			ProbeTimeout: 10 * time.Second,
			DrainTimeout: 15 * time.Second,
		}, func(newPort int) error {
			s.router.Register(fmt.Sprintf("%s.%s", proj.Slug, s.baseDomain), newPort)
			if proj.CustomDomain != "" {
				s.router.Register(proj.CustomDomain, newPort)
			}
			return nil
		})
		if err != nil {
			_ = s.store.AppendDeploymentLog(dep.ID, fmt.Sprintf("Failed to launch supervisor instance: %v", err))
			_ = s.store.UpdateDeploymentStatus(dep.ID, controlplane.StatusFailed, 0, "", 1)
			return
		}

		appURL := fmt.Sprintf("https://%s.%s", proj.Slug, s.baseDomain)
		_ = s.store.UpdateDeploymentStatus(dep.ID, controlplane.StatusRunning, inst.Port, appURL, 0)
		_ = s.store.AppendDeploymentLog(dep.ID, fmt.Sprintf("Workload running at %s (internal port %d)", appURL, inst.Port))
	}()

	writeJSON(w, http.StatusAccepted, dep)
}

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 5 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid deployment id"})
		return
	}
	depID := parts[4]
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
