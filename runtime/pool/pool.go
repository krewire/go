// Package pool is a bounded worker pool with explicit backpressure and panic
// recovery (contracts POOL-* in docs/foundation/phase1/contracts.md).
//
// A Pool starts a fixed number of workers once; tasks wait in a bounded FIFO
// queue. When the queue is full the Policy decides: Block waits, Reject
// fails fast, Shed drops the oldest queued task. Every task runs inside
// supervisor.Guard, so a panicking task completes with a *supervisor.PanicError
// and never kills its worker or the process.
package pool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/krewire/krewire/runtime/supervisor"
)

// Policy selects the behaviour of Submit when the queue is full.
type Policy int

const (
	// Block waits for queue space until the Submit context is done (POOL-B).
	Block Policy = iota
	// Reject returns ErrFull immediately (POOL-R).
	Reject
	// Shed drops the oldest queued task with ErrShed to admit the new one (POOL-S).
	Shed
)

// Pool errors.
var (
	ErrFull   = errors.New("pool: queue full")
	ErrShed   = errors.New("pool: task shed by newer work")
	ErrClosed = errors.New("pool: closed")
)

// Config sizes a pool. Workers defaults to 1. Queue 0 means direct handoff
// (Submit succeeds only when a worker is idle or, with Block, becomes idle);
// Shed requires a queue and uses at least 1.
type Config struct {
	Workers int
	Queue   int
	Policy  Policy
}

// Stats is a snapshot of pool counters (POOL-4).
type Stats struct {
	Workers, Busy, Queued, QueueCap        int
	Submitted, Completed, Failed, Panicked uint64
	Rejected, Shed, Skipped                uint64
}

// Saturated reports pool starvation: every worker busy and the queue at
// least 90% full. Alert when it holds across consecutive samples, or when
// Rejected/Shed grow between samples (runbook: operational visibility §11).
func (s Stats) Saturated() bool {
	return s.Busy >= s.Workers && s.Queued*10 >= s.QueueCap*9
}

// Task is the handle for a submitted function.
type Task struct {
	ctx  context.Context
	fn   func(context.Context) error
	done chan struct{}
	err  error
}

// Done is closed when the task has finished, been shed, or been skipped.
func (t *Task) Done() <-chan struct{} { return t.done }

// Err returns the task result; valid after Done is closed.
func (t *Task) Err() error { return t.err }

// Wait blocks until the task finishes or ctx is done.
func (t *Task) Wait(ctx context.Context) error {
	select {
	case <-t.done:
		return t.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *Task) finish(err error) {
	t.err = err
	if t.done != nil { // nil for fire-and-forget tasks from Go
		close(t.done)
	}
}

// Pool is a bounded worker pool. The zero value is not usable; call New.
type Pool struct {
	cfg     Config
	queue   chan *Task
	closing chan struct{}
	mu      sync.RWMutex // guards sends on queue against close(queue)
	closed  bool
	once    sync.Once
	wg      sync.WaitGroup

	busy                                   atomic.Int64
	submitted, completed, failed, panicked atomic.Uint64
	rejected, shed, skipped                atomic.Uint64
}

// New starts cfg.Workers workers.
func New(cfg Config) *Pool {
	if cfg.Workers < 1 {
		cfg.Workers = 1
	}
	if cfg.Queue < 0 {
		cfg.Queue = 0
	}
	if cfg.Policy == Shed && cfg.Queue < 1 {
		cfg.Queue = 1
	}
	p := &Pool{cfg: cfg, queue: make(chan *Task, cfg.Queue), closing: make(chan struct{})}
	p.wg.Add(cfg.Workers)
	for range cfg.Workers {
		go p.worker()
	}
	return p
}

// worker runs tasks until the queue is closed. If a task calls
// runtime.Goexit the worker is replaced so capacity never shrinks.
func (p *Pool) worker() {
	exited := true
	defer func() {
		if exited {
			p.wg.Done()
			return
		}
		go p.worker() // Goexit unwound this worker; keep wg count, respawn
	}()
	for t := range p.queue {
		exited = false
		p.run(t)
		exited = true
	}
}

func (p *Pool) run(t *Task) {
	if err := t.ctx.Err(); err != nil { // POOL-3
		p.skipped.Add(1)
		t.finish(err)
		return
	}
	p.busy.Add(1)
	defer p.busy.Add(-1)
	supervisor.Guard(func() error { return t.fn(t.ctx) }, func(err error) {
		var pe *supervisor.PanicError
		switch {
		case errors.As(err, &pe) || errors.Is(err, supervisor.ErrGoexit):
			p.panicked.Add(1)
		case err != nil:
			p.failed.Add(1)
		}
		p.completed.Add(1)
		t.finish(err)
	})
}

// Submit queues fn according to the pool policy. The returned task reports
// fn's result; Submit's error reports admission failure only.
func (p *Pool) Submit(ctx context.Context, fn func(context.Context) error) (*Task, error) {
	return p.submit(&Task{ctx: ctx, fn: fn, done: make(chan struct{})})
}

// Go submits fn without a result handle (no completion channel is
// allocated); panics and errors are only counted in Stats.
func (p *Pool) Go(ctx context.Context, fn func(context.Context) error) error {
	_, err := p.submit(&Task{ctx: ctx, fn: fn})
	return err
}

func (p *Pool) submit(t *Task) (*Task, error) {
	ctx := t.ctx
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return nil, ErrClosed
	}
	select { // fast path
	case p.queue <- t:
		p.submitted.Add(1)
		return t, nil
	default:
	}
	switch p.cfg.Policy {
	case Reject:
		p.rejected.Add(1)
		return nil, ErrFull
	case Shed:
		for {
			select {
			case p.queue <- t:
				p.submitted.Add(1)
				return t, nil
			default:
			}
			select {
			case old := <-p.queue:
				p.shed.Add(1)
				old.finish(ErrShed)
			default: // a worker took it; retry the send
			}
		}
	default:
		select {
		case p.queue <- t:
			p.submitted.Add(1)
			return t, nil
		case <-p.closing:
			return nil, ErrClosed
		case <-ctx.Done():
			p.rejected.Add(1)
			return nil, ctx.Err()
		}
	}
}

// Close stops admission, runs the tasks already queued, and waits for every
// worker to exit (POOL-2). It is safe to call more than once.
func (p *Pool) Close() {
	p.once.Do(func() {
		close(p.closing) // release blocked Submits before taking the write lock
		p.mu.Lock()
		p.closed = true
		close(p.queue)
		p.mu.Unlock()
	})
	p.wg.Wait()
}

// Stats returns a snapshot of the pool counters.
func (p *Pool) Stats() Stats {
	return Stats{
		Workers: p.cfg.Workers, Busy: int(p.busy.Load()), Queued: len(p.queue), QueueCap: cap(p.queue),
		Submitted: p.submitted.Load(), Completed: p.completed.Load(), Failed: p.failed.Load(),
		Panicked: p.panicked.Load(), Rejected: p.rejected.Load(), Shed: p.shed.Load(), Skipped: p.skipped.Load(),
	}
}
