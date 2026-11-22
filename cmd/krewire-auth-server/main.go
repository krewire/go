// Command krewire-auth-server runs the Krewire identity platform daemon:
// session-based web authentication, API userinfo, and OIDC discovery.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/krewire/auth/internal/app"
	"github.com/krewire/krewire/pkg/env"
	"github.com/krewire/krewire/pkg/log"
)

func main() {
	debug := app.EnvFlag("AUTH_DEBUG", "KREWARE_DEBUG")
	runtimeEnv, err := env.ParseEnv(os.Getenv("KREWARE_ENV"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "auth-server: %v\n", err)
		os.Exit(1)
	}
	logger := log.Install(runtimeEnv, debug)

	if err := app.Run(context.Background(), os.Args, logger); err != nil {
		logger.Error("server terminated", "error", err)
		os.Exit(1)
	}
}
