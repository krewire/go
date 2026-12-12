package commercetest

import (
	"context"
	"slices"
	"sync"

	"github.com/krewire/krewire/commerce"
)

// ShippingProvider is a programmable, in-memory commerce.RateProvider: no
// network, no tariffs of its own. It returns Table (filtered by the request's
// couriers) or the result of Quote, fails with Err, or blocks until the
// context ends when Hang is set. Every request is recorded.
type ShippingProvider struct {
	ProviderName string
	Table        []commerce.Rate
	Quote        func(commerce.RateRequest) ([]commerce.Rate, error)
	Err          error
	Hang         bool

	mu       sync.Mutex
	requests []commerce.RateRequest
}

// NewShippingProvider returns a fake named name that quotes rates.
func NewShippingProvider(name string, rates ...commerce.Rate) *ShippingProvider {
	return &ShippingProvider{ProviderName: name, Table: rates}
}

// Name returns ProviderName.
func (p *ShippingProvider) Name() string { return p.ProviderName }

// Rates implements commerce.RateProvider.
func (p *ShippingProvider) Rates(ctx context.Context, req commerce.RateRequest) ([]commerce.Rate, error) {
	p.mu.Lock()
	p.requests = append(p.requests, req)
	hang, perr, quote := p.Hang, p.Err, p.Quote
	rates := slices.Clone(p.Table)
	p.mu.Unlock()
	if hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if perr != nil {
		return nil, perr
	}
	if quote != nil {
		return quote(req)
	}
	var out []commerce.Rate
	for _, r := range rates {
		if len(req.Couriers) == 0 || slices.Contains(req.Couriers, r.Courier) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Requests returns the requests received so far.
func (p *ShippingProvider) Requests() []commerce.RateRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.requests)
}
