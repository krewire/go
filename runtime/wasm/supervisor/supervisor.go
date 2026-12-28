// Package supervisor provides structured task trees with panic recovery
// boundaries (contracts SUP-* and PANIC-* in
// docs/foundation/runtime-contracts.md).
//
// A Group owns a context derived from its parent. Every task started with Go
// or Sub receives that context; the first failure cancels it, and Wait
// returns only after every task and descendant group has returned, so no
// goroutine outlives the tree that started it.
//
// lifecycle.Supervisor starts and stops modules; this package supervises the
// goroutines inside a module.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
)

// ErrGoexit reports a task that called runtime.Goexit (PANIC-3).
var ErrGoexit = errors.New("supervisor: task called runtime.Goexit")

// PanicError is a panic trapped by Protect.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("supervisor: panic: %v", e.Value) }

// Unwrap exposes a panicked error value to errors.Is / errors.As.
func (e *PanicError) Unwrap() error {
	err, _ := e.Value.(error)
	return err
}

// Protect runs fn and converts a panic into a *PanicError (PANIC-1).
func Protect(fn func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = &PanicError{Value: v, Stack: debug.Stack()}
		}
	}()
	return fn()
}

// Guard runs fn inside Protect and passes the outcome to report exactly once.
// If fn calls runtime.Goexit, report receives ErrGoexit before the calling
// goroutine exits (PANIC-3); Goexit itself cannot be stopped.
func Guard(fn func() error, report func(error)) {
	returned := false
	defer func() {
		if !returned {
			report(ErrGoexit)
		}
	}()
	err := Protect(fn)
	returned = true
	report(err)
}

// Group is a node in a supervision tree.
type Group struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	wg     sync.WaitGroup

	mu   sync.Mutex
	errs []error
}

// New returns a root group whose context is derived from parent (SUP-1).
func New(parent context.Context) *Group {
	ctx, cancel := context.WithCancelCause(parent)
	return &Group{ctx: ctx, cancel: cancel}
}

// Context returns the group's context, cancelled on the first failure, on
// parent cancellation, or after Wait returns.
func (g *Group) Context() context.Context { return g.ctx }

// Cancel cancels the group and all its descendants.
func (g *Group) Cancel() { g.cancel(context.Canceled) }

// Go starts fn inside the panic boundary. It returns the cancellation cause
// without starting fn when the group is already done (SUP-4).
func (g *Group) Go(fn func(ctx context.Context) error) error {
	if g.ctx.Err() != nil {
		return context.Cause(g.ctx)
	}
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		Guard(func() error { return fn(g.ctx) }, func(err error) {
			if err != nil {
				g.fail(err)
			}
		})
	}()
	return nil
}

// Sub starts fn as a task that owns a child group. The task completes when fn
// has returned and the child group has been waited on, so a child never
// outlives its parent (SUP-2). Child failures propagate to g.
func (g *Group) Sub(fn func(child *Group) error) error {
	return g.Go(func(ctx context.Context) (err error) {
		child := New(ctx)
		returned := false
		defer func() {
			if !returned { // panic or Goexit in fn: stop the subtree first
				child.Cancel()
			}
			if werr := child.Wait(); returned {
				err = werr
			}
		}()
		if e := fn(child); e != nil {
			child.fail(e)
		}
		returned = true
		return nil
	})
}

// fail records err; the first failure cancels the group (SUP-3). Context
// errors that merely echo an earlier cancellation are not recorded again.
func (g *Group) fail(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.errs) > 0 && g.ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return
	}
	g.errs = append(g.errs, err)
	if len(g.errs) == 1 {
		g.cancel(err)
	}
}

// Wait blocks until every task in the group (and, through Sub, every
// descendant) has returned, cancels the group's context, and returns the
// first failure joined with later ones, or nil.
func (g *Group) Wait() error {
	g.wg.Wait()
	g.cancel(context.Canceled)
	g.mu.Lock()
	defer g.mu.Unlock()
	return errors.Join(g.errs...)
}
