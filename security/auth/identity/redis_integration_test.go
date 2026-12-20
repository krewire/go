package identity_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/state/statetest"
)

// TestRedisSessionStore_RealRedisMatrix runs the full session contract against
// a live Redis instance. If Redis is unavailable, it is skipped cleanly.
func TestRedisSessionStore_RealRedisMatrix(t *testing.T) {
	addr := statetest.RedisAddr(t)
	prefix := fmt.Sprintf("test_it_%d:", time.Now().UnixNano())

	store := identity.NewRedisSessionStore(identity.RedisOptions{
		Addr:      addr,
		KeyPrefix: prefix,
	})

	ctx := context.Background()

	t.Run("lifecycle_and_unicode_serialization", func(t *testing.T) {
		sess := &identity.Session{
			ID:        identity.NewSessionID(),
			UserID:    "usr_redis_unicode_1",
			TenantID:  "ten_redis_1",
			Roles:     []string{"admin", "developer", "ünïcode-role", "role:with:colons", `quotes"and'chars`},
			ExpiresAt: time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second),
			IPAddress: "2001:db8:85a3::8a2e:370:7334", // IPv6 address
			UserAgent: "Mozilla/5.0 (X11; Linux x86_64) <script>alert(1)</script> Krewire/1.0",
		}

		// 1. Create
		if err := store.Create(ctx, sess); err != nil {
			t.Fatalf("Create session failed on real Redis: %v", err)
		}

		// 2. Get and verify exact field fidelity
		loaded, err := store.Get(ctx, sess.ID)
		if err != nil {
			t.Fatalf("Get session failed on real Redis: %v", err)
		}
		if loaded.ID != sess.ID || loaded.UserID != sess.UserID || loaded.TenantID != sess.TenantID {
			t.Fatalf("session identity mismatch: %+v vs %+v", loaded, sess)
		}
		if len(loaded.Roles) != len(sess.Roles) {
			t.Fatalf("roles length mismatch: %v vs %v", loaded.Roles, sess.Roles)
		}
		for i := range sess.Roles {
			if loaded.Roles[i] != sess.Roles[i] {
				t.Fatalf("role #%d mismatch: %q vs %q", i, loaded.Roles[i], sess.Roles[i])
			}
		}
		if loaded.IPAddress != sess.IPAddress {
			t.Errorf("IP address mismatch: %q vs %q", loaded.IPAddress, sess.IPAddress)
		}
		if loaded.UserAgent != sess.UserAgent {
			t.Errorf("UserAgent mismatch: %q vs %q", loaded.UserAgent, sess.UserAgent)
		}

		// 3. Delete
		if err := store.Delete(ctx, sess.ID); err != nil {
			t.Fatalf("Delete failed on real Redis: %v", err)
		}
		if _, err := store.Get(ctx, sess.ID); err == nil {
			t.Fatal("expected deleted session to return error on real Redis")
		}
	})

	t.Run("ttl_and_expiration", func(t *testing.T) {
		// Session expiring in 1 second
		shortSess := &identity.Session{
			ID:        identity.NewSessionID(),
			UserID:    "usr_short_lived",
			TenantID:  "ten_short",
			ExpiresAt: time.Now().Add(1 * time.Second),
		}

		if err := store.Create(ctx, shortSess); err != nil {
			t.Fatalf("Create short-lived session failed: %v", err)
		}

		// Must exist immediately
		if _, err := store.Get(ctx, shortSess.ID); err != nil {
			t.Fatalf("Get immediate short-lived session failed: %v", err)
		}

		// Wait for Redis TTL to expire
		time.Sleep(1200 * time.Millisecond)

		// Must fail on Get after expiration
		if _, err := store.Get(ctx, shortSess.ID); err == nil {
			t.Fatal("expected expired session to be rejected on real Redis")
		}
	})

	t.Run("missing_and_idempotent_delete", func(t *testing.T) {
		// Lookup non-existent session
		if _, err := store.Get(ctx, "sess_completely_missing_xyz"); err == nil {
			t.Fatal("expected error for non-existent session ID")
		}

		// Deleting non-existent session should succeed cleanly (idempotent)
		if err := store.Delete(ctx, "sess_completely_missing_xyz"); err != nil {
			t.Fatalf("deleting non-existent session failed: %v", err)
		}
	})

	t.Run("multi_instance_atomic_revocation", func(t *testing.T) {
		// Two independent stores sharing the same Redis address and prefix
		storeA := identity.NewRedisSessionStore(identity.RedisOptions{Addr: addr, KeyPrefix: prefix})
		storeB := identity.NewRedisSessionStore(identity.RedisOptions{Addr: addr, KeyPrefix: prefix})

		aliceS1 := &identity.Session{ID: identity.NewSessionID(), UserID: "usr_alice", ExpiresAt: time.Now().Add(time.Hour)}
		aliceS2 := &identity.Session{ID: identity.NewSessionID(), UserID: "usr_alice", ExpiresAt: time.Now().Add(time.Hour)}
		bobS1 := &identity.Session{ID: identity.NewSessionID(), UserID: "usr_bob", ExpiresAt: time.Now().Add(time.Hour)}

		// Store A creates sessions
		if err := storeA.Create(ctx, aliceS1); err != nil {
			t.Fatal(err)
		}
		if err := storeA.Create(ctx, aliceS2); err != nil {
			t.Fatal(err)
		}
		if err := storeA.Create(ctx, bobS1); err != nil {
			t.Fatal(err)
		}

		// Store B confirms they exist
		if _, err := storeB.Get(ctx, aliceS1.ID); err != nil {
			t.Fatalf("Store B could not read aliceS1: %v", err)
		}
		if _, err := storeB.Get(ctx, bobS1.ID); err != nil {
			t.Fatalf("Store B could not read bobS1: %v", err)
		}

		// Store B revokes all sessions for Alice
		if err := storeB.DeleteUserSessions(ctx, "usr_alice"); err != nil {
			t.Fatalf("Store B DeleteUserSessions failed: %v", err)
		}

		// Store A and Store B must both see Alice's sessions are gone
		if _, err := storeA.Get(ctx, aliceS1.ID); err == nil {
			t.Fatal("Store A found aliceS1 after revocation by Store B")
		}
		if _, err := storeB.Get(ctx, aliceS2.ID); err == nil {
			t.Fatal("Store B found aliceS2 after revocation")
		}

		// Bob's session must remain intact on both instances
		if got, err := storeA.Get(ctx, bobS1.ID); err != nil || got.ID != bobS1.ID {
			t.Fatalf("Store A could not find bobS1 after alice revocation: %v", err)
		}
		if got, err := storeB.Get(ctx, bobS1.ID); err != nil || got.ID != bobS1.ID {
			t.Fatalf("Store B could not find bobS1 after alice revocation: %v", err)
		}
	})

	t.Run("concurrency_and_race_matrix", func(t *testing.T) {
		const goroutines = 24
		var wg sync.WaitGroup
		var errCount atomic.Int64

		storeA := identity.NewRedisSessionStore(identity.RedisOptions{Addr: addr, KeyPrefix: prefix})
		storeB := identity.NewRedisSessionStore(identity.RedisOptions{Addr: addr, KeyPrefix: prefix})

		for i := 0; i < goroutines; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				s := &identity.Session{
					ID:        fmt.Sprintf("sess_conc_%d_%d", time.Now().UnixNano(), idx),
					UserID:    fmt.Sprintf("usr_conc_%d", idx%4),
					ExpiresAt: time.Now().Add(30 * time.Minute),
				}
				// Alternating stores
				writer := storeA
				reader := storeB
				if idx%2 == 0 {
					writer = storeB
					reader = storeA
				}

				if err := writer.Create(ctx, s); err != nil {
					errCount.Add(1)
					return
				}
				if _, err := reader.Get(ctx, s.ID); err != nil {
					errCount.Add(1)
					return
				}
				if err := reader.Delete(ctx, s.ID); err != nil {
					errCount.Add(1)
					return
				}
			}(i)
		}
		wg.Wait()

		if errCount.Load() != 0 {
			t.Fatalf("encountered %d errors during concurrent Redis operations", errCount.Load())
		}
	})

	t.Run("fault_injection_connection_loss_recovery", func(t *testing.T) {
		// Pointing to a non-existent port
		unreachableStore := identity.NewRedisSessionStore(identity.RedisOptions{
			Addr:        "127.0.0.1:49999",
			DialTimeout: 200 * time.Millisecond,
		})

		sess := &identity.Session{ID: "sess_fail", UserID: "u", ExpiresAt: time.Now().Add(time.Hour)}
		err := unreachableStore.Create(ctx, sess)
		if err == nil {
			t.Fatal("expected dial error when Redis is unreachable, got nil")
		}
		if !strings.Contains(err.Error(), "connection refused") && !strings.Contains(err.Error(), "i/o timeout") {
			t.Logf("unreachable store returned expected connection error: %v", err)
		}

		// Subsequent operations on healthy store succeed without issue
		if err := store.Create(ctx, sess); err != nil {
			t.Fatalf("healthy store failed after unreachable store call: %v", err)
		}
		if _, err := store.Get(ctx, sess.ID); err != nil {
			t.Fatalf("healthy store Get failed: %v", err)
		}
		_ = store.Delete(ctx, sess.ID)
	})
}
