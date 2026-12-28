//go:build !unix

package sandbox

import "os/exec"

// Without POSIX process groups the standard library can only signal the
// direct child; descendants are not guaranteed to be terminated. Windows Job
// Objects would need golang.org/x/sys and are out of scope for the minimal-dependency
// core.

func setProcessGroup(*exec.Cmd) {}

func terminateGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

func killGroup(cmd *exec.Cmd) {
	if cmd.ProcessState == nil {
		_ = cmd.Process.Kill()
	}
}
