//go:build !linux

package supervisor

const rlimitsSupported = false

func applyResourceLimits(_ int, l ResourceLimits) error {
	if l.IsZero() {
		return nil
	}
	return ErrIsolationUnavailable
}
