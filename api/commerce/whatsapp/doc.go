// Package whatsapp is the provider-neutral WhatsApp customer-service
// channel for commerce applications (krewire/krewire#855): sending and
// receiving messages for a store, a shared team inbox, and opt-in
// broadcasts with opt-out handling.
//
// The pieces fit together like this:
//
//   - Channel is the outbound contract (Send, SendTemplate, Status) and
//     Webhook the inbound one (provider handshake plus signed event
//     parsing). Package cloudapi is the reference adapter for the official
//     WhatsApp Business Platform Cloud API over standard-library HTTPS;
//     package whatsapptest is a fake of that API for tests.
//   - Receiver is the HTTP endpoint for provider webhooks. It verifies every
//     request, then hands each Event to a Sink exactly once per idempotency
//     key, so a webhook replayed N times creates one message.
//   - Inbox holds conversations per store (open, pending, closed; assigned
//     to a staff member). Every query is authorized through Access, which a
//     store-role guard such as commerce/storeaccess implements.
//   - Contacts records consent; inbound opt-out keywords (configurable)
//     opt a contact out. Broadcasts reach opted-in contacts only, need an
//     approval above a configurable audience size, and report delivery.
//   - Outbox and Dispatcher queue every outbound message with per-sender
//     (and per-recipient) throttling, retries with backoff and a dead-letter
//     state that records the reason. OutboxJob runs a dispatcher batch on a
//     cloud/worker queue without this package importing cloud.
//   - Agents draft replies; only a human sends them unless the store enables
//     an AutoReplyPolicy. Policy changes and every automated send are
//     recorded through an EvidenceSink.
//
// Only official provider APIs belong here. Unofficial WhatsApp Web protocol
// clients must not be used in core: they break the provider terms of service
// and get numbers banned. If the community wants one, it belongs in hub,
// clearly labelled with that risk.
//
// The package depends only on the standard library and the commerce root
// package (phone normalisation, idempotency store and message templates).
// It is float-free.
package whatsapp
