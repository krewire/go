package marketing

import (
	"context"
	"maps"
	"slices"
	"sort"
	"sync"
)

// MemoryStore is an in-process Store for tests and single-node use.
type MemoryStore struct {
	mu        sync.Mutex
	lists     map[string]List
	subs      map[string]Subscriber
	campaigns map[string]Campaign
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{lists: map[string]List{}, subs: map[string]Subscriber{}, campaigns: map[string]Campaign{}}
}

func key(account, id string) string { return account + "\x00" + id }

func cloneSub(s Subscriber) Subscriber {
	s.Lists = slices.Clone(s.Lists)
	s.Attrs = maps.Clone(s.Attrs)
	return s
}

func (m *MemoryStore) PutList(_ context.Context, l List) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lists[key(l.Account, l.ID)] = l
	return nil
}

func (m *MemoryStore) List(_ context.Context, account, id string) (List, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.lists[key(account, id)]
	if !ok {
		return List{}, ErrNotFound
	}
	return l, nil
}

func (m *MemoryStore) PutSubscriber(_ context.Context, s Subscriber) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subs[key(s.Account, s.Email)] = cloneSub(s)
	return nil
}

func (m *MemoryStore) Subscriber(_ context.Context, account, email string) (Subscriber, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.subs[key(account, email)]
	if !ok {
		return Subscriber{}, ErrNotFound
	}
	return cloneSub(s), nil
}

func (m *MemoryStore) Members(_ context.Context, account, listID string) ([]Subscriber, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Subscriber
	for _, s := range m.subs {
		if s.Account == account && s.InList(listID) {
			out = append(out, cloneSub(s))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

func (m *MemoryStore) PutCampaign(_ context.Context, c Campaign) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.campaigns[key(c.Account, c.ID)] = c
	return nil
}

func (m *MemoryStore) Campaign(_ context.Context, account, id string) (Campaign, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.campaigns[key(account, id)]
	if !ok {
		return Campaign{}, ErrNotFound
	}
	return c, nil
}

var _ Store = (*MemoryStore)(nil)
