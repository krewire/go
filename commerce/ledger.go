package commerce

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// This file is the store wallet's money ledger: a double-entry journal in
// integer minor units. It is NOT the tamper-evident audit ledger
// (model.VerificationLedger and the audit ledger issues #325–#330): that one
// chains evidence blocks, this one records who is owed how much. A journal
// entry may point at an audit block through EvidenceRef.

// Account names one balance inside a store's ledger. Accounts are plain
// strings so they key maps and serialise as-is; a party-scoped account ends in
// ":<party>". Every account is scoped to the entry's store.
type Account string

const (
	// AccountStorePending holds proceeds that are not withdrawable yet (the
	// provider has not settled them to the platform, or the finality window
	// has not passed).
	AccountStorePending Account = "store:pending"
	// AccountStoreAvailable is the withdrawable wallet balance.
	AccountStoreAvailable Account = "store:available"
	// AccountStorePayoutHold holds requested payouts until they complete or fail.
	AccountStorePayoutHold Account = "store:payout_hold"
	// AccountGatewayClearing is the payment gateway: a settlement debits it by
	// the gross amount the customer paid.
	AccountGatewayClearing Account = "gateway:clearing"
	// AccountGatewayFees and AccountGatewayFeeVAT receive the gateway fee and
	// the VAT on that fee (#836), as separate lines.
	AccountGatewayFees   Account = "fees:gateway"
	AccountGatewayFeeVAT Account = "fees:gateway_vat"
	// AccountPlatformFees receives the application's own fee, when it takes one.
	AccountPlatformFees Account = "fees:platform"
	// AccountRefunds is money returned to customers.
	AccountRefunds Account = "external:refunds"
	// AccountPayouts is money paid out to the store's bank account.
	AccountPayouts Account = "external:payouts"
	// AccountAdjustments is the counter-account of manual adjustments.
	AccountAdjustments Account = "platform:adjustments"
)

// Promoter accounts (affiliates and dropfiliates, #841). Their sum is the
// commission and markup expense of the store.
const promoterPrefix = "promoter:"

// PromoterPending is a promoter's commission or markup that is not final yet.
func PromoterPending(party string) Account { return Account(promoterPrefix + "pending:" + party) }

// PromoterPayable is a promoter's released commission, owed but not paid.
func PromoterPayable(party string) Account { return Account(promoterPrefix + "payable:" + party) }

// PromoterPaid is commission paid out to a promoter.
func PromoterPaid(party string) Account { return Account(promoterPrefix + "paid:" + party) }

// IsStore reports whether a belongs to the store's wallet (pending,
// available or payout hold).
func (a Account) IsStore() bool { return strings.HasPrefix(string(a), "store:") }

// IsPromoter reports whether a is a promoter account.
func (a Account) IsPromoter() bool { return strings.HasPrefix(string(a), promoterPrefix) }

// EntryKind classifies a journal entry. It selects the posting rule.
type EntryKind string

const (
	EntrySettlement        EntryKind = "settlement"
	EntryRelease           EntryKind = "release"
	EntryRefund            EntryKind = "refund"
	EntryPayoutRequested   EntryKind = "payout_requested"
	EntryPayoutCompleted   EntryKind = "payout_completed"
	EntryPayoutFailed      EntryKind = "payout_failed"
	EntryAdjustment        EntryKind = "adjustment"
	EntryReversal          EntryKind = "reversal"
	EntryCommissionRelease EntryKind = "commission_release"
	EntryPromoterPayout    EntryKind = "promoter_payout"
)

var entryKinds = map[EntryKind]bool{EntrySettlement: true, EntryRelease: true, EntryRefund: true,
	EntryPayoutRequested: true, EntryPayoutCompleted: true, EntryPayoutFailed: true, EntryAdjustment: true,
	EntryReversal: true, EntryCommissionRelease: true, EntryPromoterPayout: true}

// Posting is one line of a journal entry. A positive Amount credits Account,
// a negative Amount debits it; an account's balance is the sum of its
// postings, so store and promoter balances are positive when money is owed to
// them and the gateway clearing account carries the opposite sign.
type Posting struct {
	Account Account `json:"account"`
	Amount  Amount  `json:"amount"`
	Memo    string  `json:"memo,omitempty"`
}

// LedgerApproval records the approval of a payout or manual adjustment.
type LedgerApproval struct {
	Required  bool      `json:"required"`
	Threshold Amount    `json:"threshold,omitzero"`
	Approved  bool      `json:"approved"`
	Approver  string    `json:"approver,omitempty"`
	Note      string    `json:"note,omitempty"`
	DecidedAt time.Time `json:"decided_at,omitzero"`
}

// JournalEntry is one balanced, immutable ledger entry. Store assigns ID and
// Seq on append; nothing is ever edited in place, and a correction is a new
// entry (Kind EntryReversal, Reverses = the corrected entry's ID).
type JournalEntry struct {
	ID    string `json:"id"`
	Seq   int64  `json:"seq"`
	Store string `json:"store"`
	// Key is the idempotency key: a second append with the same key has no effect.
	Key      EntryKey        `json:"key"`
	Kind     EntryKind       `json:"kind"`
	OrderID  string          `json:"order_id,omitempty"`
	Ref      string          `json:"ref,omitempty"`
	Reverses string          `json:"reverses,omitempty"`
	At       time.Time       `json:"at"`
	Actor    string          `json:"actor,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	Postings []Posting       `json:"postings"`
	Approval *LedgerApproval `json:"approval,omitempty"`
	// EvidenceRef optionally points at a block of the tamper-evident audit
	// ledger that recorded Digest.
	EvidenceRef string            `json:"evidence_ref,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// EntryKey is the idempotency key of a journal entry, unique per store.
type EntryKey string

// LedgerKey builds "<kind>:<part>:…" with each part query-escaped, the same
// scheme as NewIdempotencyKey, so an ID containing ':' cannot forge a key.
func LedgerKey(kind EntryKind, parts ...string) EntryKey {
	out := string(kind)
	for _, p := range parts {
		out += ":" + url.QueryEscape(p)
	}
	return EntryKey(out)
}

// Validate enforces the write-time rules: a store, key and known kind; at
// least two postings; no zero lines; supported currencies; and, per currency,
// total credits equal total debits (the signed sum is zero).
func (e JournalEntry) Validate() error {
	switch {
	case e.Store == "":
		return ledgerErr(LedgerInvalidEntry, "entry needs a store")
	case e.Key == "":
		return ledgerErr(LedgerInvalidEntry, "entry needs an idempotency key")
	case !entryKinds[e.Kind]:
		return ledgerErr(LedgerInvalidEntry, "unknown entry kind %q", e.Kind)
	case len(e.Postings) < 2:
		return ledgerErr(LedgerUnbalanced, "entry %s has %d posting(s); double entry needs at least two", e.Key,
			len(e.Postings))
	}
	sums := map[Currency]int64{}
	for i, p := range e.Postings {
		if p.Account == "" {
			return ledgerErr(LedgerInvalidEntry, "posting %d has no account", i)
		}
		if err := p.Amount.Validate(); err != nil {
			return ledgerErr(LedgerInvalidEntry, "posting %d: %v", i, err)
		}
		if p.Amount.Minor == 0 {
			return ledgerErr(LedgerInvalidEntry, "posting %d to %s is zero", i, p.Account)
		}
		s, err := addInt(sums[p.Amount.Currency], p.Amount.Minor)
		if err != nil {
			return ledgerErr(LedgerInvalidEntry, "entry %s overflows int64", e.Key)
		}
		sums[p.Amount.Currency] = s
	}
	for c, s := range sums {
		if s != 0 {
			return ledgerErr(LedgerUnbalanced, "entry %s does not balance in %s: debits and credits differ by %d",
				e.Key, c, s)
		}
	}
	return nil
}

// Debits and Credits return the entry's total debits and credits in currency
// c as positive numbers. A valid entry has Debits(c) == Credits(c).
func (e JournalEntry) Debits(c Currency) int64  { return e.side(c, -1) }
func (e JournalEntry) Credits(c Currency) int64 { return e.side(c, 1) }

func (e JournalEntry) side(c Currency, sign int64) int64 {
	var n int64
	for _, p := range e.Postings {
		if p.Amount.Currency == c && p.Amount.Minor*sign > 0 {
			n += p.Amount.Minor * sign
		}
	}
	return n
}

// Amount returns the sum of the entry's postings to account a in currency c.
func (e JournalEntry) Amount(a Account, c Currency) int64 {
	var n int64
	for _, p := range e.Postings {
		if p.Account == a && p.Amount.Currency == c {
			n += p.Amount.Minor
		}
	}
	return n
}

// Digest is the hex SHA-256 of the entry's content (everything but ID, Seq
// and EvidenceRef). Record it in the audit ledger for tamper evidence; it is
// also how a replayed key is checked for a changed payload.
func (e JournalEntry) Digest() string {
	e.ID, e.Seq, e.EvidenceRef = "", 0, ""
	e.At = e.At.UTC()
	if e.Approval != nil {
		a := *e.Approval
		a.DecidedAt = a.DecidedAt.UTC()
		e.Approval = &a
	}
	b, _ := json.Marshal(e) // maps marshal with sorted keys
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// sameRequest reports whether a replay with the same key asks for the same
// postings. Time, actor and approval may differ between retries.
func (e JournalEntry) sameRequest(o JournalEntry) bool {
	if e.Kind != o.Kind || e.OrderID != o.OrderID || e.Ref != o.Ref || len(e.Postings) != len(o.Postings) {
		return false
	}
	a, b := sortedPostings(e.Postings), sortedPostings(o.Postings)
	for i := range a {
		if a[i].Account != b[i].Account || a[i].Amount != b[i].Amount {
			return false
		}
	}
	return true
}

func sortedPostings(ps []Posting) []Posting {
	out := append([]Posting(nil), ps...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Account != out[j].Account {
			return out[i].Account < out[j].Account
		}
		return out[i].Amount.Minor < out[j].Amount.Minor
	})
	return out
}

func cloneEntry(e JournalEntry) JournalEntry {
	e.Postings = append([]Posting(nil), e.Postings...)
	if e.Approval != nil {
		a := *e.Approval
		e.Approval = &a
	}
	if e.Meta != nil {
		m := make(map[string]string, len(e.Meta))
		for k, v := range e.Meta {
			m[k] = v
		}
		e.Meta = m
	}
	return e
}

// LedgerErrorCode classifies a *LedgerError.
type LedgerErrorCode string

const (
	LedgerInvalidEntry      LedgerErrorCode = "invalid_entry"
	LedgerUnbalanced        LedgerErrorCode = "unbalanced"
	LedgerInsufficientFunds LedgerErrorCode = "insufficient_funds"
	LedgerKeyConflict       LedgerErrorCode = "key_conflict"
	LedgerInvalidState      LedgerErrorCode = "invalid_state"
	LedgerNotFound          LedgerErrorCode = "not_found"
	LedgerApprovalRequired  LedgerErrorCode = "approval_required"
	LedgerNotApproved       LedgerErrorCode = "not_approved"
)

// Sentinels matched by errors.Is on a *LedgerError.
var (
	// ErrUnbalanced: an entry's debits and credits differ. HTTP 422.
	ErrUnbalanced = errors.New("commerce: unbalanced journal entry")
	// ErrInsufficientFunds: the posting would overdraw a balance the store
	// policy protects. HTTP 409.
	ErrInsufficientFunds = errors.New("commerce: insufficient funds")
)

// LedgerError is the typed error of the ledger; match it with errors.As, or
// errors.Is against ErrUnbalanced, ErrInsufficientFunds, ErrValidation,
// ErrConflict, ErrInvalidTransition, ErrApprovalRequired or ErrNotApproved.
type LedgerError struct {
	Code    LedgerErrorCode `json:"code"`
	Message string          `json:"message"`
	// Account, Balance and Shortfall are set for insufficient_funds.
	Account   Account `json:"account,omitempty"`
	Balance   Amount  `json:"balance,omitzero"`
	Shortfall Amount  `json:"shortfall,omitzero"`
}

func (e *LedgerError) Error() string { return "commerce ledger: " + string(e.Code) + ": " + e.Message }

// Is maps codes onto the package's sentinels.
func (e *LedgerError) Is(target error) bool {
	switch e.Code {
	case LedgerUnbalanced:
		return target == ErrUnbalanced || target == ErrValidation
	case LedgerInvalidEntry:
		return target == ErrValidation
	case LedgerInsufficientFunds:
		return target == ErrInsufficientFunds
	case LedgerKeyConflict:
		return target == ErrConflict
	case LedgerInvalidState:
		return target == ErrInvalidTransition
	case LedgerNotFound:
		return target == ErrEntryNotFound
	case LedgerApprovalRequired:
		return target == ErrApprovalRequired
	case LedgerNotApproved:
		return target == ErrNotApproved
	}
	return false
}

// ErrEntryNotFound: no entry with that ID or key. HTTP 404.
var ErrEntryNotFound = errors.New("commerce: journal entry not found")

func ledgerErr(code LedgerErrorCode, format string, args ...any) *LedgerError {
	return &LedgerError{Code: code, Message: fmt.Sprintf(format, args...)}
}
