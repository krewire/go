# `router`

Import: `pkg.krewire.com/go/web/router`

## Purpose

Standalone, minimal-dependency HTTP router: method routing with path parameters, route groups, middleware, named routes with URL generation, static file serving, and controller registration. `router.Router` implements `http.Handler`.

## Main API

- `router.New()` / `router.NewRouter()`: empty router.
- `Get`, `Post`, `Put`, `Patch`, `Delete`, `Options`, `Head`, `Any`, `Match(methods, pattern, h)`, `Handle(method, pattern, h)`, `MustHandle`: register a `HandlerFunc` (`func(http.ResponseWriter, *http.Request, router.Params)`).
- `HandleFunc(pattern, http.HandlerFunc)`: register a plain `net/http` handler.
- `Group(prefix, mws...)`, `Prefix`, `Mount(prefix, fn, mws...)`, `Middleware(mws...)`, `Use(mws...)`: compose route groups and `router.Middleware` (`func(http.Handler) http.Handler`).
- `Where(param, constraint)`: constrain a path parameter.
- `Name(prefix)` / `As(prefix)`, `URL(name, router.PathParams)`, and `RouteURL(name, params...)`: named routes and reverse routing (`RouteURL` accepts alternating key/value pairs or a params map and returns `""` when unresolved).
- In SSG/template rendering (`pkg.krewire.com/go/web/server/ssg`), `{route('name', ...)}` resolves named routes registered via `Site.NamedRoute`, `Site.WithRoutes`, page frontmatter `name:`, or derived page route names (e.g., `/` → `home`, `/about` → `about`).
- `Route(method, pattern)`, `GET`, `POST`, `PUT`, `PATCH`, `DELETE`: fluent `*RouteBuilder` registration.
- `Register(controller)`: register a `router.Controller` or `router.Registrar` (`router.AsRegistrar(func(*Router))`).
- `Static(prefix, dir)`, `StaticFS(prefix, fs.FS)`, `Redirect`, `PermanentRedirect`, `Fallback`.
- `Routes()`, `HasRoute(method, pattern)`: introspection.

## Example

<!-- docs:compile id=router-example imports=fmt,net/http,pkg.krewire.com/go/web/router -->
```go
r := router.New()
r.Get("/users/{id}", func(w http.ResponseWriter, req *http.Request, p router.Params) {
	fmt.Fprintf(w, "user %s", p["id"])
})
http.ListenAndServe(":8080", r)
```

## Boundaries

`router` depends only on the Go standard library. The full web stack (SSG, SSR, gateway, middleware presets) lives in [`web`](./web.md).
