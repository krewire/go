package whatsapp_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/whatsapp"
	"github.com/krewire/krewire/commerce/whatsapp/cloudapi"
	"github.com/krewire/krewire/commerce/whatsapp/whatsapptest"
)

const (
	phoneA, phoneB = "100", "200" // business numbers of stores A and B
	secret         = "app-secret"
	siti           = "+6281234567890"
)

var (
	ana       = whatsapp.Staff{ID: "ana"} // staff of store A
	budi      = whatsapp.Staff{ID: "budi"}
	bot       = whatsapp.Staff{ID: "bot", Agent: true} // agent of store A
	errDenied = errors.New("denied")
	members   = map[string]string{"ana": "A", "bot": "A", "budi": "B"}
	quiet     = slog.New(slog.NewTextHandler(io.Discard, nil))
)

// world wires every piece to the fake Cloud API with a manual clock.
type world struct {
	t     *testing.T
	ctx   context.Context
	now   time.Time
	srv   *whatsapptest.Server
	store *whatsapp.MemoryStore
	out   *whatsapp.MemoryOutbox
	ev    *whatsapp.MemoryEvidence
	inbox *whatsapp.Inbox
	recv  *whatsapp.Receiver
	disp  *whatsapp.Dispatcher
	casts *whatsapp.Broadcasts
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, ctx: context.Background(), now: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC),
		srv: whatsapptest.NewServer(t), store: whatsapp.NewMemoryStore(), out: whatsapp.NewMemoryOutbox(), ev: &whatsapp.MemoryEvidence{}}
	clock := func() time.Time { return w.now }
	var chans []whatsapp.Channel
	for _, id := range []string{phoneA, phoneB} {
		c, err := cloudapi.New(cloudapi.Config{PhoneNumberID: id, AccessToken: "t", AppSecret: secret, VerifyToken: "v", APIBase: w.srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		chans = append(chans, c)
	}
	access := whatsapp.AccessFunc(func(_ context.Context, s whatsapp.Staff, _ whatsapp.Action, store string) error {
		if members[s.ID] != store {
			return errDenied
		}
		return nil
	})
	w.inbox = &whatsapp.Inbox{Store: w.store, Contacts: w.store, Policies: w.store, Outbox: w.out, Access: access, Evidence: w.ev, Now: clock,
		Route: func(_ context.Context, _, sender string) (string, error) {
			return map[string]string{phoneA: "A", phoneB: "B"}[sender], nil
		}}
	w.recv = &whatsapp.Receiver{Webhook: chans[0].(*cloudapi.Client), Processed: commerce.NewMemoryProcessedStore(), Sink: w.inbox.Ingest, Logger: quiet}
	w.disp = &whatsapp.Dispatcher{Outbox: w.out, Channels: whatsapp.ChannelSet(chans...), Contacts: w.store, OnUpdate: w.inbox.Track, Now: clock, Logger: quiet}
	w.casts = &whatsapp.Broadcasts{Contacts: w.store, Outbox: w.out, Access: access, Evidence: w.ev, Now: clock}
	return w
}

func (w *world) post(body []byte) int {
	rec := httptest.NewRecorder()
	w.recv.ServeHTTP(rec, whatsapptest.WebhookRequest("/wh", secret, body))
	return rec.Code
}

// receive delivers one inbound text and fails unless it is accepted.
func (w *world) receive(phoneID, id, text string) {
	w.t.Helper()
	if code := w.post(whatsapptest.Inbound(phoneID, siti[1:], "Siti Aminah", id, text, w.now)); code != http.StatusOK {
		w.t.Fatalf("webhook = %d", code)
	}
}

func (w *world) conversation(s whatsapp.Staff, store string) whatsapp.Conversation {
	w.t.Helper()
	cs, err := w.inbox.List(w.ctx, s, store, whatsapp.Filter{})
	if err != nil || len(cs) != 1 {
		w.t.Fatalf("list %s = %v, %v", store, cs, err)
	}
	return cs[0]
}

func (w *world) run() whatsapp.BatchResult {
	w.t.Helper()
	r, err := w.disp.RunOnce(w.ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// optIn creates n opted-in contacts of store A.
func (w *world) optIn(n int) (phones []string) {
	for i := range n {
		p := fmt.Sprintf("+62812000%05d", i)
		phones = append(phones, p)
		if err := w.store.PutContact(w.ctx, whatsapp.Contact{StoreID: "A", Phone: p, Name: fmt.Sprintf("Buyer%d X", i), Consent: whatsapp.ConsentOptedIn}); err != nil {
			w.t.Fatal(err)
		}
	}
	return phones
}

func promo() whatsapp.Broadcast {
	return whatsapp.Broadcast{ID: "bc1", StoreID: "A", Sender: phoneA, Template: whatsapp.TemplateMessage{Name: "promo", Language: "id",
		Body: []whatsapp.TemplateParam{{Text: "{{buyer_first_name}}"}}}}
}
