package agentcli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"pkg.krewire.com/go/ai/agent/cli"
	"pkg.krewire.com/go/ai/agent/embed"
	"pkg.krewire.com/go/mcp/transport"
)

// RunMCP starts the MCP server over stdin/stdout.
func RunMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	personaFlag := fs.String("persona", cli.DefaultPersonaName, "Agent persona")
	workspaceFlag := fs.String("workspace", cli.DefaultWorkspaceDir, "Workspace directory")
	_ = fs.Parse(args)

	pers := cli.ParsePersona(*personaFlag)

	inst, err := embed.New(embed.Options{
		Workspace: *workspaceFlag,
		Persona:   &pers,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing agent for MCP: %v\n", err)
		os.Exit(1)
	}

	mcpServer := transport.NewMCPServer(inst.Agent(), os.Stdin, os.Stdout)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
	}()

	if err := mcpServer.Serve(ctx); err != nil && err != context.Canceled {
		fmt.Fprintf(os.Stderr, "MCP server exited: %v\n", err)
		os.Exit(1)
	}
}
