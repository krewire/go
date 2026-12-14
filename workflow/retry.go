package workflow

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/krewire/krewire/resilience"
)

// DoWithRetry executes a durable step up to maxAttempts times with exponential
// backoff via krewire/resilience. If it succeeds, the step is recorded so future
// replays skip it.
func (r *Run) DoWithRetry(name string, maxAttempts int, baseDelay time.Duration, fn func(context.Context) error) error {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	return r.Do(name, func(ctx context.Context) error {
		return resilience.Retry(ctx, resilience.RetryOptions{
			MaxAttempts:  maxAttempts,
			InitialDelay: baseDelay,
		}, fn)
	})
}

// RecoverReady resumes all suspended workflow runs whose Sleep deadline has elapsed,
// looking up the workflow handler by state.Name in handlers.
func (e *Engine) RecoverReady(ctx context.Context, handlers map[string]func(*Run) error) (int, error) {
	e.ensureInit()
	ready, err := e.store.ListReady(ctx, e.now())
	if err != nil {
		return 0, err
	}
	var (
		resumed int
		errs    []error
	)
	for _, st := range ready {
		fn := handlers[st.Name]
		if fn == nil {
			errs = append(errs, fmt.Errorf("workflow: no handler registered for %q", st.Name))
			continue
		}
		if err := e.Execute(ctx, st.RunID, st.Name, fn); err != nil && !errors.Is(err, ErrSuspended) {
			errs = append(errs, err)
			continue
		}
		resumed++
	}
	return resumed, errors.Join(errs...)
}
