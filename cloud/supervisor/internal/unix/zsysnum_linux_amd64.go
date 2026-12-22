// Code generated from the Linux amd64 syscall table (asm/unistd.h); DO NOT EDIT.

//go:build linux && amd64

package unix

// Syscall numbers used by the sandbox seccomp filter and init.
const (
	SYS_CLONE             = 56
	SYS_CLONE3            = 435
	SYS_SOCKET            = 41
	SYS_SECCOMP           = 317
	SYS_CLOSE_RANGE       = 436
	SYS_MOUNT             = 165
	SYS_UMOUNT2           = 166
	SYS_PIVOT_ROOT        = 155
	SYS_CHROOT            = 161
	SYS_UNSHARE           = 272
	SYS_SETNS             = 308
	SYS_OPEN_TREE         = 428
	SYS_MOVE_MOUNT        = 429
	SYS_FSOPEN            = 430
	SYS_FSCONFIG          = 431
	SYS_FSMOUNT           = 432
	SYS_FSPICK            = 433
	SYS_MOUNT_SETATTR     = 442
	SYS_OPEN_BY_HANDLE_AT = 304
	SYS_NAME_TO_HANDLE_AT = 303
	SYS_PTRACE            = 101
	SYS_PROCESS_VM_READV  = 310
	SYS_PROCESS_VM_WRITEV = 311
	SYS_PIDFD_GETFD       = 438
	SYS_PROCESS_MADVISE   = 440
	SYS_KCMP              = 312
	SYS_KEYCTL            = 250
	SYS_ADD_KEY           = 248
	SYS_REQUEST_KEY       = 249
	SYS_BPF               = 321
	SYS_PERF_EVENT_OPEN   = 298
	SYS_USERFAULTFD       = 323
	SYS_IO_URING_SETUP    = 425
	SYS_IO_URING_ENTER    = 426
	SYS_IO_URING_REGISTER = 427
	SYS_KEXEC_LOAD        = 246
	SYS_KEXEC_FILE_LOAD   = 320
	SYS_INIT_MODULE       = 175
	SYS_FINIT_MODULE      = 313
	SYS_DELETE_MODULE     = 176
	SYS_REBOOT            = 169
	SYS_SWAPON            = 167
	SYS_SWAPOFF           = 168
	SYS_ACCT              = 163
	SYS_QUOTACTL          = 179
	SYS_QUOTACTL_FD       = 443
	SYS_SYSLOG            = 103
	SYS_SETTIMEOFDAY      = 164
	SYS_CLOCK_SETTIME     = 227
	SYS_ADJTIMEX          = 159
	SYS_CLOCK_ADJTIME     = 305
	SYS_LOOKUP_DCOOKIE    = 212
	SYS_VHANGUP           = 153
	SYS_IOPL              = 172
	SYS_IOPERM            = 173
	SYS_USELIB            = 134
)

const sysCloseRange = SYS_CLOSE_RANGE
