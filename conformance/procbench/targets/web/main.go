// Target: a service on github.com/krewire/krewire/web (full web stack:
// router, middleware, SSG/SSR machinery linked in).
package main

import (
	"net/http"
	"os"

	"github.com/krewire/krewire/web"
)

func main() {
	app := web.NewApp()
	app.Method(http.MethodGet, "/health", func(w http.ResponseWriter, _ *http.Request, _ web.Params) { w.Write([]byte("ok")) })
	if err := http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), app.Handler()); err != nil {
		os.Exit(1)
	}
}
