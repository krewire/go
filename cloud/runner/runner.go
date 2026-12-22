// Package runner defines the runtime contract for Krewire workloads.
//
// The contract is owned by pkg.krewire.com/go/core/runner so the core
// application container can name it without importing cloud; the names below
// are aliases kept for source compatibility. New code should import
// pkg.krewire.com/go/core/runner directly.
package runner

import corerunner "pkg.krewire.com/go/core/runner"

// Runner executes one application runtime after services have been registered
// and started.
//
// Deprecated: use pkg.krewire.com/go/core/runner.Runner.
type Runner = corerunner.Runner

// Func adapts a function into a Runner.
//
// Deprecated: use pkg.krewire.com/go/core/runner.Func.
type Func = corerunner.Func
