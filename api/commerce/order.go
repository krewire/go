package commerce

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

// OrderStatus is the lifecycle state of an order (one merchant status tab each).
type OrderStatus string

const (
	OrderPendingPayment OrderStatus = "pending_payment"
	OrderPaid           OrderStatus = "paid"
	OrderProcessing     OrderStatus = "processing"
	OrderShipped        OrderStatus = "shipped"
	OrderCompleted      OrderStatus = "completed"
	OrderCancelled      OrderStatus = "cancelled"
	OrderExpired        OrderStatus = "expired"
	OrderRefunded       OrderStatus = "refunded"
)

// OrderStatuses lists every status in tab order.
var OrderStatuses = []OrderStatus{OrderPendingPayment, OrderPaid, OrderProcessing, OrderShipped, OrderCompleted,
	OrderCancelled, OrderExpired, OrderRefunded}

// TransitionRule describes one allowed edge of the order state machine.
// SettlementOnly edges are taken only by ApplySettlement, never by a person,
// an agent or a return-URL visit.
type TransitionRule struct {
	SettlementOnly bool
}

// orderTransitions is the explicit transition table. A pair that is absent is
// refused with ErrInvalidTransition.
var orderTransitions = map[OrderStatus]map[OrderStatus]TransitionRule{
	OrderPendingPayment: {OrderPaid: {SettlementOnly: true}, OrderCancelled: {}, OrderExpired: {}},
	// A payment the provider confirms after expiry or cancellation still
	// settles, so a paying buyer is never left with an unpaid order.
	OrderExpired:    {OrderPaid: {SettlementOnly: true}},
	OrderCancelled:  {OrderPaid: {SettlementOnly: true}},
	OrderPaid:       {OrderProcessing: {}, OrderCompleted: {}, OrderRefunded: {}},
	OrderProcessing: {OrderShipped: {}, OrderCompleted: {}, OrderRefunded: {}},
	OrderShipped:    {OrderCompleted: {}, OrderRefunded: {}},
	OrderCompleted:  {OrderRefunded: {}},
	OrderRefunded:   {},
}

// Transition returns the rule for from → to and whether the edge exists.
func Transition(from, to OrderStatus) (TransitionRule, bool) {
	r, ok := orderTransitions[from][to]
	return r, ok
}

// paymentStatus maps an order status to the payment status the Settler
// compares notifications against.
func (s OrderStatus) paymentStatus() PaymentStatus {
	switch s {
	case OrderPendingPayment:
		return StatusPending
	case OrderExpired:
		return StatusExpired
	case OrderCancelled:
		return StatusCancelled
	default:
		return StatusSettled
	}
}

// Paid reports whether the order has been paid (paid or any later state).
func (s OrderStatus) Paid() bool { return s.paymentStatus() == StatusSettled }

// Address is a shipping address. AreaID is the shipping provider's area ID
// chosen from its area search (see AreaSearcher); it is only meaningful with
// that provider.
type Address struct {
	Street     string `json:"street"`
	City       string `json:"city"`
	Province   string `json:"province,omitempty"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country,omitempty"`
	AreaID     string `json:"area_id,omitempty"`
}

// Buyer is the contact on an order. Phone is stored in E.164 and Email
// lower-cased.
type Buyer struct {
	Name    string   `json:"name"`
	Email   string   `json:"email,omitempty"`
	Phone   string   `json:"phone"`
	Address *Address `json:"address,omitempty"`
}

// OrderLine is a server-priced line copied from PricedCart.
type OrderLine = PricedLine

// EventType classifies an order history entry.
type EventType string

const (
	EventCreated             EventType = "created"
	EventStatusChanged       EventType = "status_changed"
	EventPaymentCreated      EventType = "payment_created"
	EventPaymentFailed       EventType = "payment_failed"
	EventClientTotalMismatch EventType = "client_total_mismatch"
	EventFollowUp            EventType = "follow_up"
)

// OrderEvent is one append-only history entry: who did what, when and why.
type OrderEvent struct {
	Seq    int               `json:"seq"`
	At     time.Time         `json:"at"`
	Actor  string            `json:"actor"`
	Type   EventType         `json:"type"`
	From   OrderStatus       `json:"from,omitempty"`
	To     OrderStatus       `json:"to,omitempty"`
	Reason string            `json:"reason,omitempty"`
	Data   map[string]string `json:"data,omitempty"`
}

// FollowUpChannel is how a merchant followed up with a buyer.
type FollowUpChannel string

const (
	FollowUpWhatsApp FollowUpChannel = "whatsapp"
	FollowUpEmail    FollowUpChannel = "email"
	FollowUpPhone    FollowUpChannel = "phone"
)

// FollowUp is one manual follow-up of an order. Message holds the text sent
// (templating is #847).
type FollowUp struct {
	At      time.Time       `json:"at"`
	Actor   string          `json:"actor"`
	Channel FollowUpChannel `json:"channel"`
	Message string          `json:"message,omitempty"`
	Note    string          `json:"note,omitempty"`
}

// Order is a submitted checkout. Totals are the server's; ClientTotal is what
// the client displayed and is kept only for the record.
type Order struct {
	ID             string            `json:"id"`
	InvoiceID      string            `json:"invoice_id"`
	IdempotencyKey string            `json:"idempotency_key"`
	RequestHash    string            `json:"request_hash"`
	Status         OrderStatus       `json:"status"`
	Buyer          Buyer             `json:"buyer"`
	Fields         map[string]string `json:"fields,omitempty"`
	Lines          []OrderLine       `json:"lines"`
	CouponCode     string            `json:"coupon_code,omitempty"`
	CustomerKey    string            `json:"customer_key"`
	Totals         OrderTotals       `json:"totals"`
	ClientTotal    Amount            `json:"client_total,omitzero"`
	Channel        string            `json:"channel"`
	Provider       string            `json:"provider,omitempty"`
	TransactionID  string            `json:"transaction_id,omitempty"`
	PaymentURL     string            `json:"payment_url,omitempty"`
	StoreName      string            `json:"store_name,omitempty"`
	Success        *SuccessBehavior  `json:"success,omitempty"`
	Shipping       *OrderShipping    `json:"shipping,omitempty"`
	History        []OrderEvent      `json:"history"`
	FollowUps      []FollowUp        `json:"follow_ups,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
	PaidAt         time.Time         `json:"paid_at,omitzero"`
	Version        int64             `json:"version"`
}

// record appends an event with the next sequence number.
func (o *Order) record(e OrderEvent) {
	e.Seq = len(o.History) + 1
	o.History = append(o.History, e)
	o.UpdatedAt = e.At
}

// moveTo applies one transition from the table. viaSettlement must be true
// for SettlementOnly edges.
func (o *Order) moveTo(to OrderStatus, viaSettlement bool, at time.Time, actor, reason string,
	data map[string]string) error {
	rule, ok := Transition(o.Status, to)
	if !ok || rule.SettlementOnly && !viaSettlement {
		return &TransitionError{From: o.Status, To: to, SettlementOnly: ok}
	}
	o.record(OrderEvent{At: at, Actor: actor, Type: EventStatusChanged, From: o.Status, To: to, Reason: reason,
		Data: data})
	o.Status = to
	if to == OrderPaid {
		o.PaidAt = at
	}
	return nil
}

// ErrConflict classifies a uniqueness violation (duplicate key, phone, email
// or idempotency key reused with another request). Map it to HTTP 409.
var ErrConflict = errors.New("commerce: conflict")

// ConflictError names the unique field that collided.
type ConflictError struct {
	Field string `json:"field"`
	// Message is safe to show to the client; it never echoes the value.
	Message string `json:"message"`
}

func (e *ConflictError) Error() string { return "commerce: conflict on " + e.Field + ": " + e.Message }

// Is makes errors.Is(err, ErrConflict) true.
func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

// ErrInvalidTransition classifies a transition missing from the table (or a
// settlement-only edge requested manually). Map it to HTTP 409.
var ErrInvalidTransition = errors.New("commerce: invalid order transition")

// TransitionError is the concrete ErrInvalidTransition.
type TransitionError struct {
	From, To OrderStatus
	// SettlementOnly is true when the edge exists but only settlement may take it.
	SettlementOnly bool
}

func (e *TransitionError) Error() string {
	if e.SettlementOnly {
		return fmt.Sprintf("commerce: %s → %s is applied only by a confirmed settlement", e.From, e.To)
	}
	return fmt.Sprintf("commerce: invalid order transition %s → %s", e.From, e.To)
}

// Is makes errors.Is(err, ErrInvalidTransition) true.
func (e *TransitionError) Is(target error) bool { return target == ErrInvalidTransition }

// ErrOrderNotFound is returned when an order does not exist. Map it to 404.
var ErrOrderNotFound = errors.New("commerce: order not found")

// ErrApprovalRequired is returned when a bulk change has no approver; nothing
// is applied. ErrNotApproved is returned when the approver declines.
var (
	ErrApprovalRequired = errors.New("commerce: bulk change needs human approval")
	ErrNotApproved      = errors.New("commerce: bulk change not approved")
)

// HTTPStatus maps the package's typed errors to an HTTP status: ErrValidation
// 422, ErrConflict, ErrInvalidTransition and ErrInsufficientFunds 409,
// ErrOrderNotFound and ErrEntryNotFound 404, approval and entitlement
// (ErrNotEntitled) errors 403, shipping provider failures
// (ErrShippingUnavailable) 502, nil 200 and anything
// else 500. A uniqueness violation must surface as ErrConflict so it never
// becomes a 500.
func HTTPStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, ErrValidation):
		return http.StatusUnprocessableEntity
	case errors.Is(err, ErrConflict), errors.Is(err, ErrInvalidTransition), errors.Is(err, ErrInsufficientFunds):
		return http.StatusConflict
	case errors.Is(err, ErrOrderNotFound), errors.Is(err, ErrEntryNotFound):
		return http.StatusNotFound
	case errors.Is(err, ErrApprovalRequired), errors.Is(err, ErrNotApproved), errors.Is(err, ErrNotEntitled):
		return http.StatusForbidden
	case errors.Is(err, ErrShippingUnavailable):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}
