// Package agentcli plugs the agent transports of this module into the AI
// agent CLI (pkg.krewire.com/go/ai/agent/cli): "serve"/"daemon" hosts the
// agent over HTTP and Server-Sent Events, and "mcp" serves the Model Context
// Protocol over stdin/stdout.
//
// The transports build on the agent, so the CLI cannot import them without a
// module cycle. A program that runs the CLI imports this package for its side
// effects:
//
//	import (
//		"pkg.krewire.com/go/ai/agent/cli"
//		_ "pkg.krewire.com/go/mcp/agentcli"
//	)
//
//	func main() { os.Exit(cli.Run(os.Args[1:])) }
package agentcli

import "pkg.krewire.com/go/ai/agent/cli"

func init() {
	cli.RegisterTransportCommand("serve", RunServe)
	cli.RegisterTransportCommand("mcp", RunMCP)
}
