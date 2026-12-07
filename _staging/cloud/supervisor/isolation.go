package supervisor

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ErrIsolationUnavailable is returned when the requested isolation cannot be
// provided on this host, for example switching user while not running as root.
var ErrIsolationUnavailable = errors.New("workload isolation unavailable")

// ErrUntrustedTenantDeploymentRejected is returned when an untrusted tenant
// attempts to deploy in host process mode without container sandbox isolation.
var ErrUntrustedTenantDeploymentRejected = errors.New("untrusted tenant workloads cannot run in host process mode; deployment rejected")

// ErrMissingIsolationPrerequisites is returned when container sandbox isolation
// prerequisites cannot be verified.
var ErrMissingIsolationPrerequisites = errors.New("required container sandbox isolation prerequisites missing on host")

// IsolationMode defines the policy for running workloads in host process mode.
type IsolationMode string

const (
	// IsolationModeTrustedOnly permits host process execution only for explicitly
	// trusted tenants (ref cloud#26).
	IsolationModeTrustedOnly IsolationMode = "trusted_only"

	// IsolationModePermissiveDev allows untrusted tenants in local development
	// environments only.
	IsolationModePermissiveDev IsolationMode = "permissive_dev"

	// IsolationModeStrictEnforced runs every workload, trusted or not, in the
	// namespace sandbox (see sandbox.go). The server refuses to start in this
	// mode when the host fails the sandbox preflight.
	IsolationModeStrictEnforced IsolationMode = "strict_enforced"
)

// Valid reports whether m is a known isolation mode. The empty mode means the
// default, trusted_only.
func (m IsolationMode) Valid() bool {
	switch m {
	case "", IsolationModeTrustedOnly, IsolationModePermissiveDev, IsolationModeStrictEnforced:
		return true
	}
	return false
}

// ResourceLimits are per-process rlimits applied to each workload on Linux.
// A zero value leaves that limit unchanged. On other platforms, setting any
// limit makes SetIsolation fail.
type ResourceLimits struct {
	NoFile         uint64 // RLIMIT_NOFILE: open file descriptors
	NProc          uint64 // RLIMIT_NPROC: processes/threads for the workload's real UID
	AddressSpaceMB uint64 // RLIMIT_AS: virtual address space, in MiB
}

// IsZero reports whether no limit is set.
func (l ResourceLimits) IsZero() bool {
	return l.NoFile == 0 && l.NProc == 0 && l.AddressSpaceMB == 0
}

// Isolation configures optional OS-level isolation for workload processes.
//
// It is deliberately modest: a dedicated unprivileged user, its own process
// group, and rlimits. It is not a container. Workloads still share the host
// filesystem (subject to Unix permissions), network namespace, and kernel,
// and there is no cgroup CPU or memory accounting.
type Isolation struct {
	// Mode determines the isolation enforcement mode (e.g. trusted_only).
	Mode IsolationMode
	// RunAs enables switching to UID/GID. It requires the server to run as
	// root, unless UID is already the server's effective UID (then it is a no-op).
	RunAs bool
	UID   uint32
	GID   uint32
	// Home replaces HOME in the workload environment when set.
	Home string
	// Limits are applied with prlimit(2) right after the process starts, so
	// the first instants of execution run under the server's limits. In the
	// namespace sandbox they are set by the sandbox init before the workload
	// is executed instead.
	Limits ResourceLimits
	// Sandbox is the namespace sandbox policy. It must be set exactly when
	// Mode is strict_enforced.
	Sandbox *SandboxPolicy
}

// switchUser reports whether the workload must be started with a different
// credential than the server's.
func (iso Isolation) switchUser() bool {
	return iso.RunAs && os.Geteuid() == 0
}

// Validate checks that the isolation can be honoured on this host.
func (iso Isolation) Validate() error {
	if !iso.Mode.Valid() {
		return fmt.Errorf("%w: unknown isolation mode %q", ErrIsolationUnavailable, iso.Mode)
	}
	if iso.Mode == IsolationModeStrictEnforced {
		if iso.Sandbox == nil {
			return fmt.Errorf("%w: %s requires a sandbox policy", ErrMissingIsolationPrerequisites, IsolationModeStrictEnforced)
		}
		if err := iso.Sandbox.Validate(); err != nil {
			return err
		}
		if err := preflightSandbox(iso); err != nil {
			return fmt.Errorf("%w: %v", ErrMissingIsolationPrerequisites, err)
		}
	} else if iso.Sandbox != nil {
		return fmt.Errorf("%w: sandbox settings require %s=%s", ErrIsolationUnavailable, EnvIsolationMode, IsolationModeStrictEnforced)
	}
	if iso.RunAs {
		if iso.UID == 0 || iso.GID == 0 {
			return fmt.Errorf("%w: workload UID and GID must be non-zero (unprivileged)", ErrIsolationUnavailable)
		}
		euid := os.Geteuid()
		if euid != 0 && (euid < 0 || uint32(euid) != iso.UID) {
			return fmt.Errorf("%w: switching workloads to uid %d requires the server to run as root", ErrIsolationUnavailable, iso.UID)
		}
	}
	if !iso.Limits.IsZero() && !rlimitsSupported {
		return fmt.Errorf("%w: resource limits are only supported on Linux", ErrIsolationUnavailable)
	}
	return nil
}

// Environment variables read by IsolationFromEnv.
const (
	EnvIsolationMode        = "CLOUD_ISOLATION_MODE"
	EnvWorkloadUID          = "CLOUD_WORKLOAD_UID"
	EnvWorkloadGID          = "CLOUD_WORKLOAD_GID"
	EnvWorkloadHome         = "CLOUD_WORKLOAD_HOME"
	EnvWorkloadRlimitNoFile = "CLOUD_WORKLOAD_RLIMIT_NOFILE"
	EnvWorkloadRlimitNProc  = "CLOUD_WORKLOAD_RLIMIT_NPROC"
	EnvWorkloadRlimitASMB   = "CLOUD_WORKLOAD_RLIMIT_AS_MB"
)

// IsolationFromEnv reads the isolation settings from environment variables.
// CLOUD_WORKLOAD_GID defaults to CLOUD_WORKLOAD_UID.
func IsolationFromEnv(getenv func(string) string) (Isolation, error) {
	var iso Isolation
	mode := IsolationMode(strings.TrimSpace(getenv(EnvIsolationMode)))
	if !mode.Valid() {
		// Fail closed: a typo must not silently fall back to another policy.
		return iso, fmt.Errorf("invalid %s %q: want %s, %s or %s", EnvIsolationMode, mode,
			IsolationModeTrustedOnly, IsolationModeStrictEnforced, IsolationModePermissiveDev)
	}
	iso.Mode = mode
	sandbox, err := SandboxPolicyFromEnv(getenv)
	if err != nil {
		return iso, err
	}
	if mode == IsolationModeStrictEnforced {
		if sandbox == nil {
			p := DefaultSandboxPolicy()
			sandbox = &p
		}
		iso.Sandbox = sandbox
	} else if sandbox != nil {
		return iso, fmt.Errorf("CLOUD_SANDBOX_* settings require %s=%s", EnvIsolationMode, IsolationModeStrictEnforced)
	}

	uid, err := parseUintEnv(getenv, EnvWorkloadUID, 32)
	if err != nil {
		return iso, err
	}
	gid, err := parseUintEnv(getenv, EnvWorkloadGID, 32)
	if err != nil {
		return iso, err
	}
	if strings.TrimSpace(getenv(EnvWorkloadUID)) != "" {
		iso.RunAs = true
		iso.UID = uint32(uid)
		iso.GID = uint32(uid)
		if strings.TrimSpace(getenv(EnvWorkloadGID)) != "" {
			iso.GID = uint32(gid)
		}
	} else if strings.TrimSpace(getenv(EnvWorkloadGID)) != "" {
		return iso, fmt.Errorf("%s requires %s", EnvWorkloadGID, EnvWorkloadUID)
	}
	iso.Home = strings.TrimSpace(getenv(EnvWorkloadHome))

	if iso.Limits.NoFile, err = parseUintEnv(getenv, EnvWorkloadRlimitNoFile, 64); err != nil {
		return iso, err
	}
	if iso.Limits.NProc, err = parseUintEnv(getenv, EnvWorkloadRlimitNProc, 64); err != nil {
		return iso, err
	}
	if iso.Limits.AddressSpaceMB, err = parseUintEnv(getenv, EnvWorkloadRlimitASMB, 64); err != nil {
		return iso, err
	}
	return iso, nil
}

func parseUintEnv(getenv func(string) string, key string, bits int) (uint64, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseUint(raw, 10, bits)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", key, raw, err)
	}
	return v, nil
}

// SetIsolation validates and installs the isolation used for every workload
// started afterwards.
//
// In strict_enforced mode Validate runs the sandbox preflight, which starts a
// real probe sandbox, so a host that cannot enforce the policy is rejected
// here instead of at the first deployment.
func (s *Supervisor) SetIsolation(iso Isolation) error {
	if err := iso.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	s.isolation = iso
	s.sandboxVerified = iso.Mode == IsolationModeStrictEnforced
	s.mu.Unlock()
	return nil
}

// Profile is the execution profile a workload runs under.
type Profile string

const (
	// ProfileHostProcess is a supervised host child process: own process
	// group, optional unprivileged UID and rlimits, shared host filesystem,
	// network and kernel.
	ProfileHostProcess Profile = "host_process"
	// ProfileNamespaceSandbox is the Linux namespace sandbox: user, mount,
	// PID, network, IPC, UTS and cgroup namespaces, a minimal read-only
	// filesystem view, cgroup v2 limits, no capabilities and a seccomp filter.
	ProfileNamespaceSandbox Profile = "namespace_sandbox"
)

// Admit is the single admission decision for every workload launch: API and
// webhook deploys, restores after a restart, and launches initiated by the
// developer toolchain or by an AI agent. It returns the profile the workload
// will run under, or an error when the active policy forbids the launch.
//
//   - trusted_only: trusted tenants run as host processes, untrusted tenants
//     are rejected.
//   - strict_enforced: every tenant runs in the namespace sandbox, which
//     must have passed the preflight.
//   - permissive_dev: every tenant runs as a host process. The server only
//     accepts this mode together with development authentication.
func (s *Supervisor) Admit(trusted bool) (Profile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch s.isolation.Mode {
	case IsolationModeStrictEnforced:
		if !s.sandboxVerified || s.isolation.Sandbox == nil {
			return "", ErrMissingIsolationPrerequisites
		}
		return ProfileNamespaceSandbox, nil
	case IsolationModePermissiveDev:
		return ProfileHostProcess, nil
	default:
		if !trusted {
			return "", ErrUntrustedTenantDeploymentRejected
		}
		return ProfileHostProcess, nil
	}
}

// Isolation returns the active isolation settings.
func (s *Supervisor) Isolation() Isolation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isolation
}

// IsolationMode returns the active isolation enforcement mode.
func (s *Supervisor) IsolationMode() IsolationMode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.isolation.Mode == "" {
		return IsolationModeTrustedOnly
	}
	return s.isolation.Mode
}

// SetIsolationMode sets the isolation enforcement mode. It does not run the
// sandbox preflight, so switching to strict_enforced this way makes Admit
// refuse every launch until SetIsolation installs a verified sandbox policy.
func (s *Supervisor) SetIsolationMode(mode IsolationMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isolation.Mode = mode
	s.sandboxVerified = false
}
