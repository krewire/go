// Package service defines contracts for application service providers,
// services, and executable domain actions.
package service

import "context"

// Registry is the dependency boundary exposed to providers during registration
// and lifecycle execution.
type Registry interface {
	Set(name string, value any) error
	Get(name string) (any, bool)
}

// Provider contributes one named service to an application.
type Provider interface {
	Name() string
	Register(Registry) error
}

// Starter is optionally implemented by providers that need startup work after
// all providers have registered their services.
type Starter interface {
	Start(context.Context, Registry) error
}

// Stopper is optionally implemented by providers that need graceful cleanup.
type Stopper interface {
	Stop(context.Context, Registry) error
}

// Service marks a named domain or application service unit.
type Service interface {
	Name() string
}

// Action defines a single-purpose executable use case or application command
// taking an input DTO/command and returning a typed result.
type Action[In any, Out any] interface {
	Execute(ctx context.Context, input In) (Out, error)
}

// ActionFunc adapts a function into an Action[In, Out].
type ActionFunc[In any, Out any] func(ctx context.Context, input In) (Out, error)

// Execute invokes the underlying action function.
func (fn ActionFunc[In, Out]) Execute(ctx context.Context, input In) (Out, error) {
	return fn(ctx, input)
}
