# `commerce`

Import: `pkg.krewire.com/go/api/commerce`

## Purpose

Payment gateway integration, payment tokenization, and webhook notification verification for Krewire monetization (Model C). Provides provider abstractions with adapters for Midtrans (Snap API, Core API, and SHA-512 signature verification for QRIS, Virtual Accounts, E-Wallets, and Credit Cards), DOKU Checkout (hosted checkout, status API, Checkout and SNAP notifications, SNAP access tokens) and Xendit Payment Sessions (hosted checkout, status, cancel, refunds).

## Main API

- `Provider` interface (every adapter):
  - `Name() string`
  - `CreatePayment(ctx context.Context, req PaymentRequest) (*PaymentResponse, error)`
  - `GetStatus(ctx context.Context, orderID string) (*PaymentResponse, error)`
  - `VerifyWebhook(payload []byte) (*WebhookEvent, error)`
  - `CancelPayment(ctx context.Context, orderID string) error`
- `Refunder` optional capability: `Refund(ctx, RefundRequest) (*RefundResponse, error)`. Detect it with a type assertion; providers without refunds still satisfy `Provider`.
- Money: `Amount{Minor int64, Currency Currency}`, `NewAmount`, `IDR`, `ParseAmount(s, currency, RoundingMode)`, `Amount.Decimal()`.
- Settlement: `Settler{Store, AcceptSignedNotificationAsEvidence}.Settle(ctx, provider, Notification) (SettlementDecision, error)`.
- Idempotency: `NewIdempotencyKey(provider, transactionID, status)`, `ProcessedStore` (`Seen`/`Claim`/`Release`), `MemoryProcessedStore`.
- Refund guard: `RefundPolicy{Threshold, Approve}.Refund(ctx, provider, RefundRequest)`.
- Fees: `FeeSchedule`, `LoadFeeSchedules(io.Reader) (FeeTable, error)`, `BearerSelection{Product, Checkout, StoreDefault}`, `Quote(subtotal, channel, BearerSelection, FeeSchedule) (Breakdown, error)`, typed `*FeeError` (`Code`).
- Invoice IDs: `NewInvoiceIDMapper(InvoiceIDConfig, InvoiceIDStore)`, `Issue`, `Resolve`, `Valid`, `MemoryInvoiceIDStore`.
- Midtrans: `NewMidtransProvider(MidtransConfig)`, `CalculateMidtransSignature(orderID, statusCode, grossAmount, serverKey)`.
- DOKU: `NewDOKUProvider(DOKUConfig)`, `ReadDOKUNotification`, `DOKUProvider.SNAPAccessToken`, `SNAPRequest`, `Readiness`, `DOKUInvoiceIDConfig`, `DOKUCheckoutSignature`, `DOKUSNAPSymmetricSignature`, `DOKUSNAPTokenSignature`, `DOKUSNAPAck`, errors `ErrChannelNotEnabled`, `ErrDOKUAuth`, `*DOKUError`.
- Xendit: `NewXenditProvider(XenditConfig)`, `ReadXenditNotification`, `NewXenditNotification`, `XenditSessionStore`, `MemoryXenditSessionStore`, `Readiness`, `XenditStatusMap`, `XenditRefundStatusMap`, errors `ErrXenditAuth`, `ErrXenditSessionUnknown`, `*XenditError`.
- Status tables: `StatusMapping{Provider, Object, ProviderStatus, Status, DocURL, Note}`, `MapProviderStatus`, `ValidateStatusMap`, `ErrUnknownProviderStatus` (`*UnknownStatusError`); `ErrProviderReadOnly`.
- Catalog: `Product` (`ProductPhysical`/`ProductDigital`), `Variant`, `OrderBump`, `Coupon`, `CheckoutField`, `CheckoutDesign`, `SuccessBehavior`, each with `Validate`; `RequiredBuyerFields(kinds...)`, `ValidateCheckoutFields`, `ValidateRedirectURL(url, allowedSchemes)`, `RenderTemplate`, `UnknownTemplateVariables`, `HeadlineVariables`, `CatalogSchema()`.
- Pricing: `PriceCart(Cart, Catalog, []CouponState, now) (PricedCart, error)`, `PricedCart.Err`, `PricedCart.Explain`, `NormalizeCouponCode`.
- Catalog storage: `CatalogStore` (`Products`, `Coupons`, `PutProduct`, `PutCoupon`, `RedeemCoupon`, `ReleaseCoupon`), `MemoryCatalogStore`.
- Orders: `Order`, `OrderLine`, `OrderStatus` (`OrderStatuses`), `Transition(from, to)`, `OrderEvent`, `FollowUp`, `OrderTotals`, `QuoteCart`, `ValidateFieldValues`.
- Checkout: `Checkout{Catalog, Orders, Provider, Fees, StoreFeeBearer, InvoiceIDs, StoreName, Shipping, ShippingArrangedLater}.Submit(ctx, CheckoutRequest) (CheckoutResult, error)`.
- Shipping rates: `RateProvider` (`Name`, `Rates(ctx, RateRequest) ([]Rate, error)`), optional `AreaSearcher`, `Parcel`, `Rate`, `RateInputs`, `ETA`/`ParseETA`, `WeightRule`/`WeightRules`, `ShippingQuoter{Provider, Fallback, Weights, Quotes, QuoteTTL, CacheTTL, Timeout}.Quote`, `QuoteStore`/`QuoteLookup`, `MemoryQuoteStore`, `FixedRateProvider`, `NewRajaOngkirProvider`, `NewBiteshipProvider`, `OrderShipping` (`ShippingQuoted`, `ShippingArrangedLater`), `QuoteCartShipping`; errors `ErrShippingUnavailable` (`*RateError`, `Kind`), `ErrQuoteNotFound`. Test kit: `commercetest.ShippingProvider`.
- Lifecycle: `OrderService{Orders, Catalog}` with `ApplySettlement`, `SettleWebhook`, `Transition`, `LogFollowUp`, `UnpaidOlderThan`, `Return`, `BulkTransition` (`BulkApprover`).
- Order storage: `OrderStore` (`Create`, `Get`, `GetByInvoiceID`, `GetByIdempotencyKey`, `Update`, `List`, `Counts`), `MemoryOrderStore`, `OrderFilter`.
- Customers: `Customer`, `CustomerStore`, `MemoryCustomerStore`; `NormalizePhone`, `NormalizePhoneIn`, `NormalizeEmail`.
- Message templates: `CompileTemplate(body, contexts...) *Template` (`Render(vars, RenderOptions{Format, Unknown})`, `Report()`), `TemplateContext` (`ContextOrder`, `ContextCustomer`, `ContextStore`, `ContextProduct`, `ContextPaymentLink`, `ContextSuccess`), `TemplateVariables`, `MessageTemplate` (`Validate`, `Compile`), `DefaultFollowUpTemplates`, `SampleTemplateValues`, `PreviewTemplate`, `BuildFollowUp`, `OutboundMessage`, `MessageSender` (interface only), `WaMeLink(phone, text)`.
- Merchant plans: `LoadPlanCatalog(io.Reader) (*PlanCatalog, error)` (`Feature`, `Plan`, `AddOn`, `AddOnGrant`, `Limit`, `UnlimitedLimit`, `MaxLimit`), `Subscription`, `Purchase`, `PlanCatalog.NewTrial`, `PeriodEnd`.
- Entitlements: `Entitlements{Catalog, Quotas, Now}.For(MerchantAccount)` → `Merchant` with `Can(feature)`, `Check(addOn)`, `CanPublish()`, `Usage(feature, used)`, `Quota(ctx, feature)`, `Reserve(ctx, feature, n)`; `Decision` (`Reason`, `Suggestions`, `Explain`), `QuotaDecision`; `QuotaStore`, `MemoryQuotaStore`; `SubscriptionLifecycle{Catalog, Policy, Hooks, Now}` with `Change` and `Expire`; errors `ErrNotEntitled`, `ErrTrialCannotPublish`, `ErrQuotaExceeded` (`*EntitlementError`).
- Store wallet ledger: `Ledger{Store, Policy, Approve, Evidence, Now}` with `PostSettlement(SettlementPosting)` (`SettlementFromOrder`), `Release`, `PostRefund(RefundPosting)`, `RequestPayout(PayoutRequest)`, `CompletePayout`, `FailPayout`, `Adjust(Adjustment)`, `Reverse`, `Balance` (`WalletBalance`), `Statement`, `Finance` (`FinanceSeries`, `PeriodDay`/`PeriodWeek`/`PeriodMonth`), `Reconcile` (`ProviderSettlementLine`, `ReconcileIssue`); `JournalEntry` (`Validate`, `Debits`, `Credits`, `Amount`, `Digest`), `Posting`, `Account`, `EntryKind`, `LedgerKey`, `StorePolicy`, `LedgerApprover`; `LedgerStore` (`Append`, `Get`, `Entries`), `LedgerView`, `MemoryLedgerStore`; `*LedgerError` with `ErrUnbalanced`, `ErrInsufficientFunds`, `ErrEntryNotFound`.
- Collaboration: `AffiliateProgram` (`Validate`, `Attribute`, `Commission`), `Affiliate`, `Referral`, `ReferralFromLink`, `Attribution`, `CommissionCalc`, `CommissionBase`; `DropfiliateListing` (`Validate(MinMargin)`), `MinMargin`, `MinSellingPrice`, `ApplyListing`, `Markup`, `DiscountBearer`; `Collab{Ledger, Commissions, FinalityWindow, Now}` with `Settle(Sale)`, `Release`, `Refund`, `PayPromoter(PromoterPayout)`; `Commission` (`Explain`, `Outstanding`), `CommissionState`, `CommissionTrace`, `CommissionStore`, `MemoryCommissionStore`; `CollabRules`, `CollabRuleTable`, `Ledger.PayPromoter`.
- Typed errors: `ErrConflict` (`*ConflictError`), `ErrInvalidTransition` (`*TransitionError`), `ErrOrderNotFound`, `ErrApprovalRequired`, `ErrNotApproved`, `ErrNotEntitled`; `HTTPStatus(err)`.
- Validation errors: `ErrValidation`, `*ValidationError{Fields []FieldError{Field, Code, Message}}`.
- Test kit `commerce/commercetest`: `Provider` (in-memory fake with signed notifications, status faults and refunds) and `Server` (httptest fake API).
- Domain types: `PaymentRequest`, `PaymentResponse`, `CustomerDetail`, `ItemDetail`, `WebhookEvent`, `PaymentMethod`, `PaymentStatus` (`StatusPending`, `StatusSettled`, `StatusExpired`, `StatusFailed`, `StatusCancelled`).

## Money

New APIs use `Amount`: an integer number of minor units plus an ISO 4217 code. IDR is treated as having no minor unit (integer rupiah); USD, EUR, SGD, MYR and similar use 2 decimals; BHD and KWD use 3. Unsupported currencies are rejected.

Every conversion names its `RoundingMode`; the zero value is invalid:

| Mode | `"12.345" USD` | `"1500.5" IDR` |
|---|---|---|
| `RoundExact` | error | error |
| `RoundHalfUp` (ties away from zero) | 12.35 | 1501 |
| `RoundHalfEven` | 12.34 | 1500 |
| `RoundDown` (toward zero) | 12.34 | 1500 |
| `RoundUp` (away from zero) | 12.35 | 1501 |

Modes marshal to and from the names `exact`, `half-up`, `half-even`, `down` and `up` for configuration files.

`PaymentRequest.GrossAmount`, `ItemDetail.Price` and `WebhookEvent.GrossAmount` are deprecated `float64` fields that keep working. `legacy.go` is the only float bridge: `AmountFromFloat` (formats the float as its shortest decimal, then rounds with the given mode), `Amount.Float64`, `PaymentRequest.ResolveAmount` and `ItemDetail.ResolveUnitPrice`. When both the new `Amount`/`UnitPrice` and the deprecated float are set they must agree.

## Settlement

A notification is a trigger, not proof. `Settler.Settle` verifies the payload with the provider, queries `GetStatus`, compares the confirmed amount and currency with the order and returns one decision:

| Action | Meaning |
|---|---|
| `settle` | Provider confirmed payment of the expected amount. Mark the order paid. Returned at most once per idempotency key. |
| `apply-status` | Provider confirmed a forward non-paid change (pending to expired, failed or cancelled). Record `Status`, do not mark paid. |
| `ignore-duplicate` | Already processed, already settled or unchanged. |
| `ignore-regression` | Would move the order backwards (settled to pending or expired, expired to pending). |
| `retry-later` | Status could not be confirmed (status API failed, provider not yet settled, or store unavailable). Run `Settle` again later. |
| `reject-mismatch` | Bad signature, different order ID, amount or currency. |

Rules:

- `settle` is returned only when the status query reports settled. A "settled" notification with a pending status query yields `retry-later` (`status_not_confirmed`).
- Ordering: pending < expired/failed/cancelled < settled. A payment confirmed after expiry still settles, so paid orders never stay unpaid.
- Idempotency: the key is `provider:transaction:status` (parts query-escaped). `ProcessedStore.Claim` must be atomic (for SQL, `INSERT ... ON CONFLICT DO NOTHING`); if persisting the decision fails, call `Release` so a replay can settle again. Durable stores belong in `krewire/hub`.
- When `GetStatus` fails the decision is `retry-later`. With `AcceptSignedNotificationAsEvidence: true`, a notification whose signature the provider actually verified (`WebhookEvent.SignatureVerified`) is used instead; the decision is marked `status_source: signed_notification` and `recheck_required: true`. Unsigned notifications never qualify.
- A non-nil error means invalid arguments (no store, no invoice ID, unsupported currency). Every business outcome is a decision.

Each decision carries a JSON-serialisable `SettlementReason` for agents and auditors: `code`, `message`, `provider`, `status_source`, `order_status`, `notified_status`, `confirmed_status`, `expected_amount`, `notified_amount`, `confirmed_amount`, `idempotency_key`, `recheck_required` and `error`.

```go
settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}

d, err := settler.Settle(ctx, provider, commerce.Notification{
	Payload: body, // raw webhook body
	Order: commerce.OrderState{
		InvoiceID: order.InvoiceID,
		Amount:    commerce.IDR(order.TotalRupiah),
		Status:    order.Status,
	},
})
if err != nil {
	return err
}
switch d.Action {
case commerce.ActionSettle:
	if err := orders.MarkPaid(ctx, order.ID, d.Reason); err != nil {
		_ = settler.Store.Release(ctx, d.Reason.IdempotencyKey)
		return err
	}
case commerce.ActionApplyStatus:
	err = orders.SetStatus(ctx, order.ID, d.Status, d.Reason)
case commerce.ActionRetryLater:
	jobs.Enqueue(ctx, "recheck-payment", order.ID)
}
```

## Fees and VAT on fees

`Quote` computes the payment fee, the VAT (PPN) on that fee and who pays them, in integer minor units. Rates are data: a `FeeSchedule` per channel holds `percent_bps` (basis points, 70 = 0.70%), a `fixed` fee, `vat_bps` (1100 = 11%), an explicit `rounding` mode and optional `min`/`max` bounds on the fee before VAT (zero means no bound). Core ships no rates; load them from your configuration and update `version` whenever the gateway's rate card changes.

```json
[
  {"channel": "qris", "version": "2026-12", "percent_bps": 70, "vat_bps": 1100, "rounding": "half-up"},
  {"channel": "va_bca", "version": "2026-12", "fixed": {"minor": 4000, "currency": "IDR"}, "vat_bps": 1100, "rounding": "half-up"}
]
```

The rates above are examples, not DOKU's or any gateway's actual prices.

The fee bearer is set per product, per checkout or as the store default; the most specific non-empty level wins (`BearerSelection.Resolve`).

- `merchant`: the customer pays the subtotal; `MerchantNet = Subtotal − Fee − FeeVAT`.
- `customer`: the total is grossed up to the smallest amount whose net, after the gateway deducts fee and VAT computed on that total, is exactly the subtotal. Show `CustomerTotal − Subtotal` as its own checkout line.

All rounding happens in one place: the percentage fee and the VAT on the clamped fee are each rounded with the schedule's mode. Every `Breakdown` satisfies `CustomerTotal − Fee − FeeVAT == MerchantNet`, and records `schedule_version`, `bearer`, `bearer_rule`, `rounding` and `lines` (one explained step per figure) so an agent can explain a total line by line. Use the same `Breakdown` for the checkout, the gateway amount (`CustomerTotal`) and the payout report.

Worked examples (subtotal IDR 100,000, half-up):

| Channel | Bearer | Fee | VAT on fee | Customer pays | Merchant receives |
|---|---|---|---|---|---|
| QRIS 0.70% + 11% VAT | merchant | 700 | 77 | 100,000 | 99,223 |
| QRIS 0.70% + 11% VAT | customer | 705 (0.70% of 100,783 = 705.48) | 78 (11% of 705 = 77.55) | 100,783 | 100,000 |
| VA flat 4,000 + 11% VAT | merchant | 4,000 | 440 | 100,000 | 95,560 |
| VA flat 4,000 + 11% VAT | customer | 4,000 | 440 | 104,440 | 100,000 |

Errors are `*FeeError` with a `Code`: `invalid_input`, `invalid_schedule`, `channel_mismatch`, `bearer_unset`, `overflow` (128-bit intermediates; totals beyond int64 are rejected), `inexact` (`RoundExact` and a fractional fee), `fee_exceeds_subtotal` (merchant bearer, fee larger than the order) and `no_gross_up` (percentage plus its VAT reaches 100% with no `max` cap, so no customer total can leave the subtotal). Income tax, VAT on goods and e-Faktur are out of scope.

## Catalog and pricing

Catalog types are data plus validation; storage and rendering live elsewhere (`CatalogStore` has an in-memory implementation; database stores belong in the application or in a narrowly scoped integration package of the `data` module (see #859), checkout pages in the `ui` module).

- **Kinds**: a physical product needs `WeightGrams > 0` and an address at checkout; a digital product never needs an address and may carry an https `DeliveryURL`. `RequiredBuyerFields(kinds...)` returns `name`, `phone`, plus `email` for digital and `address` for physical.
- **Variants** carry their own SKU, stock (`TrackStock`, `Stock`) and optional `Price`; the product price is the fallback.
- **Order bumps** are offered by a product and priced only from the catalog (`Price > 0`).
- **Coupons**: `percent` (`PercentBPS`, 1-10000) or `fixed` (`Amount`), `MinOrder`, `StartsAt`/`EndsAt` (half-open window), `MaxUses`, `MaxUsesPerCustomer` (needs `Cart.CustomerKey`) and `ProductIDs` scope. Codes match case-insensitively. `CatalogStore.RedeemCoupon` re-checks the limits atomically when an order is placed.
- **Checkout fields**: types `text`, `textarea`, `number`, `email`, `phone`, `date`, `select`, `radio`, `checkbox`; keys are unique snake_case; `select`/`radio` need options.
- **Design**: layout `summary_right`, `summary_left` or `no_sidebar`, `#RRGGBB` colours, titles for the sections `buyer`, `items`, `bumps`, `payment`, `summary`, `benefits`, and a "What you get" list.
- **Success behaviour**: `page` (headline, https video, note), `redirect` (URL checked by `ValidateRedirectURL`: absolute, with a host, no credentials, scheme in the allow-list, https by default; `javascript:`, `data:` and `vbscript:` are always refused) or `whatsapp` (international number and text). Headlines and texts may use only `{{buyer_name}}`, `{{buyer_first_name}}`, `{{order_id}}`, `{{product_name}}`, `{{store_name}}` and `{{total}}`, also written `{ name }`; unknown variables fail validation and render literally, never as blanks. These use the follow-up template engine with `ContextSuccess` (`RenderTemplate`, `UnknownTemplateVariables`); unsupported syntax such as `{{ .Password }}` also fails validation.

`PriceCart` is pure, deterministic and integer-only. It ignores `CartLine.ClientUnitPrice` and `Cart.ClientTotal`. It returns line totals (`price_source` `variant`, `product` or `bump`), `ItemsTotal`, `BumpsTotal`, `Subtotal`, `Discount` and `Total = Subtotal - Discount` (never negative). Lines it cannot price (unknown product or variant, out of stock, bad quantity, other currency, unknown or duplicate bump) are listed in `Rejections` and turned into a `*ValidationError` by `Err()`. Every submitted coupon gets a `CouponResult` with a reason (`applied`, `unknown`, `expired`, `not_yet_valid`, `usage_limit`, `customer_limit`, `customer_required`, `min_order`, `out_of_scope`, `currency_mismatch`, `not_combinable`, `duplicate`, `invalid`); only the first valid coupon applies. Percent discounts round down and are capped at the in-scope base; fixed discounts are capped at the base. `Explain()` renders the same facts as sentences so an agent can answer "why is my total X?".

`CatalogSchema()` returns the JSON Schema (draft 2020-12) of the catalog types (`$defs`: `product`, `variant`, `order_bump`, `coupon`, `checkout_field`, `checkout_design`, `success_behavior`, `amount`). A test keeps its properties and enums in step with the Go types. Validate generated data against the schema, then with the `Validate` methods, before saving.

## Checkout and order lifecycle

Order statuses (one merchant tab each): `pending_payment`, `paid`, `processing`, `shipped`, `completed`, `cancelled`, `expired`, `refunded`. The transition table is explicit; any other pair returns `ErrInvalidTransition`:

| From | To |
|---|---|
| `pending_payment` | `paid`*, `cancelled`, `expired` |
| `expired`, `cancelled` | `paid`* (a payment the provider confirms late still settles) |
| `paid` | `processing`, `completed`, `refunded` |
| `processing` | `shipped`, `completed`, `refunded` |
| `shipped` | `completed`, `refunded` |
| `completed` | `refunded` |
| `refunded` | none |

\* Settlement only: only `OrderService.ApplySettlement` with an `ActionSettle` decision from `Settler` marks an order paid. `OrderService.Transition` (people, agents) refuses these edges. `OrderService.Return` builds the return page and never changes the order; query parameters such as `?status=success` are ignored.

`Checkout.Submit` flow: require an `IdempotencyKey`; serialise per key; if an order with that key exists return it (`Replayed: true`, and retry the payment if creating it failed earlier); the same key with a different request is a `*ConflictError` (409). Otherwise load the products and coupons, price with `PriceCart`, validate the buyer (`RequiredBuyerFields`, phone to E.164, email lower-cased) and custom fields (`ValidateFieldValues`: unknown keys, required, choices, numbers, emails, phones, `YYYY-MM-DD` dates, lengths), quote fees with `QuoteCart` (`PriceCart` total → `Quote`, bearer precedence product → checkout → store default), create the order (`pending_payment`), redeem the coupon atomically (`CatalogStore.RedeemCoupon`; on failure the order is cancelled), create the payment with `CustomerTotal` and return its URL. Per-customer coupon limits key on the normalised buyer phone; a client-sent `CustomerKey` is ignored. Client prices and `ClientTotal` are display-only; a differing `ClientTotal` is stored and logged as a `client_total_mismatch` event with the difference.

Totals (`OrderTotals`): `Subtotal = ItemsTotal + BumpsTotal`, `Total = Subtotal - Discount`, then `Quote(Total)`: `CustomerTotal` is charged and `MerchantNet + Fee + FeeVAT = CustomerTotal`. Orders with a zero total after discounts are rejected.

`OrderService.ApplySettlement` looks the order up by invoice ID (`SettlementDecision.OrderID`). `settle` moves it to `paid` once; repeats are no-ops with no new history. `apply-status` with `expired`, or `cancelled`/`failed`, moves a pending order to `expired` or `cancelled` and releases its coupon. Other actions change nothing. `SettleWebhook(ctx, settler, provider, payload)` verifies the payload, runs `Settler.Settle` with the order's `CustomerTotal` and status, applies the decision and releases the idempotency key if applying fails.

History: every order keeps an append-only `History` of `OrderEvent{Seq, At, Actor, Type, From, To, Reason, Data}` (`created`, `status_changed`, `payment_created`, `payment_failed`, `client_total_mismatch`, `follow_up`). `LogFollowUp` appends manual WhatsApp, email or phone follow-ups; `UnpaidOlderThan(age)` lists unpaid orders with their follow-up count, read-only, for agents. `BulkTransition` previews a proposed change, calls the `BulkApprover` and applies nothing without an explicit approval with a named approver (`ErrApprovalRequired`, `ErrNotApproved`); applied events record `approved_by` and `proposed_by`.

Storage: `OrderStore` implementations must keep `ID`, `InvoiceID` and `IdempotencyKey` unique (returning `*ConflictError`), make `Update` atomic (SQL: `SELECT ... FOR UPDATE` in one transaction), refuse changes to identifiers or rewritten history, and return the count for every status tab in one `Counts` call (SQL: one `GROUP BY status`). `MemoryOrderStore` is the reference; database stores belong in `krewire/hub`.

Errors and HTTP (`HTTPStatus`): `ErrValidation` → 422 (with `Fields` details), `ErrConflict` and `ErrInvalidTransition` → 409, `ErrOrderNotFound` → 404, approval errors → 403, `ErrShippingUnavailable` → 502, anything else → 500. A store must translate its unique-index violation (duplicate phone or email at registration, duplicate idempotency key) into `*ConflictError`; `ConflictError` messages never echo the value.

Phones: `NormalizePhone` returns E.164. `0812-3456-7890`, `62 812 3456 7890` and `+62812-3456-7890` all give `+6281234567890`; spaces, dashes, dots and parentheses are accepted, `00` is an international prefix, and letters, a `0` after `+62`, numbers without a `0` or country code and wrong lengths (8-12 digits after `+62`, 8-15 digits otherwise) are rejected.

## Follow-up message templates

Follow-ups (unpaid orders, shipping updates, thank-you notes) are plain-text templates with `{{name}}` variables; `{ name }` is an accepted alias and whitespace inside the braces is ignored, so `Hello {{buyer_name}}`, `Hello {{ buyer_name }}` and `Hello { buyer_name }` render the same. There is no logic, no loops, no field access and no function calls: anything else inside `{{ }}` (`{{ if paid }}`, `{{.Name}}`, `{{ upper x }}`) is reported as `unsupported_syntax` and kept literally. Values are inserted in a single pass and never parsed again, so a buyer named `{{payment_url}}` stays a name. A fuzz test checks that templates cannot read keys outside their variable set, inject markup into HTML output or break out of a `wa.me` link.

Each template lists its contexts; the allowed variables are their union:

| Context | Variables |
|---|---|
| `order` | `order_id`, `order_status`, `order_date`, `item_count`, `total`, `courier`, `tracking_number` |
| `customer` | `buyer_name`, `buyer_first_name`, `buyer_phone`, `buyer_email` |
| `store` | `store_name`, `store_phone`, `store_url` |
| `product` | `product_name`, `variant_name`, `product_url` |
| `payment_link` | `payment_url`, `payment_expires_at` |
| `success` | `HeadlineVariables` (product success headline and WhatsApp text) |

- **Validation.** `CompileTemplate(...).Report()` lists used and unknown variables and every issue with line, column and the closest valid name (`{{buyer_nmae}}` → `did you mean "buyer_name"?`). `MessageTemplate.Validate` is the save-time check: unknown variables and unsupported syntax are `*ValidationError`s on `body`, so they are rejected when the merchant saves, never discovered as blanks later.
- **Rendering.** `RenderOptions{Format: FormatText}` (the default) inserts values unescaped for WhatsApp and text email; `FormatHTML` HTML-escapes the template text and every value once and turns newlines into `<br>`. Unknown variables, and allowed ones without a value, are kept literally by default (`KeepLiteral`); `FailOnUnknown` returns a `*ValidationError` instead. Nothing ever renders as a silent blank.
- **wa.me links.** `WaMeLink(phone, text)` normalises the phone with `NormalizePhone` (`0812-3456-7890` and `+62 812 3456 7890` both give `https://wa.me/6281234567890`) and percent-encodes the text (spaces `%20`, newlines `%0A`, emoji as UTF-8, `&`, `?`, `#` and `+` escaped). `OrderService.Return` uses it for the WhatsApp success mode and falls back to the page mode for an invalid number.
- **Defaults.** `DefaultFollowUpTemplates()` returns editable English templates `unpaid_order`, `shipping_update` and `thank_you` (embedded JSON, a fresh copy per call).
- **Previews and sending.** `PreviewTemplate(m, values, phone)` returns the text, HTML, wa.me link and validation report with `SampleTemplateValues()` when `values` is nil, so an agent can show the merchant exactly what will go out. Manual `wa.me` follow-ups come first. For automated channels, `BuildFollowUp(m, values, channel, to)` renders strictly (an automated message never carries a placeholder) into an `OutboundMessage`, and a `MessageSender` implementation outside core delivers it through an official channel (WhatsApp Business Platform, an email provider). The `commerce` package itself never sends anything; [`commerce/whatsapp`](./whatsapp.md) adds the official WhatsApp channel, inbox and broadcasts. Unofficial WhatsApp clients must never be used.

Indonesian examples (save them as merchant templates with `locale: "id"`):

```text
unpaid_order (order, customer, store, payment_link):
Halo {{buyer_first_name}}, ini {{store_name}}. Pesanan {{order_id}} ({{total}}) masih menunggu pembayaran.
Bayar sebelum {{payment_expires_at}} di sini: {{payment_url}}
Balas pesan ini kalau butuh bantuan.

shipping_update (order, customer, store):
Halo {{buyer_first_name}}, pesanan {{order_id}} dari {{store_name}} sudah dikirim lewat {{courier}}.
Nomor resi: {{tracking_number}}

thank_you (order, customer, store, product):
Terima kasih atas pesanannya, {{buyer_first_name}}! Semoga {{product_name}} bermanfaat.
Pesanan {{order_id}} · {{store_name}}
```

## Merchant plans and entitlements

A merchant's plan is separate from `model.Tier`, which only describes Krewire's own ecosystem tiers; nothing in the plan API uses `model.Tier`. Core holds no prices: prices change over time and belong to the application's billing configuration. Plans, the feature matrix, add-ons and the trial are data loaded with `LoadPlanCatalog` (JSON; unknown keys such as `price` are rejected):

```json
{
  "features": [
    {"key": "custom_domain", "kind": "flag"},
    {"key": "email_quota", "kind": "quota", "reset": "monthly"},
    {"key": "stores", "kind": "quota", "reset": "never"}
  ],
  "add_ons": [{"code": "cs_console", "billing": "per_period", "flags": ["cs_console"]}],
  "plans": [
    {"code": "basic", "rank": 1, "periods": ["monthly", "annual"], "quotas": {"email_quota": 400, "stores": 1}},
    {"code": "pro", "rank": 2, "periods": ["monthly", "annual"], "flags": ["custom_domain"],
     "quotas": {"email_quota": "unlimited", "stores": 5},
     "includes": [{"add_on": "cs_console", "periods": ["annual"]}]}
  ],
  "trial_days": 7,
  "trial_plan": "pro"
}
```

A limit is a non-negative integer or `"unlimited"` (`Limit{Unlimited: true}`, never a magic number); a quota a plan does not list is 0. Monthly quotas reset on the subscription's start day, clamped to the month's last day (a subscription started on 31 January resets on 28 February, then 31 March). `PeriodEnd` clamps the same way.

Rules:

- **Activity is evaluated, labels are not trusted.** A `Subscription` grants its plan only within `[Start, End)` and when not `suspended`. A stored `"pro"` with a past `End` grants nothing (`expired`), whatever its `Status` says.
- **Trial.** `PlanCatalog.NewTrial` starts a `trial_days` trial on `trial_plan`. A trial uses that plan's features but can never publish or go live: `CanPublish` returns `ErrTrialCannotPublish` (also `ErrNotEntitled`, HTTP 403) with the decision. Only an active, paid subscription publishes. Plan rules do not grant add-ons during a trial unless the rule sets `in_trial`.
- **Add-ons.** A paid `Purchase` is owned independently of the plan: `once` purchases never lapse, `per_period` purchases grant `[Start, End)` (one without an `End` grants nothing). Pending and refunded purchases grant nothing. An add-on granted by a plan rule (`includes`, optionally limited to billing periods) stops when the plan stops being active. When both apply, the purchase is reported.
- **Decisions.** `Can`, `Check`, `CanPublish` and the quota calls return a `Decision`: `allowed`, `reason` (`granted_by_plan`, `granted_by_plan_rule`, `granted_by_purchase`, `expired`, `no_subscription`, `not_started`, `suspended`, `not_in_plan`, `not_purchased`, `trial`, `quota_exceeded`, `unknown`), the feature or add-on, plan, period, trial flag, the rule, the purchase ID, `expires_at`/`expired_at` and `suggestions` (plans by rank with the periods that would grant, and add-ons). `Explain()` renders it as a sentence, so an agent can answer "why can't I use X?" and name the exact upgrade or add-on. Every check runs on the server.
- **Quotas.** `Usage(feature, used)` evaluates a count the application holds (such as its stores); `Quota` reads the `QuotaStore`; `Reserve(ctx, feature, n)` checks the entitlement, then holds `n` units atomically (`ErrQuotaExceeded`). `Commit` makes held units final, `Release` gives them back (also for committed units, when the counted thing is deleted) and is idempotent. Database stores must make `Reserve` one conditional update.
- **Lifecycle.** `SubscriptionLifecycle.Change(ctx, from, to)` classifies `started` (from none or from a trial), `renewed` (same plan and period), `upgraded` or `downgraded` (by plan rank, then period with annual above monthly; at equal rank a change that loses something is a downgrade). A downgrade lists its `PlanImpact` (lost flags, lost plan-granted add-ons, lowered quotas) and asks the `DowngradePolicy`, which may refuse. `Expire` emits `expired` with the impact once `End` has passed. Hooks run after acceptance; persist the new subscription yourself. Plan billing goes through the same `Provider` and `Settler` path as checkouts; link the payment with `Subscription.OrderID` or `Purchase.OrderID`.

## Store wallet and finance ledger

Each store has a wallet backed by a double-entry money ledger in integer minor units. **This is not the audit ledger**: `model.VerificationLedger` and the tamper-evident audit ledgers (#325–#330, #494–#498) chain evidence blocks; this ledger records who is owed how much. A journal entry can point at an audit block through `EvidenceRef` (set by the optional `Ledger.Evidence` hook, which receives the entry and can record its `Digest()`).

Rules enforced by the code:

- **Balanced at write time.** A `Posting` amount is signed: positive credits the account, negative debits it. `JournalEntry.Validate` (run by every `LedgerStore.Append`) requires at least two non-zero postings and, per currency, total debits equal to total credits. An unbalanced entry fails with `ErrUnbalanced` (also `ErrValidation`) and nothing is written.
- **Append-only.** There is no update or delete. `Reverse` posts a compensating entry (every posting negated, `Reverses` = original ID, key `reversal:<id>`); settlements, releases, refunds and adjustments are reversible, payouts are undone with `FailPayout`.
- **Balances are derived.** `Balance`, `Statement` and `Finance` sum entries; no mutable balance is stored. Property tests check that all postings sum to zero and every balance equals its entries.
- **Idempotent.** Every entry has a key unique per store: `settlement:<order>`, `release:<order>`, `refund:<refund>`, `payout_requested:<payout>`, `payout_completed:<payout>`, `payout_failed:<payout>`, `adjustment:<key>`, `reversal:<entry>` (parts query-escaped by `LedgerKey`). A replay returns the earlier entry with `Posted: false`; a replay with other amounts fails with a key conflict (`ErrConflict`). Durable stores back the key with a unique index and run the guard and insert in one transaction under a per-store lock.

Accounts (all scoped to the store): `store:pending`, `store:available`, `store:payout_hold`, `gateway:clearing`, `fees:gateway`, `fees:gateway_vat`, `fees:platform`, `external:refunds`, `external:payouts`, `platform:adjustments`, and per promoter `promoter:pending:<id>`, `promoter:payable:<id>`, `promoter:paid:<id>` (#841).

| Posting rule | Debit | Credit |
|---|---|---|
| Settlement | `gateway:clearing` (gross) | `fees:gateway`, `fees:gateway_vat`, `fees:platform`, `promoter:pending:*`, `store:pending` (net) |
| Release (funds final) | `store:pending` | `store:available` |
| Refund | `store:pending` first, then `store:available` | `external:refunds` |
| Payout requested | `store:available` | `store:payout_hold` |
| Payout completed / failed | `store:payout_hold` | `external:payouts` / `store:available` |
| Adjustment (+/−) | `platform:adjustments` / `store:available` | `store:available` / `platform:adjustments` |

Payment proceeds land in `store:pending`; call `Release` once the provider has settled the funds (each provider has its own timing). Refunds of an order never exceed its settled gross; gateway fees are not returned. When a refund, clawback or reversal would drive `store:available` negative (for example a refund after a payout), it fails with `ErrInsufficientFunds` (a `*LedgerError` with `Account`, `Balance` and `Shortfall`, HTTP 409) unless `StorePolicy.AllowNegativeAvailable` is set. Payout requests and manual adjustments never overdraw. Payouts and adjustments whose amount is above `StorePolicy.ApprovalThreshold` (or every one, when the threshold is zero) go through `Ledger.Approve`; it fails closed (`ErrApprovalRequired`, `ErrNotApproved`) and the approver, note and time are stored on the entry's `Approval`. Adjustments need an actor and a reason. Executing payouts and multi-currency conversion are out of scope.

`Finance(ctx, store, currency, period, location, from, to)` returns one bucket per day, ISO week (Monday) or month, empty periods included, with boundaries at midnight in `location` (`Asia/Jakarta` and UTC are tested at day, week and month edges). Each bucket sums its entries — `gross` (−`gateway:clearing`), `fees`, `fee_vat`, `platform_fees`, `commissions` (all `promoter:` accounts), `refunds`, `adjustments`, `payouts` and `net` = gross − fees − fee VAT − platform fees − commissions − refunds + adjustments — and lists its `entry_ids`. `Statement` lists an account's movements with opening, running and closing balances, each line naming its entry. `Reconcile` compares settlements with a provider settlement report (`ProviderSettlementLine`) and returns `missing_in_ledger`, `missing_in_report` and `amount_mismatch` issues (per field: gross, fee, fee VAT) with the entry IDs involved, so an agent can point at the exact entries that differ.

## Affiliates and dropfiliates

Promoters sell a store's products in two ways. An **affiliate** earns a commission (basis points per product, falling back to the program default) on orders they referred. A **dropfiliate** resells a product from a `DropfiliateListing` at their own selling price and keeps the markup. Multi-level commissions, executing promoter payouts and fraud scoring beyond self-referral are out of scope.

- **Attribution.** `AffiliateProgram.Attribute(referrals, customerKey, orderAt)` applies the attribution rules and returns an `Attribution` that explains every referral (counted or not, and the rule that decided).
- **Commission.** `AffiliateProgram.Commission(order)` computes from the order's own lines and totals in integers. The base defaults to the total after discounts with payment fees excluded (`base` configures `customer_paid` or `merchant_net`). The rounding mode is required.
- **Dropfiliate pricing.** `DropfiliateListing.Validate(MinMargin)` rejects a selling price below `base + ceil(base × percent_bps / 10000) + fixed` with field `selling_price`, code `below_min_margin`, and a message naming the minimum. The margin is store configuration with no core default; with the example `MinMargin{PercentBPS: 1000, Fixed: IDR(5000)}` (10% + Rp5,000), a base of Rp100,000 needs at least Rp115,000. `ApplyListing` prices a catalog at the listing's selling price for checkout, and `Markup(order, listingSnapshot, bearer)` computes the markup.
- **Lifecycle on the wallet ledger.** Store the `Sale` (referrals and a copy of the listing) with the order at checkout. `Collab.Settle` posts the order's settlement with `promoter:pending:<id>` lines and records a `Commission` per promoter (`pending`, or `not_earned` with the reason). `Collab.Release` moves commissions whose `FinalityWindow` has passed to `promoter:payable:<id>` (`approved`). `Collab.Refund` posts the refund and, in the same entry, cancels pending commissions or claws back released ones in proportion to the amount refunded (`cancelled` or `reversed` once fully refunded). `Collab.PayPromoter` pays the payable balance with the store's payout approval (`paid`). Store funds are released separately with `Ledger.Release`.
- **Trace.** Each `Commission` keeps a `CommissionTrace` (attribution with every referral, the line-by-line calculation or markup, and the deciding rule) and `Events` that name the ledger entry of every state change. `Commission.Explain()` answers "why didn't I get a commission for this order?" from that data.

Rule table. `CollabRules` in `collab_rules.go` is the single source of this table. `TestCollabRuleTableMatchesDocs` fails if the table below differs from it, and `TestCollabRules` requires exactly one table-driven test case per rule.

<!-- collab-rules:begin -->
| Rule | Behaviour |
|---|---|
| `A1-referral-code` | A referral is a code typed at checkout or a link carrying the code (`ReferralFromLink`). Codes match case-insensitively; an unknown code is ignored. |
| `A2-attribution-window` | A referral counts only if it happened at or before the order and no longer than the program's `Window` before it. |
| `A3-last-click` | Of the referrals that count, the latest wins (last click); on a tie the one later in the list wins. |
| `A4-self-referral` | A referral by an affiliate whose customer keys include the buyer's earns nothing. It is ignored and the remaining referrals compete. |
| `A5-affiliate-disabled` | A referral by a disabled affiliate is ignored. |
| `A6-no-referral` | Without a counting referral no commission is earned; a `not_earned` record keeps the trace. |
| `C1-commission-base` | The base is the order total after discounts and before payment fees (`goods_after_discount`, default). `customer_paid` includes fees the customer bore; `merchant_net` is after fees. |
| `C2-product-rate` | Each product's rate in basis points overrides the program default; a rate of 0 makes the product ineligible. |
| `C3-base-allocation` | The base is split over the order lines in proportion to their totals, in integers, with leftover units going to the largest remainders (earlier line on a tie). |
| `C4-rounding` | Each line's commission is `allocated × rate / 10000`, rounded with the program's explicit rounding mode; the commission is the sum of the lines. |
| `C5-order-snapshot` | Commission and markup use the prices on the order and the listing snapshot taken at checkout; later price changes or deleted products do not change them. |
| `D1-min-margin` | A dropfiliate selling price must be at least `base + ceil(base × pct_bps / 10000) + fixed`, from the store's `MinMargin`; otherwise it is rejected with `below_min_margin`. |
| `D2-markup` | Markup = (selling price − dropfiliate base price) × quantity of the listed product on the order. |
| `D3-listing-price-mismatch` | If the order line was not priced at the snapshot's selling price, no markup is earned. |
| `D4-discount-bearer` | Coupon discounts on listed lines are borne by the store by default; with `dropfiliate` as bearer the line's share of the discount reduces the markup, never below zero. |
| `D5-self-purchase` | A purchase by the listing's owner earns no markup; the store keeps the difference. |
| `L1-pending-at-settlement` | Commissions and markups are posted as `promoter:pending:<id>` lines in the order's settlement entry, with state `pending`. |
| `L2-release-after-finality` | After the finality window from payment, pending amounts move to `promoter:payable:<id>` (state `approved`). |
| `L3-refund-before-release` | A refund before release cancels the pending commission (returned to `store:pending`) in the refund's own entry; a full refund makes it `cancelled`. |
| `L4-refund-after-release` | A refund after release claws the commission back from `promoter:payable` to `store:available` in the refund's entry; a full refund makes it `reversed`. The payable balance may go negative and is offset against later commissions. |
| `L5-proportional-reversal` | A partial refund reverses `round_half_up(amount × refunded / gross)` in total, cumulatively, so a full refund reverses exactly the commission. |
| `L6-promoter-payout` | A promoter payout pays the positive payable balance, with the store's payout approval, and marks approved commissions `paid`. |
<!-- collab-rules:end -->

## Shipping rates

A checkout never assumes a shipping cost: it charges a quote stored on the order, or records that shipping is arranged later. The package holds no tariff table.

- **Request**: `RateRequest{Origin, Destination Address, Parcel, Couriers}`. Addresses carry the provider's `AreaID` (from `AreaSearcher.SearchAreas`; IDs are provider-specific) and/or `PostalCode`. `Parcel` has `WeightGrams`, `LengthMM`/`WidthMM`/`HeightMM` and a declared `Value`.
- **Weight rounding**: `WeightRules{Default, ByCourier}` maps courier codes to `WeightRule{StepGrams, ToleranceGrams, MinGrams, VolumetricDivisor}`. The chargeable weight is max(actual, volumetric = mm³ / divisor, rounded up), rounded up to whole steps once the remainder exceeds the tolerance, and at least `MinGrams` (`{1000, 300, 1000}` charges 1300 g as 1 kg and 1301 g as 2 kg). Configure each courier's published rule; couriers with different rules are quoted in separate calls so each is sent its own weight. Without a rule the actual grams are sent.
- **Quotes**: `ShippingQuoter.Quote` returns rates sorted by price, each an integer `Amount` with `ETA{Min, Max, Unit, Text}`, a stored `QuoteID`, `QuotedAt` and `ExpiresAt` (`QuoteTTL`, default 30 minutes; providers publish no validity, so this is store policy). `RateInputs` records the provider, area IDs, postal codes, actual, volumetric and chargeable grams and the rule with its source (`config`, `provider` or `none`), so an agent can explain why two shipping costs differ.
- **Cache**: identical requests (provider, areas, chargeable weight, dimensions, value, couriers) replay the same quotes — same IDs and expiry — for `CacheTTL` (default 5 minutes, never past the quote's expiry; negative disables).
- **Failures**: each provider call runs under `Timeout` (default 10 s). Timeouts, transport errors, provider rejections, unreadable or non-integer prices and empty results return `*RateError{Kind: timeout|transport|rejected|invalid_response|no_rates}` matching `ErrShippingUnavailable` (`HTTPStatus` 502). No default price is ever used. `Fallback`, when configured, is asked after any failure except `rejected` and must itself quote (for example the store's `FixedRateProvider`); the rate's `Inputs.Provider` names it.
- **Manual rates**: `FixedRateProvider{Table []FixedRate}` quotes a store's own table: `Base` for the first `StepGrams` (default 1000) plus `PerStep` per further started step, optionally limited to destination `PostalPrefixes`.
- **Checkout**: set `Checkout.Shipping` to the quoter's `QuoteStore` (checkout depends only on `QuoteLookup`) and send `CheckoutRequest.ShippingQuoteID`. A physical cart without a quote is refused (`shipping_quote_id=required`) unless `ShippingArrangedLater` is set; unknown (`not_found`), expired (`expired`: quote again), wrong weight (`weight_mismatch`), wrong destination (`destination_mismatch`) and wrong currency quotes are 422s. The quote is copied into `Order.Shipping` (`Mode`, `Rate`); `QuoteCartShipping` adds it to `OrderTotals.Shipping`, the fee base and `CustomerTotal`. The amount charged is the stored quote — never re-fetched.

### Reference adapters

Both use only `net/http` and live in core. Anything the docs leave open is configurable and marked "verify against provider docs" in the source.

| | RajaOngkir (Komerce) | Biteship |
|---|---|---|
| Constructor | `NewRajaOngkirProvider(RajaOngkirConfig{APIKey, BaseURL, AuthHeader, CourierSeparator, Couriers})` | `NewBiteshipProvider(BiteshipConfig{APIKey, BaseURL, Couriers})` |
| Base URL | `https://rajaongkir.komerce.id/api/v1` | `https://api.biteship.com` |
| Rates | `POST /calculate/domestic-cost`, form `origin`, `destination` (destination IDs), `weight` (grams), `courier` | `POST /v1/rates/couriers`, JSON `origin_area_id`/`origin_postal_code`, `destination_…`, `couriers` (comma-separated), `items[]{name, value, quantity, weight g, length/width/height cm}` |
| Areas | `GET /destination/domestic-destination?search=&limit=&offset=` | `GET /v1/maps/areas?countries=ID&input=&type=single` |
| Auth | header `key` (default; the docs also mention `Authorization: Bearer` — verify) | header `authorization: <key>` (`biteship_test.`/`biteship_live.` keys) |
| Unverified | courier separator (default `:`) | error body shape (`error`/`message` read) |

Sources: [RajaOngkir endpoints](https://rajaongkir.com/docs/shipping-cost/getting_started/endpoint), [domestic cost](https://rajaongkir.com/docs/shipping-cost/endpoint-rajaongkir-for-search-base/calculate-domestic-cost), [destination search](https://www.rajaongkir.com/docs/shipping-cost/endpoint-rajaongkir-for-search-base/search-destination-rajaongkir); [Biteship authentication](https://biteship.com/en/docs/api/authentication), [rates](https://biteship.com/en/docs/api/rates/retrieve), [area search](https://biteship.com/en/docs/api/maps/search_area).

Tests drive everything through `commercetest.ShippingProvider` (table, custom `Quote` func, `Err`, `Hang` for timeouts, recorded `Requests()`) and local `httptest` servers; nothing reaches the network. Label creation, pickup, tracking and international shipping are out of scope.

## Refunds

`RefundPolicy.Refund` calls `Approve` before the provider whenever the refund is above `Threshold`, in a different currency than `Threshold`, or no threshold is set. It fails closed: no approver, an error, `Approved: false` or an empty `Approver` stops the refund (`ErrRefundNotApproved`, status `rejected`) without calling the provider. The approval (`Required`, `Threshold`, `Approved`, `Approver`, `Note`, `DecidedAt`) is recorded on `RefundResponse.Approval`. Providers without `Refunder` return `ErrRefundUnsupported`.

The Midtrans adapter does not implement `Refunder` yet; its refund API must be added from the official Midtrans documentation in a follow-up.

## Invoice IDs

Providers limit invoice ID length and characters; these limits are provider-specific, so verify them against the provider's documentation. `InvoiceIDMapper` issues IDs of at most `MaxLength` bytes drawn uniformly from `Alphabet` (default Crockford base32) after an optional `Prefix`, binds them to your order code and resolves them back. Configurations with under 32 bits of randomness are rejected; collisions are retried against the store. `Issue` is idempotent per order code.

```go
ids, _ := commerce.NewInvoiceIDMapper(commerce.InvoiceIDConfig{MaxLength: 20, Prefix: "KW"}, &commerce.MemoryInvoiceIDStore{})
invoiceID, _ := ids.Issue(ctx, "ORDER/2026-12/000123")
orderCode, _ := ids.Resolve(ctx, invoiceID)
```

## Testing adapters

`commercetest.Server` is an `httptest` fake payment API. Point the adapter's API base at it (directly or through `<PROVIDER>_API_BASE` with `Setenv`), register the provider's wire format with `Handle` or `JSON`, inject `429`/`5xx` with `Fail` and assert on `Requests()`. `commercetest.Provider` is an in-memory `Provider` and `Refunder` for testing code that calls `Settle` or `RefundPolicy`. `commercetest.DOKUServer` is a DOKU-shaped fake on `Server` (create payment, status, cancellation, SNAP B2B token, signature checks) with helpers that build signed Checkout and SNAP notifications. `commercetest.XenditServer` does the same for Xendit (basic auth, sessions, cancellation, refunds, webhooks).

`commercetest.RunProviderContract(t, newSubject)` is the shared suite every adapter passes (Midtrans, DOKU and Xendit run it in `provider_contract_test.go`): payment creation, status mapping, rejection of forged notifications, exactly one settlement after the status query confirms it, amount mismatches and status-API outages. A new adapter supplies a `ContractSubject` that translates `PaymentStatus` into its provider's vocabulary.

## DOKU Checkout

`DOKUProvider` implements `Provider` for DOKU Checkout using the standard library only. It does not implement `Refunder`: DOKU documents no generic refund API for Checkout orders, only per-channel ones (for example cards), which need channel-specific data.

```go
ids, _ := commerce.NewInvoiceIDMapper(commerce.DOKUInvoiceIDConfig(30, "KW"), invoiceStore)
doku, err := commerce.NewDOKUProvider(commerce.DOKUConfig{
	ClientID:          os.Getenv("DOKU_CLIENT_ID"),
	SecretKey:         os.Getenv("DOKU_SECRET_KEY"),
	Environment:       commerce.DOKUSandbox,       // or commerce.DOKUProduction
	APIBase:           os.Getenv("DOKU_API_BASE"), // optional, e.g. a fake server in tests
	EnabledChannels:   []string{"QRIS", "VIRTUAL_ACCOUNT_BCA", "VIRTUAL_ACCOUNT_BRI"},
	InvoiceIDs:        ids,
	SNAPPrivateKeyPEM: os.Getenv("DOKU_SNAP_PRIVATE_KEY"), // optional: enables SNAP tokens
})
res, err := doku.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "ORDER/2026-12/000123",
	Amount: commerce.IDR(breakdown.CustomerTotal.Minor), Method: commerce.PaymentMethodQRIS})
// redirect the customer to res.PaymentURL; store res.OrderID as the order's InvoiceID

// notification handler
payload, err := commerce.ReadDOKUNotification(r, 0)
d, err := settler.Settle(ctx, doku, commerce.Notification{Payload: payload, Order: order})
```

- **Start-up validation**: empty `ClientID`/`SecretKey`, a missing environment, an empty channel allow-list, an unparsable SNAP key, a production environment pointed at a sandbox host or a sandbox environment pointed at `api.doku.com` are rejected with explicit messages that never contain credential values.
- **Channels**: `EnabledChannels` lists DOKU `payment_method_types` values activated for the merchant. `PaymentRequest.Method` selects the enabled channels of that kind (QRIS, `VIRTUAL_ACCOUNT_*`, `CREDIT_CARD`, `EMONEY_*`, `ONLINE_TO_OFFLINE_*`); `Metadata[DOKUChannelsKey]` names them exactly. Anything outside the allow-list fails with `ErrChannelNotEnabled` before any network call. Channels such as QRIS, cards, BCA and e-wallets need DOKU's own merchant review; until DOKU activates them, requests fail even when the integration is correct.
- **Invoice numbers**: DOKU allows 64 characters, or 30 while the card channel is active, and some channels refuse symbols. Use `DOKUInvoiceIDConfig(30, prefix)` with `InvoiceIDMapper`; `PaymentResponse.OrderID` is then the DOKU invoice number and `Resolve` maps it back. Without a mapper, order IDs longer than `InvoiceMaxLength` (default 30) are rejected.
- **Amounts**: `order.amount` and line-item prices are sent as integer rupiah; only IDR is accepted, and line items must add up to the amount, as DOKU requires.
- **Settlement**: a notification is only a trigger. `GetStatus` (`GET /orders/v1/status/{invoice}`) must confirm `SUCCESS` before `Settle` returns `settle`. `FAILED` maps to pending, because with Checkout the customer may retry with another method; `EXPIRED` maps to expired; `REFUNDED`/`VOIDED` map to cancelled. DOKU events use invoice-level idempotency (empty `TransactionID`), so Checkout and SNAP notifications for the same payment deduplicate.
- **Notifications**: DOKU signs headers and the request path, so the payload is an envelope built by `ReadDOKUNotification`. Checkout notifications (`Signature` header, also used for QRIS paid through SNAP) and SNAP virtual-account and direct-debit notifications (`X-SIGNATURE`) are verified with constant-time comparison; a missing or wrong signature is rejected. Answer Checkout notifications with any 2xx and SNAP ones with `DOKUSNAPAck("2002500")` (VA) or `DOKUSNAPAck("2005600")` (direct debit).
- **SNAP tokens**: `SNAPAccessToken` caches the B2B token, refreshes it `TokenRefreshSkew` (default 60s) before expiry, and concurrent callers share one refresh. Failures match `ErrDOKUAuth`. `SNAPRequest` signs SNAP calls (VA, QRIS, direct-debit status) with the cached token.
- **Secrets**: errors carry only the HTTP status, DOKU's response code and messages, never raw bodies, signatures, tokens or keys; events keep a redacted signature.
- **Readiness**: `Readiness()` returns environment, API base, enabled channels, which credentials are present (booleans), SNAP token state and the last successful status call and last status error, without making a network call.

Sources (developers.doku.com, read 2026-12-11): Checkout backend integration (`/accept-payments/doku-checkout/integration-guide/backend-integration`), supported payment methods (`/accept-payments/doku-checkout/configuration/supported-payment-methods`), non-SNAP signature (`/get-started-with-doku-api/signature-component/non-snap/...`), SNAP symmetric signature (`/get-started-with-doku-api/signature-component/snap/symmetric-signature`), B2B token (`/accept-payments/direct-api/snap/integration-guide/get-token-api/b2b`), status APIs (`/get-started-with-doku-api/check-status-api/non-snap` and `/snap`), notification samples and best practice (`/get-started-with-doku-api/notification/...`) and cancel order (`/accept-payments/doku-checkout/order-and-notification-handling/cancel-order-api`).

Verify against provider docs (left configurable or flagged in code):

- Which access token SNAP notifications are signed with: the bearer token in the notification (`SNAPTokenFromHeader`, default) or the merchant's own B2B token (`SNAPTokenOwn`). DOKU's docs and SDKs disagree.
- Whether SNAP symmetric signatures use the Checkout secret key (`SNAPSecretKey` defaults to `SecretKey`).
- The SNAP `X-TIMESTAMP` zone: samples use `+07:00`, one field description says UTC (`SNAPTimestampZone`).
- Whether the SNAP VA acknowledgement must echo `virtualAccountData`.
- That `transaction.original_request_id` from the status API is the `payment.original_request_id` the cancel API expects.
- That the Checkout status API reports payments whose notifications arrive in SNAP format; if it does not, `Settle` returns `retry-later` rather than settling.
- DOKU's merchant-side SNAP token endpoint (DOKU calling the merchant for a token) is not documented publicly and is not implemented.

## Xendit Payment Sessions

`XenditProvider` implements `Provider` and `Refunder` with the standard library only. It uses Payment Sessions (`session_type: PAY`, `mode: PAYMENT_LINK`), the hosted checkout Xendit documents as the successor of the legacy Invoice API (`/v2/invoices`); legacy invoices are not supported.

```go
xendit, err := commerce.NewXenditProvider(commerce.XenditConfig{
	SecretKey:     os.Getenv("XENDIT_SECRET_KEY"),
	CallbackToken: os.Getenv("XENDIT_CALLBACK_TOKEN"),
	Environment:   commerce.XenditTest,          // or commerce.XenditLive
	APIBase:       os.Getenv("XENDIT_API_BASE"), // optional, e.g. a fake server in tests
	Sessions:      sessionStore,                 // durable XenditSessionStore
	MethodChannels: map[commerce.PaymentMethod][]string{commerce.PaymentMethodCreditCard: {"CARDS"}},
})
checkout.Provider = xendit // checkout and order code stay the same

// notification handler
payload, err := commerce.ReadXenditNotification(r, 0)
decision, result, err := orders.SettleWebhook(ctx, settler, xendit, payload)
```

- **Start-up validation**: an empty secret key or callback token, a missing session store or environment, a key whose prefix belongs to the other environment, an invalid `APIBase`, plain HTTP in live mode (except loopback) and an unsupported country are rejected without printing credentials. Test and live mode share `https://api.xendit.co`; the key selects the mode. A live provider also refuses a payment link on Xendit's test hosts.
- **Identifiers**: your order ID is the session's `reference_id` (1-64 characters) and stays the `OrderID` everywhere; the `payment_session_id` is only the `TransactionID`. Xendit documents no lookup by `reference_id`, so `XenditSessionStore` keeps the link. `MemoryXenditSessionStore` forgets it on restart: production needs a durable store, or status queries fail with `ErrXenditSessionUnknown` and `Settle` answers `retry-later`.
- **Repeated `CreatePayment`**: Xendit documents no idempotency header for sessions, so the adapter returns the existing `ACTIVE` or `COMPLETED` session for the same order and amount, cancels an `ACTIVE` session of another amount before replacing it, and creates a new one after expiry. Two truly simultaneous calls can still create two sessions; serialise them per order if that can happen.
- **Statuses**: `XenditStatusMap` is the whole table, as data with documentation links. `ACTIVE` is pending, `COMPLETED` settled, `EXPIRED` expired and `CANCELED` cancelled. Any other value is an `*UnknownStatusError` and never settles.
- **Settlement**: a webhook is only a trigger; `GET /sessions/{session_id}` must report `COMPLETED` with the expected amount. When an order has several sessions, a completed one wins, so a payment on an older link is not missed.
- **Notifications**: Xendit sends the account's token in `x-callback-token` and does not sign the body. The token is compared in constant time; a missing or wrong one is rejected. `payment_session.completed` and `payment_session.expired` are accepted, other events are refused. The envelope contains the token, so do not log it; `WebhookEvent.RawPayload` holds only the body.
- **Channels**: `AllowedChannels` limits `allowed_payment_channels`, `MethodChannels` translates `PaymentRequest.Method`, and `Metadata[XenditChannelsKey]` names channels for one payment. A method or channel that is not configured fails with `ErrChannelNotEnabled` before any network call.
- **Refunds**: `POST /v3/refunds` for eligible card, e-wallet, direct-debit and QR payments. `RefundRequest.IdempotencyKey` is required and becomes the refund's `reference_id`. Channels without refunds match `ErrRefundUnsupported`. Refunds can stay `pending`; the refund webhook is not handled yet.
- **Read-only mode**: with `ReadOnly: true`, `CreatePayment` fails with `ErrProviderReadOnly`, while `GetStatus`, `VerifyWebhook`, `CancelPayment` and `Refund` keep working. Use it for the old adapter after switching providers, with the same session store.
- **Readiness**: `Readiness()` reports environment, API base, country, channels, read-only mode, which credentials are present (booleans) and the last status call, without a network call.

Sources (read 2026-12-12): [authentication](https://docs.xendit.co/api-reference/), [API keys](https://docs.xendit.co/docs/api-keys), [key prefixes](https://help.xendit.co/hc/en-us/articles/16516398053273-What-is-API-Key-and-How-Do-I-Create-Them), [create](https://docs.xendit.co/apidocs/create-session), [get](https://docs.xendit.co/apidocs/get-session) and [cancel](https://docs.xendit.co/apidocs/cancel-session) session, [session webhook](https://docs.xendit.co/apidocs/webhook-notification-sent-defined-webhook-url-updates-payment-session), [webhook token](https://docs.xendit.co/docs/handling-webhooks), [session lifecycle](https://docs.xendit.co/docs/payment-sessions-overview), [migration from Invoice](https://docs.xendit.co/docs/migrate-to-payment-session) and [refunds](https://docs.xendit.co/apidocs/create-a-refund).

Verify against provider docs (left configurable or flagged in code):

- The channel codes for `AllowedChannels` and `MethodChannels`; the session pages show only examples such as `CARDS` and `DANA`.
- `ItemType` and `ItemCategory`, which Xendit requires per item (defaults `PHYSICAL_PRODUCT` and `GENERAL`).
- The secret-key prefixes, which come from a help-centre article; `SkipKeyPrefixCheck` turns the check off.
- That a repeated refund `reference_id` is rejected: the page lists `409 DUPLICATE_ERROR` without describing the trigger.

## Example (Midtrans)

```go
package main

import (
	"context"
	"fmt"
	"os"

	"pkg.krewire.com/go/api/commerce"
	"pkg.krewire.com/go/core/model"
)

func main() {
	provider, err := commerce.NewMidtransProvider(commerce.MidtransConfig{
		ServerKey:    os.Getenv("MIDTRANS_SERVER_KEY"),
		ClientKey:    os.Getenv("MIDTRANS_CLIENT_KEY"),
		IsProduction: os.Getenv("MIDTRANS_IS_PRODUCTION") == "true",
		APIBase:      os.Getenv("MIDTRANS_API_BASE"), // optional override, e.g. a fake server in tests
	})
	if err != nil {
		panic(err)
	}

	res, err := provider.CreatePayment(context.Background(), commerce.PaymentRequest{
		OrderID: "INV-202610-001",
		Amount:  commerce.IDR(150000),
		Tier:        model.TierPro,
		Customer: commerce.CustomerDetail{
			FirstName: "Budi",
			Email:     "budi@example.com",
		},
		CallbackURL: "https://cloud.krewire.com/billing/callback",
	})
	if err != nil {
		panic(err)
	}

	fmt.Printf("Payment Snap URL: %s\n", res.PaymentURL)
}
```

## Security & Verification

All incoming webhook payloads are verified using SHA-512 with the merchant's `ServerKey` before processing (`SHA512(order_id + status_code + gross_amount + server_key)`).
- **Constant-Time Verification (Pillar S1: Secure)**: Signatures are compared using `crypto/subtle.ConstantTimeCompare` to guarantee immunity against timing side-channel attacks.
- **Fail-Closed Policy**: If the signature header is missing or does not match exactly, the webhook returns an unauthorized error immediately. Never disable signature checks in production.
- **Signature evidence**: `WebhookEvent.SignatureVerified` is true only when the signature matched a configured secret. Without a server key the Midtrans adapter rejects every webhook with `ErrProviderNotConfigured`, because anyone can compute the signature for an empty key.
- **Amounts on the wire**: `gross_amount` and item prices are rendered from integer minor units; amounts finer than the currency's minor unit (for example fractional rupiah) are rejected locally with `RoundExact`.

## Store staff roles (`commerce/storeaccess`)

Per-store staff roles, store memberships, break-glass support access and agent delegation for multi-tenant commerce applications live in the subpackage [`commerce/storeaccess`](storeaccess.md) (krewire#849). It builds on the core resource authorization contract [`auth/authz`](authz.md); the root `commerce` package keeps depending only on `errs` and `model`.
