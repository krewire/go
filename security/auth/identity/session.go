package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/core/errors"
)

// User represents an authenticated identity in Krewire Auth.
type User struct {
	ID                    string    `json:"id"`
	TenantID              string    `json:"tenant_id"`
	Email                 string    `json:"email"`
	Name                  string    `json:"name"`
	PasswordHash          string    `json:"-"`
	MFAEnabled            bool      `json:"mfa_enabled"`
	MFASecret             string    `json:"-"`
	Roles                 []string  `json:"roles"`
	IsSuperAdmin          bool      `json:"is_superadmin,omitempty"`
	SuperAdminLicenseHash string    `json:"-"`
	Status                string    `json:"status"` // "active", "suspended", "pending"
	CreatedAt             time.Time `json:"created_at"`
}

// Session represents an active login session.
type Session struct {
	ID                    string    `json:"id"`
	UserID                string    `json:"user_id"`
	TenantID              string    `json:"tenant_id"`
	Roles                 []string  `json:"roles"`
	IsSuperAdmin          bool      `json:"is_superadmin,omitempty"`
	SuperAdminLicenseHash string    `json:"-"`
	ExpiresAt             time.Time `json:"expires_at"`
	IPAddress             string    `json:"ip_address,omitempty"`
	UserAgent             string    `json:"user_agent,omitempty"`
}

// IsExpired reports whether the session has passed its expiration time.
func (s *Session) IsExpired() bool {
	return time.Now().After(s.ExpiresAt)
}

// SessionStore defines the contract for session state storage.
type SessionStore interface {
	Create(ctx context.Context, session *Session) error
	Get(ctx context.Context, sessionID string) (*Session, error)
	Delete(ctx context.Context, sessionID string) error
	DeleteUserSessions(ctx context.Context, userID string) error
}

// MemorySessionStore implements SessionStore in memory.
type MemorySessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

// NewMemorySessionStore creates a new in-memory session store.
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{
		sessions: make(map[string]*Session),
	}
}

// NewSessionID produces a cryptographically secure 32-byte hexadecimal session token.
func NewSessionID() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// hashedSessionPrefix marks a session identifier stored as its digest.
const hashedSessionPrefix = "sha256:"

// HashSessionID returns the at-rest form of a session identifier:
// "sha256:" followed by the hex SHA-256 digest. The SQL and Redis session
// stores key sessions by this value, so read access to the store does not
// yield usable session tokens.
func HashSessionID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hashedSessionPrefix + hex.EncodeToString(sum[:])
}

// isHashedSessionID reports whether a stored key is already a digest.
func isHashedSessionID(key string) bool {
	return strings.HasPrefix(key, hashedSessionPrefix)
}

func (s *MemorySessionStore) Create(_ context.Context, session *Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if session.ID == "" {
		session.ID = NewSessionID()
	}
	s.sessions[session.ID] = session
	return nil
}

func (s *MemorySessionStore) Get(_ context.Context, sessionID string) (*Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sess, ok := s.sessions[sessionID]
	if !ok || sess.IsExpired() {
		return nil, errs.FailureError("identity: session not found or expired")
	}
	return sess, nil
}

func (s *MemorySessionStore) Delete(_ context.Context, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionID)
	return nil
}

func (s *MemorySessionStore) DeleteUserSessions(_ context.Context, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.sessions {
		if sess.UserID == userID {
			delete(s.sessions, id)
		}
	}
	return nil
}

var _ SessionStore = (*MemorySessionStore)(nil)
