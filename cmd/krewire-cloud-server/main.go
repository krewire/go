package main

import (
	"context"
	"fmt"
	"os"

	"github.com/krewire/cloud"
	"github.com/krewire/cloud/internal/app"
)

func main() {
	fmt.Printf("Starting Krewire Cloud PaaS Engine v%s...\n", cloud.Version)

	cfg, err := app.LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Configuration error: %v\n", err)
		os.Exit(1)
	}

	application, err := app.NewApp(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Initialization error: %v\n", err)
		os.Exit(1)
	}

	if err := application.Run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}
