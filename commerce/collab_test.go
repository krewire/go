package commerce_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

var orderAt = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func program() *commerce.AffiliateProgram {
	return &commerce.AffiliateProgram{Store: "s1", DefaultRateBPS: 1000, Window: 7 * 24 * time.Hour,
		ProductRates: map[string]int64{"ebook": 2000, "free": 0}, Rounding: commerce.RoundDown,
		Affiliates: []commerce.Affiliate{{ID: "ani", Code: "ANI10", CustomerKeys: []string{"ani@x.id"}},
			{ID: "budi", Code: "BUDI"}, {ID: "off", Code: "OFF", Disabled: true}}}
}

func line(pid string, unit, qty int64) commerce.PricedLine {
	return commerce.PricedLine{Kind: commerce.LineProduct, ProductID: pid, UnitPrice: commerce.IDR(unit),
		Quantity: qty, Total: commerce.IDR(unit * qty)}
}

func paidOrder(id string, discount int64, lines ...commerce.PricedLine) commerce.Order {
	var sub int64
	for _, l := range lines {
		sub += l.Total.Minor
	}
	tot := commerce.IDR(sub - discount)
	return commerce.Order{ID: id, Status: commerce.OrderPaid, CustomerKey: "buyer@x.id", CreatedAt: orderAt,
		PaidAt: orderAt, Lines: lines, Totals: commerce.OrderTotals{Subtotal: commerce.IDR(sub),
			Discount: commerce.IDR(discount), Total: tot, CustomerTotal: tot, MerchantNet: tot}}
}

func ref(code string, ago time.Duration) commerce.Referral {
	return commerce.Referral{Code: code, Source: commerce.ReferralCode, At: orderAt.Add(-ago)}
}

func newCollab(p commerce.StorePolicy) (commerce.Collab, *time.Time) {
	now := orderAt
	l := newLedger(p)
	l.Now = func() time.Time { return now }
	return commerce.Collab{Ledger: l, Commissions: &commerce.MemoryCommissionStore{},
		FinalityWindow: 3 * 24 * time.Hour, Now: func() time.Time { return now }}, &now
}

func mustSettle(t *testing.T, c commerce.Collab, s commerce.Sale) commerce.SaleOutcome {
	t.Helper()
	if s.Store == "" {
		s.Store = "s1"
	}
	out, err := c.Settle(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func promoterBal(t *testing.T, c commerce.Collab, a commerce.Account) int64 {
	t.Helper()
	st, err := c.Ledger.Statement(context.Background(), "s1", a, "IDR", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return st.Closing.Minor
}

func listing() commerce.DropfiliateListing {
	return commerce.DropfiliateListing{ID: "L1", Store: "s1", Owner: "dina", ProductID: "shirt",
		BasePrice: commerce.IDR(100_000), SellingPrice: commerce.IDR(115_000),
		OwnerCustomerKeys: []string{"dina@x.id"}}
}

var margin = commerce.MinMargin{PercentBPS: 1000, Fixed: commerce.IDR(5_000)} // example store configuration

// collabRuleTests has one case per rule of commerce.CollabRules.
var collabRuleTests = map[commerce.CollabRule]func(t *testing.T){
	commerce.RuleReferralCode: func(t *testing.T) {
		r, err := commerce.ReferralFromLink("https://shop.id/p/1?ref=ani10&x=1", "ref", orderAt)
		if err != nil || r.Code != "ani10" || r.Source != commerce.ReferralLink {
			t.Fatalf("link = %+v %v", r, err)
		}
		if _, err := commerce.ReferralFromLink("https://shop.id/p/1", "ref", orderAt); !errors.Is(err,
			commerce.ErrValidation) {
			t.Fatalf("link without code err = %v", err)
		}
		r.At = orderAt.Add(-time.Hour)
		a := program().Attribute([]commerce.Referral{r, ref("NOPE", 0)}, "buyer@x.id", orderAt)
		if !a.Attributed || a.Affiliate != "ani" || a.Referrals[1].Rule != commerce.RuleReferralCode {
			t.Fatalf("attribution = %+v", a)
		}
	},
	commerce.RuleAttributionWindow: func(t *testing.T) {
		week := 7 * 24 * time.Hour
		a := program().Attribute([]commerce.Referral{ref("BUDI", week+time.Second), ref("ANI10", -time.Second)},
			"b", orderAt)
		if a.Attributed || a.Referrals[0].Rule != commerce.RuleAttributionWindow ||
			a.Referrals[1].Rule != commerce.RuleAttributionWindow {
			t.Fatalf("outside window = %+v", a)
		}
		if a := program().Attribute([]commerce.Referral{ref("BUDI", week)}, "b", orderAt); !a.Attributed {
			t.Fatalf("referral exactly at window edge not counted: %+v", a)
		}
	},
	commerce.RuleLastClick: func(t *testing.T) {
		a := program().Attribute([]commerce.Referral{ref("ANI10", 72*time.Hour), ref("BUDI", time.Hour)}, "b", orderAt)
		if a.Affiliate != "budi" || a.Rule != commerce.RuleLastClick || a.Referrals[0].Counted != true {
			t.Fatalf("last click = %+v", a)
		}
		tie := program().Attribute([]commerce.Referral{ref("BUDI", time.Hour), ref("ANI10", time.Hour)}, "b", orderAt)
		if tie.Affiliate != "ani" {
			t.Fatalf("tie = %+v", tie)
		}
	},
	commerce.RuleSelfReferral: func(t *testing.T) {
		c, _ := newCollab(commerce.StorePolicy{})
		o := paidOrder("o1", 0, line("shirt", 100_000, 1))
		o.CustomerKey = "ani@x.id"
		out := mustSettle(t, c, commerce.Sale{Order: o, Program: program(),
			Referrals: []commerce.Referral{ref("ANI10", time.Hour)}})
		cm := out.Commissions[0]
		if cm.State != commerce.CommissionNotEarned || cm.Amount.Minor != 0 || cm.Promoter != "ani" ||
			cm.Trace.Rule != commerce.RuleSelfReferral || promoterBal(t, c, commerce.PromoterPending("ani")) != 0 {
			t.Fatalf("self-referral earned: %+v", cm)
		}
		if !strings.Contains(cm.Explain(), string(commerce.RuleSelfReferral)) {
			t.Errorf("explain = %s", cm.Explain())
		}
		a := program().Attribute([]commerce.Referral{ref("BUDI", 5*time.Hour), ref("ANI10", time.Hour)},
			"ani@x.id", orderAt)
		if a.Affiliate != "budi" {
			t.Fatalf("other affiliate should win over a self-referral: %+v", a)
		}
	},
	commerce.RuleAffiliateDisabled: func(t *testing.T) {
		a := program().Attribute([]commerce.Referral{ref("OFF", time.Hour)}, "b", orderAt)
		if a.Attributed || a.Referrals[0].Rule != commerce.RuleAffiliateDisabled {
			t.Fatalf("disabled = %+v", a)
		}
	},
	commerce.RuleNoReferral: func(t *testing.T) {
		c, _ := newCollab(commerce.StorePolicy{})
		out := mustSettle(t, c, commerce.Sale{Order: paidOrder("o1", 0, line("shirt", 1_000, 1)), Program: program(),
			Referrals: []commerce.Referral{ref("BUDI", 30*24*time.Hour)}})
		cm := out.Commissions[0]
		if cm.State != commerce.CommissionNotEarned || cm.Trace.Rule != commerce.RuleNoReferral || cm.Promoter != "budi" ||
			cm.Trace.Attribution.Referrals[0].Rule != commerce.RuleAttributionWindow {
			t.Fatalf("no referral = %+v", cm)
		}
	},
	commerce.RuleCommissionBase: func(t *testing.T) {
		o := paidOrder("o1", 10_000, line("shirt", 100_000, 1))
		o.Totals.CustomerTotal, o.Totals.MerchantNet = commerce.IDR(92_000), commerce.IDR(89_000)
		for base, want := range map[commerce.CommissionBase]int64{"": 9_000, commerce.BaseGoodsAfterDiscount: 9_000,
			commerce.BaseCustomerPaid: 9_200, commerce.BaseMerchantNet: 8_900} {
			p := program()
			p.Base = base
			calc, err := p.Commission(o)
			if err != nil || calc.Total.Minor != want {
				t.Errorf("base %q = %+v %v, want %d", base, calc.Total, err, want)
			}
		}
	},
	commerce.RuleProductRate: func(t *testing.T) {
		calc, _ := program().Commission(paidOrder("o1", 0, line("ebook", 50_000, 1), line("free", 50_000, 1),
			line("shirt", 50_000, 1)))
		if calc.Total.Minor != 10_000+0+5_000 || calc.Lines[0].RateRule != "product" || calc.Lines[2].RateRule != "default" {
			t.Fatalf("rates = %+v", calc)
		}
		c, _ := newCollab(commerce.StorePolicy{})
		out := mustSettle(t, c, commerce.Sale{Order: paidOrder("o2", 0, line("free", 5_000, 1)), Program: program(),
			Referrals: []commerce.Referral{ref("BUDI", time.Hour)}})
		if cm := out.Commissions[0]; cm.State != commerce.CommissionNotEarned || cm.Trace.Rule != commerce.RuleProductRate {
			t.Fatalf("ineligible product = %+v", cm)
		}
	},
	commerce.RuleBaseAllocation: func(t *testing.T) {
		p := program()
		p.DefaultRateBPS = 10_000
		calc, _ := p.Commission(paidOrder("o1", 2, line("a", 34, 1), line("b", 34, 1), line("c", 34, 1)))
		got := []int64{calc.Lines[0].Allocated.Minor, calc.Lines[1].Allocated.Minor, calc.Lines[2].Allocated.Minor}
		if got[0] != 34 || got[1] != 33 || got[2] != 33 || calc.Total.Minor != 100 {
			t.Fatalf("allocation = %v total %d", got, calc.Total.Minor)
		}
	},
	commerce.RuleCommissionRound: func(t *testing.T) {
		o := paidOrder("o1", 0, line("shirt", 999, 1))
		for mode, want := range map[commerce.RoundingMode]int64{commerce.RoundDown: 99, commerce.RoundHalfUp: 100,
			commerce.RoundUp: 100} {
			p := program()
			p.Rounding = mode
			if calc, _ := p.Commission(o); calc.Total.Minor != want {
				t.Errorf("%s = %d, want %d", mode, calc.Total.Minor, want)
			}
		}
		p := program()
		p.Rounding = 0
		if _, err := p.Commission(o); !errors.Is(err, commerce.ErrValidation) {
			t.Fatalf("unset rounding err = %v", err)
		}
	},
	commerce.RuleOrderSnapshot: func(t *testing.T) {
		cat := commerce.Catalog{"shirt": {ID: "shirt", Name: "Shirt", Kind: commerce.ProductDigital,
			Price: commerce.IDR(100_000)}}
		l := listing()
		priced, err := commerce.ApplyListing(cat, l)
		if err != nil {
			t.Fatal(err)
		}
		pc, err := commerce.PriceCart(commerce.Cart{Lines: []commerce.CartLine{{ProductID: "shirt", Quantity: 1}}},
			priced, nil, orderAt)
		if err != nil || pc.Lines[0].UnitPrice.Minor != 115_000 {
			t.Fatalf("priced = %+v %v", pc.Lines, err)
		}
		o := paidOrder("o1", 0, pc.Lines...)
		before, _ := program().Commission(o)
		snapshot := l
		// The store raises prices and the dropfiliate changes the listing after the order.
		cat["shirt"] = commerce.Product{ID: "shirt", Price: commerce.IDR(200_000)}
		l.BasePrice, l.SellingPrice = commerce.IDR(150_000), commerce.IDR(180_000)
		after, _ := program().Commission(o)
		m, _ := commerce.Markup(o, snapshot, "")
		if before.Total != after.Total || after.Total.Minor != 11_500 || m.Markup.Minor != 15_000 {
			t.Fatalf("commission %v → %v, markup %v", before.Total, after.Total, m.Markup)
		}
		if m2, _ := commerce.Markup(o, l, ""); m2.Earned || m2.Rule != commerce.RuleListingMismatch {
			t.Fatalf("changed listing applied to an old order: %+v", m2)
		}
	},
	commerce.RuleMinMargin: func(t *testing.T) {
		if m, _ := commerce.MinSellingPrice(commerce.IDR(100_000), margin); m.Minor != 115_000 {
			t.Fatalf("min = %v", m)
		}
		if m, _ := commerce.MinSellingPrice(commerce.IDR(100_001), margin); m.Minor != 115_002 {
			t.Fatalf("min rounds up: %v", m)
		}
		l := listing()
		if err := l.Validate(margin); err != nil {
			t.Fatalf("115,000 rejected: %v", err)
		}
		l.SellingPrice = commerce.IDR(114_999)
		err := l.Validate(margin)
		var ve *commerce.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Code != "below_min_margin" || !strings.Contains(err.Error(), "115000") {
			t.Fatalf("below margin err = %v", err)
		}
		if err := l.Validate(commerce.MinMargin{}); err != nil {
			t.Fatalf("zero margin config: %v", err)
		}
	},
	commerce.RuleMarkup: func(t *testing.T) {
		m, err := commerce.Markup(paidOrder("o1", 0, line("shirt", 115_000, 2), line("hat", 10_000, 1)), listing(), "")
		if err != nil || !m.Earned || m.Markup.Minor != 30_000 || m.Quantity != 2 {
			t.Fatalf("markup = %+v %v", m, err)
		}
	},
	commerce.RuleListingMismatch: func(t *testing.T) {
		m, _ := commerce.Markup(paidOrder("o1", 0, line("shirt", 100_000, 1)), listing(), "")
		if m.Earned || m.Rule != commerce.RuleListingMismatch {
			t.Fatalf("mismatch = %+v", m)
		}
	},
	commerce.RuleDiscountBearer: func(t *testing.T) {
		o := paidOrder("o1", 23_000, line("shirt", 115_000, 2)) // coupon of 23,000 on the listed lines
		if m, _ := commerce.Markup(o, listing(), commerce.DiscountByStore); m.Markup.Minor != 30_000 {
			t.Fatalf("store bears: %+v", m)
		}
		if m, _ := commerce.Markup(o, listing(), commerce.DiscountByDropfiliate); m.Markup.Minor != 7_000 {
			t.Fatalf("dropfiliate bears: %+v", m)
		}
		o = paidOrder("o2", 40_000, line("shirt", 115_000, 2))
		if m, _ := commerce.Markup(o, listing(), commerce.DiscountByDropfiliate); m.Markup.Minor != 0 || m.Earned {
			t.Fatalf("markup below zero: %+v", m)
		}
	},
	commerce.RuleSelfPurchase: func(t *testing.T) {
		c, _ := newCollab(commerce.StorePolicy{})
		o := paidOrder("o1", 0, line("shirt", 115_000, 1))
		o.CustomerKey = "dina@x.id"
		l := listing()
		out := mustSettle(t, c, commerce.Sale{Order: o, Listing: &l})
		if cm := out.Commissions[0]; cm.State != commerce.CommissionNotEarned || cm.Trace.Rule != commerce.RuleSelfPurchase {
			t.Fatalf("self purchase = %+v", cm)
		}
		if b := balance(t, c.Ledger); b.Pending.Minor != 115_000 {
			t.Fatalf("store should keep the markup: %+v", b)
		}
	},
	commerce.RulePendingAtSettle: func(t *testing.T) {
		c, _ := newCollab(commerce.StorePolicy{})
		l := listing()
		sale := commerce.Sale{Order: paidOrder("o1", 0, line("shirt", 115_000, 1)), Program: program(),
			Referrals: []commerce.Referral{ref("BUDI", time.Hour)}, Listing: &l}
		out := mustSettle(t, c, sale)
		if len(out.Commissions) != 2 || out.Commissions[0].State != commerce.CommissionPending ||
			out.Commissions[0].Amount.Minor != 11_500 || out.Commissions[1].Amount.Minor != 15_000 ||
			promoterBal(t, c, commerce.PromoterPending("budi")) != 11_500 ||
			promoterBal(t, c, commerce.PromoterPending("dina")) != 15_000 ||
			balance(t, c.Ledger).Pending.Minor != 115_000-11_500-15_000 {
			t.Fatalf("settle = %+v", out)
		}
		again := mustSettle(t, c, sale)
		if again.Settlement.Posted || again.Commissions[0].Events[0].EntryID != out.Settlement.Entry.ID {
			t.Fatalf("second settle = %+v", again)
		}
	},
	commerce.RuleReleaseAfterFinal: func(t *testing.T) {
		c, now := newCollab(commerce.StorePolicy{})
		mustSettle(t, c, commerce.Sale{Order: paidOrder("o1", 0, line("shirt", 100_000, 1)), Program: program(),
			Referrals: []commerce.Referral{ref("BUDI", time.Hour)}})
		*now = orderAt.Add(3*24*time.Hour - time.Second)
		if got, _ := c.Release(context.Background(), "s1", "o1"); len(got) != 0 {
			t.Fatalf("released before finality: %+v", got)
		}
		*now = orderAt.Add(3 * 24 * time.Hour)
		got, err := c.Release(context.Background(), "s1", "o1")
		if err != nil || len(got) != 1 || got[0].State != commerce.CommissionApproved ||
			promoterBal(t, c, commerce.PromoterPayable("budi")) != 10_000 ||
			promoterBal(t, c, commerce.PromoterPending("budi")) != 0 {
			t.Fatalf("release = %+v %v", got, err)
		}
	},
	commerce.RuleRefundCancels: func(t *testing.T) {
		c, _ := newCollab(commerce.StorePolicy{})
		mustSettle(t, c, commerce.Sale{Order: paidOrder("o1", 0, line("shirt", 100_000, 1)), Program: program(),
			Referrals: []commerce.Referral{ref("BUDI", time.Hour)}})
		res, err := c.Refund(context.Background(), commerce.RefundPosting{Store: "s1", OrderID: "o1", RefundID: "r1",
			Amount: commerce.IDR(100_000)})
		if err != nil || res.Entry.Amount(commerce.PromoterPending("budi"), "IDR") != -10_000 {
			t.Fatalf("refund = %+v %v", res, err)
		}
		cms, _ := c.Commissions.List(context.Background(), commerce.CommissionFilter{OrderID: "o1"})
		if cms[0].State != commerce.CommissionCancelled || promoterBal(t, c, commerce.PromoterPending("budi")) != 0 {
			t.Fatalf("after refund = %+v", cms[0])
		}
		if b := balance(t, c.Ledger); b.Total.Minor != 0 {
			t.Fatalf("store balance = %+v", b)
		}
	},
	commerce.RuleRefundClawback: func(t *testing.T) {
		c, now := newCollab(commerce.StorePolicy{AllowNegativeAvailable: true})
		mustSettle(t, c, commerce.Sale{Order: paidOrder("o1", 0, line("shirt", 100_000, 1)), Program: program(),
			Referrals: []commerce.Referral{ref("BUDI", time.Hour)}})
		*now = orderAt.Add(4 * 24 * time.Hour)
		c.Release(context.Background(), "s1", "o1")
		c.Ledger.Release(context.Background(), "s1", "o1", "IDR")
		res, err := c.Refund(context.Background(), commerce.RefundPosting{Store: "s1", OrderID: "o1", RefundID: "r1",
			Amount: commerce.IDR(100_000)})
		if err != nil || res.Entry.Amount(commerce.PromoterPayable("budi"), "IDR") != -10_000 ||
			res.Entry.Amount(commerce.AccountStoreAvailable, "IDR") != -90_000 {
			t.Fatalf("clawback entry = %+v %v", res.Entry, err)
		}
		cms, _ := c.Commissions.List(context.Background(), commerce.CommissionFilter{OrderID: "o1"})
		if cms[0].State != commerce.CommissionReversed || cms[0].Events[len(cms[0].Events)-1].Rule !=
			commerce.RuleRefundClawback {
			t.Fatalf("after clawback = %+v", cms[0])
		}
	},
	commerce.RuleProportional: func(t *testing.T) {
		c, _ := newCollab(commerce.StorePolicy{})
		mustSettle(t, c, commerce.Sale{Order: paidOrder("o1", 0, line("shirt", 99_999, 1)), Program: program(),
			Referrals: []commerce.Referral{ref("BUDI", time.Hour)}}) // commission 9,999
		var last commerce.Commission
		for i, amt := range []int64{33_333, 33_333, 33_333} {
			if _, err := c.Refund(context.Background(), commerce.RefundPosting{Store: "s1", OrderID: "o1",
				RefundID: string(rune('a' + i)), Amount: commerce.IDR(amt)}); err != nil {
				t.Fatal(err)
			}
			cms, _ := c.Commissions.List(context.Background(), commerce.CommissionFilter{OrderID: "o1"})
			last = cms[0]
			if want := []int64{3_333, 6_666, 9_999}[i]; last.Reversed.Minor != want {
				t.Fatalf("after refund %d reversed %d, want %d", i, last.Reversed.Minor, want)
			}
		}
		if last.State != commerce.CommissionCancelled || promoterBal(t, c, commerce.PromoterPending("budi")) != 0 {
			t.Fatalf("final = %+v", last)
		}
		// A replayed refund changes nothing.
		c.Refund(context.Background(), commerce.RefundPosting{Store: "s1", OrderID: "o1", RefundID: "a",
			Amount: commerce.IDR(33_333)})
		if cms, _ := c.Commissions.List(context.Background(), commerce.CommissionFilter{}); len(cms[0].Events) != len(last.Events) {
			t.Fatal("replayed refund added an event")
		}
	},
	commerce.RulePromoterPayout: func(t *testing.T) {
		c, now := newCollab(commerce.StorePolicy{ApprovalThreshold: commerce.IDR(5_000), AllowNegativeAvailable: true})
		for _, id := range []string{"o1", "o2"} {
			mustSettle(t, c, commerce.Sale{Order: paidOrder(id, 0, line("shirt", 100_000, 1)), Program: program(),
				Referrals: []commerce.Referral{ref("BUDI", time.Hour)}})
		}
		*now = orderAt.Add(4 * 24 * time.Hour)
		c.Release(context.Background(), "s1", "o1")
		pay := commerce.PromoterPayout{Store: "s1", Party: "budi", PayoutID: "pp1", Currency: "IDR", Actor: "owner"}
		if _, err := c.PayPromoter(context.Background(), pay); !errors.Is(err, commerce.ErrApprovalRequired) {
			t.Fatalf("payout above threshold without approver err = %v", err)
		}
		c.Ledger.Approve = func(context.Context, commerce.LedgerApprovalRequest) (commerce.LedgerApproval, error) {
			return commerce.LedgerApproval{Approved: true, Approver: "finance"}, nil
		}
		res, err := c.PayPromoter(context.Background(), pay)
		if err != nil || res.Entry.Approval.Approver != "finance" || promoterBal(t, c, commerce.PromoterPaid("budi")) != 10_000 {
			t.Fatalf("pay = %+v %v", res, err)
		}
		paid, _ := c.Commissions.List(context.Background(), commerce.CommissionFilter{State: commerce.CommissionPaid})
		pending, _ := c.Commissions.List(context.Background(), commerce.CommissionFilter{State: commerce.CommissionPending})
		if len(paid) != 1 || paid[0].OrderID != "o1" || len(pending) != 1 {
			t.Fatalf("paid %+v pending %+v", paid, pending)
		}
		// A refund after payout claws back into a negative payable balance.
		c.Ledger.Release(context.Background(), "s1", "o1", "IDR")
		if _, err := c.Refund(context.Background(), commerce.RefundPosting{Store: "s1", OrderID: "o1", RefundID: "r",
			Amount: commerce.IDR(100_000)}); err != nil {
			t.Fatal(err)
		}
		if got := promoterBal(t, c, commerce.PromoterPayable("budi")); got != -10_000 {
			t.Fatalf("payable after clawback = %d", got)
		}
	},
}

func TestCollabRules(t *testing.T) {
	seen := map[commerce.CollabRule]bool{}
	for _, r := range commerce.CollabRules {
		seen[r.ID] = true
		test, ok := collabRuleTests[r.ID]
		if !ok {
			t.Errorf("rule %s has no test case", r.ID)
			continue
		}
		t.Run(string(r.ID), test)
	}
	for id := range collabRuleTests {
		if !seen[id] {
			t.Errorf("test case %s has no rule in CollabRules", id)
		}
	}
}

// TestCollabRuleTableMatchesDocs keeps the documented rule table and
// CollabRules from drifting.
func TestCollabRuleTableMatchesDocs(t *testing.T) {
	b, err := os.ReadFile("../docs/modules/commerce.md")
	if err != nil {
		t.Fatal(err)
	}
	const start, end = "<!-- collab-rules:begin -->\n", "<!-- collab-rules:end -->"
	doc := string(b)
	i, j := strings.Index(doc, start), strings.Index(doc, end)
	if i < 0 || j < i {
		t.Fatal("rule table markers missing from docs/modules/commerce.md")
	}
	if got := doc[i+len(start) : j]; got != commerce.CollabRuleTable() {
		t.Fatalf("docs rule table drifted; replace it with:\n%s", commerce.CollabRuleTable())
	}
}

// TestCommissionTraceAnswersWhy checks that a commission's data answers
// "why (not)" with the referral, time and rule.
func TestCommissionTraceAnswersWhy(t *testing.T) {
	c, _ := newCollab(commerce.StorePolicy{})
	out := mustSettle(t, c, commerce.Sale{Order: paidOrder("o1", 0, line("shirt", 100_000, 1)), Program: program(),
		Referrals: []commerce.Referral{ref("ANI10", 48*time.Hour), ref("BUDI", time.Hour)}})
	cm := out.Commissions[0]
	b, _ := json.Marshal(cm)
	for _, want := range []string{`"rule":"A3-last-click"`, `"code":"BUDI"`, `"affiliate":"ani"`,
		`counted, superseded by a later referral`, `"rule":"L1-pending-at-settlement"`, `"entry_id":"s1/1"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("trace lacks %s: %s", want, b)
		}
	}
	if e := cm.Explain(); !strings.Contains(e, "BUDI") || !strings.Contains(e, "A3-last-click") {
		t.Errorf("explain = %s", e)
	}
}

func TestCollabConcurrentSettle(t *testing.T) {
	c, _ := newCollab(commerce.StorePolicy{})
	sale := commerce.Sale{Store: "s1", Order: paidOrder("o1", 0, line("shirt", 100_000, 1)), Program: program(),
		Referrals: []commerce.Referral{ref("BUDI", time.Hour)}}
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if _, err := c.Settle(context.Background(), sale); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	es, _ := c.Ledger.Store.Entries(context.Background(), "s1", commerce.EntryFilter{})
	cms, _ := c.Commissions.List(context.Background(), commerce.CommissionFilter{})
	if len(es) != 1 || len(cms) != 1 || promoterBal(t, c, commerce.PromoterPending("budi")) != 10_000 {
		t.Fatalf("entries %d commissions %d", len(es), len(cms))
	}
}
