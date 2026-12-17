package commerce

import "strings"

// CollabRule identifies one rule of affiliate and dropfiliate collaboration.
// Every trace names the rules that decided it. CollabRules is the single
// source of the rule table in docs/modules/commerce.md; a test checks that
// the documented table and the table-driven tests both match it.
type CollabRule string

const (
	RuleReferralCode      CollabRule = "A1-referral-code"
	RuleAttributionWindow CollabRule = "A2-attribution-window"
	RuleLastClick         CollabRule = "A3-last-click"
	RuleSelfReferral      CollabRule = "A4-self-referral"
	RuleAffiliateDisabled CollabRule = "A5-affiliate-disabled"
	RuleNoReferral        CollabRule = "A6-no-referral"
	RuleCommissionBase    CollabRule = "C1-commission-base"
	RuleProductRate       CollabRule = "C2-product-rate"
	RuleBaseAllocation    CollabRule = "C3-base-allocation"
	RuleCommissionRound   CollabRule = "C4-rounding"
	RuleOrderSnapshot     CollabRule = "C5-order-snapshot"
	RuleMinMargin         CollabRule = "D1-min-margin"
	RuleMarkup            CollabRule = "D2-markup"
	RuleListingMismatch   CollabRule = "D3-listing-price-mismatch"
	RuleDiscountBearer    CollabRule = "D4-discount-bearer"
	RuleSelfPurchase      CollabRule = "D5-self-purchase"
	RulePendingAtSettle   CollabRule = "L1-pending-at-settlement"
	RuleReleaseAfterFinal CollabRule = "L2-release-after-finality"
	RuleRefundCancels     CollabRule = "L3-refund-before-release"
	RuleRefundClawback    CollabRule = "L4-refund-after-release"
	RuleProportional      CollabRule = "L5-proportional-reversal"
	RulePromoterPayout    CollabRule = "L6-promoter-payout"
)

// CollabRuleSpec is one row of the rule table.
type CollabRuleSpec struct {
	ID   CollabRule `json:"id"`
	Rule string     `json:"rule"`
}

// CollabRules is the rule catalogue, in table order.
var CollabRules = []CollabRuleSpec{
	{RuleReferralCode, "A referral is a code typed at checkout or a link carrying the code (`ReferralFromLink`). Codes match case-insensitively; an unknown code is ignored."},
	{RuleAttributionWindow, "A referral counts only if it happened at or before the order and no longer than the program's `Window` before it."},
	{RuleLastClick, "Of the referrals that count, the latest wins (last click); on a tie the one later in the list wins."},
	{RuleSelfReferral, "A referral by an affiliate whose customer keys include the buyer's earns nothing. It is ignored and the remaining referrals compete."},
	{RuleAffiliateDisabled, "A referral by a disabled affiliate is ignored."},
	{RuleNoReferral, "Without a counting referral no commission is earned; a `not_earned` record keeps the trace."},
	{RuleCommissionBase, "The base is the order total after discounts and before payment fees (`goods_after_discount`, default). `customer_paid` includes fees the customer bore; `merchant_net` is after fees."},
	{RuleProductRate, "Each product's rate in basis points overrides the program default; a rate of 0 makes the product ineligible."},
	{RuleBaseAllocation, "The base is split over the order lines in proportion to their totals, in integers, with leftover units going to the largest remainders (earlier line on a tie)."},
	{RuleCommissionRound, "Each line's commission is `allocated × rate / 10000`, rounded with the program's explicit rounding mode; the commission is the sum of the lines."},
	{RuleOrderSnapshot, "Commission and markup use the prices on the order and the listing snapshot taken at checkout; later price changes or deleted products do not change them."},
	{RuleMinMargin, "A dropfiliate selling price must be at least `base + ceil(base × pct_bps / 10000) + fixed`, from the store's `MinMargin`; otherwise it is rejected with `below_min_margin`."},
	{RuleMarkup, "Markup = (selling price − dropfiliate base price) × quantity of the listed product on the order."},
	{RuleListingMismatch, "If the order line was not priced at the snapshot's selling price, no markup is earned."},
	{RuleDiscountBearer, "Coupon discounts on listed lines are borne by the store by default; with `dropfiliate` as bearer the line's share of the discount reduces the markup, never below zero."},
	{RuleSelfPurchase, "A purchase by the listing's owner earns no markup; the store keeps the difference."},
	{RulePendingAtSettle, "Commissions and markups are posted as `promoter:pending:<id>` lines in the order's settlement entry, with state `pending`."},
	{RuleReleaseAfterFinal, "After the finality window from payment, pending amounts move to `promoter:payable:<id>` (state `approved`)."},
	{RuleRefundCancels, "A refund before release cancels the pending commission (returned to `store:pending`) in the refund's own entry; a full refund makes it `cancelled`."},
	{RuleRefundClawback, "A refund after release claws the commission back from `promoter:payable` to `store:available` in the refund's entry; a full refund makes it `reversed`. The payable balance may go negative and is offset against later commissions."},
	{RuleProportional, "A partial refund reverses `round_half_up(amount × refunded / gross)` in total, cumulatively, so a full refund reverses exactly the commission."},
	{RulePromoterPayout, "A promoter payout pays the positive payable balance, with the store's payout approval, and marks approved commissions `paid`."},
}

// CollabRuleTable renders CollabRules as the Markdown table in the docs.
func CollabRuleTable() string {
	var b strings.Builder
	b.WriteString("| Rule | Behaviour |\n|---|---|\n")
	for _, r := range CollabRules {
		b.WriteString("| `" + string(r.ID) + "` | " + r.Rule + " |\n")
	}
	return b.String()
}
