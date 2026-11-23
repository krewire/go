package supervisor

import (
	"fmt"
	"strings"
)

// SandboxPolicy configures the Linux namespace sandbox used in
// strict_enforced mode. Every limit is enforced by the kernel (cgroup v2 or
// a size-limited tmpfs) and reported by Supervisor.Usage.
type SandboxPolicy struct {
	// MemoryMB is the cgroup memory.max of each workload, in MiB. Swap is
	// disabled (memory.swap.max=0) when the host supports swap accounting.
	MemoryMB uint64
	// CPUPercent is the cgroup cpu.max quota: 100 is one full CPU.
	CPUPercent uint64
	// PIDs is the cgroup pids.max: processes plus threads in the sandbox.
	PIDs uint64
	// TmpMB is the size of the only writable filesystem, /tmp (a tmpfs, so
	// it is also charged to MemoryMB).
	TmpMB uint64
	// EgressAllow lists the destinations the workload may reach through the
	// egress proxy. Empty means no network egress at all: the sandbox has
	// its own network namespace with only a loopback interface.
	EgressAllow []EgressRule
	// CgroupRoot is a delegated cgroup v2 directory under which a cgroup per
	// workload is created. Empty means the server's own cgroup, which the
	// server then splits into "server" and "workloads" children.
	CgroupRoot string
	// StateDir holds per-workload control sockets. Empty means
	// os.TempDir()/krewire-sandbox-<server uid>.
	StateDir string
}

// Default sandbox limits, used when strict_enforced is set without explicit
// CLOUD_SANDBOX_* limits.
const (
	DefaultSandboxMemoryMB   = 512
	DefaultSandboxCPUPercent = 100
	DefaultSandboxPIDs       = 256
	DefaultSandboxTmpMB      = 64
)

// DefaultSandboxPolicy returns the default limits with egress denied.
func DefaultSandboxPolicy() SandboxPolicy {
	return SandboxPolicy{
		MemoryMB:   DefaultSandboxMemoryMB,
		CPUPercent: DefaultSandboxCPUPercent,
		PIDs:       DefaultSandboxPIDs,
		TmpMB:      DefaultSandboxTmpMB,
	}
}

// Validate checks that every limit is set. A sandbox without a memory,
// CPU, process or filesystem limit is refused rather than run unbounded.
func (p SandboxPolicy) Validate() error {
	switch {
	case p.MemoryMB < 16:
		return fmt.Errorf("%w: sandbox memory limit must be at least 16 MiB", ErrIsolationUnavailable)
	case p.CPUPercent == 0:
		return fmt.Errorf("%w: sandbox CPU limit must be set", ErrIsolationUnavailable)
	case p.PIDs < 8:
		return fmt.Errorf("%w: sandbox pids limit must be at least 8", ErrIsolationUnavailable)
	case p.TmpMB == 0:
		return fmt.Errorf("%w: sandbox /tmp size must be set", ErrIsolationUnavailable)
	}
	return nil
}

// Environment variables read by SandboxPolicyFromEnv. They are only
// accepted together with CLOUD_ISOLATION_MODE=strict_enforced.
const (
	EnvSandboxMemoryMB    = "CLOUD_SANDBOX_MEMORY_MB"
	EnvSandboxCPUPercent  = "CLOUD_SANDBOX_CPU_PERCENT"
	EnvSandboxPIDs        = "CLOUD_SANDBOX_PIDS"
	EnvSandboxTmpMB       = "CLOUD_SANDBOX_TMP_MB"
	EnvSandboxEgressAllow = "CLOUD_SANDBOX_EGRESS_ALLOW"
	EnvSandboxCgroupRoot  = "CLOUD_SANDBOX_CGROUP_ROOT"
	EnvSandboxStateDir    = "CLOUD_SANDBOX_STATE_DIR"
)

var sandboxEnvKeys = []string{
	EnvSandboxMemoryMB, EnvSandboxCPUPercent, EnvSandboxPIDs, EnvSandboxTmpMB,
	EnvSandboxEgressAllow, EnvSandboxCgroupRoot, EnvSandboxStateDir,
}

// SandboxPolicyFromEnv reads the sandbox policy. It returns nil when no
// CLOUD_SANDBOX_* variable is set; unset limits take their defaults.
func SandboxPolicyFromEnv(getenv func(string) string) (*SandboxPolicy, error) {
	set := false
	for _, k := range sandboxEnvKeys {
		if strings.TrimSpace(getenv(k)) != "" {
			set = true
			break
		}
	}
	if !set {
		return nil, nil
	}
	p := DefaultSandboxPolicy()
	for _, f := range []struct {
		key string
		dst *uint64
	}{
		{EnvSandboxMemoryMB, &p.MemoryMB},
		{EnvSandboxCPUPercent, &p.CPUPercent},
		{EnvSandboxPIDs, &p.PIDs},
		{EnvSandboxTmpMB, &p.TmpMB},
	} {
		v, err := parseUintEnv(getenv, f.key, 64)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(getenv(f.key)) != "" {
			*f.dst = v
		}
	}
	rules, err := ParseEgressRules(getenv(EnvSandboxEgressAllow))
	if err != nil {
		return nil, fmt.Errorf("invalid %s: %w", EnvSandboxEgressAllow, err)
	}
	p.EgressAllow = rules
	p.CgroupRoot = strings.TrimSpace(getenv(EnvSandboxCgroupRoot))
	p.StateDir = strings.TrimSpace(getenv(EnvSandboxStateDir))
	return &p, nil
}

// Usage is a point-in-time view of a workload's resource consumption and of
// the limits applied to it.
type Usage struct {
	Profile Profile `json:"profile"`
	PID     int     `json:"pid,omitempty"`

	// Host process profile: resident memory read from /proc, if available.
	RSSMB int64 `json:"rss_mb,omitempty"`

	// Namespace sandbox profile: cgroup v2 counters and limits.
	MemoryCurrentBytes uint64 `json:"memory_current_bytes,omitempty"`
	MemoryPeakBytes    uint64 `json:"memory_peak_bytes,omitempty"`
	MemoryLimitBytes   uint64 `json:"memory_limit_bytes,omitempty"`
	OOMKills           uint64 `json:"oom_kills"`
	PIDsCurrent        uint64 `json:"pids_current,omitempty"`
	PIDsLimit          uint64 `json:"pids_limit,omitempty"`
	PIDsLimitHits      uint64 `json:"pids_limit_hits"`
	CPUUsageUsec       uint64 `json:"cpu_usage_usec,omitempty"`
	CPUThrottledUsec   uint64 `json:"cpu_throttled_usec"`
	CPULimitPercent    uint64 `json:"cpu_limit_percent,omitempty"`
	TmpUsedBytes       uint64 `json:"tmp_used_bytes"`
	TmpLimitBytes      uint64 `json:"tmp_limit_bytes,omitempty"`
	EgressAllowed      uint64 `json:"egress_allowed"`
	EgressDenied       uint64 `json:"egress_denied"`
}

// sandboxRuntime is the host-side state of one running sandbox.
type sandboxRuntime interface {
	usage() Usage
	// close releases the sandbox after its init process has been reaped:
	// it kills anything left in the cgroup, removes it, and closes the
	// ingress forwarder and egress proxy.
	close()
}
