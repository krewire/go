//go:build linux

package supervisor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"pkg.krewire.com/go/cloud/supervisor/internal/unix"
)

// sandboxEgressPort is the loopback port of the in-sandbox egress relay
// (HTTP_PROXY). sandboxEgressAltPort is used when the workload's PORT is
// the same number.
const (
	sandboxEgressPort    = 3128
	sandboxEgressAltPort = 3129
)

// sandboxIDs returns the host UID and GID that uid/gid 0 inside the sandbox
// map to. A root server must map to an explicit unprivileged UID
// (CLOUD_WORKLOAD_UID); an unprivileged server maps to itself.
func sandboxIDs(iso Isolation) (uid, gid uint32, err error) {
	if os.Geteuid() == 0 {
		if !iso.RunAs || iso.UID == 0 || iso.GID == 0 {
			return 0, 0, fmt.Errorf("a root server must set %s (and %s) to an unprivileged ID for sandboxed workloads", EnvWorkloadUID, EnvWorkloadGID)
		}
		return iso.UID, iso.GID, nil
	}
	return uint32(os.Getuid()), uint32(os.Getgid()), nil
}

func sandboxStateDir(p *SandboxPolicy) string {
	if p.StateDir != "" {
		return p.StateDir
	}
	return filepath.Join(os.TempDir(), "krewire-sandbox-"+strconv.Itoa(os.Geteuid()))
}

// ensureStateDir creates the state directory or checks that an existing
// one belongs to the server and is not writable by anyone else, so another
// local user cannot plant sockets or symlinks in it.
func ensureStateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o711); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Geteuid() || fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("sandbox state directory %s must be a directory owned by uid %d and not group/world-writable", dir, os.Geteuid())
	}
	return nil
}

// --- cgroup v2 -----------------------------------------------------------

var (
	cgroupMu    sync.Mutex
	cgroupTrees = map[string]string{} // CgroupRoot setting -> workloads dir
)

const cgroupFS = "/sys/fs/cgroup"

func isCgroup2(dir string) bool {
	var st unix.Statfs_t
	return unix.Statfs(dir, &st) == nil && st.Type == unix.CGROUP2_SUPER_MAGIC
}

func enableControllers(dir string) error {
	avail, err := os.ReadFile(filepath.Join(dir, "cgroup.controllers"))
	if err != nil {
		return err
	}
	have := strings.Fields(string(avail))
	for _, c := range []string{"cpu", "memory", "pids"} {
		found := false
		for _, h := range have {
			found = found || h == c
		}
		if !found {
			return fmt.Errorf("cgroup controller %q is not delegated to %s", c, dir)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup.subtree_control"), []byte("+cpu +memory +pids"), 0); err != nil {
		return fmt.Errorf("enable controllers in %s: %w", dir, err)
	}
	return nil
}

// workloadCgroupParent returns the directory under which workload cgroups
// are created, setting it up on first use. With an explicit root, that root
// must be a delegated cgroup v2 directory without processes of its own.
// Otherwise the server delegates its own cgroup: it moves itself into a
// "krewire-server" leaf (cgroup v2 forbids processes in a cgroup whose
// controllers are enabled for children) and creates "krewire-workloads".
func workloadCgroupParent(root string) (string, error) {
	cgroupMu.Lock()
	defer cgroupMu.Unlock()
	if dir, ok := cgroupTrees[root]; ok {
		return dir, nil
	}
	var dir string
	if root != "" {
		if !isCgroup2(root) {
			return "", fmt.Errorf("%s is not a cgroup v2 directory", root)
		}
		if err := enableControllers(root); err != nil {
			return "", err
		}
		dir = root
	} else {
		own, err := ownCgroup()
		if err != nil {
			return "", err
		}
		if !isCgroup2(own) {
			return "", fmt.Errorf("cgroup v2 is not mounted at %s", cgroupFS)
		}
		parent := own
		if filepath.Base(own) != "krewire-server" {
			leaf := filepath.Join(own, "krewire-server")
			if err := os.Mkdir(leaf, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return "", fmt.Errorf("create %s (set %s to a delegated cgroup): %w", leaf, EnvSandboxCgroupRoot, err)
			}
			if err := os.WriteFile(filepath.Join(leaf, "cgroup.procs"), []byte(strconv.Itoa(os.Getpid())), 0); err != nil {
				return "", fmt.Errorf("move server into %s: %w", leaf, err)
			}
		} else {
			parent = filepath.Dir(own)
		}
		if err := enableControllers(parent); err != nil {
			return "", fmt.Errorf("%w (other processes in the server's cgroup? set %s)", err, EnvSandboxCgroupRoot)
		}
		dir = filepath.Join(parent, "krewire-workloads")
		if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		if err := enableControllers(dir); err != nil {
			return "", err
		}
	}
	cgroupTrees[root] = dir
	return dir, nil
}

func ownCgroup() (string, error) {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if p, ok := strings.CutPrefix(line, "0::"); ok {
			return filepath.Join(cgroupFS, filepath.Clean("/"+p)), nil
		}
	}
	return "", errors.New("server is not in a cgroup v2 hierarchy")
}

func createWorkloadCgroup(p *SandboxPolicy, name string) (string, error) {
	parent, err := workloadCgroupParent(p.CgroupRoot)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(parent, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	writes := []struct{ file, value string }{
		{"memory.max", strconv.FormatUint(p.MemoryMB*1024*1024, 10)},
		{"pids.max", strconv.FormatUint(p.PIDs, 10)},
		{"cpu.max", strconv.FormatUint(p.CPUPercent*1000, 10) + " 100000"},
		// An OOM kills the whole sandbox, not one random process in it.
		{"memory.oom.group", "1"},
	}
	for _, w := range writes {
		if err := os.WriteFile(filepath.Join(dir, w.file), []byte(w.value), 0); err != nil {
			_ = os.Remove(dir)
			return "", fmt.Errorf("set %s: %w", w.file, err)
		}
	}
	// No swap: memory.max is the real ceiling. Absent without swap accounting.
	_ = os.WriteFile(filepath.Join(dir, "memory.swap.max"), []byte("0"), 0)
	return dir, nil
}

// removeCgroup kills whatever is left in the cgroup and removes it.
func removeCgroup(dir string) {
	if dir == "" {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "cgroup.kill"), []byte("1"), 0)
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := os.Remove(dir)
		if err == nil || errors.Is(err, os.ErrNotExist) || time.Now().After(deadline) {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("sandbox: cannot remove cgroup %s: %v", dir, err)
			}
			return
		}
		// Kernels without cgroup.kill: signal each remaining process.
		if b, rerr := os.ReadFile(filepath.Join(dir, "cgroup.procs")); rerr == nil {
			for _, f := range strings.Fields(string(b)) {
				if pid, _ := strconv.Atoi(f); pid > 0 {
					_ = unix.Kill(pid, unix.SIGKILL)
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readCgroupUint(dir, file string) uint64 {
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v
}

func readCgroupKey(dir, file, key string) uint64 {
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, " "); ok && k == key {
			n, _ := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
			return n
		}
	}
	return 0
}

// --- host side of a running sandbox --------------------------------------

type linuxSandbox struct {
	policy  SandboxPolicy
	dir     string // control directory; the sandbox root is dir/root
	cgroup  string
	ingress net.Listener // host TCP listener on 127.0.0.1:port
	egress  net.Listener // Unix listener of the egress proxy
	proxy   *EgressProxy
	pid     int

	mu     sync.Mutex
	closed bool
	last   Usage
}

func (sb *linuxSandbox) usage() Usage {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.closed {
		return sb.last
	}
	u := Usage{
		Profile:            ProfileNamespaceSandbox,
		PID:                sb.pid,
		MemoryCurrentBytes: readCgroupUint(sb.cgroup, "memory.current"),
		MemoryPeakBytes:    readCgroupUint(sb.cgroup, "memory.peak"),
		MemoryLimitBytes:   readCgroupUint(sb.cgroup, "memory.max"),
		OOMKills:           readCgroupKey(sb.cgroup, "memory.events", "oom_kill"),
		PIDsCurrent:        readCgroupUint(sb.cgroup, "pids.current"),
		PIDsLimit:          readCgroupUint(sb.cgroup, "pids.max"),
		PIDsLimitHits:      readCgroupKey(sb.cgroup, "pids.events", "max"),
		CPUUsageUsec:       readCgroupKey(sb.cgroup, "cpu.stat", "usage_usec"),
		CPUThrottledUsec:   readCgroupKey(sb.cgroup, "cpu.stat", "throttled_usec"),
		CPULimitPercent:    sb.policy.CPUPercent,
		TmpLimitBytes:      sb.policy.TmpMB * 1024 * 1024,
	}
	if b, err := os.ReadFile(filepath.Join(sb.dir, tmpUsageFileName)); err == nil {
		u.TmpUsedBytes, _ = strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	}
	if sb.proxy != nil {
		u.EgressAllowed, u.EgressDenied = sb.proxy.Counts()
	}
	sb.last = u
	return u
}

func (sb *linuxSandbox) close() {
	sb.usage() // keep the final counters observable after cleanup
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.closed {
		return
	}
	sb.closed = true
	if sb.ingress != nil {
		_ = sb.ingress.Close()
	}
	if sb.egress != nil {
		_ = sb.egress.Close()
	}
	removeCgroup(sb.cgroup)
	if sb.dir != "" {
		// The sandbox root tmpfs lived in the sandbox's own mount
		// namespace, so only the empty mount point is left here.
		_ = os.RemoveAll(sb.dir)
	}
}

// sandboxLaunch describes one sandboxed start.
type sandboxLaunch struct {
	ID        string
	Binary    string
	Env       map[string]string
	Port      int
	LogWriter io.Writer
	Probe     bool
}

// startSandboxed starts the sandbox init for one workload. The returned
// command is the init process (PID 1 of the sandbox, in its own process
// group); killing it tears down the whole PID namespace.
func startSandboxed(iso Isolation, l sandboxLaunch) (*exec.Cmd, sandboxRuntime, error) {
	pol := iso.Sandbox
	if pol == nil {
		return nil, nil, ErrMissingIsolationPrerequisites
	}
	uid, gid, err := sandboxIDs(iso)
	if err != nil {
		return nil, nil, err
	}
	sb := &linuxSandbox{policy: *pol}
	ok := false
	defer func() {
		if !ok {
			sb.close()
		}
	}()

	state := sandboxStateDir(pol)
	if err := ensureStateDir(state); err != nil {
		return nil, nil, err
	}
	if sb.dir, err = os.MkdirTemp(state, "s"); err != nil {
		return nil, nil, err
	}
	if err := os.Mkdir(filepath.Join(sb.dir, "root"), 0o755); err != nil {
		return nil, nil, err
	}
	if os.Geteuid() == 0 {
		for _, p := range []string{sb.dir, filepath.Join(sb.dir, "root")} {
			if err := os.Chown(p, int(uid), int(gid)); err != nil {
				return nil, nil, err
			}
		}
	}

	if sb.cgroup, err = createWorkloadCgroup(pol, filepath.Base(sb.dir)); err != nil {
		return nil, nil, fmt.Errorf("cgroup: %w", err)
	}
	cgfd, err := os.Open(sb.cgroup)
	if err != nil {
		return nil, nil, err
	}
	defer cgfd.Close()

	spec := sandboxSpec{
		Probe:  l.Probe,
		TmpMB:  pol.TmpMB,
		Limits: iso.Limits,
		CtlDir: sb.dir,
	}
	var childFiles []*os.File
	defer func() {
		for _, f := range childFiles {
			if f != nil {
				_ = f.Close()
			}
		}
	}()

	var ingressFile *os.File
	if !l.Probe {
		spec.Binary = l.Binary
		spec.Port = l.Port
		env := map[string]string{}
		for k, v := range l.Env {
			env[k] = v
		}
		if len(pol.EgressAllow) > 0 {
			spec.EgressPort = sandboxEgressPort
			if l.Port == sandboxEgressPort {
				spec.EgressPort = sandboxEgressAltPort
			}
			proxyURL := "http://127.0.0.1:" + strconv.Itoa(spec.EgressPort)
			for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
				env[k] = proxyURL
			}
			env["NO_PROXY"], env["no_proxy"] = "localhost,127.0.0.1", "localhost,127.0.0.1"
		}
		host := []string{"PATH=/app", "HOME=/tmp", "TMPDIR=/tmp"}
		for _, kv := range hostEnv() {
			if k, _, _ := strings.Cut(kv, "="); k == "TZ" || k == "LANG" {
				host = append(host, kv)
			}
		}
		spec.Env = WorkloadEnv(host, env, l.Port, "")

		ul, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(sb.dir, ingressSocketName), Net: "unix"})
		if err != nil {
			return nil, nil, fmt.Errorf("ingress socket: %w", err)
		}
		ul.SetUnlinkOnClose(false)
		ingressFile, err = ul.File()
		_ = ul.Close()
		if err != nil {
			return nil, nil, err
		}
		childFiles = append(childFiles, ingressFile)
		if os.Geteuid() == 0 {
			_ = os.Chown(filepath.Join(sb.dir, ingressSocketName), int(uid), int(gid))
		}

		if sb.ingress, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(l.Port))); err != nil {
			return nil, nil, fmt.Errorf("ingress port: %w", err)
		}
		sock := filepath.Join(sb.dir, ingressSocketName)
		go relay(sb.ingress, func() (net.Conn, error) { return net.Dial("unix", sock) })

		if len(pol.EgressAllow) > 0 {
			egPath := filepath.Join(sb.dir, egressSocketName)
			if sb.egress, err = net.Listen("unix", egPath); err != nil {
				return nil, nil, fmt.Errorf("egress socket: %w", err)
			}
			if err := os.Chmod(egPath, 0o666); err != nil {
				return nil, nil, err
			}
			id := l.ID
			sb.proxy = &EgressProxy{Rules: pol.EgressAllow, Logf: func(f string, a ...any) {
				log.Printf("sandbox %s: "+f, append([]any{id}, a...)...)
			}}
			go func() { _ = sb.proxy.Serve(sb.egress) }()
		}
	}

	ctl, err := os.Open(sb.dir)
	if err != nil {
		return nil, nil, err
	}
	childFiles = append(childFiles, ctl)
	if !l.Probe {
		if err := copyExecutable(l.Binary, filepath.Join(sb.dir, workloadCopyName)); err != nil {
			return nil, nil, fmt.Errorf("copy workload binary: %w", err)
		}
	}

	js, err := json.Marshal(spec)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command("/proc/self/exe")
	cmd.Args = []string{sandboxInitArg0}
	cmd.Env = []string{sandboxInitEnv + "=1", sandboxSpecEnv + "=" + string(js)}
	cmd.ExtraFiles = []*os.File{ingressFile, ctl} // fds 3 and 4
	if l.LogWriter != nil {
		cmd.Stdout, cmd.Stderr = l.LogWriter, l.LogWriter
	}
	root := os.Geteuid() == 0
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWPID |
			syscall.CLONE_NEWNET | syscall.CLONE_NEWIPC | syscall.CLONE_NEWUTS | syscall.CLONE_NEWCGROUP,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: int(uid), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: int(gid), Size: 1}},
		// A root server clears its supplementary groups in the child; an
		// unprivileged one cannot call setgroups in a user namespace.
		GidMappingsEnableSetgroups: root,
		Credential:                 &syscall.Credential{Uid: 0, Gid: 0, Groups: []uint32{}, NoSetGroups: !root},
		Setpgid:                    true,
		Pdeathsig:                  syscall.SIGKILL,
		UseCgroupFD:                true,
		CgroupFD:                   int(cgfd.Fd()),
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start sandbox: %w", err)
	}
	sb.pid = cmd.Process.Pid
	ok = true
	return cmd, sb, nil
}

// preflightSandbox verifies that this host can enforce the sandbox policy:
// static checks first, then a real probe sandbox that checks its own
// boundary from inside (see probeSandbox).
func preflightSandbox(iso Isolation) error {
	if !seccompSupported {
		return fmt.Errorf("no seccomp filter for %s", runtime.GOARCH)
	}
	if _, _, err := sandboxIDs(iso); err != nil {
		return err
	}
	if _, err := os.Stat("/proc/self/ns/user"); err != nil {
		return fmt.Errorf("user namespaces unavailable: %w", err)
	}
	if b, err := os.ReadFile("/proc/sys/user/max_user_namespaces"); err == nil && strings.TrimSpace(string(b)) == "0" {
		return errors.New("user namespaces are disabled (user.max_user_namespaces=0)")
	}
	if _, _, errno := syscall.AllThreadsSyscall(unix.SYS_PRCTL, unix.PR_GET_NO_NEW_PRIVS, 0, 0); errno == syscall.ENOTSUP {
		return errors.New("the server binary must be built with CGO_ENABLED=0")
	}
	if _, err := workloadCgroupParent(iso.Sandbox.CgroupRoot); err != nil {
		return fmt.Errorf("cgroup v2: %w", err)
	}

	var out bytes.Buffer
	cmd, sb, err := startSandboxed(iso, sandboxLaunch{ID: "preflight", Probe: true, LogWriter: &out})
	if err != nil {
		if b, rerr := os.ReadFile("/proc/sys/kernel/apparmor_restrict_unprivileged_userns"); rerr == nil &&
			strings.TrimSpace(string(b)) == "1" && os.Geteuid() != 0 {
			err = fmt.Errorf("%w (unprivileged user namespaces are restricted by AppArmor: "+
				"run the server as root with %s, or allow user namespaces for its binary)", err, EnvWorkloadUID)
		}
		return fmt.Errorf("probe sandbox: %w", err)
	}
	defer sb.close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		return errors.New("probe sandbox timed out")
	}
	if err != nil {
		return fmt.Errorf("probe sandbox failed: %v: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// copyExecutable copies a workload binary into the sandbox control
// directory, read-only and executable.
func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", src)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o555)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
