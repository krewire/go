package state_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/state"
	"pkg.krewire.com/go/security/auth/state/statetest"
)

func TestMain(m *testing.M) {
	code := m.Run()
	statetest.Stop()
	os.Exit(code)
}

// TestStoreContract runs the shared behaviour suite against every backend.
func TestStoreContract(t *testing.T) {
	for _, b := range statetest.Backends() {
		t.Run(b.Name, func(t *testing.T) { runContract(t, b) })
	}
}

func runContract(t *testing.T, b statetest.Backend) {
	ctx := context.Background()
	// Redis expiry runs on the server clock, so windows are kept short and
	// time is advanced by sleeping.
	window := 300 * time.Millisecond

	t.Run("counter window", func(t *testing.T) {
		s := b.Open(t)
		for i := int64(1); i <= 3; i++ {
			n, ttl, err := s.Incr(ctx, "rl:a", window)
			if err != nil || n != i || ttl <= 0 || ttl > window {
				t.Fatalf("Incr #%d = %d, %v, %v", i, n, ttl, err)
			}
		}
		if n, ttl, err := s.Count(ctx, "rl:a"); err != nil || n != 3 || ttl <= 0 {
			t.Fatalf("Count = %d, %v, %v", n, ttl, err)
		}
		if n, _, _ := s.Count(ctx, "rl:other"); n != 0 {
			t.Fatalf("unrelated key counted %d", n)
		}
		b.Advance(t, window+100*time.Millisecond)
		if n, _, err := s.Count(ctx, "rl:a"); err != nil || n != 0 {
			t.Fatalf("Count after window = %d, %v", n, err)
		}
		if n, _, err := s.Incr(ctx, "rl:a", window); err != nil || n != 1 {
			t.Fatalf("Incr after window = %d, %v (window must restart)", n, err)
		}
		if err := s.Delete(ctx, "rl:a"); err != nil {
			t.Fatal(err)
		}
		if n, _, _ := s.Count(ctx, "rl:a"); n != 0 {
			t.Fatalf("Count after Delete = %d", n)
		}
	})

	t.Run("claim once", func(t *testing.T) {
		s := b.Open(t)
		if ok, err := s.ClaimOnce(ctx, "saml:x", window); err != nil || !ok {
			t.Fatalf("first claim = %v, %v", ok, err)
		}
		if ok, err := s.ClaimOnce(ctx, "saml:x", window); err != nil || ok {
			t.Fatalf("second claim = %v, %v", ok, err)
		}
		if ok, _ := s.ClaimOnce(ctx, "saml:y", window); !ok {
			t.Fatal("independent key refused")
		}
		b.Advance(t, window+100*time.Millisecond)
		if ok, err := s.ClaimOnce(ctx, "saml:x", window); err != nil || !ok {
			t.Fatalf("claim after expiry = %v, %v", ok, err)
		}
	})

	t.Run("kv put get take", func(t *testing.T) {
		s := b.Open(t)
		if _, err := s.Get(ctx, "kv:missing"); !errors.Is(err, state.ErrNotFound) {
			t.Fatalf("Get missing = %v", err)
		}
		val := `{"user":"u1","note":"ünïcode & <markup>"}`
		if err := s.Put(ctx, "kv:a", val, window); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Get(ctx, "kv:a"); err != nil || got != val {
			t.Fatalf("Get = %q, %v", got, err)
		}
		if err := s.Put(ctx, "kv:a", "v2", window); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Take(ctx, "kv:a"); err != nil || got != "v2" {
			t.Fatalf("Take = %q, %v", got, err)
		}
		if _, err := s.Take(ctx, "kv:a"); !errors.Is(err, state.ErrNotFound) {
			t.Fatalf("second Take = %v", err)
		}
		if err := s.Put(ctx, "kv:b", "x", window); err != nil {
			t.Fatal(err)
		}
		if err := s.Delete(ctx, "kv:b"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get(ctx, "kv:b"); !errors.Is(err, state.ErrNotFound) {
			t.Fatalf("Get after Delete = %v", err)
		}
		if err := s.Put(ctx, "kv:c", "x", window); err != nil {
			t.Fatal(err)
		}
		b.Advance(t, window+100*time.Millisecond)
		if _, err := s.Get(ctx, "kv:c"); !errors.Is(err, state.ErrNotFound) {
			t.Fatalf("Get after expiry = %v", err)
		}
		if _, err := s.Take(ctx, "kv:c"); !errors.Is(err, state.ErrNotFound) {
			t.Fatalf("Take after expiry = %v", err)
		}
	})

	t.Run("atomic across replicas", func(t *testing.T) {
		a := b.Open(t)
		peer := b.Peer(t)
		stores := []state.Store{a, peer}
		const workers = 16
		var (
			wg            sync.WaitGroup
			claims, takes atomic.Int64
			errMu         sync.Mutex
			firstErr      error
			recordErr     = func(err error) {
				errMu.Lock()
				defer errMu.Unlock()
				if firstErr == nil {
					firstErr = err
				}
			}
		)
		if err := a.Put(ctx, "kv:once", "secret", time.Minute); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(s state.Store) {
				defer wg.Done()
				if _, _, err := s.Incr(ctx, "rl:shared", time.Minute); err != nil {
					recordErr(err)
				}
				if ok, err := s.ClaimOnce(ctx, "saml:shared", time.Minute); err != nil {
					recordErr(err)
				} else if ok {
					claims.Add(1)
				}
				if _, err := s.Take(ctx, "kv:once"); err == nil {
					takes.Add(1)
				} else if !errors.Is(err, state.ErrNotFound) {
					recordErr(err)
				}
			}(stores[i%2])
		}
		wg.Wait()
		if firstErr != nil {
			t.Fatal(firstErr)
		}
		if n, _, _ := peer.Count(ctx, "rl:shared"); n != workers {
			t.Errorf("shared counter = %d, want %d", n, workers)
		}
		if claims.Load() != 1 {
			t.Errorf("%d concurrent claims succeeded, want 1", claims.Load())
		}
		if takes.Load() != 1 {
			t.Errorf("%d concurrent takes succeeded, want 1", takes.Load())
		}
	})
}

func TestMemory_SweepsExpiredEntries(t *testing.T) {
	c := statetest.NewClock()
	m := state.NewMemory()
	m.SetClock(c.Now)
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		_ = m.Put(ctx, fmt.Sprintf("k%d", i), "v", time.Second)
	}
	c.Advance(2 * time.Minute)
	_ = m.Put(ctx, "fresh", "v", time.Minute)
	if n := m.Len(); n != 1 {
		t.Fatalf("expected expired entries to be swept, %d remain", n)
	}
}

func TestParseRedisURL(t *testing.T) {
	cases := map[string]state.RedisOptions{
		"redis://localhost":                   {Addr: "localhost:6379"},
		"redis://:pw@10.0.0.1:6380/2":         {Addr: "10.0.0.1:6380", Password: "pw", DB: 2},
		"redis://user:pw@cache.internal:6379": {Addr: "cache.internal:6379", Username: "user", Password: "pw"},
		"redis://pw@cache.internal":           {Addr: "cache.internal:6379", Password: "pw"},
	}
	for raw, want := range cases {
		got, err := state.ParseRedisURL(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got.Addr != want.Addr || got.Password != want.Password || got.Username != want.Username || got.DB != want.DB || got.TLS != nil {
			t.Errorf("%s: got %+v, want %+v", raw, got, want)
		}
	}
	tlsOpts, err := state.ParseRedisURL("rediss://cache.example.com:6380")
	if err != nil || tlsOpts.TLS == nil || tlsOpts.TLS.ServerName != "cache.example.com" {
		t.Fatalf("rediss: %+v, %v", tlsOpts, err)
	}
	for _, bad := range []string{"http://x", "redis://", "redis://h/x"} {
		if _, err := state.ParseRedisURL(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
