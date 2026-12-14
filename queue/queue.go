// Package queue provides a minimal, pure-Go background job queue and worker
// with in-memory, storage.KV, and fake testing drivers.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/krewire/krewire/storage"
)

// ErrUnknownJob is returned when a worker receives a job with no registered handler.
var ErrUnknownJob = errors.New("queue: unknown job handler")

// Job represents a queued background task.
type Job struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Payload     []byte    `json:"payload"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
	AvailableAt time.Time `json:"available_at"`
}

// Driver persists and pops queued jobs.
type Driver interface {
	Push(ctx context.Context, job Job) error
	Pop(ctx context.Context, now time.Time) (*Job, bool, error)
	Ack(ctx context.Context, id string) error
	Nack(ctx context.Context, job Job, delay time.Duration) error
	Len(ctx context.Context) (int, error)
}

// MemoryDriver is an in-memory Driver safe for concurrent use.
type MemoryDriver struct {
	mu   sync.Mutex
	jobs []Job
	seq  atomic.Uint64
}

// NewMemoryDriver creates an empty MemoryDriver.
func NewMemoryDriver() *MemoryDriver {
	return &MemoryDriver{}
}

func (m *MemoryDriver) Push(_ context.Context, job Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job.ID == "" {
		job.ID = "job-" + strconv.FormatUint(m.seq.Add(1), 10)
	}
	if job.MaxAttempts <= 0 {
		job.MaxAttempts = 3
	}
	m.jobs = append(m.jobs, job)
	return nil
}

func (m *MemoryDriver) Pop(_ context.Context, now time.Time) (*Job, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, j := range m.jobs {
		if j.AvailableAt.IsZero() || !now.Before(j.AvailableAt) {
			j.Attempts++
			m.jobs = append(m.jobs[:i], m.jobs[i+1:]...)
			return &j, true, nil
		}
	}
	return nil, false, nil
}

func (m *MemoryDriver) Ack(_ context.Context, _ string) error { return nil }

func (m *MemoryDriver) Nack(_ context.Context, job Job, delay time.Duration) error {
	if job.Attempts >= job.MaxAttempts {
		return nil
	}
	job.AvailableAt = time.Now().UTC().Add(delay)
	m.mu.Lock()
	m.jobs = append(m.jobs, job)
	m.mu.Unlock()
	return nil
}

func (m *MemoryDriver) Len(_ context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.jobs), nil
}

// KVDriver persists jobs in a storage.KV backend.
type KVDriver struct {
	kv     storage.KV
	prefix string
	seq    atomic.Uint64
}

// NewKVDriver creates a Driver backed by kv.
func NewKVDriver(kv storage.KV, prefix string) *KVDriver {
	if prefix == "" {
		prefix = "queue:"
	}
	return &KVDriver{kv: kv, prefix: prefix}
}

func (k *KVDriver) Push(ctx context.Context, job Job) error {
	if job.ID == "" {
		job.ID = strconv.FormatInt(time.Now().UnixNano(), 10) + "-" + strconv.FormatUint(k.seq.Add(1), 10)
	}
	if job.MaxAttempts <= 0 {
		job.MaxAttempts = 3
	}
	b, err := json.Marshal(job)
	if err != nil {
		return err
	}
	return k.kv.Put(ctx, k.prefix+job.ID, b)
}

func (k *KVDriver) Pop(ctx context.Context, now time.Time) (*Job, bool, error) {
	keys, err := k.kv.List(ctx, k.prefix)
	if err != nil {
		return nil, false, err
	}
	for _, key := range keys {
		raw, ok, err := k.kv.Get(ctx, key)
		if err != nil || !ok {
			continue
		}
		var j Job
		if err := json.Unmarshal(raw, &j); err != nil {
			continue
		}
		if j.AvailableAt.IsZero() || !now.Before(j.AvailableAt) {
			j.Attempts++
			if err := k.kv.Delete(ctx, key); err != nil {
				return nil, false, err
			}
			return &j, true, nil
		}
	}
	return nil, false, nil
}

func (k *KVDriver) Ack(_ context.Context, _ string) error { return nil }

func (k *KVDriver) Nack(ctx context.Context, job Job, delay time.Duration) error {
	if job.Attempts >= job.MaxAttempts {
		return nil
	}
	job.AvailableAt = time.Now().UTC().Add(delay)
	return k.Push(ctx, job)
}

func (k *KVDriver) Len(ctx context.Context) (int, error) {
	keys, err := k.kv.List(ctx, k.prefix)
	if err != nil {
		return 0, err
	}
	return len(keys), nil
}

// FakeDriver records pushed jobs for testing without executing them.
type FakeDriver struct {
	MemoryDriver
	mu     sync.RWMutex
	pushed []Job
}

// NewFakeDriver creates a FakeDriver.
func NewFakeDriver() *FakeDriver { return &FakeDriver{} }

func (f *FakeDriver) Push(ctx context.Context, job Job) error {
	f.mu.Lock()
	f.pushed = append(f.pushed, job)
	f.mu.Unlock()
	return f.MemoryDriver.Push(ctx, job)
}

// Pushed returns all jobs pushed to this FakeDriver.
func (f *FakeDriver) Pushed() []Job {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]Job, len(f.pushed))
	copy(out, f.pushed)
	return out
}

// HasPushed reports whether a job with name was pushed.
func (f *FakeDriver) HasPushed(name string) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, j := range f.pushed {
		if j.Name == name {
			return true
		}
	}
	return false
}

// HandlerFunc processes a single queued job.
type HandlerFunc func(ctx context.Context, payload []byte) error

// Worker dispatches popped jobs to registered handlers.
type Worker struct {
	driver   Driver
	handlers map[string]HandlerFunc
	mu       sync.RWMutex
	now      func() time.Time
}

// NewWorker creates a Worker backed by driver.
func NewWorker(driver Driver) *Worker {
	if driver == nil {
		driver = NewMemoryDriver()
	}
	return &Worker{
		driver:   driver,
		handlers: make(map[string]HandlerFunc),
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (w *Worker) ensureInit() (Driver, func() time.Time) {
	w.mu.Lock()
	if w.driver == nil {
		w.driver = NewMemoryDriver()
	}
	if w.handlers == nil {
		w.handlers = make(map[string]HandlerFunc)
	}
	if w.now == nil {
		w.now = func() time.Time { return time.Now().UTC() }
	}
	drv, nowFn := w.driver, w.now
	w.mu.Unlock()
	return drv, nowFn
}

// Register binds a handler function to a job name.
func (w *Worker) Register(name string, fn HandlerFunc) {
	w.mu.Lock()
	if w.handlers == nil {
		w.handlers = make(map[string]HandlerFunc)
	}
	w.handlers[name] = fn
	w.mu.Unlock()
}

// Dispatch marshals payload as JSON and pushes a job onto the driver.
func (w *Worker) Dispatch(ctx context.Context, name string, payload any) error {
	drv, _ := w.ensureInit()
	var raw []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("queue: marshal payload: %w", err)
		}
		raw = b
	}
	return drv.Push(ctx, Job{Name: name, Payload: raw})
}

// ProcessOne pops and executes at most one ready job.
func (w *Worker) ProcessOne(ctx context.Context) (bool, error) {
	drv, nowFn := w.ensureInit()
	job, ok, err := drv.Pop(ctx, nowFn())
	if err != nil || !ok {
		return false, err
	}
	w.mu.RLock()
	fn := w.handlers[job.Name]
	w.mu.RUnlock()
	if fn == nil {
		_ = drv.Nack(ctx, *job, time.Second)
		return true, fmt.Errorf("%w: %s", ErrUnknownJob, job.Name)
	}
	if err := fn(ctx, job.Payload); err != nil {
		_ = drv.Nack(ctx, *job, time.Second)
		return true, err
	}
	return true, drv.Ack(ctx, job.ID)
}

// Run polls for jobs until ctx is canceled.
func (w *Worker) Run(ctx context.Context, pollInterval time.Duration) error {
	if pollInterval <= 0 {
		pollInterval = 100 * time.Millisecond
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		processed, err := w.ProcessOne(ctx)
		if err != nil {
			// continue polling unless canceled
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		if !processed {
			timer := time.NewTimer(pollInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
}
