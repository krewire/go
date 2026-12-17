package authz

import "time"

// Kind classifies who is acting.
type Kind string

const (
	// KindUser is a human account verified by Krewire Auth.
	KindUser Kind = "user"
	// KindService is a first-party workload acting on its own authority.
	KindService Kind = "service"
	// KindAgent is an autonomous agent; it must act under a Delegation.
	KindAgent Kind = "agent"
)

func (k Kind) valid() bool { return k == KindUser || k == KindService || k == KindAgent }

// Principal is the verified caller. Build it with a Mapper from a verified
// auth.Identity, or construct it in trusted server code (background jobs,
// agent runs); never from request parameters, headers or bodies.
type Principal struct {
	// Subject is the stable identifier of the actor; empty means anonymous.
	Subject string `json:"subject"`
	// Kind is the actor class; an unknown kind is denied.
	Kind Kind `json:"kind"`
	// TenantID is the verified tenant binding; empty is denied.
	TenantID string `json:"tenant_id"`
	// Roles are the verified role claims.
	Roles []string `json:"roles,omitempty"`
	// Permissions are the effective grants (Auth grants plus the product's
	// role catalog, as expanded by Mapper).
	Permissions []Permission `json:"permissions,omitempty"`
	// Platform marks trusted platform-operator authority. It only enables
	// allow rules marked CrossTenant; it is never inferred from Roles by
	// the evaluator and never survives delegation.
	Platform bool `json:"platform,omitempty"`
	// Delegation, when set, means Subject acts on behalf of another
	// principal within a bounded scope.
	Delegation *Delegation `json:"delegation,omitempty"`
	// Method records how the principal was authenticated (for audit only).
	Method string `json:"method,omitempty"`
}

// Authenticated reports whether p names an actor.
func (p Principal) Authenticated() bool { return p.Subject != "" }

// OnBehalfOf returns the subject whose ownership and assignments apply: the
// delegator under delegation, otherwise the principal itself.
func (p Principal) OnBehalfOf() string {
	if p.Delegation != nil {
		return p.Delegation.Delegator
	}
	return p.Subject
}

// HasRole reports whether p carries role.
func (p Principal) HasRole(role string) bool {
	for _, r := range p.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// Delegation bounds an actor (typically an agent) acting for a delegator.
// The request must fall inside Scope and before ExpiresAt; delegation
// never carries platform authority.
type Delegation struct {
	// Delegator is the subject on whose behalf the actor operates.
	Delegator string `json:"delegator"`
	// Scope is the permission ceiling; an empty scope grants nothing.
	Scope []Permission `json:"scope"`
	// ExpiresAt is mandatory; a zero value is treated as already expired.
	ExpiresAt time.Time `json:"expires_at"`
}

// Resource is the target, described by facts the product resolved
// server-side (from its own store), never taken from the request alone.
type Resource struct {
	// Type is a resource type declared by the policy.
	Type string `json:"type"`
	// ID identifies the instance; empty addresses the collection (create,
	// list) within TenantID.
	ID string `json:"id,omitempty"`
	// TenantID is the owning tenant; empty is denied as incomplete.
	TenantID string `json:"tenant_id"`
	// OwnerID is the owning subject, when the resource has one.
	OwnerID string `json:"-"`
	// Assignees are subjects explicitly assigned to the resource.
	Assignees []string `json:"-"`
	// Attributes are further product facts read by conditions. They are
	// never copied into decisions or audit records.
	Attributes map[string]string `json:"-"`
}

// Request is one authorization question.
type Request struct {
	Principal Principal
	Action    string
	Resource  Resource
	// ScopeTenant is the tenant the caller claims to operate in (for
	// example a route segment). It can only narrow: when set it must equal
	// Resource.TenantID, otherwise the request is denied.
	ScopeTenant string
	// Time is the evaluation instant used for delegation expiry. The
	// evaluator never reads the clock, keeping decisions deterministic.
	Time time.Time
}
