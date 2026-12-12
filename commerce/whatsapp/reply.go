package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/krewire/krewire/commerce"
)

// Draft adds an unsent reply to a conversation. Humans and agents may draft;
// a draft reaches the customer only through SendDraft.
func (in *Inbox) Draft(ctx context.Context, s Staff, storeID, conversationID, text string) (InboxMessage, error) {
	if strings.TrimSpace(text) == "" {
		return InboxMessage{}, &commerce.ValidationError{Fields: []commerce.FieldError{{Field: "text", Code: "required", Message: "must not be empty"}}}
	}
	if err := in.Access.Authorize(ctx, s, ActUpdate, storeID); err != nil {
		return InboxMessage{}, err
	}
	if _, err := in.conversation(ctx, storeID, conversationID); err != nil {
		return InboxMessage{}, err
	}
	m := InboxMessage{ID: in.id(), StoreID: storeID, ConversationID: conversationID, Direction: Outbound,
		Author: s, Text: text, State: MessageDraft, CreatedAt: in.now()}
	_, err := in.Store.AddMessage(ctx, m)
	return m, err
}

// SendDraft queues a draft for delivery. A human may always send. An agent
// may send only while the store's AutoReplyPolicy is enabled; the send is
// then recorded as EvidenceAutomatedSend before it is queued, and refused
// (ErrEvidence) if the evidence cannot be written, or (ErrOptedOut) if the
// contact opted out. Free-form replies need an
// open customer service window (ErrWindowClosed).
func (in *Inbox) SendDraft(ctx context.Context, s Staff, storeID, messageID string) (InboxMessage, error) {
	if err := in.Access.Authorize(ctx, s, ActUpdate, storeID); err != nil {
		return InboxMessage{}, err
	}
	m, err := in.Store.GetMessage(ctx, storeID, messageID)
	if err != nil {
		return m, err
	}
	if m.StoreID != storeID {
		return InboxMessage{}, ErrNotFound
	}
	if m.State != MessageDraft {
		return m, fmt.Errorf("whatsapp: message %s is %s, not a draft", m.ID, m.State)
	}
	c, err := in.conversation(ctx, storeID, m.ConversationID)
	if err != nil {
		return m, err
	}
	window := in.Window
	if window <= 0 {
		window = DefaultWindow
	}
	if c.LastInboundAt.IsZero() || in.now().Sub(c.LastInboundAt) > window {
		return m, ErrWindowClosed
	}
	if s.Agent {
		p, err := in.policy(ctx, storeID)
		if err != nil {
			return m, err
		}
		if !p.Enabled {
			return m, ErrHumanRequired
		}
		ct, err := in.Contacts.GetContact(ctx, storeID, c.Contact)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return m, err
		}
		if ct.Consent == ConsentOptedOut {
			return m, ErrOptedOut
		}
		m.Automated = true
		if err := in.record(ctx, Evidence{Kind: EvidenceAutomatedSend, StoreID: storeID, Actor: s,
			ConversationID: c.ID, MessageID: m.ID, Policy: &p, Detail: map[string]string{"to": c.Contact}}); err != nil {
			return m, err
		}
	}
	now := in.now()
	it := Item{ID: "msg-" + m.ID, StoreID: storeID, Sender: c.Sender, To: c.Contact, Text: m.Text,
		ConversationID: c.ID, MessageID: m.ID, Automated: m.Automated, State: ItemQueued, NotBefore: now,
		CreatedAt: now, UpdatedAt: now}
	draft := m
	m.State, m.SentBy = MessageQueued, s
	if err := in.Store.PutMessage(ctx, m); err != nil {
		return draft, err
	}
	if err := in.Outbox.Enqueue(ctx, it); err != nil {
		// Back to a draft: never shown as queued when nothing will send it.
		return draft, errors.Join(err, in.Store.PutMessage(ctx, draft))
	}
	return m, nil
}

// Reply drafts and sends text in one step, under SendDraft's rules.
func (in *Inbox) Reply(ctx context.Context, s Staff, storeID, conversationID, text string) (InboxMessage, error) {
	m, err := in.Draft(ctx, s, storeID, conversationID, text)
	if err != nil {
		return m, err
	}
	return in.SendDraft(ctx, s, storeID, m.ID)
}

// AutoReply returns the store's policy.
func (in *Inbox) AutoReply(ctx context.Context, s Staff, storeID string) (AutoReplyPolicy, error) {
	if err := in.Access.Authorize(ctx, s, ActRead, storeID); err != nil {
		return AutoReplyPolicy{}, err
	}
	return in.policy(ctx, storeID)
}

// SetAutoReply enables or disables agent auto-replies for a store. Only a
// human may change it; the change is recorded as evidence first.
func (in *Inbox) SetAutoReply(ctx context.Context, s Staff, storeID string, enabled bool, reason string) (AutoReplyPolicy, error) {
	if s.Agent {
		return AutoReplyPolicy{}, ErrHumanRequired
	}
	if err := in.Access.Authorize(ctx, s, ActUpdate, storeID); err != nil {
		return AutoReplyPolicy{}, err
	}
	p := AutoReplyPolicy{StoreID: storeID, Enabled: enabled, ChangedBy: s.ID, ChangedAt: in.now(), Reason: reason}
	if err := in.record(ctx, Evidence{Kind: EvidencePolicyChanged, StoreID: storeID, Actor: s, Policy: &p}); err != nil {
		return AutoReplyPolicy{}, err
	}
	return p, in.Policies.PutPolicy(ctx, p)
}

func (in *Inbox) policy(ctx context.Context, storeID string) (AutoReplyPolicy, error) {
	if in.Policies == nil {
		return AutoReplyPolicy{StoreID: storeID}, nil
	}
	return in.Policies.GetPolicy(ctx, storeID)
}

func (in *Inbox) record(ctx context.Context, e Evidence) error {
	return recordEvidence(ctx, in.Evidence, e, in.now())
}

// recordEvidence stamps and writes e; a missing sink or a failed write
// refuses the action with ErrEvidence.
func recordEvidence(ctx context.Context, sink EvidenceSink, e Evidence, now time.Time) error {
	if sink == nil {
		return ErrEvidence
	}
	e.At = now
	if err := sink.Record(ctx, e); err != nil {
		return errors.Join(ErrEvidence, err)
	}
	return nil
}
