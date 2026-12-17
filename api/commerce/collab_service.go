package commerce

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// CommissionKind distinguishes affiliate commissions from dropfiliate markups.
type CommissionKind string

const (
	CommissionAffiliate   CommissionKind = "affiliate"
	CommissionDropfiliate CommissionKind = "dropfiliate"
)

// CommissionState is the lifecycle of a commission or markup:
// pending → approved → paid, pending → cancelled and approved/paid →
// reversed on refund. not_earned records an order that earned nothing, with
// the reason in the trace.
type CommissionState string

const (
	CommissionPending   CommissionState = "pending"
	CommissionApproved  CommissionState = "approved"
	CommissionPaid      CommissionState = "paid"
	CommissionCancelled CommissionState = "cancelled"
	CommissionReversed  CommissionState = "reversed"
	CommissionNotEarned CommissionState = "not_earned"
)

// CommissionTrace is the attribution trace: which referral or listing, when,
// and which rule decided.
type CommissionTrace struct {
	Rule        CollabRule      `json:"rule"`
	Detail      string          `json:"detail"`
	Attribution *Attribution    `json:"attribution,omitempty"`
	Calc        *CommissionCalc `json:"calc,omitempty"`
	Markup      *MarkupCalc     `json:"markup,omitempty"`
}

// CommissionEvent is one state change, with the ledger entry that carried it.
type CommissionEvent struct {
	At      time.Time       `json:"at"`
	From    CommissionState `json:"from,omitempty"`
	To      CommissionState `json:"to"`
	Rule    CollabRule      `json:"rule"`
	Amount  Amount          `json:"amount,omitzero"`
	EntryID string          `json:"entry_id,omitempty"`
	Ref     string          `json:"ref,omitempty"`
}

// Commission is a promoter's commission or markup on one order.
type Commission struct {
	ID       string          `json:"id"`
	Store    string          `json:"store"`
	OrderID  string          `json:"order_id"`
	Promoter string          `json:"promoter,omitempty"`
	Kind     CommissionKind  `json:"kind"`
	State    CommissionState `json:"state"`
	// Amount is what was earned at settlement; Reversed what refunds took back.
	Amount   Amount            `json:"amount"`
	Reversed Amount            `json:"reversed"`
	FinalAt  time.Time         `json:"final_at,omitzero"`
	Trace    CommissionTrace   `json:"trace"`
	Events   []CommissionEvent `json:"events"`
}

// Outstanding is Amount − Reversed.
func (c Commission) Outstanding() int64 { return c.Amount.Minor - c.Reversed.Minor }

// Explain answers "why did (or didn't) I get a commission for this order?".
func (c Commission) Explain() string {
	s := fmt.Sprintf("%s %s on order %s for %q: %s %s (rule %s: %s)", c.Kind, c.ID, c.OrderID, c.Promoter,
		c.State, NewAmount(c.Outstanding(), c.Amount.Currency), c.Trace.Rule, c.Trace.Detail)
	if a := c.Trace.Attribution; a != nil && a.Winner != nil {
		s += fmt.Sprintf("; credited referral %s %q at %s", a.Winner.Source, a.Winner.Code,
			a.Winner.At.Format(time.RFC3339))
	}
	if n := len(c.Events); n > 0 && c.Events[n-1].To != CommissionPending {
		e := c.Events[n-1]
		s += fmt.Sprintf("; last change %s → %s by rule %s (entry %s)", e.From, e.To, e.Rule, e.EntryID)
	}
	return s
}

func (c *Commission) move(to CommissionState, rule CollabRule, amt Amount, entryID, ref string, at time.Time) {
	c.Events = append(c.Events, CommissionEvent{At: at, From: c.State, To: to, Rule: rule, Amount: amt,
		EntryID: entryID, Ref: ref})
	c.State = to
}

func (c Commission) hasRef(ref string) bool {
	for _, e := range c.Events {
		if e.Ref == ref {
			return true
		}
	}
	return false
}

// CommissionFilter selects commissions; zero fields match everything.
type CommissionFilter struct {
	Store, OrderID, Promoter string
	State                    CommissionState
}

// CommissionStore persists commission records. Core ships
// MemoryCommissionStore; durable implementations live in krewire/hub.
type CommissionStore interface {
	// Create stores c unless its ID exists; it returns the stored record.
	Create(ctx context.Context, c Commission) (Commission, bool, error)
	// Update applies fn atomically to the record with ID id.
	Update(ctx context.Context, id string, fn func(*Commission) error) (Commission, error)
	List(ctx context.Context, f CommissionFilter) ([]Commission, error)
}

// MemoryCommissionStore is a process-local CommissionStore. The zero value
// is ready to use.
type MemoryCommissionStore struct {
	mu   sync.Mutex
	recs map[string]Commission
}

// Create implements CommissionStore.
func (s *MemoryCommissionStore) Create(_ context.Context, c Commission) (Commission, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.recs[c.ID]; ok {
		return cloneCommission(old), false, nil
	}
	if s.recs == nil {
		s.recs = map[string]Commission{}
	}
	s.recs[c.ID] = cloneCommission(c)
	return c, true, nil
}

// Update implements CommissionStore.
func (s *MemoryCommissionStore) Update(_ context.Context, id string, fn func(*Commission) error) (Commission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.recs[id]
	if !ok {
		return Commission{}, ledgerErr(LedgerNotFound, "no commission %s", id)
	}
	c = cloneCommission(c)
	if err := fn(&c); err != nil {
		return Commission{}, err
	}
	s.recs[id] = c
	return cloneCommission(c), nil
}

// List implements CommissionStore, sorted by ID.
func (s *MemoryCommissionStore) List(_ context.Context, f CommissionFilter) ([]Commission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Commission
	for _, c := range s.recs {
		if (f.Store == "" || c.Store == f.Store) && (f.OrderID == "" || c.OrderID == f.OrderID) &&
			(f.Promoter == "" || c.Promoter == f.Promoter) && (f.State == "" || c.State == f.State) {
			out = append(out, cloneCommission(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func cloneCommission(c Commission) Commission {
	c.Events = append([]CommissionEvent(nil), c.Events...)
	return c
}

// Collab runs affiliate and dropfiliate collaboration on a Ledger.
type Collab struct {
	Ledger      Ledger
	Commissions CommissionStore
	// FinalityWindow is how long after payment an order stays refundable;
	// commissions are released only after it.
	FinalityWindow time.Duration
	Now            func() time.Time
}

func (c Collab) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Sale is what was captured at checkout for collaboration: the referrals the
// buyer arrived with and a copy of the dropfiliate listing they bought from.
type Sale struct {
	Store          string              `json:"store"`
	Order          Order               `json:"order"`
	Program        *AffiliateProgram   `json:"program,omitempty"`
	Referrals      []Referral          `json:"referrals,omitempty"`
	Listing        *DropfiliateListing `json:"listing,omitempty"`
	DiscountBearer DiscountBearer      `json:"discount_bearer,omitempty"`
	PlatformFee    Amount              `json:"platform_fee,omitzero"`
}

// SaleOutcome is the settlement entry and the commission records of a sale.
type SaleOutcome struct {
	Settlement  PostResult   `json:"settlement"`
	Commissions []Commission `json:"commissions"`
}

// Settle computes commissions and markups for a paid order and posts its
// settlement with pending promoter lines (rule L1). It is idempotent.
func (c Collab) Settle(ctx context.Context, s Sale) (SaleOutcome, error) {
	o := s.Order
	if !o.Status.Paid() || o.PaidAt.IsZero() {
		return SaleOutcome{}, ledgerErr(LedgerInvalidState, "order %s is not paid", o.ID)
	}
	var recs []Commission
	if s.Program != nil && len(s.Referrals) > 0 {
		placed := o.CreatedAt
		if placed.IsZero() {
			placed = o.PaidAt
		}
		at := s.Program.Attribute(s.Referrals, o.CustomerKey, placed)
		r := Commission{Kind: CommissionAffiliate, State: CommissionNotEarned, Promoter: at.Affiliate,
			Amount: NewAmount(0, o.Totals.Total.Currency),
			Trace:  CommissionTrace{Rule: at.Rule, Detail: at.Detail, Attribution: &at}}
		if !at.Attributed {
			for i := len(at.Referrals) - 1; i >= 0 && r.Promoter == ""; i-- {
				r.Promoter = at.Referrals[i].Affiliate
			}
		} else {
			calc, err := s.Program.Commission(o)
			if err != nil {
				return SaleOutcome{}, err
			}
			r.Trace.Calc, r.Amount = &calc, calc.Total
			if calc.Total.Minor > 0 {
				r.State = CommissionPending
			} else {
				r.Trace.Rule, r.Trace.Detail = RuleProductRate, "no eligible product on the order"
			}
		}
		recs = append(recs, r)
	}
	if s.Listing != nil {
		m, err := Markup(o, *s.Listing, s.DiscountBearer)
		if err != nil {
			return SaleOutcome{}, err
		}
		r := Commission{Kind: CommissionDropfiliate, State: CommissionNotEarned, Promoter: s.Listing.Owner,
			Amount: m.Markup, Trace: CommissionTrace{Rule: m.Rule, Detail: m.Detail, Markup: &m}}
		if m.Earned {
			r.State = CommissionPending
		}
		recs = append(recs, r)
	}
	sp := SettlementFromOrder(s.Store, o)
	sp.PlatformFee = s.PlatformFee
	for i := range recs {
		r := &recs[i]
		r.ID = o.ID + "/" + string(r.Kind) + "/" + r.Promoter
		r.Store, r.OrderID, r.FinalAt = s.Store, o.ID, o.PaidAt.Add(c.FinalityWindow)
		r.Reversed = NewAmount(0, r.Amount.Currency)
		if r.State == CommissionPending {
			sp.Promoters = append(sp.Promoters, PartyAmount{Party: r.Promoter, Amount: r.Amount, Memo: r.ID})
		}
	}
	res, err := c.Ledger.PostSettlement(ctx, sp)
	if err != nil {
		return SaleOutcome{}, err
	}
	out := SaleOutcome{Settlement: res}
	for _, r := range recs {
		r.Events = []CommissionEvent{{At: o.PaidAt, To: r.State, Rule: r.Trace.Rule, Amount: r.Amount,
			EntryID: res.Entry.ID}}
		if r.State == CommissionPending {
			r.Events[0].Rule = RulePendingAtSettle
		}
		got, _, err := c.Commissions.Create(ctx, r)
		if err != nil {
			return out, err
		}
		out.Commissions = append(out.Commissions, got)
	}
	return out, nil
}

// Release moves the order's pending commissions whose finality window has
// passed to promoter:payable (rule L2) and returns them. Commissions not yet
// final are left pending.
func (c Collab) Release(ctx context.Context, store, orderID string) ([]Commission, error) {
	recs, err := c.Commissions.List(ctx, CommissionFilter{Store: store, OrderID: orderID,
		State: CommissionPending})
	if err != nil {
		return nil, err
	}
	now := c.now()
	var out []Commission
	for _, r := range recs {
		amt := r.Outstanding()
		if now.Before(r.FinalAt) || amt <= 0 {
			continue
		}
		cur, acct := r.Amount.Currency, PromoterPending(r.Promoter)
		res, err := c.Ledger.post(ctx, store, LedgerKey(EntryCommissionRelease, r.ID), nil,
			func() (JournalEntry, LedgerGuard, error) {
				return JournalEntry{Kind: EntryCommissionRelease, OrderID: orderID, Ref: r.ID, Actor: "system",
						Postings: []Posting{{Account: acct, Amount: NewAmount(-amt, cur), Memo: r.ID},
							{Account: PromoterPayable(r.Promoter), Amount: NewAmount(amt, cur), Memo: r.ID}}},
					func(v LedgerView, _ JournalEntry) error {
						if v.OrderBalance(orderID, acct, cur) < amt {
							return errStale
						}
						return nil
					}, nil
			})
		if err != nil {
			return out, err
		}
		got, err := c.Commissions.Update(ctx, r.ID, func(x *Commission) error {
			if x.State == CommissionPending {
				x.move(CommissionApproved, RuleReleaseAfterFinal, NewAmount(amt, cur), res.Entry.ID, "", now)
			}
			return nil
		})
		if err != nil {
			return out, err
		}
		out = append(out, got)
	}
	return out, nil
}

// Refund posts a refund together with the cancellation (before release, rule
// L3) or clawback (after release, rule L4) of the order's commissions, in one
// ledger entry. Reversals are proportional and cumulative (rule L5).
func (c Collab) Refund(ctx context.Context, r RefundPosting) (PostResult, error) {
	recs, err := c.Commissions.List(ctx, CommissionFilter{Store: r.Store, OrderID: r.OrderID})
	if err != nil {
		return PostResult{}, err
	}
	cur := r.Amount.Currency
	es, err := c.Ledger.Store.Entries(ctx, r.Store, EntryFilter{OrderID: r.OrderID})
	if err != nil {
		return PostResult{}, err
	}
	var gross, refunded int64
	for _, e := range es {
		gross -= e.Amount(AccountGatewayClearing, cur)
		if e.Ref != r.RefundID {
			refunded += e.Amount(AccountRefunds, cur)
		}
	}
	r.meta = map[string]string{}
	for _, x := range recs {
		live := x.State == CommissionPending || x.State == CommissionApproved || x.State == CommissionPaid
		if !live || gross <= 0 || x.hasRef(r.RefundID) {
			continue
		}
		target, err := mulDivRound(x.Amount.Minor, min(refunded+r.Amount.Minor, gross), gross, RoundHalfUp)
		if err != nil {
			return PostResult{}, err
		}
		if d := target - x.Reversed.Minor; d > 0 {
			acct := PromoterPayable(x.Promoter)
			if x.State == CommissionPending {
				acct = PromoterPending(x.Promoter)
			}
			r.returns = append(r.returns, Posting{Account: acct, Amount: NewAmount(-d, cur), Memo: x.ID})
			r.meta["commission:"+x.ID] = string(x.State)
		}
	}
	res, err := c.Ledger.PostRefund(ctx, r)
	if err != nil {
		return res, err
	}
	now := c.now()
	for _, p := range res.Entry.Postings {
		if !p.Account.IsPromoter() || p.Memo == "" {
			continue
		}
		d := -p.Amount.Minor
		_, err := c.Commissions.Update(ctx, p.Memo, func(x *Commission) error {
			if x.hasRef(r.RefundID) {
				return nil
			}
			x.Reversed.Minor += d
			to, rule := x.State, RuleProportional
			if x.Reversed.Minor >= x.Amount.Minor {
				to, rule = CommissionReversed, RuleRefundClawback
				if x.State == CommissionPending {
					to, rule = CommissionCancelled, RuleRefundCancels
				}
			}
			x.move(to, rule, NewAmount(d, cur), res.Entry.ID, r.RefundID, now)
			return nil
		})
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// PayPromoter pays the promoter's payable balance (rule L6) and marks their
// approved commissions paid.
func (c Collab) PayPromoter(ctx context.Context, p PromoterPayout) (PostResult, error) {
	res, err := c.Ledger.PayPromoter(ctx, p)
	if err != nil || res.Entry.ID == "" {
		return res, err
	}
	recs, err := c.Commissions.List(ctx, CommissionFilter{Store: p.Store, Promoter: p.Party,
		State: CommissionApproved})
	if err != nil {
		return res, err
	}
	now := c.now()
	for _, r := range recs {
		if _, err := c.Commissions.Update(ctx, r.ID, func(x *Commission) error {
			if x.State == CommissionApproved {
				x.move(CommissionPaid, RulePromoterPayout, NewAmount(x.Outstanding(), x.Amount.Currency),
					res.Entry.ID, p.PayoutID, now)
			}
			return nil
		}); err != nil {
			return res, err
		}
	}
	return res, nil
}
