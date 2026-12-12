package commerce_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

type policyFunc func(context.Context, commerce.SubscriptionEvent) error

func (f policyFunc) Downgrade(ctx context.Context, ev commerce.SubscriptionEvent) error {
	return f(ctx, ev)
}

func TestSubscriptionLifecycle(t *testing.T) {
	c := loadPlans(t)
	ctx := context.Background()
	clk := &fakeClock{t0}
	var got []commerce.SubscriptionEventType
	refuse := false
	l := commerce.SubscriptionLifecycle{Catalog: c, Now: clk.Now,
		Hooks: []func(context.Context, commerce.SubscriptionEvent){func(_ context.Context, ev commerce.SubscriptionEvent) {
			got = append(got, ev.Type)
		}},
		Policy: policyFunc(func(_ context.Context, ev commerce.SubscriptionEvent) error {
			if refuse {
				return errors.New("reduce your stores to 1 first")
			}
			return nil
		})}
	month := t0.AddDate(0, 1, 0)
	trial, _ := c.NewTrial("m1", t0)
	steps := []struct {
		from *commerce.Subscription
		to   *commerce.Subscription
		want commerce.SubscriptionEventType
	}{
		{nil, &trial, commerce.SubscriptionStarted},
		{&trial, sub("basic", commerce.PeriodMonthly, t0, month), commerce.SubscriptionStarted},
		{sub("basic", commerce.PeriodMonthly, t0, month), sub("basic", commerce.PeriodMonthly, month, month.AddDate(0, 1, 0)), commerce.SubscriptionRenewed},
		{sub("basic", commerce.PeriodMonthly, t0, month), sub("pro", commerce.PeriodMonthly, t0, month), commerce.SubscriptionUpgraded},
		{sub("pro", commerce.PeriodMonthly, t0, month), sub("pro", commerce.PeriodAnnual, t0, t0.AddDate(1, 0, 0)), commerce.SubscriptionUpgraded},
		{sub("pro", commerce.PeriodAnnual, t0, month), sub("pro", commerce.PeriodMonthly, t0, month), commerce.SubscriptionDowngraded},
	}
	for i, s := range steps {
		ev, err := l.Change(ctx, s.from, *s.to)
		if err != nil || ev.Type != s.want {
			t.Errorf("step %d: %s, %v; want %s", i, ev.Type, err, s.want)
		}
	}
	if !slices.Equal(got, []commerce.SubscriptionEventType{"started", "started", "renewed", "upgraded", "upgraded", "downgraded"}) {
		t.Errorf("hooks saw %v", got)
	}

	ev, err := l.Change(ctx, sub("pro", commerce.PeriodAnnual, t0, month), *sub("basic", commerce.PeriodMonthly, t0, month))
	if err != nil || ev.Type != commerce.SubscriptionDowngraded {
		t.Fatalf("downgrade: %+v %v", ev, err)
	}
	im := ev.Impact
	if !slices.Equal(im.LostFlags, []string{"custom_domain"}) || !slices.Equal(im.LostAddOns, []string{"cs_console"}) ||
		len(im.ReducedQuotas) != 2 || im.ReducedQuotas[0] != (commerce.QuotaChange{Feature: "email_quota", From: commerce.UnlimitedLimit, To: commerce.MaxLimit(400)}) {
		t.Errorf("impact = %+v", im)
	}

	refuse, got = true, nil
	if _, err := l.Change(ctx, sub("pro", commerce.PeriodMonthly, t0, month), *sub("basic", commerce.PeriodMonthly, t0, month)); err == nil || len(got) != 0 {
		t.Errorf("policy refusal: err %v, hooks %v", err, got)
	}
	if _, err := l.Change(ctx, nil, *sub("gold", commerce.PeriodMonthly, t0, month)); !errors.Is(err, commerce.ErrValidation) {
		t.Errorf("unknown plan: %v", err)
	}

	s := *sub("pro", commerce.PeriodAnnual, t0, month)
	clk.t = month.Add(-time.Nanosecond)
	if _, ok := l.Expire(ctx, s); ok {
		t.Error("not expired before End")
	}
	clk.t = month
	ev, ok := l.Expire(ctx, s)
	if !ok || ev.Type != commerce.SubscriptionEnded || !slices.Equal(ev.Impact.LostAddOns, []string{"cs_console"}) ||
		len(ev.Impact.ReducedQuotas) != 2 || ev.Impact.ReducedQuotas[1].To != (commerce.Limit{}) {
		t.Errorf("expire: %+v %v", ev, ok)
	}
	s.Status = commerce.SubscriptionExpired
	if _, ok := l.Expire(ctx, s); ok {
		t.Error("an already processed expiry is not emitted again")
	}
}
