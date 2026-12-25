//go:build !linux

package screen

import "errors"

type rawState struct{}

func enableRaw(_ int) (*rawState, error) {
	return nil, errors.New("screen: raw terminal mode unsupported on this platform")
}

func restoreRaw(_ int, _ *rawState) {}
