// Package schedule provides a Go-first fluent task scheduler supporting
// fixed intervals and 5-field cron expressions.
package schedule

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// TaskFunc is executed when a scheduled task is due.
type TaskFunc func(ctx context.Context) error

type taskEntry struct {
	name               string
	interval           time.Duration
	cron               *CronExpr
	fn                 TaskFunc
	lastRun            time.Time
	withoutOverlapping bool
	running            bool
	loc                *time.Location
}

// TaskHandle configures options on a registered scheduled task.
type TaskHandle struct {
	entry *taskEntry
	mu    *sync.Mutex
}

// WithoutOverlapping prevents concurrent execution if the previous run is still active.
func (h *TaskHandle) WithoutOverlapping() *TaskHandle {
	h.mu.Lock()
	h.entry.withoutOverlapping = true
	h.mu.Unlock()
	return h
}

// InLocation evaluates cron schedules in the given timezone.
func (h *TaskHandle) InLocation(loc *time.Location) *TaskHandle {
	h.mu.Lock()
	h.entry.loc = loc
	h.mu.Unlock()
	return h
}

// Scheduler registers and runs periodic tasks.
type Scheduler struct {
	mu    sync.Mutex
	tasks []*taskEntry
}

// New constructs an empty Scheduler.
func New() *Scheduler {
	return &Scheduler{}
}

// Every schedules fn to run at the given interval.
func (s *Scheduler) Every(interval time.Duration, name string, fn TaskFunc) *TaskHandle {
	e := &taskEntry{
		name:     name,
		interval: interval,
		fn:       fn,
	}
	s.mu.Lock()
	s.tasks = append(s.tasks, e)
	s.mu.Unlock()
	return &TaskHandle{entry: e, mu: &s.mu}
}

// EveryMinute schedules fn to run every minute.
func (s *Scheduler) EveryMinute(name string, fn TaskFunc) *TaskHandle {
	return s.Every(time.Minute, name, fn)
}

// Hourly schedules fn to run every hour.
func (s *Scheduler) Hourly(name string, fn TaskFunc) *TaskHandle {
	return s.Every(time.Hour, name, fn)
}

// Daily schedules fn to run every 24 hours.
func (s *Scheduler) Daily(name string, fn TaskFunc) *TaskHandle {
	return s.Every(24*time.Hour, name, fn)
}

// Cron schedules fn using a 5-field cron expression ("min hour dom month dow").
func (s *Scheduler) Cron(expr, name string, fn TaskFunc) (*TaskHandle, error) {
	parsed, err := ParseCron(expr)
	if err != nil {
		return nil, err
	}
	e := &taskEntry{
		name: name,
		cron: parsed,
		fn:   fn,
	}
	s.mu.Lock()
	s.tasks = append(s.tasks, e)
	s.mu.Unlock()
	return &TaskHandle{entry: e, mu: &s.mu}, nil
}

// RunDue executes all tasks that are due at now.
func (s *Scheduler) RunDue(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	tasks := append([]*taskEntry(nil), s.tasks...)
	s.mu.Unlock()

	var errs []error
	for _, t := range tasks {
		if t.fn == nil {
			continue
		}
		s.mu.Lock()
		evalNow := now
		if t.loc != nil {
			evalNow = now.In(t.loc)
		}
		if (t.withoutOverlapping && t.running) || !t.isDue(evalNow) {
			s.mu.Unlock()
			continue
		}
		t.lastRun = evalNow
		t.running = true
		s.mu.Unlock()

		err := t.fn(ctx)

		s.mu.Lock()
		t.running = false
		s.mu.Unlock()

		if err != nil {
			errs = append(errs, fmt.Errorf("schedule %s: %w", t.name, err))
		}
	}
	return errors.Join(errs...)
}

// Start runs RunDue on a 1-second ticker until ctx is canceled.
func (s *Scheduler) Start(ctx context.Context) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case now := <-ticker.C:
			_ = s.RunDue(ctx, now.UTC())
		}
	}
}

func (t *taskEntry) isDue(now time.Time) bool {
	if t.cron != nil {
		trunc := now.Truncate(time.Minute)
		if !t.lastRun.IsZero() && !t.lastRun.Truncate(time.Minute).Before(trunc) {
			return false
		}
		return t.cron.Matches(now)
	}
	if t.interval <= 0 {
		return false
	}
	return t.lastRun.IsZero() || now.Sub(t.lastRun) >= t.interval
}
