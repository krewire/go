//go:build linux

package supervisor

import (
	"fmt"

	"pkg.krewire.com/go/cloud/supervisor/internal/unix"
)

const rlimitsSupported = true

// applyResourceLimits sets rlimits on a running process with prlimit(2).
func applyResourceLimits(pid int, l ResourceLimits) error {
	set := func(resource int, name string, v uint64) error {
		if v == 0 {
			return nil
		}
		lim := &unix.Rlimit{Cur: v, Max: v}
		if err := unix.Prlimit(pid, resource, lim, nil); err != nil {
			return fmt.Errorf("set %s=%d on pid %d: %w", name, v, pid, err)
		}
		return nil
	}
	if err := set(unix.RLIMIT_NOFILE, "RLIMIT_NOFILE", l.NoFile); err != nil {
		return err
	}
	if err := set(unix.RLIMIT_NPROC, "RLIMIT_NPROC", l.NProc); err != nil {
		return err
	}
	return set(unix.RLIMIT_AS, "RLIMIT_AS", l.AddressSpaceMB*1024*1024)
}
