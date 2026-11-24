//go:build linux

package supervisor

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The sandbox integration tests need a Linux host that passes the sandbox
// preflight (user namespaces, cgroup v2 delegation, seccomp, a static
// CGO_ENABLED=0 test binary). Elsewhere they skip, unless
// KREWIRE_REQUIRE_SANDBOX=1 makes a skip a failure, as in the conformance
// run (see docs/tenant-isolation-boundary.md).

func sandboxPolicyForTest(mutate func(*SandboxPolicy)) Isolation {
	p := DefaultSandboxPolicy()
	p.CgroupRoot = os.Getenv("KREWIRE_TEST_CGROUP_ROOT")
	if mutate != nil {
		mutate(&p)
	}
	iso := Isolation{Mode: IsolationModeStrictEnforced, Sandbox: &p}
	if os.Geteuid() == 0 {
		iso.RunAs, iso.UID, iso.GID = true, 10001, 10001
	}
	return iso
}

func newSandboxSupervisor(t *testing.T, mutate func(*SandboxPolicy)) *Supervisor {
	t.Helper()
	sup := NewSupervisor(0)
	if err := sup.SetIsolation(sandboxPolicyForTest(mutate)); err != nil {
		if os.Getenv("KREWIRE_REQUIRE_SANDBOX") == "1" {
			t.Fatalf("sandbox preflight failed: %v", err)
		}
		t.Skipf("sandbox unavailable on this host: %v", err)
	}
	return sup
}

type testLog struct {
	mu    sync.Mutex
	lines strings.Builder
}

func (l *testLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.Write(p)
}

func (l *testLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.String()
}

func startSandboxWorkload(t *testing.T, sup *Supervisor, id string, autoRestart bool) *Instance {
	t.Helper()
	logs := &testLog{}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	inst, err := sup.StartWithOptions(context.Background(), StartOptions{
		ID:           id,
		ProjectID:    "proj-" + id,
		BinaryPath:   exe,
		Env:          map[string]string{testWorkloadEnv: "1", "KREWIRE_TEST_MARKER": id},
		ProbeTimeout: 15 * time.Second,
		DrainTimeout: 2 * time.Second,
		AutoRestart:  autoRestart,
		LogWriter:    logs,
	})
	if err != nil {
		t.Fatalf("start sandboxed workload: %v\n%s", err, logs)
	}
	t.Cleanup(func() { _ = sup.Stop(id) })
	if inst.Profile != ProfileNamespaceSandbox {
		t.Fatalf("profile = %q, want %q", inst.Profile, ProfileNamespaceSandbox)
	}
	return inst
}

func probe(t *testing.T, port int, path string, query url.Values) probeResult {
	t.Helper()
	u := fmt.Sprintf("http://127.0.0.1:%d%s?%s", port, path, query.Encode())
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(u)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var res probeResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return res
}

func TestSandboxPreflightAndBoundary(t *testing.T) {
	sup := newSandboxSupervisor(t, nil)

	// A host secret and a control-plane endpoint the workload must not reach.
	secretDir := t.TempDir()
	secret := filepath.Join(secretDir, "server.key")
	if err := os.WriteFile(secret, []byte("TOP-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	t.Setenv("CLOUD_WEBHOOK_SECRET", "server-only-secret")

	a := startSandboxWorkload(t, sup, "tenant-a", false)
	b := startSandboxWorkload(t, sup, "tenant-b", false)

	// Sibling tenant: B writes a file in its /tmp; A cannot see it.
	if r := probe(t, b.Port, "/write", url.Values{"path": {"/tmp/b-secret"}, "data": {"B"}}); !r.OK {
		t.Fatalf("tenant B cannot write its own /tmp: %s", r.Err)
	}
	deny := map[string]string{
		secret:                   "host secret file",
		"/tmp/b-secret":          "sibling tenant file",
		"/etc/shadow":            "host /etc/shadow",
		"/proc/1/environ":        "init environment",
		"/proc/1/root/etc/hosts": "init root through procfs",
	}
	for p, what := range deny {
		if r := probe(t, a.Port, "/read", url.Values{"path": {p}}); r.OK {
			t.Errorf("workload read %s (%s): %q", p, what, r.Data)
		}
	}
	if r := probe(t, a.Port, "/readlink", url.Values{"path": {"/proc/1/exe"}}); r.OK {
		t.Errorf("workload resolved /proc/1/exe (server binary): %s", r.Data)
	}
	if r := probe(t, a.Port, "/write", url.Values{"path": {"/app/workload"}, "data": {"x"}}); r.OK {
		t.Error("workload overwrote its binary")
	}
	if r := probe(t, a.Port, "/write", url.Values{"path": {"/evil"}}); r.OK {
		t.Error("root filesystem is writable")
	}

	env := probe(t, a.Port, "/env", nil).Data
	if strings.Contains(env, "server-only-secret") || strings.Contains(env, "KREWIRE_SANDBOX_SPEC") {
		t.Errorf("workload environment leaks server state:\n%s", env)
	}
	if !strings.Contains(env, "KREWIRE_TEST_MARKER=tenant-a") || !strings.Contains(env, fmt.Sprintf("PORT=%d", a.Port)) {
		t.Errorf("workload environment misses project variables:\n%s", env)
	}

	// Network: no route to the control plane, a sibling, or the internet.
	for _, addr := range []string{cp.Addr().String(), fmt.Sprintf("127.0.0.1:%d", b.Port), "1.1.1.1:443", "169.254.169.254:80"} {
		if r := probe(t, a.Port, "/connect", url.Values{"addr": {addr}}); r.OK {
			t.Errorf("workload connected to %s", addr)
		}
	}
	if r := probe(t, a.Port, "/proxy-connect", url.Values{"target": {"example.com:443"}}); r.OK {
		t.Errorf("egress proxy configured although egress is denied by default: %s", r.Data)
	}

	who := probe(t, a.Port, "/whoami", nil).Data
	for _, want := range []string{"CapEff:\t0000000000000000", "CapBnd:\t0000000000000000", "NoNewPrivs:\t1", "Seccomp:\t2"} {
		if !strings.Contains(who, want) {
			t.Errorf("workload status lacks %q:\n%s", want, who)
		}
	}

	sys := probe(t, a.Port, "/syscalls", nil).Data
	for _, want := range []string{"unshare=operation not permitted", "mount=operation not permitted", "ptrace=operation not permitted", "chroot=operation not permitted", "vsock=operation not permitted"} {
		if !strings.Contains(sys, want) {
			t.Errorf("escape attempt not blocked, want %q in:\n%s", want, sys)
		}
	}
	// kill(1, SIGKILL) inside a PID namespace cannot kill its init.
	if r := probe(t, a.Port, "/whoami", nil); !r.OK {
		t.Fatalf("workload died after kill(1): %s", r.Err)
	}
}

func TestSandboxEgressAllowList(t *testing.T) {
	allowed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer allowed.Close()
	go func() {
		for {
			c, err := allowed.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	sup := newSandboxSupervisor(t, func(p *SandboxPolicy) {
		rules, err := ParseEgressRules(allowed.Addr().String() + ",api.example.invalid:443")
		if err != nil {
			t.Fatal(err)
		}
		p.EgressAllow = rules
	})
	inst := startSandboxWorkload(t, sup, "egress", false)

	if r := probe(t, inst.Port, "/proxy-connect", url.Values{"target": {allowed.Addr().String()}}); !r.OK || r.Data != "200" {
		t.Fatalf("allow-listed destination: %+v", r)
	}
	for _, target := range []string{other.Addr().String(), "example.com:443"} {
		if r := probe(t, inst.Port, "/proxy-connect", url.Values{"target": {target}}); !r.OK || r.Data != "403" {
			t.Errorf("destination %s not denied: %+v", target, r)
		}
	}
	// Direct connections still have no route: the proxy is the only way out.
	if r := probe(t, inst.Port, "/connect", url.Values{"addr": {allowed.Addr().String()}}); r.OK {
		t.Error("direct connection bypassed the egress proxy")
	}
	u, err := sup.Usage("egress")
	if err != nil {
		t.Fatal(err)
	}
	if u.EgressAllowed != 1 || u.EgressDenied != 2 {
		t.Errorf("egress counters = %d allowed / %d denied, want 1 / 2", u.EgressAllowed, u.EgressDenied)
	}
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestSandboxResourceLimits(t *testing.T) {
	sup := newSandboxSupervisor(t, func(p *SandboxPolicy) {
		p.MemoryMB, p.PIDs, p.TmpMB, p.CPUPercent = 96, 48, 8, 20
	})
	inst := startSandboxWorkload(t, sup, "limits", false)

	u, err := sup.Usage("limits")
	if err != nil {
		t.Fatal(err)
	}
	if u.Profile != ProfileNamespaceSandbox || u.MemoryLimitBytes != 96<<20 || u.PIDsLimit != 48 ||
		u.CPULimitPercent != 20 || u.TmpLimitBytes != 8<<20 || u.MemoryCurrentBytes == 0 || u.PIDsCurrent == 0 {
		t.Fatalf("usage does not reflect the enforced limits: %+v", u)
	}

	// Filesystem: /tmp is capped.
	r := probe(t, inst.Port, "/fill-tmp", url.Values{"mb": {"32"}})
	if r.OK || !strings.Contains(r.Err, "no space left") {
		t.Fatalf("filling /tmp beyond its limit: %+v", r)
	}
	waitFor(t, 5*time.Second, "tmp usage report", func() bool {
		u, _ := sup.Usage("limits")
		return u.TmpUsedBytes > 6<<20
	})

	// Processes: a fork bomb stops at pids.max.
	r = probe(t, inst.Port, "/spawn", url.Values{"n": {"200"}})
	var started, failed int
	fmt.Sscanf(r.Data, "%d %d", &started, &failed)
	if failed == 0 {
		t.Fatalf("spawned %d processes without hitting pids.max", started)
	}
	if u, _ := sup.Usage("limits"); u.PIDsLimitHits == 0 {
		t.Errorf("pids.max hits not reported: %+v", u)
	}

	// CPU: a busy loop on 4 threads is throttled to 20% of one CPU.
	probe(t, inst.Port, "/burn", url.Values{"d": {"1s"}})
	if u, _ := sup.Usage("limits"); u.CPUThrottledUsec == 0 {
		t.Errorf("cpu throttling not reported: %+v", u)
	}

	// Memory: allocating past memory.max kills the sandbox (memory.oom.group).
	client := &http.Client{Timeout: 30 * time.Second}
	if resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/alloc?mb=300", inst.Port)); err == nil {
		resp.Body.Close()
	}
	waitFor(t, 15*time.Second, "OOM kill", func() bool {
		i, _ := sup.GetInstance("limits")
		return i.State == StateCrashed
	})
	if u, _ := sup.Usage("limits"); u.OOMKills == 0 {
		t.Errorf("OOM kill not reported: %+v", u)
	}
}

func TestSandboxCrashRecoveryAndCleanup(t *testing.T) {
	sup := newSandboxSupervisor(t, nil)
	inst := startSandboxWorkload(t, sup, "crashy", true)
	parent, err := workloadCgroupParent(sup.Isolation().Sandbox.CgroupRoot)
	if err != nil {
		t.Fatal(err)
	}
	stateDir := sandboxStateDir(sup.Isolation().Sandbox)
	entries := func(dir string) []string {
		var names []string
		des, _ := os.ReadDir(dir)
		for _, d := range des {
			if d.IsDir() {
				names = append(names, d.Name())
			}
		}
		return names
	}
	firstCgroups := entries(parent)
	if len(firstCgroups) != 1 {
		t.Fatalf("workload cgroups = %v, want one", firstCgroups)
	}

	probe(t, inst.Port, "/crash", nil)
	waitFor(t, 15*time.Second, "restart after crash", func() bool {
		i, _ := sup.GetInstance("crashy")
		return i.Restarts == 1 && i.State == StateHealthy && i.PID != inst.PID
	})
	// The restarted workload is sandboxed again, behind the same port.
	waitFor(t, 15*time.Second, "restarted workload to serve", func() bool {
		c := &http.Client{Timeout: time.Second}
		resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/whoami", inst.Port))
		if err != nil {
			return false
		}
		resp.Body.Close()
		return true
	})
	if r := probe(t, inst.Port, "/whoami", nil); !strings.Contains(r.Data, "Seccomp:\t2") || !strings.Contains(r.Data, "pid=") {
		t.Fatalf("restarted workload is not sandboxed: %s", r.Data)
	}
	if u, _ := sup.Usage("crashy"); u.Profile != ProfileNamespaceSandbox || u.MemoryCurrentBytes == 0 {
		t.Fatalf("restarted workload usage: %+v", u)
	}
	// The crashed sandbox's cgroup was removed; only the new one exists.
	now := entries(parent)
	if len(now) != 1 || now[0] == firstCgroups[0] {
		t.Fatalf("cgroups after restart = %v (before %v)", now, firstCgroups)
	}

	if err := sup.Stop("crashy"); err != nil {
		t.Fatal(err)
	}
	if left := entries(parent); len(left) != 0 {
		t.Errorf("cgroups left after stop: %v", left)
	}
	for _, d := range entries(stateDir) {
		if strings.HasPrefix(d, "s") {
			t.Errorf("sandbox state left after stop: %s", d)
		}
	}
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", inst.Port), time.Second); err == nil {
		c.Close()
		t.Error("ingress port still open after stop")
	}
}
