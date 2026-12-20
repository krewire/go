package identity_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/state/statetest"
)

// oneTimeStore is the contract shared by reset and e-mail verification
// token stores.
type oneTimeStore = identity.EmailVerificationTokenStore

func isInvalid(err error) bool {
	return errors.Is(err, identity.ErrResetTokenInvalid) || errors.Is(err, identity.ErrResetTokenUsed)
}

// TestSQLOneTimeTokens_Durable covers restart, duplicate use, concurrent
// consumption from two replicas, expiry and namespace separation for the
// SQL reset and e-mail verification stores on SQLite and PostgreSQL.
func TestSQLOneTimeTokens_Durable(t *testing.T) {
	ctx := context.Background()
	kinds := []struct {
		name string
		open func(*sql.DB, string) (*identity.SQLResetTokenStore, error)
	}{
		{"reset", identity.NewSQLResetTokenStore},
		{"email-verification", identity.NewSQLEmailVerificationStore},
	}
	for _, dbk := range statetest.SQLDatabases() {
		for _, kind := range kinds {
			t.Run(dbk.Name+"/"+kind.name, func(t *testing.T) {
				clock := statetest.NewClock()
				mk := func(db *sql.DB) *identity.SQLResetTokenStore {
					if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
						t.Fatal(err)
					}
					s, err := kind.open(db, dbk.Driver)
					if err != nil {
						t.Fatal(err)
					}
					s.SetClock(clock.Now)
					return s
				}
				first := dbk.Open(t)
				a := mk(first)
				tok, err := a.CreateToken(ctx, "usr_1", "u1@example.test", time.Hour)
				if err != nil {
					t.Fatal(err)
				}

				// Restart: the issuing process goes away, a new one serves the token.
				_ = first.Close()
				b := mk(dbk.Reopen(t))
				peer := mk(dbk.Reopen(t))
				if rec, err := b.VerifyToken(ctx, tok); err != nil || rec.UserID != "usr_1" {
					t.Fatalf("token lost across restart: %+v, %v", rec, err)
				}
				runOneTimeContract(t, b, peer, tok, clock.Advance)
			})
		}
	}
	t.Run("namespaces are separate", func(t *testing.T) {
		dbk := statetest.SQLiteDatabase()
		db := dbk.Open(t)
		if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
			t.Fatal(err)
		}
		resets, _ := identity.NewSQLResetTokenStore(db, dbk.Driver)
		verify, _ := identity.NewSQLEmailVerificationStore(db, dbk.Driver)
		tok, err := resets.CreateToken(ctx, "usr_1", "u1@example.test", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := verify.ConsumeToken(ctx, tok); !isInvalid(err) {
			t.Fatalf("reset token accepted as e-mail verification token: %v", err)
		}
	})
}

// TestStateOneTimeTokens_EmailVerification runs the same contract for the
// state-backed e-mail verification store on memory, SQLite, Redis and
// PostgreSQL.
func TestStateOneTimeTokens_EmailVerification(t *testing.T) {
	ctx := context.Background()
	for _, b := range statetest.Backends() {
		t.Run(b.Name, func(t *testing.T) {
			kv := b.Open(t)
			a := identity.NewStateEmailVerificationStore(kv)
			peer := identity.NewStateEmailVerificationStore(b.Peer(t))
			clock := statetest.NewClock()
			a.SetClock(clock.Now)
			peer.SetClock(clock.Now)
			tok, err := a.CreateToken(ctx, "usr_1", "u1@example.test", time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := identity.NewStateResetTokenStore(kv).ConsumeToken(ctx, tok); !isInvalid(err) {
				t.Fatalf("verification token accepted as reset token: %v", err)
			}
			runOneTimeContract(t, a, peer, tok, func(d time.Duration) {
				clock.Advance(d)
				b.Advance(t, d)
			})
		})
	}
}

// runOneTimeContract checks supersede, concurrent single use, duplicate use
// and expiry. tok is a live token for usr_1 issued through a.
func runOneTimeContract(t *testing.T, a, peer oneTimeStore, tok string, advance func(time.Duration)) {
	t.Helper()
	ctx := context.Background()

	// Concurrent consumption on two replicas succeeds exactly once.
	var wg sync.WaitGroup
	var ok atomic.Int64
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(s oneTimeStore) {
			defer wg.Done()
			if rec, err := s.ConsumeToken(ctx, tok); err == nil && rec.UserID == "usr_1" {
				ok.Add(1)
			}
		}([]oneTimeStore{a, peer}[i%2])
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("token consumed %d times, want exactly 1", ok.Load())
	}
	// Duplicate use after the race.
	if _, err := peer.ConsumeToken(ctx, tok); !isInvalid(err) {
		t.Fatalf("second consumption: %v", err)
	}

	// Issuing a new token supersedes the previous one.
	old, err := a.CreateToken(ctx, "usr_2", "u2@example.test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := peer.CreateToken(ctx, "usr_2", "u2@example.test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConsumeToken(ctx, old); !isInvalid(err) {
		t.Fatalf("superseded token consumed: %v", err)
	}

	// Expiry.
	short, err := a.CreateToken(ctx, "usr_3", "u3@example.test", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	advance(400 * time.Millisecond)
	if _, err := peer.VerifyToken(ctx, short); !isInvalid(err) {
		t.Fatalf("expired token verified: %v", err)
	}
	if _, err := peer.ConsumeToken(ctx, short); !isInvalid(err) {
		t.Fatalf("expired token consumed: %v", err)
	}
	if _, err := a.ConsumeToken(ctx, fresh); err != nil {
		t.Fatalf("fresh token: %v", err)
	}
}

// TestSQLRecoveryCodes_SingleUseAcrossReplicas consumes one MFA recovery
// code concurrently from two replicas after a restart.
func TestSQLRecoveryCodes_SingleUseAcrossReplicas(t *testing.T) {
	ctx := context.Background()
	for _, dbk := range statetest.SQLDatabases() {
		t.Run(dbk.Name, func(t *testing.T) {
			mk := func(db *sql.DB) *identity.SQLUserStore {
				if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
					t.Fatal(err)
				}
				s, err := identity.NewSQLUserStore(db, dbk.Driver)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			first := dbk.Open(t)
			u := &identity.User{TenantID: "t1", Email: "mfa@example.test", Name: "MFA"}
			s := mk(first)
			if err := s.CreateUser(ctx, u); err != nil {
				t.Fatal(err)
			}
			plain, hashes, err := identity.GenerateBackupCodes(2)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.SetBackupCodes(ctx, u.ID, hashes); err != nil {
				t.Fatal(err)
			}
			_ = first.Close()

			a, b := mk(dbk.Reopen(t)), mk(dbk.Reopen(t))
			var wg sync.WaitGroup
			var ok atomic.Int64
			for i := 0; i < 16; i++ {
				wg.Add(1)
				go func(s *identity.SQLUserStore) {
					defer wg.Done()
					if used, err := s.ConsumeBackupCode(ctx, u.ID, plain[0]); err == nil && used {
						ok.Add(1)
					}
				}([]*identity.SQLUserStore{a, b}[i%2])
			}
			wg.Wait()
			if ok.Load() != 1 {
				t.Fatalf("recovery code consumed %d times, want 1", ok.Load())
			}
			if used, err := b.ConsumeBackupCode(ctx, u.ID, plain[1]); err != nil || !used {
				t.Fatalf("second code after restart: %v, %v", used, err)
			}
		})
	}
}
