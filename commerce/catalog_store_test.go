package commerce_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/krewire/krewire/commerce"
)

func TestMemoryCatalogStore(t *testing.T) {
	ctx := context.Background()
	s := commerce.NewMemoryCatalogStore()
	bad := physical()
	bad.WeightGrams = 0
	if err := s.PutProduct(ctx, bad); !errors.Is(err, commerce.ErrValidation) {
		t.Fatalf("PutProduct must validate: %v", err)
	}
	p := physical()
	p.Variants = []commerce.Variant{{ID: "m", Name: "M", Attributes: map[string]string{"size": "M"}}}
	if err := s.PutProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Products(ctx, []string{"kaos", "missing"})
	got["kaos"].Variants[0].Attributes["size"] = "mutated"
	again, _ := s.Products(ctx, []string{"kaos"})
	if len(got) != 1 || again["kaos"].Variants[0].Attributes["size"] != "M" {
		t.Error("store must return copies")
	}

	if err := s.PutCoupon(ctx, commerce.Coupon{Code: "limit", Kind: commerce.CouponPercent, PercentBPS: 500,
		MaxUses: 10, MaxUsesPerCustomer: 3}); err != nil {
		t.Fatal(err)
	}
	var ok atomic.Int64
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if s.RedeemCoupon(ctx, "LIMIT", []string{"a", "b", "c", "d", "e"}[i%5]) == nil {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	st, _ := s.Coupons(ctx, []string{"Limit"})
	if ok.Load() != 10 || st[0].Used != 10 {
		t.Errorf("redeemed %d, used %d; want 10", ok.Load(), st[0].Used)
	}
	if err := s.RedeemCoupon(ctx, "limit", "z"); !errors.Is(err, commerce.ErrValidation) {
		t.Errorf("limit reached: %v", err)
	}
	_ = s.ReleaseCoupon(ctx, "limit", "a")
	if err := s.RedeemCoupon(ctx, "limit", "z"); err != nil {
		t.Errorf("after release: %v", err)
	}
}
