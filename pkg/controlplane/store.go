package controlplane

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// Store defines the contract for controlplane state persistence.
type Store interface {
	CreateTenant(name, plan string) *Tenant
	GetTenant(id string) (*Tenant, error)
	// GetOrCreateTenantByExternalID returns the tenant linked to externalID,
	// creating it with name and plan on first use. It is atomic: concurrent
	// calls with the same externalID return the same tenant.
	GetOrCreateTenantByExternalID(externalID, name, plan string) (*Tenant, error)
	CreateProject(tenantID, name, slug, kind string, env map[string]string) (*Project, error)
	GetProject(tenantID, projectID string) (*Project, error)
	GetProjectBySlug(slug string) (*Project, error)
	ListProjects(tenantID string) []*Project
	CreateDeployment(tenantID, projectID, commitSHA string) (*Deployment, error)
	UpdateDeploymentStatus(depID string, status DeploymentStatus, port int, url string, exitCode int) error
	AppendDeploymentLog(depID, line string) error
	AppendDeploymentLogs(depID string, lines []string) error
	GetDeployment(tenantID, depID string) (*Deployment, error)
	GetDeploymentLogs(tenantID, depID string, opts LogQueryOptions) (*LogQueryResult, error)
	Close() error
}

// DefaultDeploymentLogsLimit defines the default maximum log entries returned if unspecified.
const DefaultDeploymentLogsLimit = 500

// MaxDeploymentLogsLimit defines the ceiling for log entries in a single query.
const MaxDeploymentLogsLimit = 10000

// LogQueryOptions configures pagination and filtering for deployment log retrieval.
type LogQueryOptions struct {
	Limit   int   // Maximum entries to return (0 = default DefaultDeploymentLogsLimit, capped at MaxDeploymentLogsLimit)
	Offset  int   // Number of entries to skip
	AfterID int64 // Return records with ID > AfterID (for streaming/polling)
}

// LogRecord represents a stored deployment log line with metadata.
type LogRecord struct {
	ID        int64     `json:"id"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

// LogQueryResult represents the paginated result of deployment log retrieval.
type LogQueryResult struct {
	DeploymentID string      `json:"deployment_id"`
	Logs         []string    `json:"logs"`
	Records      []LogRecord `json:"records"`
	Total        int64       `json:"total"`
	Limit        int         `json:"limit"`
	Offset       int         `json:"offset"`
	HasMore      bool        `json:"has_more"`
}

// MemoryStore manages in-memory controlplane state with strict tenant isolation.
type MemoryStore struct {
	mu          sync.RWMutex
	tenants     map[string]*Tenant
	projects    map[string]*Project
	deployments map[string]*Deployment
}

// NewMemoryStore initializes an in-memory controlplane state store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		tenants:     make(map[string]*Tenant),
		projects:    make(map[string]*Project),
		deployments: make(map[string]*Deployment),
	}
}

// NewStore initializes a controlplane state store (alias to NewMemoryStore for backwards compatibility).
func NewStore() *MemoryStore {
	return NewMemoryStore()
}

func generateID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// CreateTenant registers a new tenant account with default resource limits.
func (s *MemoryStore) CreateTenant(name, plan string) *Tenant {
	s.mu.Lock()
	defer s.mu.Unlock()

	tenant := newTenant(name, plan)
	tenant.WebhookSecret = generateID("whsec")
	s.tenants[tenant.ID] = tenant
	return tenant
}

// ErrInvalidExternalID is returned for an empty external tenant ID.
var ErrInvalidExternalID = errors.New("external tenant id must not be empty")

// newTenant builds a tenant record with the plan's default limits.
func newTenant(name, plan string) *Tenant {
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
	return tenant
}

// GetOrCreateTenantByExternalID returns or creates the tenant linked to externalID.
func (s *MemoryStore) GetOrCreateTenantByExternalID(externalID, name, plan string) (*Tenant, error) {
	if externalID == "" {
		return nil, ErrInvalidExternalID
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, t := range s.tenants {
		if t.ExternalID == externalID {
			return t, nil
		}
	}
	tenant := newTenant(name, plan)
	tenant.ExternalID = externalID
	tenant.WebhookSecret = generateID("whsec")
	s.tenants[tenant.ID] = tenant
	return tenant, nil
}

// GetTenant retrieves a tenant by ID.
func (s *MemoryStore) GetTenant(id string) (*Tenant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	t, ok := s.tenants[id]
	if !ok {
		return nil, ErrTenantNotFound
	}
	return t, nil
}

// CreateProject registers a project under a tenant, checking quota constraints.
func (s *MemoryStore) CreateProject(tenantID, name, slug, kind string, env map[string]string) (*Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tenant, ok := s.tenants[tenantID]
	if !ok {
		return nil, ErrTenantNotFound
	}

	// Count existing projects for tenant; slugs are unique across tenants
	// because they name the workload host.
	count := 0
	slugTaken := false
	for _, p := range s.projects {
		if p.TenantID == tenantID {
			if p.Slug == slug {
				return nil, ErrDuplicateSlug
			}
			count++
		} else if p.Slug == slug {
			slugTaken = true
		}
	}
	if slugTaken {
		return nil, ErrSlugTaken
	}

	if count >= tenant.MaxProjects {
		return nil, ErrQuotaExceeded
	}

	if env == nil {
		env = make(map[string]string)
	}

	proj := &Project{
		ID:            generateID("prj"),
		TenantID:      tenantID,
		Name:          name,
		Slug:          slug,
		Kind:          kind,
		Env:           env,
		WebhookSecret: generateID("whsec"),
		CreatedAt:     time.Now().UTC(),
		UpdatedAt:     time.Now().UTC(),
	}

	s.projects[proj.ID] = proj
	return proj, nil
}

// GetProject retrieves a project by ID with tenant validation.
func (s *MemoryStore) GetProject(tenantID, projectID string) (*Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.projects[projectID]
	if !ok || p.TenantID != tenantID {
		return nil, ErrProjectNotFound
	}
	return p, nil
}

// GetProjectBySlug finds a project by slug across tenants or for router resolution.
func (s *MemoryStore) GetProjectBySlug(slug string) (*Project, error) {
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
func (s *MemoryStore) ListProjects(tenantID string) []*Project {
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
func (s *MemoryStore) CreateDeployment(tenantID, projectID, commitSHA string) (*Deployment, error) {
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
func (s *MemoryStore) UpdateDeploymentStatus(depID string, status DeploymentStatus, port int, url string, exitCode int) error {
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

// AppendDeploymentLog adds a single log entry to a deployment.
func (s *MemoryStore) AppendDeploymentLog(depID, line string) error {
	return s.AppendDeploymentLogs(depID, []string{line})
}

// AppendDeploymentLogs adds a batch of log entries to a deployment atomically.
func (s *MemoryStore) AppendDeploymentLogs(depID string, lines []string) error {
	if len(lines) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	dep, ok := s.deployments[depID]
	if !ok {
		return ErrDeploymentNotFound
	}

	dep.Logs = append(dep.Logs, lines...)
	return nil
}

// GetDeployment returns a deployment by ID.
func (s *MemoryStore) GetDeployment(tenantID, depID string) (*Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dep, ok := s.deployments[depID]
	if !ok || dep.TenantID != tenantID {
		return nil, ErrDeploymentNotFound
	}
	return dep, nil
}

// GetDeploymentLogs retrieves deployment logs with pagination, after_id filtering, and count metadata.
func (s *MemoryStore) GetDeploymentLogs(tenantID, depID string, opts LogQueryOptions) (*LogQueryResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dep, ok := s.deployments[depID]
	if !ok || (tenantID != "" && dep.TenantID != tenantID) {
		return nil, ErrDeploymentNotFound
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultDeploymentLogsLimit
	} else if limit > MaxDeploymentLogsLimit {
		limit = MaxDeploymentLogsLimit
	}

	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	total := int64(len(dep.Logs))
	var selectedLogs []string
	var records []LogRecord

	if opts.AfterID > 0 {
		startIdx := int(opts.AfterID)
		if startIdx < 0 {
			startIdx = 0
		}
		for i := startIdx; i < len(dep.Logs) && len(records) < limit; i++ {
			recID := int64(i + 1)
			selectedLogs = append(selectedLogs, dep.Logs[i])
			records = append(records, LogRecord{
				ID:        recID,
				Message:   dep.Logs[i],
				Timestamp: dep.StartedAt,
			})
		}
	} else {
		endIdx := offset + limit
		if endIdx > len(dep.Logs) {
			endIdx = len(dep.Logs)
		}
		if offset < len(dep.Logs) {
			for i := offset; i < endIdx; i++ {
				recID := int64(i + 1)
				selectedLogs = append(selectedLogs, dep.Logs[i])
				records = append(records, LogRecord{
					ID:        recID,
					Message:   dep.Logs[i],
					Timestamp: dep.StartedAt,
				})
			}
		}
	}

	hasMore := false
	if opts.AfterID > 0 {
		hasMore = (len(records) == limit && int(opts.AfterID)+len(records) < len(dep.Logs))
	} else {
		hasMore = int64(offset+len(records)) < total
	}

	if selectedLogs == nil {
		selectedLogs = make([]string, 0)
	}
	if records == nil {
		records = make([]LogRecord, 0)
	}

	return &LogQueryResult{
		DeploymentID: depID,
		Logs:         selectedLogs,
		Records:      records,
		Total:        total,
		Limit:        limit,
		Offset:       offset,
		HasMore:      hasMore,
	}, nil
}

// Close releases any allocated resources (no-op for MemoryStore).
func (s *MemoryStore) Close() error {
	return nil
}

var _ Store = (*MemoryStore)(nil)
