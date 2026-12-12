//go:build !unix

package handoff

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
)

func inherited(string) (net.Listener, bool, error) { return nil, false, nil }

// IsSuccessor is always false without Unix descriptor inheritance.
func IsSuccessor() bool { return false }

// Ready is a no-op on non-Unix platforms.
func Ready() error { return nil }

// Start is unsupported; Runner.Reload falls back to stop-then-start.
func Start(context.Context, *exec.Cmd, []Listener) (*Child, error) { return nil, ErrUnsupported }

func terminate(p *os.Process) error { return p.Kill() }

func dupListener(name string, ln net.Listener) (*os.File, error) {
	fl, ok := ln.(interface{ File() (*os.File, error) })
	if !ok {
		return nil, fmt.Errorf("handoff: %s: listener %T has no descriptor", name, ln)
	}
	return fl.File()
}

// SendFiles is unsupported on non-Unix platforms.
func SendFiles(*net.UnixConn, ...*os.File) error { return ErrUnsupported }

// ReceiveFiles is unsupported on non-Unix platforms.
func ReceiveFiles(*net.UnixConn, int) ([]*os.File, error) { return nil, ErrUnsupported }
