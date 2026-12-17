package commerce

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// LedgerView is a consistent read of one store's ledger inside an append. A
// guard uses it to check balances and earlier entries before the new entry
// is written.
type LedgerView interface {
	// Balance is the sum of the store's postings to a in currency c.
	Balance(a Account, c Currency) int64
	// OrderBalance is Balance restricted to entries whose OrderID is orderID.
	OrderBalance(orderID string, a Account, c Currency) int64
	// ByKey returns the entry with idempotency key k.
	ByKey(k EntryKey) (JournalEntry, bool)
	// ByID returns the entry with ID id.
	ByID(id string) (JournalEntry, bool)
	// OrderEntries returns the entries of orderID in append order.
	OrderEntries(orderID string) []JournalEntry
}

// LedgerGuard inspects the ledger before an entry is appended; a non-nil
// error aborts the append. It must not retain the view.
type LedgerGuard func(v LedgerView, e JournalEntry) error

// EntryFilter selects entries. Zero fields match everything; From is
// inclusive and To exclusive.
type EntryFilter struct {
	OrderID  string
	Kind     EntryKind
	From, To time.Time
	// AfterSeq returns only entries with Seq > AfterSeq (for paging and
	// incremental sync).
	AfterSeq int64
}

func (f EntryFilter) match(e JournalEntry) bool {
	return (f.OrderID == "" || e.OrderID == f.OrderID) && (f.Kind == "" || e.Kind == f.Kind) &&
		(f.From.IsZero() || !e.At.Before(f.From)) && (f.To.IsZero() || e.At.Before(f.To)) && e.Seq > f.AfterSeq
}

// LedgerStore persists journal entries, append-only. Core ships
// MemoryLedgerStore; durable implementations live in krewire/hub.
type LedgerStore interface {
	// Append validates e, then atomically (per store) runs guard and writes e
	// with the next Seq and an ID. When an entry with e.Key already exists it
	// writes nothing and returns that entry with appended == false; a replay
	// whose postings differ fails with a LedgerKeyConflict error. A SQL store
	// runs the guard and the INSERT in one transaction holding a per-store
	// lock (SELECT … FOR UPDATE on the store row) and backs Key with a unique
	// index. There is no update and no delete.
	Append(ctx context.Context, e JournalEntry, guard LedgerGuard) (entry JournalEntry, appended bool, err error)
	// Get returns the entry with key k, or an error matching ErrEntryNotFound.
	Get(ctx context.Context, store string, k EntryKey) (JournalEntry, error)
	// Entries returns the store's entries matching f in Seq order.
	Entries(ctx context.Context, store string, f EntryFilter) ([]JournalEntry, error)
}

// MemoryLedgerStore is a process-local LedgerStore for tests and single
// instance deployments. The zero value is ready to use.
type MemoryLedgerStore struct {
	mu     sync.Mutex
	stores map[string]*memLedger
}

type memLedger struct {
	entries []JournalEntry
	byKey   map[EntryKey]int
	byID    map[string]int
}

// NewMemoryLedgerStore returns an empty in-memory ledger store.
func NewMemoryLedgerStore() *MemoryLedgerStore { return &MemoryLedgerStore{} }

// Append implements LedgerStore.
func (s *MemoryLedgerStore) Append(_ context.Context, e JournalEntry, guard LedgerGuard) (JournalEntry, bool, error) {
	if err := e.Validate(); err != nil {
		return JournalEntry{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stores == nil {
		s.stores = map[string]*memLedger{}
	}
	l := s.stores[e.Store]
	if l == nil {
		l = &memLedger{byKey: map[EntryKey]int{}, byID: map[string]int{}}
		s.stores[e.Store] = l
	}
	if i, ok := l.byKey[e.Key]; ok {
		prev := l.entries[i]
		if !prev.sameRequest(e) {
			return JournalEntry{}, false, ledgerErr(LedgerKeyConflict,
				"key %s was already posted as entry %s with other postings", e.Key, prev.ID)
		}
		return cloneEntry(prev), false, nil
	}
	if guard != nil {
		if err := guard(l, e); err != nil {
			return JournalEntry{}, false, err
		}
	}
	e = cloneEntry(e)
	e.Seq = int64(len(l.entries) + 1)
	e.ID = fmt.Sprintf("%s/%d", e.Store, e.Seq)
	l.byKey[e.Key] = len(l.entries)
	l.byID[e.ID] = len(l.entries)
	l.entries = append(l.entries, e)
	return cloneEntry(e), true, nil
}

// Get implements LedgerStore.
func (s *MemoryLedgerStore) Get(_ context.Context, store string, k EntryKey) (JournalEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.stores[store]; l != nil {
		if e, ok := l.ByKey(k); ok {
			return e, nil
		}
	}
	return JournalEntry{}, ledgerErr(LedgerNotFound, "no entry %s in store %q", k, store)
}

// Entries implements LedgerStore.
func (s *MemoryLedgerStore) Entries(_ context.Context, store string, f EntryFilter) ([]JournalEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.stores[store]
	if l == nil {
		return nil, nil
	}
	var out []JournalEntry
	for _, e := range l.entries {
		if f.match(e) {
			out = append(out, cloneEntry(e))
		}
	}
	return out, nil
}

func (l *memLedger) Balance(a Account, c Currency) int64 { return l.OrderBalance("", a, c) }

func (l *memLedger) OrderBalance(orderID string, a Account, c Currency) int64 {
	var n int64
	for _, e := range l.entries {
		if orderID == "" || e.OrderID == orderID {
			n += e.Amount(a, c)
		}
	}
	return n
}

func (l *memLedger) ByKey(k EntryKey) (JournalEntry, bool) {
	i, ok := l.byKey[k]
	if !ok {
		return JournalEntry{}, false
	}
	return cloneEntry(l.entries[i]), true
}

func (l *memLedger) ByID(id string) (JournalEntry, bool) {
	i, ok := l.byID[id]
	if !ok {
		return JournalEntry{}, false
	}
	return cloneEntry(l.entries[i]), true
}

func (l *memLedger) OrderEntries(orderID string) []JournalEntry {
	var out []JournalEntry
	for _, e := range l.entries {
		if e.OrderID == orderID {
			out = append(out, cloneEntry(e))
		}
	}
	return out
}
