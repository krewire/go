// Target: a service on github.com/krewire/krewire/router.
package main

import (
	"net/http"
	"os"

	"github.com/krewire/krewire/router"
)

func main() {
	r := router.New()
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request, _ router.Params) { w.Write([]byte("ok")) })
	if err := http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), r); err != nil {
		os.Exit(1)
	}
}
