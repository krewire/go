package commerce

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// QuotaKey identifies one usage counter: a merchant's feature in one usage
// window. Window is the window start for monthly quotas and zero for
// lifetime quotas.
type QuotaKey struct {
	MerchantID string    `json:"merchant_id"`
	Feature    string    `json:"feature"`
	Window     time.Time `json:"window,omitzero"`
}

// Reservation holds N units of a quota until it is committed or released.
type Reservation struct {
	ID  string   `json:"id"`
	Key QuotaKey `json:"key"`
	N   int64    `json:"n"`
}

// ErrQuotaExceeded is returned when a reservation would exceed a quota. It
// also matches ErrNotEntitled when it comes from Merchant.Reserve.
var ErrQuotaExceeded = errors.New("commerce: quota exceeded")

// ErrReservationNotFound is returned for an unknown reservation ID.
var ErrReservationNotFound = errors.New("commerce: quota reservation not found")

// QuotaStore keeps usage counters. Used counts committed and held units.
// Reserve must be atomic: check used+n against limit and hold the units in
// one step, returning ErrQuotaExceeded when they do not fit (SQL: a
// conditional UPDATE ... WHERE used + n <= limit, or SELECT ... FOR UPDATE).
// Commit makes held units final. Release gives the units back, held or
// committed (for example when a counted store is deleted); releasing twice
// is a no-op.
type QuotaStore interface {
	Used(ctx context.Context, key QuotaKey) (int64, error)
	Reserve(ctx context.Context, key QuotaKey, n int64, limit Limit) (Reservation, error)
	Commit(ctx context.Context, id string) error
	Release(ctx context.Context, id string) error
}

// MemoryQuotaStore is the in-memory reference QuotaStore.
type MemoryQuotaStore struct {
	mu   sync.Mutex
	used map[QuotaKey]int64
	res  map[string]*memReservation
	seq  int
}

type memReservation struct {
	Reservation
	released bool
}

func (s *MemoryQuotaStore) Used(_ context.Context, key QuotaKey) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used[key], nil
}

func (s *MemoryQuotaStore) Reserve(_ context.Context, key QuotaKey, n int64, limit Limit) (Reservation, error) {
	if n <= 0 {
		return Reservation{}, fmt.Errorf("commerce: reserve %d units: must be positive", n)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !limit.Allows(s.used[key], n) {
		return Reservation{}, ErrQuotaExceeded
	}
	if s.used == nil {
		s.used, s.res = map[QuotaKey]int64{}, map[string]*memReservation{}
	}
	s.seq++
	r := Reservation{ID: "qr_" + strconv.Itoa(s.seq), Key: key, N: n}
	s.used[key] += n
	s.res[r.ID] = &memReservation{Reservation: r}
	return r, nil
}

func (s *MemoryQuotaStore) Commit(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.res[id]; r == nil || r.released {
		return ErrReservationNotFound
	}
	return nil
}

func (s *MemoryQuotaStore) Release(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.res[id]
	if r == nil {
		return ErrReservationNotFound
	}
	if !r.released {
		r.released = true
		s.used[r.Key] -= r.N
	}
	return nil
}
