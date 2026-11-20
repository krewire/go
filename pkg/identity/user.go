package identity

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

var _ BackupCodeStore = (*MemoryUserStore)(nil)
var _ TOTPReplayStore = (*MemoryUserStore)(nil)

var (
	ErrUserNotFound      = errors.New("identity: user not found")
	ErrUserAlreadyExists = errors.New("identity: user with this email already exists")
	ErrInvalidPassword   = errors.New("identity: invalid password")
	ErrAccountSuspended  = errors.New("identity: account is suspended")
)

// UserStore defines the repository interface for user identity management.
type UserStore interface {
	CreateUser(ctx context.Context, user *User) error
	GetUserByID(ctx context.Context, id string) (*User, error)
	GetUserByEmail(ctx context.Context, email string) (*User, error)
	UpdateUser(ctx context.Context, user *User) error
	UpdatePassword(ctx context.Context, userID, newPasswordHash string) error
	SetMFA(ctx context.Context, userID string, enabled bool, secret string) error
	ListUsers(ctx context.Context, tenantID string, limit, offset int) ([]*User, error)
	DeleteUser(ctx context.Context, id string) error
	CountUsers(ctx context.Context, tenantID string) (int, error)
}

// BackupCodeStore persists MFA recovery codes as HashBackupCode digests.
// MemoryUserStore and SQLUserStore implement it; webauth uses it when the
// configured UserStore does.
type BackupCodeStore interface {
	// SetBackupCodes replaces all of a user's recovery code hashes.
	SetBackupCodes(ctx context.Context, userID string, hashes []string) error
	// ConsumeBackupCode reports whether code is one of the user's unused
	// recovery codes and, if so, removes it so it cannot be used again.
	ConsumeBackupCode(ctx context.Context, userID, code string) (bool, error)
}

// TOTPReplayStore persists consumed TOTP time steps to prevent replay attacks.
// MemoryUserStore and SQLUserStore implement it; webauth uses it when the
// configured UserStore does.
type TOTPReplayStore interface {
	// ConsumeTOTPStep atomically attempts to consume the given time step for a user.
	// It returns (true, nil) if the step was fresh and has now been consumed.
	// It returns (false, nil) if the step was already consumed (replay detected).
	ConsumeTOTPStep(ctx context.Context, userID string, step uint64) (bool, error)
}

// MemoryUserStore implements UserStore in-memory for testing and development.
type MemoryUserStore struct {
	mu          sync.RWMutex
	users       map[string]*User               // keyed by ID
	emails      map[string]string              // email -> ID
	backupCodes map[string]map[string]struct{} // user ID -> code hashes
	totpSteps   map[string]map[uint64]struct{} // user ID -> consumed time steps
}

// NewMemoryUserStore creates a new in-memory user store.
func NewMemoryUserStore() *MemoryUserStore {
	return &MemoryUserStore{
		users:       make(map[string]*User),
		emails:      make(map[string]string),
		backupCodes: make(map[string]map[string]struct{}),
		totpSteps:   make(map[string]map[uint64]struct{}),
	}
}

func (s *MemoryUserStore) CreateUser(_ context.Context, user *User) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	normEmail := strings.ToLower(strings.TrimSpace(user.Email))
	if _, exists := s.emails[normEmail]; exists {
		return ErrUserAlreadyExists
	}

	if user.ID == "" {
		user.ID = "usr_" + NewSessionID()[:16]
	}
	if user.Status == "" {
		user.Status = "active"
	}
	user.Email = normEmail
	user.CreatedAt = time.Now().UTC()

	s.users[user.ID] = user
	s.emails[normEmail] = user.ID
	return nil
}

func (s *MemoryUserStore) GetUserByID(_ context.Context, id string) (*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, ok := s.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	// Return a shallow copy
	copyUser := *u
	return &copyUser, nil
}

func (s *MemoryUserStore) GetUserByEmail(_ context.Context, email string) (*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	normEmail := strings.ToLower(strings.TrimSpace(email))
	id, ok := s.emails[normEmail]
	if !ok {
		return nil, ErrUserNotFound
	}

	u, ok := s.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	copyUser := *u
	return &copyUser, nil
}

func (s *MemoryUserStore) UpdateUser(_ context.Context, user *User) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	existing, ok := s.users[user.ID]
	if !ok {
		return ErrUserNotFound
	}

	normEmail := strings.ToLower(strings.TrimSpace(user.Email))
	if normEmail != existing.Email {
		if _, taken := s.emails[normEmail]; taken {
			return ErrUserAlreadyExists
		}
		delete(s.emails, existing.Email)
		s.emails[normEmail] = user.ID
	}

	user.Email = normEmail
	s.users[user.ID] = user
	return nil
}

func (s *MemoryUserStore) UpdatePassword(_ context.Context, userID, newPasswordHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, ok := s.users[userID]
	if !ok {
		return ErrUserNotFound
	}

	u.PasswordHash = newPasswordHash
	return nil
}

// SetBackupCodes implements BackupCodeStore.
func (s *MemoryUserStore) SetBackupCodes(_ context.Context, userID string, hashes []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[userID]; !ok {
		return ErrUserNotFound
	}
	if s.backupCodes == nil {
		s.backupCodes = make(map[string]map[string]struct{})
	}
	set := make(map[string]struct{}, len(hashes))
	for _, h := range hashes {
		set[h] = struct{}{}
	}
	s.backupCodes[userID] = set
	return nil
}

// ConsumeBackupCode implements BackupCodeStore.
func (s *MemoryUserStore) ConsumeBackupCode(_ context.Context, userID, code string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := HashBackupCode(code)
	if _, ok := s.backupCodes[userID][h]; !ok {
		return false, nil
	}
	delete(s.backupCodes[userID], h)
	return true, nil
}

// ConsumeTOTPStep implements TOTPReplayStore.
func (s *MemoryUserStore) ConsumeTOTPStep(_ context.Context, userID string, step uint64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.users[userID]; !ok {
		return false, ErrUserNotFound
	}

	if s.totpSteps == nil {
		s.totpSteps = make(map[string]map[uint64]struct{})
	}
	steps, ok := s.totpSteps[userID]
	if !ok {
		steps = make(map[uint64]struct{})
		s.totpSteps[userID] = steps
	}

	if _, exists := steps[step]; exists {
		return false, nil // Replay!
	}

	steps[step] = struct{}{}
	return true, nil
}

func (s *MemoryUserStore) SetMFA(_ context.Context, userID string, enabled bool, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, ok := s.users[userID]
	if !ok {
		return ErrUserNotFound
	}

	u.MFAEnabled = enabled
	u.MFASecret = secret
	if !enabled {
		delete(s.backupCodes, userID)
		delete(s.totpSteps, userID)
	} else {
		// When re-enrolling or setting a new MFA secret, reset consumed time steps
		delete(s.totpSteps, userID)
	}
	return nil
}

func (s *MemoryUserStore) ListUsers(_ context.Context, tenantID string, limit, offset int) ([]*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var matched []*User
	for _, u := range s.users {
		if tenantID == "" || u.TenantID == tenantID {
			copyU := *u
			matched = append(matched, &copyU)
		}
	}

	// Deterministic sorting by CreatedAt DESC, ID ASC
	for i := 0; i < len(matched)-1; i++ {
		for j := i + 1; j < len(matched); j++ {
			if matched[j].CreatedAt.After(matched[i].CreatedAt) ||
				(matched[j].CreatedAt.Equal(matched[i].CreatedAt) && matched[j].ID < matched[i].ID) {
				matched[i], matched[j] = matched[j], matched[i]
			}
		}
	}

	if offset >= len(matched) {
		return []*User{}, nil
	}
	end := len(matched)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return matched[offset:end], nil
}

func (s *MemoryUserStore) DeleteUser(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, ok := s.users[id]
	if !ok {
		return ErrUserNotFound
	}
	delete(s.users, id)
	delete(s.emails, u.Email)
	if s.backupCodes != nil {
		delete(s.backupCodes, id)
	}
	if s.totpSteps != nil {
		delete(s.totpSteps, id)
	}
	return nil
}

func (s *MemoryUserStore) CountUsers(_ context.Context, tenantID string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if tenantID == "" {
		return len(s.users), nil
	}
	count := 0
	for _, u := range s.users {
		if u.TenantID == tenantID {
			count++
		}
	}
	return count, nil
}
