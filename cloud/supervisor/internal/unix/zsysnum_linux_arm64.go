// Code generated from the Linux arm64 syscall table (asm/unistd.h); DO NOT EDIT.

//go:build linux && arm64

package unix

// Syscall numbers used by the sandbox seccomp filter and init.
const (
	SYS_CLONE             = 220
	SYS_CLONE3            = 435
	SYS_SOCKET            = 198
	SYS_SECCOMP           = 277
	SYS_CLOSE_RANGE       = 436
	SYS_MOUNT             = 40
	SYS_UMOUNT2           = 39
	SYS_PIVOT_ROOT        = 41
	SYS_CHROOT            = 51
	SYS_UNSHARE           = 97
	SYS_SETNS             = 268
	SYS_OPEN_TREE         = 428
	SYS_MOVE_MOUNT        = 429
	SYS_FSOPEN            = 430
	SYS_FSCONFIG          = 431
	SYS_FSMOUNT           = 432
	SYS_FSPICK            = 433
	SYS_MOUNT_SETATTR     = 442
	SYS_OPEN_BY_HANDLE_AT = 265
	SYS_NAME_TO_HANDLE_AT = 264
	SYS_PTRACE            = 117
	SYS_PROCESS_VM_READV  = 270
	SYS_PROCESS_VM_WRITEV = 271
	SYS_PIDFD_GETFD       = 438
	SYS_PROCESS_MADVISE   = 440
	SYS_KCMP              = 272
	SYS_KEYCTL            = 219
	SYS_ADD_KEY           = 217
	SYS_REQUEST_KEY       = 218
	SYS_BPF               = 280
	SYS_PERF_EVENT_OPEN   = 241
	SYS_USERFAULTFD       = 282
	SYS_IO_URING_SETUP    = 425
	SYS_IO_URING_ENTER    = 426
	SYS_IO_URING_REGISTER = 427
	SYS_KEXEC_LOAD        = 104
	SYS_KEXEC_FILE_LOAD   = 294
	SYS_INIT_MODULE       = 105
	SYS_FINIT_MODULE      = 273
	SYS_DELETE_MODULE     = 106
	SYS_REBOOT            = 142
	SYS_SWAPON            = 224
	SYS_SWAPOFF           = 225
	SYS_ACCT              = 89
	SYS_QUOTACTL          = 60
	SYS_QUOTACTL_FD       = 443
	SYS_SYSLOG            = 116
	SYS_SETTIMEOFDAY      = 170
	SYS_CLOCK_SETTIME     = 112
	SYS_ADJTIMEX          = 171
	SYS_CLOCK_ADJTIME     = 266
	SYS_LOOKUP_DCOOKIE    = 18
	SYS_VHANGUP           = 58
)

const sysCloseRange = SYS_CLOSE_RANGE
