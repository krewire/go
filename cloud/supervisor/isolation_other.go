//go:build !unix

package supervisor

import (
	"os"
	"os/exec"
	"syscall"
)

func configureProcess(_ *exec.Cmd, _ Isolation) {}

func signalProcess(p *os.Process, sig syscall.Signal) error {
	if p == nil {
		return nil
	}
	if sig == syscall.SIGKILL {
		return p.Kill()
	}
	return p.Signal(sig)
}
