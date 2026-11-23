package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	ErrProcessNotFound = errors.New("process not found")
	ErrHealthCheckFail = errors.New("health check probe failed")
	ErrQuotaExceeded   = errors.New("resource limit exceeded")
)

// ProcessState represents the state of a supervised workload process.
type ProcessState string

const (
	StateStarting ProcessState = "starting"
	StateHealthy  ProcessState = "healthy"
	StateCrashed  ProcessState = "crashed"
	StateStopped  ProcessState = "stopped"

	// DefaultStartPort defines the starting TCP port for supervised workloads.
	DefaultStartPort = 12000

	// MaxPortSearchAttempts bounds the search for an available TCP port.
	MaxPortSearchAttempts = 500

	// DefaultProbeTimeout is the default duration to wait for an HTTP health probe.
	DefaultProbeTimeout = 5 * time.Second

	// DefaultDrainTimeout is the default duration to wait for connections to drain.
	DefaultDrainTimeout = 15 * time.Second
)

// Instance represents a running binary workload.
type Instance struct {
	ID             string
	ProjectID      string
	CmdPath        string
	Env            map[string]string
	Port           int
	PID            int
	State          ProcessState
	StartedAt      time.Time
	Restarts       int
	RestartHistory []time.Time
	MemoryLimitMB  int64
	AutoRestart    bool
	LogWriter      io.Writer
	// Profile is the execution profile of the current process.
	Profile Profile
	// Labels carry launch metadata (for example provenance) for operators.
	Labels map[string]string

	DrainTimeout time.Duration

	cmd      *exec.Cmd
	sandbox  sandboxRuntime // nil for host processes
	waitDone chan struct{}
	mu       sync.Mutex
}

// StartOptions configures process execution, health probing, and resource constraints.
type StartOptions struct {
	ID            string
	ProjectID     string
	BinaryPath    string
	Env           map[string]string
	ProbeTimeout  time.Duration // default: 5s
	MemoryLimitMB int64
	AutoRestart   bool
	DrainTimeout  time.Duration // default: 15s
	LogWriter     io.Writer
	Labels        map[string]string
}

// Supervisor manages a pool of isolated application processes.
type Supervisor struct {
	mu        sync.RWMutex
	instances map[string]*Instance
	basePort  int32
	isolation Isolation
	// sandboxVerified is set once SetIsolation has run the sandbox preflight.
	sandboxVerified bool
}

// NewSupervisor creates a process supervisor.
func NewSupervisor(startPort int) *Supervisor {
	if startPort <= 0 {
		startPort = DefaultStartPort
	}
	return &Supervisor{
		instances: make(map[string]*Instance),
		basePort:  int32(startPort),
	}
}

// allocatePort finds the next available local TCP port.
func (s *Supervisor) allocatePort() (int, error) {
	for i := 0; i < MaxPortSearchAttempts; i++ {
		port := int(atomic.AddInt32(&s.basePort, 1))
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			_ = ln.Close()
			return port, nil
		}
	}
	return 0, errors.New("no available ports in range")
}

// Start launches a binary, injects PORT, and probes health.
func (s *Supervisor) Start(ctx context.Context, id, projectID, binaryPath string, env map[string]string) (*Instance, error) {
	return s.StartWithOptions(ctx, StartOptions{
		ID:           id,
		ProjectID:    projectID,
		BinaryPath:   binaryPath,
		Env:          env,
		ProbeTimeout: DefaultProbeTimeout,
		DrainTimeout: DefaultDrainTimeout,
	})
}

// StartWithOptions launches a binary with explicit health, retry, and resource limits.
func (s *Supervisor) StartWithOptions(ctx context.Context, opts StartOptions) (*Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if inst, ok := s.instances[opts.ID]; ok {
		if snap := inst.snapshot(); snap.State == StateHealthy {
			return snap, nil
		}
	}

	port, err := s.allocatePort()
	if err != nil {
		return nil, fmt.Errorf("failed to allocate port: %w", err)
	}

	iso := s.isolation
	cmd, sb, profile, err := spawn(iso, opts.ID, opts.BinaryPath, opts.Env, port, opts.LogWriter)
	if err != nil {
		return nil, err
	}

	probeTimeout := opts.ProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = 5 * time.Second
	}
	drainTimeout := opts.DrainTimeout
	if drainTimeout <= 0 {
		drainTimeout = 15 * time.Second
	}

	waitDone := make(chan struct{})
	inst := &Instance{
		ID:            opts.ID,
		ProjectID:     opts.ProjectID,
		CmdPath:       opts.BinaryPath,
		Env:           opts.Env,
		Port:          port,
		PID:           cmd.Process.Pid,
		State:         StateStarting,
		StartedAt:     time.Now().UTC(),
		MemoryLimitMB: opts.MemoryLimitMB,
		AutoRestart:   opts.AutoRestart,
		DrainTimeout:  drainTimeout,
		LogWriter:     opts.LogWriter,
		Profile:       profile,
		Labels:        opts.Labels,
		cmd:           cmd,
		sandbox:       sb,
		waitDone:      waitDone,
	}
	s.instances[opts.ID] = inst

	// Active health check probe
	if err := s.probeHealth(ctx, port, probeTimeout); err != nil {
		// Probe failed: kill process and abort
		inst.State = StateCrashed
		if cmd.Process != nil {
			_ = signalProcess(cmd.Process, syscall.SIGKILL)
			_ = cmd.Wait()
		}
		if sb != nil {
			sb.close()
		}
		close(waitDone)
		return nil, fmt.Errorf("%w: %v", ErrHealthCheckFail, err)
	}

	inst.State = StateHealthy

	// Monitor process for crashes. Exactly one goroutine owns cmd.Wait() for
	// each *exec.Cmd, so termination is coordinated through inst.waitDone.
	go s.monitorProcess(inst, cmd)

	return inst.snapshot(), nil
}

// Swap executes a zero-downtime blue/green deployment swap for a project.
func (s *Supervisor) Swap(ctx context.Context, opts StartOptions, onSwap func(newPort int) error) (*Instance, error) {
	// 1. Identify previous healthy instance for project
	var oldInst *Instance
	s.mu.RLock()
	for _, inst := range s.instances {
		if snap := inst.snapshot(); snap.ProjectID == opts.ProjectID && snap.State == StateHealthy {
			oldInst = inst
			break
		}
	}
	s.mu.RUnlock()

	// 2. Launch new instance on a fresh port and wait for healthy probe
	newInst, err := s.StartWithOptions(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("rolling deployment start failed: %w", err)
	}

	// 3. Atomically update gateway routing table via onSwap callback
	if onSwap != nil {
		if err := onSwap(newInst.Port); err != nil {
			_ = s.Stop(newInst.ID)
			return nil, fmt.Errorf("gateway swap failed: %w", err)
		}
	}

	// 4. Gracefully drain previous instance with SIGTERM before SIGKILL
	if oldInst != nil && oldInst.ID != newInst.ID {
		drainTimeout := opts.DrainTimeout
		if drainTimeout <= 0 {
			drainTimeout = 15 * time.Second
		}
		s.drainAndStop(oldInst, drainTimeout)
	}

	return newInst, nil
}

func (s *Supervisor) probeHealth(ctx context.Context, port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 500 * time.Millisecond}

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Try /healthz first
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
		if err == nil && resp.StatusCode == http.StatusOK {
			_ = resp.Body.Close()
			return nil
		}
		if resp != nil {
			_ = resp.Body.Close()
		}

		// Fallback to /
		resp, err = client.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
		if err == nil && resp.StatusCode == http.StatusOK {
			_ = resp.Body.Close()
			return nil
		}
		if resp != nil {
			_ = resp.Body.Close()
		}

		time.Sleep(100 * time.Millisecond)
	}
	return ErrHealthCheckFail
}

func (s *Supervisor) drainAndStop(inst *Instance, drainTimeout time.Duration) {
	go func() {
		_ = s.stopInstance(inst, drainTimeout)
	}()
}

// monitorProcess waits for a single process and, when it exits unexpectedly,
// either marks the instance crashed or restarts it. It is the only goroutine
// allowed to call Wait on that process, which keeps *exec.Cmd single-owner.
func (s *Supervisor) monitorProcess(inst *Instance, cmd *exec.Cmd) {
	_ = cmd.Wait()

	inst.mu.Lock()
	// The sandbox init was PID 1 of its namespace, so every process of the
	// sandbox is gone; release the cgroup, sockets and proxies before
	// anyone waiting on waitDone proceeds.
	if inst.sandbox != nil && inst.cmd == cmd {
		inst.sandbox.close()
	}
	if inst.waitDone != nil {
		select {
		case <-inst.waitDone:
		default:
			close(inst.waitDone)
		}
	}
	if inst.State == StateStopped {
		inst.mu.Unlock()
		return
	}
	inst.mu.Unlock()

	if !inst.AutoRestart {
		inst.mu.Lock()
		inst.State = StateCrashed
		inst.mu.Unlock()
		return
	}

	now := time.Now().UTC()
	cutoff := now.Add(-5 * time.Minute)

	inst.mu.Lock()
	var recent []time.Time
	for _, t := range inst.RestartHistory {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	inst.RestartHistory = append(recent, now)
	if len(inst.RestartHistory) > 5 {
		inst.State = StateCrashed
		inst.mu.Unlock()
		return
	}
	inst.Restarts++
	restarts := inst.Restarts
	inst.State = StateStarting
	inst.mu.Unlock()

	backoff := time.Duration(1<<uint(min(restarts, 4))) * 50 * time.Millisecond
	time.Sleep(backoff)

	inst.mu.Lock()
	if inst.State == StateStopped {
		inst.mu.Unlock()
		return
	}
	inst.mu.Unlock()

	// A restart runs under the same isolation as the first start: the
	// same profile, sandbox policy and limits.
	restartCmd, restartSB, profile, err := spawn(s.Isolation(), inst.ID, inst.CmdPath, inst.Env, inst.Port, inst.LogWriter)
	if err != nil {
		inst.mu.Lock()
		inst.State = StateCrashed
		inst.mu.Unlock()
		return
	}

	restartWaitDone := make(chan struct{})
	inst.mu.Lock()
	if inst.State == StateStopped {
		inst.mu.Unlock()
		_ = signalProcess(restartCmd.Process, syscall.SIGKILL)
		_ = restartCmd.Wait()
		if restartSB != nil {
			restartSB.close()
		}
		close(restartWaitDone)
		return
	}
	inst.cmd = restartCmd
	inst.sandbox = restartSB
	inst.Profile = profile
	inst.waitDone = restartWaitDone
	inst.PID = restartCmd.Process.Pid
	inst.State = StateHealthy
	inst.mu.Unlock()

	go s.monitorProcess(inst, restartCmd)
}

// ReadProcessMemoryMB returns the resident set size (RSS) in megabytes for a process PID.
func ReadProcessMemoryMB(pid int) (int64, error) {
	statmPath := fmt.Sprintf("/proc/%d/statm", pid)
	data, err := os.ReadFile(statmPath)
	if err != nil {
		return 0, err
	}
	var size, resident int64
	_, err = fmt.Sscanf(string(data), "%d %d", &size, &resident)
	if err != nil {
		return 0, err
	}
	pageSize := int64(os.Getpagesize())
	rssBytes := resident * pageSize
	return rssBytes / (1024 * 1024), nil
}

// CheckMemoryLimit asserts the instance RSS stays within configured MemoryLimitMB.
func (s *Supervisor) CheckMemoryLimit(id string) (int64, error) {
	s.mu.RLock()
	inst, ok := s.instances[id]
	s.mu.RUnlock()

	if !ok {
		return 0, ErrProcessNotFound
	}

	snap := inst.snapshot()
	if snap.PID <= 0 || snap.State != StateHealthy {
		return 0, nil
	}

	rssMB, err := ReadProcessMemoryMB(snap.PID)
	if err != nil {
		return 0, nil // ignore if /proc is not available in sandbox
	}

	if snap.MemoryLimitMB > 0 && rssMB > snap.MemoryLimitMB {
		_ = s.Stop(snap.ID)
		inst.mu.Lock()
		inst.State = StateCrashed
		inst.mu.Unlock()
		return rssMB, fmt.Errorf("%w: memory usage %dMB exceeds limit %dMB", ErrQuotaExceeded, rssMB, snap.MemoryLimitMB)
	}

	return rssMB, nil
}

// Stop gracefully shuts down a process using its configured drain timeout before escalating to SIGKILL.
func (s *Supervisor) Stop(id string) error {
	return s.StopWithTimeout(id, 0)
}

// StopWithTimeout gracefully shuts down a process using the specified drain timeout before escalating to SIGKILL.
// If drainTimeout is <= 0, the instance's configured DrainTimeout (or default 15s) is used.
func (s *Supervisor) StopWithTimeout(id string, drainTimeout time.Duration) error {
	s.mu.RLock()
	inst, ok := s.instances[id]
	s.mu.RUnlock()

	if !ok {
		return ErrProcessNotFound
	}

	return s.stopInstance(inst, drainTimeout)
}

// DrainAll gracefully drains and stops all active instances concurrently within the specified timeout.
func (s *Supervisor) DrainAll(timeout time.Duration) {
	s.mu.RLock()
	var instances []*Instance
	for _, inst := range s.instances {
		instances = append(instances, inst)
	}
	s.mu.RUnlock()

	if len(instances) == 0 {
		return
	}

	var wg sync.WaitGroup
	for _, inst := range instances {
		wg.Add(1)
		go func(i *Instance) {
			defer wg.Done()
			_ = s.stopInstance(i, timeout)
		}(inst)
	}
	wg.Wait()
}

func (s *Supervisor) stopInstance(inst *Instance, drainTimeout time.Duration) error {
	if drainTimeout <= 0 {
		drainTimeout = inst.DrainTimeout
	}
	if drainTimeout <= 0 {
		drainTimeout = 15 * time.Second
	}

	inst.mu.Lock()
	if inst.State == StateStopped {
		waitDone := inst.waitDone
		inst.mu.Unlock()
		if waitDone != nil {
			<-waitDone
		}
		return nil
	}

	inst.State = StateStopped
	cmd := inst.cmd
	waitDone := inst.waitDone
	inst.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = signalProcess(cmd.Process, syscall.SIGTERM)

		if waitDone != nil {
			select {
			case <-waitDone:
			case <-time.After(drainTimeout):
				_ = signalProcess(cmd.Process, syscall.SIGKILL)
				<-waitDone
			}
		}
	}
	return nil
}

func (inst *Instance) snapshot() *Instance {
	inst.mu.Lock()
	defer inst.mu.Unlock()

	return &Instance{
		ID:             inst.ID,
		ProjectID:      inst.ProjectID,
		CmdPath:        inst.CmdPath,
		Env:            inst.Env,
		Port:           inst.Port,
		PID:            inst.PID,
		State:          inst.State,
		StartedAt:      inst.StartedAt,
		Restarts:       inst.Restarts,
		RestartHistory: append([]time.Time(nil), inst.RestartHistory...),
		MemoryLimitMB:  inst.MemoryLimitMB,
		AutoRestart:    inst.AutoRestart,
		DrainTimeout:   inst.DrainTimeout,
		LogWriter:      inst.LogWriter,
		Profile:        inst.Profile,
		Labels:         inst.Labels,
	}
}

// spawn starts one workload process under iso: in the namespace sandbox in
// strict_enforced mode, otherwise as a host child process. There is no other
// launch path, so no caller can pick a weaker profile than the policy's.
func spawn(iso Isolation, id, binary string, env map[string]string, port int, logw io.Writer) (*exec.Cmd, sandboxRuntime, Profile, error) {
	if iso.Mode == IsolationModeStrictEnforced {
		cmd, sb, err := startSandboxed(iso, sandboxLaunch{ID: id, Binary: binary, Env: env, Port: port, LogWriter: logw})
		if err != nil {
			return nil, nil, "", fmt.Errorf("failed to start sandbox: %w", err)
		}
		return cmd, sb, ProfileNamespaceSandbox, nil
	}
	cmd := exec.Command(binary)
	cmd.Env = WorkloadEnv(hostEnv(), env, port, iso.Home)
	configureProcess(cmd, iso)
	if logw != nil {
		cmd.Stdout = logw
		cmd.Stderr = logw
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, "", fmt.Errorf("failed to start process: %w", err)
	}
	if err := applyResourceLimits(cmd.Process.Pid, iso.Limits); err != nil {
		_ = signalProcess(cmd.Process, syscall.SIGKILL)
		_ = cmd.Wait()
		return nil, nil, "", fmt.Errorf("failed to apply resource limits: %w", err)
	}
	return cmd, nil, ProfileHostProcess, nil
}

// Usage reports the resource consumption and enforced limits of a workload.
func (s *Supervisor) Usage(id string) (Usage, error) {
	s.mu.RLock()
	inst, ok := s.instances[id]
	s.mu.RUnlock()
	if !ok {
		return Usage{}, ErrProcessNotFound
	}
	inst.mu.Lock()
	sb, pid, profile := inst.sandbox, inst.PID, inst.Profile
	inst.mu.Unlock()
	if sb != nil {
		return sb.usage(), nil
	}
	u := Usage{Profile: profile, PID: pid}
	if rss, err := ReadProcessMemoryMB(pid); err == nil {
		u.RSSMB = rss
	}
	return u, nil
}

// GetInstance retrieves a snapshot of an instance by ID.
func (s *Supervisor) GetInstance(id string) (*Instance, error) {
	s.mu.RLock()
	inst, ok := s.instances[id]
	s.mu.RUnlock()

	if !ok {
		return nil, ErrProcessNotFound
	}
	return inst.snapshot(), nil
}

// ListInstances returns a snapshot of all managed instances.
func (s *Supervisor) ListInstances() []*Instance {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var list []*Instance
	for _, inst := range s.instances {
		list = append(list, inst.snapshot())
	}
	return list
}

// HealthyInstance returns a snapshot of a healthy instance serving projectID,
// if there is one.
func (s *Supervisor) HealthyInstance(projectID string) (*Instance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, inst := range s.instances {
		if snap := inst.snapshot(); snap.ProjectID == projectID && snap.State == StateHealthy {
			return snap, true
		}
	}
	return nil, false
}
