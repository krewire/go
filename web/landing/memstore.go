package landing

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
)

// MemStore is an in-memory EditStore and SettingsSource, for tests, demos
// and single-process sites. It is safe for concurrent use.
type MemStore struct {
	mu       sync.Mutex
	recs     map[string]Record
	revs     map[string][]Revision // oldest first
	next     map[string]int
	settings map[string]StoreSettings
}

// NewMemStore returns an empty MemStore.
func NewMemStore() *MemStore {
	return &MemStore{recs: map[string]Record{}, revs: map[string][]Revision{}, next: map[string]int{}, settings: map[string]StoreSettings{}}
}

func memKey(tenant, slug string) string { return tenant + "\x00" + slug }

// SetStoreSettings validates and sets the store defaults of a tenant; it
// returns a *ValidationError for invalid settings such as a malformed pixel
// ID.
func (m *MemStore) SetStoreSettings(tenant string, s StoreSettings) error {
	if errs := s.Validate(); len(errs) > 0 {
		return &ValidationError{Errors: errs}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[tenant] = s
	return nil
}

// StoreSettings implements SettingsSource.
func (m *MemStore) StoreSettings(_ context.Context, tenant string) (StoreSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings[tenant], nil
}

// Load implements EditStore.
func (m *MemStore) Load(_ context.Context, tenant, slug string) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.recs[memKey(tenant, slug)]
	if !ok {
		return Record{}, ErrNotFound
	}
	return cloneRecord(r), nil
}

// Records implements EditStore.
func (m *MemStore) Records(_ context.Context, tenant string) ([]Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Record
	for _, r := range m.recs {
		if r.Tenant == tenant {
			out = append(out, cloneRecord(r))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// Commit implements EditStore.
func (m *MemStore) Commit(_ context.Context, rec Record, expect int64, revs []Revision, keep int) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := memKey(rec.Tenant, rec.Slug)
	cur, ok := m.recs[k]
	if (!ok && expect != 0) || (ok && cur.Version != expect) {
		return Record{}, ErrConflict
	}
	rec = cloneRecord(rec)
	rec.Version = expect + 1
	if ok && len(revs) == 0 {
		rec.Head = cur.Head
	}
	list := m.revs[k]
	for _, r := range revs {
		m.next[k]++
		r.Number = m.next[k]
		r.Data = append(json.RawMessage(nil), r.Data...)
		list = append(list, r)
		rec.Head = r.Number
	}
	if keep > 0 && len(list) > keep {
		list = append([]Revision(nil), list[len(list)-keep:]...)
	}
	m.revs[k] = list
	m.recs[k] = rec
	return cloneRecord(rec), nil
}

// Revisions implements RevisionStore, newest first.
func (m *MemStore) Revisions(_ context.Context, tenant, slug string) ([]Revision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.revs[memKey(tenant, slug)]
	out := make([]Revision, len(list))
	for i, r := range list {
		out[len(list)-1-i] = r
	}
	return out, nil
}

// Revision implements RevisionStore.
func (m *MemStore) Revision(_ context.Context, tenant, slug string, number int) (Revision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.revs[memKey(tenant, slug)] {
		if r.Number == number {
			return r, nil
		}
	}
	return Revision{}, ErrNotFound
}

func cloneRecord(r Record) Record {
	r.Draft = clonePage(r.Draft)
	if r.Published != nil {
		p := clonePage(*r.Published)
		r.Published = &p
	}
	return r
}
