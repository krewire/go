package agentcli

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"pkg.krewire.com/go/ai/agent/cli"
)

// Importing the package registers both transport commands with the CLI. The
// subprocess runs `ai mcp` through cli.Run: it either serves (stdin closes at
// once, so the server exits cleanly) or, without AI provider credentials,
// fails inside this package's RunMCP; either way the command was dispatched
// here rather than reported as unregistered.
func TestRegistersTransportCommands(t *testing.T) {
	if os.Getenv("AGENTCLI_CHILD") == "1" {
		os.Exit(cli.Run([]string{"mcp", "-workspace", t.TempDir()}))
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRegistersTransportCommands$")
	cmd.Env = append(os.Environ(), "AGENTCLI_CHILD=1")
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "no transport registered") {
		t.Fatalf("mcp command not registered: %s", out)
	}
	if err != nil && !strings.Contains(string(out), "Error initializing agent for MCP") {
		t.Fatalf("ai mcp: %v\n%s", err, out)
	}
}
