package commerce

import (
	"context"
	"maps"
	"slices"
	"sync"
)

// CatalogStore is the read-mostly persistence port for products and coupons.
// Core ships MemoryCatalogStore for tests; database implementations belong in
// applications or in a narrowly scoped integration package (see #859).
type CatalogStore interface {
	// Products returns the requested products; unknown IDs are absent.
	Products(ctx context.Context, ids []string) (Catalog, error)
	// Coupons returns the coupons (with usage counts) for the given codes,
	// matched with NormalizeCouponCode; unknown codes are absent.
	Coupons(ctx context.Context, codes []string) ([]CouponState, error)
	// PutProduct validates and stores p.
	PutProduct(ctx context.Context, p Product) error
	// PutCoupon validates and stores c, keeping its usage counts.
	PutCoupon(ctx context.Context, c Coupon) error
	// RedeemCoupon atomically re-checks the total and per-customer limits and
	// counts one use. It returns a *ValidationError when a limit is reached.
	RedeemCoupon(ctx context.Context, code, customerKey string) error
	// ReleaseCoupon undoes one RedeemCoupon (for example on cancellation).
	ReleaseCoupon(ctx context.Context, code, customerKey string) error
}

// MemoryCatalogStore is a process-local CatalogStore. The zero value is ready.
type MemoryCatalogStore struct {
	mu       sync.RWMutex
	products map[string]Product
	coupons  map[string]CouponState
}

// NewMemoryCatalogStore returns an empty store.
func NewMemoryCatalogStore() *MemoryCatalogStore { return &MemoryCatalogStore{} }

// Products implements CatalogStore.
func (s *MemoryCatalogStore) Products(_ context.Context, ids []string) (Catalog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Catalog{}
	for _, id := range ids {
		if p, ok := s.products[id]; ok {
			out[id] = cloneProduct(p)
		}
	}
	return out, nil
}

// Coupons implements CatalogStore.
func (s *MemoryCatalogStore) Coupons(_ context.Context, codes []string) ([]CouponState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []CouponState
	for _, c := range codes {
		if st, ok := s.coupons[NormalizeCouponCode(c)]; ok {
			st.UsedByCustomer = maps.Clone(st.UsedByCustomer)
			out = append(out, st)
		}
	}
	return out, nil
}

// PutProduct implements CatalogStore.
func (s *MemoryCatalogStore) PutProduct(_ context.Context, p Product) error {
	if err := p.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.products == nil {
		s.products = map[string]Product{}
	}
	s.products[p.ID] = cloneProduct(p)
	return nil
}

// PutCoupon implements CatalogStore.
func (s *MemoryCatalogStore) PutCoupon(_ context.Context, c Coupon) error {
	if err := c.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.coupons == nil {
		s.coupons = map[string]CouponState{}
	}
	code := NormalizeCouponCode(c.Code)
	st := s.coupons[code]
	c.ProductIDs = slices.Clone(c.ProductIDs)
	st.Coupon = c
	s.coupons[code] = st
	return nil
}

// RedeemCoupon implements CatalogStore.
func (s *MemoryCatalogStore) RedeemCoupon(_ context.Context, code, customerKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	code = NormalizeCouponCode(code)
	st, ok := s.coupons[code]
	var f fieldErrs
	switch c := st.Coupon; {
	case !ok:
		f.add("coupon_codes", string(CouponUnknown), "no such coupon")
	case c.MaxUses > 0 && st.Used >= c.MaxUses:
		f.add("coupon_codes", string(CouponUsageLimit), "coupon usage limit reached")
	case c.MaxUsesPerCustomer > 0 && st.UsedByCustomer[customerKey] >= c.MaxUsesPerCustomer:
		f.add("coupon_codes", string(CouponCustomerLimit), "per-customer limit reached")
	}
	if err := f.err(); err != nil {
		return err
	}
	st.Used++
	if customerKey != "" {
		st.UsedByCustomer = maps.Clone(st.UsedByCustomer)
		if st.UsedByCustomer == nil {
			st.UsedByCustomer = map[string]int64{}
		}
		st.UsedByCustomer[customerKey]++
	}
	s.coupons[code] = st
	return nil
}

// ReleaseCoupon implements CatalogStore.
func (s *MemoryCatalogStore) ReleaseCoupon(_ context.Context, code, customerKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	code = NormalizeCouponCode(code)
	st, ok := s.coupons[code]
	if !ok || st.Used == 0 {
		return nil
	}
	st.Used--
	if st.UsedByCustomer[customerKey] > 0 {
		st.UsedByCustomer = maps.Clone(st.UsedByCustomer)
		st.UsedByCustomer[customerKey]--
	}
	s.coupons[code] = st
	return nil
}

// cloneProduct deep-copies the slices and maps of p so callers cannot mutate
// stored data.
func cloneProduct(p Product) Product {
	p.Variants = slices.Clone(p.Variants)
	for i := range p.Variants {
		p.Variants[i].Attributes = maps.Clone(p.Variants[i].Attributes)
	}
	p.Bumps = slices.Clone(p.Bumps)
	p.Fields = slices.Clone(p.Fields)
	for i := range p.Fields {
		p.Fields[i].Options = slices.Clone(p.Fields[i].Options)
	}
	if p.Design != nil {
		d := *p.Design
		d.SectionTitles = maps.Clone(d.SectionTitles)
		d.Benefits = slices.Clone(d.Benefits)
		p.Design = &d
	}
	if p.Success != nil {
		s := *p.Success
		p.Success = &s
	}
	return p
}
