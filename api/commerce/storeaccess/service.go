package storeaccess

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"

	"pkg.krewire.com/go/security/auth/authz"
)

// Event types. Every membership change and every support grant is audited.
const (
	EventFound         = "store.member.found"
	EventInvite        = "store.member.invite"
	EventAccept        = "store.member.accept"
	EventRoleChange    = "store.member.role_change"
	EventRemove        = "store.member.remove"
	EventLeave         = "store.member.leave"
	EventDelegate      = "store.agent.delegate"
	EventSupportOpen   = "store.support.open"
	EventSupportClose  = "store.support.close"
	EventSupportAccess = "store.support.access"
)

// Outcomes.
const (
	OutcomeSuccess = "success"
	OutcomeDenied  = "denied"
)

// Denial codes of Service operations (DeniedError.Code).
const (
	DenyUnauthenticated  = "unauthenticated"
	DenyInvalidRequest   = "invalid_request"
	DenyReasonRequired   = "reason_required"
	DenyCrossTenant      = "cross_tenant"
	DenyNotMember        = "not_member"
	DenyForbidden        = "forbidden"
	DenySelfChange       = "self_change"
	DenyExceedsAuthority = "exceeds_authority"
	DenyLastOwner        = "last_owner"
	DenyAlreadyMember    = "already_member"
	DenyNotInvited       = "not_invited"
	DenyInviteExpired    = "invite_expired"
	DenyAgentActor       = "agent_actor"
	DenyNotPlatform      = "not_platform"
	DenyInvalidTTL       = "invalid_ttl"
	DenyStoreExists      = "store_exists"
	DenyAuditUnavailable = "audit_unavailable"
)

// Event is one audit record. It carries identifiers and roles only: no
// credentials, tokens, customer or order data.
type Event struct {
	Contract     string    `json:"contract"`
	Type         string    `json:"type"`
	Outcome      string    `json:"outcome"`
	Denial       string    `json:"denial,omitempty"`
	ActorID      string    `json:"actor_id"`
	ActorKind    string    `json:"actor_kind"`
	ActorTenant  string    `json:"actor_tenant"`
	OnBehalfOf   string    `json:"on_behalf_of,omitempty"`
	Platform     bool      `json:"platform,omitempty"`
	StoreID      string    `json:"store_id"`
	TenantID     string    `json:"tenant_id"`
	TargetID     string    `json:"target_id,omitempty"`
	RoleBefore   Role      `json:"role_before,omitempty"`
	RoleAfter    Role      `json:"role_after,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
	SupportGrant string    `json:"support_grant,omitempty"`
	Resource     string    `json:"resource,omitempty"`
	ResourceID   string    `json:"resource_id,omitempty"`
	Action       string    `json:"action,omitempty"`
	CrossTenant  bool      `json:"cross_tenant,omitempty"`
	Time         time.Time `json:"time"`
}

func newEvent(typ string, p authz.Principal, s Store, now time.Time) Event {
	return Event{Contract: ContractVersion, Type: typ, ActorID: p.Subject, ActorKind: string(p.Kind),
		ActorTenant: p.TenantID, OnBehalfOf: p.OnBehalfOf(), Platform: p.Platform,
		StoreID: s.ID, TenantID: s.TenantID, Time: now}
}

func outcome(d authz.Decision) string {
	if d.Allowed() {
		return OutcomeSuccess
	}
	return OutcomeDenied
}

func denial(d authz.Decision) string {
	if d.Allowed() {
		return ""
	}
	return string(d.Reason)
}

// Service runs the membership lifecycle on top of a Guard. Every operation
// is authorized by the Guard against the actor's live membership, checked
// for escalation, audited before it is committed (an audit failure changes
// nothing) and applied atomically per store.
type Service struct {
	Guard   *Guard
	Members MembershipStore
	Support SupportStore
	// Audit is mandatory; denials are audited too.
	Audit func(context.Context, Event) error
	// InviteTTL bounds pending invitations (default 7 days).
	InviteTTL time.Duration
	// MaxAgentTTL bounds agent memberships (default 30 days).
	MaxAgentTTL time.Duration
	// MaxSupportTTL bounds support grants (default 4 hours).
	MaxSupportTTL time.Duration
}

// NewService wires a Guard and a Service over one store implementing both
// MembershipStore and SupportStore (support may be nil).
func NewService(members MembershipStore, support SupportStore, audit func(context.Context, Event) error) (*Service, error) {
	if audit == nil {
		return nil, errors.New("storeaccess: audit sink is required")
	}
	g, err := NewGuard(members, support)
	if err != nil {
		return nil, err
	}
	g.Audit = audit
	return &Service{Guard: g, Members: members, Support: support, Audit: audit}, nil
}

func (s *Service) now() time.Time { return s.Guard.now() }

func ttl(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

// deny audits a denial and returns it as a *DeniedError.
func (s *Service) deny(ctx context.Context, ev Event, code string) error {
	ev.Outcome, ev.Denial = OutcomeDenied, code
	if err := s.Audit(ctx, ev); err != nil {
		return &DeniedError{Code: DenyAuditUnavailable}
	}
	return &DeniedError{Code: code}
}

// commit audits a successful change inside the store's atomic mutation, so
// the change is persisted only when its audit record was written.
func (s *Service) commit(ctx context.Context, ev *Event, fn func([]Membership) ([]Membership, string)) error {
	var code string
	err := s.Members.Mutate(ctx, ev.StoreID, func(cur []Membership) ([]Membership, error) {
		next, c := fn(cur)
		if c != "" {
			code = c
			return nil, errDenied
		}
		ev.Outcome = OutcomeSuccess
		if err := s.Audit(ctx, *ev); err != nil {
			code = DenyAuditUnavailable
			return nil, errDenied
		}
		return next, nil
	})
	switch {
	case code == DenyAuditUnavailable:
		return &DeniedError{Code: code}
	case code != "":
		return s.deny(ctx, *ev, code)
	}
	return err
}

var errDenied = errors.New("storeaccess: denied")

func validReason(r string, required bool) bool {
	if len(r) > 500 || strings.ContainsFunc(r, unicode.IsControl) {
		return false
	}
	return !required || strings.TrimSpace(r) != ""
}

func find(list []Membership, userID string) int {
	for i, m := range list {
		if m.UserID == userID {
			return i
		}
	}
	return -1
}

// holds re-checks, inside the atomic mutation, that the actor still is an
// active human member with role (closing the check-then-act window).
func holds(list []Membership, userID string, role Role) bool {
	i := find(list, userID)
	return i >= 0 && list[i].Kind == MemberUser && list[i].Status == StatusActive && list[i].Role == role
}

func activeOwners(list []Membership) int {
	n := 0
	for _, m := range list {
		if m.Kind == MemberUser && m.Role == RoleOwner && m.Status == StatusActive {
			n++
		}
	}
	return n
}

// human validates a human actor acting on store; "" means pass.
func human(actor authz.Principal, store Store) string {
	switch {
	case !actor.Authenticated():
		return DenyUnauthenticated
	case actor.Kind == authz.KindAgent || actor.Delegation != nil:
		return DenyAgentActor
	case actor.Kind != authz.KindUser || !store.valid():
		return DenyInvalidRequest
	}
	return ""
}

// staffCheck authorizes action on staff in store and returns the actor's
// live role.
func (s *Service) staffCheck(ctx context.Context, actor authz.Principal, store Store, action, target string) (Role, string) {
	d := s.Guard.Decide(ctx, actor, action, Target{Store: store, Type: ResStaff, ID: target})
	switch {
	case d.Allowed() && d.Access == AccessMember:
		return d.Role, ""
	case d.NotFound:
		return "", DenyNotMember
	}
	return "", DenyForbidden
}

// Found creates a store's first membership: actor becomes its owner. The
// product decides who may create stores in a tenant; Found only refuses
// stores that already have members and actors from another tenant.
func (s *Service) Found(ctx context.Context, actor authz.Principal, store Store) (Membership, error) {
	now := s.now()
	ev := newEvent(EventFound, actor, store, now)
	ev.TargetID, ev.RoleAfter = actor.Subject, RoleOwner
	if c := human(actor, store); c != "" {
		return Membership{}, s.deny(ctx, ev, c)
	}
	if actor.TenantID != store.TenantID {
		return Membership{}, s.deny(ctx, ev, DenyCrossTenant)
	}
	m := Membership{StoreID: store.ID, TenantID: store.TenantID, UserID: actor.Subject, Kind: MemberUser,
		Role: RoleOwner, Status: StatusActive, InvitedBy: actor.Subject, CreatedAt: now, UpdatedAt: now}
	return m, s.commit(ctx, &ev, func(cur []Membership) ([]Membership, string) {
		if len(cur) > 0 {
			return nil, DenyStoreExists
		}
		return []Membership{m}, ""
	})
}

// Invite records a pending invitation of userID (an Auth account of the
// store's tenant) with role. The actor needs staff:create and must cover
// role. Delivery of the invitation (mail, link) is the product's concern.
func (s *Service) Invite(ctx context.Context, actor authz.Principal, store Store, userID, userTenant string, role Role) (Membership, error) {
	now := s.now()
	ev := newEvent(EventInvite, actor, store, now)
	ev.TargetID, ev.RoleAfter = userID, role
	if c := human(actor, store); c != "" {
		return Membership{}, s.deny(ctx, ev, c)
	}
	if userID == "" || !role.Valid() {
		return Membership{}, s.deny(ctx, ev, DenyInvalidRequest)
	}
	if userTenant != store.TenantID {
		return Membership{}, s.deny(ctx, ev, DenyCrossTenant)
	}
	if userID == actor.Subject {
		return Membership{}, s.deny(ctx, ev, DenySelfChange)
	}
	have, c := s.staffCheck(ctx, actor, store, ActCreate, userID)
	if c != "" {
		return Membership{}, s.deny(ctx, ev, c)
	}
	if !have.Covers(role) {
		return Membership{}, s.deny(ctx, ev, DenyExceedsAuthority)
	}
	m := Membership{StoreID: store.ID, TenantID: store.TenantID, UserID: userID, Kind: MemberUser, Role: role,
		Status: StatusInvited, InvitedBy: actor.Subject, ExpiresAt: now.Add(ttl(s.InviteTTL, 7*24*time.Hour)),
		CreatedAt: now, UpdatedAt: now}
	ev.ExpiresAt = m.ExpiresAt
	return m, s.commit(ctx, &ev, func(cur []Membership) ([]Membership, string) {
		if !holds(cur, actor.Subject, have) {
			return nil, DenyForbidden
		}
		if i := find(cur, userID); i >= 0 {
			if cur[i].Status == StatusActive || now.Before(cur[i].ExpiresAt) {
				return nil, DenyAlreadyMember
			}
			cur = append(cur[:i], cur[i+1:]...) // replace an expired invitation
		}
		return append(cur, m), ""
	})
}

// Accept activates the invitation of the calling user.
func (s *Service) Accept(ctx context.Context, actor authz.Principal, store Store) (Membership, error) {
	now := s.now()
	ev := newEvent(EventAccept, actor, store, now)
	ev.TargetID = actor.Subject
	if c := human(actor, store); c != "" {
		return Membership{}, s.deny(ctx, ev, c)
	}
	if actor.TenantID != store.TenantID {
		return Membership{}, s.deny(ctx, ev, DenyCrossTenant)
	}
	var out Membership
	err := s.commit(ctx, &ev, func(cur []Membership) ([]Membership, string) {
		i := find(cur, actor.Subject)
		switch {
		case i < 0 || cur[i].Status != StatusInvited || cur[i].Kind != MemberUser:
			return nil, DenyNotInvited
		case !now.Before(cur[i].ExpiresAt):
			return nil, DenyInviteExpired
		}
		cur[i].Status, cur[i].ExpiresAt, cur[i].UpdatedAt = StatusActive, time.Time{}, now
		out = cur[i]
		ev.RoleAfter = out.Role
		return cur, ""
	})
	return out, err
}

// ChangeRole sets target's role. The actor needs staff:update and must
// cover both the target's current role and the new one, so only owners
// promote to or demote from owner. The last active owner is never demoted.
func (s *Service) ChangeRole(ctx context.Context, actor authz.Principal, store Store, targetID string, role Role, reason string) (Membership, error) {
	now := s.now()
	ev := newEvent(EventRoleChange, actor, store, now)
	ev.TargetID, ev.RoleAfter, ev.Reason = targetID, role, reason
	if c := human(actor, store); c != "" {
		return Membership{}, s.deny(ctx, ev, c)
	}
	if targetID == "" || !role.Valid() || !validReason(reason, false) {
		return Membership{}, s.deny(ctx, ev, DenyInvalidRequest)
	}
	if targetID == actor.Subject {
		return Membership{}, s.deny(ctx, ev, DenySelfChange)
	}
	have, c := s.staffCheck(ctx, actor, store, ActUpdate, targetID)
	if c != "" {
		return Membership{}, s.deny(ctx, ev, c)
	}
	var out Membership
	err := s.commit(ctx, &ev, func(cur []Membership) ([]Membership, string) {
		i := find(cur, targetID)
		if i < 0 {
			return nil, DenyNotMember
		}
		ev.RoleBefore = cur[i].Role
		if !holds(cur, actor.Subject, have) {
			return nil, DenyForbidden
		}
		if !have.Covers(cur[i].Role) || !have.Covers(role) ||
			(cur[i].Kind == MemberAgent && !s.agentFits(cur, cur[i].DelegatedBy, role)) {
			return nil, DenyExceedsAuthority
		}
		cur[i].Role, cur[i].UpdatedAt = role, now
		if activeOwners(cur) == 0 {
			return nil, DenyLastOwner
		}
		out = cur[i]
		return cur, ""
	})
	return out, err
}

// Remove deletes target's membership (human or agent). The actor needs
// staff:delete and must cover the target's role, or be the human who
// delegated to the target agent. Removing a human also removes the agents
// it delegated to. The last active owner is never removed.
func (s *Service) Remove(ctx context.Context, actor authz.Principal, store Store, targetID, reason string) error {
	now := s.now()
	ev := newEvent(EventRemove, actor, store, now)
	ev.TargetID, ev.Reason = targetID, reason
	if c := human(actor, store); c != "" {
		return s.deny(ctx, ev, c)
	}
	if targetID == "" || !validReason(reason, false) {
		return s.deny(ctx, ev, DenyInvalidRequest)
	}
	if targetID == actor.Subject {
		return s.deny(ctx, ev, DenySelfChange)
	}
	have, c := s.staffCheck(ctx, actor, store, ActDelete, targetID)
	ownAgent := false
	if c == DenyForbidden {
		// a member may always revoke the agents it delegated to
		if m, err := s.Members.Get(ctx, store.ID, targetID); err == nil && m.Kind == MemberAgent && m.DelegatedBy == actor.Subject {
			if mine, err := s.Members.Get(ctx, store.ID, actor.Subject); err == nil && mine.Status == StatusActive {
				c, ownAgent = "", true
			}
		}
	}
	if c != "" {
		return s.deny(ctx, ev, c)
	}
	return s.commit(ctx, &ev, func(cur []Membership) ([]Membership, string) {
		i := find(cur, targetID)
		if i < 0 {
			return nil, DenyNotMember
		}
		ev.RoleBefore = cur[i].Role
		if !ownAgent && (!holds(cur, actor.Subject, have) || !have.Covers(cur[i].Role)) {
			return nil, DenyExceedsAuthority
		}
		next := cur[:0:0]
		for _, m := range cur {
			if m.UserID != targetID && !(m.Kind == MemberAgent && m.DelegatedBy == targetID) {
				next = append(next, m)
			}
		}
		if activeOwners(cur) > 0 && activeOwners(next) == 0 {
			return nil, DenyLastOwner
		}
		return next, ""
	})
}

// Leave removes the caller's own membership (and its agents). The last
// active owner cannot leave.
func (s *Service) Leave(ctx context.Context, actor authz.Principal, store Store) error {
	ev := newEvent(EventLeave, actor, store, s.now())
	ev.TargetID = actor.Subject
	if c := human(actor, store); c != "" {
		return s.deny(ctx, ev, c)
	}
	return s.commit(ctx, &ev, func(cur []Membership) ([]Membership, string) {
		i := find(cur, actor.Subject)
		if i < 0 {
			return nil, DenyNotMember
		}
		ev.RoleBefore = cur[i].Role
		next := cur[:0:0]
		for _, m := range cur {
			if m.UserID != actor.Subject && !(m.Kind == MemberAgent && m.DelegatedBy == actor.Subject) {
				next = append(next, m)
			}
		}
		if activeOwners(cur) > 0 && activeOwners(next) == 0 {
			return nil, DenyLastOwner
		}
		return next, ""
	})
}

// agentFits reports whether an agent with role may act for delegator:
// the delegator is an active human member whose role covers role.
func (s *Service) agentFits(cur []Membership, delegator string, role Role) bool {
	i := find(cur, delegator)
	return i >= 0 && role != RoleOwner && cur[i].Kind == MemberUser && cur[i].Status == StatusActive &&
		cur[i].Role.Covers(role)
}

// Delegate gives agentID a store role acting for the calling member, for
// at most MaxAgentTTL. The role must be covered by the actor's own role and
// is never owner; at runtime the actor's live role stays the ceiling, so
// demoting or removing the actor narrows or revokes the agent at once.
func (s *Service) Delegate(ctx context.Context, actor authz.Principal, store Store, agentID string, role Role, ttlWanted time.Duration, reason string) (Membership, error) {
	now := s.now()
	ev := newEvent(EventDelegate, actor, store, now)
	ev.TargetID, ev.RoleAfter, ev.Reason = agentID, role, reason
	if c := human(actor, store); c != "" {
		return Membership{}, s.deny(ctx, ev, c)
	}
	if agentID == "" || agentID == actor.Subject || !role.Valid() || !validReason(reason, false) {
		return Membership{}, s.deny(ctx, ev, DenyInvalidRequest)
	}
	if actor.TenantID != store.TenantID {
		return Membership{}, s.deny(ctx, ev, DenyCrossTenant)
	}
	if ttlWanted <= 0 || ttlWanted > ttl(s.MaxAgentTTL, 30*24*time.Hour) {
		return Membership{}, s.deny(ctx, ev, DenyInvalidTTL)
	}
	m := Membership{StoreID: store.ID, TenantID: store.TenantID, UserID: agentID, Kind: MemberAgent, Role: role,
		Status: StatusActive, InvitedBy: actor.Subject, DelegatedBy: actor.Subject, ExpiresAt: now.Add(ttlWanted),
		CreatedAt: now, UpdatedAt: now}
	ev.ExpiresAt = m.ExpiresAt
	return m, s.commit(ctx, &ev, func(cur []Membership) ([]Membership, string) {
		if find(cur, actor.Subject) < 0 {
			return nil, DenyNotMember
		}
		if !s.agentFits(cur, actor.Subject, role) {
			return nil, DenyExceedsAuthority
		}
		if i := find(cur, agentID); i >= 0 {
			if cur[i].Kind != MemberAgent || cur[i].DelegatedBy != actor.Subject {
				return nil, DenyAlreadyMember
			}
			cur = append(cur[:i], cur[i+1:]...) // re-delegation replaces the actor's own agent
		}
		return append(cur, m), ""
	})
}

// OpenSupport issues a break-glass SupportGrant to a platform operator
// (authz.Principal.Platform, mapped from the platform_roles claim only):
// read-only, for at most MaxSupportTTL, with a mandatory reason, audited.
func (s *Service) OpenSupport(ctx context.Context, operator authz.Principal, store Store, reason string, ttlWanted time.Duration) (SupportGrant, error) {
	now := s.now()
	ev := newEvent(EventSupportOpen, operator, store, now)
	ev.TargetID, ev.Reason, ev.RoleAfter = operator.Subject, reason, RoleSupport
	ev.CrossTenant = operator.TenantID != store.TenantID
	if c := human(operator, store); c != "" {
		return SupportGrant{}, s.deny(ctx, ev, c)
	}
	switch {
	case s.Support == nil:
		return SupportGrant{}, s.deny(ctx, ev, DenyInvalidRequest)
	case !operator.Platform:
		return SupportGrant{}, s.deny(ctx, ev, DenyNotPlatform)
	case !validReason(reason, true):
		return SupportGrant{}, s.deny(ctx, ev, DenyReasonRequired)
	case ttlWanted <= 0 || ttlWanted > ttl(s.MaxSupportTTL, 4*time.Hour):
		return SupportGrant{}, s.deny(ctx, ev, DenyInvalidTTL)
	}
	g := SupportGrant{ID: newID(), OperatorID: operator.Subject, StoreID: store.ID, TenantID: store.TenantID,
		Reason: reason, IssuedAt: now, ExpiresAt: now.Add(ttlWanted)}
	ev.SupportGrant, ev.ExpiresAt, ev.Outcome = g.ID, g.ExpiresAt, OutcomeSuccess
	if err := s.Audit(ctx, ev); err != nil {
		return SupportGrant{}, &DeniedError{Code: DenyAuditUnavailable}
	}
	return g, s.Support.PutSupport(ctx, g)
}

// CloseSupport revokes a support grant before it expires. Only the
// operator that opened it, or another platform operator, may close it.
func (s *Service) CloseSupport(ctx context.Context, operator authz.Principal, store Store, grantID, reason string) error {
	now := s.now()
	ev := newEvent(EventSupportClose, operator, store, now)
	ev.SupportGrant, ev.Reason = grantID, reason
	if c := human(operator, store); c != "" {
		return s.deny(ctx, ev, c)
	}
	if s.Support == nil || grantID == "" || !validReason(reason, false) {
		return s.deny(ctx, ev, DenyInvalidRequest)
	}
	if !operator.Platform {
		return s.deny(ctx, ev, DenyNotPlatform)
	}
	ev.Outcome = OutcomeSuccess
	if err := s.Audit(ctx, ev); err != nil {
		return &DeniedError{Code: DenyAuditUnavailable}
	}
	_, err := s.Support.RevokeSupport(ctx, grantID, now)
	return err
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "sup_" + hex.EncodeToString(b[:])
}
