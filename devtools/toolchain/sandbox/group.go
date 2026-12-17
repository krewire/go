package sandbox

import (
	"errors"
	"os/exec"
)

// Run covers one-shot executions. A long-lived child that speaks a protocol
// over its pipes (an MCP stdio server) keeps its own *exec.Cmd and uses
// StartGroup, TerminateGroup and KillGroup to get the same descendant control.
// The caller still owns the environment, working directory, and deadlines.

// StartGroup starts cmd as the leader of a new process group (Unix). cmd.Env
// must be non-nil: a nil Env would inherit the whole parent environment.
func StartGroup(cmd *exec.Cmd) error {
	if cmd.Env == nil {
		return errors.Join(ErrInvalidSpec, errors.New("sandbox: explicit environment is required"))
	}
	setProcessGroup(cmd)
	return cmd.Start()
}

// TerminateGroup asks the process group started by StartGroup to stop
// (SIGTERM). Without process groups it kills the direct child.
func TerminateGroup(cmd *exec.Cmd) { terminateGroup(cmd) }

// KillGroup kills every process left in the group, including after the leader
// has exited. Without process groups it kills the direct child if it runs.
func KillGroup(cmd *exec.Cmd) { killGroup(cmd) }
