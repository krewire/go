package supervisor

import (
	"errors"
	"os"
	"runtime"
	"testing"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestIsolationFromEnv(t *testing.T) {
	iso, err := IsolationFromEnv(envMap(map[string]string{
		EnvWorkloadUID:          "1500",
		EnvWorkloadHome:         "/var/lib/krewire/home",
		EnvWorkloadRlimitNoFile: "1024",
		EnvWorkloadRlimitNProc:  "256",
		EnvWorkloadRlimitASMB:   "2048",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := Isolation{RunAs: true, UID: 1500, GID: 1500, Home: "/var/lib/krewire/home",
		Limits: ResourceLimits{NoFile: 1024, NProc: 256, AddressSpaceMB: 2048}}
	if iso != want {
		t.Fatalf("got %+v, want %+v", iso, want)
	}

	iso, err = IsolationFromEnv(envMap(map[string]string{EnvWorkloadUID: "1500", EnvWorkloadGID: "1600"}))
	if err != nil || iso.GID != 1600 {
		t.Fatalf("expected explicit GID 1600, got %+v (%v)", iso, err)
	}

	if iso, err := IsolationFromEnv(envMap(nil)); err != nil || iso != (Isolation{}) {
		t.Fatalf("expected zero isolation without env, got %+v (%v)", iso, err)
	}

	for _, bad := range []map[string]string{
		{EnvWorkloadUID: "-1"},
		{EnvWorkloadUID: "abc"},
		{EnvWorkloadGID: "100"},
		{EnvWorkloadRlimitNoFile: "lots"},
	} {
		if _, err := IsolationFromEnv(envMap(bad)); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}

func TestIsolationValidate(t *testing.T) {
	if err := (Isolation{RunAs: true, UID: 0, GID: 1000}).Validate(); !errors.Is(err, ErrIsolationUnavailable) {
		t.Errorf("uid 0 must be rejected, got %v", err)
	}
	if err := (Isolation{RunAs: true, UID: 1000, GID: 0}).Validate(); !errors.Is(err, ErrIsolationUnavailable) {
		t.Errorf("gid 0 must be rejected, got %v", err)
	}

	euid := os.Geteuid()
	if euid > 0 {
		other := uint32(euid) + 1
		if err := (Isolation{RunAs: true, UID: other, GID: other}).Validate(); !errors.Is(err, ErrIsolationUnavailable) {
			t.Errorf("non-root server switching to uid %d must fail, got %v", other, err)
		}
		if err := (Isolation{RunAs: true, UID: uint32(euid), GID: uint32(os.Getegid())}).Validate(); err != nil {
			t.Errorf("running as the server's own uid is a no-op and must pass, got %v", err)
		}
	}

	err := (Isolation{Limits: ResourceLimits{NoFile: 64}}).Validate()
	if runtime.GOOS == "linux" && err != nil {
		t.Errorf("rlimits must be accepted on linux, got %v", err)
	}
	if runtime.GOOS != "linux" && !errors.Is(err, ErrIsolationUnavailable) {
		t.Errorf("rlimits must be rejected off linux, got %v", err)
	}

	sup := NewSupervisor(0)
	if err := sup.SetIsolation(Isolation{RunAs: true}); err == nil {
		t.Errorf("SetIsolation must validate")
	}
	if err := sup.SetIsolation(Isolation{Home: "/tmp"}); err != nil || sup.Isolation().Home != "/tmp" {
		t.Errorf("SetIsolation did not apply valid settings: %v", err)
	}
}
