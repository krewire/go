package main

import (
	"strings"
	"testing"

	"github.com/krewire/services/cloud/supervisor"
)

func TestCheckIsolationPolicy(t *testing.T) {
	dev := supervisor.Isolation{Mode: supervisor.IsolationModePermissiveDev}
	if err := checkIsolationPolicy(dev, false); err == nil {
		t.Fatal("permissive_dev accepted without development authentication")
	}
	if err := checkIsolationPolicy(dev, true); err != nil {
		t.Fatalf("permissive_dev with dev auth: %v", err)
	}
	for _, m := range []supervisor.IsolationMode{"", supervisor.IsolationModeTrustedOnly, supervisor.IsolationModeStrictEnforced} {
		if err := checkIsolationPolicy(supervisor.Isolation{Mode: m}, false); err != nil {
			t.Errorf("mode %q: %v", m, err)
		}
	}
}

func TestDescribeIsolation(t *testing.T) {
	p := supervisor.DefaultSandboxPolicy()
	got := describeIsolation(supervisor.Isolation{Mode: supervisor.IsolationModeStrictEnforced, Sandbox: &p})
	if !strings.Contains(got, "namespace sandbox") || !strings.Contains(got, "egress denied") {
		t.Fatalf("strict description = %q", got)
	}
	if got := describeIsolation(supervisor.Isolation{}); !strings.Contains(got, "untrusted tenants are rejected") {
		t.Fatalf("default description = %q", got)
	}
}
