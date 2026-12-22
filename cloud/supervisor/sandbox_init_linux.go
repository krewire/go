//go:build linux

package supervisor

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"pkg.krewire.com/go/cloud/supervisor/internal/unix"
)

// The sandbox init is this same binary, re-executed through /proc/self/exe
// inside fresh namespaces. It runs as PID 1 of the sandbox: it builds the
// filesystem view, brings up loopback, drops every privilege, installs the
// seccomp filter, then starts the workload, relays ingress and egress, and
// reaps processes. It is triggered by both the argv[0] marker and the
// environment variable, so no ordinary invocation can enter it by accident.
const (
	sandboxInitArg0 = "krewire-sandbox-init"
	sandboxInitEnv  = "KREWIRE_SANDBOX_INIT"
	sandboxSpecEnv  = "KREWIRE_SANDBOX_SPEC"

	// Paths inside the sandbox.
	sandboxWorkloadPath = "/app/workload"
	sandboxCtlPath      = "/run/krewire"

	// Child file descriptors passed through ExtraFiles.
	sandboxIngressFD = 3
	sandboxCtlFD     = 4

	workloadCopyName  = "workload"
	ingressSocketName = "in.sock"
	egressSocketName  = "eg.sock"
	tmpUsageFileName  = "tmp-usage"
)

// sandboxSpec is passed from the server to the sandbox init as JSON.
type sandboxSpec struct {
	// Probe runs the full setup and privilege drop, verifies the result,
	// and exits instead of starting a workload.
	Probe      bool           `json:"probe,omitempty"`
	Binary     string         `json:"binary,omitempty"` // informational; the copy in CtlDir is run
	Env        []string       `json:"env,omitempty"`
	Port       int            `json:"port,omitempty"`
	EgressPort int            `json:"egress_port,omitempty"`
	TmpMB      uint64         `json:"tmp_mb"`
	Limits     ResourceLimits `json:"limits"`
	// CtlDir is the host directory holding the control sockets. It is the
	// parent of the sandbox root and is mounted read-only at /run/krewire.
	CtlDir string `json:"ctl_dir"`
}

func init() {
	if os.Getenv(sandboxInitEnv) != "1" || len(os.Args) == 0 || os.Args[0] != sandboxInitArg0 {
		return
	}
	os.Exit(sandboxInit())
}

func sandboxInit() int {
	var spec sandboxSpec
	if err := json.Unmarshal([]byte(os.Getenv(sandboxSpecEnv)), &spec); err != nil {
		fmt.Fprintf(os.Stderr, "sandbox init: bad spec: %v\n", err)
		return 125
	}
	os.Clearenv()
	// Nothing the init inherited may reach the workload: fd 4 is the
	// control directory on the host mount, outside the sandbox root.
	if err := unix.CloseRange(3, ^uint(0), unix.CLOSE_RANGE_CLOEXEC); err != nil {
		for fd := 3; fd < 1024; fd++ {
			unix.CloseOnExec(fd)
		}
	}
	if err := setupSandbox(&spec); err != nil {
		fmt.Fprintf(os.Stderr, "sandbox init: %v\n", err)
		return 125
	}
	if spec.Probe {
		if err := probeSandbox(&spec); err != nil {
			fmt.Fprintf(os.Stderr, "sandbox probe: %v\n", err)
			return 1
		}
		fmt.Fprintln(os.Stderr, "sandbox probe ok")
		return 0
	}
	return runWorkload(&spec)
}

// setupSandbox does everything that needs privileges inside the namespaces,
// then gives them up for good.
func setupSandbox(spec *sandboxSpec) error {
	if err := setupRootfs(spec); err != nil {
		return fmt.Errorf("filesystem: %w", err)
	}
	if err := loopbackUp(); err != nil {
		return fmt.Errorf("loopback: %w", err)
	}
	if err := unix.Sethostname([]byte("sandbox")); err != nil {
		return fmt.Errorf("hostname: %w", err)
	}
	if err := setRlimits(spec.Limits); err != nil {
		return err
	}
	if !spec.Probe {
		if err := startRelays(spec); err != nil {
			return err
		}
	}
	go reportTmpUsage()
	if err := dropPrivileges(); err != nil {
		return fmt.Errorf("drop privileges: %w", err)
	}
	if err := installSeccomp(); err != nil {
		return err
	}
	return nil
}

// statfsMountFlags converts statfs flags into the mount flags a bind
// remount must keep: in a user namespace the kernel refuses to clear flags
// that were locked on the original mount.
func statfsMountFlags(path string) (uintptr, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	var f uintptr
	for _, m := range []struct {
		st    int64
		mount uintptr
	}{
		{unix.ST_NOSUID, unix.MS_NOSUID}, {unix.ST_NODEV, unix.MS_NODEV},
		{unix.ST_NOEXEC, unix.MS_NOEXEC}, {unix.ST_NOATIME, unix.MS_NOATIME},
		{unix.ST_NODIRATIME, unix.MS_NODIRATIME}, {unix.ST_RELATIME, unix.MS_RELATIME},
	} {
		if int64(st.Flags)&m.st != 0 {
			f |= m.mount
		}
	}
	return f, nil
}

// bindReadOnly bind-mounts src on dst and makes it read-only, nosuid and
// nodev. exec stays allowed unless the source forbids it. Host directories
// are bound recursively, since the kernel refuses a non-recursive bind that
// would uncover locked submounts.
func bindReadOnly(src, dst string) error {
	return bindReadOnlyFlags(src, dst, unix.MS_REC)
}

func bindReadOnlyFlags(src, dst string, extra uintptr) error {
	if err := unix.Mount(src, dst, "", unix.MS_BIND|extra, ""); err != nil {
		return fmt.Errorf("bind %s: %w", src, err)
	}
	locked, err := statfsMountFlags(dst)
	if err != nil {
		return err
	}
	flags := unix.MS_BIND | unix.MS_REMOUNT | unix.MS_RDONLY | unix.MS_NOSUID | unix.MS_NODEV | locked
	if err := unix.Mount("", dst, "", flags, ""); err != nil {
		return fmt.Errorf("remount %s read-only: %w", dst, err)
	}
	return nil
}

func touch(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// setupRootfs builds the sandbox's whole filesystem view on a fresh tmpfs
// and pivots into it. Nothing of the host is visible except the workload
// binary, CA certificates and time zone data (all read-only), a few device
// nodes, and the sandbox's own control directory (read-only).
func setupRootfs(spec *sandboxSpec) error {
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make mounts private: %w", err)
	}
	root := filepath.Join(spec.CtlDir, "root")
	if err := unix.Mount("tmpfs", root, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "size=1m,mode=0755"); err != nil {
		return fmt.Errorf("mount root tmpfs: %w", err)
	}
	for _, d := range []string{"app", "tmp", "proc", "dev", "etc", "run/krewire"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			return err
		}
	}
	files := map[string]string{
		"etc/passwd":        "root:x:0:0:sandbox:/tmp:/sbin/nologin\n",
		"etc/group":         "root:x:0:\n",
		"etc/hosts":         "127.0.0.1 localhost sandbox\n::1 localhost\n",
		"etc/nsswitch.conf": "hosts: files dns\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			return err
		}
	}

	if !spec.Probe {
		dst := filepath.Join(root, sandboxWorkloadPath)
		if err := touch(dst); err != nil {
			return err
		}
		// The server copied the binary into the control directory: the
		// init's credentials may not be allowed to traverse the artifact's
		// directories, and a copy cannot be swapped underneath.
		if err := bindReadOnlyFlags(filepath.Join(spec.CtlDir, workloadCopyName), dst, 0); err != nil {
			return err
		}
	}
	// Optional read-only host data: CA bundles and time zones. Only the
	// certificate directories are exposed, never /etc/ssl itself, which
	// can hold private keys.
	for _, p := range []string{"/etc/ssl/certs", "/etc/pki/tls/certs", "/etc/ssl/cert.pem", "/usr/share/zoneinfo"} {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		dst := filepath.Join(root, p)
		if fi.IsDir() {
			err = os.MkdirAll(dst, 0o755)
		} else if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
			err = touch(dst)
		}
		if err != nil {
			return err
		}
		if err := bindReadOnly(p, dst); err != nil {
			return err
		}
	}
	// Not recursive: the sandbox root itself is mounted inside CtlDir.
	if err := bindReadOnlyFlags(spec.CtlDir, filepath.Join(root, sandboxCtlPath), 0); err != nil {
		return err
	}

	tmpOpts := "size=" + strconv.FormatUint(spec.TmpMB, 10) + "m,mode=1777"
	if err := unix.Mount("tmpfs", filepath.Join(root, "tmp"), "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, tmpOpts); err != nil {
		return fmt.Errorf("mount /tmp: %w", err)
	}
	dev := filepath.Join(root, "dev")
	if err := unix.Mount("tmpfs", dev, "tmpfs", unix.MS_NOSUID|unix.MS_NOEXEC, "size=64k,mode=0755"); err != nil {
		return fmt.Errorf("mount /dev: %w", err)
	}
	for _, n := range []string{"null", "zero", "full", "random", "urandom"} {
		dst := filepath.Join(dev, n)
		if err := touch(dst); err != nil {
			return err
		}
		if err := unix.Mount("/dev/"+n, dst, "", unix.MS_BIND, ""); err != nil {
			return fmt.Errorf("bind /dev/%s: %w", n, err)
		}
	}
	for name, target := range map[string]string{"fd": "/proc/self/fd", "stdin": "/proc/self/fd/0", "stdout": "/proc/self/fd/1", "stderr": "/proc/self/fd/2"} {
		if err := os.Symlink(target, filepath.Join(dev, name)); err != nil {
			return err
		}
	}
	// A new procfs shows only the sandbox's own PID namespace.
	if err := unix.Mount("proc", filepath.Join(root, "proc"), "proc", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
		return fmt.Errorf("mount /proc: %w", err)
	}

	// pivot_root(".", ".") stacks the old root under the new one; detaching
	// it removes every host mount from this namespace.
	if err := unix.Chdir(root); err != nil {
		return err
	}
	if err := unix.PivotRoot(".", "."); err != nil {
		return fmt.Errorf("pivot_root: %w", err)
	}
	if err := unix.Unmount(".", unix.MNT_DETACH); err != nil {
		return fmt.Errorf("detach old root: %w", err)
	}
	if err := unix.Chdir("/"); err != nil {
		return err
	}
	if err := unix.Mount("", "/", "", unix.MS_REMOUNT|unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV, ""); err != nil {
		return fmt.Errorf("remount root read-only: %w", err)
	}
	return unix.Chdir("/tmp")
}

// loopbackUp brings up lo, the only interface of the new network namespace.
func loopbackUp() error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	ifr, err := unix.NewIfreq("lo")
	if err != nil {
		return err
	}
	if err := unix.IoctlIfreq(fd, unix.SIOCGIFFLAGS, ifr); err != nil {
		return err
	}
	ifr.SetUint16(ifr.Uint16() | unix.IFF_UP)
	return unix.IoctlIfreq(fd, unix.SIOCSIFFLAGS, ifr)
}

func setRlimits(l ResourceLimits) error {
	for _, r := range []struct {
		res  int
		name string
		v    uint64
	}{
		{unix.RLIMIT_NOFILE, "RLIMIT_NOFILE", l.NoFile},
		{unix.RLIMIT_NPROC, "RLIMIT_NPROC", l.NProc},
		{unix.RLIMIT_AS, "RLIMIT_AS", l.AddressSpaceMB * 1024 * 1024},
	} {
		if r.v == 0 {
			continue
		}
		if err := unix.Setrlimit(r.res, &unix.Rlimit{Cur: r.v, Max: r.v}); err != nil {
			return fmt.Errorf("set %s: %w", r.name, err)
		}
	}
	return nil
}

// Securebits (linux/securebits.h). With NOROOT set and locked, uid 0 inside
// the sandbox gains no capabilities on execve.
const (
	secbitNoRoot                 = 1 << 0
	secbitNoRootLocked           = 1 << 1
	secbitNoSetuidFixup          = 1 << 2
	secbitNoSetuidFixupLocked    = 1 << 3
	secbitKeepCapsLocked         = 1 << 5
	secbitNoCapAmbientRaise      = 1 << 6
	secbitNoCapAmbientRaiseLocke = 1 << 7
)

// allThreads runs a syscall on every thread of the process: credentials and
// prctl flags are per-thread in Linux, and the Go runtime runs many
// threads. It fails when the binary was built with cgo.
func allThreads(trap, a1, a2, a3 uintptr) error {
	if _, _, errno := syscall.AllThreadsSyscall(trap, a1, a2, a3); errno != 0 {
		if errno == syscall.ENOTSUP {
			return errors.New("per-thread credential changes need a binary built with CGO_ENABLED=0")
		}
		return errno
	}
	return nil
}

func lastCap() (int, error) {
	b, err := os.ReadFile("/proc/sys/kernel/cap_last_cap")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

// dropPrivileges removes every capability the init holds in its user
// namespace, from every set, irreversibly; sets no_new_privs; and makes the
// init non-dumpable so the workload cannot ptrace it or open its
// /proc/1/exe, which is the server binary.
func dropPrivileges() error {
	last, err := lastCap()
	if err != nil {
		return err
	}
	bits := uintptr(secbitNoRoot | secbitNoRootLocked | secbitNoSetuidFixup | secbitNoSetuidFixupLocked |
		secbitKeepCapsLocked | secbitNoCapAmbientRaise | secbitNoCapAmbientRaiseLocke)
	if err := allThreads(unix.SYS_PRCTL, unix.PR_SET_SECUREBITS, bits, 0); err != nil {
		return fmt.Errorf("securebits: %w", err)
	}
	for c := 0; c <= last; c++ {
		if err := allThreads(unix.SYS_PRCTL, unix.PR_CAPBSET_DROP, uintptr(c), 0); err != nil {
			return fmt.Errorf("drop bounding cap %d: %w", c, err)
		}
	}
	if err := allThreads(unix.SYS_PRCTL, unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0); err != nil {
		return fmt.Errorf("clear ambient caps: %w", err)
	}
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	if err := allThreads(unix.SYS_CAPSET, uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data[0])), 0); err != nil {
		return fmt.Errorf("capset: %w", err)
	}
	if err := allThreads(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0); err != nil {
		return fmt.Errorf("no_new_privs: %w", err)
	}
	return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}

// startRelays connects the sandbox to the outside world, which it otherwise
// cannot reach: ingress connections arrive on the Unix listener the server
// passed as fd 3 and are relayed to the workload's port on the sandbox
// loopback; egress goes through a loopback listener relayed to the server's
// egress proxy socket, the only route out.
func startRelays(spec *sandboxSpec) error {
	f := os.NewFile(sandboxIngressFD, "ingress")
	ln, err := net.FileListener(f)
	_ = f.Close()
	if err != nil {
		return fmt.Errorf("ingress listener: %w", err)
	}
	target := net.JoinHostPort("127.0.0.1", strconv.Itoa(spec.Port))
	go relay(ln, func() (net.Conn, error) { return net.Dial("tcp", target) })

	if spec.EgressPort > 0 {
		eln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(spec.EgressPort)))
		if err != nil {
			return fmt.Errorf("egress listener: %w", err)
		}
		sock := filepath.Join(sandboxCtlPath, egressSocketName)
		go relay(eln, func() (net.Conn, error) { return net.Dial("unix", sock) })
	}
	return nil
}

func relay(ln net.Listener, dial func() (net.Conn, error)) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			up, err := dial()
			if err != nil {
				return
			}
			defer up.Close()
			pipe(c, c, up)
		}()
	}
}

// reportTmpUsage publishes the bytes used on /tmp through the control
// directory, which the init still holds open as fd 4 on the host side.
func reportTmpUsage() {
	for {
		var st unix.Statfs_t
		if err := unix.Statfs("/tmp", &st); err == nil {
			used := (st.Blocks - st.Bfree) * uint64(st.Bsize)
			writeCtlFile(tmpUsageFileName, strconv.FormatUint(used, 10))
		}
		time.Sleep(time.Second)
	}
}

func writeCtlFile(name, content string) {
	tmp := name + ".new"
	fd, err := unix.Openat(sandboxCtlFD, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_TRUNC|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o644)
	if err != nil {
		return
	}
	_, _ = unix.Write(fd, []byte(content))
	_ = unix.Close(fd)
	_ = unix.Renameat(sandboxCtlFD, tmp, sandboxCtlFD, name)
}

// runWorkload starts the workload and acts as PID 1: it forwards stop
// signals, reaps every process, and exits with the workload's status. When
// it exits, the kernel kills everything left in the PID namespace.
func runWorkload(spec *sandboxSpec) int {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, unix.SIGTERM, unix.SIGINT, unix.SIGHUP, unix.SIGQUIT)

	devnull, err := os.Open("/dev/null")
	if err != nil {
		fmt.Fprintf(os.Stderr, "sandbox init: %v\n", err)
		return 125
	}
	proc, err := os.StartProcess(sandboxWorkloadPath, []string{sandboxWorkloadPath}, &os.ProcAttr{
		Dir:   "/tmp",
		Env:   spec.Env,
		Files: []*os.File{devnull, os.Stdout, os.Stderr},
	})
	_ = devnull.Close()
	if err != nil {
		fmt.Fprintf(os.Stderr, "sandbox init: start workload: %v\n", err)
		return 127
	}
	child := proc.Pid
	go func() {
		for s := range sigs {
			_ = unix.Kill(child, s.(syscall.Signal))
		}
	}()

	for {
		var ws unix.WaitStatus
		pid, err := unix.Wait4(-1, &ws, 0, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return 125
		}
		if pid != child {
			continue
		}
		if ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ws.ExitStatus()
	}
}

// probeSandbox verifies, from inside, that the boundary is what the server
// expects. The server refuses strict_enforced unless this passes.
func probeSandbox(spec *sandboxSpec) error {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return err
	}
	want := map[string]string{
		"CapInh": "0000000000000000", "CapPrm": "0000000000000000", "CapEff": "0000000000000000",
		"CapBnd": "0000000000000000", "CapAmb": "0000000000000000", "NoNewPrivs": "1", "Seccomp": "2",
	}
	for _, line := range strings.Split(string(status), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if w, ok := want[k]; ok {
			if strings.TrimSpace(v) != w {
				return fmt.Errorf("%s = %s, want %s", k, strings.TrimSpace(v), w)
			}
			delete(want, k)
		}
	}
	if len(want) > 0 {
		return fmt.Errorf("missing status fields: %v", want)
	}
	if os.Getpid() != 1 {
		return fmt.Errorf("not PID 1 of a new PID namespace (pid %d)", os.Getpid())
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return err
	}
	if len(ifs) != 1 || ifs[0].Name != "lo" || ifs[0].Flags&net.FlagUp == 0 {
		return fmt.Errorf("network namespace has interfaces %v, want only lo up", ifs)
	}
	if _, err := os.Stat(spec.CtlDir); err == nil {
		return fmt.Errorf("host path %s is visible", spec.CtlDir)
	}
	if err := os.WriteFile("/probe", nil, 0o644); err == nil || !errors.Is(err, unix.EROFS) {
		return fmt.Errorf("root filesystem is writable (%v)", err)
	}
	if err := unix.Unshare(unix.CLONE_NEWUSER); !errors.Is(err, unix.EPERM) {
		return fmt.Errorf("unshare(CLONE_NEWUSER) = %v, want EPERM", err)
	}
	if err := unix.Mount("tmpfs", "/tmp", "tmpfs", 0, ""); !errors.Is(err, unix.EPERM) {
		return fmt.Errorf("mount = %v, want EPERM", err)
	}
	if c, err := net.DialTimeout("tcp", "1.1.1.1:443", time.Second); err == nil {
		c.Close()
		return errors.New("network egress is possible")
	}
	return nil
}
