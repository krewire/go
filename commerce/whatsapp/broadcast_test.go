package whatsapp_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce/whatsapp"
	"github.com/krewire/krewire/commerce/whatsapp/whatsapptest"
)

func TestBroadcastReachesOptedInContactsOnly(t *testing.T) {
	w := newWorld(t)
	phones := w.optIn(4)
	put := func(c whatsapp.Contact) {
		if err := w.store.PutContact(w.ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	put(whatsapp.Contact{StoreID: "A", Phone: "+6281900000001", Name: "Unknown"})
	put(whatsapp.Contact{StoreID: "A", Phone: "+6281900000002", Name: "Out", Consent: whatsapp.ConsentOptedOut})
	put(whatsapp.Contact{StoreID: "B", Phone: "+6281900000003", Name: "Other store", Consent: whatsapp.ConsentOptedIn})
	// The same person under another spelling of an opted-out number.
	put(whatsapp.Contact{StoreID: "A", Phone: "0819-0000-0002", Name: "Out", Consent: whatsapp.ConsentOptedIn})

	// phones[0] opts out by keyword before the launch, phones[1] after it.
	stop := func(p, id, text string) {
		if code := w.post(whatsapptest.Inbound(phoneA, p[1:], "", id, text, w.now)); code != http.StatusOK {
			t.Fatalf("stop = %d", code)
		}
	}
	stop(phones[0], "wamid.s1", " stop! ")
	if _, err := w.casts.Launch(w.ctx, ana, promo()); err != nil {
		t.Fatal(err)
	}
	stop(phones[1], "wamid.s2", "Berhenti")
	w.run()

	var got []string
	for _, s := range w.srv.Sent() {
		got = append(got, s.To)
	}
	slices.Sort(got)
	if !slices.Equal(got, phones[2:]) {
		t.Fatalf("sent to %v, want %v", got, phones[2:])
	}
	// Receipts feed the report.
	sent := w.srv.Sent()
	w.post(whatsapptest.Status(phoneA, sent[0].ID, "read", sent[0].To[1:], 0, w.now))
	w.post(whatsapptest.Status(phoneA, sent[1].ID, "failed", sent[1].To[1:], 131050, w.now))
	r, err := w.casts.Report(w.ctx, ana, "A", "bc1")
	want := whatsapp.DeliveryReport{Total: 3, Read: 1, Failed: 1, Skipped: 1, Done: true}
	if err != nil || r != want {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// 131050: the recipient stopped marketing at the provider.
	if c, _ := w.store.GetContact(w.ctx, "A", sent[1].To); c.Consent != whatsapp.ConsentOptedOut || c.ConsentSource != "provider" {
		t.Fatalf("provider opt-out not recorded: %+v", c)
	}
	// Launching the same broadcast again sends nothing twice.
	if _, err := w.casts.Launch(w.ctx, ana, promo()); err != nil {
		t.Fatal(err)
	}
	if w.run(); len(w.srv.Sent()) != 2 {
		t.Fatalf("relaunch resent: %d", len(w.srv.Sent()))
	}
}

func TestBroadcastRendersPerRecipientAndFiltersTags(t *testing.T) {
	w := newWorld(t)
	phones := w.optIn(2)
	c, _ := w.store.GetContact(w.ctx, "A", phones[1])
	c.Tags = []string{"vip"}
	_ = w.store.PutContact(w.ctx, c)
	b := promo()
	b.Tags = []string{"vip"}
	if b, err := w.casts.Launch(w.ctx, ana, b); err != nil || b.Audience != 1 {
		t.Fatalf("launch = %+v, %v", b, err)
	}
	items, _ := w.out.List(w.ctx, whatsapp.ItemFilter{StoreID: "A"})
	if len(items) != 1 || items[0].To != phones[1] || items[0].Template.Body[0].Text != "Buyer1" {
		t.Fatalf("items = %+v", items)
	}
	b.Template.Body = []whatsapp.TemplateParam{{Text: "{{buyer_frist_name}}"}}
	if _, err := w.casts.Launch(w.ctx, ana, b); err == nil {
		t.Fatal("unknown variable accepted")
	}
}

func TestKeywordsAreConfigurable(t *testing.T) {
	for text, want := range map[string]whatsapp.Consent{"stop": whatsapp.ConsentOptedOut, "STOP  promo.": whatsapp.ConsentOptedOut,
		"Mulai": whatsapp.ConsentOptedIn, "please don't stop": whatsapp.ConsentUnknown, "": whatsapp.ConsentUnknown} {
		if got := whatsapp.DefaultKeywords.Match(text); got != want {
			t.Errorf("Match(%q) = %q, want %q", text, got, want)
		}
	}
	w := newWorld(t)
	w.inbox.Keywords = &whatsapp.Keywords{OptOut: []string{"udahan"}, OptIn: []string{"lanjut"}}
	step := func(id, text string, want whatsapp.Consent) {
		w.now = w.now.Add(time.Second)
		w.receive(phoneA, id, text)
		if c, _ := w.store.GetContact(w.ctx, "A", siti); c.Consent != want {
			t.Fatalf("after %q = %q, want %q", text, c.Consent, want)
		}
	}
	step("1", "LANJUT", whatsapp.ConsentOptedIn)
	step("2", "stop", whatsapp.ConsentOptedIn) // not configured here
	step("3", "Udahan!", whatsapp.ConsentOptedOut)
	// A late, older opt-in does not undo the newer opt-out.
	w.post(whatsapptest.Inbound(phoneA, siti[1:], "", "4", "lanjut", w.now.Add(-time.Hour)))
	if c, _ := w.store.GetContact(w.ctx, "A", siti); c.Consent != whatsapp.ConsentOptedOut {
		t.Fatalf("stale opt-in applied: %+v", c)
	}
}

func TestLargeBroadcastNeedsApproval(t *testing.T) {
	w := newWorld(t)
	w.optIn(3)
	w.casts.ApprovalThreshold = 3
	queued := func() int {
		items, _ := w.out.List(w.ctx, whatsapp.ItemFilter{StoreID: "A"})
		return len(items)
	}
	// At the threshold a human needs no approval; an agent always does.
	if _, err := w.casts.Launch(w.ctx, bot, promo()); !errors.Is(err, whatsapp.ErrNeedsApproval) {
		t.Fatalf("agent broadcast = %v", err)
	}
	w.casts.ApprovalThreshold = 2
	if _, err := w.casts.Launch(w.ctx, ana, promo()); !errors.Is(err, whatsapp.ErrNeedsApproval) {
		t.Fatalf("no approver = %v", err)
	}
	var req whatsapp.ApprovalRequest
	answer := whatsapp.Approval{}
	w.casts.Approver = func(_ context.Context, r whatsapp.ApprovalRequest) (whatsapp.Approval, error) {
		req = r
		return answer, nil
	}
	for name, a := range map[string]whatsapp.Approval{"rejected": {Approver: "owner"}, "anonymous": {Approved: true}, "self": {Approved: true, Approver: "bot"}} {
		answer = a
		if _, err := w.casts.Launch(w.ctx, bot, promo()); !errors.Is(err, whatsapp.ErrNotApproved) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if queued() != 0 || len(w.ev.Records()) != 0 {
		t.Fatalf("unapproved broadcast queued %d, evidence %v", queued(), w.ev.Records())
	}
	answer = whatsapp.Approval{Approved: true, Approver: "owner", Note: "ok"}
	w.ev.Err = errors.New("audit down")
	if _, err := w.casts.Launch(w.ctx, ana, promo()); !errors.Is(err, whatsapp.ErrEvidence) || queued() != 0 {
		t.Fatalf("unrecorded broadcast = %v", err)
	}
	w.ev.Err = nil
	b, err := w.casts.Launch(w.ctx, ana, promo())
	if err != nil || b.ApprovedBy != "owner" || !b.ApprovedAt.Equal(w.now) || queued() != 3 {
		t.Fatalf("approved = %+v, %v", b, err)
	}
	if req.Audience != 3 || req.Threshold != 2 || req.Author != ana || len(req.Sample) != 3 || req.Sample[0][0] != "Buyer0" {
		t.Fatalf("request = %+v", req)
	}
	ev := w.ev.Records()
	if len(ev) != 2 || ev[0].Kind != whatsapp.EvidenceBroadcastApproved || ev[0].Detail["approver"] != "owner" ||
		ev[1].Kind != whatsapp.EvidenceBroadcastLaunched {
		t.Fatalf("evidence = %+v", ev)
	}
}
