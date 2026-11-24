package billing

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrProjectLimitExceeded = errors.New("project limit exceeded for current plan")
	ErrBandwidthExceeded    = errors.New("bandwidth quota exceeded for current cycle")
)

// PlanTier describes the subscription tier.
type PlanTier string

const (
	PlanFree       PlanTier = "free"
	PlanPro        PlanTier = "pro"
	PlanTeam       PlanTier = "team"
	PlanEnterprise PlanTier = "enterprise"
)

// QuotaLimits defines the hard limits for a plan tier.
type QuotaLimits struct {
	MaxProjects    int
	MaxMemoryMB    int64
	MaxBandwidthGB int64
	BuildMinutes   int
}

// DefaultLimits maps plan tiers to their canonical limits.
var DefaultLimits = map[PlanTier]QuotaLimits{
	PlanFree: {
		MaxProjects:    5,
		MaxMemoryMB:    512,
		MaxBandwidthGB: 100,
		BuildMinutes:   300,
	},
	PlanPro: {
		MaxProjects:    25,
		MaxMemoryMB:    2048,
		MaxBandwidthGB: 500,
		BuildMinutes:   1500,
	},
	PlanTeam: {
		MaxProjects:    100,
		MaxMemoryMB:    8192,
		MaxBandwidthGB: 2000,
		BuildMinutes:   5000,
	},
	PlanEnterprise: {
		MaxProjects:    1000,
		MaxMemoryMB:    65536,
		MaxBandwidthGB: 50000,
		BuildMinutes:   50000,
	},
}

// TenantUsage tracks consumed resources during the billing cycle.
type TenantUsage struct {
	TenantID        string    `json:"tenant_id"`
	Plan            PlanTier  `json:"plan"`
	ActiveProjects  int       `json:"active_projects"`
	UsedBandwidthGB int64     `json:"used_bandwidth_gb"`
	UsedBuildMins   int       `json:"used_build_mins"`
	CycleStart      time.Time `json:"cycle_start"`
}

// Meter manages usage tracking and quota checks.
type Meter struct {
	mu     sync.RWMutex
	usages map[string]*TenantUsage
}

// NewMeter creates a billing usage meter.
func NewMeter() *Meter {
	return &Meter{
		usages: make(map[string]*TenantUsage),
	}
}

// GetOrCreateUsage retrieves or registers tenant usage.
func (m *Meter) GetOrCreateUsage(tenantID string, plan PlanTier) *TenantUsage {
	m.mu.Lock()
	defer m.mu.Unlock()

	u, ok := m.usages[tenantID]
	if !ok {
		u = &TenantUsage{
			TenantID:   tenantID,
			Plan:       plan,
			CycleStart: time.Now().UTC(),
		}
		m.usages[tenantID] = u
	}
	return u
}

// CheckCanCreateProject asserts if a new project can be created under quota.
func (m *Meter) CheckCanCreateProject(tenantID string, plan PlanTier, currentProjects int) error {
	limits, ok := DefaultLimits[plan]
	if !ok {
		limits = DefaultLimits[PlanFree]
	}

	if currentProjects >= limits.MaxProjects {
		return ErrProjectLimitExceeded
	}
	return nil
}

// RecordBandwidth adds consumed bandwidth in gigabytes.
func (m *Meter) RecordBandwidth(tenantID string, gb int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	u, ok := m.usages[tenantID]
	if !ok {
		return nil
	}

	u.UsedBandwidthGB += gb
	limits := DefaultLimits[u.Plan]
	if u.UsedBandwidthGB > limits.MaxBandwidthGB {
		return ErrBandwidthExceeded
	}
	return nil
}
