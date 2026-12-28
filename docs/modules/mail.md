# `mail`

Import: `pkg.krewire.com/go/messaging/mail`

## Purpose

A modular, multi-driver transactional email delivery system. Abstracts email dispatch across SMTP, Resend, SendGrid, Postmark, and in-memory mock drivers. Features a fluent message builder, standard RFC 5322 MIME multipart encoding (HTML, plain text, and base64 attachments), and fail-closed validation.

## Main API

- **Core**:
  - `Message` and fluent builder: `NewMessage().SetFrom(...).AddTo(...).SetSubject(...).SetHTML(...).Attach(...)`
  - `BuildMIME(msg *Message) ([]byte, error)`
  - `Driver` interface (`Name() string`, `Send(ctx context.Context, msg *Message) error`, `Close() error`)
  - `Mailer`: `NewMailer(driver Driver) *Mailer`, `Mailer.Send(ctx context.Context, msg *Message) error`
- **Supported Drivers**:
  - **SMTP**: `NewSMTPDriver(cfg SMTPConfig)` (supports TLS, STARTTLS, Plain auth, custom ports)
  - **Resend**: `NewResendDriver(cfg ResendConfig)` (Resend REST API)
  - **SendGrid**: `NewSendGridDriver(cfg SendGridConfig)` (SendGrid v3 API)
  - **Postmark**: `NewPostmarkDriver(cfg PostmarkConfig)` (Postmark transactional email API)
  - **Memory**: `NewMemoryDriver()` (captures sent messages in memory for unit testing)

- **SMTP presets** (data in `smtp_presets.json`): `SMTPPresets()`, `LookupSMTPPreset(name)`, `SMTPPreset.Config(user, pass)`.
  - `gmail` (`smtp.gmail.com`, 587 STARTTLS or 465 TLS) and `brevo` (`smtp-relay.brevo.com`, 587/2525, or 465 TLS) were verified against the providers' official docs (2026-12-11).
  - `mailketing` is an unverified, configurable example: its public docs list ports 587/465 but no host, so `Config` refuses it until a host is set. Verify every preset against provider docs before relying on it.
  - `SMTPConfig` redacts its password for `fmt` (`%v`, `%+v`, `%#v`) and `log/slog`.

## Email marketing (`mail/marketing`)

Import: `pkg.krewire.com/go/messaging/mail/marketing` (standard library + `mail` only).

- **Subscribers**: `Subscriber` (status `pending`, `subscribed`, `unsubscribed`, `bounced`, `complained`), `List`, `Consent` (source, time, optional IP and user agent, confirmation time). `Subscriptions.Subscribe` records consent and returns a double opt-in token; `Confirm` activates the address. Status is per account: one unsubscribe stops every campaign of the store. Bounced or complained addresses cannot be re-added (`ErrSuppressed`).
- **Unsubscribe**: `Signer` issues HMAC-SHA256 tokens bound to a purpose (`confirm` or `unsubscribe`); tampered, forged, expired or wrong-purpose tokens fail with `ErrInvalidToken`. `ListUnsubscribeHeaders` builds `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` (RFC 8058, HTTPS only). `UnsubscribeHandler` needs no login; POST unsubscribes, GET only shows a confirmation form so link scanners never unsubscribe.
- **Suppression hooks**: `HandleBounce`, `HandleComplaint` (wire them to provider webhooks or DSNs).
- **Quotas**: `Entitlements` port (`EmailQuota`, atomic `ReserveEmails(n, partial)`, `ReleaseEmails`) so plans (#848, `commerce`) plug in without `mail` importing them. `MemoryEntitlements` is the reference. `Campaigns.Policy` is `QuotaReject` (default, error wraps `ErrQuotaExceeded` with the reason) or `QuotaTruncate` (sends to as many as allowed, reports `Truncated`). Unlimited plans are never capped. Quota is reserved before enqueueing and released for messages that are skipped, dead-lettered or never enqueued.
- **Campaigns**: `Campaign` (subject, HTML and text templates, list, schedule, author). `Campaigns.Launch` resolves the sendable audience, asks the `Approver` (mandatory for `AuthorAgent`, optional via `RequireApproval`) with an `ApprovalRequest` showing audience size and quota impact, reserves quota and fills the `Outbox`.
- **Merge variables**: `Renderer` (default `TemplateRenderer`: `{{.email}}`, `{{.name}}`, `{{.unsubscribe_url}}` plus subscriber attributes; HTML escaped).
- **Sending**: `Dispatcher.RunOnce` claims due outbox items, re-checks subscriber status, throttles per driver name (`Rates`, conservative `DefaultRate`), sends through any `mail.Driver`, retries with exponential backoff (`RetryPolicy`) and dead-letters after `MaxAttempts`. `BatchJob{D}` satisfies the `cloud/worker` `Job` interface, so enqueue it with a cron spec to run on a worker.
- **Reports**: `Outbox.Report` returns JSON-tagged counts (sent, failed, retrying, skipped, bounced, complained, unsubscribed); `Outbox.DeadLetters` lists failed items.

## Example

```go
package main

import (
	"context"

	"pkg.krewire.com/go/messaging/mail"
)

func main() {
	ctx := context.Background()

	// Initialize Resend driver (or SMTP, SendGrid, Postmark)
	driver, err := mail.NewResendDriver(mail.ResendConfig{
		APIKey: "re_live_secret_key",
	})
	if err != nil {
		panic(err)
	}

	mailer := mail.NewMailer(driver)
	defer mailer.Close()

	msg := mail.NewMessage().
		SetFrom("Krewire Cloud <billing@krewire.com>").
		AddTo("client@example.com").
		SetSubject("Your Krewire Invoice #1024").
		SetHTML("<h1>Invoice Paid</h1><p>Thank you for using Krewire Cloud.</p>").
		Attach("invoice.pdf", "application/pdf", []byte("%PDF..."))

	if err := mailer.Send(ctx, msg); err != nil {
		panic(err)
	}
}
```

## Security & Architecture Boundaries

- **MIME & Injection Protection**: `BuildMIME` rejects CR or LF in the subject, addresses and header lines.
- **Credentials**: SMTP passwords never appear in `fmt` or `slog` output; the dispatcher logs campaign and item IDs, not addresses or credentials.
- **Go-First**: Standard library `net/smtp` and `net/http` only; zero external CGO dependencies.
- **Downward Dependency Pyramid**: Depends only on Level 1 (`errs`, `model`).
