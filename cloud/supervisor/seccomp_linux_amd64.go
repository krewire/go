//go:build linux

package supervisor

import "pkg.krewire.com/go/cloud/supervisor/internal/unix"

const (
	seccompSupported = true
	seccompAuditArch = unix.AUDIT_ARCH_X86_64
	// seccompX32Bit marks x32 ABI syscall numbers, which are denied so the
	// filter cannot be bypassed through the alternate syscall table.
	seccompX32Bit = 0x40000000
)

// seccompArchDenied are syscalls that only exist on amd64.
var seccompArchDenied = []uint32{unix.SYS_IOPL, unix.SYS_IOPERM, unix.SYS_USELIB}
