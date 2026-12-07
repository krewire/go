//go:build !linux

package supervisor

import (
	"fmt"
	"io"
	"os/exec"
	"runtime"
)

type sandboxLaunch struct {
	ID        string
	Binary    string
	Env       map[string]string
	Port      int
	LogWriter io.Writer
	Probe     bool
}

// The namespace sandbox needs Linux user, mount, PID and network
// namespaces, cgroup v2 and seccomp. On every other OS strict_enforced is
// refused at startup.
func preflightSandbox(Isolation) error {
	return fmt.Errorf("the namespace sandbox requires Linux (this host is %s)", runtime.GOOS)
}

func startSandboxed(Isolation, sandboxLaunch) (*exec.Cmd, sandboxRuntime, error) {
	return nil, nil, ErrMissingIsolationPrerequisites
}
