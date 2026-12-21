// Package worker provides composable, supervised background job runners
// for Krewire Framework applications without restricting project shape.
package worker

import (
	"context"
	"log/slog"
	"sync"
)

// TaskFunc executes a supervised background job until ctx is canceled or it finishes.
type TaskFunc func(ctx context.Context) error

type entry struct {
	name string
	fn   TaskFunc
}

// Manager supervises background workers attached to a Krewire Application.
type Manager struct {
	logger  *slog.Logger
	mu      sync.Mutex
	entries []entry
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewManager constructs a background worker Manager.
func NewManager(logger *slog.Logger) *Manager {
	return &Manager{logger: logger}
}

// Add registers a named background worker task.
func (m *Manager) Add(name string, fn TaskFunc) {
	if fn == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, entry{name: name, fn: fn})
}

// Count returns the number of registered workers.
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

// Start launches all registered workers in supervised goroutines bound to ctx.
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	runCtx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	tasks := make([]entry, len(m.entries))
	copy(tasks, m.entries)
	m.mu.Unlock()

	for _, t := range tasks {
		t := t
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			if err := t.fn(runCtx); err != nil && runCtx.Err() == nil && m.logger != nil {
				m.logger.Error("worker exited with error", "worker", t.name, "error", err)
			}
		}()
	}
}

// Stop cancels all running workers and waits for them to drain.
func (m *Manager) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
}
