// Package service defines contracts for application service providers.
//
// The contracts are owned by pkg.krewire.com/go/core/service so the core
// application container can name them without importing cloud; the names
// below are aliases kept for source compatibility. New code should import
// pkg.krewire.com/go/core/service directly.
package service

import coreservice "pkg.krewire.com/go/core/service"

// Registry is the dependency boundary exposed to providers during registration
// and lifecycle execution.
//
// Deprecated: use pkg.krewire.com/go/core/service.Registry.
type Registry = coreservice.Registry

// Provider contributes one named service to an application.
//
// Deprecated: use pkg.krewire.com/go/core/service.Provider.
type Provider = coreservice.Provider

// Starter is optionally implemented by providers that need startup work after
// all providers have registered their services.
//
// Deprecated: use pkg.krewire.com/go/core/service.Starter.
type Starter = coreservice.Starter

// Stopper is optionally implemented by providers that need graceful cleanup.
//
// Deprecated: use pkg.krewire.com/go/core/service.Stopper.
type Stopper = coreservice.Stopper
