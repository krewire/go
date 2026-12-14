package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/krewire/krewire/vanity"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		} else {
			addr = ":8080"
		}
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           vanity.DefaultKrewireHandler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("go.krewire.com vanity server listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
