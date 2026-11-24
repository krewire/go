//go:build unix

package supervisor

import (
	"os"
	"os/exec"
	"syscall"
)

// configureProcess puts the workload in its own process group, so signals
// reach any children it spawns, and switches to the isolation credential
// when the server runs as root.
func configureProcess(cmd *exec.Cmd, iso Isolation) {
	attr := &syscall.SysProcAttr{Setpgid: true}
	if iso.switchUser() {
		// An empty Groups slice clears root's supplementary groups.
		attr.Credential = &syscall.Credential{Uid: iso.UID, Gid: iso.GID, Groups: []uint32{}}
	}
	cmd.SysProcAttr = attr
}

// signalProcess signals the workload's whole process group, falling back to
// the process itself if the group signal fails.
func signalProcess(p *os.Process, sig syscall.Signal) error {
	if p == nil {
		return nil
	}
	if err := syscall.Kill(-p.Pid, sig); err == nil {
		return nil
	}
	return p.Signal(sig)
}
