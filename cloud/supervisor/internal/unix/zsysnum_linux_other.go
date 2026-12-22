//go:build linux && !amd64 && !arm64

package unix

// The sandbox seccomp filter is only defined for amd64 and arm64, so other
// architectures carry no syscall table here. CloseRange reports ENOSYS on
// them, and its caller falls back to marking descriptors close-on-exec one
// by one.
const sysCloseRange = 0
