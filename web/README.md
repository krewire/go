# `pkg.krewire.com/go/web`

Unified HTTP & API module for Krewire: **Router**, **typed request-response server**, **`BaseController`**, **API key authentication**, **service mounting**, and **resilient HTTP client** in a single import.

## Server (Router + Request-Response)

```go
package main

import "pkg.krewire.com/go/web"

func main() {
    r := web.NewRouter()
    r.Use(web.SecurityHeaders(), web.CSRF())

    web.MountService(r, "dash", func(grp *web.Router) {
        grp.Get("/ping", web.H(func(_ *web.Request, _ *struct{}) (map[string]bool, error) {
            return map[string]bool{"ok": true}, nil
        }))
    })

    web.Serve(":19000", r)
}
```

## Routing, Controllers & Resources

- **Path matching**: required `{id}`, optional `{slug?}` (with `Defaults`), trailing wildcards `{path...}`, precompiled constraints (`Where`, `WhereNumber`, `WhereAlpha`, `WhereAlphaNumeric`, `WhereUUID`, `WhereIn`), and host/subdomain routing (`Domain("{tenant}.example.com")`).
- **HTTP semantics**: automatic `HEAD` fallback for `GET` routes, `405 Method Not Allowed` with sorted `Allow` header, custom `Fallback` and `MethodNotAllowed` handlers, `View`, `Redirect`, `PermanentRedirect`, `RouteURL`, and route `ModelBind` (`BoundModel[T]`).
- **Middleware orchestration**: `AliasMiddleware`, `MiddlewareGroup`, `WithMiddleware`, and `WithoutMiddleware` on routers and individual routes.
- **Resources & Controllers**: `Resource`, `Resources`, `ApiResource`, `ApiResources`, `Singleton`, `ResourceOptions` (`Only`, `Except`, `Names`, `Parameters`, `Middleware`), `InvokableController`, and `BaseController` (`UseOnly`, `UseExcept`, `ActionMiddleware`, `WrapAction`, `Abort`, `AbortIf`, `AbortUnless`, `Paginate`, `Download`, `File`, `RedirectBack`, `RedirectRoute`, `Flash`, `GetFlash`).

## Request, Response & Form Handlers

- **Request**: `Input`, `All`, `Only`, `Except`, `Has`, `HasAny`, `Filled`, `Missing`, `String`, `Int`, `Float`, `Bool`, `StringSlice`, `WhenHas`, `WhenFilled`, `Merge`, `ClientIP`, `Scheme`, `IsSecure`, `FullURL`, `IsPath`, `RouteName`, `RouteIs`, `BearerToken`, `Accepts`, `ExpectsJSON`, `IsAJAX`, `IsPrefetch`, `CookieValue`, `HasCookie`, `FileHeader`, `HasFile`.
- **Form & typed handlers**: `H`, `HQ`, `HF`, and `HForm` (authorization gate, JSON/form auto-binding, validation with `422`).
- **Response**: `Header`, `AddHeader`, `WithHeaders`, `Cookie`, `WithoutCookie`, `Cache`, `NoCache`, `ETag`, `Download`, `File`, `Stream`, `StreamDownload`, `JSONP`, `Flash`, `Paginated`, `Back`, `RouteRedirect`.

## HTTP Middleware & Signed URLs

- **Security & proxies**: `SecurityHeaders`, `CSRF`, `CORS`, `TrustProxies`, `ForceHTTPS`, `MaxBodySize`, `RequireSignedRequest`, `SignedURL`, `TemporarySignedURL`, `VerifySignedURL`, `RequireSignedURL`.
- **Traffic & lifecycle**: `TrimStrings`, `MethodOverride`, `MaintenanceMode`, `Throttle`, `RateLimit`, `Terminable`, `RequestID`, `Compress`, `Sessions`, `Idempotency`, `CacheControl`, `NoStore`, `MaxAge`, `Immutable`.

## Service-to-Service Client

```go
dash := web.ForService("dash") // defaults to https://api.krewire.com/dash with KREWIRE_API_KEY
resp, err := dash.Get(ctx, "/ping")
```

Subpackages (`web/router`, `web/server`, `web/http`) remain available for backward compatibility.
