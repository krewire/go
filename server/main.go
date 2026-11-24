package main

import (
	"context"
	"fmt"
	"os"

	"github.com/krewire/krewire/env"
	"github.com/krewire/krewire/log"
)

func main() {
	debug := EnvFlag("AUTH_DEBUG", "KREWARE_DEBUG")
	runtimeEnv, err := env.ParseEnv(os.Getenv("KREWARE_ENV"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "auth-server: %v\n", err)
		os.Exit(1)
	}
	logger := log.Install(runtimeEnv, debug)

	if err := Run(context.Background(), os.Args, logger); err != nil {
		logger.Error("server terminated", "error", err)
		os.Exit(1)
	}
}
