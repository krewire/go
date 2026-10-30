package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrProcessNotFound = errors.New("process not found")
	ErrHealthCheckFail = errors.New("health check probe failed")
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
	ID        string
	ProjectID string
	CmdPath   string
	Port      int
	PID       int
	State     ProcessState
	StartedAt time.Time
	Restarts  int

	cmd      *exec.Cmd
	stopOnce sync.Once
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
	s.mu.Lock()
	defer s.mu.Unlock()

	// If already running, return existing
	if inst, ok := s.instances[id]; ok && inst.State == StateHealthy {
		return inst, nil
	}

	port, err := s.allocatePort()
	if err != nil {
		return nil, fmt.Errorf("failed to allocate port: %w", err)
	}

	cmd := exec.Command(binaryPath)
	cmdEnv := os.Environ()
	cmdEnv = append(cmdEnv, fmt.Sprintf("PORT=%d", port))
	for k, v := range env {
		cmdEnv = append(cmdEnv, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = cmdEnv

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start process: %w", err)
	}

	inst := &Instance{
		ID:        id,
		ProjectID: projectID,
		CmdPath:   binaryPath,
		Port:      port,
		PID:       cmd.Process.Pid,
		State:     StateStarting,
		StartedAt: time.Now().UTC(),
		cmd:       cmd,
	}
	s.instances[id] = inst

	// Background monitor for crashes
	go s.monitorProcess(inst)

	// Quick health probe check
	if err := s.probeHealth(ctx, port, 3*time.Second); err != nil {
		inst.State = StateStarting // still mark starting if probe timed out, or healthy if succeeded
	} else {
		inst.State = StateHealthy
	}

	return inst, nil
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

		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
		if err == nil {
			_ = resp.Body.Close()
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ErrHealthCheckFail
}

func (s *Supervisor) monitorProcess(inst *Instance) {
	_ = inst.cmd.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()

	if inst.State != StateStopped {
		inst.State = StateCrashed
	}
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
		inst.State = StateStopped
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
