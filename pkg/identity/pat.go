package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/pkg/errs"
)

const (
	// PATPrefix marks every plaintext personal access token issued by Krewire Auth.
	PATPrefix = "kwp_"
	// PATPrefixLength is the number of leading characters of a plaintext token
	// used as its human-identifiable prefix.
	PATPrefixLength = 8

	// patIDBytes is the entropy of the token identifier embedded in the token.
	patIDBytes = 16
	// patSecretBytes is the entropy of the secret portion of the token.
	patSecretBytes = 32
)

// Personal access token lifecycle errors.
var (
	// ErrTokenNotFound indicates no token matches the presented credential.
	ErrTokenNotFound = errors.New("identity: personal access token not found")
	// ErrTokenExpired indicates the token exists but its expiry has passed.
	ErrTokenExpired = errors.New("identity: personal access token expired")
	// ErrTokenRevoked indicates the token exists but has been revoked.
	ErrTokenRevoked = errors.New("identity: personal access token revoked")
	// ErrTokenInvalid indicates the presented credential is not a well-formed
	// personal access token.
	ErrTokenInvalid = errors.New("identity: malformed personal access token")
)

// PAT lifecycle actions used for audit event emission.
const (
	// TokenActionCreate is recorded when a token is minted.
	TokenActionCreate = "auth.pat.create"
	// TokenActionRevoke is recorded when a token is revoked.
	TokenActionRevoke = "auth.pat.revoke"
	// TokenActionAuthenticate is recorded when a token is presented for authentication.
	TokenActionAuthenticate = "auth.pat.authenticate"

	// TokenStatusSuccess marks a successful lifecycle transition.
	TokenStatusSuccess = "success"
	// TokenStatusFailure marks a rejected lifecycle transition.
	TokenStatusFailure = "failure"
)

// PersonalAccessToken is a stored, hashed machine-to-machine credential.
//
// The plaintext token is only ever returned once, by GeneratePAT; only its
// SHA-256 digest is persisted in TokenHash.
type PersonalAccessToken struct {
	ID         string     `json:"id"`
	TokenHash  string     `json:"-"`
	Prefix     string     `json:"prefix"`
	TenantID   string     `json:"tenant_id"`
	UserID     string     `json:"user_id"`
	Roles      []string   `json:"roles"`
	ExpiresAt  time.Time  `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// IsExpired reports whether the token has passed its expiration time.
func (t *PersonalAccessToken) IsExpired() bool {
	if t == nil || t.ExpiresAt.IsZero() {
		return false
	}
	return time.Now().After(t.ExpiresAt)
}

// IsRevoked reports whether the token has been revoked.
func (t *PersonalAccessToken) IsRevoked() bool {
	return t != nil && t.RevokedAt != nil
}

// Session projects the token into the session shape consumed by middleware so
// that existing authorization handlers work unchanged for PAT-authenticated
// requests.
func (t *PersonalAccessToken) Session() *Session {
	if t == nil {
		return nil
	}
	return &Session{
		ID:        t.ID,
		UserID:    t.UserID,
		TenantID:  t.TenantID,
		Roles:     cloneRoles(t.Roles),
		ExpiresAt: t.ExpiresAt,
	}
}

func (t *PersonalAccessToken) clone() *PersonalAccessToken {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Roles = cloneRoles(t.Roles)
	if t.LastUsedAt != nil {
		lastUsed := *t.LastUsedAt
		cp.LastUsedAt = &lastUsed
	}
	if t.RevokedAt != nil {
		revoked := *t.RevokedAt
		cp.RevokedAt = &revoked
	}
	return &cp
}

func cloneRoles(roles []string) []string {
	if roles == nil {
		return nil
	}
	out := make([]string, len(roles))
	copy(out, roles)
	return out
}

// HashToken returns the lowercase hexadecimal SHA-256 digest of a plaintext token.
func HashToken(plainToken string) string {
	sum := sha256.Sum256([]byte(plainToken))
	return hex.EncodeToString(sum[:])
}

// TokenPrefix returns the identifying prefix of a plaintext token.
func TokenPrefix(plainToken string) string {
	if len(plainToken) < PATPrefixLength {
		return plainToken
	}
	return plainToken[:PATPrefixLength]
}

// IsPAT reports whether the credential is a Krewire personal access token.
func IsPAT(plainToken string) bool {
	return strings.HasPrefix(plainToken, PATPrefix)
}

// GeneratePAT mints a new personal access token for the given user and tenant.
//
// The returned plaintext token is the only copy that will ever exist; callers
// must persist the returned PersonalAccessToken (via a TokenStore) and hand the
// plaintext to the client exactly once.
func GeneratePAT(_ context.Context, userID, tenantID string, roles []string, ttl time.Duration) (string, *PersonalAccessToken, error) {
	if strings.TrimSpace(userID) == "" {
		return "", nil, errs.UsageError("identity: personal access token requires a user ID")
	}
	if strings.TrimSpace(tenantID) == "" {
		return "", nil, errs.UsageError("identity: personal access token requires a tenant ID")
	}
	if ttl <= 0 {
		return "", nil, errs.UsageError("identity: personal access token ttl must be positive")
	}

	idBytes := make([]byte, patIDBytes)
	if _, err := rand.Read(idBytes); err != nil {
		return "", nil, errs.FailureError("identity: failed to generate token identifier")
	}
	secretBytes := make([]byte, patSecretBytes)
	if _, err := rand.Read(secretBytes); err != nil {
		return "", nil, errs.FailureError("identity: failed to generate token secret")
	}

	idHex := hex.EncodeToString(idBytes)
	plainToken := PATPrefix + idHex + hex.EncodeToString(secretBytes)
	now := time.Now().UTC()

	pat := &PersonalAccessToken{
		ID:        "pat_" + idHex,
		TokenHash: HashToken(plainToken),
		Prefix:    TokenPrefix(plainToken),
		TenantID:  tenantID,
		UserID:    userID,
		Roles:     cloneRoles(roles),
		ExpiresAt: now.Add(ttl),
		CreatedAt: now,
	}

	return plainToken, pat, nil
}

// TokenStore defines the persistence contract for personal access tokens.
type TokenStore interface {
	Create(ctx context.Context, token *PersonalAccessToken) error
	GetByHash(ctx context.Context, tokenHash string) (*PersonalAccessToken, error)
	ListByUser(ctx context.Context, userID string) ([]*PersonalAccessToken, error)
	Revoke(ctx context.Context, tokenID string) error
	UpdateLastUsed(ctx context.Context, tokenID string, at time.Time) error
}

// ResolvePAT verifies a plaintext token against the store and returns the
// matching active token.
//
// The stored digest is compared to the computed digest in constant time so that
// timing side channels cannot be used to probe token contents.
func ResolvePAT(ctx context.Context, store TokenStore, plainToken string) (*PersonalAccessToken, error) {
	if store == nil {
		return nil, ErrTokenNotFound
	}
	if !IsPAT(plainToken) {
		return nil, ErrTokenInvalid
	}

	hash := HashToken(plainToken)
	pat, err := store.GetByHash(ctx, hash)
	if err != nil {
		return nil, err
	}
	if pat == nil {
		return nil, ErrTokenNotFound
	}
	if subtle.ConstantTimeCompare([]byte(pat.TokenHash), []byte(hash)) != 1 {
		return nil, ErrTokenNotFound
	}
	if pat.IsRevoked() {
		return nil, ErrTokenRevoked
	}
	if pat.IsExpired() {
		return nil, ErrTokenExpired
	}

	return pat, nil
}

// MemoryTokenStore implements TokenStore in memory for development and testing.
type MemoryTokenStore struct {
	mu     sync.RWMutex
	byHash map[string]*PersonalAccessToken
	byID   map[string]*PersonalAccessToken
}

// NewMemoryTokenStore creates an empty in-memory token store.
func NewMemoryTokenStore() *MemoryTokenStore {
	return &MemoryTokenStore{
		byHash: make(map[string]*PersonalAccessToken),
		byID:   make(map[string]*PersonalAccessToken),
	}
}

func (s *MemoryTokenStore) Create(_ context.Context, token *PersonalAccessToken) error {
	if token == nil || token.TokenHash == "" {
		return ErrTokenInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.byHash[token.TokenHash]; exists {
		return errs.FailureError("identity: personal access token already exists")
	}
	if token.ID == "" {
		token.ID = "pat_" + NewSessionID()[:32]
	}
	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now().UTC()
	}
	if token.Prefix == "" {
		token.Prefix = token.ID
	}

	stored := token.clone()
	s.byHash[stored.TokenHash] = stored
	s.byID[stored.ID] = stored
	return nil
}

func (s *MemoryTokenStore) GetByHash(_ context.Context, tokenHash string) (*PersonalAccessToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pat, ok := s.byHash[tokenHash]
	if !ok {
		return nil, ErrTokenNotFound
	}
	return pat.clone(), nil
}

func (s *MemoryTokenStore) ListByUser(_ context.Context, userID string) ([]*PersonalAccessToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var tokens []*PersonalAccessToken
	for _, pat := range s.byID {
		if pat.UserID == userID {
			tokens = append(tokens, pat.clone())
		}
	}

	// Newest first, with the ID as a deterministic tie-break because map
	// iteration order is undefined.
	sort.Slice(tokens, func(i, j int) bool {
		if tokens[i].CreatedAt.Equal(tokens[j].CreatedAt) {
			return tokens[i].ID < tokens[j].ID
		}
		return tokens[i].CreatedAt.After(tokens[j].CreatedAt)
	})

	return tokens, nil
}

func (s *MemoryTokenStore) Revoke(_ context.Context, tokenID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	pat, ok := s.byID[tokenID]
	if !ok {
		return ErrTokenNotFound
	}
	if pat.RevokedAt != nil {
		return nil
	}

	now := time.Now().UTC()
	pat.RevokedAt = &now
	return nil
}

func (s *MemoryTokenStore) UpdateLastUsed(_ context.Context, tokenID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	pat, ok := s.byID[tokenID]
	if !ok {
		return ErrTokenNotFound
	}

	used := at.UTC()
	pat.LastUsedAt = &used
	return nil
}

var _ TokenStore = (*MemoryTokenStore)(nil)

// TokenEvent describes a personal access token lifecycle event for audit logging.
type TokenEvent struct {
	Action    string
	Status    string
	TokenID   string
	Prefix    string
	TenantID  string
	UserID    string
	Detail    string
	Timestamp time.Time
}

// TokenEventHook receives personal access token lifecycle events. Wire it to an
// audit ledger so token issuance, revocation, and rejected authentication are
// recorded. Hooks must not block request handling.
type TokenEventHook func(ctx context.Context, event TokenEvent)

// TokenService mints, revokes, and authenticates personal access tokens while
// emitting audit events through an optional hook.
type TokenService struct {
	store TokenStore
	hook  TokenEventHook
}

// NewTokenService creates a token service backed by store. hook may be nil.
func NewTokenService(store TokenStore, hook TokenEventHook) *TokenService {
	return &TokenService{store: store, hook: hook}
}

// Store exposes the backing store for read-only queries such as listing tokens.
func (s *TokenService) Store() TokenStore {
	return s.store
}

// Generate mints a new token and persists it.
func (s *TokenService) Generate(ctx context.Context, userID, tenantID string, roles []string, ttl time.Duration) (string, *PersonalAccessToken, error) {
	plainToken, pat, err := GeneratePAT(ctx, userID, tenantID, roles, ttl)
	if err != nil {
		s.emit(ctx, TokenEvent{
			Action:   TokenActionCreate,
			Status:   TokenStatusFailure,
			TenantID: tenantID,
			UserID:   userID,
			Detail:   err.Error(),
		})
		return "", nil, err
	}

	if err := s.store.Create(ctx, pat); err != nil {
		s.emit(ctx, TokenEvent{
			Action:   TokenActionCreate,
			Status:   TokenStatusFailure,
			TokenID:  pat.ID,
			Prefix:   pat.Prefix,
			TenantID: pat.TenantID,
			UserID:   pat.UserID,
			Detail:   err.Error(),
		})
		return "", nil, err
	}

	s.emit(ctx, TokenEvent{
		Action:   TokenActionCreate,
		Status:   TokenStatusSuccess,
		TokenID:  pat.ID,
		Prefix:   pat.Prefix,
		TenantID: pat.TenantID,
		UserID:   pat.UserID,
	})

	return plainToken, pat, nil
}

// Revoke marks a token as revoked. Revocation is idempotent.
func (s *TokenService) Revoke(ctx context.Context, tokenID string) error {
	if err := s.store.Revoke(ctx, tokenID); err != nil {
		s.emit(ctx, TokenEvent{
			Action:  TokenActionRevoke,
			Status:  TokenStatusFailure,
			TokenID: tokenID,
			Detail:  err.Error(),
		})
		return err
	}

	s.emit(ctx, TokenEvent{
		Action:  TokenActionRevoke,
		Status:  TokenStatusSuccess,
		TokenID: tokenID,
	})
	return nil
}

// Authenticate resolves a plaintext token and records failed attempts.
func (s *TokenService) Authenticate(ctx context.Context, plainToken string) (*PersonalAccessToken, error) {
	pat, err := ResolvePAT(ctx, s.store, plainToken)
	if err != nil {
		event := TokenEvent{
			Action: TokenActionAuthenticate,
			Status: TokenStatusFailure,
			Detail: err.Error(),
		}
		if IsPAT(plainToken) {
			event.Prefix = TokenPrefix(plainToken)
		}
		s.emit(ctx, event)
		return nil, err
	}

	// Last-used tracking is best-effort: a failure here must not reject an
	// otherwise valid credential.
	_ = s.store.UpdateLastUsed(ctx, pat.ID, time.Now().UTC())

	return pat, nil
}

func (s *TokenService) emit(ctx context.Context, event TokenEvent) {
	if s.hook == nil {
		return
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	s.hook(ctx, event)
}
