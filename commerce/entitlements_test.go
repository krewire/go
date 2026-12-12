package commerce_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

func TestPlanGrantedAddOnStopsPurchasedStays(t *testing.T) {
	c := loadPlans(t)
	clk := &fakeClock{t0}
	e := &commerce.Entitlements{Catalog: c, Now: clk.Now}
	end := commerce.PeriodEnd(t0, commerce.PeriodAnnual)
	planOnly := e.For(commerce.MerchantAccount{Subscription: sub("pro", commerce.PeriodAnnual, t0, end)})
	buyer := e.For(commerce.MerchantAccount{Subscription: sub("pro", commerce.PeriodAnnual, t0, end),
		Purchases: []commerce.Purchase{
			{ID: "p1", AddOn: "cs_console", Status: commerce.PurchasePaid, Start: t0, End: end.AddDate(0, 3, 0)},
			{ID: "p2", AddOn: "extra_domain", Status: commerce.PurchasePaid, Start: t0},
		}})

	d := planOnly.Check("cs_console")
	if !d.Allowed || d.Reason != commerce.ReasonPlanRule || !strings.Contains(d.Rule, "annual") || !d.ExpiresAt.Equal(end) {
		t.Fatalf("plan rule grant: %+v", d)
	}
	if d := planOnly.Can("cs_console"); !d.Allowed || d.AddOn != "cs_console" || d.Reason != commerce.ReasonPlanRule {
		t.Errorf("Can via plan-granted add-on: %+v", d)
	}
	if d := buyer.Check("cs_console"); d.Reason != commerce.ReasonPurchase || d.PurchaseID != "p1" {
		t.Errorf("a purchase is reported before the plan rule: %+v", d)
	}

	clk.t = end // the plan ends
	d = planOnly.Check("cs_console")
	if d.Allowed || d.Reason != commerce.ReasonExpired || !d.ExpiredAt.Equal(end) || d.Rule == "" {
		t.Errorf("plan-granted add-on must stop with the plan: %+v", d)
	}
	if d := buyer.Check("cs_console"); !d.Allowed || d.Reason != commerce.ReasonPurchase {
		t.Errorf("purchased add-on stays after the plan ends: %+v", d)
	}
	if d := buyer.Can("custom_domain"); !d.Allowed || d.Reason != commerce.ReasonPurchase || d.PurchaseID != "p2" || !d.ExpiresAt.IsZero() {
		t.Errorf("once purchase keeps its flag after the plan ends: %+v", d)
	}
	if d := planOnly.Can("custom_domain"); d.Allowed || d.Reason != commerce.ReasonExpired {
		t.Errorf("plan flag after expiry: %+v", d)
	}

	clk.t = end.AddDate(0, 3, 0) // the per-period purchase ends too
	if d := buyer.Check("cs_console"); d.Allowed || d.Reason != commerce.ReasonExpired || d.PurchaseID != "p1" {
		t.Errorf("lapsed purchase: %+v", d)
	}
	if d := buyer.Check("extra_domain"); !d.Allowed {
		t.Errorf("once purchase never lapses: %+v", d)
	}
}

func TestAddOnRulesAndPurchaseStates(t *testing.T) {
	c := loadPlans(t)
	e := &commerce.Entitlements{Catalog: c, Now: func() time.Time { return t0 }}
	monthly := e.For(commerce.MerchantAccount{Subscription: sub("pro", commerce.PeriodMonthly, t0, t0.AddDate(0, 1, 0)),
		Purchases: []commerce.Purchase{
			{ID: "r", AddOn: "cs_console", Status: commerce.PurchaseRefunded, Start: t0, End: t0.AddDate(1, 0, 0)},
			{ID: "w", AddOn: "cs_console", Status: commerce.PurchasePending, Start: t0, End: t0.AddDate(1, 0, 0)},
			{ID: "n", AddOn: "cs_console", Status: commerce.PurchasePaid, Start: t0}, // per-period without End
		}})
	d := monthly.Check("cs_console")
	if d.Allowed || d.Reason != commerce.ReasonNotPurchased {
		t.Fatalf("monthly pro has no console; refunded, pending and endless per-period purchases grant nothing: %+v", d)
	}
	want := []commerce.Suggestion{{Kind: "plan", Code: "pro", Periods: []commerce.BillingPeriod{commerce.PeriodAnnual}},
		{Kind: "add_on", Code: "cs_console"}}
	if b, w := mustJSON(d.Suggestions), mustJSON(want); b != w {
		t.Errorf("suggestions = %s, want %s", b, w)
	}
	if d := monthly.Check("nope"); d.Reason != commerce.ReasonUnknown {
		t.Errorf("unknown add-on: %+v", d)
	}
	basic := e.For(commerce.MerchantAccount{Subscription: sub("basic", commerce.PeriodMonthly, t0, t0.AddDate(0, 1, 0))})
	d = basic.Can("custom_domain")
	if d.Reason != commerce.ReasonNotInPlan || len(d.Suggestions) != 2 || d.Suggestions[0].Code != "pro" || d.Suggestions[1].Code != "extra_domain" {
		t.Errorf("basic custom_domain: %+v", d)
	}
}

// TestDecisionExplainsItself is the AI-native criterion: a support agent can
// answer "why can't I use X?" from the decision alone.
func TestDecisionExplainsItself(t *testing.T) {
	c := loadPlans(t)
	e := &commerce.Entitlements{Catalog: c, Now: func() time.Time { return t0 }}
	m := e.For(commerce.MerchantAccount{Subscription: sub("basic", commerce.PeriodMonthly, t0, t0.AddDate(0, 1, 0))})
	got := m.Can("custom_domain").Explain()
	for _, s := range []string{"custom_domain", "denied", "plan basic (monthly)", "not included", "plan pro", "add-on extra_domain"} {
		if !strings.Contains(got, s) {
			t.Errorf("explanation %q lacks %q", got, s)
		}
	}
	q := m.Usage("email_quota", 400)
	for _, s := range []string{"400 used of 400", "quota exceeded", "plan pro", "2026-12-11T10:00:00Z"} {
		if !strings.Contains(q.Explain(), s) {
			t.Errorf("quota explanation %q lacks %q", q.Explain(), s)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(mustJSON(m.Check("cs_console"))), &fields); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"allowed", "reason", "add_on", "plan", "period", "at", "suggestions"} {
		if _, ok := fields[k]; !ok {
			t.Errorf("decision JSON lacks %q: %v", k, fields)
		}
	}
	pro := e.For(commerce.MerchantAccount{Subscription: sub("pro", commerce.PeriodAnnual, t0, t0.AddDate(1, 0, 0))})
	if s := pro.Check("cs_console").Explain(); !strings.Contains(s, "plan pro [annual] includes add-on cs_console") || !strings.Contains(s, "until 2027-12-11") {
		t.Errorf("plan rule explanation: %q", s)
	}
}

func TestQuotaLimitsAndReservations(t *testing.T) {
	c := loadPlans(t)
	clk := &fakeClock{t0}
	store := &commerce.MemoryQuotaStore{}
	e := &commerce.Entitlements{Catalog: c, Quotas: store, Now: clk.Now}
	ctx := context.Background()
	basic := e.For(commerce.MerchantAccount{MerchantID: "m1", Subscription: sub("basic", commerce.PeriodMonthly, t0, t0.AddDate(1, 0, 0))})

	if q := basic.Usage("email_quota", 399); !q.Allowed || q.Remaining != commerce.MaxLimit(1) || q.Limit != commerce.MaxLimit(400) {
		t.Errorf("399 of 400: %+v", q)
	}
	if q := basic.Usage("email_quota", 400); q.Allowed || q.Reason != commerce.ReasonQuotaExceeded || q.Remaining != commerce.MaxLimit(0) {
		t.Errorf("400 of 400: %+v", q)
	}
	r, q, err := basic.Reserve(ctx, "email_quota", 400)
	if err != nil || q.Used != 400 || q.Remaining.Max != 0 {
		t.Fatalf("reserve 400: %+v %v", q, err)
	}
	_, q, err = basic.Reserve(ctx, "email_quota", 1)
	if !errors.Is(err, commerce.ErrQuotaExceeded) || !errors.Is(err, commerce.ErrNotEntitled) || q.Used != 400 {
		t.Fatalf("401st email: %+v %v", q, err)
	}
	if err := store.Release(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Release(ctx, r.ID); err != nil {
		t.Errorf("release is idempotent: %v", err)
	}
	if store.Commit(ctx, r.ID) == nil || store.Commit(ctx, "nope") == nil {
		t.Error("commit after release or of an unknown reservation must fail")
	}
	r, _, err = basic.Reserve(ctx, "email_quota", 400)
	if err != nil || store.Commit(ctx, r.ID) != nil {
		t.Fatalf("reserve after release: %v", err)
	}
	if q, _ := basic.Quota(ctx, "email_quota"); q.Used != 400 || q.Allowed {
		t.Errorf("quota after commit: %+v", q)
	}

	clk.t = t0.AddDate(0, 1, 0) // the next monthly window starts on the anchor day
	if q, _ := basic.Quota(ctx, "email_quota"); q.Used != 0 || !q.Allowed || !q.WindowStart.Equal(clk.t) {
		t.Errorf("new month resets: %+v", q)
	}
	clk.t = t0.AddDate(0, 1, 0).Add(-time.Nanosecond)
	if q, _ := basic.Quota(ctx, "email_quota"); q.Used != 400 || !q.WindowStart.Equal(t0) {
		t.Errorf("last instant of the first window: %+v", q)
	}

	pro := e.For(commerce.MerchantAccount{MerchantID: "m2", Subscription: sub("pro", commerce.PeriodMonthly, t0, t0.AddDate(1, 0, 0))})
	if _, q, err := pro.Reserve(ctx, "email_quota", 1_000_000); err != nil || !q.Limit.Unlimited || !q.Remaining.Unlimited {
		t.Errorf("unlimited: %+v %v", q, err)
	}
	expired := e.For(commerce.MerchantAccount{MerchantID: "m3", Subscription: sub("pro", commerce.PeriodMonthly, t0.AddDate(-1, 0, 0), t0)})
	if _, q, err := expired.Reserve(ctx, "stores", 1); !errors.Is(err, commerce.ErrNotEntitled) || errors.Is(err, commerce.ErrQuotaExceeded) || q.Reason != commerce.ReasonExpired {
		t.Errorf("expired reserve: %+v %v", q, err)
	}
}

func TestQuotaReservationsAreAtomic(t *testing.T) {
	c := loadPlans(t)
	e := &commerce.Entitlements{Catalog: c, Quotas: &commerce.MemoryQuotaStore{}, Now: func() time.Time { return t0 }}
	m := e.For(commerce.MerchantAccount{MerchantID: "m1", Subscription: sub("basic", commerce.PeriodMonthly, t0, t0.AddDate(0, 1, 0))})
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 100 {
		wg.Go(func() {
			if _, _, err := m.Reserve(context.Background(), "email_quota", 10); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if ok != 40 {
		t.Errorf("%d reservations of 10 fit a limit of 400, want 40", ok)
	}
}

func TestMonthlyWindowsClampToMonthEnd(t *testing.T) {
	c := loadPlans(t)
	anchor := time.Date(2027, 1, 31, 10, 0, 0, 0, time.UTC)
	clk := &fakeClock{}
	e := &commerce.Entitlements{Catalog: c, Now: clk.Now}
	m := e.For(commerce.MerchantAccount{Subscription: sub("basic", commerce.PeriodAnnual, anchor, commerce.PeriodEnd(anchor, commerce.PeriodAnnual))})
	cases := []struct{ now, start, end time.Time }{
		{anchor, anchor, time.Date(2027, 2, 28, 10, 0, 0, 0, time.UTC)},
		{time.Date(2027, 2, 28, 9, 59, 59, 0, time.UTC), anchor, time.Date(2027, 2, 28, 10, 0, 0, 0, time.UTC)},
		{time.Date(2027, 2, 28, 10, 0, 0, 0, time.UTC), time.Date(2027, 2, 28, 10, 0, 0, 0, time.UTC), time.Date(2027, 3, 31, 10, 0, 0, 0, time.UTC)},
		{time.Date(2027, 4, 30, 12, 0, 0, 0, time.UTC), time.Date(2027, 4, 30, 10, 0, 0, 0, time.UTC), time.Date(2027, 5, 31, 10, 0, 0, 0, time.UTC)},
		{time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 4, 30, 10, 0, 0, 0, time.UTC), time.Date(2027, 5, 31, 10, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		clk.t = tc.now
		q := m.Usage("email_quota", 0)
		if !q.WindowStart.Equal(tc.start) || !q.WindowEnd.Equal(tc.end) {
			t.Errorf("at %s: window [%s, %s), want [%s, %s)", tc.now, q.WindowStart, q.WindowEnd, tc.start, tc.end)
		}
	}
	for _, tc := range []struct {
		start time.Time
		p     commerce.BillingPeriod
		want  time.Time
	}{
		{time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), commerce.PeriodMonthly, time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC)},
		{time.Date(2028, 1, 31, 0, 0, 0, 0, time.UTC), commerce.PeriodMonthly, time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)},
		{time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC), commerce.PeriodAnnual, time.Date(2029, 2, 28, 0, 0, 0, 0, time.UTC)},
		{time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), commerce.PeriodMonthly, time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)},
	} {
		if got := commerce.PeriodEnd(tc.start, tc.p); !got.Equal(tc.want) {
			t.Errorf("PeriodEnd(%s, %s) = %s, want %s", tc.start, tc.p, got, tc.want)
		}
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
