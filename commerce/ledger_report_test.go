package commerce_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

// TestLedgerProperties runs random postings and checks after each step that
// every currency sums to zero across all accounts, that every account's
// balance (statement closing) equals the sum of its entries, and that the
// finance identity Net = Δstore + Payouts holds.
func TestLedgerProperties(t *testing.T) {
	ctx := context.Background()
	for seed := range uint64(20) {
		rng := rand.New(rand.NewPCG(seed, 840))
		l := newLedger(commerce.StorePolicy{AllowNegativeAvailable: seed%2 == 0, ApprovalThreshold: commerce.IDR(1 << 40)})
		at := lt0
		var orders, payouts, entries []string
		for step := range 200 {
			at = at.Add(time.Duration(rng.IntN(36)) * time.Hour)
			var err error
			switch op := rng.IntN(8); {
			case op <= 1 || len(orders) == 0:
				id := fmt.Sprint("o", step)
				gross := 1 + rng.Int64N(1_000_000)
				fee := rng.Int64N(gross/10 + 1)
				_, err = l.PostSettlement(ctx, commerce.SettlementPosting{Store: "s1", OrderID: id, At: at,
					Gross: commerce.IDR(gross), Fee: commerce.IDR(fee), FeeVAT: commerce.IDR(fee * 11 / 100),
					Promoters: []commerce.PartyAmount{{Party: "aff", Amount: commerce.IDR(gross / 20)}}})
				orders = append(orders, id)
			case op == 2:
				_, err = l.Release(ctx, "s1", orders[rng.IntN(len(orders))], "IDR")
			case op == 3:
				_, err = l.PostRefund(ctx, commerce.RefundPosting{Store: "s1", OrderID: orders[rng.IntN(len(orders))],
					RefundID: fmt.Sprint("r", step), Amount: commerce.IDR(1 + rng.Int64N(200_000)), At: at})
			case op == 4:
				id := fmt.Sprint("p", step)
				_, err = l.RequestPayout(ctx, commerce.PayoutRequest{Store: "s1", PayoutID: id, Actor: "o",
					Amount: commerce.IDR(1 + rng.Int64N(300_000))})
				payouts = append(payouts, id)
			case op == 5 && len(payouts) > 0:
				id := payouts[rng.IntN(len(payouts))]
				if rng.IntN(2) == 0 {
					_, err = l.CompletePayout(ctx, "s1", id, "bank")
				} else {
					_, err = l.FailPayout(ctx, "s1", id, "bank", "x")
				}
			case op == 6:
				_, err = l.Adjust(ctx, commerce.Adjustment{Store: "s1", Key: fmt.Sprint("a", step), Actor: "ops",
					Reason: "fix", Amount: commerce.IDR(rng.Int64N(20_000) - 10_000 + 1)})
			case len(entries) > 0:
				_, err = l.Reverse(ctx, "s1", entries[rng.IntN(len(entries))], "ops", "test")
			}
			var le *commerce.LedgerError
			if err != nil && !errors.As(err, &le) {
				t.Fatalf("seed %d step %d: untyped error %v", seed, step, err)
			}
			es, _ := l.Store.Entries(ctx, "s1", commerce.EntryFilter{})
			entries = entries[:0]
			sums := map[commerce.Account]int64{}
			var total int64
			for _, e := range es {
				entries = append(entries, e.ID)
				if e.Debits("IDR") != e.Credits("IDR") {
					t.Fatalf("seed %d: entry %s unbalanced", seed, e.ID)
				}
				for _, p := range e.Postings {
					sums[p.Account] += p.Amount.Minor
					total += p.Amount.Minor
				}
			}
			if total != 0 {
				t.Fatalf("seed %d step %d: postings sum to %d", seed, step, total)
			}
			if step%25 != 24 {
				continue
			}
			for a, want := range sums {
				st, _ := l.Statement(ctx, "s1", a, "IDR", time.Time{}, time.Time{})
				if st.Closing.Minor != want {
					t.Fatalf("seed %d: %s statement %d != sum %d", seed, a, st.Closing.Minor, want)
				}
			}
			b := balance(t, l)
			if b.Pending.Minor != sums[commerce.AccountStorePending] || b.Available.Minor !=
				sums[commerce.AccountStoreAvailable] || b.PayoutHold.Minor != sums[commerce.AccountStorePayoutHold] {
				t.Fatalf("seed %d: balance %+v != sums %v", seed, b, sums)
			}
			if seed%2 == 1 && b.Available.Minor < 0 || b.Pending.Minor < 0 {
				t.Fatalf("seed %d: overdrawn %+v", seed, b)
			}
			fs, err := l.Finance(ctx, "s1", "IDR", commerce.PeriodMonth, nil, lt0, at.Add(time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			var net, payout int64
			for _, bk := range fs.Buckets {
				net += bk.Net
				payout += bk.Payouts
			}
			if net != b.Total.Minor+payout {
				t.Fatalf("seed %d: net %d != store %d + payouts %d", seed, net, b.Total.Minor, payout)
			}
		}
	}
}

func TestFinanceBucketsAcrossTimeZones(t *testing.T) {
	ctx := context.Background()
	jkt, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Skip("no tzdata:", err)
	}
	l := newLedger(commerce.StorePolicy{})
	// 16:30Z is 23:30 WIB on 1 Dec; 17:30Z is 00:30 WIB on 2 Dec. The first
	// entry is 00:30 WIB on 1 Dec but still 30 Nov in UTC.
	times := []time.Time{time.Date(2026, 11, 30, 17, 30, 0, 0, time.UTC),
		time.Date(2026, 12, 1, 16, 30, 0, 0, time.UTC), time.Date(2026, 12, 1, 17, 30, 0, 0, time.UTC)}
	for i, at := range times {
		lsettle(t, l, fmt.Sprint("o", i), int64(10_000*(i+1)), int64(100*(i+1)), int64(11*(i+1)), at)
	}
	from, to := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		loc   *time.Location
		p     commerce.Period
		gross map[string]int64
	}{
		{time.UTC, commerce.PeriodDay, map[string]int64{"2026-11-30": 10_000, "2026-12-01": 50_000}},
		{jkt, commerce.PeriodDay, map[string]int64{"2026-12-01": 30_000, "2026-12-02": 30_000}},
		{time.UTC, commerce.PeriodMonth, map[string]int64{"2026-11-01": 10_000, "2026-12-01": 50_000}},
		{jkt, commerce.PeriodMonth, map[string]int64{"2026-12-01": 60_000}},
		{jkt, commerce.PeriodWeek, map[string]int64{"2026-11-30": 60_000}},
	} {
		fs, err := l.Finance(ctx, "s1", "IDR", c.p, c.loc, from, to)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range fs.Buckets {
			key := b.Start.Format("2006-01-02")
			if b.Gross != c.gross[key] {
				t.Errorf("%s %s %s gross = %d, want %d", c.loc, c.p, key, b.Gross, c.gross[key])
			}
			// Independently: the bucket equals the sum of the entries in [Start, End).
			es, _ := l.Store.Entries(ctx, "s1", commerce.EntryFilter{From: b.Start, To: b.End})
			var gross, fee, vat int64
			for _, e := range es {
				gross -= e.Amount(commerce.AccountGatewayClearing, "IDR")
				fee += e.Amount(commerce.AccountGatewayFees, "IDR")
				vat += e.Amount(commerce.AccountGatewayFeeVAT, "IDR")
			}
			if b.Gross != gross || b.Fees != fee || b.FeeVAT != vat || len(b.EntryIDs) != len(es) ||
				b.Net != gross-fee-vat {
				t.Errorf("%s %s %s bucket %+v != entries (%d,%d,%d)", c.loc, c.p, key, b, gross, fee, vat)
			}
			if b.Start.Location() != c.loc {
				t.Errorf("bucket start not in %s", c.loc)
			}
		}
	}
	if _, err := l.Finance(ctx, "s1", "IDR", "year", nil, from, to); !errors.Is(err, commerce.ErrValidation) {
		t.Errorf("bad period err = %v", err)
	}
}

func TestStatementAndReconcileReferenceEntries(t *testing.T) {
	ctx := context.Background()
	l := newLedger(commerce.StorePolicy{})
	a := lsettle(t, l, "o1", 100_000, 2_000, 220, lt0)
	b := lsettle(t, l, "o2", 50_000, 1_000, 110, lt0.Add(48*time.Hour))
	lsettle(t, l, "o3", 10_000, 0, 0, lt0.Add(72*time.Hour))
	st, err := l.Statement(ctx, "s1", commerce.AccountStorePending, "IDR", lt0.Add(time.Hour), lt0.Add(60*time.Hour))
	if err != nil || st.Opening.Minor != 97_780 || st.Closing.Minor != 97_780+48_890 || len(st.Lines) != 1 ||
		st.Lines[0].EntryID != b.Entry.ID || st.Lines[0].Balance.Minor != st.Closing.Minor {
		t.Fatalf("statement = %+v %v", st, err)
	}
	issues, err := l.Reconcile(ctx, "s1", "IDR", lt0, lt0.Add(60*time.Hour), []commerce.ProviderSettlementLine{
		{OrderID: "o1", Gross: commerce.IDR(100_000), Fee: commerce.IDR(2_000), FeeVAT: commerce.IDR(220)},
		{OrderID: "o2", Gross: commerce.IDR(50_000), Fee: commerce.IDR(1_100), FeeVAT: commerce.IDR(110)},
		{OrderID: "o4", Gross: commerce.IDR(7_000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 2 || issues[0].Code != "amount_mismatch" || issues[0].Field != "fee" ||
		issues[0].EntryIDs[0] != b.Entry.ID || issues[1].Code != "missing_in_ledger" || issues[1].OrderID != "o4" {
		t.Fatalf("issues = %v", issues)
	}
	issues, _ = l.Reconcile(ctx, "s1", "IDR", lt0, lt0.Add(60*time.Hour), nil)
	if len(issues) != 2 || issues[0].Code != "missing_in_report" || issues[0].EntryIDs[0] != a.Entry.ID {
		t.Fatalf("missing_in_report issues = %v", issues)
	}
}
