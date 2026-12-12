package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"sync"
	"time"
)

// DefaultGrace bounds how long a predecessor may drain before it is killed.
const DefaultGrace = 10 * time.Second

// Event reports one reload attempt to health monitoring hooks.
type Event struct {
	Generation int
	PID        int
	ReadyIn    time.Duration // successor start → ready
	Total      time.Duration // reload start → predecessor gone
	Fallback   bool          // stop-then-start (non-Unix)
	Err        error
}

// Stats aggregates reload outcomes (hot-reload success rate, #176).
type Stats struct {
	Reloads, Failures uint64
	LastReadyIn       time.Duration
	LastTotal         time.Duration
}

// SuccessRate returns successful reloads / attempts, or 1 with no attempts.
func (s Stats) SuccessRate() float64 {
	if s.Reloads+s.Failures == 0 {
		return 1
	}
	return float64(s.Reloads) / float64(s.Reloads+s.Failures)
}

// Runner owns listening sockets and swaps child processes without closing
// them (master-child shape; used by `krew dev`).
type Runner struct {
	Listeners []Listener
	Grace     time.Duration
	// OnEvent, if set, is called after every reload attempt.
	OnEvent func(Event)

	mu      sync.Mutex // serializes Reload and Stop
	smu     sync.Mutex // guards the fields below; never held while waiting
	current *Child
	gen     int
	stats   Stats
}

// Current returns the serving child, or nil.
func (r *Runner) Current() *Child {
	r.smu.Lock()
	defer r.smu.Unlock()
	return r.current
}

// Stats returns a snapshot of reload counters.
func (r *Runner) Stats() Stats {
	r.smu.Lock()
	defer r.smu.Unlock()
	return r.stats
}

// Reload starts cmd as the successor and, once it is ready, stops the
// previous child. On failure the previous child keeps serving (HAND-3).
func (r *Runner) Reload(ctx context.Context, cmd *exec.Cmd) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	grace := r.Grace
	if grace <= 0 {
		grace = DefaultGrace
	}
	begin := time.Now()
	old := r.Current()
	r.smu.Lock()
	ev := Event{Generation: r.gen + 1}
	r.smu.Unlock()
	child, err := Start(ctx, cmd, r.Listeners)
	if errors.Is(err, ErrUnsupported) {
		ev.Fallback = true
		if old != nil {
			old.Stop(grace)
		}
		if err = cmd.Start(); err == nil {
			child = watch(cmd)
		}
	}
	if err != nil {
		ev.Err = err
		r.smu.Lock()
		r.stats.Failures++
		r.smu.Unlock()
		r.emit(ev)
		return err
	}
	r.smu.Lock()
	r.current, r.gen = child, r.gen+1
	r.smu.Unlock()
	ev.PID, ev.ReadyIn = cmd.Process.Pid, child.ReadyIn
	if old != nil && !ev.Fallback {
		old.Stop(grace)
	}
	ev.Total = time.Since(begin)
	r.smu.Lock()
	r.stats.Reloads++
	r.stats.LastReadyIn, r.stats.LastTotal = ev.ReadyIn, ev.Total
	r.smu.Unlock()
	r.emit(ev)
	return nil
}

func (r *Runner) emit(ev Event) {
	if r.OnEvent != nil {
		r.OnEvent(ev)
	}
}

// Stop stops the current child and closes the runner's sockets.
func (r *Runner) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.Current(); c != nil {
		grace := r.Grace
		if grace <= 0 {
			grace = DefaultGrace
		}
		c.Stop(grace)
		r.smu.Lock()
		r.current = nil
		r.smu.Unlock()
	}
	closeAll(r.Listeners)
	r.Listeners = nil
}

// HealthHandler serves reload health as JSON for dashboards and alerts
// (runbook: operational visibility §12).
func (r *Runner) HealthHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.smu.Lock()
		s, gen, pid := r.stats, r.gen, 0
		if r.current != nil {
			pid = r.current.Cmd.Process.Pid
		}
		r.smu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"generation": gen, "pid": pid, "reloads": s.Reloads, "failures": s.Failures,
			"success_rate": s.SuccessRate(), "last_ready_ms": s.LastReadyIn.Milliseconds(),
			"last_reload_ms": s.LastTotal.Milliseconds(),
		})
	})
}
