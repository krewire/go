package queue

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// DeadLetterDriver extends Driver with Dead-Letter Queue (DLQ) inspection.
type DeadLetterDriver interface {
	Driver
	DeadLettered(ctx context.Context) ([]Job, error)
}

// DispatchAfter schedules a job to become available after delay.
func (w *Worker) DispatchAfter(ctx context.Context, name string, payload any, delay time.Duration) error {
	drv, nowFn := w.ensureInit()
	var raw []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw = b
	}
	return drv.Push(ctx, Job{
		Name:        name,
		Payload:     raw,
		AvailableAt: nowFn().Add(delay),
	})
}

// BackoffDelay computes exponential backoff for attempt (1-based) capped at maxDelay.
func BackoffDelay(attempt int, baseDelay, maxDelay time.Duration) time.Duration {
	if baseDelay <= 0 {
		baseDelay = time.Second
	}
	if maxDelay <= 0 {
		maxDelay = 5 * time.Minute
	}
	if attempt < 1 {
		attempt = 1
	}
	d := baseDelay
	for i := 1; i < attempt; i++ {
		if d >= maxDelay/2 {
			return maxDelay
		}
		d *= 2
	}
	if d > maxDelay {
		return maxDelay
	}
	return d
}

// DLQDriver wraps any Driver to capture jobs that exhaust MaxAttempts into a
// Dead-Letter Queue instead of dropping them.
type DLQDriver struct {
	Driver
	baseDelay time.Duration
	maxDelay  time.Duration
	mu        sync.RWMutex
	dlq       []Job
}

// NewDLQDriver wraps base with exponential backoff and a dead-letter store.
func NewDLQDriver(base Driver, baseDelay, maxDelay time.Duration) *DLQDriver {
	if base == nil {
		base = NewMemoryDriver()
	}
	return &DLQDriver{
		Driver:    base,
		baseDelay: baseDelay,
		maxDelay:  maxDelay,
	}
}

// Nack retries job with exponential backoff or moves it to the DLQ if MaxAttempts is reached.
func (d *DLQDriver) Nack(ctx context.Context, job Job, _ time.Duration) error {
	if job.MaxAttempts > 0 && job.Attempts >= job.MaxAttempts {
		d.mu.Lock()
		d.dlq = append(d.dlq, job)
		d.mu.Unlock()
		return nil
	}
	delay := BackoffDelay(job.Attempts, d.baseDelay, d.maxDelay)
	return d.Driver.Nack(ctx, job, delay)
}

// DeadLettered returns a snapshot of jobs that exhausted all retry attempts.
func (d *DLQDriver) DeadLettered(_ context.Context) ([]Job, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Job, len(d.dlq))
	copy(out, d.dlq)
	return out, nil
}
