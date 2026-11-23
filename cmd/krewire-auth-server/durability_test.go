package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krewire/auth/internal/app"
	"github.com/krewire/auth/pkg/audit"
	"github.com/krewire/auth/pkg/state"
)

func TestLoadConfigDurability(t *testing.T) {
	t.Setenv("AUTH_DATABASE_DSN", "")
	t.Setenv("AUTH_STATE_STORE", "")
	cfg, err := app.LoadConfig(nopLogger{})
	if err != nil || cfg.PersistenceMode() != app.ModeDevelopment {
		t.Fatalf("no DSN must be development mode: %v", err)
	}
	t.Setenv("AUTH_REQUIRE_DURABLE_STATE", "true")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("AUTH_REQUIRE_DURABLE_STATE accepted a memory-only configuration")
	}
	t.Setenv("AUTH_DATABASE_DSN", "file:x?mode=memory")
	t.Setenv("AUTH_STATE_STORE", "memory")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("AUTH_REQUIRE_DURABLE_STATE accepted in-memory rate limits and 2FA challenges")
	}
	t.Setenv("AUTH_STATE_STORE", "")
	cfg, err = app.LoadConfig(nopLogger{})
	if err != nil || cfg.PersistenceMode() != app.ModeDurable {
		t.Fatalf("DSN with the default state store must be durable: %v", err)
	}
	t.Setenv("AUTH_AUDIT_HMAC_KEY", "too-short")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("malformed AUTH_AUDIT_HMAC_KEY accepted")
	}
	t.Setenv("AUTH_AUDIT_HMAC_KEY", strings.Repeat("ab", 32))
	if cfg, err := app.LoadConfig(nopLogger{}); err != nil || len(cfg.AuditKey) != 32 {
		t.Fatalf("hex AUTH_AUDIT_HMAC_KEY: %v", err)
	}
}

// TestAuditLedgerSurvivesRestartAndVerifies records through the server's
// ledger wiring on a SQLite file, restarts, and verifies with the CLI.
func TestAuditLedgerSurvivesRestartAndVerifies(t *testing.T) {
	ctx := context.Background()
	cfg := &app.Config{Driver: "sqlite", DSN: "file:" + filepath.Join(t.TempDir(), "auth.db"), StateStore: "sql",
		AuditKey: bytes.Repeat([]byte{7}, 32)}
	db, _, _, err := app.OpenStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := app.OpenAuditLedger(ctx, cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"auth.login", "auth.logout"} {
		if err := ledger.Record(ctx, &audit.Event{ActorID: "u1", TenantID: "t1", Action: action, Resource: "auth",
			Status: audit.OutcomeSuccess, Source: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	head, _ := ledger.Head(ctx)
	_ = db.Close()

	db, _, _, err = app.OpenStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ledger, err = app.OpenAuditLedger(ctx, cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := app.HandleAuditCLI(ctx, []string{"verify", "-checkpoint", "2:" + head.Hash}, ledger, &out); err != nil {
		t.Fatalf("verify after restart: %v\n%s", err, out.String())
	}
	var rep audit.VerifyReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.Checked != 2 || rep.Head != head {
		t.Fatalf("report %s: %v", out.String(), err)
	}
	if err := app.HandleAuditCLI(ctx, []string{"verify", "-checkpoint", "3:deadbeef"}, ledger, &out); !errors.Is(err, audit.ErrIntegrity) {
		t.Fatalf("checkpoint beyond head (truncation) not reported: %v", err)
	}
	keyless := *cfg
	keyless.AuditKey = nil
	unkeyed, _ := app.OpenAuditLedger(ctx, &keyless, db)
	if err := app.HandleAuditCLI(ctx, []string{"verify"}, unkeyed, &out); err == nil {
		t.Fatal("keyed chain verified without AUTH_AUDIT_HMAC_KEY")
	}
}

func TestReadinessReportsEachStore(t *testing.T) {
	ctx := context.Background()
	cfg := &app.Config{Driver: "sqlite", DSN: "file:" + filepath.Join(t.TempDir(), "auth.db"), StateStore: "sql"}
	db, _, _, err := app.OpenStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st, err := app.OpenStateStore(nopLogger{}, cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := app.OpenAuditLedger(ctx, cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	get := func(h http.HandlerFunc) (int, map[string]any) {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}
	if code, body := get(app.ReadinessHandler(cfg, db, st, ledger)); code != http.StatusOK || body["mode"] != app.ModeDurable {
		t.Fatalf("healthy stores: %d %v", code, body)
	}
	redisCfg := *cfg
	redisCfg.StateStore = "redis"
	down := state.NewRedis(state.RedisOptions{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond})
	code, body := get(app.ReadinessHandler(&redisCfg, db, down, ledger))
	checks, _ := body["checks"].(map[string]any)
	if code != http.StatusServiceUnavailable || !strings.HasPrefix(checks["state_store:redis"].(string), "error:") || checks["database"] != "ok" {
		t.Fatalf("redis outage: %d %v", code, body)
	}
}
