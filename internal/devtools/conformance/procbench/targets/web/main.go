// Target: a service on pkg.krewire.com/go/web/server (full web stack:
// router, middleware, SSG/SSR machinery linked in).
package main

import (
	"net/http"
	"os"

	"pkg.krewire.com/go/web/server"
)

func main() {
	app := web.NewApp()
	app.Method(http.MethodGet, "/health", func(w http.ResponseWriter, _ *http.Request, _ web.Params) { w.Write([]byte("ok")) })
	if err := http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), app.Handler()); err != nil {
		os.Exit(1)
	}
}
