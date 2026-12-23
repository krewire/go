package conformance_test

import (
	"os/exec"
	"testing"
)

func TestAgent_PureGoBuild(t *testing.T) {
	cmd := exec.Command("go", "build",
		"./ai/agent/...",
		"./ai/boost/...",
		"./ai/conformance/...",
		"./ai/core/...",
		"./ai/memory/...",
		"./ai/persona/...",
		"./ai/providers/...",
		"./ai/sdlc/...",
		"./ai/tools/...",
		"./mcp/transport/...",
	)
	cmd.Dir = "../.."
	cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Go-first build failed: %v\nOutput: %s", err, string(out))
	}
}
