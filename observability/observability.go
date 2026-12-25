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

	// W3C Trace Context types.
	TraceID = telemetry.TraceID
	SpanID  = telemetry.SpanID

	// Metrics instrument types & units.
	MetricKind = telemetry.Kind
	MetricUnit = telemetry.Unit
)

const (
	HeaderTraceparent = telemetry.HeaderTraceparent
	HeaderTracestate  = telemetry.HeaderTracestate
	FlagSampled       = telemetry.FlagSampled

	KindCounter   = telemetry.KindCounter
	KindGauge     = telemetry.KindGauge
	KindHistogram = telemetry.KindHistogram

	UnitSeconds = telemetry.UnitSeconds
	UnitBytes   = telemetry.UnitBytes
	UnitCount   = telemetry.UnitCount
)
