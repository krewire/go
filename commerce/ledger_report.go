package commerce

import (
	"context"
	"fmt"
	"time"
)

// WalletBalance is a store's balance derived from its entries. Total =
// Pending + Available + PayoutHold. LastSeq is the newest entry included.
type WalletBalance struct {
	Store      string   `json:"store"`
	Currency   Currency `json:"currency"`
	Pending    Amount   `json:"pending"`
	Available  Amount   `json:"available"`
	PayoutHold Amount   `json:"payout_hold"`
	Total      Amount   `json:"total"`
	LastSeq    int64    `json:"last_seq"`
}

// Balance sums the store's postings; nothing else is stored.
func (l Ledger) Balance(ctx context.Context, store string, cur Currency) (WalletBalance, error) {
	es, err := l.Store.Entries(ctx, store, EntryFilter{})
	if err != nil {
		return WalletBalance{}, err
	}
	var p, a, h, last int64
	for _, e := range es {
		p += e.Amount(AccountStorePending, cur)
		a += e.Amount(AccountStoreAvailable, cur)
		h += e.Amount(AccountStorePayoutHold, cur)
		last = e.Seq
	}
	return WalletBalance{Store: store, Currency: cur, Pending: NewAmount(p, cur), Available: NewAmount(a, cur),
		PayoutHold: NewAmount(h, cur), Total: NewAmount(p+a+h, cur), LastSeq: last}, nil
}

// StatementLine is one entry's effect on the statement's account.
type StatementLine struct {
	EntryID string    `json:"entry_id"`
	Seq     int64     `json:"seq"`
	Key     EntryKey  `json:"key"`
	Kind    EntryKind `json:"kind"`
	OrderID string    `json:"order_id,omitempty"`
	Ref     string    `json:"ref,omitempty"`
	At      time.Time `json:"at"`
	Amount  Amount    `json:"amount"`
	Balance Amount    `json:"balance"`
}

// Statement lists an account's movements in [From, To): Closing = Opening +
// Σ Lines.Amount, and every line names its entry.
type Statement struct {
	Store    string          `json:"store"`
	Account  Account         `json:"account"`
	Currency Currency        `json:"currency"`
	From     time.Time       `json:"from,omitzero"`
	To       time.Time       `json:"to,omitzero"`
	Opening  Amount          `json:"opening"`
	Closing  Amount          `json:"closing"`
	Lines    []StatementLine `json:"lines"`
}

// Statement returns the movements of account a in [from, to); zero times are
// open ends.
func (l Ledger) Statement(ctx context.Context, store string, a Account, cur Currency, from, to time.Time) (
	Statement, error) {
	es, err := l.Store.Entries(ctx, store, EntryFilter{To: to})
	if err != nil {
		return Statement{}, err
	}
	st := Statement{Store: store, Account: a, Currency: cur, From: from, To: to, Lines: []StatementLine{}}
	var bal int64
	for _, e := range es {
		n := e.Amount(a, cur)
		if n == 0 {
			continue
		}
		if !from.IsZero() && e.At.Before(from) {
			bal += n
			continue
		}
		if len(st.Lines) == 0 {
			st.Opening = NewAmount(bal, cur)
		}
		bal += n
		st.Lines = append(st.Lines, StatementLine{EntryID: e.ID, Seq: e.Seq, Key: e.Key, Kind: e.Kind,
			OrderID: e.OrderID, Ref: e.Ref, At: e.At, Amount: NewAmount(n, cur), Balance: NewAmount(bal, cur)})
	}
	if len(st.Lines) == 0 {
		st.Opening = NewAmount(bal, cur)
	}
	st.Closing = NewAmount(bal, cur)
	return st, nil
}

// Period is the bucket size of finance statistics.
type Period string

const (
	PeriodDay   Period = "day"
	PeriodWeek  Period = "week" // ISO weeks, starting Monday
	PeriodMonth Period = "month"
)

// FinanceBucket is one period of finance statistics. With Σ over the bucket's
// entries: Gross = −gateway:clearing, Fees = fees:gateway, FeeVAT =
// fees:gateway_vat, PlatformFees = fees:platform, Commissions = all promoter:
// accounts, Refunds = external:refunds, Adjustments = −platform:adjustments,
// Payouts = external:payouts, and
// Net = Gross − Fees − FeeVAT − PlatformFees − Commissions − Refunds + Adjustments,
// which always equals the change of the store accounts plus Payouts.
type FinanceBucket struct {
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"`
	Gross        int64     `json:"gross"`
	Fees         int64     `json:"fees"`
	FeeVAT       int64     `json:"fee_vat"`
	PlatformFees int64     `json:"platform_fees"`
	Commissions  int64     `json:"commissions"`
	Refunds      int64     `json:"refunds"`
	Adjustments  int64     `json:"adjustments"`
	Net          int64     `json:"net"`
	Payouts      int64     `json:"payouts"`
	// EntryIDs are the entries summed into this bucket.
	EntryIDs []string `json:"entry_ids"`
}

// FinanceSeries is a chart-ready time series: one bucket per period from the
// period containing From up to To, empty periods included. Amounts are minor
// units of Currency.
type FinanceSeries struct {
	Store    string          `json:"store"`
	Currency Currency        `json:"currency"`
	Period   Period          `json:"period"`
	Location string          `json:"location"`
	Buckets  []FinanceBucket `json:"buckets"`
}

// maxBuckets bounds a series so a typo in From cannot allocate forever.
const maxBuckets = 5000

// Finance aggregates entries into day, week or month buckets whose
// boundaries are midnights in loc (nil means UTC).
func (l Ledger) Finance(ctx context.Context, store string, cur Currency, p Period, loc *time.Location,
	from, to time.Time) (FinanceSeries, error) {
	if loc == nil {
		loc = time.UTC
	}
	if p != PeriodDay && p != PeriodWeek && p != PeriodMonth {
		return FinanceSeries{}, ledgerErr(LedgerInvalidEntry, "unknown period %q", p)
	}
	if !from.Before(to) {
		return FinanceSeries{}, ledgerErr(LedgerInvalidEntry, "from must be before to")
	}
	fs := FinanceSeries{Store: store, Currency: cur, Period: p, Location: loc.String()}
	for s := periodStart(from, p, loc); s.Before(to); s = nextPeriod(s, p) {
		if len(fs.Buckets) == maxBuckets {
			return FinanceSeries{}, ledgerErr(LedgerInvalidEntry, "range spans more than %d %ss", maxBuckets, p)
		}
		fs.Buckets = append(fs.Buckets, FinanceBucket{Start: s, End: nextPeriod(s, p), EntryIDs: []string{}})
	}
	es, err := l.Store.Entries(ctx, store, EntryFilter{From: fs.Buckets[0].Start, To: to})
	if err != nil {
		return FinanceSeries{}, err
	}
	i := 0
	for _, e := range es {
		for i < len(fs.Buckets) && !e.At.Before(fs.Buckets[i].End) {
			i++
		}
		if i == len(fs.Buckets) {
			break
		}
		b := &fs.Buckets[i]
		if b.add(e, cur) {
			b.EntryIDs = append(b.EntryIDs, e.ID)
		}
	}
	return fs, nil
}

// add sums e into b and reports whether e touched currency cur.
func (b *FinanceBucket) add(e JournalEntry, cur Currency) bool {
	touched := false
	for _, p := range e.Postings {
		if p.Amount.Currency != cur {
			continue
		}
		touched = true
		n := p.Amount.Minor
		switch {
		case p.Account == AccountGatewayClearing:
			b.Gross -= n
		case p.Account == AccountGatewayFees:
			b.Fees += n
		case p.Account == AccountGatewayFeeVAT:
			b.FeeVAT += n
		case p.Account == AccountPlatformFees:
			b.PlatformFees += n
		case p.Account.IsPromoter():
			b.Commissions += n
		case p.Account == AccountRefunds:
			b.Refunds += n
		case p.Account == AccountAdjustments:
			b.Adjustments -= n
		case p.Account == AccountPayouts:
			b.Payouts += n
		}
	}
	b.Net = b.Gross - b.Fees - b.FeeVAT - b.PlatformFees - b.Commissions - b.Refunds + b.Adjustments
	return touched
}

func periodStart(t time.Time, p Period, loc *time.Location) time.Time {
	t = t.In(loc)
	switch p {
	case PeriodMonth:
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
	case PeriodWeek:
		d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
		return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	default:
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	}
}

func nextPeriod(s time.Time, p Period) time.Time {
	switch p {
	case PeriodMonth:
		return s.AddDate(0, 1, 0)
	case PeriodWeek:
		return s.AddDate(0, 0, 7)
	default:
		return s.AddDate(0, 0, 1)
	}
}

// ProviderSettlementLine is one order in a payment provider's settlement
// report, as the application parsed it.
type ProviderSettlementLine struct {
	OrderID string `json:"order_id"`
	Gross   Amount `json:"gross"`
	Fee     Amount `json:"fee,omitzero"`
	FeeVAT  Amount `json:"fee_vat,omitzero"`
}

// ReconcileIssue is one difference between the ledger and a provider report.
// Code is missing_in_ledger, missing_in_report or amount_mismatch; EntryIDs
// point at the ledger entries involved.
type ReconcileIssue struct {
	Code     string   `json:"code"`
	OrderID  string   `json:"order_id"`
	Field    string   `json:"field,omitempty"`
	Ledger   int64    `json:"ledger"`
	Report   int64    `json:"report"`
	EntryIDs []string `json:"entry_ids,omitempty"`
}

// Reconcile compares the settlements (net of reversals) of entries in
// [from, to) with a provider report and returns every difference.
func (l Ledger) Reconcile(ctx context.Context, store string, cur Currency, from, to time.Time,
	report []ProviderSettlementLine) ([]ReconcileIssue, error) {
	es, err := l.Store.Entries(ctx, store, EntryFilter{})
	if err != nil {
		return nil, err
	}
	type sums struct {
		gross, fee, vat int64
		ids             []string
		inRange         bool
	}
	got := map[string]*sums{}
	var order []string
	for _, e := range es {
		if e.OrderID == "" || e.Amount(AccountGatewayClearing, cur) == 0 {
			continue
		}
		s := got[e.OrderID]
		if s == nil {
			s = &sums{}
			got[e.OrderID] = s
			order = append(order, e.OrderID)
		}
		s.gross -= e.Amount(AccountGatewayClearing, cur)
		s.fee += e.Amount(AccountGatewayFees, cur)
		s.vat += e.Amount(AccountGatewayFeeVAT, cur)
		s.ids = append(s.ids, e.ID)
		if e.Kind == EntrySettlement && !e.At.Before(from) && e.At.Before(to) {
			s.inRange = true
		}
	}
	var out []ReconcileIssue
	seen := map[string]bool{}
	for _, r := range report {
		seen[r.OrderID] = true
		s := got[r.OrderID]
		if s == nil {
			out = append(out, ReconcileIssue{Code: "missing_in_ledger", OrderID: r.OrderID, Field: "gross",
				Report: r.Gross.Minor})
			continue
		}
		for _, f := range []struct {
			name           string
			ledger, report Amount
		}{{"gross", NewAmount(s.gross, cur), r.Gross}, {"fee", NewAmount(s.fee, cur), r.Fee},
			{"fee_vat", NewAmount(s.vat, cur), r.FeeVAT}} {
			if f.report.Minor != f.ledger.Minor || f.report.Minor != 0 && f.report.Currency != cur {
				out = append(out, ReconcileIssue{Code: "amount_mismatch", OrderID: r.OrderID, Field: f.name,
					Ledger: f.ledger.Minor, Report: f.report.Minor, EntryIDs: s.ids})
			}
		}
	}
	for _, id := range order {
		if s := got[id]; s.inRange && !seen[id] && s.gross != 0 {
			out = append(out, ReconcileIssue{Code: "missing_in_report", OrderID: id, Field: "gross",
				Ledger: s.gross, EntryIDs: s.ids})
		}
	}
	return out, nil
}

// String renders an issue for logs and agents.
func (i ReconcileIssue) String() string {
	return fmt.Sprintf("%s %s %s: ledger %d, report %d (entries %v)", i.Code, i.OrderID, i.Field, i.Ledger,
		i.Report, i.EntryIDs)
}
