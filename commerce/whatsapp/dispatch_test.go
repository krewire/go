package whatsapp_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/whatsapp"
	"github.com/krewire/krewire/commerce/whatsapp/whatsapptest"
)

func (w *world) enqueue(id, sender, to string) {
	w.t.Helper()
	if err := w.out.Enqueue(w.ctx, whatsapp.Item{ID: id, StoreID: "A", Sender: sender, To: to, Text: "x",
		State: whatsapp.ItemQueued, NotBefore: w.now, CreatedAt: w.now, UpdatedAt: w.now}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) item(id string) whatsapp.Item {
	w.t.Helper()
	items, _ := w.out.List(w.ctx, whatsapp.ItemFilter{StoreID: "A"})
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	w.t.Fatalf("no item %s", id)
	return whatsapp.Item{}
}

func TestThrottleCapsPerSender(t *testing.T) {
	w := newWorld(t)
	w.disp.Throttle = &whatsapp.Throttle{PerSender: whatsapp.Limit{Messages: 3, Per: time.Minute}}
	for i, p := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		w.enqueue("a"+p, phoneA, "+6281200000"+string(rune('1'+i))+"00")
	}
	w.enqueue("b1", phoneB, siti)
	perSender := func(id string) (n int) {
		for _, s := range w.srv.Sent() {
			if s.PhoneNumberID == id {
				n++
			}
		}
		return n
	}
	if r := w.run(); r.Sent != 4 || r.Throttled != 4 {
		t.Fatalf("first run = %+v", r)
	}
	if perSender(phoneA) != 3 || perSender(phoneB) != 1 {
		t.Fatalf("sent A=%d B=%d", perSender(phoneA), perSender(phoneB))
	}
	w.now = w.now.Add(59 * time.Second)
	if r := w.run(); r.Claimed != 0 {
		t.Fatalf("inside the window = %+v", r)
	}
	for _, want := range []int{6, 7} {
		w.now = w.now.Add(time.Minute)
		w.run()
		if perSender(phoneA) != want {
			t.Fatalf("sent = %d, want %d", perSender(phoneA), want)
		}
	}
	if it := w.item("a7"); it.Attempts != 1 {
		t.Fatalf("throttling used up attempts: %+v", it)
	}
}

func TestThrottleCapsPerRecipientAndDefaults(t *testing.T) {
	w := newWorld(t)
	w.disp.Throttle = &whatsapp.Throttle{PerRecipient: whatsapp.Limit{Messages: 1, Per: time.Second}}
	w.enqueue("a", phoneA, siti)
	w.enqueue("b", phoneA, siti)
	w.enqueue("c", phoneA, "+6281200000100")
	if r := w.run(); r.Sent != 2 || r.Throttled != 1 {
		t.Fatalf("per recipient = %+v", r)
	}
	// Without a Throttle the conservative default still applies.
	w = newWorld(t)
	w.disp.Batch = 100
	for i := range 70 {
		w.enqueue("i"+string(rune('0'+i)), phoneA, siti)
	}
	if r := w.run(); r.Sent != whatsapp.DefaultSenderLimit.Messages {
		t.Fatalf("default limit = %+v", r)
	}
}

func TestDisconnectedProviderRetriesThenDeadLetters(t *testing.T) {
	w := newWorld(t)
	w.disp.Retry = whatsapp.RetryPolicy{MaxAttempts: 3, Initial: time.Minute, Max: time.Hour}
	w.receive(phoneA, "wamid.1", "Halo")
	m, err := w.inbox.Reply(w.ctx, ana, "A", w.conversation(ana, "A").ID, "Halo kak")
	if err != nil {
		t.Fatal(err)
	}
	w.srv.SetDown(true)
	for i, wait := range []time.Duration{time.Minute, 2 * time.Minute} { // doubling backoff
		if r := w.run(); r.Retried != 1 {
			t.Fatalf("attempt %d = %+v", i+1, r)
		}
		it := w.item("msg-" + m.ID)
		if it.State != whatsapp.ItemQueued || it.Attempts != i+1 || it.LastError == "" || !it.NotBefore.Equal(w.now.Add(wait)) {
			t.Fatalf("attempt %d item = %+v", i+1, it)
		}
		w.now = w.now.Add(wait)
	}
	if r := w.run(); r.Dead != 1 {
		t.Fatalf("last attempt = %+v", r)
	}
	dead, err := whatsapp.DeadLetters(w.ctx, w.out, "A", "")
	if err != nil || len(dead) != 1 || dead[0].Attempts != 3 || !strings.Contains(dead[0].Reason, "provider unreachable") {
		t.Fatalf("dead letters = %+v, %v", dead, err)
	}
	if got, _ := w.store.GetMessage(w.ctx, "A", m.ID); got.State != whatsapp.MessageFailed || got.Error == "" {
		t.Fatalf("failure invisible in the inbox: %+v", got)
	}
}

func TestReconnectedProviderDelivers(t *testing.T) {
	w := newWorld(t)
	w.enqueue("a", phoneA, siti)
	w.srv.FailNext(whatsapptest.Fault{HTTPStatus: 503}, whatsapptest.Fault{Code: 130429, Message: "rate"})
	for range 3 {
		w.run()
		w.now = w.now.Add(time.Hour)
	}
	if it := w.item("a"); it.State != whatsapp.ItemSent || it.Attempts != 3 || it.LastError != "" {
		t.Fatalf("item = %+v", it)
	}
}

func TestPermanentErrorsDeadLetterAtOnce(t *testing.T) {
	w := newWorld(t)
	w.enqueue("a", phoneA, siti)
	w.enqueue("b", "999", siti)
	w.enqueue("c", phoneA, "not a phone")
	w.srv.FailNext(whatsapptest.Fault{Code: 131026, Message: "undeliverable"})
	if r := w.run(); r.Dead != 3 {
		t.Fatalf("run = %+v", r)
	}
	if !strings.Contains(w.item("a").Reason, "131026") || !strings.Contains(w.item("b").Reason, "999") {
		t.Fatalf("reasons = %q, %q", w.item("a").Reason, w.item("b").Reason)
	}
}

// TestRestartPath covers a crashed worker (lease recovery) and a stopped one
// (unsent items handed back).
func TestRestartPath(t *testing.T) {
	w := newWorld(t)
	w.enqueue("a", phoneA, siti)
	if _, err := w.out.Claim(w.ctx, w.now, 10); err != nil { // worker dies here
		t.Fatal(err)
	}
	if r := w.run(); r.Claimed != 0 {
		t.Fatalf("lease ignored: %+v", r)
	}
	w.now = w.now.Add(whatsapp.DefaultLease + time.Second)
	if r := w.run(); r.Sent != 1 {
		t.Fatalf("not recovered: %+v", r)
	}
	w.enqueue("b", phoneA, siti)
	ctx, cancel := context.WithCancel(w.ctx)
	cancel()
	if err := (whatsapp.OutboxJob{D: w.disp}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if it := w.item("b"); it.State != whatsapp.ItemQueued || it.Attempts != 0 {
		t.Fatalf("stopped worker kept the item: %+v", it)
	}
	if err := (whatsapp.OutboxJob{D: w.disp}).Run(w.ctx); err != nil || w.item("b").State != whatsapp.ItemSent {
		t.Fatalf("restart = %v, %+v", err, w.item("b"))
	}
}

func TestIsRetryable(t *testing.T) {
	if whatsapp.IsRetryable(nil) || whatsapp.IsRetryable(&commerce.ValidationError{}) || !whatsapp.IsRetryable(errors.New("eof")) {
		t.Fatal("misclassified")
	}
}
