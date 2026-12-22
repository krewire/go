# `messaging`

Import: `pkg.krewire.com/go/messaging`

Module overview for the `messaging` Core module (a `go.work` member). Import its packages individually; the module root itself has no Go package.

Package and module counts are generated in the [module inventory](./inventory.md).

## Packages

| Package | Summary | Reference |
|---|---|---|
| `pkg.krewire.com/go/messaging/broadcast` | Package broadcast provides a pure-Go RFC 6455 WebSocket server and channel-based event broadcasting hub with zero third-party dependencies. | — |
| `pkg.krewire.com/go/messaging/collab` | — | [collab](./collab.md) |
| `pkg.krewire.com/go/messaging/event` | Package event provides a pure-Go, type-safe in-process event and listener bus with synchronous/asynchronous dispatch and testing recorders. | — |
| `pkg.krewire.com/go/messaging/mail` | — | [mail](./mail.md) |
| `pkg.krewire.com/go/messaging/mail/marketing` | Package marketing adds email-marketing primitives on top of mail: subscribers with double opt-in and a consent record, lists, signed one-click unsubscribe tokens with List-Unsubscribe headers, campaigns with an audience and a schedule, per-plan sending quotas reserved atomically through the Entitlements port, human approval of agent-drafted campaigns, and a worker-friendly outbox whose Dispatcher sends through any mail.Driver with throttling, retries, dead-lettering and bounce/complaint suppression. | [mail](./mail.md) |
| `pkg.krewire.com/go/messaging/notification` | Package notification provides a multi-channel notification dispatcher supporting email, database/in-app, and webhook channels with testing fakes. | — |
| `pkg.krewire.com/go/messaging/sms` | Package sms provides a pure-Go SMS/OTP messaging abstraction with an in-memory driver for local development and unit testing. | — |
