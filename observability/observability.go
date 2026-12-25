// Package observability provides a unified entry point for Krewire runtime
// telemetry, diagnostics bundles, and health checks. Subpackages remain
// available for backward compatibility.
package observability

import telemetry "pkg.krewire.com/go/observability/telemetry"

type (
	Severity    = telemetry.Severity
	Finding     = telemetry.Finding
	RuntimeInfo = telemetry.RuntimeInfo
	BuildInfo   = telemetry.BuildInfo
	Bundle      = telemetry.Bundle
	DoctorCheck = telemetry.DoctorCheck
	Diagnostics = telemetry.Diagnostics
)
