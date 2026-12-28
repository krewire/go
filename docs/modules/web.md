# Package Reference: `web`

Import: `pkg.krewire.com/go/web`

## 1. Purpose & Architecture

The `web` package provides high-performance HTTP routing, structured observability, distributed tracing propagation, RFC 7807 problem details, Static Site Generation (SSG), and Edge API Gateway routing.

For complete routing, middleware, and gateway specifications, see [Web Framework Reference Guide](./web-runtime/web.md).

---

## 2. Main API Reference

- **`web.NewRouter() *Router`**: Radix-tree HTTP router supporting parameterized paths (`/users/{id}`), wildcards, and route groups.
- **`web.NewApp() *App`**: Monolith application container with recovery, logging, and security headers active by default.
- **`web.JSON(w, status, data)`**: Encodes data to JSON with appropriate headers.
- **`web.WriteProblem(w, problem)`**: Serializes RFC 7807 Problem Details for standardized HTTP error responses.
- **`web.RequestID()` / `web.Logging(logger)` / `web.Recover(logger)`**: Standard observability middleware.
- **`web.ResolveTenant(res)` / `web.HostTenantResolver` / `web.TenantFrom(ctx)`**: Host-based multi-tenant routing with trusted-proxy handling and a dry-run `Explain`; see [Multi-tenant routing](./web-runtime/tenancy.md).
- **`web/gateway.NewGateway()`**: Decoupled reverse-proxy and rate-limiting Edge API Gateway.
- **`web/media`** (standard library + `storage` + `sec`): media uploads that replace free-text image-URL inputs.
  - `media.Uploader{Store, Fields map[string]Policy, Tenant, Index, OnDelete}` is an `http.Handler` for multipart POST. The body is capped with `http.MaxBytesReader` (and a declared `Content-Length` over the cap is refused) before reading; each file is read at most to its field's `MaxBytes`+1. The type is sniffed with `http.DetectContentType`, checked against the field's allow-list (JPEG, PNG, GIF, WebP by default) and the declared type, the image is decoded with dimension and pixel limits, and files containing markup (`<script`, `<html`, `<?php`, ...) are rejected as polyglots. Keys are `<tenant>/<yyyy>/<mm>/<random>.<ext>`, with the extension taken from the sniffed type; the original filename is metadata only. A request stores all its files or none.
  - Each upload returns `Media` JSON: `key`, `url`, `content_type`, `size`, `width`, `height`, `sha256`, `original_name`; with an `Index`, re-uploading the same bytes returns the existing media with `duplicate: true`.
  - `Uploader.URL(key)` builds the URL from storage configuration at render time. `Uploader.Delete`/`DeleteHandler` only touch keys under the caller's tenant (others are 404), and `Uploader.Sweep` deletes unreferenced objects older than a grace period, calling `OnDelete`.
  - SVG is rejected by default. `Policy.AllowSVG` accepts only script-free, self-contained SVG (no scripts, event handlers, external references, DOCTYPE/entities or `foreignObject`); such files are served with `Content-Disposition: attachment`.
  - `media.FileServer{Dir}` serves a `Local` store: `GET`/`HEAD` only, keys checked with `storage.ValidateKey` and `sec.SafePath` and opened through `os.Root` (no traversal or symlink escape), `Content-Type` from the key extension, `X-Content-Type-Options: nosniff`, a sandboxing CSP and immutable cache headers.
  - Keep the upload directory outside the source tree, or ignore it with an anchored pattern such as `/uploads/`: an unanchored `uploads` also hides any source directory of that name.

---

## 3. Usage Example

```go
package main

import (
    "net/http"
    "pkg.krewire.com/go/web"
)

func main() {
    r := web.NewRouter()
    r.Use(web.RequestID())
    r.Use(web.Recover(nil))

    r.Get("/api/status", func(w http.ResponseWriter, req *http.Request) {
        web.JSON(w, http.StatusOK, map[string]string{
            "status":   "operational",
            "trace_id": web.GetRequestID(req),
        })
    })

    http.ListenAndServe(":8080", r)
}
```

---

## 4. Alignment with the Three Pillars (3S)

- **Secure (S1)**: Baseline security headers (CSP, HSTS, X-Content-Type-Options: nosniff) enabled by default; RFC 7807 prevents leaking database credentials in error messages.
- **Sustainable (S2)**: A minimal `web` service measured 13.7 MiB idle and 17.4 MiB RSS after 1,000 requests, with tens-of-milliseconds process cold start, on Apple M1 ([process baseline](../benchmarks/process-baseline.md)).
- **Scalable (S3)**: Seamlessly transitions from local router to decoupled reverse-proxy gateway (`web/gateway`).
- **Error Handling & Server Logs**: `ErrorFor(w, r, err)` negotiates `Accept: text/html` to render user-friendly HTML error pages (with `Log ID` and recovery actions) for browsers while returning structured JSON with `log_id` for API clients, and persists server errors/panics as `krewire_<timestamp>_<LogID>.log` when `KREWIRE_LOG_DIR` or `SetErrorLogDir` is configured.
