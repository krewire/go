//go:build unix

package handoff

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	inheritOnce sync.Once
	inheritMu   sync.Mutex
	inheritFDs  map[string]*os.File
)

// loadInherited consumes EnvFDs once. Inherited descriptors are marked
// close-on-exec so they never leak into unrelated grandchildren.
func loadInherited() {
	inheritOnce.Do(func() {
		inheritFDs = map[string]*os.File{}
		v, ok := os.LookupEnv(EnvFDs)
		if !ok {
			return
		}
		os.Unsetenv(EnvFDs)
		for i, name := range strings.Split(v, ",") {
			if name == "" {
				continue
			}
			fd := 3 + i
			syscall.CloseOnExec(fd)
			inheritFDs[name] = os.NewFile(uintptr(fd), name)
		}
	})
}

func inherited(name string) (net.Listener, bool, error) {
	loadInherited()
	inheritMu.Lock()
	f, ok := inheritFDs[name]
	delete(inheritFDs, name)
	inheritMu.Unlock()
	if !ok {
		return nil, false, nil
	}
	ln, err := net.FileListener(f)
	f.Close()
	if err != nil {
		return nil, false, fmt.Errorf("handoff: inherited %s: %w", name, err)
	}
	return ln, true, nil
}

// IsSuccessor reports whether this process was started by Start.
func IsSuccessor() bool {
	_, ok := os.LookupEnv(EnvReady)
	return ok
}

var readyOnce sync.Once

// Ready tells the predecessor that this process is accepting. Call it after
// every Listen. It is a no-op when the process was not started by Start.
func Ready() error {
	var err error
	readyOnce.Do(func() {
		v, ok := os.LookupEnv(EnvReady)
		if !ok {
			return
		}
		os.Unsetenv(EnvReady)
		fd, perr := strconv.Atoi(v)
		if perr != nil {
			err = fmt.Errorf("handoff: bad %s=%q", EnvReady, v)
			return
		}
		f := os.NewFile(uintptr(fd), "handoff-ready")
		_, err = f.WriteString("ready\n")
		f.Close()
	})
	return err
}

// Start launches cmd as a successor that inherits ls and blocks until it
// signals readiness, exits, or ctx is done; in the last two cases the
// successor is killed and ErrNotReady (or ctx.Err) is returned.
func Start(ctx context.Context, cmd *exec.Cmd, ls []Listener) (*Child, error) {
	begin := time.Now()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(fds[0])
	syscall.CloseOnExec(fds[1]) // ExtraFiles dups it without the flag
	mine, theirs := os.NewFile(uintptr(fds[0]), "handoff-ready"), os.NewFile(uintptr(fds[1]), "handoff-ready")
	names := make([]string, len(ls))
	files := make([]*os.File, 0, len(ls)+1+len(cmd.ExtraFiles))
	for i, l := range ls {
		if strings.ContainsAny(l.Name, ",=") || l.Name == "" {
			mine.Close()
			theirs.Close()
			return nil, fmt.Errorf("handoff: invalid listener name %q", l.Name)
		}
		names[i] = l.Name
		files = append(files, l.File)
	}
	files = append(files, theirs)
	cmd.ExtraFiles = append(files, cmd.ExtraFiles...)
	cmd.Env = protocolEnv(cmd.Env, EnvFDs+"="+strings.Join(names, ","), EnvReady+"="+strconv.Itoa(3+len(ls)))
	err = cmd.Start()
	// Defence for files obtained from net's File methods: os.StartProcess
	// calls Fd, which switches those to blocking mode (see FileOf).
	for _, l := range ls {
		setNonblock(l.File)
	}
	theirs.Close()
	if err != nil {
		mine.Close()
		return nil, err
	}
	child := watch(cmd)
	conn, err := net.FileConn(mine)
	mine.Close()
	if err != nil {
		cmd.Process.Kill()
		return nil, err
	}
	defer conn.Close()
	result := make(chan error, 1)
	go func() {
		buf := make([]byte, len("ready\n"))
		_, err := io.ReadFull(conn, buf)
		if err == nil && string(buf) != "ready\n" {
			err = fmt.Errorf("unexpected readiness message %q", buf)
		}
		result <- err
	}()
	select {
	case err = <-result:
		if err != nil {
			err = fmt.Errorf("%w: %v", ErrNotReady, err)
		}
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		cmd.Process.Kill()
		<-child.exited
		return nil, err
	}
	child.ReadyIn = time.Since(begin)
	return child, nil
}

func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

// dupListener duplicates ln's descriptor into a plain *os.File whose Fd
// method leaves the socket in non-blocking mode.
func dupListener(name string, ln net.Listener) (*os.File, error) {
	sc, ok := ln.(syscall.Conn)
	if !ok {
		return nil, fmt.Errorf("handoff: %s: listener %T has no descriptor", name, ln)
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return nil, err
	}
	nfd, derr := -1, error(nil)
	err = rc.Control(func(fd uintptr) {
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		if nfd, derr = syscall.Dup(int(fd)); derr == nil {
			syscall.CloseOnExec(nfd)
		}
	})
	if err == nil {
		err = derr
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(nfd), name), nil
}

// rawFD returns f's descriptor without File.Fd's switch to blocking mode.
func rawFD(f *os.File) (int, error) {
	rc, err := f.SyscallConn()
	if err != nil {
		return -1, err
	}
	fd := -1
	if err := rc.Control(func(u uintptr) { fd = int(u) }); err != nil {
		return -1, err
	}
	return fd, nil
}

func setNonblock(f *os.File) {
	if fd, err := rawFD(f); err == nil {
		syscall.SetNonblock(fd, true)
	}
}

// SendFiles sends descriptors over a Unix domain socket (SCM_RIGHTS).
func SendFiles(c *net.UnixConn, files ...*os.File) error {
	fds := make([]int, len(files))
	for i, f := range files {
		fd, err := rawFD(f)
		if err != nil {
			return err
		}
		fds[i] = fd
	}
	_, _, err := c.WriteMsgUnix([]byte{byte(len(files))}, syscall.UnixRights(fds...), nil)
	return err
}

// ReceiveFiles receives up to max descriptors sent with SendFiles. The
// returned files are close-on-exec.
func ReceiveFiles(c *net.UnixConn, max int) ([]*os.File, error) {
	oob := make([]byte, syscall.CmsgSpace(4*max))
	_, oobn, _, _, err := c.ReadMsgUnix(make([]byte, 1), oob)
	if err != nil {
		return nil, err
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
	if err != nil {
		return nil, err
	}
	var out []*os.File
	for i := range msgs {
		fds, err := syscall.ParseUnixRights(&msgs[i])
		if err != nil {
			return nil, err
		}
		for _, fd := range fds {
			syscall.CloseOnExec(fd)
			out = append(out, os.NewFile(uintptr(fd), "scm-rights"))
		}
	}
	return out, nil
}
