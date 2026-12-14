// Package workflow provides a pure-Go durable multi-step workflow engine
// with deterministic replay, persisted step outputs, and non-blocking sleeps.
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/krewire/krewire/storage"
)

// Status represents the lifecycle state of a workflow run.
type Status string

const (
	StatusRunning   Status = "running"
	StatusSuspended Status = "suspended"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
)

var (
	// ErrSuspended is returned when a workflow pauses at a Sleep step.
	ErrSuspended = errors.New("workflow: suspended")
	// ErrRunNotFound is returned when resuming an unknown run ID.
	ErrRunNotFound = errors.New("workflow: run not found")
)

// State holds the persisted execution state for a single workflow run.
type State struct {
	RunID     string                     `json:"run_id"`
	Name      string                     `json:"name"`
	Status    Status                     `json:"status"`
	Steps     map[string]json.RawMessage `json:"steps,omitempty"`
	WakeAt    *time.Time                 `json:"wake_at,omitempty"`
	Error     string                     `json:"error,omitempty"`
	UpdatedAt time.Time                  `json:"updated_at"`
}

// Store persists workflow run states across restarts.
type Store interface {
	Load(ctx context.Context, runID string) (*State, bool, error)
	Save(ctx context.Context, state *State) error
	ListReady(ctx context.Context, now time.Time) ([]*State, error)
}

// MemoryStore is an in-memory Store safe for concurrent use.
type MemoryStore struct {
	mu     sync.RWMutex
	states map[string]*State
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{states: make(map[string]*State)}
}

func (m *MemoryStore) Load(_ context.Context, runID string) (*State, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st, ok := m.states[runID]
	if !ok {
		return nil, false, nil
	}
	return cloneState(st), true, nil
}

func (m *MemoryStore) Save(_ context.Context, state *State) error {
	m.mu.Lock()
	if m.states == nil {
		m.states = make(map[string]*State)
	}
	m.states[state.RunID] = cloneState(state)
	m.mu.Unlock()
	return nil
}

func (m *MemoryStore) ListReady(_ context.Context, now time.Time) ([]*State, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*State
	for _, st := range m.states {
		if st.Status == StatusSuspended && st.WakeAt != nil && !now.Before(*st.WakeAt) {
			out = append(out, cloneState(st))
		}
	}
	return out, nil
}

// KVStore persists workflow states in a storage.KV backend.
type KVStore struct {
	kv     storage.KV
	prefix string
}

// NewKVStore creates a Store backed by kv.
func NewKVStore(kv storage.KV, prefix string) *KVStore {
	if prefix == "" {
		prefix = "workflow:"
	}
	return &KVStore{kv: kv, prefix: prefix}
}

func (k *KVStore) Load(ctx context.Context, runID string) (*State, bool, error) {
	raw, ok, err := k.kv.Get(ctx, k.prefix+runID)
	if err != nil || !ok {
		return nil, false, err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, false, err
	}
	return &st, true, nil
}

func (k *KVStore) Save(ctx context.Context, state *State) error {
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return k.kv.Put(ctx, k.prefix+state.RunID, b)
}

func (k *KVStore) ListReady(ctx context.Context, now time.Time) ([]*State, error) {
	keys, err := k.kv.List(ctx, k.prefix)
	if err != nil {
		return nil, err
	}
	var out []*State
	for _, key := range keys {
		raw, ok, err := k.kv.Get(ctx, key)
		if err != nil || !ok {
			continue
		}
		var st State
		if err := json.Unmarshal(raw, &st); err != nil {
			continue
		}
		if st.Status == StatusSuspended && st.WakeAt != nil && !now.Before(*st.WakeAt) {
			out = append(out, &st)
		}
	}
	return out, nil
}

func cloneState(s *State) *State {
	b, _ := json.Marshal(s)
	var cp State
	_ = json.Unmarshal(b, &cp)
	if cp.Steps == nil {
		cp.Steps = make(map[string]json.RawMessage)
	}
	return &cp
}

// Engine executes and resumes durable workflows.
type Engine struct {
	store Store
	now   func() time.Time
}

// NewEngine creates an Engine using store (defaults to MemoryStore if nil).
func NewEngine(store Store) *Engine {
	if store == nil {
		store = NewMemoryStore()
	}
	return &Engine{
		store: store,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// WithClock overrides the clock used for timestamps and Sleep deadlines (useful in tests).
func (e *Engine) WithClock(fn func() time.Time) *Engine {
	if fn != nil {
		e.now = fn
	}
	return e
}

func (e *Engine) ensureInit() {
	if e.store == nil {
		e.store = NewMemoryStore()
	}
	if e.now == nil {
		e.now = func() time.Time { return time.Now().UTC() }
	}
}

// Execute starts or resumes a workflow run identified by runID.
// If the workflow suspends at a Sleep step, Execute returns ErrSuspended.
func (e *Engine) Execute(ctx context.Context, runID, name string, fn func(*Run) error) error {
	e.ensureInit()
	if runID == "" {
		return errors.New("workflow: runID is required")
	}
	if fn == nil {
		return errors.New("workflow: nil workflow function")
	}

	st, ok, err := e.store.Load(ctx, runID)
	if err != nil {
		return err
	}
	if !ok {
		st = &State{
			RunID:     runID,
			Name:      name,
			Status:    StatusRunning,
			Steps:     make(map[string]json.RawMessage),
			UpdatedAt: e.now(),
		}
		if err := e.store.Save(ctx, st); err != nil {
			return err
		}
	} else if st.Status == StatusCompleted {
		return nil
	} else {
		st.Status = StatusRunning
		st.WakeAt = nil
		st.Error = ""
		st.UpdatedAt = e.now()
	}

	run := &Run{
		ctx:    ctx,
		engine: e,
		state:  st,
	}

	err = fn(run)
	if errors.Is(err, ErrSuspended) {
		st.Status = StatusSuspended
		st.UpdatedAt = e.now()
		if saveErr := e.store.Save(ctx, st); saveErr != nil {
			return saveErr
		}
		return ErrSuspended
	}
	if err != nil {
		st.Status = StatusFailed
		st.Error = err.Error()
		st.UpdatedAt = e.now()
		_ = e.store.Save(ctx, st)
		return err
	}

	st.Status = StatusCompleted
	st.WakeAt = nil
	st.UpdatedAt = e.now()
	return e.store.Save(ctx, st)
}

// State returns the persisted State for runID.
func (e *Engine) State(ctx context.Context, runID string) (*State, bool, error) {
	e.ensureInit()
	return e.store.Load(ctx, runID)
}

// Run is passed to workflow handlers to execute durable steps and sleeps.
type Run struct {
	ctx    context.Context
	engine *Engine
	state  *State
}

// Context returns the execution context.
func (r *Run) Context() context.Context { return r.ctx }

// Do executes a side-effect step once and records completion in the store.
func (r *Run) Do(name string, fn func(context.Context) error) error {
	_, err := Step(r, name, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, fn(ctx)
	})
	return err
}

// Sleep pauses the workflow for duration d without holding a goroutine.
// If the sleep has already elapsed on replay, Sleep returns nil immediately.
func (r *Run) Sleep(name string, d time.Duration) error {
	stepKey := "sleep:" + name
	if _, done := r.state.Steps[stepKey]; done {
		return nil
	}

	now := r.engine.now()
	wakeKey := "wake:" + name
	if raw, ok := r.state.Steps[wakeKey]; ok {
		var wakeAt time.Time
		if err := json.Unmarshal(raw, &wakeAt); err == nil && !now.Before(wakeAt) {
			r.state.Steps[stepKey] = json.RawMessage(`true`)
			delete(r.state.Steps, wakeKey)
			return r.engine.store.Save(r.ctx, r.state)
		}
		r.state.WakeAt = &wakeAt
		return ErrSuspended
	}

	wakeAt := now.Add(d)
	b, _ := json.Marshal(wakeAt)
	r.state.Steps[wakeKey] = b
	r.state.WakeAt = &wakeAt
	if err := r.engine.store.Save(r.ctx, r.state); err != nil {
		return err
	}
	return ErrSuspended
}

// Step executes fn once, persists its JSON result under name, and returns the
// cached result on subsequent replays.
func Step[T any](r *Run, name string, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if raw, ok := r.state.Steps[name]; ok {
		var cached T
		if err := json.Unmarshal(raw, &cached); err != nil {
			return zero, fmt.Errorf("workflow: decode cached step %q: %w", name, err)
		}
		return cached, nil
	}
	res, err := fn(r.ctx)
	if err != nil {
		return zero, err
	}
	b, err := json.Marshal(res)
	if err != nil {
		return zero, fmt.Errorf("workflow: encode step %q: %w", name, err)
	}
	r.state.Steps[name] = b
	r.state.UpdatedAt = r.engine.now()
	if err := r.engine.store.Save(r.ctx, r.state); err != nil {
		return zero, err
	}
	return res, nil
}
