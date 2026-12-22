// Package unix is the supervisor's first-party Linux system-call surface.
//
// It exposes exactly the constants, types and wrappers the sandbox needs,
// with the same names and signatures as the subset of golang.org/x/sys/unix
// it replaces, built only on the standard library's syscall package. Values
// the syscall package does not carry (newer prctl options, seccomp and
// capability ABI constants, syscall numbers added after Go froze syscall)
// are spelled out from the Linux UAPI headers; unix_linux_test.go pins them.
//
// The package is internal to the supervisor and is not a general-purpose
// replacement for golang.org/x/sys/unix.
package unix
