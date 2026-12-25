package mcpclient

import (
	"context"
	"errors"
	"slices"

	"pkg.krewire.com/go/internal/devtools/toolchain/contract"
	"pkg.krewire.com/go/security/http"
)

// SignedApprover returns an Approver backed by the toolchain approval
// contract: a call is approved only when records() holds an HMAC-signed
// contract.ApprovalRecord (create one with policy.Sign) whose scope equals
// the call's ApprovalScope, which has not expired, and whose approver is in
// approvers (empty = any). The scope binds the server, tool, and exact
// arguments, so an approval cannot be replayed for different input.
func SignedApprover(secret string, approvers []string, records func() []contract.ApprovalRecord) Approver {
	return func(_ context.Context, req ApprovalRequest) error {
		if secret == "" {
			return errors.New("no approval secret configured")
		}
		for _, r := range records() {
			if r.Scope != req.Scope || (len(approvers) > 0 && !slices.Contains(approvers, r.ApproverID)) {
				continue
			}
			sig := sec.ApprovalSignal{ApproverID: r.ApproverID, ApprovedAt: r.ApprovedAt, Token: r.Token,
				Scope: r.Scope, ValidUntil: r.ValidUntil}
			if sig.VerifyToken(secret) {
				return nil
			}
		}
		return errors.New("no verified approval for scope " + req.Scope)
	}
}
