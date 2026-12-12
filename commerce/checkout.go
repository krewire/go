package commerce

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/krewire/krewire/errs"
)

// Checkout turns a cart into an order and a payment. Prices, fees and the
// charged total are always computed on the server.
type Checkout struct {
	Catalog  CatalogStore
	Orders   OrderStore
	Provider Provider
	// Fees maps a payment channel to its fee schedule.
	Fees FeeTable
	// StoreFeeBearer is the store default for BearerSelection.StoreDefault.
	StoreFeeBearer FeeBearer
	// InvoiceIDs issues gateway invoice IDs; nil uses the order ID.
	InvoiceIDs *InvoiceIDMapper
	StoreName  string
	// Shipping looks up shipping quotes (usually ShippingQuoter.Quotes).
	// ShippingArrangedLater lets a physical order without a quote through,
	// recorded as ShippingArrangedLater; otherwise one is refused.
	Shipping              QuoteLookup
	ShippingArrangedLater bool
	// Now and NewOrderID default to time.Now and a random "ORD-" ID.
	Now        func() time.Time
	NewOrderID func() (string, error)

	locks keyedMutex
}

// CheckoutRequest is a buyer's submission. IdempotencyKey is required and
// identifies the submission: retries with the same key return the same order.
// Cart prices and ClientTotal are display values only.
type CheckoutRequest struct {
	IdempotencyKey string            `json:"idempotency_key"`
	Cart           Cart              `json:"cart"`
	Buyer          Buyer             `json:"buyer"`
	Fields         map[string]string `json:"fields,omitempty"`
	Channel        string            `json:"channel"`
	Method         PaymentMethod     `json:"method,omitempty"`
	// FeeBearer is the checkout-level choice for BearerSelection.Checkout.
	FeeBearer   FeeBearer `json:"fee_bearer,omitempty"`
	CallbackURL string    `json:"callback_url,omitempty"`
	// ShippingQuoteID is the chosen Rate.QuoteID for a physical cart.
	ShippingQuoteID string `json:"shipping_quote_id,omitempty"`
}

// CheckoutResult is the created (or replayed) order and where to send the
// buyer next. Pricing explains the totals.
type CheckoutResult struct {
	Order       Order      `json:"order"`
	RedirectURL string     `json:"redirect_url"`
	Replayed    bool       `json:"replayed"`
	Pricing     PricedCart `json:"pricing,omitzero"`
}

// Submit validates and prices the request, creates the order (status
// pending_payment), redeems the coupon, creates the payment and returns the
// payment redirect. A repeated IdempotencyKey returns the existing order with
// Replayed set; the same key with a different request is an ErrConflict.
func (c *Checkout) Submit(ctx context.Context, req CheckoutRequest) (CheckoutResult, error) {
	if c.Catalog == nil || c.Orders == nil || c.Provider == nil {
		return CheckoutResult{}, errs.UsageError("checkout: Catalog, Orders and Provider are required")
	}
	if req.IdempotencyKey == "" || len(req.IdempotencyKey) > 200 {
		var f fieldErrs
		f.add("idempotency_key", "required", "a 1-200 byte idempotency key is required")
		return CheckoutResult{}, f.err()
	}
	unlock := c.locks.lock(req.IdempotencyKey)
	defer unlock()
	hash := requestHash(req)
	if o, err := c.Orders.GetByIdempotencyKey(ctx, req.IdempotencyKey); err == nil {
		return c.replay(ctx, o, hash, req)
	} else if !errors.Is(err, ErrOrderNotFound) {
		return CheckoutResult{}, err
	}

	o, pc, err := c.build(ctx, req, hash)
	if err != nil {
		return CheckoutResult{}, err
	}
	if err := c.Orders.Create(ctx, o); err != nil {
		var ce *ConflictError
		if errors.As(err, &ce) && ce.Field == "idempotency_key" { // another instance won the race
			if existing, gerr := c.Orders.GetByIdempotencyKey(ctx, req.IdempotencyKey); gerr == nil {
				return c.replay(ctx, existing, hash, req)
			}
		}
		return CheckoutResult{}, err
	}
	if o.CouponCode != "" {
		if err := c.Catalog.RedeemCoupon(ctx, o.CouponCode, o.CustomerKey); err != nil {
			_, _ = c.Orders.Update(ctx, o.ID, func(cur *Order) error {
				return cur.moveTo(OrderCancelled, false, c.now(), "system", "coupon could not be redeemed: "+err.Error(), nil)
			})
			return CheckoutResult{}, err
		}
	}
	o, err = c.pay(ctx, o, req)
	if err != nil {
		return CheckoutResult{}, err
	}
	return CheckoutResult{Order: o, RedirectURL: o.PaymentURL, Pricing: pc}, nil
}

// build prices and validates the request and assembles the new order.
func (c *Checkout) build(ctx context.Context, req CheckoutRequest, hash string) (Order, PricedCart, error) {
	ids := make([]string, 0, len(req.Cart.Lines))
	for _, l := range req.Cart.Lines {
		if !slices.Contains(ids, l.ProductID) {
			ids = append(ids, l.ProductID)
		}
	}
	catalog, err := c.Catalog.Products(ctx, ids)
	if err != nil {
		return Order{}, PricedCart{}, err
	}
	coupons, err := c.Catalog.Coupons(ctx, req.Cart.CouponCodes)
	if err != nil {
		return Order{}, PricedCart{}, err
	}
	now := c.now()
	var f fieldErrs
	// Per-customer coupon limits key on the normalised buyer phone, never on
	// a client-supplied key.
	cart := req.Cart
	cart.CustomerKey = ""
	if p, perr := NormalizePhone(req.Buyer.Phone); perr == nil {
		cart.CustomerKey = p
	}
	pc, err := PriceCart(cart, catalog, coupons, now)
	if err != nil {
		return Order{}, PricedCart{}, err
	}
	f.nest("cart", pc.Err())
	buyer, err := normalizeBuyer(req.Buyer, pc.Kinds)
	f = append(f, fieldErrsOf(err)...)
	var fields []CheckoutField
	var first *Product
	for _, id := range ids {
		p, ok := catalog[id]
		if !ok {
			continue
		}
		if first == nil {
			first = &p
		}
		for _, fd := range p.Fields {
			if !slices.ContainsFunc(fields, func(x CheckoutField) bool { return x.Key == fd.Key }) {
				fields = append(fields, fd)
			}
		}
	}
	f = append(f, fieldErrsOf(ValidateFieldValues(fields, req.Fields))...)
	schedule, ok := c.Fees[req.Channel]
	if !ok {
		f.add("channel", "unknown", fmt.Sprintf("payment channel %q is not configured", req.Channel))
	}
	ship, err := c.resolveShipping(ctx, req, pc, buyer, now)
	f = append(f, fieldErrsOf(err)...)
	if err := f.err(); err != nil {
		return Order{}, pc, err
	}
	var shipCost Amount
	if ship != nil && ship.Rate != nil {
		shipCost = ship.Rate.Price
	}
	bearer := BearerSelection{Product: first.FeeBearer, Checkout: req.FeeBearer, StoreDefault: c.StoreFeeBearer}
	totals, err := QuoteCartShipping(pc, shipCost, req.Channel, bearer, schedule)
	if err != nil {
		return Order{}, pc, err
	}
	id, err := c.newOrderID()
	if err != nil {
		return Order{}, pc, err
	}
	invoice := id
	if c.InvoiceIDs != nil {
		if invoice, err = c.InvoiceIDs.Issue(ctx, id); err != nil {
			return Order{}, pc, err
		}
	}
	o := Order{ID: id, InvoiceID: invoice, IdempotencyKey: req.IdempotencyKey, RequestHash: hash,
		Status: OrderPendingPayment, Buyer: buyer, Fields: req.Fields, Lines: pc.Lines, CouponCode: pc.AppliedCoupon(),
		CustomerKey: cart.CustomerKey, Totals: totals, ClientTotal: req.Cart.ClientTotal, Channel: req.Channel,
		Provider: c.Provider.Name(), StoreName: c.StoreName, Success: first.Success, Shipping: ship, CreatedAt: now}
	o.record(OrderEvent{At: now, Actor: "buyer", Type: EventCreated, To: OrderPendingPayment,
		Reason: "checkout submitted", Data: map[string]string{"customer_total": totals.CustomerTotal.String()}})
	if ct := req.Cart.ClientTotal; !ct.IsZero() && ct != totals.CustomerTotal {
		diff := "n/a (different currency)"
		if ct.Currency == totals.CustomerTotal.Currency {
			diff = NewAmount(ct.Minor-totals.CustomerTotal.Minor, ct.Currency).String()
		}
		o.record(OrderEvent{At: now, Actor: "system", Type: EventClientTotalMismatch,
			Reason: "client total ignored; server pricing applies", Data: map[string]string{
				"client_total": ct.String(), "server_total": totals.CustomerTotal.String(), "difference": diff}})
	}
	return o, pc, nil
}

// pay creates the provider payment for o and records the outcome.
func (c *Checkout) pay(ctx context.Context, o Order, req CheckoutRequest) (Order, error) {
	res, perr := c.Provider.CreatePayment(ctx, PaymentRequest{OrderID: o.InvoiceID, Amount: o.Totals.CustomerTotal,
		Currency: string(o.Totals.CustomerTotal.Currency), Method: req.Method, CallbackURL: req.CallbackURL,
		Customer: CustomerDetail{FirstName: o.Buyer.Name, Email: o.Buyer.Email, Phone: o.Buyer.Phone}})
	updated, err := c.Orders.Update(ctx, o.ID, func(cur *Order) error {
		if perr != nil {
			cur.record(OrderEvent{At: c.now(), Actor: "system", Type: EventPaymentFailed, Reason: perr.Error()})
			return nil
		}
		cur.PaymentURL, cur.TransactionID = res.PaymentURL, res.TransactionID
		cur.record(OrderEvent{At: c.now(), Actor: "provider:" + c.Provider.Name(), Type: EventPaymentCreated,
			Data: map[string]string{"transaction_id": res.TransactionID}})
		return nil
	})
	if perr != nil {
		return updated, fmt.Errorf("checkout: create payment (retry with the same idempotency key): %w", perr)
	}
	return updated, err
}

// replay answers a repeated submission without creating anything new, except
// a payment that failed to be created earlier.
func (c *Checkout) replay(ctx context.Context, o Order, hash string, req CheckoutRequest) (CheckoutResult, error) {
	if o.RequestHash != hash {
		return CheckoutResult{}, &ConflictError{Field: "idempotency_key",
			Message: "this idempotency key was used for a different checkout request"}
	}
	if o.PaymentURL == "" && o.Status == OrderPendingPayment {
		var err error
		if o, err = c.pay(ctx, o, req); err != nil {
			return CheckoutResult{}, err
		}
	}
	return CheckoutResult{Order: o, RedirectURL: o.PaymentURL, Replayed: true}, nil
}

func (c *Checkout) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checkout) newOrderID() (string, error) {
	if c.NewOrderID != nil {
		return c.NewOrderID()
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "ORD-" + hex.EncodeToString(b), nil
}

// requestHash fingerprints the parts of a request that decide the order.
func requestHash(req CheckoutRequest) string {
	b, _ := json.Marshal([]any{req.Cart.Lines, req.Cart.Bumps, req.Cart.CouponCodes, req.Buyer, req.Fields,
		req.Channel, req.Method, req.FeeBearer, req.ShippingQuoteID})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func fieldErrsOf(err error) fieldErrs {
	var ve *ValidationError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ve):
		return slices.Clone(ve.Fields)
	}
	return fieldErrs{{Field: "request", Code: "invalid", Message: err.Error()}}
}

// keyedMutex serialises work per key inside one process. Across instances
// the OrderStore's unique idempotency key is the guard.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyedEntry
}

type keyedEntry struct {
	sync.Mutex
	refs int
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = map[string]*keyedEntry{}
	}
	e := k.locks[key]
	if e == nil {
		e = &keyedEntry{}
		k.locks[key] = e
	}
	e.refs++
	k.mu.Unlock()
	e.Lock()
	return func() {
		e.Unlock()
		k.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}
