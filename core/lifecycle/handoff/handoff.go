// Package handoff passes listening sockets to a successor process for
// zero-downtime restarts (contracts HAND-* and architecture.md §5 in
// docs/foundation/runtime-architecture.md).
//
// Protocol: the predecessor starts the successor with the listening sockets
// as inherited descriptors (fd 3..n, names in KREWIRE_HANDOFF_FDS) plus one
// end of a Unix socketpair (fd number in KREWIRE_HANDOFF_READY). The
// successor reopens its sockets with Listen, starts serving, and calls Ready.
// Only then does the predecessor stop accepting and drain. If the successor
// exits or misses the deadline, the predecessor keeps serving.
//
// Two shapes share the protocol: self-upgrade (Upgrade re-executes the
// current binary) and master-child (a Runner owns the sockets and swaps
// child processes, as `krew dev` does). Descriptors can also be sent to an
// unrelated process with SendFiles / ReceiveFiles (SCM_RIGHTS).
//
// On non-Unix platforms Start, Upgrade, SendFiles and ReceiveFiles return
// ErrUnsupported, and Runner.Reload falls back to stop-then-start.
package handoff

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Environment variables of the protocol.
const (
	EnvFDs   = "KREWIRE_HANDOFF_FDS"
	EnvReady = "KREWIRE_HANDOFF_READY"
)

// Errors.
var (
	ErrUnsupported = errors.New("handoff: socket handoff is not supported on this platform")
	ErrNotReady    = errors.New("handoff: successor did not become ready")
)

// Listener is a named listening socket to pass to a successor.
type Listener struct {
	Name string
	File *os.File
}

// FileOf duplicates the descriptor of ln (TCP or Unix listener).
//
// Prefer it to (*net.TCPListener).File: a file from File switches the shared
// socket to blocking mode when its Fd method is called (os/exec does so),
// which can leave the predecessor's accept loop stuck in a blocking
// accept(2) that takes a connection after the handoff.
func FileOf(name string, ln net.Listener) (Listener, error) {
	f, err := dupListener(name, ln)
	return Listener{Name: name, File: f}, err
}

var (
	regMu    sync.Mutex
	registry []namedListener
)

type namedListener struct {
	name string
	ln   net.Listener
}

// Listen returns the socket named name inherited from a predecessor, or a
// new one from net.Listen. Either way it is registered for Upgrade.
func Listen(name, network, addr string) (net.Listener, error) {
	if strings.ContainsAny(name, ",=") || name == "" {
		return nil, fmt.Errorf("handoff: invalid listener name %q", name)
	}
	ln, ok, err := inherited(name)
	if err != nil {
		return nil, err
	}
	if !ok {
		if ln, err = net.Listen(network, addr); err != nil {
			return nil, err
		}
	}
	regMu.Lock()
	registry = append(registry, namedListener{name, ln})
	regMu.Unlock()
	return ln, nil
}

// Registered duplicates the descriptors of every socket opened with Listen.
// The caller owns (and must close) the returned files.
func Registered() ([]Listener, error) {
	regMu.Lock()
	defer regMu.Unlock()
	var out []Listener
	for _, r := range registry {
		l, err := FileOf(r.name, r.ln)
		if err != nil {
			closeAll(out)
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

func closeAll(ls []Listener) {
	for _, l := range ls {
		l.File.Close()
	}
}

// Child is a started successor process.
type Child struct {
	Cmd *exec.Cmd
	// ReadyIn is the time from Start to the readiness signal.
	ReadyIn time.Duration
	exited  chan struct{}
	err     error
}

func watch(cmd *exec.Cmd) *Child {
	c := &Child{Cmd: cmd, exited: make(chan struct{})}
	go func() { c.err = cmd.Wait(); close(c.exited) }()
	return c
}

// Exited is closed when the process has exited; Err then holds Wait's result.
func (c *Child) Exited() <-chan struct{} { return c.exited }

// Err returns the exit error after Exited is closed.
func (c *Child) Err() error { return c.err }

// Stop asks the process to drain (SIGTERM on Unix) and kills it if it has
// not exited within grace.
func (c *Child) Stop(grace time.Duration) error {
	select {
	case <-c.exited:
		return nil
	default:
	}
	if err := terminate(c.Cmd.Process); err != nil {
		c.Cmd.Process.Kill()
	}
	select {
	case <-c.exited:
	case <-time.After(grace):
		c.Cmd.Process.Kill()
		<-c.exited
	}
	return nil
}

// Upgrade re-executes the current binary with the same arguments, passing
// every socket opened with Listen, and returns once the successor is ready.
// The caller then stops accepting (e.g. http.Server.Shutdown) and exits.
func Upgrade(ctx context.Context) (*Child, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ls, err := Registered()
	if err != nil {
		return nil, err
	}
	defer closeAll(ls)
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return Start(ctx, cmd, ls)
}

// protocolEnv returns env without protocol variables plus the given ones.
func protocolEnv(env []string, extra ...string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+len(extra))
	for _, kv := range env {
		if !strings.HasPrefix(kv, EnvFDs+"=") && !strings.HasPrefix(kv, EnvReady+"=") {
			out = append(out, kv)
		}
	}
	return append(out, extra...)
}
