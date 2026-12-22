//go:build !windows

package workload

import "os"

func interrupt(p *os.Process) error { return p.Signal(os.Interrupt) }
