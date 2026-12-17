// Package task provides structured concurrency helpers (Both, All, Race)
// over goroutines with context cancellation and panic recovery.
package task

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

func safeCall[T any](ctx context.Context, fn func(context.Context) (T, error)) (res T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("task: panic: %v", r)
		}
	}()
	return fn(ctx)
}

// Both executes two typed tasks concurrently and returns both results.
func Both[A, B any](
	ctx context.Context,
	fa func(context.Context) (A, error),
	fb func(context.Context) (B, error),
) (A, B, error) {
	var (
		a    A
		b    B
		errA error
		errB error
		wg   sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		a, errA = safeCall(ctx, fa)
	}()
	go func() {
		defer wg.Done()
		b, errB = safeCall(ctx, fb)
	}()
	wg.Wait()
	return a, b, errors.Join(errA, errB)
}

// All executes all fns concurrently (up to limit goroutines if limit > 0)
// and returns results in the same order as fns.
func All[T any](ctx context.Context, limit int, fns ...func(context.Context) (T, error)) ([]T, error) {
	results := make([]T, len(fns))
	errs := make([]error, len(fns))

	var sem chan struct{}
	if limit > 0 {
		sem = make(chan struct{}, limit)
	}

	var wg sync.WaitGroup
	for i, fn := range fns {
		idx, f := i, fn
		wg.Add(1)
		go func() {
			defer wg.Done()
			if sem != nil {
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					errs[idx] = ctx.Err()
					return
				}
			}
			results[idx], errs[idx] = safeCall(ctx, f)
		}()
	}
	wg.Wait()
	return results, errors.Join(errs...)
}

// Race executes all fns concurrently and returns the first non-error result,
// canceling the remaining tasks.
func Race[T any](ctx context.Context, fns ...func(context.Context) (T, error)) (T, error) {
	var zero T
	if len(fns) == 0 {
		return zero, errors.New("task: no functions provided to Race")
	}
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type outcome struct {
		val T
		err error
	}
	ch := make(chan outcome, len(fns))
	for _, fn := range fns {
		f := fn
		go func() {
			v, err := safeCall(raceCtx, f)
			ch <- outcome{val: v, err: err}
		}()
	}

	var errs []error
	for range fns {
		out := <-ch
		if out.err == nil {
			cancel()
			return out.val, nil
		}
		errs = append(errs, out.err)
	}
	return zero, errors.Join(errs...)
}
