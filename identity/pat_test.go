package identity_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/krewire/services/auth/identity"
)

func TestGeneratePAT_FormatAndFields(t *testing.T) {
	ctx := context.Background()
	roles := []string{"developer", "deployer"}

	plain, pat, err := identity.GeneratePAT(ctx, "usr_1", "ten_1", roles, time.Hour)
	if err != nil {
		t.Fatalf("GeneratePAT failed: %v", err)
	}

	if !strings.HasPrefix(plain, identity.PATPrefix) {
		t.Errorf("expected token to start with %q, got %q", identity.PATPrefix, plain)
	}
	if len(plain) != len(identity.PATPrefix)+32+64 {
		t.Errorf("unexpected token length %d", len(plain))
	}
	if strings.Contains(pat.TokenHash, plain) {
		t.Error("token hash must never contain the plaintext token")
	}
	if pat.TokenHash != identity.HashToken(plain) {
		t.Error("stored hash does not match HashToken(plaintext)")
	}
	if len(pat.TokenHash) != 64 {
		t.Errorf("expected 64 hex characters for SHA-256, got %d", len(pat.TokenHash))
	}
	if pat.Prefix != plain[:identity.PATPrefixLength] {
		t.Errorf("expected prefix %q, got %q", plain[:identity.PATPrefixLength], pat.Prefix)
	}
	if pat.UserID != "usr_1" || pat.TenantID != "ten_1" {
		t.Errorf("unexpected ownership: user=%q tenant=%q", pat.UserID, pat.TenantID)
	}
	if len(pat.Roles) != 2 || pat.Roles[0] != "developer" || pat.Roles[1] != "deployer" {
		t.Errorf("unexpected roles: %v", pat.Roles)
	}
	if !strings.HasPrefix(pat.ID, "pat_") {
		t.Errorf("expected pat_ identifier, got %q", pat.ID)
	}
	if pat.LastUsedAt != nil || pat.RevokedAt != nil {
		t.Error("new token must not carry last-used or revocation timestamps")
	}
	if delta := time.Until(pat.ExpiresAt); delta < 55*time.Minute || delta > 65*time.Minute {
		t.Errorf("unexpected expiry window: %v", delta)
	}

	// Two tokens for the same identity must never collide.
	other, _, err := identity.GeneratePAT(ctx, "usr_1", "ten_1", roles, time.Hour)
	if err != nil {
		t.Fatalf("second GeneratePAT failed: %v", err)
	}
	if other == plain {
		t.Error("token generation produced a duplicate plaintext token")
	}
}

func TestGeneratePAT_Validation(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name     string
		userID   string
		tenantID string
		ttl      time.Duration
	}{
		{"missing user", "", "ten_1", time.Hour},
		{"missing tenant", "usr_1", "", time.Hour},
		{"zero ttl", "usr_1", "ten_1", 0},
		{"negative ttl", "usr_1", "ten_1", -time.Minute},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := identity.GeneratePAT(ctx, tc.userID, tc.tenantID, nil, tc.ttl); err == nil {
				t.Fatal("expected validation error, got nil")
			}
		})
	}
}

func TestHashToken_Deterministic(t *testing.T) {
	const token = "kwp_deadbeefsecrettokenvalue"
	first := identity.HashToken(token)
	second := identity.HashToken(token)

	if first != second {
		t.Error("HashToken is not deterministic")
	}
	if first == identity.HashToken(token+"x") {
		t.Error("distinct tokens must not share a hash")
	}
	if strings.Contains(first, token) {
		t.Error("hash must not embed the plaintext token")
	}
}

func TestTokenPrefix(t *testing.T) {
	plain := "kwp_a1b2c3d4e5f6"
	if got := identity.TokenPrefix(plain); got != plain[:8] {
		t.Errorf("expected %q, got %q", plain[:8], got)
	}
	if got := identity.TokenPrefix("kwp_"); got != "kwp_" {
		t.Errorf("short tokens must be returned as-is, got %q", got)
	}
}

func TestResolvePAT_ActiveToken(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	plain, pat, err := identity.GeneratePAT(ctx, "usr_1", "ten_1", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("GeneratePAT failed: %v", err)
	}
	if err := store.Create(ctx, pat); err != nil {
		t.Fatalf("store.Create failed: %v", err)
	}

	resolved, err := identity.ResolvePAT(ctx, store, plain)
	if err != nil {
		t.Fatalf("ResolvePAT failed: %v", err)
	}
	if resolved.ID != pat.ID {
		t.Errorf("expected token %q, got %q", pat.ID, resolved.ID)
	}

	// The plaintext token must not leak through the shared stored instance.
	if resolved == pat {
		t.Error("ResolvePAT must not expose the store's internal token pointer")
	}
}

func TestResolvePAT_Rejections(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	t.Run("expired", func(t *testing.T) {
		plain, pat, err := identity.GeneratePAT(ctx, "usr_exp", "ten_1", nil, time.Hour)
		if err != nil {
			t.Fatalf("GeneratePAT failed: %v", err)
		}
		pat.ExpiresAt = time.Now().Add(-time.Minute)
		if err := store.Create(ctx, pat); err != nil {
			t.Fatalf("store.Create failed: %v", err)
		}
		if _, err := identity.ResolvePAT(ctx, store, plain); !errors.Is(err, identity.ErrTokenExpired) {
			t.Fatalf("expected ErrTokenExpired, got %v", err)
		}
	})

	t.Run("revoked", func(t *testing.T) {
		plain, pat, err := identity.GeneratePAT(ctx, "usr_rev", "ten_1", nil, time.Hour)
		if err != nil {
			t.Fatalf("GeneratePAT failed: %v", err)
		}
		if err := store.Create(ctx, pat); err != nil {
			t.Fatalf("store.Create failed: %v", err)
		}
		if err := store.Revoke(ctx, pat.ID); err != nil {
			t.Fatalf("store.Revoke failed: %v", err)
		}
		if _, err := identity.ResolvePAT(ctx, store, plain); !errors.Is(err, identity.ErrTokenRevoked) {
			t.Fatalf("expected ErrTokenRevoked, got %v", err)
		}
	})

	t.Run("unknown", func(t *testing.T) {
		plain, _, err := identity.GeneratePAT(ctx, "usr_unknown", "ten_1", nil, time.Hour)
		if err != nil {
			t.Fatalf("GeneratePAT failed: %v", err)
		}
		if _, err := identity.ResolvePAT(ctx, store, plain); !errors.Is(err, identity.ErrTokenNotFound) {
			t.Fatalf("expected ErrTokenNotFound, got %v", err)
		}
	})

	t.Run("malformed", func(t *testing.T) {
		if _, err := identity.ResolvePAT(ctx, store, "session-token-without-prefix"); !errors.Is(err, identity.ErrTokenInvalid) {
			t.Fatalf("expected ErrTokenInvalid, got %v", err)
		}
	})

	t.Run("nil store", func(t *testing.T) {
		if _, err := identity.ResolvePAT(ctx, nil, "kwp_whatever"); !errors.Is(err, identity.ErrTokenNotFound) {
			t.Fatalf("expected ErrTokenNotFound, got %v", err)
		}
	})
}

func TestMemoryTokenStore_ListByUser(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	base := time.Now().UTC()
	for i, user := range []string{"usr_a", "usr_a", "usr_b"} {
		_, pat, err := identity.GeneratePAT(ctx, user, "ten_1", nil, time.Hour)
		if err != nil {
			t.Fatalf("GeneratePAT failed: %v", err)
		}
		pat.CreatedAt = base.Add(time.Duration(i) * time.Minute)
		if err := store.Create(ctx, pat); err != nil {
			t.Fatalf("store.Create failed: %v", err)
		}
	}

	tokens, err := store.ListByUser(ctx, "usr_a")
	if err != nil {
		t.Fatalf("ListByUser failed: %v", err)
	}
	if len(tokens) != 2 {
		t.Fatalf("expected 2 tokens for usr_a, got %d", len(tokens))
	}
	if !tokens[0].CreatedAt.After(tokens[1].CreatedAt) {
		t.Error("expected tokens ordered newest first")
	}
	for _, tok := range tokens {
		if tok.UserID != "usr_a" {
			t.Errorf("ListByUser leaked token for %q", tok.UserID)
		}
	}
}

func TestMemoryTokenStore_CreateRejectsDuplicates(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	_, pat, err := identity.GeneratePAT(ctx, "usr_1", "ten_1", nil, time.Hour)
	if err != nil {
		t.Fatalf("GeneratePAT failed: %v", err)
	}
	if err := store.Create(ctx, pat); err != nil {
		t.Fatalf("first Create failed: %v", err)
	}
	if err := store.Create(ctx, pat); err == nil {
		t.Fatal("expected duplicate Create to fail")
	}
	if err := store.Create(ctx, &identity.PersonalAccessToken{ID: "pat_missing_hash"}); err == nil {
		t.Fatal("expected Create without hash to fail")
	}
}

func TestMemoryTokenStore_UpdateAndRevokeMissing(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	if err := store.UpdateLastUsed(ctx, "pat_absent", time.Now()); !errors.Is(err, identity.ErrTokenNotFound) {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}
	if err := store.Revoke(ctx, "pat_absent"); !errors.Is(err, identity.ErrTokenNotFound) {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}
	if _, err := store.GetByHash(ctx, identity.HashToken("kwp_absent")); !errors.Is(err, identity.ErrTokenNotFound) {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}
}

func TestPAT_SessionProjection(t *testing.T) {
	plain, pat, err := identity.GeneratePAT(context.Background(), "usr_1", "ten_1", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("GeneratePAT failed: %v", err)
	}
	_ = plain

	sess := pat.Session()
	if sess.UserID != "usr_1" || sess.TenantID != "ten_1" {
		t.Errorf("unexpected session identity: %+v", sess)
	}
	if len(sess.Roles) != 1 || sess.Roles[0] != "developer" {
		t.Errorf("unexpected session roles: %v", sess.Roles)
	}

	// Mutating the projected roles must not mutate the token.
	sess.Roles[0] = "superadmin"
	if pat.Roles[0] != "developer" {
		t.Error("Session projection aliased the token's roles slice")
	}
	if (*identity.PersonalAccessToken)(nil).Session() != nil {
		t.Error("nil token must project to a nil session")
	}
}

func TestTokenService_AuditHook(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	var events []identity.TokenEvent
	svc := identity.NewTokenService(store, func(_ context.Context, ev identity.TokenEvent) {
		events = append(events, ev)
	})

	plain, pat, err := svc.Generate(ctx, "usr_1", "ten_1", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if len(events) != 1 || events[0].Action != identity.TokenActionCreate || events[0].Status != identity.TokenStatusSuccess {
		t.Fatalf("expected successful create event, got %+v", events)
	}
	if events[0].TokenID != pat.ID || events[0].Prefix != pat.Prefix {
		t.Error("create event did not carry token identity")
	}

	if _, err := svc.Authenticate(ctx, plain); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	if err := svc.Revoke(ctx, pat.ID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if len(events) != 2 || events[1].Action != identity.TokenActionRevoke || events[1].Status != identity.TokenStatusSuccess {
		t.Fatalf("expected successful revoke event, got %+v", events)
	}

	if _, err := svc.Authenticate(ctx, plain); !errors.Is(err, identity.ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked, got %v", err)
	}
	if len(events) != 3 || events[2].Action != identity.TokenActionAuthenticate || events[2].Status != identity.TokenStatusFailure {
		t.Fatalf("expected failed authenticate event, got %+v", events)
	}
	if events[2].Detail == "" {
		t.Error("failed authentication event must explain the rejection")
	}

	if err := svc.Revoke(ctx, "pat_absent"); !errors.Is(err, identity.ErrTokenNotFound) {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}
	if len(events) != 4 || events[3].Status != identity.TokenStatusFailure {
		t.Fatalf("expected failed revoke event, got %+v", events)
	}
}

func TestTokenService_UpdatesLastUsed(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()
	svc := identity.NewTokenService(store, nil)

	plain, pat, err := svc.Generate(ctx, "usr_1", "ten_1", nil, time.Hour)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if _, err := svc.Authenticate(ctx, plain); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	stored, err := store.GetByHash(ctx, identity.HashToken(plain))
	if err != nil {
		t.Fatalf("GetByHash failed: %v", err)
	}
	if stored.LastUsedAt == nil {
		t.Fatal("expected LastUsedAt to be recorded after authentication")
	}
	if stored.ID != pat.ID {
		t.Errorf("expected token %q, got %q", pat.ID, stored.ID)
	}
}

func TestResolvePAT_LatencyBudget(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	plain, pat, err := identity.GeneratePAT(ctx, "usr_1", "ten_1", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("GeneratePAT failed: %v", err)
	}
	if err := store.Create(ctx, pat); err != nil {
		t.Fatalf("store.Create failed: %v", err)
	}

	const iterations = 1000
	start := time.Now()
	for i := 0; i < iterations; i++ {
		if _, err := identity.ResolvePAT(ctx, store, plain); err != nil {
			t.Fatalf("ResolvePAT failed: %v", err)
		}
	}
	avg := time.Since(start) / iterations

	// The acceptance criterion for issue krewire/auth#1 is <= 0.1ms.
	if avg > 100*time.Microsecond {
		t.Errorf("PAT resolution averaged %v, exceeding the 0.1ms budget", avg)
	}
	t.Logf("PAT resolution averaged %v over %d iterations", avg, iterations)
}

func BenchmarkResolvePAT(b *testing.B) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()

	plain, pat, err := identity.GeneratePAT(ctx, "usr_1", "ten_1", []string{"developer"}, time.Hour)
	if err != nil {
		b.Fatalf("GeneratePAT failed: %v", err)
	}
	if err := store.Create(ctx, pat); err != nil {
		b.Fatalf("store.Create failed: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := identity.ResolvePAT(ctx, store, plain); err != nil {
			b.Fatalf("ResolvePAT failed: %v", err)
		}
	}
}
