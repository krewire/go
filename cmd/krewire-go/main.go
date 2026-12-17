package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"go.krewire.com/core/version"
	"go.krewire.com/web/vanity"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		} else {
			addr = ":8094"
		}
	}

	var entries []vanity.ModuleEntry
	for mod, v := range version.AllModuleVersions() {
		cat, _, _ := strings.Cut(mod, "/")
		entries = append(entries, vanity.ModuleEntry{
			Path:     "go.krewire.com/" + mod,
			Category: cat,
			Version:  v.String(),
		})
	}

	handler := vanity.DefaultKrewireHandler().WithModules(entries)

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("krewire-go package registry (go.krewire.com) listening on %s (%d modules)", addr, len(entries))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
