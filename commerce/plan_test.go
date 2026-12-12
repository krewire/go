package commerce_test

import (
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/model"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

func loadPlans(t *testing.T) *commerce.PlanCatalog {
	t.Helper()
	f, err := os.Open("testdata/plans.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c, err := commerce.LoadPlanCatalog(f)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func sub(plan string, period commerce.BillingPeriod, start, end time.Time) *commerce.Subscription {
	return &commerce.Subscription{MerchantID: "m1", Plan: plan, Period: period, Start: start, End: end,
		Status: commerce.SubscriptionActive}
}

func TestLoadPlanCatalog(t *testing.T) {
	c := loadPlans(t)
	basic, _ := c.Plan("basic")
	pro, _ := c.Plan("pro")
	if basic.Quotas["email_quota"] != commerce.MaxLimit(400) {
		t.Errorf("basic email quota = %v, want 400", basic.Quotas["email_quota"])
	}
	if got := pro.Quotas["email_quota"]; !got.Unlimited || got.Max != 0 || got != commerce.UnlimitedLimit {
		t.Errorf("pro email quota = %#v, want explicit unlimited", got)
	}
	b, _ := json.Marshal(pro.Quotas)
	if string(b) != `{"email_quota":"unlimited","stores":5}` {
		t.Errorf("limit JSON = %s", b)
	}
	bad := map[string]string{
		"price":         `{"features":[],"plans":[{"code":"basic","rank":1,"periods":["monthly"],"price":99000}]}`,
		"unknown flag":  `{"features":[],"plans":[{"code":"basic","rank":1,"periods":["monthly"],"flags":["x"]}]}`,
		"negative":      `{"features":[{"key":"q","kind":"quota","reset":"never"}],"plans":[{"code":"b","rank":1,"periods":["monthly"],"quotas":{"q":-1}}]}`,
		"magic":         `{"features":[{"key":"q","kind":"quota","reset":"never"}],"plans":[{"code":"b","rank":1,"periods":["monthly"],"quotas":{"q":"infinite"}}]}`,
		"no period":     `{"features":[],"plans":[{"code":"b","rank":1,"periods":[]}]}`,
		"bad period":    `{"features":[],"plans":[{"code":"b","rank":1,"periods":["weekly"]}]}`,
		"trial no plan": `{"features":[],"plans":[{"code":"b","rank":1,"periods":["monthly"]}],"trial_days":7}`,
		"unknown addon": `{"features":[],"plans":[{"code":"b","rank":1,"periods":["monthly"],"includes":[{"add_on":"x"}]}]}`,
		"quota reset":   `{"features":[{"key":"q","kind":"quota"}],"plans":[]}`,
	}
	for name, js := range bad {
		if _, err := commerce.LoadPlanCatalog(strings.NewReader(js)); !errors.Is(err, commerce.ErrValidation) {
			t.Errorf("%s: err = %v, want validation error", name, err)
		}
	}
}

// TestPlansCarryNoPricesOrTier keeps prices and model.Tier out of merchant
// plans: no Amount, model.Tier or *Price* field anywhere in their types, and
// no import of model in their files.
func TestPlansCarryNoPricesOrTier(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(rt reflect.Type, path string)
	walk = func(rt reflect.Type, path string) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Map {
			rt = rt.Elem()
		}
		if rt == reflect.TypeOf(commerce.Amount{}) || rt == reflect.TypeOf(model.Tier("")) {
			t.Errorf("%s has type %s", path, rt)
		}
		if rt.Kind() != reflect.Struct || seen[rt] || rt.PkgPath() != "github.com/krewire/krewire/commerce" {
			return
		}
		seen[rt] = true
		for i := range rt.NumField() {
			f := rt.Field(i)
			if strings.Contains(strings.ToLower(f.Name), "price") {
				t.Errorf("%s.%s: prices do not belong in core plans", path, f.Name)
			}
			walk(f.Type, path+"."+f.Name)
		}
	}
	for _, v := range []any{commerce.PlanCatalog{}, commerce.MerchantAccount{}, commerce.QuotaDecision{},
		commerce.SubscriptionEvent{}, commerce.Reservation{}} {
		walk(reflect.TypeOf(v), reflect.TypeOf(v).Name())
	}
	for _, file := range []string{"plan.go", "subscription.go", "entitlements.go", "quota.go", "plan_lifecycle.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if strings.Contains(imp.Path.Value, "krewire/krewire/model") {
				t.Errorf("%s imports model: merchant plans must not use model.Tier", file)
			}
		}
	}
}

func TestTrialCannotPublish(t *testing.T) {
	c := loadPlans(t)
	clk := &fakeClock{t0}
	e := &commerce.Entitlements{Catalog: c, Now: clk.Now}
	trial, err := c.NewTrial("m1", t0)
	if err != nil || !trial.End.Equal(t0.AddDate(0, 0, 7)) || trial.Validate(c) != nil {
		t.Fatalf("trial = %+v, %v", trial, err)
	}
	m := e.For(commerce.MerchantAccount{MerchantID: "m1", Subscription: &trial})
	d, err := m.CanPublish()
	if !errors.Is(err, commerce.ErrTrialCannotPublish) || !errors.Is(err, commerce.ErrNotEntitled) ||
		commerce.HTTPStatus(err) != 403 || d.Allowed || d.Reason != commerce.ReasonTrial {
		t.Fatalf("publish on trial: %+v, %v", d, err)
	}
	if !strings.Contains(err.Error(), "trial") || len(d.Suggestions) == 0 {
		t.Errorf("trial denial must explain and suggest: %v %+v", err, d.Suggestions)
	}
	if d := m.Can("custom_domain"); !d.Allowed || d.Reason != commerce.ReasonPlan || !d.Trial {
		t.Errorf("a trial uses the trial plan's features: %+v", d)
	}
	if d := m.Check("cs_console"); d.Allowed {
		t.Errorf("plan rules do not apply during a trial: %+v", d)
	}
	clk.t = trial.End.Add(-time.Nanosecond)
	if d := m.Can("custom_domain"); !d.Allowed {
		t.Errorf("last instant of the trial: %+v", d)
	}
	clk.t = trial.End
	if d := m.Can("custom_domain"); d.Allowed || d.Reason != commerce.ReasonExpired {
		t.Errorf("trial end is exclusive: %+v", d)
	}
	paid := e.For(commerce.MerchantAccount{Subscription: sub("basic", commerce.PeriodMonthly, t0, t0.AddDate(0, 1, 0))})
	if d, err := paid.CanPublish(); err != nil || !d.Allowed {
		t.Errorf("paid plan publishes: %+v %v", d, err)
	}
}

func TestStoredProLabelAfterExpiryIsDenied(t *testing.T) {
	c := loadPlans(t)
	clk := &fakeClock{t0}
	e := &commerce.Entitlements{Catalog: c, Now: clk.Now}
	s := sub("pro", commerce.PeriodMonthly, t0.AddDate(0, -1, 0), t0) // label "pro", status active, ended at t0
	m := e.For(commerce.MerchantAccount{Subscription: s})
	d := m.Can("custom_domain")
	if d.Allowed || d.Reason != commerce.ReasonExpired || !d.ExpiredAt.Equal(t0) || d.Plan != "pro" {
		t.Fatalf("expired pro label: %+v", d)
	}
	if _, err := m.CanPublish(); !errors.Is(err, commerce.ErrNotEntitled) || errors.Is(err, commerce.ErrTrialCannotPublish) {
		t.Errorf("expired plan publish err = %v", err)
	}
	if q := m.Usage("stores", 0); q.Allowed || q.Reason != commerce.ReasonExpired || q.Limit != (commerce.Limit{}) {
		t.Errorf("expired quota: %+v", q)
	}
	clk.t = t0.Add(-time.Nanosecond)
	if d := m.Can("custom_domain"); !d.Allowed || !d.ExpiresAt.Equal(t0) {
		t.Errorf("just before end: %+v", d)
	}
	clk.t = s.Start.Add(-time.Nanosecond)
	if d := m.Can("custom_domain"); d.Allowed || d.Reason != commerce.ReasonNotStarted {
		t.Errorf("before start: %+v", d)
	}
	s.Status = commerce.SubscriptionSuspended
	clk.t = s.Start
	if d := m.Can("custom_domain"); d.Allowed || d.Reason != commerce.ReasonSuspended {
		t.Errorf("suspended: %+v", d)
	}
	if d := e.For(commerce.MerchantAccount{}).Can("custom_domain"); d.Reason != commerce.ReasonNoSubscription {
		t.Errorf("no subscription: %+v", d)
	}
	if d := m.Can("teleport"); d.Reason != commerce.ReasonUnknown || d.Allowed {
		t.Errorf("unknown feature: %+v", d)
	}
}
