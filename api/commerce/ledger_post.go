package commerce

import (
	"context"
	"errors"
	"strings"
	"time"
)

// StorePolicy is a store's wallet configuration.
type StorePolicy struct {
	// AllowNegativeAvailable lets refunds, commission clawbacks and reversals
	// drive store:available below zero (the store then owes the platform).
	// Payout requests and manual adjustments never overdraw.
	AllowNegativeAvailable bool `json:"allow_negative_available"`
	// ApprovalThreshold: a payout or manual adjustment whose magnitude is
	// above it, or in another currency, needs approval. A zero threshold
	// requires approval for every payout and adjustment.
	ApprovalThreshold Amount `json:"approval_threshold,omitzero"`
}

// LedgerApprovalRequest is what the approver is asked to decide.
type LedgerApprovalRequest struct {
	Store  string    `json:"store"`
	Kind   EntryKind `json:"kind"`
	Amount Amount    `json:"amount"`
	Ref    string    `json:"ref"`
	Actor  string    `json:"actor"`
	Reason string    `json:"reason,omitempty"`
}

// LedgerApprover decides on a payout or adjustment above the threshold. It
// must return Approved with a non-empty Approver to let the posting through.
type LedgerApprover func(ctx context.Context, req LedgerApprovalRequest) (LedgerApproval, error)

// Ledger applies the posting rules of a store wallet on a LedgerStore.
type Ledger struct {
	Store LedgerStore
	// Policy returns a store's policy; nil means the zero StorePolicy.
	Policy func(ctx context.Context, store string) (StorePolicy, error)
	// Approve is called for payouts and adjustments that need approval. When
	// it is nil such postings fail with ErrApprovalRequired.
	Approve LedgerApprover
	// Evidence, when set, records a new entry in the audit ledger (for example
	// its Digest) and returns the reference stored in EvidenceRef.
	Evidence func(ctx context.Context, e JournalEntry) (string, error)
	Now      func() time.Time
}

// PostResult is the outcome of a posting. Posted is false when the
// idempotency key had already been posted; Entry is then the earlier entry.
type PostResult struct {
	Entry  JournalEntry `json:"entry"`
	Posted bool         `json:"posted"`
}

func (l Ledger) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l Ledger) policy(ctx context.Context, store string) (StorePolicy, error) {
	if l.Policy == nil {
		return StorePolicy{}, nil
	}
	return l.Policy(ctx, store)
}

// errStale marks a guard that saw balances change since the entry was built;
// post rebuilds the entry and tries again.
var errStale = errors.New("commerce ledger: balances changed while posting")

const maxPostAttempts = 8

// post builds an entry, returns an earlier entry with the same key, otherwise
// records evidence and appends it under guard. build runs again when the
// guard reports errStale.
//
// same, when set, tells whether an earlier entry with the key answers this
// request; a replay that asks for something else fails with
// LedgerKeyConflict instead of silently returning the earlier entry.
func (l Ledger) post(ctx context.Context, store string, key EntryKey, same func(JournalEntry) bool,
	build func() (JournalEntry, LedgerGuard, error)) (PostResult, error) {
	if l.Store == nil {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "ledger has no store")
	}
	for range maxPostAttempts {
		if prev, err := l.Store.Get(ctx, store, key); err == nil {
			return replay(prev, same)
		} else if !errors.Is(err, ErrEntryNotFound) {
			return PostResult{}, err
		}
		e, guard, err := build()
		if errors.Is(err, errNothingToPost) {
			return PostResult{}, nil
		}
		if err != nil {
			return PostResult{}, err
		}
		e.Store, e.Key = store, key
		if e.At.IsZero() {
			e.At = l.now()
		}
		if l.Evidence != nil && e.EvidenceRef == "" {
			if e.EvidenceRef, err = l.Evidence(ctx, e); err != nil {
				return PostResult{}, err
			}
		}
		got, appended, err := l.Store.Append(ctx, e, guard)
		if errors.Is(err, errStale) {
			continue
		}
		if err != nil {
			return PostResult{}, err
		}
		return PostResult{Entry: got, Posted: appended}, nil
	}
	return PostResult{}, ledgerErr(LedgerInvalidState, "balances kept changing; retry the posting")
}

func replay(prev JournalEntry, same func(JournalEntry) bool) (PostResult, error) {
	if same != nil && !same(prev) {
		return PostResult{}, ledgerErr(LedgerKeyConflict, "key %s was already posted as entry %s with other amounts",
			prev.Key, prev.ID)
	}
	return PostResult{Entry: prev}, nil
}

// sameAmount matches a replay by the amount posted to account a.
func sameAmount(a Account, amt Amount) func(JournalEntry) bool {
	return func(prev JournalEntry) bool { return prev.Amount(a, amt.Currency) == amt.Minor }
}

// funds checks that e leaves every store account non-negative. Only
// store:available may go negative, and only when allowNegative is set.
func funds(v LedgerView, e JournalEntry, allowNegative bool) error {
	for _, p := range e.Postings {
		if !p.Account.IsStore() || p.Amount.Minor >= 0 {
			continue
		}
		if p.Account == AccountStoreAvailable && allowNegative {
			continue
		}
		c := p.Amount.Currency
		bal := v.Balance(p.Account, c)
		after := bal + e.Amount(p.Account, c)
		if after < 0 {
			err := ledgerErr(LedgerInsufficientFunds, "%s would fall to %d %s", p.Account, after, c)
			err.Account, err.Balance, err.Shortfall = p.Account, NewAmount(bal, c), NewAmount(-after, c)
			return err
		}
	}
	return nil
}

// approve runs the approval step for a payout or adjustment. It fails closed.
func (l Ledger) approve(ctx context.Context, p StorePolicy, req LedgerApprovalRequest) (*LedgerApproval, error) {
	mag := req.Amount.Minor
	if mag < 0 {
		mag = -mag
	}
	t := p.ApprovalThreshold
	a := &LedgerApproval{Threshold: t}
	a.Required = t.Minor == 0 || t.Currency != req.Amount.Currency || mag > t.Minor
	if !a.Required {
		return a, nil
	}
	if l.Approve == nil {
		return nil, ledgerErr(LedgerApprovalRequired, "%s of %s needs approval and no approver is configured",
			req.Kind, req.Amount)
	}
	got, err := l.Approve(ctx, req)
	if err != nil {
		return nil, ledgerErr(LedgerNotApproved, "approver failed: %v", err)
	}
	if !got.Approved || got.Approver == "" {
		return nil, ledgerErr(LedgerNotApproved, "%s %s was not approved", req.Kind, req.Ref)
	}
	got.Required, got.Threshold = true, t
	if got.DecidedAt.IsZero() {
		got.DecidedAt = l.now()
	}
	return &got, nil
}

// PartyAmount is an amount owed to a promoter (affiliate commission or
// dropfiliate markup).
type PartyAmount struct {
	Party  string `json:"party"`
	Amount Amount `json:"amount"`
	Memo   string `json:"memo,omitempty"`
}

// SettlementPosting is a confirmed payment, split into its parts. Gross is
// what the customer paid; the store receives Gross − Fee − FeeVAT −
// PlatformFee − Σ Promoters into store:pending.
type SettlementPosting struct {
	Store       string        `json:"store"`
	OrderID     string        `json:"order_id"`
	Ref         string        `json:"ref,omitempty"`
	Gross       Amount        `json:"gross"`
	Fee         Amount        `json:"fee,omitzero"`
	FeeVAT      Amount        `json:"fee_vat,omitzero"`
	PlatformFee Amount        `json:"platform_fee,omitzero"`
	Promoters   []PartyAmount `json:"promoters,omitempty"`
	At          time.Time     `json:"at"`
	Meta        map[string]string
}

// SettlementFromOrder takes gross, fee and fee VAT from a paid order's totals
// (#836, #839).
func SettlementFromOrder(store string, o Order) SettlementPosting {
	return SettlementPosting{Store: store, OrderID: o.ID, Ref: o.TransactionID, Gross: o.Totals.CustomerTotal,
		Fee: o.Totals.Fee.Fee, FeeVAT: o.Totals.Fee.FeeVAT, At: o.PaidAt}
}

// PostSettlement posts a settlement once per order (key settlement:<order>).
// Fees, fee VAT, the platform fee and each promoter get their own line so
// statistics reconcile with the gateway's settlement report.
func (l Ledger) PostSettlement(ctx context.Context, s SettlementPosting) (PostResult, error) {
	if s.Store == "" || s.OrderID == "" {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "settlement needs a store and an order ID")
	}
	cur := s.Gross.Currency
	if s.Gross.Minor <= 0 {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "settlement gross must be positive")
	}
	ps := []Posting{{Account: AccountGatewayClearing, Amount: NewAmount(-s.Gross.Minor, cur), Memo: "gross"}}
	net := s.Gross.Minor
	add := func(a Account, amt Amount, memo string) error {
		if amt.Minor == 0 {
			return nil
		}
		if amt.Minor < 0 || amt.Currency != cur {
			return ledgerErr(LedgerInvalidEntry, "%s must be a non-negative amount in %s", memo, cur)
		}
		net -= amt.Minor
		ps = append(ps, Posting{Account: a, Amount: amt, Memo: memo})
		return nil
	}
	if err := errors.Join(add(AccountGatewayFees, s.Fee, "gateway fee"),
		add(AccountGatewayFeeVAT, s.FeeVAT, "VAT on gateway fee"),
		add(AccountPlatformFees, s.PlatformFee, "platform fee")); err != nil {
		return PostResult{}, err
	}
	for _, p := range s.Promoters {
		if p.Party == "" {
			return PostResult{}, ledgerErr(LedgerInvalidEntry, "promoter amount without party")
		}
		if err := add(PromoterPending(p.Party), p.Amount, "promoter "+p.Party+" "+p.Memo); err != nil {
			return PostResult{}, err
		}
	}
	if net < 0 {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "deductions exceed gross by %d", -net)
	}
	if net > 0 {
		ps = append(ps, Posting{Account: AccountStorePending, Amount: NewAmount(net, cur), Memo: "store net"})
	}
	e := JournalEntry{Kind: EntrySettlement, OrderID: s.OrderID, Ref: s.Ref, At: s.At, Postings: ps,
		Actor: "settlement", Meta: s.Meta}
	return l.post(ctx, s.Store, LedgerKey(EntrySettlement, s.OrderID), e.sameRequest,
		func() (JournalEntry, LedgerGuard, error) { return e, nil, nil })
}

// Release moves what is still pending for an order to store:available, once
// (key release:<order>). Call it when the provider has settled the funds and
// the order is final. Posted is false and Entry empty when nothing is pending.
func (l Ledger) Release(ctx context.Context, store, orderID string, cur Currency) (PostResult, error) {
	return l.post(ctx, store, LedgerKey(EntryRelease, orderID), nil, func() (JournalEntry, LedgerGuard, error) {
		pending, err := l.orderBalance(ctx, store, orderID, AccountStorePending, cur)
		if err != nil || pending <= 0 {
			return JournalEntry{}, nil, errNothing(err)
		}
		e := JournalEntry{Kind: EntryRelease, OrderID: orderID, Actor: "system", Postings: []Posting{
			{Account: AccountStorePending, Amount: NewAmount(-pending, cur)},
			{Account: AccountStoreAvailable, Amount: NewAmount(pending, cur)}}}
		return e, func(v LedgerView, _ JournalEntry) error {
			if v.OrderBalance(orderID, AccountStorePending, cur) != pending {
				return errStale
			}
			return nil
		}, nil
	})
}

// errNothingToPost ends a posting that has nothing to move; callers see a
// zero PostResult and no error.
var errNothingToPost = errors.New("nothing to post")

func errNothing(err error) error {
	if err != nil {
		return err
	}
	return errNothingToPost
}

func (l Ledger) orderBalance(ctx context.Context, store, orderID string, a Account, c Currency) (int64, error) {
	es, err := l.Store.Entries(ctx, store, EntryFilter{OrderID: orderID})
	var n int64
	for _, e := range es {
		n += e.Amount(a, c)
	}
	return n, err
}

// RefundPosting is money returned to a customer for a settled order.
type RefundPosting struct {
	Store    string    `json:"store"`
	OrderID  string    `json:"order_id"`
	RefundID string    `json:"refund_id"`
	Amount   Amount    `json:"amount"`
	At       time.Time `json:"at"`
	Actor    string    `json:"actor,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	// returns are promoter debits (cancelled pending commission or clawed back
	// payable commission) posted in the same entry as the refund, so the
	// refund and its clawback succeed or fail together (#841).
	returns []Posting
	meta    map[string]string
}

// PostRefund posts a refund once per refund ID. It takes the amount from the
// order's pending balance first, then from store:available. Refunds of an
// order never exceed its settled gross. When store:available would go
// negative and the policy does not allow it, it fails with ErrInsufficientFunds.
// Gateway fees are not returned.
func (l Ledger) PostRefund(ctx context.Context, r RefundPosting) (PostResult, error) {
	if r.Store == "" || r.OrderID == "" || r.RefundID == "" || r.Amount.Minor <= 0 {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "refund needs store, order, refund ID and a positive amount")
	}
	pol, err := l.policy(ctx, r.Store)
	if err != nil {
		return PostResult{}, err
	}
	cur, amt := r.Amount.Currency, r.Amount.Minor
	return l.post(ctx, r.Store, LedgerKey(EntryRefund, r.RefundID),
		sameAmount(AccountRefunds, r.Amount), func() (JournalEntry, LedgerGuard, error) {
			pending, err := l.orderBalance(ctx, r.Store, r.OrderID, AccountStorePending, cur)
			if err != nil {
				return JournalEntry{}, nil, err
			}
			var cp, ca int64 // promoter money returned to the store's pending and available balances
			for _, p := range r.returns {
				if strings.HasPrefix(string(p.Account), string(PromoterPending(""))) {
					cp -= p.Amount.Minor
				} else {
					ca -= p.Amount.Minor
				}
			}
			fromPending := min(max(pending+cp, 0), amt)
			e := JournalEntry{Kind: EntryRefund, OrderID: r.OrderID, Ref: r.RefundID, At: r.At, Actor: r.Actor,
				Reason: r.Reason, Meta: r.meta, Postings: append([]Posting{{Account: AccountRefunds, Amount: r.Amount}},
					r.returns...)}
			if n := cp - fromPending; n != 0 {
				e.Postings = append(e.Postings, Posting{Account: AccountStorePending, Amount: NewAmount(n, cur)})
			}
			if n := ca - (amt - fromPending); n != 0 {
				e.Postings = append(e.Postings, Posting{Account: AccountStoreAvailable, Amount: NewAmount(n, cur)})
			}
			return e, func(v LedgerView, e JournalEntry) error {
				if max(v.OrderBalance(r.OrderID, AccountStorePending, cur), 0) != max(pending, 0) {
					return errStale
				}
				gross := -v.OrderBalance(r.OrderID, AccountGatewayClearing, cur)
				refunded := v.OrderBalance(r.OrderID, AccountRefunds, cur)
				if gross <= 0 {
					return ledgerErr(LedgerInvalidState, "order %s has no settlement in %s", r.OrderID, cur)
				}
				if refunded+amt > gross {
					return ledgerErr(LedgerInvalidState, "refunds of order %s would total %d, above the settled %d",
						r.OrderID, refunded+amt, gross)
				}
				return funds(v, e, pol.AllowNegativeAvailable)
			}, nil
		})
}

// PayoutRequest asks to withdraw from store:available.
type PayoutRequest struct {
	Store    string `json:"store"`
	PayoutID string `json:"payout_id"`
	Amount   Amount `json:"amount"`
	Actor    string `json:"actor"`
	Reason   string `json:"reason,omitempty"`
}

// RequestPayout moves Amount from store:available to store:payout_hold after
// the approval step. It never overdraws, whatever the policy.
func (l Ledger) RequestPayout(ctx context.Context, p PayoutRequest) (PostResult, error) {
	if p.Store == "" || p.PayoutID == "" || p.Actor == "" || p.Amount.Minor <= 0 {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "payout needs store, payout ID, actor and a positive amount")
	}
	return l.approved(ctx, p.Store, LedgerKey(EntryPayoutRequested, p.PayoutID), LedgerApprovalRequest{
		Store: p.Store, Kind: EntryPayoutRequested, Amount: p.Amount, Ref: p.PayoutID, Actor: p.Actor,
		Reason: p.Reason}, []Posting{
		{Account: AccountStoreAvailable, Amount: NewAmount(-p.Amount.Minor, p.Amount.Currency)},
		{Account: AccountStorePayoutHold, Amount: p.Amount}})
}

// approved posts a payout request or adjustment after the approval step.
func (l Ledger) approved(ctx context.Context, store string, key EntryKey, req LedgerApprovalRequest,
	ps []Posting) (PostResult, error) {
	same := func(prev JournalEntry) bool {
		return (JournalEntry{Kind: req.Kind, Ref: req.Ref, Postings: ps}).sameRequest(prev)
	}
	if prev, err := l.Store.Get(ctx, store, key); err == nil {
		return replay(prev, same)
	}
	pol, err := l.policy(ctx, store)
	if err != nil {
		return PostResult{}, err
	}
	appr, err := l.approve(ctx, pol, req)
	if err != nil {
		return PostResult{}, err
	}
	return l.post(ctx, store, key, same, func() (JournalEntry, LedgerGuard, error) {
		return JournalEntry{Kind: req.Kind, Ref: req.Ref, Actor: req.Actor, Reason: req.Reason, Approval: appr,
			Postings: ps}, func(v LedgerView, e JournalEntry) error { return funds(v, e, false) }, nil
	})
}

// CompletePayout records that the transfer of a requested payout succeeded.
func (l Ledger) CompletePayout(ctx context.Context, store, payoutID, actor string) (PostResult, error) {
	return l.settlePayout(ctx, store, payoutID, actor, "", EntryPayoutCompleted, AccountPayouts)
}

// FailPayout returns a requested payout to store:available.
func (l Ledger) FailPayout(ctx context.Context, store, payoutID, actor, reason string) (PostResult, error) {
	return l.settlePayout(ctx, store, payoutID, actor, reason, EntryPayoutFailed, AccountStoreAvailable)
}

func (l Ledger) settlePayout(ctx context.Context, store, payoutID, actor, reason string, kind EntryKind,
	to Account) (PostResult, error) {
	if actor == "" {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "%s needs an actor", kind)
	}
	if l.Store == nil {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "ledger has no store")
	}
	req, err := l.Store.Get(ctx, store, LedgerKey(EntryPayoutRequested, payoutID))
	if err != nil {
		return PostResult{}, err
	}
	other := EntryPayoutFailed
	if kind == EntryPayoutFailed {
		other = EntryPayoutCompleted
	}
	ps := make([]Posting, 0, 2)
	for _, p := range req.Postings {
		if p.Account == AccountStorePayoutHold {
			ps = append(ps, Posting{Account: AccountStorePayoutHold, Amount: NewAmount(-p.Amount.Minor,
				p.Amount.Currency)}, Posting{Account: to, Amount: p.Amount})
		}
	}
	return l.post(ctx, store, LedgerKey(kind, payoutID), nil, func() (JournalEntry, LedgerGuard, error) {
		return JournalEntry{Kind: kind, Ref: payoutID, Actor: actor, Reason: reason, Postings: ps},
			func(v LedgerView, e JournalEntry) error {
				if _, done := v.ByKey(LedgerKey(other, payoutID)); done {
					return ledgerErr(LedgerInvalidState, "payout %s is already %s", payoutID, other)
				}
				return funds(v, e, false)
			}, nil
	})
}

// Adjustment is a manual correction of store:available. Amount is signed:
// positive credits the store. Key makes it idempotent; Actor and Reason are
// required.
type Adjustment struct {
	Store   string `json:"store"`
	Key     string `json:"key"`
	Amount  Amount `json:"amount"`
	OrderID string `json:"order_id,omitempty"`
	Actor   string `json:"actor"`
	Reason  string `json:"reason"`
}

// Adjust posts a manual adjustment after the approval step. A negative
// adjustment never overdraws store:available.
func (l Ledger) Adjust(ctx context.Context, a Adjustment) (PostResult, error) {
	if a.Store == "" || a.Key == "" || a.Actor == "" || a.Reason == "" || a.Amount.Minor == 0 {
		return PostResult{}, ledgerErr(LedgerInvalidEntry,
			"adjustment needs store, key, actor, reason and a non-zero amount")
	}
	return l.approved(ctx, a.Store, LedgerKey(EntryAdjustment, a.Key), LedgerApprovalRequest{Store: a.Store,
		Kind: EntryAdjustment, Amount: a.Amount, Ref: a.Key, Actor: a.Actor, Reason: a.Reason}, []Posting{
		{Account: AccountStoreAvailable, Amount: a.Amount},
		{Account: AccountAdjustments, Amount: NewAmount(-a.Amount.Minor, a.Amount.Currency)}})
}

// reversible lists the entry kinds Reverse may undo. Payouts are undone with
// FailPayout and promoter entries through the collaboration rules.
var reversible = map[EntryKind]bool{EntrySettlement: true, EntryRelease: true, EntryRefund: true,
	EntryAdjustment: true}

// Reverse posts the compensating entry of entryID: every posting negated,
// Reverses set, key reversal:<entryID>. The original is never touched.
func (l Ledger) Reverse(ctx context.Context, store, entryID, actor, reason string) (PostResult, error) {
	if actor == "" || reason == "" {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "reversal needs an actor and a reason")
	}
	pol, err := l.policy(ctx, store)
	if err != nil {
		return PostResult{}, err
	}
	return l.post(ctx, store, LedgerKey(EntryReversal, entryID), nil, func() (JournalEntry, LedgerGuard, error) {
		es, err := l.Store.Entries(ctx, store, EntryFilter{})
		if err != nil {
			return JournalEntry{}, nil, err
		}
		for _, orig := range es {
			if orig.ID != entryID {
				continue
			}
			if !reversible[orig.Kind] {
				return JournalEntry{}, nil, ledgerErr(LedgerInvalidState, "%s entries cannot be reversed", orig.Kind)
			}
			e := JournalEntry{Kind: EntryReversal, Reverses: entryID, OrderID: orig.OrderID, Ref: orig.Ref,
				Actor: actor, Reason: reason}
			for _, p := range orig.Postings {
				e.Postings = append(e.Postings, Posting{Account: p.Account, Memo: "reversal of " + entryID,
					Amount: NewAmount(-p.Amount.Minor, p.Amount.Currency)})
			}
			return e, func(v LedgerView, e JournalEntry) error { return funds(v, e, pol.AllowNegativeAvailable) }, nil
		}
		return JournalEntry{}, nil, ledgerErr(LedgerNotFound, "no entry %s in store %q", entryID, store)
	})
}

// PromoterPayout pays a promoter's whole positive payable balance.
type PromoterPayout struct {
	Store    string   `json:"store"`
	Party    string   `json:"party"`
	PayoutID string   `json:"payout_id"`
	Currency Currency `json:"currency"`
	Actor    string   `json:"actor"`
}

// PayPromoter moves the promoter's payable balance to promoter:paid after
// the same approval step as store payouts. Posted is false and Entry empty
// when nothing is payable (a clawback can leave the balance negative; it is
// offset against later commissions).
func (l Ledger) PayPromoter(ctx context.Context, p PromoterPayout) (PostResult, error) {
	if p.Store == "" || p.Party == "" || p.PayoutID == "" || p.Actor == "" {
		return PostResult{}, ledgerErr(LedgerInvalidEntry, "promoter payout needs store, party, payout ID and actor")
	}
	key := LedgerKey(EntryPromoterPayout, p.PayoutID)
	if prev, err := l.Store.Get(ctx, p.Store, key); err == nil {
		return PostResult{Entry: prev}, nil
	}
	acct, cur := PromoterPayable(p.Party), p.Currency
	es, err := l.Store.Entries(ctx, p.Store, EntryFilter{})
	if err != nil {
		return PostResult{}, err
	}
	var due int64
	for _, e := range es {
		due += e.Amount(acct, cur)
	}
	if due <= 0 {
		return PostResult{}, nil
	}
	pol, err := l.policy(ctx, p.Store)
	if err != nil {
		return PostResult{}, err
	}
	appr, err := l.approve(ctx, pol, LedgerApprovalRequest{Store: p.Store, Kind: EntryPromoterPayout,
		Amount: NewAmount(due, cur), Ref: p.PayoutID, Actor: p.Actor})
	if err != nil {
		return PostResult{}, err
	}
	return l.post(ctx, p.Store, key, nil, func() (JournalEntry, LedgerGuard, error) {
		return JournalEntry{Kind: EntryPromoterPayout, Ref: p.PayoutID, Actor: p.Actor, Approval: appr,
				Meta: map[string]string{"party": p.Party}, Postings: []Posting{
					{Account: acct, Amount: NewAmount(-due, cur)}, {Account: PromoterPaid(p.Party), Amount: NewAmount(due, cur)}}},
			func(v LedgerView, _ JournalEntry) error {
				if v.Balance(acct, cur) != due {
					return ledgerErr(LedgerInvalidState, "payable balance of %s changed; retry the payout", p.Party)
				}
				return nil
			}, nil
	})
}
