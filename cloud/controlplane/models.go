package controlplane

import (
	"errors"
	"time"
)

var (
	ErrProjectNotFound    = errors.New("project not found")
	ErrDeploymentNotFound = errors.New("deployment not found")
	ErrTenantNotFound     = errors.New("tenant not found")
	ErrDuplicateSlug      = errors.New("project slug already exists for tenant")
	// ErrSlugTaken means another tenant already uses the slug. Slugs name the
	// workload host <slug>.<CLOUD_DOMAIN>, so they must be unique across tenants.
	ErrSlugTaken     = errors.New("project slug is already in use")
	ErrQuotaExceeded = errors.New("tenant resource quota exceeded")
	// ErrUntrustedTenantDeploymentRejected is returned when an untrusted tenant
	// attempts to deploy in host process mode without container sandbox isolation.
	ErrUntrustedTenantDeploymentRejected = errors.New("untrusted tenant workloads cannot run in host process mode; deployment rejected")
)

// DeploymentStatus represents the current state of a deployment execution.
type DeploymentStatus string

const (
	StatusQueued   DeploymentStatus = "queued"
	StatusBuilding DeploymentStatus = "building"
	StatusRunning  DeploymentStatus = "running"
	StatusFailed   DeploymentStatus = "failed"
	StatusStopped  DeploymentStatus = "stopped"
)

// DesiredState is what the operator wants a project's workload to be doing.
// It survives restarts: on startup the server restores every project whose
// desired state is DesiredRunning (see Store.ListRestoreTargets).
type DesiredState string

const (
	// DesiredUnset means the project has never had a successful deployment.
	DesiredUnset DesiredState = ""
	// DesiredRunning means the project's active deployment should be serving.
	DesiredRunning DesiredState = "running"
	// DesiredStopped means the workload should not run. No API sets it yet.
	DesiredStopped DesiredState = "stopped"
)

// Tenant represents an isolated account or organization running workloads on Krewire Cloud.
type Tenant struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Plan           string    `json:"plan"` // free, pro, team, enterprise
	MaxProjects    int       `json:"max_projects"`
	MemoryLimitMB  int64     `json:"memory_limit_mb"`
	MaxBandwidthGB int64     `json:"max_bandwidth_gb"`
	WebhookSecret  string    `json:"webhook_secret,omitempty"`
	CreatedAt      time.Time `json:"created_at"`

	// ExternalID links the tenant to an identity outside Cloud, such as a
	// Krewire Auth tenant ("auth:tenant:<id>"). It is unique when set.
	ExternalID string `json:"external_id,omitempty"`

	// IsTrusted indicates whether the tenant is permitted to run workloads in
	// host process mode on shared infrastructure. Untrusted tenants require
	// container sandbox isolation (ref cloud#26).
	IsTrusted bool `json:"is_trusted"`
}

// Project represents an application or service managed by Krewire Cloud.
type Project struct {
	ID            string            `json:"id"`
	TenantID      string            `json:"tenant_id"`
	Name          string            `json:"name"`
	Slug          string            `json:"slug"`
	Kind          string            `json:"kind"` // app, site, book, service, worker
	GitRepo       string            `json:"git_repo,omitempty"`
	GitBranch     string            `json:"git_branch,omitempty"`
	WebhookSecret string            `json:"webhook_secret,omitempty"`
	BuildCmd      string            `json:"build_cmd,omitempty"`
	RunCmd        string            `json:"run_cmd,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	CustomDomain  string            `json:"custom_domain,omitempty"`
	ActivePort    int               `json:"active_port,omitempty"`
	// ActiveDeploymentID is the last deployment that reached running and
	// owns the project's route. Restore relaunches this deployment.
	ActiveDeploymentID string       `json:"active_deployment_id,omitempty"`
	DesiredState       DesiredState `json:"desired_state,omitempty"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
}

// Deployment records an individual build and run attempt for a Project.
type Deployment struct {
	ID         string           `json:"id"`
	ProjectID  string           `json:"project_id"`
	TenantID   string           `json:"tenant_id"`
	CommitSHA  string           `json:"commit_sha,omitempty"`
	Status     DeploymentStatus `json:"status"`
	Port       int              `json:"port,omitempty"`
	URL        string           `json:"url,omitempty"`
	Logs       []string         `json:"logs,omitempty"`
	ExitCode   int              `json:"exit_code"`
	StartedAt  time.Time        `json:"started_at"`
	FinishedAt *time.Time       `json:"finished_at,omitempty"`

	// ArtifactPath is the absolute path of the built binary. It is a server
	// path, so it is not exposed over the API.
	ArtifactPath string `json:"-"`
	// ArtifactSHA256 is the hex SHA-256 of the binary at build time. Restore
	// refuses to run an artifact whose digest no longer matches.
	ArtifactSHA256 string `json:"artifact_sha256,omitempty"`
	// FailureReason explains why the deployment failed, when it did.
	FailureReason string `json:"failure_reason,omitempty"`
	// Provenance records who initiated the launch and under which
	// isolation policy it was admitted.
	Provenance *LaunchProvenance `json:"provenance,omitempty"`
}

// RestoreTarget is a project whose desired state is running together with
// the deployment that should serve it.
type RestoreTarget struct {
	Project    Project
	Deployment Deployment
}
