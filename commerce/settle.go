package commerce

import (
	"context"
	"fmt"

	"github.com/krewire/krewire/errs"
)

// SettlementAction is the machine-readable outcome of Settle.
type SettlementAction string

const (
	// ActionSettle: the provider confirmed payment of the expected amount;
	// mark the order paid. Returned at most once per idempotency key.
	ActionSettle SettlementAction = "settle"
	// ActionApplyStatus: the provider confirmed a forward, non-paid transition
	// (for example pending → expired); record Status, do not mark paid.
	ActionApplyStatus SettlementAction = "apply-status"
	// ActionIgnoreDuplicate: this state change was already processed.
	ActionIgnoreDuplicate SettlementAction = "ignore-duplicate"
	// ActionIgnoreRegression: the change would move the order backwards.
	ActionIgnoreRegression SettlementAction = "ignore-regression"
	// ActionRetryLater: the status could not be confirmed yet; re-run later.
	ActionRetryLater SettlementAction = "retry-later"
	// ActionRejectMismatch: the notification or the confirmed transaction does
	// not match the order (signature, order ID, amount or currency).
	ActionRejectMismatch SettlementAction = "reject-mismatch"
)

// ReasonCode explains a SettlementDecision in a stable, machine-readable form.
type ReasonCode string

const (
	ReasonSignatureInvalid   ReasonCode = "signature_invalid"
	ReasonOrderMismatch      ReasonCode = "order_mismatch"
	ReasonAmountMismatch     ReasonCode = "amount_mismatch"
	ReasonCurrencyMismatch   ReasonCode = "currency_mismatch"
	ReasonAmountUnavailable  ReasonCode = "amount_unavailable"
	ReasonAlreadyProcessed   ReasonCode = "already_processed"
	ReasonAlreadySettled     ReasonCode = "already_settled"
	ReasonStatusUnchanged    ReasonCode = "status_unchanged"
	ReasonBackwardTransition ReasonCode = "backward_transition"
	ReasonStatusUnavailable  ReasonCode = "status_unavailable"
	ReasonStatusNotConfirmed ReasonCode = "status_not_confirmed"
	ReasonStoreUnavailable   ReasonCode = "store_unavailable"
	ReasonConfirmedSettled   ReasonCode = "confirmed_settled"
	ReasonConfirmedChange    ReasonCode = "confirmed_status_change"
)

// StatusSource names where the status used for a decision came from.
type StatusSource string

const (
	SourceNone         StatusSource = "none"
	SourceStatusQuery  StatusSource = "status_query"
	SourceNotification StatusSource = "signed_notification"
	SourceOrder        StatusSource = "order"
)

// SettlementReason is the audit record of a decision: what was compared,
// where the status came from and which idempotency key was used.
type SettlementReason struct {
	Code            ReasonCode     `json:"code"`
	Message         string         `json:"message"`
	Provider        string         `json:"provider"`
	StatusSource    StatusSource   `json:"status_source"`
	OrderStatus     PaymentStatus  `json:"order_status"`
	NotifiedStatus  PaymentStatus  `json:"notified_status,omitempty"`
	ConfirmedStatus PaymentStatus  `json:"confirmed_status,omitempty"`
	ExpectedAmount  Amount         `json:"expected_amount"`
	NotifiedAmount  Amount         `json:"notified_amount,omitzero"`
	ConfirmedAmount Amount         `json:"confirmed_amount,omitzero"`
	IdempotencyKey  IdempotencyKey `json:"idempotency_key,omitempty"`
	// RecheckRequired is set when a signed notification stood in for an
	// unavailable status query; query GetStatus again later to confirm.
	RecheckRequired bool   `json:"recheck_required,omitempty"`
	Error           string `json:"error,omitempty"`
}

// SettlementDecision is the result of Settle.
type SettlementDecision struct {
	Action        SettlementAction `json:"action"`
	OrderID       string           `json:"order_id"`
	TransactionID string           `json:"transaction_id,omitempty"`
	// Status is the status to record for ActionSettle and ActionApplyStatus.
	Status PaymentStatus    `json:"status,omitempty"`
	Reason SettlementReason `json:"reason"`
}

// OrderState is the application's view of the order a notification refers to.
type OrderState struct {
	// InvoiceID is the provider-facing order ID (see InvoiceIDMapper).
	InvoiceID string
	// Amount is the expected total in integer minor units.
	Amount Amount
	// Status is the currently recorded status; empty means pending.
	Status PaymentStatus
}

// Notification is a raw provider notification plus the order it concerns.
type Notification struct {
	Payload []byte
	Order   OrderState
}

// Settler turns provider notifications into settlement decisions. A
// notification is only a trigger: the status is confirmed with GetStatus
// before anything is marked paid.
type Settler struct {
	// Store remembers processed idempotency keys. Required.
	Store ProcessedStore
	// AcceptSignedNotificationAsEvidence lets a notification whose signature
	// the provider verified stand in for a failed status query. The decision
	// then carries RecheckRequired. Unsigned notifications never qualify.
	AcceptSignedNotificationAsEvidence bool
}

// Settle verifies n with p, confirms the status with p.GetStatus, compares
// amount and currency with the order and returns one decision. A non-nil error
// is returned only for invalid arguments; every business outcome is a decision.
func (s Settler) Settle(ctx context.Context, p Provider, n Notification) (SettlementDecision, error) {
	if p == nil || s.Store == nil {
		return SettlementDecision{}, errs.UsageError("settle: provider and store are required")
	}
	if n.Order.InvoiceID == "" {
		return SettlementDecision{}, errs.UsageError("settle: order invoice ID is required")
	}
	if err := n.Order.Amount.Validate(); err != nil {
		return SettlementDecision{}, err
	}
	orderStatus := n.Order.Status
	if orderStatus == "" {
		orderStatus = StatusPending
	}
	d := SettlementDecision{OrderID: n.Order.InvoiceID, Reason: SettlementReason{
		Provider: p.Name(), StatusSource: SourceNone,
		OrderStatus: orderStatus, ExpectedAmount: n.Order.Amount,
	}}

	ev, err := p.VerifyWebhook(n.Payload)
	if err != nil {
		d.Reason.Error = err.Error()
		return d.with(ActionRejectMismatch, ReasonSignatureInvalid, "notification failed verification"), nil
	}
	d.TransactionID = ev.TransactionID
	d.Reason.NotifiedStatus, d.Reason.NotifiedAmount = ev.TransactionStatus, ev.Amount
	if ev.OrderID != n.Order.InvoiceID {
		return d.with(ActionRejectMismatch, ReasonOrderMismatch,
			fmt.Sprintf("notification is for order %q", ev.OrderID)), nil
	}

	// Cheap checks on the notification alone, before calling the provider.
	if seen, err := s.Store.Seen(ctx, d.key(ev.TransactionStatus)); err != nil {
		return d.storeFailure(err), nil
	} else if seen {
		d.Reason.IdempotencyKey = d.key(ev.TransactionStatus)
		return d.with(ActionIgnoreDuplicate, ReasonAlreadyProcessed, "notification already processed"), nil
	}
	if orderStatus == StatusSettled {
		d.Reason.StatusSource = SourceOrder
		if ev.TransactionStatus == StatusSettled {
			return d.with(ActionIgnoreDuplicate, ReasonAlreadySettled, "order is already settled"), nil
		}
		return d.with(ActionIgnoreRegression, ReasonBackwardTransition,
			fmt.Sprintf("order is settled; notification says %s", ev.TransactionStatus)), nil
	}

	confirmed, amount := ev.TransactionStatus, ev.Amount
	st, err := p.GetStatus(ctx, ev.OrderID)
	switch {
	case err == nil && st != nil:
		d.Reason.StatusSource = SourceStatusQuery
		confirmed, amount = st.Status, st.Amount
		if st.OrderID != "" && st.OrderID != n.Order.InvoiceID {
			return d.with(ActionRejectMismatch, ReasonOrderMismatch,
				fmt.Sprintf("status query returned order %q", st.OrderID)), nil
		}
		if amount.IsZero() {
			amount = ev.Amount
		}
	case s.AcceptSignedNotificationAsEvidence && ev.SignatureVerified:
		d.Reason.StatusSource = SourceNotification
		d.Reason.RecheckRequired = true
		if err != nil {
			d.Reason.Error = err.Error()
		}
	default:
		if err != nil {
			d.Reason.Error = err.Error()
		}
		return d.with(ActionRetryLater, ReasonStatusUnavailable, "status query failed; notification is not proof"), nil
	}
	d.Reason.ConfirmedStatus, d.Reason.ConfirmedAmount = confirmed, amount
	return s.decide(ctx, d, orderStatus, confirmed, amount, ev)
}

func (s Settler) decide(ctx context.Context, d SettlementDecision, orderStatus, confirmed PaymentStatus,
	amount Amount, ev *WebhookEvent) (SettlementDecision, error) {
	if confirmed != StatusSettled {
		if ev.TransactionStatus == StatusSettled {
			return d.with(ActionRetryLater, ReasonStatusNotConfirmed,
				fmt.Sprintf("notification says settled but provider reports %s", confirmed)), nil
		}
		switch r, cur := statusRank(confirmed), statusRank(orderStatus); {
		case confirmed == orderStatus:
			return d.with(ActionIgnoreDuplicate, ReasonStatusUnchanged, "status unchanged"), nil
		case r <= cur:
			return d.with(ActionIgnoreRegression, ReasonBackwardTransition,
				fmt.Sprintf("would move order from %s to %s", orderStatus, confirmed)), nil
		}
		return s.claim(ctx, d, ActionApplyStatus, confirmed, ReasonConfirmedChange,
			fmt.Sprintf("provider confirmed %s", confirmed))
	}
	if amount.IsZero() {
		return d.with(ActionRejectMismatch, ReasonAmountUnavailable, "provider reported no amount"), nil
	}
	for _, got := range []Amount{amount, ev.Amount} {
		if got.IsZero() {
			continue
		}
		if got.Currency != d.Reason.ExpectedAmount.Currency {
			return d.with(ActionRejectMismatch, ReasonCurrencyMismatch,
				fmt.Sprintf("expected %s, provider reported %s", d.Reason.ExpectedAmount, got)), nil
		}
		if got.Minor != d.Reason.ExpectedAmount.Minor {
			return d.with(ActionRejectMismatch, ReasonAmountMismatch,
				fmt.Sprintf("expected %s, provider reported %s", d.Reason.ExpectedAmount, got)), nil
		}
	}
	return s.claim(ctx, d, ActionSettle, StatusSettled, ReasonConfirmedSettled, "provider confirmed settlement")
}

// claim atomically records the decision's idempotency key so concurrent or
// replayed notifications yield the action exactly once.
func (s Settler) claim(ctx context.Context, d SettlementDecision, a SettlementAction, st PaymentStatus,
	code ReasonCode, msg string) (SettlementDecision, error) {
	d.Reason.IdempotencyKey = d.key(st)
	first, err := s.Store.Claim(ctx, d.Reason.IdempotencyKey)
	if err != nil {
		return d.storeFailure(err), nil
	}
	if !first {
		return d.with(ActionIgnoreDuplicate, ReasonAlreadyProcessed, "state change already processed"), nil
	}
	d.Status = st
	return d.with(a, code, msg), nil
}

func (d SettlementDecision) key(st PaymentStatus) IdempotencyKey {
	tx := d.TransactionID
	if tx == "" {
		tx = "order/" + d.OrderID
	}
	return NewIdempotencyKey(d.Reason.Provider, tx, st)
}

func (d SettlementDecision) storeFailure(err error) SettlementDecision {
	d.Reason.Error = err.Error()
	return d.with(ActionRetryLater, ReasonStoreUnavailable, "processed store unavailable")
}

func (d SettlementDecision) with(a SettlementAction, code ReasonCode, msg string) SettlementDecision {
	d.Action, d.Reason.Code, d.Reason.Message = a, code, msg
	return d
}

// statusRank orders statuses so an order only moves forward:
// pending < expired/failed/cancelled < settled.
func statusRank(s PaymentStatus) int {
	switch s {
	case StatusSettled:
		return 2
	case StatusExpired, StatusFailed, StatusCancelled:
		return 1
	default:
		return 0
	}
}
