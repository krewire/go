package commerce_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

const testOrder = "INV-1"

var testTotal = commerce.IDR(150000)

func newSettleFixture() (*commercetest.Provider, commerce.Settler) {
	p := commercetest.NewProvider("fake", "secret")
	return p, commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
}

func settle(t *testing.T, s commerce.Settler, p commerce.Provider, payload []byte, status commerce.PaymentStatus) commerce.SettlementDecision {
	t.Helper()
	d, err := s.Settle(context.Background(), p, commerce.Notification{Payload: payload,
		Order: commerce.OrderState{InvoiceID: testOrder, Amount: testTotal, Status: status}})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	return d
}

func expect(t *testing.T, d commerce.SettlementDecision, a commerce.SettlementAction, code commerce.ReasonCode) {
	t.Helper()
	if d.Action != a || d.Reason.Code != code {
		t.Fatalf("decision = %s/%s (%s), want %s/%s", d.Action, d.Reason.Code, d.Reason.Message, a, code)
	}
}

func TestSettleRequiresConfirmedStatus(t *testing.T) {
	p, s := newSettleFixture()
	p.SetStatus(testOrder, "tx1", commerce.StatusPending, testTotal)
	d := settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal), "")
	expect(t, d, commerce.ActionRetryLater, commerce.ReasonStatusNotConfirmed)
	if d.Reason.StatusSource != commerce.SourceStatusQuery || d.Reason.ConfirmedStatus != commerce.StatusPending {
		t.Errorf("reason = %+v", d.Reason)
	}

	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, testTotal)
	d = settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal), "")
	expect(t, d, commerce.ActionSettle, commerce.ReasonConfirmedSettled)
	if d.Status != commerce.StatusSettled || d.Reason.IdempotencyKey != commerce.NewIdempotencyKey("fake", "tx1", commerce.StatusSettled) {
		t.Errorf("decision = %+v", d)
	}
}

func TestSettleRejectsAmountAndCurrencyMismatch(t *testing.T) {
	p, s := newSettleFixture()
	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, commerce.IDR(1000))
	d := settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal), "")
	expect(t, d, commerce.ActionRejectMismatch, commerce.ReasonAmountMismatch)
	if d.Reason.ConfirmedAmount != commerce.IDR(1000) || d.Reason.ExpectedAmount != testTotal {
		t.Errorf("amounts not recorded: %+v", d.Reason)
	}

	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, commerce.NewAmount(150000, "USD"))
	d = settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, commerce.Amount{}), "")
	expect(t, d, commerce.ActionRejectMismatch, commerce.ReasonCurrencyMismatch)

	// A signed notification with a different amount is also a mismatch.
	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, testTotal)
	d = settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, commerce.IDR(1)), "")
	expect(t, d, commerce.ActionRejectMismatch, commerce.ReasonAmountMismatch)
}

func TestSettleReplayYieldsOneSettle(t *testing.T) {
	p, s := newSettleFixture()
	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, testTotal)
	payload := p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal)
	// A late "pending" notification for the same transaction after settlement.
	late := p.Notification(testOrder, "tx1", commerce.StatusPending, testTotal)

	const n = 50
	var mu sync.Mutex
	counts := map[commerce.SettlementAction]int{}
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := payload
			if i%5 == 0 {
				body = late
			}
			d := settle(t, s, p, body, commerce.StatusPending)
			mu.Lock()
			counts[d.Action]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if counts[commerce.ActionSettle] != 1 {
		t.Fatalf("settle decisions = %d, want exactly 1 (%v)", counts[commerce.ActionSettle], counts)
	}
	// Once the app recorded the settlement, replays short-circuit.
	expect(t, settle(t, s, p, payload, commerce.StatusPending), commerce.ActionIgnoreDuplicate, commerce.ReasonAlreadyProcessed)
}

func TestSettleIgnoresRegression(t *testing.T) {
	p, s := newSettleFixture()
	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, testTotal)
	for _, st := range []commerce.PaymentStatus{commerce.StatusPending, commerce.StatusExpired} {
		d := settle(t, s, p, p.Notification(testOrder, "tx1", st, testTotal), commerce.StatusSettled)
		expect(t, d, commerce.ActionIgnoreRegression, commerce.ReasonBackwardTransition)
	}
	// An expired order does not go back to pending either.
	p.SetStatus(testOrder, "tx1", commerce.StatusPending, testTotal)
	d := settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusPending, testTotal), commerce.StatusExpired)
	expect(t, d, commerce.ActionIgnoreRegression, commerce.ReasonBackwardTransition)
}

func TestSettleForwardTransitions(t *testing.T) {
	p, s := newSettleFixture()
	p.SetStatus(testOrder, "tx1", commerce.StatusExpired, testTotal)
	exp := p.Notification(testOrder, "tx1", commerce.StatusExpired, testTotal)
	d := settle(t, s, p, exp, commerce.StatusPending)
	expect(t, d, commerce.ActionApplyStatus, commerce.ReasonConfirmedChange)
	if d.Status != commerce.StatusExpired {
		t.Errorf("status = %s", d.Status)
	}
	expect(t, settle(t, s, p, exp, commerce.StatusPending), commerce.ActionIgnoreDuplicate, commerce.ReasonAlreadyProcessed)

	// A payment confirmed after expiry still settles: paid orders must not stay unpaid.
	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, testTotal)
	d = settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal), commerce.StatusExpired)
	expect(t, d, commerce.ActionSettle, commerce.ReasonConfirmedSettled)
}

func TestSettleStatusFailureRetriesLater(t *testing.T) {
	p, s := newSettleFixture()
	p.FailStatus(errors.New("429 too many requests"))
	payload := p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal)
	d := settle(t, s, p, payload, "")
	expect(t, d, commerce.ActionRetryLater, commerce.ReasonStatusUnavailable)
	if d.Reason.Error == "" {
		t.Error("status error not recorded")
	}
}

func TestSettleSignedNotificationAsEvidence(t *testing.T) {
	p, s := newSettleFixture()
	s.AcceptSignedNotificationAsEvidence = true
	p.FailStatus(errors.New("status API down"))

	d := settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, commerce.IDR(5)), "")
	expect(t, d, commerce.ActionRejectMismatch, commerce.ReasonAmountMismatch)

	d = settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal), "")
	expect(t, d, commerce.ActionSettle, commerce.ReasonConfirmedSettled)
	if d.Reason.StatusSource != commerce.SourceNotification || !d.Reason.RecheckRequired {
		t.Errorf("evidence decision must be marked for re-check: %+v", d.Reason)
	}

	// Unsigned notifications never count as evidence.
	unsigned := commercetest.NewProvider("fake", "")
	unsigned.FailStatus(errors.New("down"))
	d = settle(t, s, unsigned, unsigned.Notification(testOrder, "tx2", commerce.StatusSettled, testTotal), "")
	expect(t, d, commerce.ActionRetryLater, commerce.ReasonStatusUnavailable)
}

func TestSettleRejectsForgedOrForeignNotifications(t *testing.T) {
	p, s := newSettleFixture()
	forger := commercetest.NewProvider("fake", "wrong-secret")
	d := settle(t, s, p, forger.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal), "")
	expect(t, d, commerce.ActionRejectMismatch, commerce.ReasonSignatureInvalid)

	d = settle(t, s, p, p.Notification("INV-OTHER", "tx1", commerce.StatusSettled, testTotal), "")
	expect(t, d, commerce.ActionRejectMismatch, commerce.ReasonOrderMismatch)
	if p.StatusCalls() != 0 {
		t.Errorf("rejected notifications must not reach the provider, got %d status calls", p.StatusCalls())
	}
	if _, err := (commerce.Settler{}).Settle(context.Background(), p, commerce.Notification{}); err == nil {
		t.Error("missing store must be a usage error")
	}
}

func TestSettlementReasonIsMachineReadable(t *testing.T) {
	p, s := newSettleFixture()
	p.SetStatus(testOrder, "tx1", commerce.StatusSettled, testTotal)
	d := settle(t, s, p, p.Notification(testOrder, "tx1", commerce.StatusSettled, testTotal), "")
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(b, &got)
	reason, _ := got["reason"].(map[string]any)
	for _, k := range []string{"code", "status_source", "expected_amount", "confirmed_amount", "idempotency_key", "provider"} {
		if _, ok := reason[k]; !ok {
			t.Errorf("reason JSON lacks %q: %s", k, b)
		}
	}
}

func TestIdempotencyKeyEscapesSeparators(t *testing.T) {
	a := commerce.NewIdempotencyKey("p", "a:b", commerce.StatusSettled)
	b := commerce.NewIdempotencyKey("p:a", "b", commerce.StatusSettled)
	if a == b {
		t.Fatalf("keys collide: %s", a)
	}
}
