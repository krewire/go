//go:build linux && !amd64 && !arm64

package supervisor

import "errors"

// The sandbox seccomp filter is only defined for amd64 and arm64; on other
// architectures the sandbox preflight fails, so strict_enforced refuses to
// start rather than run without a syscall filter.
const (
	seccompSupported = false
	seccompAuditArch = 0
	seccompX32Bit    = 0
)

var seccompArchDenied []uint32

// installSeccomp fails: there is no filter to install on this architecture.
func installSeccomp() error {
	return errors.New("no seccomp filter for this architecture")
}
