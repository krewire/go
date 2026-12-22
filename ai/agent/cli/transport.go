package cli

import (
	"fmt"
	"os"
	"sync"
)

// TransportCommand runs a CLI subcommand that hosts the agent over a network
// or stdio transport ("serve" and "mcp").
type TransportCommand func(args []string)

var (
	transportMu       sync.RWMutex
	transportCommands = map[string]TransportCommand{}
)

// RegisterTransportCommand installs the implementation of a transport-backed
// subcommand. Only "serve" (alias "daemon") and "mcp" are dispatched.
//
// The transports live in the mcp module, which builds on the agent; the CLI
// therefore does not import them. Importing pkg.krewire.com/go/mcp/agentcli
// for its side effects registers both commands:
//
//	import _ "pkg.krewire.com/go/mcp/agentcli"
func RegisterTransportCommand(name string, fn TransportCommand) {
	transportMu.Lock()
	defer transportMu.Unlock()
	if fn == nil {
		delete(transportCommands, name)
		return
	}
	transportCommands[name] = fn
}

// RunServe starts the HTTP/SSE daemon server registered by
// pkg.krewire.com/go/mcp/agentcli.
func RunServe(args []string) { runTransport("serve", args) }

// RunMCP starts the MCP server over stdin/stdout registered by
// pkg.krewire.com/go/mcp/agentcli.
func RunMCP(args []string) { runTransport("mcp", args) }

func runTransport(name string, args []string) {
	transportMu.RLock()
	fn := transportCommands[name]
	transportMu.RUnlock()
	if fn == nil {
		fmt.Fprintf(os.Stderr, "ai %s: no transport registered; import _ \"pkg.krewire.com/go/mcp/agentcli\" in the program's main package\n", name)
		os.Exit(1)
	}
	fn(args)
}
