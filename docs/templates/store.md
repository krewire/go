# Store Starter (`templates/new/store`)

A multi-store online shop in one Go binary, wired from the commerce, web, auth, mail and storage modules (krewire/krewire#853). It runs with no external service: data is in memory and payments go to a fake provider for development.

---

## 1. Generate a project

`templates` is a Go module, so every tool renders the same files:

```go
files, err := templates.New(templates.Store, "my-shop", templates.Data{Name: "my-shop", Module: "example.com/my-shop"})
```

Then run `go mod tidy` and `go run .` in the new directory and open `http://demo.localhost:8080`. The `README.md` of the generated project covers configuration, the staff API, the payment providers and the move to durable stores.

From the command line, `krew new <name> --store` renders the same files; the name must be a lower-case slug. It requires a krew build that has the `--store` flag (`krew new --help` lists it).

## 2. What it wires

| Capability | Building block |
|---|---|
| Store per subdomain, reserved names, 404 for unknown hosts | `web.HostTenantResolver`, `web.ResolveTenant` |
| Home page from typed sections | `web/landing` with a published sample page |
| Product page, cart quote, checkout, orders | `commerce.PriceCart`, `commerce.Checkout`, `commerce.OrderService` |
| Settlement | `commerce.Settler`, only through `POST /webhooks/payment` |
| Providers | fake (default, development only), DOKU, Xendit or Midtrans by configuration; sandbox unless `PAYMENT_MODE=live` |
| Staff API | `auth.JWTAuth` and `commerce/storeaccess` roles |
| Uploads, receipts, optional help center | `web/media`, `mail`, `book/help` |

Safety defaults:

- The fake provider and the `/dev/` routes do not exist when `APP_ENV=production`. In every other environment the program only accepts loopback addresses.
- A selected provider with missing credentials stops the program at start-up.
- Production also requires HTTPS and a token secret of at least 32 bytes.
- `UPLOAD_DIR` must be absolute, so uploads stay outside the source tree.

## 3. Template rules

- `*.tmpl` files are rendered with `<%` and `%>` as delimiters (`.Name`, `.Module`); other files are copied as they are. `gitignore.tmpl` and `env.example.tmpl` become dotfiles.
- Every `.gitignore` pattern is anchored with a leading `/`. An unanchored pattern such as `uploads` also matches `internal/uploads` and drops source from git.
- The template holds no credentials. Sample values start with `sandbox-` or are empty.

The [starter conformance fixture](../workloads/conformance.md#6-starter-fixtures) checks all of this from a clean clone.
