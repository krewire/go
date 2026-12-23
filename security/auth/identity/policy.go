package identity

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// ErrImmutablePrincipal is returned when a model policy blocks mutation or
// deletion of a protected superadmin account.
var ErrImmutablePrincipal = errors.New("identity: immutable superadmin account cannot be modified or deleted")

// ErrMultipleSuperadmins is returned when an operation attempts to assign
// superadmin privileges to an account other than the single designated superadmin.
var ErrMultipleSuperadmins = errors.New("identity: only one superadmin account is permitted in the system")

// UserMutationOp identifies the mutation operation evaluated by a UserPolicy.
type UserMutationOp string

const (
	OpCreate         UserMutationOp = "create"
	OpUpdate         UserMutationOp = "update"
	OpUpdatePassword UserMutationOp = "update_password"
	OpSetMFA         UserMutationOp = "set_mfa"
	OpSetBackupCodes UserMutationOp = "set_backup_codes"
	OpDelete         UserMutationOp = "delete"
)

// UserPolicy enforces invariants before user identity mutations are persisted.
type UserPolicy interface {
	BeforeMutation(ctx context.Context, op UserMutationOp, existing *User, next *User) error
}

// ImmutableSuperadminPolicy prevents deletion, suspension, role demotion,
// email/tenant reassignment, or credential/MFA tampering on the configured
// bootstrap superadmin (or any superadmin account).
type ImmutableSuperadminPolicy struct {
	ProtectedEmail string
}

// NewImmutableSuperadminPolicy creates a policy protecting the given bootstrap
// email (if non-empty) and all accounts holding the "superadmin" role.
func NewImmutableSuperadminPolicy(protectedEmail string) *ImmutableSuperadminPolicy {
	return &ImmutableSuperadminPolicy{
		ProtectedEmail: strings.ToLower(strings.TrimSpace(protectedEmail)),
	}
}

func (p *ImmutableSuperadminPolicy) isProtected(u *User) bool {
	if u == nil {
		return false
	}
	if u.IsSuperAdmin {
		return true
	}
	if p.ProtectedEmail != "" && strings.EqualFold(strings.TrimSpace(u.Email), p.ProtectedEmail) {
		return true
	}
	return slices.Contains(u.Roles, "superadmin")
}

func (p *ImmutableSuperadminPolicy) grantsSuperAdmin(u *User) bool {
	if u == nil {
		return false
	}
	return u.IsSuperAdmin || slices.Contains(u.Roles, "superadmin")
}

// BeforeMutation evaluates whether the requested user mutation is allowed.
func (p *ImmutableSuperadminPolicy) BeforeMutation(_ context.Context, op UserMutationOp, existing *User, next *User) error {
	if op == OpCreate {
		if p.ProtectedEmail != "" && p.grantsSuperAdmin(next) && !strings.EqualFold(strings.TrimSpace(next.Email), p.ProtectedEmail) {
			return ErrMultipleSuperadmins
		}
		return nil
	}
	if !p.isProtected(existing) {
		if op == OpUpdate && p.ProtectedEmail != "" && p.grantsSuperAdmin(next) && !strings.EqualFold(strings.TrimSpace(next.Email), p.ProtectedEmail) {
			return ErrMultipleSuperadmins
		}
		return nil
	}

	switch op {
	case OpDelete, OpUpdatePassword, OpSetMFA, OpSetBackupCodes:
		return ErrImmutablePrincipal
	case OpUpdate:
		if next == nil {
			return ErrImmutablePrincipal
		}
		if !strings.EqualFold(strings.TrimSpace(next.Email), strings.TrimSpace(existing.Email)) {
			return ErrImmutablePrincipal
		}
		if next.TenantID != existing.TenantID {
			return ErrImmutablePrincipal
		}
		if next.Status != "" && next.Status != "active" {
			return ErrImmutablePrincipal
		}
		if !next.IsSuperAdmin && !slices.Contains(next.Roles, "superadmin") {
			return ErrImmutablePrincipal
		}
		return nil
	default:
		return ErrImmutablePrincipal
	}
}

// PolicyEnforcedUserStore wraps a UserStore and enforces registered UserPolicies
// before any mutating persistence call.
type PolicyEnforcedUserStore struct {
	inner    UserStore
	policies []UserPolicy
}

var (
	_ UserStore       = (*PolicyEnforcedUserStore)(nil)
	_ BackupCodeStore = (*PolicyEnforcedUserStore)(nil)
	_ TOTPReplayStore = (*PolicyEnforcedUserStore)(nil)
)

// NewPolicyEnforcedUserStore returns a UserStore decorator enforcing policies.
func NewPolicyEnforcedUserStore(inner UserStore, policies ...UserPolicy) *PolicyEnforcedUserStore {
	return &PolicyEnforcedUserStore{
		inner:    inner,
		policies: policies,
	}
}

func (s *PolicyEnforcedUserStore) evaluate(ctx context.Context, op UserMutationOp, existing, next *User) error {
	for _, pol := range s.policies {
		if pol == nil {
			continue
		}
		if err := pol.BeforeMutation(ctx, op, existing, next); err != nil {
			return err
		}
	}
	return nil
}

func (s *PolicyEnforcedUserStore) CreateUser(ctx context.Context, user *User) error {
	if err := s.evaluate(ctx, OpCreate, nil, user); err != nil {
		return err
	}
	return s.inner.CreateUser(ctx, user)
}

func (s *PolicyEnforcedUserStore) GetUserByID(ctx context.Context, id string) (*User, error) {
	return s.inner.GetUserByID(ctx, id)
}

func (s *PolicyEnforcedUserStore) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	return s.inner.GetUserByEmail(ctx, email)
}

func (s *PolicyEnforcedUserStore) UpdateUser(ctx context.Context, user *User) error {
	if user == nil {
		return ErrUserNotFound
	}
	existing, err := s.inner.GetUserByID(ctx, user.ID)
	if err != nil {
		return err
	}
	if err := s.evaluate(ctx, OpUpdate, existing, user); err != nil {
		return err
	}
	return s.inner.UpdateUser(ctx, user)
}

func (s *PolicyEnforcedUserStore) UpdatePassword(ctx context.Context, userID, newPasswordHash string) error {
	existing, err := s.inner.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if err := s.evaluate(ctx, OpUpdatePassword, existing, nil); err != nil {
		return err
	}
	return s.inner.UpdatePassword(ctx, userID, newPasswordHash)
}

func (s *PolicyEnforcedUserStore) SetMFA(ctx context.Context, userID string, enabled bool, secret string) error {
	existing, err := s.inner.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if err := s.evaluate(ctx, OpSetMFA, existing, nil); err != nil {
		return err
	}
	return s.inner.SetMFA(ctx, userID, enabled, secret)
}

func (s *PolicyEnforcedUserStore) ListUsers(ctx context.Context, tenantID string, limit, offset int) ([]*User, error) {
	return s.inner.ListUsers(ctx, tenantID, limit, offset)
}

func (s *PolicyEnforcedUserStore) DeleteUser(ctx context.Context, id string) error {
	existing, err := s.inner.GetUserByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.evaluate(ctx, OpDelete, existing, nil); err != nil {
		return err
	}
	return s.inner.DeleteUser(ctx, id)
}

func (s *PolicyEnforcedUserStore) CountUsers(ctx context.Context, tenantID string) (int, error) {
	return s.inner.CountUsers(ctx, tenantID)
}

func (s *PolicyEnforcedUserStore) SetBackupCodes(ctx context.Context, userID string, hashes []string) error {
	existing, err := s.inner.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if err := s.evaluate(ctx, OpSetBackupCodes, existing, nil); err != nil {
		return err
	}
	bcs, ok := s.inner.(BackupCodeStore)
	if !ok {
		return errors.New("identity: underlying store does not support BackupCodeStore")
	}
	return bcs.SetBackupCodes(ctx, userID, hashes)
}

func (s *PolicyEnforcedUserStore) ConsumeBackupCode(ctx context.Context, userID, code string) (bool, error) {
	bcs, ok := s.inner.(BackupCodeStore)
	if !ok {
		return false, errors.New("identity: underlying store does not support BackupCodeStore")
	}
	return bcs.ConsumeBackupCode(ctx, userID, code)
}

func (s *PolicyEnforcedUserStore) ConsumeTOTPStep(ctx context.Context, userID string, step uint64) (bool, error) {
	trs, ok := s.inner.(TOTPReplayStore)
	if !ok {
		return false, errors.New("identity: underlying store does not support TOTPReplayStore")
	}
	return trs.ConsumeTOTPStep(ctx, userID, step)
}
