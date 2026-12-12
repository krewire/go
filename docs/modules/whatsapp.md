# `commerce/whatsapp`

Import: `github.com/krewire/krewire/commerce/whatsapp`

## Purpose

A provider-neutral WhatsApp customer-service channel for a store: send and receive messages, work a shared team inbox, and broadcast to opted-in contacts with opt-out handling. The reference adapter talks to the **official** WhatsApp Business Platform Cloud API. Unofficial WhatsApp Web protocol clients must not be used in core; a community one would belong in `hub`, labelled with the provider terms-of-service risk.

Packages (standard library plus the `commerce` root only, float-free):

| Package | Contents |
|---|---|
| `whatsapp` | `Channel`, `Webhook`, `Receiver`, `Inbox`, `Broadcasts`, `Outbox`, `Dispatcher`, `Throttle`, in-memory stores |
| `whatsapp/cloudapi` | Cloud API `Client` (implements `Channel` and `Webhook`) |
| `whatsapp/whatsapptest` | httptest fake of the Cloud API with fault injection and signed webhook builders |

## Wiring

```go
ch, err := cloudapi.New(cloudapi.Config{PhoneNumberID: id, AccessToken: token, AppSecret: secret, VerifyToken: verify})
inbox := &whatsapp.Inbox{Store: db, Contacts: db, Policies: db, Outbox: outbox, Access: access, Evidence: audit,
	Route: func(ctx context.Context, provider, sender string) (string, error) { return storeOf(ctx, sender) }}
http.Handle("/webhooks/whatsapp", &whatsapp.Receiver{Webhook: ch, Processed: processed, Sink: inbox.Ingest})

d := &whatsapp.Dispatcher{Outbox: outbox, Channels: whatsapp.ChannelSet(ch), Contacts: db, OnUpdate: inbox.Track,
	Throttle: &whatsapp.Throttle{PerSender: whatsapp.Limit{Messages: 20, Per: time.Second}}}
queue.Enqueue(ctx, whatsapp.OutboxJob{D: d}, worker.Options{}) // cloud/worker; schedule it every minute
```

`OutboxJob` satisfies the `cloud/worker` `Job` interface structurally; `commerce` does not import `cloud`. `MemoryStore`, `MemoryOutbox` and `MemoryEvidence` are for tests and single-instance use; durable stores implement the same interfaces.

## Inbound

- `Receiver` answers the provider handshake, rejects unsigned bodies (401) and oversized ones (413), and applies each `Event` once per `Event.Key` through a `commerce.ProcessedStore`. The inbox also refuses a second message with the same provider ID, so replaying a webhook N times creates one message even if the idempotency store is lost.
- A failed event answers 500 and is completed by the provider's retry; every `Inbox.Ingest` step is safe to repeat.
- Delivery statuses only move forward. A receipt that overtakes the dispatcher is refused for one minute so that the provider redelivers it.

## Shared inbox

A `Conversation` is one contact's thread with one store's number: `open`, `pending` or `closed`, optionally assigned. A new inbound message reopens it. `List`, `Get`, `Assign`, `SetStatus`, `Draft`, `SendDraft` and `Reply` authorize through `Access` and then read only the addressed store: another store's record is `ErrNotFound`. Free-form replies need an open customer service window (24 hours after the contact's last message), otherwise `ErrWindowClosed`.

`Access` is the seam for store roles. With `commerce/storeaccess` (krewire/krewire#849) conversations map to the `customers` resource, where the `cs` role holds list, read and update:

```go
access := whatsapp.AccessFunc(func(ctx context.Context, s whatsapp.Staff, a whatsapp.Action, storeID string) error {
	store, err := loadStore(ctx, storeID) // storeaccess.Store{ID, TenantID}
	if err != nil {
		return err
	}
	return guard.Check(ctx, principalFrom(ctx), string(a),
		storeaccess.Target{Store: store, Type: storeaccess.ResCustomers}, storeaccess.InStore(storeID))
})
```

Build `Staff` from the same verified principal: `Staff.Agent` decides whether a human must send.

## Agents

Agents may `Draft`; a human releases the draft with `SendDraft` (`Author` and `SentBy` record both). Agents send by themselves only while the store's `AutoReplyPolicy` is enabled. Only a human can change the policy (`SetAutoReply`). The policy change and every automated reply are written to the `EvidenceSink` **before** they take effect; if the record fails the action is refused (`ErrEvidence`). Automated replies never go to a contact who opted out.

## Contacts and broadcasts

- Consent is per store and contact. Broadcasts go to `opted_in` contacts only; contacts never asked are excluded like opted-out ones. Consent is checked when the audience is built and again just before each send.
- `Keywords` is configurable per inbox. A message matches when the whole text equals a keyword, ignoring case and punctuation, so "Stop!" opts out and "please don't stop" does not. Defaults: `STOP`, `UNSUBSCRIBE`, `BERHENTI`, `STOP PROMO`; `START`, `SUBSCRIBE`, `MULAI` opt in.
- `Broadcasts.Launch` sends one approved template. Body parameters may use the `customer` and `store` variables of the [message template engine](./commerce.md#follow-up-message-templates); an unknown variable fails the launch.
- Audiences larger than `ApprovalThreshold` (default 100), and every agent-authored broadcast, need the `Approver` callback. `ApprovedBy` and `ApprovedAt` are recorded on the broadcast and as evidence; an approval without an approver, or by the launching agent, is rejected. A launch is recorded once, with its audience size; its messages carry `broadcast_id` and `automated` in the outbox.
- `Report` returns queued, retrying, sent, delivered, read, failed, dead and skipped counts.

## Outbox

- **Throttling.** `Throttle` is a sliding window per sender and per (sender, recipient). Without one, 60 messages per minute per sender apply. It counts in one process; several workers sending for one number need a shared `Throttler`. Waiting for the throttle does not use up attempts.
- **Retries.** Outages, disconnections and rate limits retry with a doubling backoff (default 5 attempts from 30 seconds). Exhausted or permanent errors are dead-lettered with the `Reason`; list them with `DeadLetters`. An inbox reply then shows as `failed` with the error.
- **Restarts.** All state is in the outbox. A stopped worker hands unsent items back; items of a crashed one return to the queue after `Lease` (default 15 minutes), so delivery is at least once: a crash between the send and the save can repeat a message.

## Cloud API adapter

Checked against Meta's documentation on 2026-12-12:

| Detail | Source |
|---|---|
| `POST graph.facebook.com/<version>/<phone number ID>/messages`, Bearer token, text payload, response `messages[].id`, 24-hour window | [Send messages](https://developers.facebook.com/docs/whatsapp/cloud-api/guides/send-messages) |
| Handshake (`hub.mode`, `hub.verify_token`, `hub.challenge`), `X-Hub-Signature-256` as HMAC-SHA256 with the app secret | [Create a webhook endpoint](https://developers.facebook.com/documentation/business-messaging/whatsapp/webhooks/create-webhook-endpoint.md) |
| 3 MB payloads, retries for up to 7 days, duplicates possible | [Set up webhooks](https://developers.facebook.com/docs/whatsapp/cloud-api/guides/set-up-webhooks) |
| Status values and `errors[]` | [Status webhook](https://developers.facebook.com/docs/whatsapp/cloud-api/webhooks/reference/messages/status) |
| Templates must be `APPROVED`, name rules, `parameter_name` | [Template overview](https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/overview) |
| Error codes and which to retry | [Error codes](https://developers.facebook.com/docs/whatsapp/cloud-api/support/error-codes) |
| Phone number read with `fields=status`, must be connected | [Phone numbers](https://developers.facebook.com/docs/whatsapp/cloud-api/reference/phone-numbers) |

**Verify against provider docs** before production:

- The template request object (`template.language.code`, `template.components[]` with `type: "text"` parameters): the pages we could read do not show it in full, so it has only been tested against our fake.
- The signature is computed over the raw request body; Meta's page says "payload" without naming the byte form.
- Payload fields of button and interactive replies.
- `Config.APIVersion` (default `v27.0`, from Meta's examples), `Config.StatusFields` and `Config.RetryableCodes` are configurable because Meta changes them. Set the throttle below your number's documented throughput (80 messages per second by default).

Meta requires opt-in before a business messages someone and asks businesses to honour opt-outs ([opt-in](https://developers.facebook.com/documentation/business-messaging/whatsapp/getting-opt-in.md)); it names no keywords, so ours are a convention.

## Not included

A companion console on another host exchanges the product catalogue and incoming orders with the platform through signed service requests (krewire/krewire#854): protect those routes with that middleware. Guided "social selling" flows are application code on top of `Inbox.Ingest`.
