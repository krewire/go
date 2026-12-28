package identity_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "pkg.krewire.com/go/data/db/sqlite"
	"pkg.krewire.com/go/security/auth/identity"
)

const sqlTestDriver = "sqlite"

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open(sqlTestDriver, ":memory:")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	// modernc's :memory: database is per-connection, so the pool must hold a
	// single connection for the schema to stay visible.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	if err := identity.MigrateSQL(context.Background(), db, sqlTestDriver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}
	return db
}

func TestSQLUserStore_Lifecycle(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	store, err := identity.NewSQLUserStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLUserStore failed: %v", err)
	}

	user := &identity.User{
		TenantID:     "ten_1",
		Email:        "  Developer@Example.COM ",
		Name:         "Developer",
		PasswordHash: "hash_v1",
		Roles:        []string{"developer"},
	}
	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	if user.ID == "" {
		t.Fatal("expected CreateUser to assign an ID")
	}
	if user.Email != "developer@example.com" {
		t.Errorf("expected normalised email, got %q", user.Email)
	}
	if user.Status != "active" {
		t.Errorf("expected default active status, got %q", user.Status)
	}

	byID, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if byID.Name != "Developer" || len(byID.Roles) != 1 || byID.Roles[0] != "developer" {
		t.Errorf("unexpected user round-trip: %+v", byID)
	}
	if byID.CreatedAt.IsZero() {
		t.Error("expected created_at to round-trip")
	}

	byEmail, err := store.GetUserByEmail(ctx, "DEVELOPER@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	if byEmail.ID != user.ID {
		t.Errorf("expected user %q, got %q", user.ID, byEmail.ID)
	}

	if err := store.UpdatePassword(ctx, user.ID, "hash_v2"); err != nil {
		t.Fatalf("UpdatePassword failed: %v", err)
	}
	if err := store.SetMFA(ctx, user.ID, true, "SECRET"); err != nil {
		t.Fatalf("SetMFA failed: %v", err)
	}
	updated, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if updated.PasswordHash != "hash_v2" || !updated.MFAEnabled || updated.MFASecret != "SECRET" {
		t.Errorf("unexpected updated user: %+v", updated)
	}

	updated.Name = "Senior Developer"
	updated.Roles = []string{"developer", "org_admin"}
	if err := store.UpdateUser(ctx, updated); err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}
	final, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if final.Name != "Senior Developer" || len(final.Roles) != 2 {
		t.Errorf("unexpected user after update: %+v", final)
	}
}

func TestSQLUserStore_Errors(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	store, _ := identity.NewSQLUserStore(db, sqlTestDriver)

	first := &identity.User{TenantID: "ten_1", Email: "a@example.com", Name: "A"}
	if err := store.CreateUser(ctx, first); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	t.Run("duplicate email", func(t *testing.T) {
		dup := &identity.User{TenantID: "ten_1", Email: "A@example.com", Name: "A2"}
		if err := store.CreateUser(ctx, dup); !errors.Is(err, identity.ErrUserAlreadyExists) {
			t.Fatalf("expected ErrUserAlreadyExists, got %v", err)
		}
	})

	t.Run("duplicate email on update", func(t *testing.T) {
		second := &identity.User{TenantID: "ten_1", Email: "b@example.com", Name: "B"}
		if err := store.CreateUser(ctx, second); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		second.Email = "a@example.com"
		if err := store.UpdateUser(ctx, second); !errors.Is(err, identity.ErrUserAlreadyExists) {
			t.Fatalf("expected ErrUserAlreadyExists, got %v", err)
		}
	})

	t.Run("unknown user", func(t *testing.T) {
		if _, err := store.GetUserByID(ctx, "usr_missing"); !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("expected ErrUserNotFound, got %v", err)
		}
		if _, err := store.GetUserByEmail(ctx, "missing@example.com"); !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("expected ErrUserNotFound, got %v", err)
		}
		if err := store.UpdatePassword(ctx, "usr_missing", "hash"); !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("expected ErrUserNotFound, got %v", err)
		}
		if err := store.SetMFA(ctx, "usr_missing", true, "X"); !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("expected ErrUserNotFound, got %v", err)
		}
		if err := store.UpdateUser(ctx, &identity.User{ID: "usr_missing", Email: "x@example.com"}); !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("expected ErrUserNotFound, got %v", err)
		}
	})
}

func TestSQLSessionStore_Lifecycle(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	store, err := identity.NewSQLSessionStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLSessionStore failed: %v", err)
	}

	session := &identity.Session{
		UserID:    "usr_1",
		TenantID:  "ten_1",
		Roles:     []string{"developer"},
		ExpiresAt: time.Now().Add(time.Hour).UTC().Truncate(time.Nanosecond),
		IPAddress: "203.0.113.10",
		UserAgent: "kiw/0.1.0",
	}
	if err := store.Create(ctx, session); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if session.ID == "" {
		t.Fatal("expected Create to assign a session ID")
	}

	loaded, err := store.Get(ctx, session.ID)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if loaded.UserID != "usr_1" || loaded.TenantID != "ten_1" || len(loaded.Roles) != 1 {
		t.Errorf("unexpected session round-trip: %+v", loaded)
	}
	if !loaded.ExpiresAt.Equal(session.ExpiresAt) {
		t.Errorf("expected expiry %v, got %v", session.ExpiresAt, loaded.ExpiresAt)
	}
	if loaded.IPAddress != "203.0.113.10" || loaded.UserAgent != "kiw/0.1.0" {
		t.Errorf("unexpected session metadata: %+v", loaded)
	}

	// Re-creating the same ID must upsert instead of failing.
	session.Roles = []string{"developer", "viewer"}
	if err := store.Create(ctx, session); err != nil {
		t.Fatalf("upsert failed: %v", err)
	}
	reloaded, err := store.Get(ctx, session.ID)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if len(reloaded.Roles) != 2 {
		t.Errorf("expected roles to be replaced on upsert, got %v", reloaded.Roles)
	}

	second := &identity.Session{UserID: "usr_1", TenantID: "ten_1", ExpiresAt: time.Now().Add(time.Hour)}
	if err := store.Create(ctx, second); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if err := store.DeleteUserSessions(ctx, "usr_1"); err != nil {
		t.Fatalf("DeleteUserSessions failed: %v", err)
	}
	if _, err := store.Get(ctx, session.ID); err == nil {
		t.Error("expected sessions to be deleted for the user")
	}

	third := &identity.Session{UserID: "usr_2", TenantID: "ten_1", ExpiresAt: time.Now().Add(time.Hour)}
	if err := store.Create(ctx, third); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if err := store.Delete(ctx, third.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := store.Get(ctx, third.ID); err == nil {
		t.Error("expected deleted session to be gone")
	}
}

func TestSQLSessionStore_ExpiredAndMissing(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	store, _ := identity.NewSQLSessionStore(db, sqlTestDriver)

	expired := &identity.Session{
		UserID:    "usr_1",
		TenantID:  "ten_1",
		ExpiresAt: time.Now().Add(-time.Minute),
	}
	if err := store.Create(ctx, expired); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if _, err := store.Get(ctx, expired.ID); err == nil {
		t.Error("expected expired session lookup to fail")
	}
	if _, err := store.Get(ctx, "session_missing"); err == nil {
		t.Error("expected unknown session lookup to fail")
	}
}

func TestSQLStores_PersistAcrossReconnect(t *testing.T) {
	ctx := context.Background()
	dsn := filepath.Join(t.TempDir(), "identity.db")

	db, err := sql.Open(sqlTestDriver, dsn)
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	if err := identity.MigrateSQL(ctx, db, sqlTestDriver); err != nil {
		t.Fatalf("MigrateSQL failed: %v", err)
	}
	// Migrations must be idempotent.
	if err := identity.MigrateSQL(ctx, db, sqlTestDriver); err != nil {
		t.Fatalf("second MigrateSQL failed: %v", err)
	}

	users, _ := identity.NewSQLUserStore(db, sqlTestDriver)
	sessions, _ := identity.NewSQLSessionStore(db, sqlTestDriver)

	user := &identity.User{TenantID: "ten_1", Email: "persist@example.com", Name: "Persist"}
	if err := users.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	session := &identity.Session{UserID: user.ID, TenantID: "ten_1", ExpiresAt: time.Now().Add(time.Hour)}
	if err := sessions.Create(ctx, session); err != nil {
		t.Fatalf("Create session failed: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	reopened, err := sql.Open(sqlTestDriver, dsn)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer reopened.Close()

	reopenedUsers, _ := identity.NewSQLUserStore(reopened, sqlTestDriver)
	reopenedSessions, _ := identity.NewSQLSessionStore(reopened, sqlTestDriver)

	storedUser, err := reopenedUsers.GetUserByEmail(ctx, "persist@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail after reconnect failed: %v", err)
	}
	if storedUser.ID != user.ID {
		t.Errorf("expected user %q, got %q", user.ID, storedUser.ID)
	}
	if _, err := reopenedSessions.Get(ctx, session.ID); err != nil {
		t.Fatalf("session did not survive reconnect: %v", err)
	}
}

func TestNewSQLStores_ValidateDriver(t *testing.T) {
	db, err := sql.Open(sqlTestDriver, ":memory:")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	defer db.Close()

	if _, err := identity.NewSQLUserStore(db, "mysql"); err == nil {
		t.Error("expected unsupported driver to be rejected for users")
	}
	if _, err := identity.NewSQLSessionStore(db, "cassandra"); err == nil {
		t.Error("expected unsupported driver to be rejected for sessions")
	}
	if _, err := identity.NewSQLUserStore(nil, sqlTestDriver); err == nil {
		t.Error("expected nil database handle to be rejected")
	}

	for _, driver := range []string{"sqlite", "sqlite3", "postgres", "postgresql", "pgx"} {
		if _, err := identity.NewSQLUserStore(db, driver); err != nil {
			t.Errorf("expected driver %q to be supported: %v", driver, err)
		}
	}
}

func TestSQLStore_MultiTenant(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	userStore, _ := identity.NewSQLUserStore(db, sqlTestDriver)
	sessionStore, _ := identity.NewSQLSessionStore(db, sqlTestDriver)

	// User 1 in tenant_a
	user1 := &identity.User{
		TenantID: "tenant_a",
		Email:    "alice@company.com",
		Name:     "Alice Org A",
	}
	if err := userStore.CreateUser(ctx, user1); err != nil {
		t.Fatalf("create user 1 failed: %v", err)
	}

	// User 2 with identical email in tenant_b (multi-tenant support)
	user2 := &identity.User{
		TenantID: "tenant_b",
		Email:    "alice@company.com",
		Name:     "Alice Org B",
	}
	if err := userStore.CreateUser(ctx, user2); err != nil {
		t.Fatalf("create user 2 with same email in tenant_b should succeed, got: %v", err)
	}

	// Duplicate within the same tenant must fail
	userDup := &identity.User{
		TenantID: "tenant_a",
		Email:    "alice@company.com",
		Name:     "Alice Duplicate",
	}
	if err := userStore.CreateUser(ctx, userDup); !errors.Is(err, identity.ErrUserAlreadyExists) {
		t.Fatalf("expected ErrUserAlreadyExists for same email within same tenant, got: %v", err)
	}

	// Verify GetUserByTenantAndEmail resolves correct user per tenant
	resA, err := userStore.GetUserByTenantAndEmail(ctx, "tenant_a", "alice@company.com")
	if err != nil || resA.ID != user1.ID {
		t.Fatalf("expected user 1 for tenant_a, got %v (err: %v)", resA, err)
	}

	resB, err := userStore.GetUserByTenantAndEmail(ctx, "tenant_b", "alice@company.com")
	if err != nil || resB.ID != user2.ID {
		t.Fatalf("expected user 2 for tenant_b, got %v (err: %v)", resB, err)
	}

	// Create sessions for both tenants
	sessA := &identity.Session{
		ID:        "sess_a",
		UserID:    user1.ID,
		TenantID:  "tenant_a",
		ExpiresAt: time.Now().Add(1 * time.Hour),
	}
	if err := sessionStore.Create(ctx, sessA); err != nil {
		t.Fatalf("create session A failed: %v", err)
	}

	sessB := &identity.Session{
		ID:        "sess_b",
		UserID:    user2.ID,
		TenantID:  "tenant_b",
		ExpiresAt: time.Now().Add(1 * time.Hour),
	}
	if err := sessionStore.Create(ctx, sessB); err != nil {
		t.Fatalf("create session B failed: %v", err)
	}

	// Verify indexes exist in sqlite_master
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='index'")
	if err != nil {
		t.Fatalf("failed to query indexes: %v", err)
	}
	defer rows.Close()

	foundUserIdx := false
	foundSessionIdx := false
	for rows.Next() {
		var idxName string
		_ = rows.Scan(&idxName)
		if idxName == "auth_users_tenant_id_idx" {
			foundUserIdx = true
		}
		if idxName == "auth_sessions_tenant_id_idx" {
			foundSessionIdx = true
		}
	}
	if !foundUserIdx {
		t.Errorf("missing auth_users_tenant_id_idx index")
	}
	if !foundSessionIdx {
		t.Errorf("missing auth_sessions_tenant_id_idx index")
	}
}

func TestSQLSessionStore_StoresOnlyDigest(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	store, err := identity.NewSQLSessionStore(db, sqlTestDriver)
	if err != nil {
		t.Fatal(err)
	}
	sess := &identity.Session{UserID: "usr_1", TenantID: "ten_1", ExpiresAt: time.Now().Add(time.Hour)}
	if err := store.Create(ctx, sess); err != nil {
		t.Fatal(err)
	}

	var stored string
	if err := db.QueryRow("SELECT id FROM auth_sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == sess.ID || stored != identity.HashSessionID(sess.ID) {
		t.Fatalf("expected only the digest at rest, got %q", stored)
	}
	// The stored digest is not itself a usable token.
	if _, err := store.Get(ctx, stored); err == nil {
		t.Fatal("digest from the table must not authenticate")
	}
	got, err := store.Get(ctx, sess.ID)
	if err != nil || got.ID != sess.ID {
		t.Fatalf("lookup by token: %+v %v", got, err)
	}
	if err := store.Delete(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, sess.ID); err == nil {
		t.Fatal("expected session to be deleted")
	}
}

func TestSQLSessionStore_MigratesPlaintextIDs(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	legacyID := identity.NewSessionID()
	if _, err := db.Exec(`INSERT INTO auth_sessions (id, user_id, tenant_id, roles, expires_at) VALUES (?, 'usr_1', 'ten_1', '[]', ?)`,
		legacyID, time.Now().Add(time.Hour).UnixNano()); err != nil {
		t.Fatal(err)
	}
	if err := identity.MigrateSQL(ctx, db, sqlTestDriver); err != nil {
		t.Fatalf("re-running migration: %v", err)
	}

	var stored string
	if err := db.QueryRow("SELECT id FROM auth_sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != identity.HashSessionID(legacyID) {
		t.Fatalf("legacy plaintext id not migrated: %q", stored)
	}
	store, _ := identity.NewSQLSessionStore(db, sqlTestDriver)
	if _, err := store.Get(ctx, legacyID); err != nil {
		t.Fatalf("migrated session must keep working: %v", err)
	}
	// Migration is idempotent.
	if err := identity.MigrateSQL(ctx, db, sqlTestDriver); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT id FROM auth_sessions").Scan(&stored); err != nil || stored != identity.HashSessionID(legacyID) {
		t.Fatalf("second migration changed the digest: %q %v", stored, err)
	}
}

func TestSQLUserStore_EncryptsMFASecrets(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	store, _ := identity.NewSQLUserStore(db, sqlTestDriver)

	// A secret written before encryption was enabled.
	legacy := &identity.User{TenantID: "ten_1", Email: "legacy@example.com", Name: "L", PasswordHash: "h", MFAEnabled: true, MFASecret: "JBSWY3DPEHPK3PXP"}
	if err := store.CreateUser(ctx, legacy); err != nil {
		t.Fatal(err)
	}

	if err := store.SetSecretKey([]byte("short")); err == nil {
		t.Fatal("expected short key to be rejected")
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	if err := store.SetSecretKey(key); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetUserByID(ctx, legacy.ID); got.MFASecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("plaintext legacy secret must stay readable, got %q", got.MFASecret)
	}
	if n, err := store.EncryptMFASecrets(ctx); err != nil || n != 1 {
		t.Fatalf("EncryptMFASecrets: n=%d err=%v", n, err)
	}
	if n, _ := store.EncryptMFASecrets(ctx); n != 0 {
		t.Fatalf("EncryptMFASecrets must be idempotent, rewrote %d", n)
	}

	fresh := &identity.User{TenantID: "ten_1", Email: "fresh@example.com", Name: "F", PasswordHash: "h"}
	if err := store.CreateUser(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMFA(ctx, fresh.ID, true, "KRSXG5DJNZTQ"); err != nil {
		t.Fatal(err)
	}

	rows, err := db.Query("SELECT id, mfa_secret FROM auth_users")
	if err != nil {
		t.Fatal(err)
	}
	stored := map[string]string{}
	for rows.Next() {
		var id, secret string
		_ = rows.Scan(&id, &secret)
		stored[id] = secret
	}
	_ = rows.Close()
	for id, secret := range stored {
		if len(secret) < 8 || secret[:7] != "enc:v1:" {
			t.Fatalf("user %s secret not sealed at rest: %q", id, secret)
		}
	}

	for id, want := range map[string]string{legacy.ID: "JBSWY3DPEHPK3PXP", fresh.ID: "KRSXG5DJNZTQ"} {
		if got, err := store.GetUserByID(ctx, id); err != nil || got.MFASecret != want {
			t.Fatalf("decrypt %s: %q %v", id, got.MFASecret, err)
		}
	}

	// Ciphertext is bound to its user: moving it to another row fails.
	if _, err := db.Exec("UPDATE auth_users SET mfa_secret = ? WHERE id = ?", stored[legacy.ID], fresh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetUserByID(ctx, fresh.ID); err == nil {
		t.Fatal("swapped ciphertext must not decrypt")
	}

	// Without the key, sealed secrets are not returned as if they were plaintext.
	keyless, _ := identity.NewSQLUserStore(db, sqlTestDriver)
	if _, err := keyless.GetUserByID(ctx, legacy.ID); err == nil {
		t.Fatal("expected error reading a sealed secret without the key")
	}
}

func TestBackupCodeStores(t *testing.T) {
	ctx := context.Background()
	sqlStore, _ := identity.NewSQLUserStore(openTestDB(t), sqlTestDriver)
	stores := map[string]interface {
		identity.UserStore
		identity.BackupCodeStore
	}{
		"memory": identity.NewMemoryUserStore(),
		"sql":    sqlStore,
	}
	for name, store := range stores {
		t.Run(name, func(t *testing.T) {
			u := &identity.User{TenantID: "ten_1", Email: name + "@example.com", Name: "B", PasswordHash: "h"}
			if err := store.CreateUser(ctx, u); err != nil {
				t.Fatal(err)
			}
			if err := store.SetBackupCodes(ctx, "usr_missing", nil); err == nil {
				t.Fatal("expected error for unknown user")
			}
			plain, hashes, _ := identity.GenerateBackupCodes(3)
			if err := store.SetBackupCodes(ctx, u.ID, hashes); err != nil {
				t.Fatal(err)
			}
			if ok, _ := store.ConsumeBackupCode(ctx, u.ID, "AAAAA-BBBBB"); ok {
				t.Fatal("unknown code accepted")
			}
			if ok, err := store.ConsumeBackupCode(ctx, u.ID, " "+strings.ToLower(plain[1])+" "); err != nil || !ok {
				t.Fatalf("valid code rejected: %v", err)
			}
			if ok, _ := store.ConsumeBackupCode(ctx, u.ID, plain[1]); ok {
				t.Fatal("code accepted twice")
			}
			// Regenerating replaces the old set.
			_, fresh, _ := identity.GenerateBackupCodes(2)
			_ = store.SetBackupCodes(ctx, u.ID, fresh)
			if ok, _ := store.ConsumeBackupCode(ctx, u.ID, plain[0]); ok {
				t.Fatal("old code survived regeneration")
			}
		})
	}
}

func TestSQLUserStore_ListDeleteCount(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	store, err := identity.NewSQLUserStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLUserStore failed: %v", err)
	}

	for i := 1; i <= 5; i++ {
		tenant := "tenant_a"
		if i > 3 {
			tenant = "tenant_b"
		}
		u := &identity.User{
			TenantID:     tenant,
			Email:        strings.ToLower(strings.TrimSpace(string(rune('a'+i-1)))) + "@test.com",
			Name:         "User " + string(rune('A'+i-1)),
			PasswordHash: "secret_hash",
			Roles:        []string{"developer"},
			Status:       "active",
		}
		if err := store.CreateUser(ctx, u); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
	}

	totalA, err := store.CountUsers(ctx, "tenant_a")
	if err != nil || totalA != 3 {
		t.Fatalf("expected 3 users for tenant_a, got %d, err: %v", totalA, err)
	}

	totalB, err := store.CountUsers(ctx, "tenant_b")
	if err != nil || totalB != 2 {
		t.Fatalf("expected 2 users for tenant_b, got %d, err: %v", totalB, err)
	}

	totalAll, err := store.CountUsers(ctx, "")
	if err != nil || totalAll != 5 {
		t.Fatalf("expected 5 users in total, got %d, err: %v", totalAll, err)
	}

	listA, err := store.ListUsers(ctx, "tenant_a", 10, 0)
	if err != nil || len(listA) != 3 {
		t.Fatalf("expected 3 users listed for tenant_a, got %d, err: %v", len(listA), err)
	}

	// Delete user
	toDelete := listA[0].ID
	if err := store.DeleteUser(ctx, toDelete); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
	if _, err := store.GetUserByID(ctx, toDelete); !errors.Is(err, identity.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound after delete, got %v", err)
	}

	totalAfter, _ := store.CountUsers(ctx, "tenant_a")
	if totalAfter != 2 {
		t.Fatalf("expected 2 users for tenant_a after delete, got %d", totalAfter)
	}
}

func TestSQLTokenStore_Lifecycle(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	tokens, err := identity.NewSQLTokenStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLTokenStore failed: %v", err)
	}

	plain, pat, err := identity.GeneratePAT(ctx, "usr_1", "ten_1", []string{"developer"}, 24*time.Hour)
	if err != nil {
		t.Fatalf("GeneratePAT failed: %v", err)
	}

	if err := tokens.Create(ctx, pat); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	resolved, err := identity.ResolvePAT(ctx, tokens, plain)
	if err != nil {
		t.Fatalf("ResolvePAT failed: %v", err)
	}
	if resolved.ID != pat.ID || resolved.UserID != "usr_1" {
		t.Fatalf("unexpected resolved token: %+v", resolved)
	}

	list, err := tokens.ListByUser(ctx, "usr_1")
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 token in list, got %d, err: %v", len(list), err)
	}

	now := time.Now().UTC()
	if err := tokens.UpdateLastUsed(ctx, pat.ID, now); err != nil {
		t.Fatalf("UpdateLastUsed failed: %v", err)
	}

	if err := tokens.Revoke(ctx, pat.ID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}

	if _, err := identity.ResolvePAT(ctx, tokens, plain); !errors.Is(err, identity.ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked, got %v", err)
	}
}

func TestSQLResetTokenStore_Lifecycle(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	resets, err := identity.NewSQLResetTokenStore(db, sqlTestDriver)
	if err != nil {
		t.Fatalf("NewSQLResetTokenStore failed: %v", err)
	}

	rawToken, err := resets.CreateToken(ctx, "usr_1", "user@test.com", 15*time.Minute)
	if err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}

	tok, err := resets.VerifyToken(ctx, rawToken)
	if err != nil {
		t.Fatalf("VerifyToken failed: %v", err)
	}
	if tok.UserID != "usr_1" || tok.Email != "user@test.com" {
		t.Fatalf("unexpected token data: %+v", tok)
	}

	consumed, err := resets.ConsumeToken(ctx, rawToken)
	if err != nil || !consumed.Used {
		t.Fatalf("ConsumeToken failed: %v", err)
	}

	if _, err := resets.ConsumeToken(ctx, rawToken); !errors.Is(err, identity.ErrResetTokenUsed) {
		t.Fatalf("expected ErrResetTokenUsed on replay, got %v", err)
	}
}
