package identity_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "pkg.krewire.com/go/data/db/sqlite"
	"pkg.krewire.com/go/security/auth/identity"
)

func TestMemoryUserStore_TOTPReplay(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryUserStore()

	user := &identity.User{
		ID:       "usr_totp_mem",
		TenantID: "ten_test",
		Email:    "totp_mem@example.com",
		Name:     "TOTP Tester",
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	currStep := uint64(time.Now().Unix() / 30)
	prevStep := currStep - 1
	nextStep := currStep + 1

	// 1. Current step: first use succeeds
	ok, err := store.ConsumeTOTPStep(ctx, user.ID, currStep)
	if err != nil || !ok {
		t.Fatalf("expected current step %d to be consumed, got ok=%v, err=%v", currStep, ok, err)
	}

	// 2. Current step replay: must be rejected
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, currStep)
	if err != nil || ok {
		t.Fatalf("expected current step %d replay to be rejected, got ok=%v, err=%v", currStep, ok, err)
	}

	// 3. Previous step (clock-skew backward tolerance): first use succeeds
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, prevStep)
	if err != nil || !ok {
		t.Fatalf("expected previous step %d to be consumed, got ok=%v, err=%v", prevStep, ok, err)
	}

	// 4. Previous step replay: must be rejected
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, prevStep)
	if err != nil || ok {
		t.Fatalf("expected previous step %d replay to be rejected, got ok=%v, err=%v", prevStep, ok, err)
	}

	// 5. Next step (clock-skew forward tolerance): first use succeeds
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, nextStep)
	if err != nil || !ok {
		t.Fatalf("expected next step %d to be consumed, got ok=%v, err=%v", nextStep, ok, err)
	}

	// 6. Next step replay: must be rejected
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, nextStep)
	if err != nil || ok {
		t.Fatalf("expected next step %d replay to be rejected, got ok=%v, err=%v", nextStep, ok, err)
	}

	// 7. Unknown user returns error
	_, err = store.ConsumeTOTPStep(ctx, "usr_unknown", currStep)
	if err == nil {
		t.Fatal("expected error for non-existent user")
	}
}

func TestMemoryUserStore_ConcurrentTOTPConsumption(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryUserStore()

	user := &identity.User{
		ID:       "usr_totp_conc_mem",
		TenantID: "ten_test",
		Email:    "conc_mem@example.com",
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	testStep := uint64(time.Now().Unix() / 30)
	const concurrency = 25

	var successCount int64
	var failureCount int64
	var wg sync.WaitGroup
	wg.Add(concurrency)

	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			consumed, err := store.ConsumeTOTPStep(ctx, user.ID, testStep)
			if err != nil {
				t.Errorf("unexpected error during concurrent consume: %v", err)
				return
			}
			if consumed {
				atomic.AddInt64(&successCount, 1)
			} else {
				atomic.AddInt64(&failureCount, 1)
			}
		}()
	}
	wg.Wait()

	if successCount != 1 {
		t.Fatalf("expected exactly 1 concurrent success, got %d", successCount)
	}
	if failureCount != concurrency-1 {
		t.Fatalf("expected %d rejected replays, got %d", concurrency-1, failureCount)
	}
}

func TestSQLUserStore_TOTPReplay(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	store, err := identity.NewSQLUserStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLUserStore failed: %v", err)
	}

	user := &identity.User{
		ID:           "usr_totp_sql",
		TenantID:     "ten_test",
		Email:        "totp_sql@example.com",
		Name:         "SQL TOTP Tester",
		PasswordHash: "dummy_hash",
		Status:       "active",
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	currStep := uint64(time.Now().Unix() / 30)
	prevStep := currStep - 1
	nextStep := currStep + 1

	// Current step
	ok, err := store.ConsumeTOTPStep(ctx, user.ID, currStep)
	if err != nil || !ok {
		t.Fatalf("expected current step %d to be consumed, got ok=%v, err=%v", currStep, ok, err)
	}
	// Replay current step
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, currStep)
	if err != nil || ok {
		t.Fatalf("expected current step %d replay to be rejected, got ok=%v, err=%v", currStep, ok, err)
	}

	// Previous step (backward tolerance)
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, prevStep)
	if err != nil || !ok {
		t.Fatalf("expected previous step %d to be consumed, got ok=%v, err=%v", prevStep, ok, err)
	}
	// Replay previous step
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, prevStep)
	if err != nil || ok {
		t.Fatalf("expected previous step %d replay to be rejected, got ok=%v, err=%v", prevStep, ok, err)
	}

	// Next step (forward tolerance)
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, nextStep)
	if err != nil || !ok {
		t.Fatalf("expected next step %d to be consumed, got ok=%v, err=%v", nextStep, ok, err)
	}
	// Replay next step
	ok, err = store.ConsumeTOTPStep(ctx, user.ID, nextStep)
	if err != nil || ok {
		t.Fatalf("expected next step %d replay to be rejected, got ok=%v, err=%v", nextStep, ok, err)
	}

	// Unknown user error
	_, err = store.ConsumeTOTPStep(ctx, "usr_unknown_sql", currStep)
	if err == nil {
		t.Fatal("expected error for non-existent user")
	}
}

func TestSQLUserStore_ConcurrentTOTPConsumption(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	store, err := identity.NewSQLUserStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLUserStore failed: %v", err)
	}

	user := &identity.User{
		ID:           "usr_totp_conc_sql",
		TenantID:     "ten_test",
		Email:        "conc_sql@example.com",
		Name:         "Concurrent SQL",
		PasswordHash: "dummy_hash",
		Status:       "active",
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	testStep := uint64(time.Now().Unix() / 30)
	const concurrency = 20

	var successCount int64
	var failureCount int64
	var wg sync.WaitGroup
	wg.Add(concurrency)

	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			consumed, err := store.ConsumeTOTPStep(ctx, user.ID, testStep)
			if err != nil {
				t.Errorf("unexpected error during concurrent SQL consume: %v", err)
				return
			}
			if consumed {
				atomic.AddInt64(&successCount, 1)
			} else {
				atomic.AddInt64(&failureCount, 1)
			}
		}()
	}
	wg.Wait()

	if successCount != 1 {
		t.Fatalf("expected exactly 1 concurrent success in SQL, got %d", successCount)
	}
	if failureCount != concurrency-1 {
		t.Fatalf("expected %d rejected replays in SQL, got %d", concurrency-1, failureCount)
	}
}

func TestSQLUserStore_TOTPReplayPersistenceAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "totp_restart.db")

	// Phase 1: Open DB, migrate, create user, consume step S
	db1, err := sql.Open(sqlTestDriver, dbPath)
	if err != nil {
		t.Fatalf("sql.Open db1: %v", err)
	}
	if err := identity.MigrateSQL(ctx, db1, sqlTestDriver); err != nil {
		t.Fatalf("MigrateSQL db1: %v", err)
	}
	store1, err := identity.NewSQLUserStore(db1, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLUserStore store1: %v", err)
	}

	user := &identity.User{
		ID:           "usr_totp_restart",
		TenantID:     "ten_test",
		Email:        "restart@example.com",
		Name:         "Restart Tester",
		PasswordHash: "dummy_hash",
		Status:       "active",
	}
	if err := store1.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser store1: %v", err)
	}

	step := uint64(12345678)
	ok, err := store1.ConsumeTOTPStep(ctx, user.ID, step)
	if err != nil || !ok {
		t.Fatalf("expected initial consume step %d to succeed: ok=%v, err=%v", step, ok, err)
	}

	// Close DB 1 (simulating server shutdown)
	if err := db1.Close(); err != nil {
		t.Fatalf("db1.Close failed: %v", err)
	}

	// Phase 2: Open DB 2 from the same file (simulating server startup / reboot)
	db2, err := sql.Open(sqlTestDriver, dbPath)
	if err != nil {
		t.Fatalf("sql.Open db2: %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })

	store2, err := identity.NewSQLUserStore(db2, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLUserStore store2: %v", err)
	}

	// Replay attempt across restart must be rejected!
	ok, err = store2.ConsumeTOTPStep(ctx, user.ID, step)
	if err != nil {
		t.Fatalf("unexpected error checking persisted replay: %v", err)
	}
	if ok {
		t.Fatalf("expected replaying step %d after daemon restart to be rejected, but it succeeded!", step)
	}

	// A new, fresh step must still succeed
	ok, err = store2.ConsumeTOTPStep(ctx, user.ID, step+1)
	if err != nil || !ok {
		t.Fatalf("expected fresh step %d after restart to succeed: ok=%v, err=%v", step+1, ok, err)
	}
}

func TestSQLUserStore_StoreErrorHandling(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	store, err := identity.NewSQLUserStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLUserStore: %v", err)
	}

	// Close DB to simulate database failure / network disconnect
	_ = db.Close()

	_, err = store.ConsumeTOTPStep(ctx, "usr_any", 12345)
	if err == nil {
		t.Fatal("expected error when DB is closed, got nil")
	}
}
