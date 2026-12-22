package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Without a registered transport, "serve" fails with a hint naming the
// package that provides it instead of silently doing nothing.
func TestTransportCommandUnregistered(t *testing.T) {
	if os.Getenv("CLI_TRANSPORT_CHILD") == "1" {
		RegisterTransportCommand("serve", nil)
		os.Exit(Run([]string{"serve"}))
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTransportCommandUnregistered$")
	cmd.Env = append(os.Environ(), "CLI_TRANSPORT_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("ai serve without a transport must exit non-zero; output: %s", out)
	}
	if !strings.Contains(string(out), "pkg.krewire.com/go/mcp/agentcli") {
		t.Fatalf("missing registration hint: %s", out)
	}
}

func TestTransportCommandDispatch(t *testing.T) {
	var got []string
	RegisterTransportCommand("mcp", func(args []string) { got = args })
	t.Cleanup(func() { RegisterTransportCommand("mcp", nil) })
	if code := Run([]string{"mcp", "-persona", "coding"}); code != 0 {
		t.Fatalf("Run = %d", code)
	}
	if strings.Join(got, " ") != "-persona coding" {
		t.Fatalf("args = %q", got)
	}
}
