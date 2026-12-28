// Package feasibility holds the Phase 1 feasibility harness (issue #170):
// throwaway prototypes and benchmarks that establish the baselines for
// bounded worker pools, memory governors, content-addressable build caching,
// and Unix socket handoff before the production packages are designed.
//
// The package contains no production code. Results are recorded in
// docs/foundation/runtime-feasibility-report.md together with the machine and
// toolchain they were measured on.
package feasibility
