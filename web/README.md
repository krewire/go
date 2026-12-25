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

## Service-to-Service Client

```go
dash := web.ForService("dash") // defaults to https://api.krewire.com/dash with KREWIRE_API_KEY
resp, err := dash.Get(ctx, "/ping")
```

Subpackages (`web/router`, `web/server`, `web/http`) remain available for backward compatibility.
