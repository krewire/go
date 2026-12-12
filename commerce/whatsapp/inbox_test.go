package whatsapp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/whatsapp"
	"github.com/krewire/krewire/commerce/whatsapp/whatsapptest"
)

func TestReplayedWebhookCreatesOneMessage(t *testing.T) {
	w := newWorld(t)
	body := whatsapptest.Inbound(phoneA, siti[1:], "Siti", "wamid.1", "Halo", w.now)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { w.post(body) })
	}
	wg.Wait()
	// Even after the idempotency store is lost, the inbox dedupes.
	w.recv.Processed = commerce.NewMemoryProcessedStore()
	w.post(body)
	c := w.conversation(ana, "A")
	_, ms, err := w.inbox.Get(w.ctx, ana, "A", c.ID)
	if err != nil || len(ms) != 1 || ms[0].Text != "Halo" || c.ContactName != "Siti" {
		t.Fatalf("messages = %+v, %v", ms, err)
	}
}

// flakyStore fails the first PutConversation, after the message was stored.
type flakyStore struct {
	*whatsapp.MemoryStore
	failed bool
}

func (f *flakyStore) PutConversation(ctx context.Context, c whatsapp.Conversation) error {
	if !f.failed {
		f.failed = true
		return errors.New("db down")
	}
	return f.MemoryStore.PutConversation(ctx, c)
}

func TestHalfAppliedWebhookIsCompletedByRetry(t *testing.T) {
	w := newWorld(t)
	w.inbox.Store = &flakyStore{MemoryStore: w.store}
	body := whatsapptest.Inbound(phoneA, siti[1:], "Siti", "wamid.1", "STOP", w.now)
	if code := w.post(body); code != http.StatusInternalServerError {
		t.Fatalf("first delivery = %d", code)
	}
	if code := w.post(body); code != http.StatusOK {
		t.Fatalf("retry = %d", code)
	}
	ct, err := w.store.GetContact(w.ctx, "A", siti)
	if err != nil || ct.Consent != whatsapp.ConsentOptedOut || !w.conversation(ana, "A").LastInboundAt.Equal(w.now) {
		t.Fatalf("opt-out lost: %+v, %v", ct, err)
	}
}

func TestReceiverRejectsUnsignedAndOversized(t *testing.T) {
	w := newWorld(t)
	body := whatsapptest.Inbound(phoneA, siti[1:], "Siti", "wamid.1", "Halo", w.now)
	r := whatsapptest.WebhookRequest("/wh", "wrong-secret", body)
	rec := httptest.NewRecorder()
	w.recv.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("forged = %d", rec.Code)
	}
	w.recv.MaxBytes = 10
	if code := w.post(body); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized = %d", code)
	}
	if cs, _ := w.store.ListConversations(w.ctx, "A", whatsapp.Filter{}); len(cs) != 0 {
		t.Fatalf("rejected webhook stored %v", cs)
	}
}

func TestInboxIsScopedToOneStore(t *testing.T) {
	w := newWorld(t)
	w.receive(phoneA, "wamid.a", "to A")
	w.receive(phoneB, "wamid.b", "to B")
	a, b := w.conversation(ana, "A"), w.conversation(budi, "B")
	if a.ID == b.ID {
		t.Fatal("stores share a conversation")
	}
	draft, err := w.inbox.Draft(w.ctx, budi, "B", b.ID, "hi")
	if err != nil {
		t.Fatal(err)
	}
	// Naming store B is denied; naming B's record inside store A is hidden.
	for store, want := range map[string]error{"B": errDenied, "A": whatsapp.ErrNotFound} {
		_, _, e1 := w.inbox.Get(w.ctx, ana, store, b.ID)
		_, e2 := w.inbox.Assign(w.ctx, ana, store, b.ID, "ana")
		_, e3 := w.inbox.SetStatus(w.ctx, ana, store, b.ID, whatsapp.StatusClosed)
		_, e4 := w.inbox.Reply(w.ctx, ana, store, b.ID, "x")
		_, e5 := w.inbox.SendDraft(w.ctx, ana, store, draft.ID)
		for i, err := range []error{e1, e2, e3, e4, e5} {
			if !errors.Is(err, want) {
				t.Errorf("store %s call %d = %v, want %v", store, i+1, err, want)
			}
		}
	}
	if _, err := w.inbox.List(w.ctx, ana, "B", whatsapp.Filter{}); !errors.Is(err, errDenied) {
		t.Errorf("list B = %v", err)
	}
	if _, err := w.casts.Report(w.ctx, ana, "B", "x"); !errors.Is(err, errDenied) {
		t.Errorf("report B = %v", err)
	}
}

func TestAssignmentAndStatus(t *testing.T) {
	w := newWorld(t)
	w.receive(phoneA, "wamid.1", "Halo")
	id := w.conversation(ana, "A").ID
	if _, err := w.inbox.Assign(w.ctx, ana, "A", id, "ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.inbox.SetStatus(w.ctx, ana, "A", id, whatsapp.StatusClosed); err != nil {
		t.Fatal(err)
	}
	if cs, _ := w.inbox.List(w.ctx, ana, "A", whatsapp.Filter{Status: whatsapp.StatusClosed, Assignee: "ana"}); len(cs) != 1 {
		t.Fatalf("filtered = %v", cs)
	}
	if _, err := w.inbox.SetStatus(w.ctx, ana, "A", id, "gone"); !errors.Is(err, commerce.ErrValidation) {
		t.Fatalf("bad status = %v", err)
	}
	w.now = w.now.Add(time.Minute)
	w.receive(phoneA, "wamid.2", "Masih ada?")
	if c := w.conversation(ana, "A"); c.Status != whatsapp.StatusOpen || c.Assignee != "ana" {
		t.Fatalf("not reopened: %+v", c)
	}
}

func TestReplyDeliveryAndReceipts(t *testing.T) {
	w := newWorld(t)
	w.receive(phoneA, "wamid.1", "Halo")
	c := w.conversation(ana, "A")
	m, err := w.inbox.Reply(w.ctx, ana, "A", c.ID, "Halo kak")
	if err != nil || m.SentBy != ana {
		t.Fatalf("reply = %+v, %v", m, err)
	}
	w.run()
	wamid := w.srv.Sent()[0].ID
	state := func() whatsapp.MessageState {
		got, err := w.store.GetMessage(w.ctx, "A", m.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.State
	}
	if state() != whatsapp.MessageSent {
		t.Fatalf("after send = %s", state())
	}
	// Receipts arrive out of order: read, then a late delivered.
	for _, st := range []string{"read", "delivered", "read"} {
		if code := w.post(whatsapptest.Status(phoneA, wamid, st, siti[1:], 0, w.now)); code != http.StatusOK {
			t.Fatalf("%s = %d", st, code)
		}
		if state() != whatsapp.MessageRead {
			t.Fatalf("after %s = %s", st, state())
		}
	}
	// A receipt for an unknown message is redelivered while fresh (it can
	// overtake the dispatcher), then acknowledged.
	early := whatsapptest.Status(phoneA, "wamid.unknown", "delivered", siti[1:], 0, w.now)
	if code := w.post(early); code != http.StatusInternalServerError {
		t.Fatalf("early receipt = %d", code)
	}
	w.now = w.now.Add(2 * time.Minute)
	if code := w.post(early); code != http.StatusOK {
		t.Fatalf("foreign receipt = %d", code)
	}
}

func TestReplyNeedsOpenWindow(t *testing.T) {
	w := newWorld(t)
	w.receive(phoneA, "wamid.1", "Halo")
	c := w.conversation(ana, "A")
	w.now = w.now.Add(25 * time.Hour)
	if _, err := w.inbox.Reply(w.ctx, ana, "A", c.ID, "late"); !errors.Is(err, whatsapp.ErrWindowClosed) {
		t.Fatalf("closed window = %v", err)
	}
}

func TestAgentDraftsUntilPolicyAllowsSending(t *testing.T) {
	w := newWorld(t)
	w.receive(phoneA, "wamid.1", "Halo")
	c := w.conversation(ana, "A")
	queued := func() int {
		items, _ := w.out.List(w.ctx, whatsapp.ItemFilter{StoreID: "A"})
		return len(items)
	}
	d, err := w.inbox.Draft(w.ctx, bot, "A", c.ID, "draft by bot")
	if err != nil || d.State != whatsapp.MessageDraft {
		t.Fatalf("draft = %+v, %v", d, err)
	}
	if _, err := w.inbox.SendDraft(w.ctx, bot, "A", d.ID); !errors.Is(err, whatsapp.ErrHumanRequired) || queued() != 0 {
		t.Fatalf("agent send without policy = %v, queued %d", err, queued())
	}
	if _, err := w.inbox.SetAutoReply(w.ctx, bot, "A", true, "self"); !errors.Is(err, whatsapp.ErrHumanRequired) {
		t.Fatalf("agent enabled its own policy: %v", err)
	}
	// A human releases the agent's draft.
	if m, err := w.inbox.SendDraft(w.ctx, ana, "A", d.ID); err != nil || m.Automated || m.Author != bot || m.SentBy != ana {
		t.Fatalf("human release = %+v, %v", m, err)
	}
	if _, err := w.inbox.SetAutoReply(w.ctx, ana, "A", true, "after hours"); err != nil {
		t.Fatal(err)
	}
	m, err := w.inbox.Reply(w.ctx, bot, "A", c.ID, "auto")
	if err != nil || !m.Automated {
		t.Fatalf("auto reply = %+v, %v", m, err)
	}
	ev := w.ev.Records()
	if len(ev) != 2 || ev[0].Kind != whatsapp.EvidencePolicyChanged || ev[0].Actor != ana || !ev[0].Policy.Enabled ||
		ev[1].Kind != whatsapp.EvidenceAutomatedSend || ev[1].Actor != bot || ev[1].MessageID != m.ID || ev[1].Policy.ChangedBy != "ana" {
		t.Fatalf("evidence = %+v", ev)
	}
	// No evidence, no automated send.
	before := queued()
	w.ev.Err = errors.New("audit down")
	if _, err := w.inbox.Reply(w.ctx, bot, "A", c.ID, "auto 2"); !errors.Is(err, whatsapp.ErrEvidence) || queued() != before {
		t.Fatalf("unrecorded send = %v", err)
	}
	w.ev.Err = nil
	// Nor to a contact who opted out.
	w.now = w.now.Add(time.Second)
	w.receive(phoneA, "wamid.2", "stop")
	if _, err := w.inbox.Reply(w.ctx, bot, "A", c.ID, "auto 3"); !errors.Is(err, whatsapp.ErrOptedOut) {
		t.Fatalf("auto reply to opted-out = %v", err)
	}
}
