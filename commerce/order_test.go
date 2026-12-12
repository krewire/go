package commerce_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

// allowed is the transition table spelled out independently of the code.
var allowed = map[[2]commerce.OrderStatus]bool{ // value: settlement only
	{commerce.OrderPendingPayment, commerce.OrderPaid}:      true,
	{commerce.OrderPendingPayment, commerce.OrderCancelled}: false,
	{commerce.OrderPendingPayment, commerce.OrderExpired}:   false,
	{commerce.OrderExpired, commerce.OrderPaid}:             true,
	{commerce.OrderCancelled, commerce.OrderPaid}:           true,
	{commerce.OrderPaid, commerce.OrderProcessing}:          false,
	{commerce.OrderPaid, commerce.OrderCompleted}:           false,
	{commerce.OrderPaid, commerce.OrderRefunded}:            false,
	{commerce.OrderProcessing, commerce.OrderShipped}:       false,
	{commerce.OrderProcessing, commerce.OrderCompleted}:     false,
	{commerce.OrderProcessing, commerce.OrderRefunded}:      false,
	{commerce.OrderShipped, commerce.OrderCompleted}:        false,
	{commerce.OrderShipped, commerce.OrderRefunded}:         false,
	{commerce.OrderCompleted, commerce.OrderRefunded}:       false,
}

func storedOrder(id string, st commerce.OrderStatus, created time.Time) commerce.Order {
	return commerce.Order{ID: id, InvoiceID: "INV-" + id, IdempotencyKey: "key-" + id, Status: st, CreatedAt: created,
		Buyer: commerce.Buyer{Name: "Siti", Phone: "+6281234567890"}}
}

// TestTransitionTableAllPairs drives every (from, to) pair through the
// service: pairs outside the table, and settlement-only pairs requested
// manually, return ErrInvalidTransition and change nothing.
func TestTransitionTableAllPairs(t *testing.T) {
	ctx := context.Background()
	for _, from := range commerce.OrderStatuses {
		for _, to := range commerce.OrderStatuses {
			t.Run(fmt.Sprintf("%s->%s", from, to), func(t *testing.T) {
				store := commerce.NewMemoryOrderStore()
				_ = store.Create(ctx, storedOrder("o1", from, t0))
				svc := commerce.OrderService{Orders: store, Now: func() time.Time { return t0 }}
				settlementOnly, inTable := allowed[[2]commerce.OrderStatus{from, to}]
				rule, ok := commerce.Transition(from, to)
				if ok != inTable || rule.SettlementOnly != settlementOnly {
					t.Fatalf("Transition = %+v, %v; want in table %v, settlement only %v", rule, ok, inTable, settlementOnly)
				}
				o, err := svc.Transition(ctx, "o1", to, "merchant:1", "test")
				if inTable && !settlementOnly {
					if err != nil || o.Status != to || len(o.History) != 1 || o.History[0].From != from {
						t.Fatalf("allowed transition failed: %v %+v", err, o)
					}
					return
				}
				var te *commerce.TransitionError
				if !errors.Is(err, commerce.ErrInvalidTransition) || !errors.As(err, &te) || te.SettlementOnly != inTable {
					t.Fatalf("want ErrInvalidTransition, got %v", err)
				}
				if got, _ := store.Get(ctx, "o1"); got.Status != from || len(got.History) != 0 {
					t.Fatalf("refused transition changed the order: %+v", got)
				}
			})
		}
	}
}

func TestMemoryOrderStore(t *testing.T) {
	ctx := context.Background()
	s := commerce.NewMemoryOrderStore()
	for i, st := range []commerce.OrderStatus{commerce.OrderPendingPayment, commerce.OrderPendingPayment,
		commerce.OrderPaid, commerce.OrderShipped} {
		if err := s.Create(ctx, storedOrder(fmt.Sprint(i), st, t0.Add(time.Duration(i)*time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	dup := storedOrder("9", commerce.OrderPaid, t0)
	dup.IdempotencyKey = "key-1"
	var ce *commerce.ConflictError
	if err := s.Create(ctx, dup); !errors.As(err, &ce) || ce.Field != "idempotency_key" ||
		commerce.HTTPStatus(err) != 409 {
		t.Errorf("duplicate idempotency key: %v", err)
	}
	if err := s.Create(ctx, storedOrder("1", commerce.OrderPaid, t0)); !errors.Is(err, commerce.ErrConflict) {
		t.Errorf("duplicate id: %v", err)
	}

	counts, err := s.Counts(ctx, commerce.OrderFilter{})
	if err != nil || len(counts) != len(commerce.OrderStatuses) || counts[commerce.OrderPendingPayment] != 2 ||
		counts[commerce.OrderPaid] != 1 || counts[commerce.OrderShipped] != 1 || counts[commerce.OrderRefunded] != 0 {
		t.Errorf("counts %v %v", counts, err)
	}
	counts, _ = s.Counts(ctx, commerce.OrderFilter{CreatedAfter: t0.Add(30 * time.Minute)})
	if counts[commerce.OrderPendingPayment] != 1 {
		t.Errorf("filtered counts %v", counts)
	}
	list, _ := s.List(ctx, commerce.OrderFilter{Statuses: []commerce.OrderStatus{commerce.OrderPendingPayment}})
	if len(list) != 2 || list[0].ID != "1" || list[1].ID != "0" {
		t.Errorf("list newest first: %+v", list)
	}

	_, _ = s.Update(ctx, "0", func(o *commerce.Order) error {
		o.History = append(o.History, commerce.OrderEvent{Seq: 1, Type: commerce.EventFollowUp})
		return nil
	})
	if _, err := s.Update(ctx, "0", func(o *commerce.Order) error {
		o.History[0].Reason = "rewritten"
		return nil
	}); err == nil {
		t.Error("rewriting history must be refused")
	}
	if _, err := s.Update(ctx, "0", func(o *commerce.Order) error { o.History = nil; return nil }); err == nil {
		t.Error("truncating history must be refused")
	}
	if _, err := s.Update(ctx, "0", func(o *commerce.Order) error { o.InvoiceID = "x"; return nil }); err == nil {
		t.Error("changing identifiers must be refused")
	}
	if _, err := s.Get(ctx, "missing"); commerce.HTTPStatus(err) != 404 {
		t.Errorf("missing order: %v", err)
	}

	// Concurrent creates with one idempotency key: exactly one wins.
	var wins atomic.Int64
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			o := storedOrder(fmt.Sprint("c", i), commerce.OrderPendingPayment, t0)
			o.IdempotencyKey = "same"
			if s.Create(ctx, o) == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Errorf("%d creates won", wins.Load())
	}
}
