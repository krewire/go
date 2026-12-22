//go:build linux

package unix

import (
	"syscall"
	"unsafe"
)

// Errors and signals.
const (
	EINTR  = syscall.EINTR
	ENOSYS = syscall.ENOSYS
	EPERM  = syscall.EPERM
	EROFS  = syscall.EROFS

	SIGHUP  = syscall.SIGHUP
	SIGINT  = syscall.SIGINT
	SIGKILL = syscall.SIGKILL
	SIGQUIT = syscall.SIGQUIT
	SIGTERM = syscall.SIGTERM
)

// Sockets and interfaces.
const (
	AF_INET      = syscall.AF_INET
	SOCK_CLOEXEC = syscall.SOCK_CLOEXEC
	SOCK_DGRAM   = syscall.SOCK_DGRAM
	SOCK_STREAM  = syscall.SOCK_STREAM
	IFF_UP       = syscall.IFF_UP
	SIOCGIFFLAGS = syscall.SIOCGIFFLAGS
	SIOCSIFFLAGS = syscall.SIOCSIFFLAGS
)

// Files.
const (
	O_CLOEXEC  = syscall.O_CLOEXEC
	O_CREAT    = syscall.O_CREAT
	O_NOFOLLOW = syscall.O_NOFOLLOW
	O_TRUNC    = syscall.O_TRUNC
	O_WRONLY   = syscall.O_WRONLY

	// CLOSE_RANGE_CLOEXEC is close_range(2)'s flag (linux/close_range.h).
	CLOSE_RANGE_CLOEXEC = 0x4
)

// Namespaces.
const (
	CLONE_NEWCGROUP = 0x2000000 // linux/sched.h; absent from package syscall
	CLONE_NEWIPC    = syscall.CLONE_NEWIPC
	CLONE_NEWNET    = syscall.CLONE_NEWNET
	CLONE_NEWNS     = syscall.CLONE_NEWNS
	CLONE_NEWPID    = syscall.CLONE_NEWPID
	CLONE_NEWUSER   = syscall.CLONE_NEWUSER
	CLONE_NEWUTS    = syscall.CLONE_NEWUTS
)

// Mounts and statfs.
const (
	MNT_DETACH          = syscall.MNT_DETACH
	MS_BIND             = syscall.MS_BIND
	MS_NOATIME          = syscall.MS_NOATIME
	MS_NODEV            = syscall.MS_NODEV
	MS_NODIRATIME       = syscall.MS_NODIRATIME
	MS_NOEXEC           = syscall.MS_NOEXEC
	MS_NOSUID           = syscall.MS_NOSUID
	MS_PRIVATE          = syscall.MS_PRIVATE
	MS_RDONLY           = syscall.MS_RDONLY
	MS_REC              = syscall.MS_REC
	MS_RELATIME         = syscall.MS_RELATIME
	MS_REMOUNT          = syscall.MS_REMOUNT
	ST_NOSUID           = 0x2 // ST_* are statfs f_flags (linux/statfs.h)
	ST_NODEV            = 0x4
	ST_NOEXEC           = 0x8
	ST_NOATIME          = 0x400
	ST_NODIRATIME       = 0x800
	ST_RELATIME         = 0x1000
	CGROUP2_SUPER_MAGIC = 0x63677270 // linux/magic.h
)

// Resource limits.
const (
	RLIMIT_AS     = syscall.RLIMIT_AS
	RLIMIT_NOFILE = syscall.RLIMIT_NOFILE
)

// prctl(2) options (linux/prctl.h).
const (
	PR_SET_DUMPABLE          = 0x4
	PR_CAPBSET_DROP          = 0x18
	PR_SET_SECUREBITS        = 0x1c
	PR_SET_NO_NEW_PRIVS      = 0x26
	PR_GET_NO_NEW_PRIVS      = 0x27
	PR_CAP_AMBIENT           = 0x2f
	PR_CAP_AMBIENT_CLEAR_ALL = 0x4
)

// Capabilities (linux/capability.h).
const LINUX_CAPABILITY_VERSION_3 = 0x20080522

// CapUserHeader is struct __user_cap_header_struct.
type CapUserHeader struct {
	Version uint32
	Pid     int32
}

// CapUserData is struct __user_cap_data_struct.
type CapUserData struct {
	Effective   uint32
	Permitted   uint32
	Inheritable uint32
}

// Classic BPF and seccomp (linux/filter.h, linux/bpf_common.h, linux/seccomp.h).
const (
	BPF_LD   = syscall.BPF_LD
	BPF_W    = syscall.BPF_W
	BPF_ABS  = syscall.BPF_ABS
	BPF_JMP  = syscall.BPF_JMP
	BPF_JEQ  = syscall.BPF_JEQ
	BPF_JGE  = syscall.BPF_JGE
	BPF_JSET = syscall.BPF_JSET
	BPF_K    = syscall.BPF_K
	BPF_RET  = syscall.BPF_RET

	SECCOMP_SET_MODE_FILTER   = 0x1
	SECCOMP_FILTER_FLAG_TSYNC = 0x1
	SECCOMP_RET_KILL_PROCESS  = 0x80000000
	SECCOMP_RET_ERRNO         = 0x50000
	SECCOMP_RET_ALLOW         = 0x7fff0000

	AUDIT_ARCH_X86_64  = 0xc000003e // linux/audit.h
	AUDIT_ARCH_AARCH64 = 0xc00000b7
)

// Syscall numbers that exist on every Linux architecture package syscall knows.
const (
	SYS_CAPSET = syscall.SYS_CAPSET
	SYS_PRCTL  = syscall.SYS_PRCTL
)

type (
	Rlimit     = syscall.Rlimit
	SockFilter = syscall.SockFilter
	SockFprog  = syscall.SockFprog
	Statfs_t   = syscall.Statfs_t
	WaitStatus = syscall.WaitStatus
	Rusage     = syscall.Rusage
	Errno      = syscall.Errno
)

func Chdir(path string) error                { return syscall.Chdir(path) }
func Chroot(path string) error               { return syscall.Chroot(path) }
func Close(fd int) error                     { return syscall.Close(fd) }
func CloseOnExec(fd int)                     { syscall.CloseOnExec(fd) }
func Kill(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }
func PivotRoot(newroot, putold string) error { return syscall.PivotRoot(newroot, putold) }
func PtraceAttach(pid int) error             { return syscall.PtraceAttach(pid) }
func Sethostname(p []byte) error             { return syscall.Sethostname(p) }
func Setrlimit(resource int, rlim *Rlimit) error {
	return syscall.Setrlimit(resource, rlim)
}
func Socket(domain, typ, proto int) (int, error) { return syscall.Socket(domain, typ, proto) }
func Statfs(path string, buf *Statfs_t) error    { return syscall.Statfs(path, buf) }
func Unmount(target string, flags int) error     { return syscall.Unmount(target, flags) }
func Unshare(flags int) error                    { return syscall.Unshare(flags) }
func Write(fd int, p []byte) (int, error)        { return syscall.Write(fd, p) }

func Mount(source, target, fstype string, flags uintptr, data string) error {
	return syscall.Mount(source, target, fstype, flags, data)
}

func Openat(dirfd int, path string, flags int, mode uint32) (int, error) {
	return syscall.Openat(dirfd, path, flags, mode)
}

func Renameat(olddirfd int, oldpath string, newdirfd int, newpath string) error {
	return syscall.Renameat(olddirfd, oldpath, newdirfd, newpath)
}

func Wait4(pid int, wstatus *WaitStatus, options int, rusage *Rusage) (int, error) {
	return syscall.Wait4(pid, wstatus, options, rusage)
}

func Syscall(trap, a1, a2, a3 uintptr) (r1, r2 uintptr, err Errno) {
	return syscall.Syscall(trap, a1, a2, a3)
}

func errnoErr(e Errno) error {
	if e == 0 {
		return nil
	}
	return e
}

// Prctl is prctl(2).
func Prctl(option int, arg2, arg3, arg4, arg5 uintptr) error {
	_, _, e := syscall.Syscall6(syscall.SYS_PRCTL, uintptr(option), arg2, arg3, arg4, arg5, 0)
	return errnoErr(e)
}

// Prlimit is prlimit(2) on another process (prlimit64 in the kernel ABI).
func Prlimit(pid, resource int, newlimit, old *Rlimit) error {
	_, _, e := syscall.RawSyscall6(syscall.SYS_PRLIMIT64, uintptr(pid), uintptr(resource),
		uintptr(unsafe.Pointer(newlimit)), uintptr(unsafe.Pointer(old)), 0, 0)
	return errnoErr(e)
}

// CloseRange is close_range(2).
func CloseRange(first, last, flags uint) error {
	if sysCloseRange == 0 {
		return syscall.ENOSYS
	}
	_, _, e := syscall.Syscall(sysCloseRange, uintptr(first), uintptr(last), uintptr(flags))
	return errnoErr(e)
}

// Ifreq is struct ifreq restricted to the interface-flags member.
type Ifreq struct {
	raw [syscall.IFNAMSIZ + 24]byte
}

// NewIfreq returns an Ifreq for the interface name.
func NewIfreq(name string) (*Ifreq, error) {
	if len(name) >= syscall.IFNAMSIZ {
		return nil, syscall.EINVAL
	}
	var ifr Ifreq
	copy(ifr.raw[:], name)
	return &ifr, nil
}

// Uint16 returns the ifr_flags member.
func (ifr *Ifreq) Uint16() uint16 {
	return *(*uint16)(unsafe.Pointer(&ifr.raw[syscall.IFNAMSIZ]))
}

// SetUint16 sets the ifr_flags member.
func (ifr *Ifreq) SetUint16(v uint16) {
	*(*uint16)(unsafe.Pointer(&ifr.raw[syscall.IFNAMSIZ])) = v
}

// IoctlIfreq is ioctl(fd, req, ifr).
func IoctlIfreq(fd int, req uint, ifr *Ifreq) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(req), uintptr(unsafe.Pointer(ifr)))
	return errnoErr(e)
}
