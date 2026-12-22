# `api`

Import: `pkg.krewire.com/go/api`

Module overview for the `api` Core module (a `go.work` member). Import its packages individually; the module root itself has no Go package.

Package and module counts are generated in the [module inventory](./inventory.md).

## Packages

| Package | Summary | Reference |
|---|---|---|
| `pkg.krewire.com/go/api/commerce` | — | [commerce](./commerce.md) |
| `pkg.krewire.com/go/api/commerce/commercetest` | Package commercetest provides fakes for testing code built on pkg.krewire.com/go/commerce: an in-memory Provider and an httptest server that adapters point their API base URL at. | — |
| `pkg.krewire.com/go/api/commerce/storeaccess` | Package storeaccess is the per-store staff role contract for multi-tenant commerce applications (krewire/krewire#849). | [storeaccess](./storeaccess.md) |
| `pkg.krewire.com/go/api/commerce/whatsapp` | Package whatsapp is the provider-neutral WhatsApp customer-service channel for commerce applications (krewire/krewire#855): sending and receiving messages for a store, a shared team inbox, and opt-in broadcasts with opt-out handling. | [whatsapp](./whatsapp.md) |
| `pkg.krewire.com/go/api/commerce/whatsapp/cloudapi` | Package cloudapi is the reference whatsapp.Channel and whatsapp.Webhook for the official WhatsApp Business Platform Cloud API, built on the standard library only (net/http, crypto/hmac). | — |
| `pkg.krewire.com/go/api/commerce/whatsapp/whatsapptest` | Package whatsapptest is a fake of the WhatsApp Business Platform Cloud API for tests without network access: an httptest server for the send and phone-number endpoints with fault injection, and builders for signed inbound webhooks (messages and delivery statuses). | — |
| `pkg.krewire.com/go/api/contract` | Package apicontract defines typed, versioned service contracts for the service and gateway workloads (ref #137). | — |
| `pkg.krewire.com/go/api/contract/clientgen` | Package clientgen generates a typed Go client from a service contract (ref #137). | — |
| `pkg.krewire.com/go/api/contract/contracttest` | Package contracttest turns a compiled contract into Go test gates (ref #137): baseline compatibility checks that force an explicit versioning decision, golden artifact checks, and conformance cases that exercise a live handler and verify every response against the contract. | — |
| `pkg.krewire.com/go/api/contract/examples/todo/todoapi` | Package todoapi is the example contract for the todo service: the single source from which the server binding, generated client, OpenAPI document, gateway routes, and compatibility baseline all derive (ref #137). | — |
| `pkg.krewire.com/go/api/contract/examples/todo/todoclient` | — | — |
| `pkg.krewire.com/go/api/contract/examples/todo/todoservice` | Package todoservice implements the example todo contract on pkg/web. | — |
| `pkg.krewire.com/go/api/contract/gatewaybind` | Package gatewaybind derives pkg/web/gateway routes from a compiled contract, so the gateway never restates a service's paths (ref #137). | — |
| `pkg.krewire.com/go/api/contract/httpbind` | Package httpbind binds typed service contracts (pkg/apicontract) to HTTP: Handle registers a typed handler on a pkg/web router with request decoding, authentication enforcement, validation, and declared error mapping; Call is the matching typed client. | — |
| `pkg.krewire.com/go/api/contract/internal/bind` | Package bind holds the request-field location rules shared by the contract compiler, the server binding, and the typed client, so the three can never disagree about where a field travels on the wire. | — |
