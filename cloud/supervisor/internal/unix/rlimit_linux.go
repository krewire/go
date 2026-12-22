//go:build linux && !mips && !mipsle && !mips64 && !mips64le

package unix

// RLIMIT_NPROC is absent from package syscall (asm-generic/resource.h).
const RLIMIT_NPROC = 0x6
