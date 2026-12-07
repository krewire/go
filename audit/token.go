package audit

import (
	"context"

	"github.com/krewire/services/auth/identity"
)

// TokenResource is the audit resource name used for personal access token events.
const TokenResource = "tokens"

// TokenEventHook adapts a Ledger to the identity personal access token lifecycle
// hook so token issuance, revocation, and rejected authentication are recorded
// in the same tamper-evident trail as every other security event.
func TokenEventHook(ledger Ledger) identity.TokenEventHook {
	return func(ctx context.Context, event identity.TokenEvent) {
		if ledger == nil {
			return
		}

		metadata := map[string]interface{}{}
		if event.Prefix != "" {
			metadata["prefix"] = event.Prefix
		}
		if event.Detail != "" {
			metadata["detail"] = event.Detail
		}
		if len(metadata) == 0 {
			metadata = nil
		}

		_ = ledger.Record(ctx, &Event{
			Timestamp: event.Timestamp,
			ActorID:   event.UserID,
			TenantID:  event.TenantID,
			Action:    event.Action,
			Resource:  TokenResource,
			TargetID:  event.TokenID,
			Status:    event.Status,
			Source:    TokenResource,
			Metadata:  metadata,
		})
	}
}
