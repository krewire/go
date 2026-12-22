//go:build linux && (amd64 || arm64)

package supervisor

import (
	"errors"
	"fmt"
	"unsafe"

	"pkg.krewire.com/go/cloud/supervisor/internal/unix"
)

// seccompDenied are syscalls a sandboxed workload never needs and that
// either manipulate kernel-wide state, cross the namespace boundary, or have
// a long record of privilege-escalation bugs. They fail with EPERM. The
// filter is a deny-list on top of the namespace, capability and filesystem
// boundary, not the only line of defence.
func seccompDenied() []uint32 {
	if !seccompSupported {
		return nil
	}
	return append([]uint32{
		// Namespaces and mounts.
		unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_CHROOT,
		unix.SYS_UNSHARE, unix.SYS_SETNS,
		unix.SYS_OPEN_TREE, unix.SYS_MOVE_MOUNT, unix.SYS_FSOPEN, unix.SYS_FSCONFIG,
		unix.SYS_FSMOUNT, unix.SYS_FSPICK, unix.SYS_MOUNT_SETATTR,
		unix.SYS_OPEN_BY_HANDLE_AT, unix.SYS_NAME_TO_HANDLE_AT,
		// Inspecting or controlling other processes.
		unix.SYS_PTRACE, unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV,
		unix.SYS_PIDFD_GETFD, unix.SYS_PROCESS_MADVISE, unix.SYS_KCMP,
		// Kernel keyring, BPF, perf, userfaultfd, io_uring.
		unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY,
		unix.SYS_BPF, unix.SYS_PERF_EVENT_OPEN, unix.SYS_USERFAULTFD,
		unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER,
		// Host administration.
		unix.SYS_KEXEC_LOAD, unix.SYS_KEXEC_FILE_LOAD, unix.SYS_INIT_MODULE,
		unix.SYS_FINIT_MODULE, unix.SYS_DELETE_MODULE, unix.SYS_REBOOT,
		unix.SYS_SWAPON, unix.SYS_SWAPOFF, unix.SYS_ACCT, unix.SYS_QUOTACTL,
		unix.SYS_QUOTACTL_FD, unix.SYS_SYSLOG, unix.SYS_SETTIMEOFDAY,
		unix.SYS_CLOCK_SETTIME, unix.SYS_ADJTIMEX, unix.SYS_CLOCK_ADJTIME,
		unix.SYS_LOOKUP_DCOOKIE, unix.SYS_VHANGUP,
	}, seccompArchDenied...)
}

// cloneNamespaceFlags are the clone(2) flags that create namespaces.
const cloneNamespaceFlags = unix.CLONE_NEWNS | unix.CLONE_NEWCGROUP | unix.CLONE_NEWUTS |
	unix.CLONE_NEWIPC | unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNET

// afVsock sockets reach the hypervisor or host directly and are not
// confined by the network namespace.
const afVsock = 40

const (
	seccompDataNr   = 0
	seccompDataArch = 4
	seccompDataArg0 = 16 // low 32 bits of args[0] on little-endian hosts
)

func bpfStmt(code uint16, k uint32) unix.SockFilter {
	return unix.SockFilter{Code: code, K: k}
}

func bpfJump(code uint16, k uint32, jt, jf uint8) unix.SockFilter {
	return unix.SockFilter{Code: code, Jt: jt, Jf: jf, K: k}
}

// buildSeccompFilter returns the sandbox's classic BPF seccomp program.
func buildSeccompFilter() ([]unix.SockFilter, error) {
	if !seccompSupported {
		return nil, errors.New("no seccomp filter for this architecture")
	}
	const (
		ld   = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
		jeq  = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		jge  = unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K
		jset = unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K
		ret  = unix.BPF_RET | unix.BPF_K
	)
	eperm := uint32(unix.SECCOMP_RET_ERRNO) | uint32(unix.EPERM)
	enosys := uint32(unix.SECCOMP_RET_ERRNO) | uint32(unix.ENOSYS)

	prog := []unix.SockFilter{
		// Any other architecture (for example 32-bit compat) is killed.
		bpfStmt(ld, seccompDataArch),
		bpfJump(jeq, seccompAuditArch, 1, 0),
		bpfStmt(ret, unix.SECCOMP_RET_KILL_PROCESS),
		bpfStmt(ld, seccompDataNr),
	}
	if seccompX32Bit != 0 {
		prog = append(prog, bpfJump(jge, seccompX32Bit, 0, 1), bpfStmt(ret, eperm))
	}
	for _, nr := range seccompDenied() {
		prog = append(prog, bpfJump(jeq, nr, 0, 1), bpfStmt(ret, eperm))
	}
	// clone3 passes its flags in memory, which BPF cannot inspect: report
	// it as unimplemented so libc and Go fall back to clone(2).
	prog = append(prog, bpfJump(jeq, unix.SYS_CLONE3, 0, 1), bpfStmt(ret, enosys))
	// clone(2) is allowed for threads and processes, not for namespaces.
	prog = append(prog,
		bpfJump(jeq, unix.SYS_CLONE, 0, 3),
		bpfStmt(ld, seccompDataArg0),
		bpfJump(jset, cloneNamespaceFlags, 0, 1),
		bpfStmt(ret, eperm),
	)
	// Reload nr: the clone branch may have replaced the accumulator.
	prog = append(prog,
		bpfStmt(ld, seccompDataNr),
		bpfJump(jeq, unix.SYS_SOCKET, 0, 3),
		bpfStmt(ld, seccompDataArg0),
		bpfJump(jeq, afVsock, 0, 1),
		bpfStmt(ret, eperm),
		bpfStmt(ret, unix.SECCOMP_RET_ALLOW),
	)
	if len(prog) > 4096 {
		return nil, fmt.Errorf("seccomp program too long: %d", len(prog))
	}
	return prog, nil
}

// installSeccomp loads the filter on every thread of the calling process
// (TSYNC), so it covers the Go runtime's threads and every child. It needs
// no_new_privs or CAP_SYS_ADMIN, and the sandbox init sets no_new_privs first.
func installSeccomp() error {
	filter, err := buildSeccompFilter()
	if err != nil {
		return err
	}
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	r, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER,
		unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&prog)))
	if errno != 0 {
		return fmt.Errorf("seccomp(SET_MODE_FILTER, TSYNC): %w", errno)
	}
	if r != 0 {
		// TSYNC reports the ID of a thread it could not synchronise.
		return fmt.Errorf("seccomp TSYNC failed on thread %d", r)
	}
	return nil
}
