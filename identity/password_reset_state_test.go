package identity_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/state/statetest"
)

func TestMain(m *testing.M) {
	code := m.Run()
	statetest.Stop()
	os.Exit(code)
}

// TestStateResetTokenStore_SharedAcrossReplicas issues a token through one
// replica's store and redeems it through another's, on every backend.
func TestStateResetTokenStore_SharedAcrossReplicas(t *testing.T) {
	ctx := context.Background()
	for _, b := range statetest.Backends() {
		t.Run(b.Name, func(t *testing.T) {
			a := identity.NewStateResetTokenStore(b.Open(t))
			peer := identity.NewStateResetTokenStore(b.Peer(t))

			old, err := a.CreateToken(ctx, "usr_1", "u1@example.test", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			tok, err := a.CreateToken(ctx, "usr_1", "u1@example.test", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := peer.VerifyToken(ctx, old); !errors.Is(err, identity.ErrResetTokenInvalid) {
				t.Fatalf("superseded token verified: %v", err)
			}
			rec, err := peer.VerifyToken(ctx, tok)
			if err != nil || rec.UserID != "usr_1" || rec.Email != "u1@example.test" {
				t.Fatalf("VerifyToken on peer = %+v, %v", rec, err)
			}

			// Concurrent redemption on both replicas succeeds once.
			var wg sync.WaitGroup
			var ok atomic.Int64
			for i := 0; i < 8; i++ {
				wg.Add(1)
				go func(s *identity.StateResetTokenStore) {
					defer wg.Done()
					if _, err := s.ConsumeToken(ctx, tok); err == nil {
						ok.Add(1)
					}
				}([]*identity.StateResetTokenStore{a, peer}[i%2])
			}
			wg.Wait()
			if ok.Load() != 1 {
				t.Fatalf("token consumed %d times, want 1", ok.Load())
			}
			if _, err := a.VerifyToken(ctx, tok); err == nil {
				t.Fatal("consumed token still verifies")
			}
			if _, err := a.ConsumeToken(ctx, "not-a-token"); !errors.Is(err, identity.ErrResetTokenInvalid) {
				t.Fatalf("unknown token: %v", err)
			}

			short, err := a.CreateToken(ctx, "usr_2", "u2@example.test", 200*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			b.Advance(t, 400*time.Millisecond)
			if _, err := peer.ConsumeToken(ctx, short); !errors.Is(err, identity.ErrResetTokenInvalid) {
				t.Fatalf("expired token: %v", err)
			}
		})
	}
}
