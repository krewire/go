package controlplane

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Store manages in-memory controlplane state with strict tenant isolation.
type Store struct {
	mu          sync.RWMutex
	tenants     map[string]*Tenant
	projects    map[string]*Project
	deployments map[string]*Deployment
}

// NewStore initializes a controlplane state store.
func NewStore() *Store {
	return &Store{
		tenants:     make(map[string]*Tenant),
		projects:    make(map[string]*Project),
		deployments: make(map[string]*Deployment),
	}
}

func generateID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// CreateTenant registers a new tenant account with default resource limits.
func (s *Store) CreateTenant(name, plan string) *Tenant {
	s.mu.Lock()
	defer s.mu.Unlock()

	tenant := &Tenant{
		ID:             generateID("ten"),
		Name:           name,
		Plan:           plan,
		MaxProjects:    5,
		MemoryLimitMB:  512,
		MaxBandwidthGB: 100,
		CreatedAt:      time.Now().UTC(),
	}

	if plan == "pro" {
		tenant.MaxProjects = 25
		tenant.MemoryLimitMB = 2048
		tenant.MaxBandwidthGB = 500
	} else if plan == "enterprise" {
		tenant.MaxProjects = 500
		tenant.MemoryLimitMB = 32768
		tenant.MaxBandwidthGB = 5000
	}

	s.tenants[tenant.ID] = tenant
	return tenant
}

// GetTenant retrieves a tenant by ID.
func (s *Store) GetTenant(id string) (*Tenant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	t, ok := s.tenants[id]
	if !ok {
		return nil, ErrTenantNotFound
	}
	return t, nil
}

// CreateProject registers a project under a tenant, checking quota constraints.
func (s *Store) CreateProject(tenantID, name, slug, kind string, env map[string]string) (*Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tenant, ok := s.tenants[tenantID]
	if !ok {
		return nil, ErrTenantNotFound
	}

	// Count existing projects for tenant
	count := 0
	for _, p := range s.projects {
		if p.TenantID == tenantID {
			if p.Slug == slug {
				return nil, ErrDuplicateSlug
			}
			count++
		}
	}

	if count >= tenant.MaxProjects {
		return nil, ErrQuotaExceeded
	}

	if env == nil {
		env = make(map[string]string)
	}

	proj := &Project{
		ID:        generateID("prj"),
		TenantID:  tenantID,
		Name:      name,
		Slug:      slug,
		Kind:      kind,
		Env:       env,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	s.projects[proj.ID] = proj
	return proj, nil
}

// GetProject retrieves a project by ID with tenant validation.
func (s *Store) GetProject(tenantID, projectID string) (*Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.projects[projectID]
	if !ok || p.TenantID != tenantID {
		return nil, ErrProjectNotFound
	}
	return p, nil
}

// GetProjectBySlug finds a project by slug across tenants or for router resolution.
func (s *Store) GetProjectBySlug(slug string) (*Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, p := range s.projects {
		if p.Slug == slug {
			return p, nil
		}
	}
	return nil, ErrProjectNotFound
}

// ListProjects returns all projects belonging to a tenant.
func (s *Store) ListProjects(tenantID string) []*Project {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var list []*Project
	for _, p := range s.projects {
		if p.TenantID == tenantID {
			list = append(list, p)
		}
	}
	return list
}

// CreateDeployment registers a new deployment attempt.
func (s *Store) CreateDeployment(tenantID, projectID, commitSHA string) (*Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.projects[projectID]
	if !ok || p.TenantID != tenantID {
		return nil, ErrProjectNotFound
	}

	dep := &Deployment{
		ID:        generateID("dep"),
		ProjectID: projectID,
		TenantID:  tenantID,
		CommitSHA: commitSHA,
		Status:    StatusQueued,
		StartedAt: time.Now().UTC(),
		Logs:      make([]string, 0),
	}

	s.deployments[dep.ID] = dep
	return dep, nil
}

// UpdateDeploymentStatus updates status and records completion if finished.
func (s *Store) UpdateDeploymentStatus(depID string, status DeploymentStatus, port int, url string, exitCode int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	dep, ok := s.deployments[depID]
	if !ok {
		return ErrDeploymentNotFound
	}

	dep.Status = status
	if port > 0 {
		dep.Port = port
	}
	if url != "" {
		dep.URL = url
	}
	dep.ExitCode = exitCode

	if status == StatusRunning || status == StatusFailed || status == StatusStopped {
		now := time.Now().UTC()
		dep.FinishedAt = &now
	}

	// If running, update project active port
	if status == StatusRunning && port > 0 {
		if p, ok := s.projects[dep.ProjectID]; ok {
			p.ActivePort = port
			p.UpdatedAt = time.Now().UTC()
		}
	}

	return nil
}

// AppendDeploymentLog adds log entries to a deployment.
func (s *Store) AppendDeploymentLog(depID, line string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	dep, ok := s.deployments[depID]
	if !ok {
		return ErrDeploymentNotFound
	}

	dep.Logs = append(dep.Logs, line)
	return nil
}

// GetDeployment returns a deployment by ID.
func (s *Store) GetDeployment(tenantID, depID string) (*Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dep, ok := s.deployments[depID]
	if !ok || dep.TenantID != tenantID {
		return nil, ErrDeploymentNotFound
	}
	return dep, nil
}
