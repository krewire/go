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

	cmd      *exec.Cmd
	stopOnce sync.Once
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
}

// Supervisor manages a pool of isolated application processes.
type Supervisor struct {
	mu        sync.RWMutex
	instances map[string]*Instance
	basePort  int32
}

// NewSupervisor creates a process supervisor.
func NewSupervisor(startPort int) *Supervisor {
	if startPort <= 0 {
		startPort = 12000
	}
	return &Supervisor{
		instances: make(map[string]*Instance),
		basePort:  int32(startPort),
	}
}

// allocatePort finds the next available local TCP port.
func (s *Supervisor) allocatePort() (int, error) {
	for i := 0; i < 500; i++ {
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
		ProbeTimeout: 5 * time.Second,
		DrainTimeout: 15 * time.Second,
	})
}

// StartWithOptions launches a binary with explicit health, retry, and resource limits.
func (s *Supervisor) StartWithOptions(ctx context.Context, opts StartOptions) (*Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if inst, ok := s.instances[opts.ID]; ok && inst.State == StateHealthy {
		return inst, nil
	}

	port, err := s.allocatePort()
	if err != nil {
		return nil, fmt.Errorf("failed to allocate port: %w", err)
	}

	cmd := exec.Command(opts.BinaryPath)
	cmdEnv := os.Environ()
	cmdEnv = append(cmdEnv, fmt.Sprintf("PORT=%d", port))
	for k, v := range opts.Env {
		cmdEnv = append(cmdEnv, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = cmdEnv
	if opts.LogWriter != nil {
		cmd.Stdout = opts.LogWriter
		cmd.Stderr = opts.LogWriter
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start process: %w", err)
	}

	probeTimeout := opts.ProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = 5 * time.Second
	}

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
		LogWriter:     opts.LogWriter,
		cmd:           cmd,
	}
	s.instances[opts.ID] = inst

	// Active health check probe
	if err := s.probeHealth(ctx, port, probeTimeout); err != nil {
		// Probe failed: kill process and abort
		inst.State = StateCrashed
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return nil, fmt.Errorf("%w: %v", ErrHealthCheckFail, err)
	}

	inst.State = StateHealthy

	// Monitor process for crashes
	go s.monitorProcess(inst)

	return inst, nil
}

// Swap executes a zero-downtime blue/green deployment swap for a project.
func (s *Supervisor) Swap(ctx context.Context, opts StartOptions, onSwap func(newPort int) error) (*Instance, error) {
	// 1. Identify previous healthy instance for project
	var oldInst *Instance
	s.mu.RLock()
	for _, inst := range s.instances {
		if inst.ProjectID == opts.ProjectID && inst.State == StateHealthy {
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
		inst.stopOnce.Do(func() {
			inst.mu.Lock()
			inst.State = StateStopped
			inst.mu.Unlock()

			if inst.cmd != nil && inst.cmd.Process != nil {
				_ = inst.cmd.Process.Signal(syscall.SIGTERM)

				done := make(chan struct{})
				go func() {
					_ = inst.cmd.Wait()
					close(done)
				}()

				select {
				case <-done:
				case <-time.After(drainTimeout):
					_ = inst.cmd.Process.Kill()
				}
			}
		})
	}()
}

func (s *Supervisor) monitorProcess(inst *Instance) {
	_ = inst.cmd.Wait()

	inst.mu.Lock()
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

	cmd := exec.Command(inst.CmdPath)
	cmdEnv := os.Environ()
	cmdEnv = append(cmdEnv, fmt.Sprintf("PORT=%d", inst.Port))
	for k, v := range inst.Env {
		cmdEnv = append(cmdEnv, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = cmdEnv
	if inst.LogWriter != nil {
		cmd.Stdout = inst.LogWriter
		cmd.Stderr = inst.LogWriter
	}

	if err := cmd.Start(); err != nil {
		inst.mu.Lock()
		inst.State = StateCrashed
		inst.mu.Unlock()
		return
	}

	inst.mu.Lock()
	inst.cmd = cmd
	inst.PID = cmd.Process.Pid
	inst.State = StateHealthy
	inst.mu.Unlock()

	go s.monitorProcess(inst)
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

	if inst.PID <= 0 || inst.State != StateHealthy {
		return 0, nil
	}

	rssMB, err := ReadProcessMemoryMB(inst.PID)
	if err != nil {
		return 0, nil // ignore if /proc is not available in sandbox
	}

	if inst.MemoryLimitMB > 0 && rssMB > inst.MemoryLimitMB {
		_ = s.Stop(inst.ID)
		inst.mu.Lock()
		inst.State = StateCrashed
		inst.mu.Unlock()
		return rssMB, fmt.Errorf("%w: memory usage %dMB exceeds limit %dMB", ErrQuotaExceeded, rssMB, inst.MemoryLimitMB)
	}

	return rssMB, nil
}

// Stop gracefully shuts down a process.
func (s *Supervisor) Stop(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	inst, ok := s.instances[id]
	if !ok {
		return ErrProcessNotFound
	}

	inst.stopOnce.Do(func() {
		inst.mu.Lock()
		inst.State = StateStopped
		inst.mu.Unlock()

		if inst.cmd != nil && inst.cmd.Process != nil {
			_ = inst.cmd.Process.Kill()
		}
	})
	return nil
}

// GetInstance retrieves an instance by ID.
func (s *Supervisor) GetInstance(id string) (*Instance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	inst, ok := s.instances[id]
	if !ok {
		return nil, ErrProcessNotFound
	}
	return inst, nil
}

// ListInstances returns all managed instances.
func (s *Supervisor) ListInstances() []*Instance {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var list []*Instance
	for _, inst := range s.instances {
		list = append(list, inst)
	}
	return list
}
