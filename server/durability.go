package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/state"
)

// OpenAuditLedger returns the SQL hash-chained ledger when a database is
// configured (migrating it), otherwise the in-memory development ledger.
// AUTH_AUDIT_HMAC_KEY keys the chain in both cases.
func OpenAuditLedger(ctx context.Context, cfg *Config, db *sql.DB) (audit.ChainedLedger, error) {
	if db == nil {
		mem := audit.NewMemoryLedger()
		if cfg.AuditKey != nil {
			mem.SetHMACKey(cfg.AuditKey)
		}
		return mem, nil
	}
	l, err := audit.NewSQLAuditLedger(db, cfg.Driver)
	if err != nil {
		return nil, fmt.Errorf("open audit ledger: %w", err)
	}
	if cfg.AuditKey != nil {
		if err := l.SetHMACKey(cfg.AuditKey); err != nil {
			return nil, fmt.Errorf("AUTH_AUDIT_HMAC_KEY: %w", err)
		}
	}
	mCtx, cancel := context.WithTimeout(ctx, DefaultMigrationTimeout)
	defer cancel()
	if err := l.Migrate(mCtx); err != nil {
		return nil, fmt.Errorf("migrate audit ledger: %w", err)
	}
	return l, nil
}

// LogPersistenceMode states at startup whether security-critical state is
// durable or development-only.
func LogPersistenceMode(logger Logger, cfg *Config) {
	if logger == nil {
		return
	}
	if cfg.PersistenceMode() == ModeDurable {
		logger.Info("persistence mode: durable",
			"state_store", cfg.StateStore, "audit", "sql, hash-chained, append-only",
			"audit_hmac", cfg.AuditKey != nil)
		if cfg.AuditKey == nil {
			logger.Warn("audit chain is not keyed; set AUTH_AUDIT_HMAC_KEY so database writers cannot recompute it")
		}
		return
	}
	var memory []string
	if cfg.DSN == "" {
		memory = append(memory, "users", "sessions", "reset tokens", "audit ledger")
	}
	if cfg.StateStore == "memory" {
		memory = append(memory, "rate limits", "2FA challenges")
	}
	logger.Warn("persistence mode: development (single process only); state is lost on restart and not shared between replicas",
		"in_memory", strings.Join(memory, ", "),
		"fix", "set AUTH_DATABASE_DSN and AUTH_STATE_STORE=sql|redis; AUTH_REQUIRE_DURABLE_STATE=true refuses to start otherwise")
}

// readiness is the /readyz response body.
type readiness struct {
	Status string            `json:"status"`
	Mode   string            `json:"mode"`
	Checks map[string]string `json:"checks"`
}

// ReadinessHandler reports whether every store an authentication decision
// depends on is reachable: 200 when all are, 503 with the failing store and
// its error otherwise. Liveness stays on /healthz.
func ReadinessHandler(cfg *Config, db *sql.DB, st state.Store, ledger audit.ChainedLedger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		body := readiness{Status: "ready", Mode: cfg.PersistenceMode(), Checks: map[string]string{}}
		check := func(name string, err error) {
			if err != nil {
				body.Status = "unavailable"
				body.Checks[name] = "error: " + err.Error()
				return
			}
			body.Checks[name] = "ok"
		}
		if db != nil {
			check("database", db.PingContext(ctx))
		}
		if st != nil {
			_, err := st.Get(ctx, "readyz:probe")
			if errors.Is(err, state.ErrNotFound) {
				err = nil
			}
			check("state_store:"+cfg.StateStore, err)
		}
		if ledger != nil {
			_, err := ledger.Head(ctx)
			check("audit_ledger", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if body.Status != "ready" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(body)
	}
}

// HandleAuditCLI runs `krewire-auth-server audit <verify|head>`.
//
//	audit head                       print the latest chain checkpoint
//	audit verify [-checkpoint S:H]   verify the chain (and checkpoints)
func HandleAuditCLI(ctx context.Context, args []string, ledger audit.ChainedLedger, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: krewire-auth-server audit <verify|head> [-checkpoint seq:hash ...]")
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	switch args[0] {
	case "head":
		head, err := ledger.Head(ctx)
		if err != nil {
			return err
		}
		return enc.Encode(head)
	case "verify":
		fs := flag.NewFlagSet("audit verify", flag.ContinueOnError)
		fs.SetOutput(out)
		var checkpoints []audit.Checkpoint
		fs.Func("checkpoint", "externally recorded `seq:hash` the chain must still contain (repeatable)", func(v string) error {
			seq, hash, ok := strings.Cut(v, ":")
			n, err := strconv.ParseInt(seq, 10, 64)
			if !ok || err != nil || n <= 0 || hash == "" {
				return fmt.Errorf("expected seq:hash, got %q", v)
			}
			checkpoints = append(checkpoints, audit.Checkpoint{Seq: n, Hash: hash})
			return nil
		})
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		report, err := ledger.Verify(ctx, checkpoints...)
		_ = enc.Encode(report)
		if err != nil {
			return fmt.Errorf("audit chain verification failed: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unknown audit command %q (want verify or head)", args[0])
	}
}
