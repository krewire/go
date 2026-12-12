package synctime

import (
	"container/heap"
	"context"
	"sync"
	"time"
)

// Epoch is the default start time of a Virtual clock. A fixed start keeps
// outputs that embed timestamps reproducible.
var Epoch = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)

// Option configures a Virtual clock.
type Option func(*Virtual)

// WithStart sets the initial virtual time (default Epoch).
func WithStart(t time.Time) Option { return func(v *Virtual) { v.now = t } }

// WithAutoStep makes Sleep advance the clock itself instead of blocking until
// another goroutine calls Advance. Auto-stepping is deterministic only when a
// single goroutine drives time (contract VT-5).
func WithAutoStep() Option { return func(v *Virtual) { v.auto = true } }

// Virtual is a deterministic clock driven by a priority queue of pending
// events ordered by (deadline, sequence number). Time moves only when Advance,
// AdvanceTo or Step is called (or Sleep in auto-step mode). It is safe for
// concurrent use.
type Virtual struct {
	mu      sync.Mutex
	now     time.Time
	seq     uint64
	q       eventQueue
	auto    bool
	fired   uint64
	changed chan struct{}
}

// NewVirtual returns a virtual clock starting at Epoch unless WithStart is
// given.
func NewVirtual(opts ...Option) *Virtual {
	v := &Virtual{now: Epoch, changed: make(chan struct{})}
	for _, o := range opts {
		o(v)
	}
	return v
}

var _ Clock = (*Virtual)(nil)

type event struct {
	when   time.Time
	seq    uint64
	index  int // position in the heap; -1 when not queued
	period time.Duration
	ch     chan time.Time
	fn     func()
}

type eventQueue []*event

func (q eventQueue) Len() int { return len(q) }
func (q eventQueue) Less(i, j int) bool {
	if q[i].when.Equal(q[j].when) {
		return q[i].seq < q[j].seq
	}
	return q[i].when.Before(q[j].when)
}
func (q eventQueue) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]
	q[i].index = i
	q[j].index = j
}
func (q *eventQueue) Push(x any) {
	e := x.(*event)
	e.index = len(*q)
	*q = append(*q, e)
}
func (q *eventQueue) Pop() any {
	old := *q
	e := old[len(old)-1]
	old[len(old)-1] = nil
	*q = old[:len(old)-1]
	e.index = -1
	return e
}

// notifyLocked wakes WaitPending callers. v.mu must be held.
func (v *Virtual) notifyLocked() {
	close(v.changed)
	v.changed = make(chan struct{})
}

// scheduleLocked queues e at v.now+d. v.mu must be held.
func (v *Virtual) scheduleLocked(e *event, d time.Duration) {
	v.seq++
	e.seq = v.seq
	e.when = v.now.Add(d)
	heap.Push(&v.q, e)
	v.notifyLocked()
}

// unscheduleLocked removes e if queued and reports whether it was.
func (v *Virtual) unscheduleLocked(e *event) bool {
	if e.index < 0 {
		return false
	}
	heap.Remove(&v.q, e.index)
	v.notifyLocked()
	return true
}

// Now returns the current virtual time.
func (v *Virtual) Now() time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.now
}

// Since returns Now().Sub(t).
func (v *Virtual) Since(t time.Time) time.Duration { return v.Now().Sub(t) }

// Until returns t.Sub(Now()).
func (v *Virtual) Until(t time.Time) time.Duration { return t.Sub(v.Now()) }

// Pending returns the number of armed timers, tickers and sleepers.
func (v *Virtual) Pending() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.q)
}

// Fired returns the total number of events dispatched so far.
func (v *Virtual) Fired() uint64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.fired
}

// WaitPending blocks until at least n events are pending or ctx ends. Tests
// call it before Advance so the code under test has armed its timers; this
// replaces "sleep a little and hope" synchronisation.
func (v *Virtual) WaitPending(ctx context.Context, n int) error {
	for {
		v.mu.Lock()
		if len(v.q) >= n {
			v.mu.Unlock()
			return nil
		}
		ch := v.changed
		v.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Advance moves time forward by d, dispatching every event due on the way.
func (v *Virtual) Advance(d time.Duration) {
	v.mu.Lock()
	target := v.now.Add(d)
	v.mu.Unlock()
	v.AdvanceTo(target)
}

// AdvanceTo moves time forward to t (never backwards), dispatching due events
// in (deadline, sequence) order. Each event observes Now() equal to its own
// deadline. Channel sends never block; AfterFunc callbacks run synchronously
// on the calling goroutine, outside the clock lock, in dispatch order.
func (v *Virtual) AdvanceTo(t time.Time) {
	for v.dispatchOne(t) {
	}
}

// Step advances to the earliest pending deadline and dispatches every event
// due at that instant. It reports false when nothing is pending.
func (v *Virtual) Step() bool {
	v.mu.Lock()
	if len(v.q) == 0 {
		v.mu.Unlock()
		return false
	}
	t := v.q[0].when
	v.mu.Unlock()
	v.AdvanceTo(t)
	return true
}

// dispatchOne fires the next event due at or before t. When none is due it
// sets the clock to t (if later) and returns false.
func (v *Virtual) dispatchOne(t time.Time) bool {
	v.mu.Lock()
	if len(v.q) == 0 || v.q[0].when.After(t) {
		if t.After(v.now) {
			v.now = t
		}
		v.mu.Unlock()
		return false
	}
	e := heap.Pop(&v.q).(*event)
	if e.when.After(v.now) {
		v.now = e.when
	}
	when := e.when
	if e.period > 0 {
		v.seq++
		e.seq = v.seq
		e.when = e.when.Add(e.period)
		heap.Push(&v.q, e)
	}
	v.fired++
	v.notifyLocked()
	ch, fn := e.ch, e.fn
	v.mu.Unlock()
	if fn != nil {
		fn()
	} else {
		select {
		case ch <- when:
		default: // receiver is behind; drop like a real ticker
		}
	}
	return true
}

// Sleep blocks until the clock has advanced by d. In auto-step mode the
// caller advances the clock itself.
func (v *Virtual) Sleep(d time.Duration) {
	if d <= 0 {
		return
	}
	if v.auto {
		v.Advance(d)
		return
	}
	<-v.After(d)
}

// After is NewTimer(d).C().
func (v *Virtual) After(d time.Duration) <-chan time.Time { return v.NewTimer(d).C() }

// Tick is NewTicker(d).C(); it returns nil for d <= 0 like time.Tick.
func (v *Virtual) Tick(d time.Duration) <-chan time.Time {
	if d <= 0 {
		return nil
	}
	return v.NewTicker(d).C()
}

// NewTimer arms a one-shot timer. A non-positive d fires immediately.
func (v *Virtual) NewTimer(d time.Duration) Timer {
	t := &vTimer{v: v, e: &event{index: -1, ch: make(chan time.Time, 1)}}
	t.arm(d)
	return t
}

// AfterFunc calls f once the clock reaches Now()+d. Callbacks dispatched by
// Advance run on the advancing goroutine; a non-positive d runs f on a new
// goroutine, matching time.AfterFunc.
func (v *Virtual) AfterFunc(d time.Duration, f func()) Timer {
	t := &vTimer{v: v, e: &event{index: -1, fn: f}}
	t.arm(d)
	return t
}

// NewTicker arms a periodic ticker. It panics for d <= 0 like time.NewTicker.
func (v *Virtual) NewTicker(d time.Duration) Ticker {
	if d <= 0 {
		panic("synctime: non-positive interval for NewTicker")
	}
	t := &vTicker{v: v, e: &event{index: -1, ch: make(chan time.Time, 1), period: d}}
	v.mu.Lock()
	v.scheduleLocked(t.e, d)
	v.mu.Unlock()
	return t
}

type vTimer struct {
	v *Virtual
	e *event
}

func (t *vTimer) C() <-chan time.Time { return t.e.ch }

// arm schedules the timer; it must be called without t.v.mu held.
func (t *vTimer) arm(d time.Duration) {
	v := t.v
	if d > 0 {
		v.mu.Lock()
		v.scheduleLocked(t.e, d)
		v.mu.Unlock()
		return
	}
	v.mu.Lock()
	now := v.now
	v.fired++
	v.mu.Unlock()
	if t.e.fn != nil {
		go t.e.fn()
		return
	}
	t.e.ch <- now // buffer is empty: arm is only called on a drained timer
}

// drainLocked discards a value left in the channel by an earlier firing.
func (t *vTimer) drainLocked() {
	if t.e.ch == nil {
		return
	}
	select {
	case <-t.e.ch:
	default:
	}
}

func (t *vTimer) Stop() bool {
	t.v.mu.Lock()
	defer t.v.mu.Unlock()
	was := t.v.unscheduleLocked(t.e)
	t.drainLocked()
	return was
}

func (t *vTimer) Reset(d time.Duration) bool {
	t.v.mu.Lock()
	was := t.v.unscheduleLocked(t.e)
	t.drainLocked()
	t.v.mu.Unlock()
	t.arm(d)
	return was
}

type vTicker struct {
	v *Virtual
	e *event
}

func (t *vTicker) C() <-chan time.Time { return t.e.ch }

func (t *vTicker) Stop() {
	t.v.mu.Lock()
	defer t.v.mu.Unlock()
	t.v.unscheduleLocked(t.e)
}

func (t *vTicker) Reset(d time.Duration) {
	if d <= 0 {
		panic("synctime: non-positive interval for Ticker.Reset")
	}
	t.v.mu.Lock()
	defer t.v.mu.Unlock()
	t.v.unscheduleLocked(t.e)
	t.e.period = d
	t.v.scheduleLocked(t.e, d)
}
