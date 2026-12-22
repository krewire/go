package commerce

import (
	"cmp"
	"context"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"pkg.krewire.com/go/core/errors"
)

// OrderFilter selects orders. Empty fields match everything.
type OrderFilter struct {
	Statuses      []OrderStatus `json:"statuses,omitempty"`
	CreatedAfter  time.Time     `json:"created_after,omitzero"`
	CreatedBefore time.Time     `json:"created_before,omitzero"`
	// Limit caps List results; 0 means no limit.
	Limit int `json:"limit,omitempty"`
}

func (f OrderFilter) match(o *Order, statuses bool) bool {
	return (!statuses || len(f.Statuses) == 0 || slices.Contains(f.Statuses, o.Status)) &&
		(f.CreatedAfter.IsZero() || o.CreatedAt.After(f.CreatedAfter)) &&
		(f.CreatedBefore.IsZero() || o.CreatedAt.Before(f.CreatedBefore))
}

// OrderStore persists orders. Core ships MemoryOrderStore; database
// implementations (in applications or a narrowly scoped integration package,
// see #859) must keep the same guarantees:
// unique ID, InvoiceID and IdempotencyKey (violations return *ConflictError),
// atomic Update, and append-only History and FollowUps.
type OrderStore interface {
	// Create stores a new order or returns *ConflictError naming the
	// duplicate unique field.
	Create(ctx context.Context, o Order) error
	// Get returns the order by ID or ErrOrderNotFound.
	Get(ctx context.Context, id string) (Order, error)
	// GetByInvoiceID returns the order by invoice ID or ErrOrderNotFound.
	GetByInvoiceID(ctx context.Context, invoiceID string) (Order, error)
	// GetByIdempotencyKey returns the order by idempotency key or ErrOrderNotFound.
	GetByIdempotencyKey(ctx context.Context, key string) (Order, error)
	// Update applies fn to the current order atomically (SQL: SELECT … FOR
	// UPDATE in one transaction) and bumps Version. When fn returns an error
	// nothing is stored. Changing identifiers or rewriting history is refused.
	Update(ctx context.Context, id string, fn func(*Order) error) (Order, error)
	// List returns matching orders, newest first.
	List(ctx context.Context, f OrderFilter) ([]Order, error)
	// Counts returns the number of orders per status for every status tab
	// (zero included) in one call. f.Statuses and f.Limit are ignored.
	Counts(ctx context.Context, f OrderFilter) (map[OrderStatus]int64, error)
}

// MemoryOrderStore is a process-local OrderStore. The zero value is ready.
type MemoryOrderStore struct {
	mu        sync.RWMutex
	orders    map[string]*Order
	byInvoice map[string]string
	byKey     map[string]string
}

// NewMemoryOrderStore returns an empty store.
func NewMemoryOrderStore() *MemoryOrderStore { return &MemoryOrderStore{} }

// Create implements OrderStore.
func (s *MemoryOrderStore) Create(_ context.Context, o Order) error {
	if o.ID == "" || o.InvoiceID == "" || o.IdempotencyKey == "" {
		return errs.UsageError("order store: ID, InvoiceID and IdempotencyKey are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.orders == nil {
		s.orders, s.byInvoice, s.byKey = map[string]*Order{}, map[string]string{}, map[string]string{}
	}
	switch {
	case s.orders[o.ID] != nil:
		return &ConflictError{Field: "id", Message: "an order with this ID exists"}
	case s.byInvoice[o.InvoiceID] != "":
		return &ConflictError{Field: "invoice_id", Message: "an order with this invoice ID exists"}
	case s.byKey[o.IdempotencyKey] != "":
		return &ConflictError{Field: "idempotency_key", Message: "an order with this idempotency key exists"}
	}
	c := cloneOrder(o)
	s.orders[o.ID], s.byInvoice[o.InvoiceID], s.byKey[o.IdempotencyKey] = &c, o.ID, o.ID
	return nil
}

// Get implements OrderStore.
func (s *MemoryOrderStore) Get(_ context.Context, id string) (Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if o := s.orders[id]; o != nil {
		return cloneOrder(*o), nil
	}
	return Order{}, ErrOrderNotFound
}

// GetByInvoiceID implements OrderStore.
func (s *MemoryOrderStore) GetByInvoiceID(ctx context.Context, invoiceID string) (Order, error) {
	s.mu.RLock()
	id, ok := s.byInvoice[invoiceID]
	s.mu.RUnlock()
	if !ok {
		return Order{}, ErrOrderNotFound
	}
	return s.Get(ctx, id)
}

// GetByIdempotencyKey implements OrderStore.
func (s *MemoryOrderStore) GetByIdempotencyKey(ctx context.Context, key string) (Order, error) {
	s.mu.RLock()
	id, ok := s.byKey[key]
	s.mu.RUnlock()
	if !ok {
		return Order{}, ErrOrderNotFound
	}
	return s.Get(ctx, id)
}

// Update implements OrderStore.
func (s *MemoryOrderStore) Update(_ context.Context, id string, fn func(*Order) error) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.orders[id]
	if cur == nil {
		return Order{}, ErrOrderNotFound
	}
	next := cloneOrder(*cur)
	if err := fn(&next); err != nil {
		return Order{}, err
	}
	if next.ID != cur.ID || next.InvoiceID != cur.InvoiceID || next.IdempotencyKey != cur.IdempotencyKey {
		return Order{}, errs.UsageError("order store: identifiers are immutable")
	}
	if !appendOnly(cur.History, next.History) || !appendOnly(cur.FollowUps, next.FollowUps) {
		return Order{}, errs.UsageError("order store: history and follow-ups are append-only")
	}
	next.Version = cur.Version + 1
	stored := cloneOrder(next)
	s.orders[id] = &stored
	return next, nil
}

func appendOnly[T any](old, next []T) bool {
	return len(next) >= len(old) && (len(old) == 0 || reflect.DeepEqual(old, next[:len(old)]))
}

// List implements OrderStore.
func (s *MemoryOrderStore) List(_ context.Context, f OrderFilter) ([]Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Order
	for _, o := range s.orders {
		if f.match(o, true) {
			out = append(out, cloneOrder(*o))
		}
	}
	slices.SortFunc(out, func(a, b Order) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID, a.ID))
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

// Counts implements OrderStore.
func (s *MemoryOrderStore) Counts(_ context.Context, f OrderFilter) (map[OrderStatus]int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[OrderStatus]int64, len(OrderStatuses))
	for _, st := range OrderStatuses {
		out[st] = 0
	}
	for _, o := range s.orders {
		if f.match(o, false) {
			out[o.Status]++
		}
	}
	return out, nil
}

// cloneOrder deep-copies the mutable parts of o.
func cloneOrder(o Order) Order {
	o.Fields = maps.Clone(o.Fields)
	o.Lines = slices.Clone(o.Lines)
	o.History = slices.Clone(o.History)
	for i := range o.History {
		o.History[i].Data = maps.Clone(o.History[i].Data)
	}
	o.FollowUps = slices.Clone(o.FollowUps)
	o.Totals.Fee.Lines = slices.Clone(o.Totals.Fee.Lines)
	if o.Buyer.Address != nil {
		a := *o.Buyer.Address
		o.Buyer.Address = &a
	}
	if o.Shipping != nil {
		s := *o.Shipping
		if s.Rate != nil {
			r := *s.Rate
			s.Rate = &r
		}
		o.Shipping = &s
	}
	if o.Success != nil {
		s := *o.Success
		o.Success = &s
	}
	return o
}
