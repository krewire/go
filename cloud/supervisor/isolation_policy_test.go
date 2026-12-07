package supervisor

import (
	"errors"
	"runtime"
	"testing"
)

func TestIsolationFromEnv_ModesFailClosed(t *testing.T) {
	if _, err := IsolationFromEnv(envMap(map[string]string{EnvIsolationMode: "strict"})); err == nil {
		t.Fatal("unknown isolation mode accepted")
	}
	if _, err := IsolationFromEnv(envMap(map[string]string{EnvSandboxMemoryMB: "256"})); err == nil {
		t.Fatal("sandbox settings accepted without strict_enforced")
	}
	iso, err := IsolationFromEnv(envMap(map[string]string{EnvIsolationMode: "strict_enforced"}))
	if err != nil {
		t.Fatal(err)
	}
	if d := DefaultSandboxPolicy(); iso.Sandbox == nil || iso.Sandbox.MemoryMB != d.MemoryMB || iso.Sandbox.CPUPercent != d.CPUPercent ||
		iso.Sandbox.PIDs != d.PIDs || iso.Sandbox.TmpMB != d.TmpMB || len(iso.Sandbox.EgressAllow) != 0 {
		t.Fatalf("strict_enforced without settings = %+v, want default policy", iso.Sandbox)
	}
	iso, err = IsolationFromEnv(envMap(map[string]string{
		EnvIsolationMode:      "strict_enforced",
		EnvSandboxMemoryMB:    "256",
		EnvSandboxCPUPercent:  "50",
		EnvSandboxPIDs:        "64",
		EnvSandboxTmpMB:       "16",
		EnvSandboxEgressAllow: "api.example.com:443",
		EnvSandboxCgroupRoot:  "/sys/fs/cgroup/krewire",
	}))
	if err != nil {
		t.Fatal(err)
	}
	p := iso.Sandbox
	if p.MemoryMB != 256 || p.CPUPercent != 50 || p.PIDs != 64 || p.TmpMB != 16 ||
		len(p.EgressAllow) != 1 || p.CgroupRoot != "/sys/fs/cgroup/krewire" {
		t.Fatalf("policy = %+v", p)
	}
	for _, bad := range []map[string]string{
		{EnvIsolationMode: "strict_enforced", EnvSandboxMemoryMB: "lots"},
		{EnvIsolationMode: "strict_enforced", EnvSandboxEgressAllow: "no-port.example.com"},
	} {
		if _, err := IsolationFromEnv(envMap(bad)); err == nil {
			t.Errorf("IsolationFromEnv(%v) succeeded", bad)
		}
	}
}

func TestSandboxPolicyValidateRequiresEveryLimit(t *testing.T) {
	for _, mutate := range []func(*SandboxPolicy){
		func(p *SandboxPolicy) { p.MemoryMB = 0 },
		func(p *SandboxPolicy) { p.CPUPercent = 0 },
		func(p *SandboxPolicy) { p.PIDs = 0 },
		func(p *SandboxPolicy) { p.TmpMB = 0 },
	} {
		p := DefaultSandboxPolicy()
		mutate(&p)
		if err := p.Validate(); err == nil {
			t.Errorf("policy %+v validated", p)
		}
	}
	if err := DefaultSandboxPolicy().Validate(); err != nil {
		t.Fatal(err)
	}
}

// TestAdmit_PolicyMatrix pins the one admission decision every launch path
// (deploy, webhook, restore, toolchain, agent) goes through.
func TestAdmit_PolicyMatrix(t *testing.T) {
	sup := NewSupervisor(0)

	if p, err := sup.Admit(true); err != nil || p != ProfileHostProcess {
		t.Fatalf("default mode, trusted: %q %v", p, err)
	}
	if _, err := sup.Admit(false); !errors.Is(err, ErrUntrustedTenantDeploymentRejected) {
		t.Fatalf("default mode, untrusted: %v", err)
	}

	sup.SetIsolationMode(IsolationModePermissiveDev)
	if p, err := sup.Admit(false); err != nil || p != ProfileHostProcess {
		t.Fatalf("permissive_dev, untrusted: %q %v", p, err)
	}

	// strict_enforced without a verified sandbox admits nothing, not even
	// trusted tenants: there is no fallback to host processes.
	sup.SetIsolationMode(IsolationModeStrictEnforced)
	for _, trusted := range []bool{true, false} {
		if _, err := sup.Admit(trusted); !errors.Is(err, ErrMissingIsolationPrerequisites) {
			t.Fatalf("unverified strict_enforced, trusted=%v: %v", trusted, err)
		}
	}
}

func TestSetIsolation_StrictRejectedWhereSandboxUnavailable(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("covered by the Linux sandbox integration tests")
	}
	p := DefaultSandboxPolicy()
	err := NewSupervisor(0).SetIsolation(Isolation{Mode: IsolationModeStrictEnforced, Sandbox: &p})
	if !errors.Is(err, ErrMissingIsolationPrerequisites) {
		t.Fatalf("SetIsolation(strict_enforced) on %s = %v, want ErrMissingIsolationPrerequisites", runtime.GOOS, err)
	}
	if err := NewSupervisor(0).SetIsolation(Isolation{Mode: IsolationModeStrictEnforced}); !errors.Is(err, ErrMissingIsolationPrerequisites) {
		t.Fatalf("strict_enforced without policy = %v", err)
	}
	if err := NewSupervisor(0).SetIsolation(Isolation{Sandbox: &p}); err == nil {
		t.Fatal("sandbox policy accepted without strict_enforced")
	}
}
