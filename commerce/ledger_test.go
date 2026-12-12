package commerce_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

var lt0 = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func newLedger(p commerce.StorePolicy) commerce.Ledger {
	return commerce.Ledger{Store: commerce.NewMemoryLedgerStore(), Now: func() time.Time { return lt0 },
		Policy: func(context.Context, string) (commerce.StorePolicy, error) { return p, nil }}
}

func lsettle(t *testing.T, l commerce.Ledger, order string, gross, fee, vat int64, at time.Time) commerce.PostResult {
	t.Helper()
	r, err := l.PostSettlement(context.Background(), commerce.SettlementPosting{Store: "s1", OrderID: order,
		Gross: commerce.IDR(gross), Fee: commerce.IDR(fee), FeeVAT: commerce.IDR(vat), At: at})
	if err != nil {
		t.Fatalf("settle %s: %v", order, err)
	}
	return r
}

func balance(t *testing.T, l commerce.Ledger) commerce.WalletBalance {
	t.Helper()
	b, err := l.Balance(context.Background(), "s1", commerce.CurrencyIDR)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestJournalEntryBalancesAtWriteTime(t *testing.T) {
	ctx := context.Background()
	s := commerce.NewMemoryLedgerStore()
	p := func(a commerce.Account, m int64, c commerce.Currency) commerce.Posting {
		return commerce.Posting{Account: a, Amount: commerce.NewAmount(m, c)}
	}
	cases := []struct {
		name string
		ps   []commerce.Posting
		want error
	}{
		{"unbalanced", []commerce.Posting{p("a", 100, "IDR"), p("b", -99, "IDR")}, commerce.ErrUnbalanced},
		{"single line", []commerce.Posting{p("a", 0, "IDR")}, commerce.ErrUnbalanced},
		{"zero line", []commerce.Posting{p("a", 0, "IDR"), p("b", 0, "IDR")}, commerce.ErrValidation},
		{"currency mix", []commerce.Posting{p("a", 100, "IDR"), p("b", -100, "USD")}, commerce.ErrUnbalanced},
		{"bad currency", []commerce.Posting{p("a", 1, "XXX"), p("b", -1, "XXX")}, commerce.ErrValidation},
		{"balanced per currency", []commerce.Posting{p("a", 100, "IDR"), p("b", -100, "IDR"), p("c", 5, "USD"),
			p("d", -5, "USD")}, nil},
	}
	for i, c := range cases {
		e := commerce.JournalEntry{Store: "s1", Key: commerce.LedgerKey(commerce.EntryAdjustment, fmt.Sprint(i)),
			Kind: commerce.EntryAdjustment, Postings: c.ps}
		_, ok, err := s.Append(ctx, e, nil)
		if c.want == nil {
			if err != nil || !ok {
				t.Errorf("%s: %v", c.name, err)
			}
			if e.Debits("IDR") != e.Credits("IDR") {
				t.Errorf("%s: debits %d != credits %d", c.name, e.Debits("IDR"), e.Credits("IDR"))
			}
			continue
		}
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
	if es, _ := s.Entries(ctx, "s1", commerce.EntryFilter{}); len(es) != 1 {
		t.Errorf("rejected entries were stored: %d entries", len(es))
	}
}

func TestSettlementSplitsAndIsIdempotent(t *testing.T) {
	l := newLedger(commerce.StorePolicy{})
	r := lsettle(t, l, "o1", 100_000, 2_000, 220, lt0)
	if !r.Posted || r.Entry.Debits("IDR") != 100_000 || r.Entry.Credits("IDR") != 100_000 {
		t.Fatalf("settlement = %+v", r)
	}
	for a, want := range map[commerce.Account]int64{commerce.AccountGatewayFees: 2_000,
		commerce.AccountGatewayFeeVAT: 220, commerce.AccountStorePending: 97_780,
		commerce.AccountGatewayClearing: -100_000} {
		if got := r.Entry.Amount(a, "IDR"); got != want {
			t.Errorf("%s = %d, want %d", a, got, want)
		}
	}
	again := lsettle(t, l, "o1", 100_000, 2_000, 220, lt0.Add(time.Hour))
	if again.Posted || again.Entry.ID != r.Entry.ID {
		t.Fatalf("second settlement posted: %+v", again)
	}
	if b := balance(t, l); b.Pending.Minor != 97_780 || b.LastSeq != 1 {
		t.Fatalf("balance after replay = %+v", b)
	}
	_, err := l.PostSettlement(context.Background(), commerce.SettlementPosting{Store: "s1", OrderID: "o1",
		Gross: commerce.IDR(90_000)})
	if !errors.Is(err, commerce.ErrConflict) {
		t.Fatalf("changed replay err = %v, want ErrConflict", err)
	}
	if _, err := l.PostSettlement(context.Background(), commerce.SettlementPosting{Store: "s1", OrderID: "o2",
		Gross: commerce.IDR(1_000), Fee: commerce.IDR(2_000)}); !errors.Is(err, commerce.ErrValidation) {
		t.Fatalf("fees above gross err = %v", err)
	}
	ord := commerce.Order{ID: "o9", TransactionID: "tx", PaidAt: lt0, Totals: commerce.OrderTotals{
		CustomerTotal: commerce.IDR(50_000), Fee: commerce.Breakdown{Fee: commerce.IDR(350), FeeVAT: commerce.IDR(39)}}}
	if sp := commerce.SettlementFromOrder("s1", ord); sp.Gross.Minor != 50_000 || sp.Fee.Minor != 350 ||
		sp.FeeVAT.Minor != 39 || sp.Ref != "tx" {
		t.Fatalf("SettlementFromOrder = %+v", sp)
	}
}

func TestRefundAfterPayoutNeedsNegativePolicy(t *testing.T) {
	ctx := context.Background()
	for _, allow := range []bool{false, true} {
		l := newLedger(commerce.StorePolicy{AllowNegativeAvailable: allow, ApprovalThreshold: commerce.IDR(1_000_000)})
		lsettle(t, l, "o1", 100_000, 0, 0, lt0)
		if r, err := l.Release(ctx, "s1", "o1", "IDR"); err != nil || !r.Posted {
			t.Fatalf("release: %+v %v", r, err)
		}
		if r, _ := l.Release(ctx, "s1", "o1", "IDR"); r.Posted {
			t.Fatal("release posted twice")
		}
		if _, err := l.RequestPayout(ctx, commerce.PayoutRequest{Store: "s1", PayoutID: "p1",
			Amount: commerce.IDR(100_000), Actor: "owner"}); err != nil {
			t.Fatal(err)
		}
		if _, err := l.CompletePayout(ctx, "s1", "p1", "bank"); err != nil {
			t.Fatal(err)
		}
		_, err := l.PostRefund(ctx, commerce.RefundPosting{Store: "s1", OrderID: "o1", RefundID: "r1",
			Amount: commerce.IDR(40_000)})
		b := balance(t, l)
		if !allow {
			var le *commerce.LedgerError
			if !errors.As(err, &le) || !errors.Is(err, commerce.ErrInsufficientFunds) ||
				le.Shortfall.Minor != 40_000 || le.Account != commerce.AccountStoreAvailable {
				t.Fatalf("strict refund err = %#v", err)
			}
			if commerce.HTTPStatus(err) != 409 || b.Available.Minor != 0 {
				t.Fatalf("status %d, balance %+v", commerce.HTTPStatus(err), b)
			}
			continue
		}
		if err != nil || b.Available.Minor != -40_000 {
			t.Fatalf("allowed refund: %v, balance %+v", err, b)
		}
	}
}

func TestRefundTakesPendingFirstAndNeverExceedsGross(t *testing.T) {
	ctx := context.Background()
	l := newLedger(commerce.StorePolicy{AllowNegativeAvailable: true})
	lsettle(t, l, "o1", 100_000, 1_000, 110, lt0)
	r, err := l.PostRefund(ctx, commerce.RefundPosting{Store: "s1", OrderID: "o1", RefundID: "r1",
		Amount: commerce.IDR(99_500)})
	if err != nil {
		t.Fatal(err)
	}
	if p, a := r.Entry.Amount(commerce.AccountStorePending, "IDR"), r.Entry.Amount(commerce.AccountStoreAvailable,
		"IDR"); p != -98_890 || a != -610 {
		t.Fatalf("split pending %d available %d", p, a)
	}
	_, err = l.PostRefund(ctx, commerce.RefundPosting{Store: "s1", OrderID: "o1", RefundID: "r2",
		Amount: commerce.IDR(501)})
	if !errors.Is(err, commerce.ErrInvalidTransition) {
		t.Fatalf("refund above gross err = %v", err)
	}
	if _, err := l.PostRefund(ctx, commerce.RefundPosting{Store: "s1", OrderID: "nope", RefundID: "r3",
		Amount: commerce.IDR(1)}); err == nil {
		t.Fatal("refund of unsettled order accepted")
	}
}

func TestPayoutApprovalAndStates(t *testing.T) {
	ctx := context.Background()
	l := newLedger(commerce.StorePolicy{ApprovalThreshold: commerce.IDR(1_000_000)})
	lsettle(t, l, "o1", 5_000_000, 0, 0, lt0)
	l.Release(ctx, "s1", "o1", "IDR")
	req := func(id string, amt int64) (commerce.PostResult, error) {
		return l.RequestPayout(ctx, commerce.PayoutRequest{Store: "s1", PayoutID: id, Amount: commerce.IDR(amt),
			Actor: "owner"})
	}
	if r, err := req("small", 1_000_000); err != nil || r.Entry.Approval == nil || r.Entry.Approval.Required {
		t.Fatalf("payout at threshold: %+v %v", r.Entry.Approval, err)
	}
	if _, err := req("big", 2_000_000); !errors.Is(err, commerce.ErrApprovalRequired) {
		t.Fatalf("no approver err = %v", err)
	}
	l.Approve = func(context.Context, commerce.LedgerApprovalRequest) (commerce.LedgerApproval, error) {
		return commerce.LedgerApproval{Approved: false, Approver: "finance"}, nil
	}
	if _, err := req("big", 2_000_000); !errors.Is(err, commerce.ErrNotApproved) || commerce.HTTPStatus(err) != 403 {
		t.Fatalf("declined err = %v", err)
	}
	var asked commerce.LedgerApprovalRequest
	l.Approve = func(_ context.Context, r commerce.LedgerApprovalRequest) (commerce.LedgerApproval, error) {
		asked = r
		return commerce.LedgerApproval{Approved: true, Approver: "finance@store", Note: "ok"}, nil
	}
	r, err := req("big", 2_000_000)
	if err != nil || r.Entry.Approval.Approver != "finance@store" || !r.Entry.Approval.Required ||
		r.Entry.Approval.DecidedAt.IsZero() || asked.Amount.Minor != 2_000_000 || asked.Actor != "owner" {
		t.Fatalf("approved payout: %+v %v (asked %+v)", r.Entry.Approval, err, asked)
	}
	if _, err := req("too-much", 2_000_001); !errors.Is(err, commerce.ErrInsufficientFunds) {
		t.Fatalf("overdraw err = %v", err)
	}
	if _, err := l.CompletePayout(ctx, "s1", "big", "bank"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.FailPayout(ctx, "s1", "big", "bank", "late"); !errors.Is(err, commerce.ErrInvalidTransition) {
		t.Fatalf("fail after complete err = %v", err)
	}
	if _, err := l.FailPayout(ctx, "s1", "small", "bank", "account closed"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.CompletePayout(ctx, "s1", "missing", "bank"); !errors.Is(err, commerce.ErrEntryNotFound) {
		t.Fatalf("unknown payout err = %v", err)
	}
	if b := balance(t, l); b.Available.Minor != 3_000_000 || b.PayoutHold.Minor != 0 || b.Total.Minor != 3_000_000 {
		t.Fatalf("balance = %+v", b)
	}
}

func TestAdjustmentRequiresReasonActorAndApproval(t *testing.T) {
	ctx := context.Background()
	l := newLedger(commerce.StorePolicy{}) // zero threshold: every adjustment needs approval
	adj := commerce.Adjustment{Store: "s1", Key: "a1", Amount: commerce.IDR(5_000), Actor: "ops"}
	if _, err := l.Adjust(ctx, adj); !errors.Is(err, commerce.ErrValidation) {
		t.Fatalf("missing reason err = %v", err)
	}
	adj.Reason = "goodwill credit"
	if _, err := l.Adjust(ctx, adj); !errors.Is(err, commerce.ErrApprovalRequired) {
		t.Fatalf("no approver err = %v", err)
	}
	l.Approve = func(context.Context, commerce.LedgerApprovalRequest) (commerce.LedgerApproval, error) {
		return commerce.LedgerApproval{Approved: true, Approver: "lead"}, nil
	}
	r, err := l.Adjust(ctx, adj)
	if err != nil || r.Entry.Approval.Approver != "lead" || r.Entry.Actor != "ops" || r.Entry.Reason == "" {
		t.Fatalf("adjust: %+v %v", r.Entry, err)
	}
	if _, err := l.Adjust(ctx, commerce.Adjustment{Store: "s1", Key: "a2", Amount: commerce.IDR(-5_001),
		Actor: "ops", Reason: "fix"}); !errors.Is(err, commerce.ErrInsufficientFunds) {
		t.Fatalf("overdrawing adjustment err = %v", err)
	}
}

func TestReversalIsACompensatingEntry(t *testing.T) {
	ctx := context.Background()
	l := newLedger(commerce.StorePolicy{})
	r := lsettle(t, l, "o1", 10_000, 100, 11, lt0)
	rev, err := l.Reverse(ctx, "s1", r.Entry.ID, "ops", "duplicate charge")
	if err != nil || rev.Entry.Reverses != r.Entry.ID || rev.Entry.OrderID != "o1" {
		t.Fatalf("reverse: %+v %v", rev, err)
	}
	if again, _ := l.Reverse(ctx, "s1", r.Entry.ID, "ops", "again"); again.Posted {
		t.Fatal("reversed twice")
	}
	es, _ := l.Store.Entries(ctx, "s1", commerce.EntryFilter{})
	if len(es) != 2 || es[0].Digest() != r.Entry.Digest() {
		t.Fatal("original entry changed")
	}
	if b := balance(t, l); b.Total.Minor != 0 {
		t.Fatalf("balance after reversal = %+v", b)
	}
	if _, err := l.Reverse(ctx, "s1", "s1/99", "ops", "x"); !errors.Is(err, commerce.ErrEntryNotFound) {
		t.Fatalf("unknown entry err = %v", err)
	}
	if _, err := l.Reverse(ctx, "s1", rev.Entry.ID, "ops", "x"); !errors.Is(err, commerce.ErrInvalidTransition) {
		t.Fatalf("reversal of reversal err = %v", err)
	}
	if _, err := l.Reverse(ctx, "s1", r.Entry.ID, "", ""); !errors.Is(err, commerce.ErrValidation) {
		t.Fatalf("reversal without reason err = %v", err)
	}
}

func TestEvidenceReference(t *testing.T) {
	l := newLedger(commerce.StorePolicy{})
	var digest string
	l.Evidence = func(_ context.Context, e commerce.JournalEntry) (string, error) {
		digest = e.Digest()
		return "audit-block-7", nil
	}
	r := lsettle(t, l, "o1", 1_000, 0, 0, lt0)
	if r.Entry.EvidenceRef != "audit-block-7" || r.Entry.Digest() != digest || len(digest) != 64 {
		t.Fatalf("evidence ref %q digest %q vs %q", r.Entry.EvidenceRef, r.Entry.Digest(), digest)
	}
}

func TestLedgerConcurrency(t *testing.T) {
	ctx := context.Background()
	l := newLedger(commerce.StorePolicy{ApprovalThreshold: commerce.IDR(1_000_000)})
	var wg sync.WaitGroup
	var mu sync.Mutex
	posted := 0
	for range 50 {
		wg.Go(func() {
			r, err := l.PostSettlement(ctx, commerce.SettlementPosting{Store: "s1", OrderID: "o1",
				Gross: commerce.IDR(100_000), At: lt0})
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			if r.Posted {
				posted++
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	if posted != 1 {
		t.Fatalf("settlement posted %d times", posted)
	}
	l.Release(ctx, "s1", "o1", "IDR")
	ok, short := 0, 0
	for i := range 40 {
		wg.Go(func() {
			_, err := l.RequestPayout(ctx, commerce.PayoutRequest{Store: "s1", PayoutID: fmt.Sprint("p", i),
				Amount: commerce.IDR(10_000), Actor: "owner"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, commerce.ErrInsufficientFunds):
				short++
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if b := balance(t, l); ok != 10 || short != 30 || b.Available.Minor != 0 || b.PayoutHold.Minor != 100_000 {
		t.Fatalf("payouts ok=%d short=%d balance %+v", ok, short, b)
	}
	// Refunds racing each other on one order never exceed the gross.
	lsettle(t, l, "o2", 50_000, 0, 0, lt0)
	refunded := 0
	for i := range 20 {
		wg.Go(func() {
			_, err := l.PostRefund(ctx, commerce.RefundPosting{Store: "s1", OrderID: "o2",
				RefundID: fmt.Sprint("r", i), Amount: commerce.IDR(5_000)})
			mu.Lock()
			if err == nil {
				refunded++
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	if b := balance(t, l); refunded != 10 || b.Pending.Minor != 0 {
		t.Fatalf("refunds ok=%d balance %+v", refunded, b)
	}
}
