package identity

import (
	"context"
	"time"
)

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
