package identity_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/state/statetest"
)

// TestSQLMatrix_AllDatabases runs the entire persistence and replay contract
// across all configured SQL engines (SQLite and PostgreSQL).
func TestSQLMatrix_AllDatabases(t *testing.T) {
	for _, dbk := range statetest.SQLDatabases() {
		t.Run(dbk.Name, func(t *testing.T) {
			t.Run("user_lifecycle", func(t *testing.T) {
				testSQLMatrix_UserLifecycle(t, dbk)
			})
			t.Run("multi_tenant_isolation", func(t *testing.T) {
				testSQLMatrix_MultiTenantIsolation(t, dbk)
			})
			t.Run("session_lifecycle_and_expiry", func(t *testing.T) {
				testSQLMatrix_SessionLifecycleAndExpiry(t, dbk)
			})
			t.Run("mfa_secret_encryption", func(t *testing.T) {
				testSQLMatrix_MFASecretEncryption(t, dbk)
			})
			t.Run("backup_codes_multi_instance", func(t *testing.T) {
				testSQLMatrix_BackupCodesMultiInstance(t, dbk)
			})
			t.Run("totp_multi_instance_and_concurrency", func(t *testing.T) {
				testSQLMatrix_TOTPMultiInstanceAndConcurrency(t, dbk)
			})
			t.Run("totp_restart_durability", func(t *testing.T) {
				testSQLMatrix_TOTPRestartDurability(t, dbk)
			})
			t.Run("personal_access_tokens", func(t *testing.T) {
				testSQLMatrix_PATLifecycle(t, dbk)
			})
			t.Run("migrations_and_rollback", func(t *testing.T) {
				testSQLMatrix_MigrationsAndRollback(t, dbk)
			})
		})
	}
}

func testSQLMatrix_UserLifecycle(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}

	store, err := identity.NewSQLUserStore(db, dbk.Driver)
	if err != nil {
		t.Fatalf("NewSQLUserStore failed: %v", err)
	}

	// 1. Create user with leading/trailing spaces in email
	user := &identity.User{
		TenantID:     "ten_matrix_1",
		Email:        "  MatrixDev@Example.COM ",
		Name:         "Matrix Developer",
		PasswordHash: "matrix_hash_v1",
		Roles:        []string{"developer", "qa"},
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	if user.ID == "" {
		t.Fatal("expected CreateUser to assign an ID")
	}
	if user.Email != "matrixdev@example.com" {
		t.Errorf("expected normalized email, got %q", user.Email)
	}
	if user.Status != "active" {
		t.Errorf("expected default active status, got %q", user.Status)
	}

	// 2. Lookup by ID and Email
	byID, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if byID.Name != "Matrix Developer" || len(byID.Roles) != 2 {
		t.Errorf("unexpected user round-trip: %+v", byID)
	}

	byEmail, err := store.GetUserByEmail(ctx, "MATRIXDEV@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	if byEmail.ID != user.ID {
		t.Errorf("expected user %q, got %q", user.ID, byEmail.ID)
	}

	// 3. Update password and MFA
	if err := store.UpdatePassword(ctx, user.ID, "matrix_hash_v2"); err != nil {
		t.Fatalf("UpdatePassword failed: %v", err)
	}
	if err := store.SetMFA(ctx, user.ID, true, "JBSWY3DPEHPK3PXP"); err != nil {
		t.Fatalf("SetMFA failed: %v", err)
	}
	updated, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID after MFA: %v", err)
	}
	if updated.PasswordHash != "matrix_hash_v2" || !updated.MFAEnabled || updated.MFASecret != "JBSWY3DPEHPK3PXP" {
		t.Errorf("unexpected updated user: %+v", updated)
	}

	// 4. Update full user profile
	updated.Name = "Principal Matrix Developer"
	updated.Roles = []string{"developer", "security_admin"}
	if err := store.UpdateUser(ctx, updated); err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}
	final, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID after UpdateUser: %v", err)
	}
	if final.Name != "Principal Matrix Developer" || len(final.Roles) != 2 || final.Roles[1] != "security_admin" {
		t.Errorf("unexpected user after profile update: %+v", final)
	}

	// 5. Count and List
	count, err := store.CountUsers(ctx, "ten_matrix_1")
	if err != nil || count != 1 {
		t.Fatalf("expected count 1, got %d (err: %v)", count, err)
	}
	list, err := store.ListUsers(ctx, "ten_matrix_1", 10, 0)
	if err != nil || len(list) != 1 || list[0].ID != user.ID {
		t.Fatalf("unexpected list result: %+v (err: %v)", list, err)
	}

	// 6. Delete user
	if err := store.DeleteUser(ctx, user.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
	if _, err := store.GetUserByID(ctx, user.ID); !errors.Is(err, identity.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound after delete, got %v", err)
	}
}

func testSQLMatrix_MultiTenantIsolation(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}

	store, _ := identity.NewSQLUserStore(db, dbk.Driver)

	// User in tenant Alpha
	u1 := &identity.User{TenantID: "tenant_alpha", Email: "shared@domain.com", Name: "Alpha User"}
	if err := store.CreateUser(ctx, u1); err != nil {
		t.Fatalf("create user 1 failed: %v", err)
	}

	// User in tenant Beta with the identical email must succeed
	u2 := &identity.User{TenantID: "tenant_beta", Email: "shared@domain.com", Name: "Beta User"}
	if err := store.CreateUser(ctx, u2); err != nil {
		t.Fatalf("create user 2 with same email in tenant_beta must succeed, got %v", err)
	}

	// Duplicate within the same tenant must fail
	dup := &identity.User{TenantID: "tenant_alpha", Email: "shared@domain.com", Name: "Alpha Dup"}
	if err := store.CreateUser(ctx, dup); !errors.Is(err, identity.ErrUserAlreadyExists) {
		t.Fatalf("expected ErrUserAlreadyExists for same email within same tenant, got %v", err)
	}

	// Resolution by tenant and email
	resAlpha, err := store.GetUserByTenantAndEmail(ctx, "tenant_alpha", "shared@domain.com")
	if err != nil || resAlpha.ID != u1.ID {
		t.Fatalf("expected alpha user %s, got %+v (err: %v)", u1.ID, resAlpha, err)
	}

	resBeta, err := store.GetUserByTenantAndEmail(ctx, "tenant_beta", "shared@domain.com")
	if err != nil || resBeta.ID != u2.ID {
		t.Fatalf("expected beta user %s, got %+v (err: %v)", u2.ID, resBeta, err)
	}
}

func testSQLMatrix_SessionLifecycleAndExpiry(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}

	store, err := identity.NewSQLSessionStore(db, dbk.Driver)
	if err != nil {
		t.Fatalf("NewSQLSessionStore failed: %v", err)
	}

	// 1. Create and verify roundtrip
	sess := &identity.Session{
		UserID:    "usr_sess_1",
		TenantID:  "ten_sess_1",
		Roles:     []string{"developer", "operator"},
		ExpiresAt: time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond),
		IPAddress: "198.51.100.42",
		UserAgent: "Krewire-Agent/1.0",
	}
	if err := store.Create(ctx, sess); err != nil {
		t.Fatalf("Create session failed: %v", err)
	}
	if sess.ID == "" {
		t.Fatal("expected Create to assign a session ID")
	}

	loaded, err := store.Get(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Get session failed: %v", err)
	}
	if loaded.UserID != "usr_sess_1" || loaded.TenantID != "ten_sess_1" || len(loaded.Roles) != 2 {
		t.Errorf("unexpected session round-trip: %+v", loaded)
	}
	if loaded.IPAddress != "198.51.100.42" || loaded.UserAgent != "Krewire-Agent/1.0" {
		t.Errorf("unexpected session metadata: %+v", loaded)
	}

	// 2. Upsert behavior (re-creating same session ID updates attributes)
	sess.Roles = []string{"superadmin"}
	if err := store.Create(ctx, sess); err != nil {
		t.Fatalf("upsert session failed: %v", err)
	}
	upserted, err := store.Get(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Get after upsert failed: %v", err)
	}
	if len(upserted.Roles) != 1 || upserted.Roles[0] != "superadmin" {
		t.Errorf("expected upserted roles, got %v", upserted.Roles)
	}

	// 3. Digest at rest check (verify raw token is never written directly to database table)
	var storedID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE user_id = 'usr_sess_1'").Scan(&storedID); err != nil {
		t.Fatalf("query stored session ID failed: %v", err)
	}
	if storedID == sess.ID || storedID != identity.HashSessionID(sess.ID) {
		t.Fatalf("session ID must be stored only as digest, got %q (raw was %q)", storedID, sess.ID)
	}
	// The stored digest alone must NOT authenticate
	if _, err := store.Get(ctx, storedID); err == nil {
		t.Fatal("direct lookup using the stored database digest must fail authentication")
	}

	// 4. Expiration check
	expiredSess := &identity.Session{
		UserID:    "usr_sess_1",
		TenantID:  "ten_sess_1",
		ExpiresAt: time.Now().Add(-5 * time.Minute),
	}
	if err := store.Create(ctx, expiredSess); err != nil {
		t.Fatalf("create expired session failed: %v", err)
	}
	if _, err := store.Get(ctx, expiredSess.ID); err == nil {
		t.Fatal("expected expired session lookup to return error")
	}

	// 5. Delete and DeleteUserSessions
	if err := store.Delete(ctx, sess.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := store.Get(ctx, sess.ID); err == nil {
		t.Fatal("expected deleted session to be gone")
	}

	// Bulk user session deletion
	s2 := &identity.Session{UserID: "usr_bulk", TenantID: "ten_sess_1", ExpiresAt: time.Now().Add(time.Hour)}
	s3 := &identity.Session{UserID: "usr_bulk", TenantID: "ten_sess_1", ExpiresAt: time.Now().Add(time.Hour)}
	_ = store.Create(ctx, s2)
	_ = store.Create(ctx, s3)
	if err := store.DeleteUserSessions(ctx, "usr_bulk"); err != nil {
		t.Fatalf("DeleteUserSessions failed: %v", err)
	}
	if _, err := store.Get(ctx, s2.ID); err == nil {
		t.Fatal("expected s2 to be deleted by DeleteUserSessions")
	}
	if _, err := store.Get(ctx, s3.ID); err == nil {
		t.Fatal("expected s3 to be deleted by DeleteUserSessions")
	}
}

func testSQLMatrix_MFASecretEncryption(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}

	store, err := identity.NewSQLUserStore(db, dbk.Driver)
	if err != nil {
		t.Fatalf("NewSQLUserStore failed: %v", err)
	}

	legacyUser := &identity.User{
		TenantID:     "ten_enc",
		Email:        "legacy_enc@example.com",
		Name:         "Legacy User",
		PasswordHash: "hash",
		MFAEnabled:   true,
		MFASecret:    "JBSWY3DPEHPK3PXP",
	}
	if err := store.CreateUser(ctx, legacyUser); err != nil {
		t.Fatalf("Create legacy user: %v", err)
	}

	// Set AEAD 32-byte secret key
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := store.SetSecretKey(key); err != nil {
		t.Fatalf("SetSecretKey failed: %v", err)
	}

	// Legacy secret must still be readable before encryption migration
	gotLegacy, err := store.GetUserByID(ctx, legacyUser.ID)
	if err != nil || gotLegacy.MFASecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("legacy secret unreadable before migration: got %q (err: %v)", gotLegacy.MFASecret, err)
	}

	// Run migration to encrypt existing plaintext secrets
	n, err := store.EncryptMFASecrets(ctx)
	if err != nil || n != 1 {
		t.Fatalf("EncryptMFASecrets: n=%d err=%v", n, err)
	}
	// Migration is idempotent
	if n2, _ := store.EncryptMFASecrets(ctx); n2 != 0 {
		t.Fatalf("second EncryptMFASecrets should be no-op, rewrote %d", n2)
	}

	// Fresh user created while key is active must be sealed at rest
	freshUser := &identity.User{
		TenantID:     "ten_enc",
		Email:        "fresh_enc@example.com",
		Name:         "Fresh User",
		PasswordHash: "hash",
	}
	if err := store.CreateUser(ctx, freshUser); err != nil {
		t.Fatalf("Create fresh user: %v", err)
	}
	if err := store.SetMFA(ctx, freshUser.ID, true, "KRSXG5DJNZTQ"); err != nil {
		t.Fatalf("SetMFA for fresh user: %v", err)
	}

	// Direct DB query: verify raw secret is sealed with prefix "enc:v1:"
	rows, err := db.QueryContext(ctx, "SELECT id, mfa_secret FROM auth_users WHERE tenant_id = 'ten_enc'")
	if err != nil {
		t.Fatalf("query auth_users failed: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, secret string
		_ = rows.Scan(&id, &secret)
		if !strings.HasPrefix(secret, "enc:v1:") {
			t.Fatalf("user %s MFA secret not encrypted at rest: %q", id, secret)
		}
	}

	// Decryption verification via UserStore
	decryptedLegacy, err := store.GetUserByID(ctx, legacyUser.ID)
	if err != nil || decryptedLegacy.MFASecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("decrypted legacy secret mismatch: %q (err: %v)", decryptedLegacy.MFASecret, err)
	}
	decryptedFresh, err := store.GetUserByID(ctx, freshUser.ID)
	if err != nil || decryptedFresh.MFASecret != "KRSXG5DJNZTQ" {
		t.Fatalf("decrypted fresh secret mismatch: %q (err: %v)", decryptedFresh.MFASecret, err)
	}
}

func testSQLMatrix_BackupCodesMultiInstance(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db1 := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db1, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}
	db2 := dbk.Reopen(t)

	storeA, err := identity.NewSQLUserStore(db1, dbk.Driver)
	if err != nil {
		t.Fatalf("NewSQLUserStore A: %v", err)
	}
	storeB, err := identity.NewSQLUserStore(db2, dbk.Driver)
	if err != nil {
		t.Fatalf("NewSQLUserStore B: %v", err)
	}

	user := &identity.User{
		TenantID:     "ten_backup",
		Email:        "backup@example.com",
		Name:         "Backup User",
		PasswordHash: "hash",
	}
	if err := storeA.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	plain, hashes, err := identity.GenerateBackupCodes(2)
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	if err := storeA.SetBackupCodes(ctx, user.ID, hashes); err != nil {
		t.Fatalf("SetBackupCodes: %v", err)
	}

	// Concurrent consumption across two independent store instances sharing the DB
	var successCount atomic.Int64
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		ok, err := storeA.ConsumeBackupCode(ctx, user.ID, plain[0])
		if err == nil && ok {
			successCount.Add(1)
		}
	}()
	go func() {
		defer wg.Done()
		ok, err := storeB.ConsumeBackupCode(ctx, user.ID, plain[0])
		if err == nil && ok {
			successCount.Add(1)
		}
	}()
	wg.Wait()

	if successCount.Load() != 1 {
		t.Fatalf("expected exactly 1 multi-instance success for backup code, got %d", successCount.Load())
	}

	// Replay must fail on both instances
	if ok, _ := storeA.ConsumeBackupCode(ctx, user.ID, plain[0]); ok {
		t.Fatal("replayed backup code accepted on Store A")
	}
	if ok, _ := storeB.ConsumeBackupCode(ctx, user.ID, plain[0]); ok {
		t.Fatal("replayed backup code accepted on Store B")
	}
}

func testSQLMatrix_TOTPMultiInstanceAndConcurrency(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db1 := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db1, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}
	db2 := dbk.Reopen(t)

	storeA, _ := identity.NewSQLUserStore(db1, dbk.Driver)
	storeB, _ := identity.NewSQLUserStore(db2, dbk.Driver)

	user := &identity.User{
		TenantID:     "ten_totp_multi",
		Email:        "totp_multi@example.com",
		Name:         "TOTP Multi User",
		PasswordHash: "hash",
	}
	if err := storeA.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	step := uint64(time.Now().Unix() / 30)

	// Step 1: Sequential cross-instance replay check
	ok, err := storeA.ConsumeTOTPStep(ctx, user.ID, step)
	if err != nil || !ok {
		t.Fatalf("expected Store A consume to succeed, got ok=%v, err=%v", ok, err)
	}
	// Store B must immediately reject the same step
	ok, err = storeB.ConsumeTOTPStep(ctx, user.ID, step)
	if err != nil || ok {
		t.Fatalf("expected Store B replay to be rejected, got ok=%v, err=%v", ok, err)
	}

	// Step 2: High concurrency across two independent instances
	nextStep := step + 1
	const workersPerInstance = 20
	var successCount atomic.Int64
	var failureCount atomic.Int64
	var wg sync.WaitGroup

	for i := 0; i < workersPerInstance; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			consumed, err := storeA.ConsumeTOTPStep(ctx, user.ID, nextStep)
			if err != nil {
				t.Errorf("storeA error: %v", err)
				return
			}
			if consumed {
				successCount.Add(1)
			} else {
				failureCount.Add(1)
			}
		}()
		go func() {
			defer wg.Done()
			consumed, err := storeB.ConsumeTOTPStep(ctx, user.ID, nextStep)
			if err != nil {
				t.Errorf("storeB error: %v", err)
				return
			}
			if consumed {
				successCount.Add(1)
			} else {
				failureCount.Add(1)
			}
		}()
	}
	wg.Wait()

	totalWorkers := int64(workersPerInstance * 2)
	if successCount.Load() != 1 {
		t.Fatalf("expected exactly 1 winner across %d workers, got %d", totalWorkers, successCount.Load())
	}
	if failureCount.Load() != totalWorkers-1 {
		t.Fatalf("expected %d failures, got %d", totalWorkers-1, failureCount.Load())
	}
}

func testSQLMatrix_TOTPRestartDurability(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db1 := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db1, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}
	store1, _ := identity.NewSQLUserStore(db1, dbk.Driver)

	user := &identity.User{
		TenantID:     "ten_restart",
		Email:        "restart_user@example.com",
		Name:         "Restart User",
		PasswordHash: "hash",
	}
	if err := store1.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	step := uint64(987654321)
	ok, err := store1.ConsumeTOTPStep(ctx, user.ID, step)
	if err != nil || !ok {
		t.Fatalf("expected initial consume step %d to succeed: ok=%v, err=%v", step, ok, err)
	}

	// Close DB 1 (simulating server shutdown)
	_ = db1.Close()

	// Reopen DB 2 (simulating server restart)
	db2 := dbk.Reopen(t)
	store2, _ := identity.NewSQLUserStore(db2, dbk.Driver)

	// Replay must be rejected across reboot
	ok, err = store2.ConsumeTOTPStep(ctx, user.ID, step)
	if err != nil {
		t.Fatalf("unexpected error checking replay after restart: %v", err)
	}
	if ok {
		t.Fatal("replaying consumed TOTP step after daemon restart must be rejected")
	}

	// Next step succeeds
	ok, err = store2.ConsumeTOTPStep(ctx, user.ID, step+1)
	if err != nil || !ok {
		t.Fatalf("expected fresh step %d to succeed after restart: ok=%v, err=%v", step+1, ok, err)
	}
}

func testSQLMatrix_PATLifecycle(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db1 := dbk.Open(t)
	if err := identity.MigrateSQL(ctx, db1, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}
	db2 := dbk.Reopen(t)

	tokensA, err := identity.NewSQLTokenStore(db1, dbk.Driver)
	if err != nil {
		t.Fatalf("NewSQLTokenStore A: %v", err)
	}
	tokensB, err := identity.NewSQLTokenStore(db2, dbk.Driver)
	if err != nil {
		t.Fatalf("NewSQLTokenStore B: %v", err)
	}

	plain, pat, err := identity.GeneratePAT(ctx, "usr_pat_1", "ten_pat_1", []string{"developer", "ci"}, 24*time.Hour)
	if err != nil {
		t.Fatalf("GeneratePAT failed: %v", err)
	}

	// Create via Instance A
	if err := tokensA.Create(ctx, pat); err != nil {
		t.Fatalf("Create PAT on A failed: %v", err)
	}

	// Resolve via Instance B
	resolved, err := identity.ResolvePAT(ctx, tokensB, plain)
	if err != nil {
		t.Fatalf("ResolvePAT on B failed: %v", err)
	}
	if resolved.ID != pat.ID || resolved.UserID != "usr_pat_1" || len(resolved.Roles) != 2 {
		t.Fatalf("unexpected resolved PAT: %+v", resolved)
	}

	// Update last used via A
	if err := tokensA.UpdateLastUsed(ctx, pat.ID, time.Now().UTC()); err != nil {
		t.Fatalf("UpdateLastUsed failed: %v", err)
	}

	// Revoke via A
	if err := tokensA.Revoke(ctx, pat.ID); err != nil {
		t.Fatalf("Revoke on A failed: %v", err)
	}

	// Instance B must observe revocation immediately
	if _, err := identity.ResolvePAT(ctx, tokensB, plain); !errors.Is(err, identity.ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked on B, got %v", err)
	}
}

func testSQLMatrix_MigrationsAndRollback(t *testing.T, dbk statetest.SQLDatabase) {
	ctx := context.Background()
	db := dbk.Open(t)

	// 1. Fresh empty database migration
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("first MigrateSQL failed: %v", err)
	}

	// 2. Idempotency: multiple runs succeed without error
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("second MigrateSQL failed: %v", err)
	}
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("third MigrateSQL failed: %v", err)
	}

	// 3. Prior-version fixture: legacy plaintext session ID migration
	legacySessionID := identity.NewSessionID()
	query := "INSERT INTO auth_sessions (id, user_id, tenant_id, roles, expires_at) VALUES ($1, 'usr_prior', 'ten_prior', '[]', $2)"
	if dbk.Driver == "sqlite" {
		query = "INSERT INTO auth_sessions (id, user_id, tenant_id, roles, expires_at) VALUES (?, 'usr_prior', 'ten_prior', '[]', ?)"
	}
	if _, err := db.ExecContext(ctx, query, legacySessionID, time.Now().Add(time.Hour).UnixNano()); err != nil {
		t.Fatalf("insert legacy session failed: %v", err)
	}

	// Re-run migration, which must hash existing plaintext IDs
	if err := identity.MigrateSQL(ctx, db, dbk.Driver); err != nil {
		t.Fatalf("MigrateSQL after inserting legacy ID failed: %v", err)
	}

	// Query raw table to verify ID was migrated to digest
	var storedID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE user_id = 'usr_prior'").Scan(&storedID); err != nil {
		t.Fatalf("scan migrated session ID failed: %v", err)
	}
	if storedID != identity.HashSessionID(legacySessionID) {
		t.Fatalf("expected stored ID to be hashed (%q), got %q", identity.HashSessionID(legacySessionID), storedID)
	}

	// SessionStore should still find it via the original plaintext token
	sessionStore, _ := identity.NewSQLSessionStore(db, dbk.Driver)
	migrated, err := sessionStore.Get(ctx, legacySessionID)
	if err != nil {
		t.Fatalf("Get on migrated session failed: %v", err)
	}
	if migrated.UserID != "usr_prior" {
		t.Errorf("unexpected migrated session user: %s", migrated.UserID)
	}

	// 4. Fault injection & Transaction rollback test
	userStore, _ := identity.NewSQLUserStore(db, dbk.Driver)
	// Setting backup codes for non-existent user should fail without inserting orphaned rows
	err = userStore.SetBackupCodes(ctx, "usr_non_existent", []string{"hash1", "hash2"})
	if err == nil {
		t.Fatal("expected error setting backup codes for missing user")
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_mfa_backup_codes WHERE user_id = 'usr_non_existent'").Scan(&count); err != nil {
		t.Fatalf("count query failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 rows after rollback, got %d", count)
	}
}
