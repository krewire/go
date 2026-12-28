package mcp_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/mcp"
)

func TestUnifiedMCP(t *testing.T) {
	quotas := mcp.DefaultTierQuotas()
	if len(quotas) == 0 {
		t.Fatal("expected default tier quotas")
	}
	p := &mcp.Principal{UserID: "u1"}
	ctx := mcp.WithPrincipal(context.Background(), p)
	got := mcp.PrincipalFromContext(ctx)
	if got == nil || got.UserID != "u1" {
		t.Fatalf("unexpected principal: %+v", got)
	}
}
