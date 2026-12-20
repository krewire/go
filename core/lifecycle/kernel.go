// Package lifecycle provides the imperative control plane that boots,
// supervises, and executes projects: Kernel, Registry, Executor, and
// Supervisor. It is the mechanics half of the Krewire Kernel, paired with the
// declarative rules in kern/model.
package lifecycle

import (
	"context"

	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/model"
)

// Kernel is the central executor for the Krewire ecosystem.
type Kernel struct {
	Project    model.Project
	Registry   *Registry
	Supervisor *Supervisor
	Executor   Executor
	exec       *executor
}

// New creates a Kernel for the given project, validating it.
func New(project model.Project) (*Kernel, error) {
	if err := project.Validate(); err != nil {
		return nil, err
	}
	reg := NewRegistry()
	sup := NewSupervisor()
	exec := newExecutor()
	return &Kernel{
		Project:    project,
		Registry:   reg,
		Supervisor: sup,
		Executor:   exec,
		exec:       exec,
	}, nil
}

// Use registers modules and returns the receiver for chaining.
func (k *Kernel) Use(modules ...Module) *Kernel {
	for _, m := range modules {
		_ = k.Registry.Register(m) // duplicate will be surfaced in Boot
		// If module is startable, add to supervisor
		if s, ok := m.(Startable); ok {
			k.Supervisor.Add(s)
		}
	}
	return k
}

// RegisterHandler registers a project execution handler.
func (k *Kernel) RegisterHandler(fn func(context.Context) errs.ExitCode) {
	k.exec.Register(fn)
}

// Boot initializes all registered modules in dependency order.
func (k *Kernel) Boot(ctx context.Context) error {
	for _, m := range k.Registry.Ordered() {
		if err := m.Init(k); err != nil {
			if _, ok := err.(*errs.Error); ok {
				return err
			}
			return errs.FailureError(err.Error())
		}
	}
	return nil
}

// Execute runs the project via the registered handler.
func (k *Kernel) Execute(ctx context.Context) errs.ExitCode {
	return k.Executor.Execute(ctx)
}

// Shutdown gracefully stops supervised modules.
func (k *Kernel) Shutdown(ctx context.Context) error {
	return k.Supervisor.Stop(ctx)
}
