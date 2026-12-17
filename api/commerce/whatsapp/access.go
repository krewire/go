package whatsapp

import "context"

// Action is an inbox action checked by Access.
type Action string

const (
	ActList   Action = "list"
	ActRead   Action = "read"
	ActUpdate Action = "update"
)

// Staff is the caller of an inbox operation: a human staff member or an AI
// agent acting for one. Build it from the verified principal, never from
// request input: Agent decides whether a human must send.
type Staff struct {
	ID    string `json:"id"`
	Agent bool   `json:"agent,omitempty"`
}

// Access authorizes staff for action on the conversations of one store. It
// returns nil when allowed. It is the seam for a store-role guard: with
// commerce/storeaccess, call Guard.Check with the staff principal, the
// action, a Target of the store and resource type storeaccess.ResCustomers
// (where the cs role holds list, read and update) and storeaccess.InStore
// with the store ID from the route.
type Access interface {
	Authorize(ctx context.Context, staff Staff, action Action, storeID string) error
}

// AccessFunc adapts a function to Access.
type AccessFunc func(ctx context.Context, staff Staff, action Action, storeID string) error

// Authorize implements Access.
func (f AccessFunc) Authorize(ctx context.Context, staff Staff, action Action, storeID string) error {
	return f(ctx, staff, action, storeID)
}
