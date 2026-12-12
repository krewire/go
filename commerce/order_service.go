package commerce

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/krewire/krewire/errs"
)

// OrderService runs the order lifecycle on an OrderStore: settlement,
// merchant transitions, follow-ups, the return page and approved bulk changes.
type OrderService struct {
	Orders OrderStore
	// Catalog, when set, gets coupons released on cancellation and expiry.
	Catalog CatalogStore
	Now     func() time.Time
}

func (s OrderService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// SettlementResult reports what ApplySettlement did. Applied is false for
// duplicates and decisions that change nothing.
type SettlementResult struct {
	Order   Order `json:"order"`
	Applied bool  `json:"applied"`
}

// ApplySettlement applies a Settler decision to the order whose invoice ID is
// d.OrderID. Only ActionSettle marks an order paid; ActionApplyStatus moves a
// pending order to expired or cancelled; every other action changes nothing.
// It is idempotent: a second settle of the same order adds no transition and
// no history entry.
func (s OrderService) ApplySettlement(ctx context.Context, d SettlementDecision) (SettlementResult, error) {
	cur, err := s.Orders.GetByInvoiceID(ctx, d.OrderID)
	if err != nil {
		return SettlementResult{}, err
	}
	var to OrderStatus
	switch {
	case d.Action == ActionSettle:
		to = OrderPaid
	case d.Action == ActionApplyStatus && d.Status == StatusExpired:
		to = OrderExpired
	case d.Action == ActionApplyStatus && (d.Status == StatusCancelled || d.Status == StatusFailed):
		to = OrderCancelled
	default:
		return SettlementResult{Order: cur}, nil
	}
	applied := false
	o, err := s.Orders.Update(ctx, cur.ID, func(o *Order) error {
		if to == OrderPaid && o.Status.Paid() || to != OrderPaid && o.Status != OrderPendingPayment {
			return nil // already applied, or a later state wins
		}
		applied = true
		return o.moveTo(to, true, s.now(), "provider:"+d.Reason.Provider, d.Reason.Message, map[string]string{
			"settlement_action": string(d.Action), "reason_code": string(d.Reason.Code),
			"transaction_id": d.TransactionID, "idempotency_key": string(d.Reason.IdempotencyKey),
			"status_source": string(d.Reason.StatusSource)})
	})
	if err != nil {
		return SettlementResult{}, err
	}
	if applied && to != OrderPaid {
		s.releaseCoupon(ctx, o)
	}
	return SettlementResult{Order: o, Applied: applied}, nil
}

// SettleWebhook verifies payload with p, runs settler against the order it
// names (expected amount = the order's CustomerTotal) and applies the
// decision. When applying fails the idempotency key is released so a replay
// can settle again.
func (s OrderService) SettleWebhook(ctx context.Context, settler Settler, p Provider, payload []byte) (
	SettlementDecision, SettlementResult, error) {
	ev, err := p.VerifyWebhook(payload)
	if err != nil {
		return SettlementDecision{}, SettlementResult{}, fmt.Errorf("settle webhook: %w", err)
	}
	o, err := s.Orders.GetByInvoiceID(ctx, ev.OrderID)
	if err != nil {
		return SettlementDecision{}, SettlementResult{}, err
	}
	d, err := settler.Settle(ctx, p, Notification{Payload: payload, Order: OrderState{InvoiceID: o.InvoiceID,
		Amount: o.Totals.CustomerTotal, Status: o.Status.paymentStatus()}})
	if err != nil {
		return d, SettlementResult{}, err
	}
	res, err := s.ApplySettlement(ctx, d)
	if err != nil && d.Reason.IdempotencyKey != "" && (d.Action == ActionSettle || d.Action == ActionApplyStatus) {
		_ = settler.Store.Release(ctx, d.Reason.IdempotencyKey)
	}
	return d, res, err
}

// Transition moves an order along the table on behalf of actor (a merchant,
// agent or system). Edges missing from the table, and settlement-only edges
// such as → paid, return *TransitionError (ErrInvalidTransition).
func (s OrderService) Transition(ctx context.Context, id string, to OrderStatus, actor, reason string) (Order, error) {
	if actor == "" {
		return Order{}, errs.UsageError("transition: actor is required")
	}
	o, err := s.Orders.Update(ctx, id, func(o *Order) error {
		return o.moveTo(to, false, s.now(), actor, reason, nil)
	})
	if err == nil && (to == OrderCancelled || to == OrderExpired) {
		s.releaseCoupon(ctx, o)
	}
	return o, err
}

func (s OrderService) releaseCoupon(ctx context.Context, o Order) {
	if s.Catalog != nil && o.CouponCode != "" {
		_ = s.Catalog.ReleaseCoupon(ctx, o.CouponCode, o.CustomerKey)
	}
}

// LogFollowUp appends a manual follow-up (and a history event) to the order.
func (s OrderService) LogFollowUp(ctx context.Context, id string, f FollowUp) (Order, error) {
	switch f.Channel {
	case FollowUpWhatsApp, FollowUpEmail, FollowUpPhone:
	default:
		return Order{}, &ValidationError{Fields: []FieldError{{Field: "channel", Code: "invalid",
			Message: "must be whatsapp, email or phone"}}}
	}
	if f.Actor == "" {
		return Order{}, errs.UsageError("follow-up: actor is required")
	}
	if f.At.IsZero() {
		f.At = s.now()
	}
	return s.Orders.Update(ctx, id, func(o *Order) error {
		o.FollowUps = append(o.FollowUps, f)
		o.record(OrderEvent{At: f.At, Actor: f.Actor, Type: EventFollowUp, Reason: f.Note,
			Data: map[string]string{"channel": string(f.Channel)}})
		return nil
	})
}

// FollowUpCandidate is an unpaid order an agent may suggest following up.
type FollowUpCandidate struct {
	OrderID        string        `json:"order_id"`
	BuyerName      string        `json:"buyer_name"`
	Phone          string        `json:"phone"`
	CustomerTotal  Amount        `json:"customer_total"`
	Age            time.Duration `json:"age"`
	FollowUps      int           `json:"follow_ups"`
	LastFollowUpAt time.Time     `json:"last_follow_up_at,omitzero"`
}

// UnpaidOlderThan lists pending_payment orders created more than age ago,
// oldest first. It only reads.
func (s OrderService) UnpaidOlderThan(ctx context.Context, age time.Duration) ([]FollowUpCandidate, error) {
	now := s.now()
	list, err := s.Orders.List(ctx, OrderFilter{Statuses: []OrderStatus{OrderPendingPayment},
		CreatedBefore: now.Add(-age)})
	if err != nil {
		return nil, err
	}
	out := make([]FollowUpCandidate, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		o := list[i]
		c := FollowUpCandidate{OrderID: o.ID, BuyerName: o.Buyer.Name, Phone: o.Buyer.Phone,
			CustomerTotal: o.Totals.CustomerTotal, Age: now.Sub(o.CreatedAt), FollowUps: len(o.FollowUps)}
		if n := len(o.FollowUps); n > 0 {
			c.LastFollowUpAt = o.FollowUps[n-1].At
		}
		out = append(out, c)
	}
	return out, nil
}

// ReturnView is what the browser return page shows.
type ReturnView struct {
	OrderID string      `json:"order_id"`
	Status  OrderStatus `json:"status"`
	Paid    bool        `json:"paid"`
	// Mode is the product's SuccessMode once paid, "pending" before.
	Mode        SuccessMode `json:"mode"`
	Headline    string      `json:"headline,omitempty"`
	VideoURL    string      `json:"video_url,omitempty"`
	Note        string      `json:"note,omitempty"`
	RedirectURL string      `json:"redirect_url,omitempty"`
	WhatsAppURL string      `json:"whatsapp_url,omitempty"`
}

// SuccessPending is the ReturnView mode while payment is unconfirmed.
const SuccessPending SuccessMode = "pending"

// Return builds the return-page view. It never changes the order: query
// parameters (for example a gateway's ?status=success) are deliberately
// ignored, because only a confirmed settlement marks an order paid.
func (s OrderService) Return(ctx context.Context, id string, _ url.Values) (ReturnView, error) {
	o, err := s.Orders.Get(ctx, id)
	if err != nil {
		return ReturnView{}, err
	}
	v := ReturnView{OrderID: o.ID, Status: o.Status, Paid: o.Status.Paid(), Mode: SuccessPending}
	if !v.Paid || o.Status == OrderRefunded {
		return v, nil
	}
	sb := SuccessBehavior{Mode: SuccessPage}
	if o.Success != nil {
		sb = *o.Success
	}
	vars := o.templateVars()
	v.Mode, v.Headline, v.VideoURL, v.Note = sb.Mode, RenderTemplate(sb.Headline, vars), sb.VideoURL, sb.Note
	switch sb.Mode {
	case SuccessRedirect:
		if ValidateRedirectURL(sb.RedirectURL, nil) == nil {
			v.RedirectURL = sb.RedirectURL
		} else {
			v.Mode = SuccessPage // never emit an unsafe redirect
		}
	case SuccessWhatsApp:
		if link, err := WaMeLink(sb.WhatsAppPhone, RenderTemplate(sb.WhatsAppText, vars)); err == nil {
			v.WhatsAppURL = link
		} else {
			v.Mode = SuccessPage // never emit a link to an invalid number
		}
	}
	return v, nil
}

func (o Order) templateVars() map[string]string {
	first, _, _ := strings.Cut(o.Buyer.Name, " ")
	vars := map[string]string{"buyer_name": o.Buyer.Name, "buyer_first_name": first, "order_id": o.ID,
		"store_name": o.StoreName, "total": o.Totals.CustomerTotal.String()}
	for _, l := range o.Lines {
		if l.Kind == LineProduct {
			vars["product_name"] = l.Name
			break
		}
	}
	return vars
}

// BulkChange is a proposed status change for several orders, typically from
// an agent.
type BulkChange struct {
	OrderIDs   []string    `json:"order_ids"`
	To         OrderStatus `json:"to"`
	Reason     string      `json:"reason"`
	ProposedBy string      `json:"proposed_by"`
}

// BulkPreview is the dry-run outcome for one order of a BulkChange.
type BulkPreview struct {
	OrderID string      `json:"order_id"`
	From    OrderStatus `json:"from,omitempty"`
	To      OrderStatus `json:"to"`
	Allowed bool        `json:"allowed"`
	Error   string      `json:"error,omitempty"`
}

// BulkApproval is a human decision on a BulkChange. Approver must be set.
type BulkApproval struct {
	Approved bool   `json:"approved"`
	Approver string `json:"approver"`
	Note     string `json:"note,omitempty"`
}

// BulkApprover shows the change and its preview to a human and returns their
// decision.
type BulkApprover func(ctx context.Context, ch BulkChange, preview []BulkPreview) (BulkApproval, error)

// BulkResult lists what was applied after approval.
type BulkResult struct {
	Approval BulkApproval  `json:"approval"`
	Preview  []BulkPreview `json:"preview"`
	Applied  []string      `json:"applied"`
	Failed   []BulkPreview `json:"failed,omitempty"`
}

// BulkTransition previews ch, asks approve, and applies the allowed changes
// only after an explicit approval. Without an approver it returns
// ErrApprovalRequired; a declined change returns ErrNotApproved. Nothing is
// changed in either case.
func (s OrderService) BulkTransition(ctx context.Context, ch BulkChange, approve BulkApprover) (BulkResult, error) {
	if ch.ProposedBy == "" || len(ch.OrderIDs) == 0 {
		return BulkResult{}, errs.UsageError("bulk transition: order IDs and proposer are required")
	}
	res := BulkResult{}
	for _, id := range ch.OrderIDs {
		p := BulkPreview{OrderID: id, To: ch.To}
		o, err := s.Orders.Get(ctx, id)
		if err == nil {
			p.From = o.Status
			err = (&o).moveTo(ch.To, false, s.now(), ch.ProposedBy, ch.Reason, nil)
		}
		p.Allowed = err == nil
		if err != nil {
			p.Error = err.Error()
		}
		res.Preview = append(res.Preview, p)
	}
	if approve == nil {
		return res, ErrApprovalRequired
	}
	a, err := approve(ctx, ch, res.Preview)
	if err != nil {
		return res, fmt.Errorf("bulk approval: %w", err)
	}
	res.Approval = a
	if !a.Approved || a.Approver == "" {
		return res, ErrNotApproved
	}
	for _, p := range res.Preview {
		if !p.Allowed {
			continue
		}
		_, err := s.Orders.Update(ctx, p.OrderID, func(o *Order) error {
			return o.moveTo(ch.To, false, s.now(), a.Approver, ch.Reason, map[string]string{
				"proposed_by": ch.ProposedBy, "approved_by": a.Approver, "approval_note": a.Note})
		})
		if err != nil {
			p.Allowed, p.Error = false, err.Error()
			res.Failed = append(res.Failed, p)
			continue
		}
		res.Applied = append(res.Applied, p.OrderID)
		if ch.To == OrderCancelled || ch.To == OrderExpired {
			if o, gerr := s.Orders.Get(ctx, p.OrderID); gerr == nil {
				s.releaseCoupon(ctx, o)
			}
		}
	}
	return res, nil
}
