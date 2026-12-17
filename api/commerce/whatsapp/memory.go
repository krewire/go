package whatsapp

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// MemoryStore is an in-process ContactStore, InboxStore and PolicyStore for
// tests and single-instance deployments. Durable stores live in hub.
type MemoryStore struct {
	mu       sync.Mutex
	contacts map[[2]string]Contact
	convs    map[string]Conversation
	msgs     map[string]InboxMessage
	order    []string
	provider map[string]string // provider message ID -> message ID
	policies map[string]AutoReplyPolicy
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{contacts: map[[2]string]Contact{}, convs: map[string]Conversation{},
		msgs: map[string]InboxMessage{}, provider: map[string]string{}, policies: map[string]AutoReplyPolicy{}}
}

// GetContact implements ContactStore.
func (s *MemoryStore) GetContact(_ context.Context, storeID, phone string) (Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[[2]string{storeID, phone}]
	if !ok {
		return Contact{}, ErrNotFound
	}
	c.Tags = slices.Clone(c.Tags)
	return c, nil
}

// PutContact implements ContactStore.
func (s *MemoryStore) PutContact(_ context.Context, c Contact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.Tags = slices.Clone(c.Tags)
	s.contacts[[2]string{c.StoreID, c.Phone}] = c
	return nil
}

// ListContacts implements ContactStore, ordered by phone.
func (s *MemoryStore) ListContacts(_ context.Context, storeID string) ([]Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Contact
	for k, c := range s.contacts {
		if k[0] == storeID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Contact) int { return strings.Compare(a.Phone, b.Phone) })
	return out, nil
}

// PutConversation implements InboxStore.
func (s *MemoryStore) PutConversation(_ context.Context, c Conversation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.convs[c.ID] = c
	return nil
}

// GetConversation implements InboxStore.
func (s *MemoryStore) GetConversation(_ context.Context, storeID, id string) (Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.convs[id]
	if !ok || c.StoreID != storeID {
		return Conversation{}, ErrNotFound
	}
	return c, nil
}

// EnsureConversation implements InboxStore.
func (s *MemoryStore) EnsureConversation(_ context.Context, n Conversation) (Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.convs {
		if c.StoreID == n.StoreID && c.Sender == n.Sender && c.Contact == n.Contact {
			return c, nil
		}
	}
	s.convs[n.ID] = n
	return n, nil
}

// ListConversations implements InboxStore, newest first.
func (s *MemoryStore) ListConversations(_ context.Context, storeID string, f Filter) ([]Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Conversation
	for _, c := range s.convs {
		if c.StoreID == storeID && (f.Status == "" || c.Status == f.Status) && (f.Assignee == "" || c.Assignee == f.Assignee) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Conversation) int {
		if c := b.UpdatedAt.Compare(a.UpdatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

// AddMessage implements InboxStore.
func (s *MemoryStore) AddMessage(_ context.Context, m InboxMessage) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.ProviderID != "" {
		if _, dup := s.provider[m.ProviderID]; dup {
			return false, nil
		}
		s.provider[m.ProviderID] = m.ID
	}
	if _, ok := s.msgs[m.ID]; !ok {
		s.order = append(s.order, m.ID)
	}
	s.msgs[m.ID] = m
	return true, nil
}

// PutMessage implements InboxStore.
func (s *MemoryStore) PutMessage(_ context.Context, m InboxMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.msgs[m.ID]; !ok {
		return ErrNotFound
	}
	if m.ProviderID != "" {
		s.provider[m.ProviderID] = m.ID
	}
	s.msgs[m.ID] = m
	return nil
}

// GetMessage implements InboxStore.
func (s *MemoryStore) GetMessage(_ context.Context, storeID, id string) (InboxMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.msgs[id]
	if !ok || m.StoreID != storeID {
		return InboxMessage{}, ErrNotFound
	}
	return m, nil
}

// Messages implements InboxStore, oldest first.
func (s *MemoryStore) Messages(_ context.Context, storeID, conversationID string) ([]InboxMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []InboxMessage
	for _, id := range s.order {
		if m := s.msgs[id]; m.StoreID == storeID && m.ConversationID == conversationID {
			out = append(out, m)
		}
	}
	return out, nil
}

// GetPolicy implements PolicyStore.
func (s *MemoryStore) GetPolicy(_ context.Context, storeID string) (AutoReplyPolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.policies[storeID]
	if !ok {
		return AutoReplyPolicy{StoreID: storeID}, nil
	}
	return p, nil
}

// PutPolicy implements PolicyStore.
func (s *MemoryStore) PutPolicy(_ context.Context, p AutoReplyPolicy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.policies[p.StoreID] = p
	return nil
}

var (
	_ ContactStore = (*MemoryStore)(nil)
	_ InboxStore   = (*MemoryStore)(nil)
	_ PolicyStore  = (*MemoryStore)(nil)
	_ Outbox       = (*MemoryOutbox)(nil)
)
