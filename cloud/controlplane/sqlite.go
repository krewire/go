package controlplane

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "pkg.krewire.com/go/data/db/sqlite"
)

// SQLiteStore implements the persistent Store interface using embedded SQLite.
type SQLiteStore struct {
	db *sql.DB
	mu sync.RWMutex
}

// DefaultDBPath resolves the database file path from environment or default locations.
func DefaultDBPath() string {
	if path := os.Getenv("CLOUD_DB_PATH"); path != "" {
		return path
	}
	return "./cloud.db"
}

// NewSQLiteStore opens (or creates) an SQLite database at dbPath and runs schema migrations.
func NewSQLiteStore(dbPath string) (*SQLiteStore, error) {
	if dbPath == "" {
		dbPath = DefaultDBPath()
	}

	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		dir := filepath.Dir(dbPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory %q: %w", dir, err)
			}
		}
	}

	dsn := dbPath
	if dbPath == ":memory:" {
		dsn = "file:cloud_mem?mode=memory&cache=shared"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite db %q: %w", dbPath, err)
	}

	// Thread-safe connection pooling
	if dbPath == ":memory:" {
		db.SetMaxOpenConns(1) // in-memory shared pool
	} else {
		db.SetMaxOpenConns(25)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(10 * time.Minute)
	}

	// WAL mode and busy timeout for concurrent read/write performance
	pragmas := `
		PRAGMA journal_mode=WAL;
		PRAGMA busy_timeout=5000;
		PRAGMA foreign_keys=ON;
		PRAGMA synchronous=NORMAL;
	`
	if _, err := db.Exec(pragmas); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply sqlite pragmas: %w", err)
	}

	store := &SQLiteStore{db: db}
	if err := store.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("run sqlite migrations: %w", err)
	}

	return store, nil
}

func (s *SQLiteStore) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS tenants (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		plan TEXT NOT NULL,
		memory_limit_mb INTEGER NOT NULL,
		max_projects INTEGER NOT NULL,
		max_bandwidth_gb INTEGER NOT NULL DEFAULT 100,
		created_at TIMESTAMP NOT NULL
	);

	CREATE TABLE IF NOT EXISTS projects (
		id TEXT PRIMARY KEY,
		tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		slug TEXT NOT NULL,
		kind TEXT NOT NULL,
		git_repo TEXT NOT NULL DEFAULT '',
		git_branch TEXT NOT NULL DEFAULT '',
		build_cmd TEXT NOT NULL DEFAULT '',
		run_cmd TEXT NOT NULL DEFAULT '',
		env TEXT NOT NULL DEFAULT '{}',
		custom_domain TEXT NOT NULL DEFAULT '',
		active_port INTEGER NOT NULL DEFAULT 0,
		created_at TIMESTAMP NOT NULL,
		updated_at TIMESTAMP NOT NULL,
		UNIQUE(tenant_id, slug)
	);

	CREATE TABLE IF NOT EXISTS deployments (
		id TEXT PRIMARY KEY,
		project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
		commit_sha TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		port INTEGER NOT NULL DEFAULT 0,
		url TEXT NOT NULL DEFAULT '',
		exit_code INTEGER NOT NULL DEFAULT 0,
		started_at TIMESTAMP NOT NULL,
		finished_at TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS deployment_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		deployment_id TEXT NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
		message TEXT NOT NULL,
		timestamp TIMESTAMP NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_projects_tenant ON projects(tenant_id);
	CREATE INDEX IF NOT EXISTS idx_projects_slug ON projects(slug);
	CREATE INDEX IF NOT EXISTS idx_deployments_project ON deployments(project_id);
	CREATE INDEX IF NOT EXISTS idx_deployments_tenant ON deployments(tenant_id);
	CREATE INDEX IF NOT EXISTS idx_deployment_logs_dep ON deployment_logs(deployment_id);
	`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	if err := s.migrateTenantExternalID(); err != nil {
		return err
	}
	if err := s.migrateTenantTrusted(); err != nil {
		return err
	}
	return s.migrateRestoreState()
}

// migrateTenantTrusted adds tenants.is_trusted to databases created
// before the column existed.
func (s *SQLiteStore) migrateTenantTrusted() error {
	has, err := s.hasColumn("tenants", "is_trusted")
	if err != nil {
		return err
	}
	if !has {
		if _, err := s.db.Exec(`ALTER TABLE tenants ADD COLUMN is_trusted INTEGER NOT NULL DEFAULT 1`); err != nil {
			return fmt.Errorf("add tenants.is_trusted: %w", err)
		}
	}
	return nil
}

// migrateRestoreState adds the columns workload restore needs: the project's
// active deployment and desired state, and each deployment's artifact and
// failure reason. When projects.active_deployment_id is added to an existing
// database, every project's most recent running deployment becomes its active
// deployment with desired state running, so the next start tries to restore
// it. Those deployments have no recorded artifact, so restore marks them
// failed with a reason instead of guessing a binary path.
func (s *SQLiteStore) migrateRestoreState() error {
	columns := []struct{ table, column, ddl string }{
		{"projects", "active_deployment_id", `ALTER TABLE projects ADD COLUMN active_deployment_id TEXT NOT NULL DEFAULT ''`},
		{"projects", "desired_state", `ALTER TABLE projects ADD COLUMN desired_state TEXT NOT NULL DEFAULT ''`},
		{"deployments", "artifact_path", `ALTER TABLE deployments ADD COLUMN artifact_path TEXT NOT NULL DEFAULT ''`},
		{"deployments", "artifact_sha256", `ALTER TABLE deployments ADD COLUMN artifact_sha256 TEXT NOT NULL DEFAULT ''`},
		{"deployments", "failure_reason", `ALTER TABLE deployments ADD COLUMN failure_reason TEXT NOT NULL DEFAULT ''`},
		// Launch provenance as JSON (krewire/krewire#143).
		{"deployments", "provenance", `ALTER TABLE deployments ADD COLUMN provenance TEXT NOT NULL DEFAULT ''`},
	}
	backfill := false
	for _, c := range columns {
		has, err := s.hasColumn(c.table, c.column)
		if err != nil {
			return err
		}
		if has {
			continue
		}
		if _, err := s.db.Exec(c.ddl); err != nil {
			return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
		}
		if c.column == "active_deployment_id" {
			backfill = true
		}
	}
	if !backfill {
		return nil
	}

	rows, err := s.db.Query(`SELECT id, project_id, started_at, finished_at FROM deployments WHERE status = ?`, StatusRunning)
	if err != nil {
		return fmt.Errorf("scan running deployments: %w", err)
	}
	latest := map[string]struct {
		id string
		at time.Time
	}{}
	for rows.Next() {
		var id, projectID string
		var started time.Time
		var finished *time.Time
		if err := rows.Scan(&id, &projectID, &started, &finished); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan running deployment: %w", err)
		}
		at := started
		if finished != nil {
			at = *finished
		}
		if cur, ok := latest[projectID]; !ok || at.After(cur.at) || (at.Equal(cur.at) && id > cur.id) {
			latest[projectID] = struct {
				id string
				at time.Time
			}{id, at}
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for projectID, d := range latest {
		if _, err := s.db.Exec(`UPDATE projects SET active_deployment_id = ?, desired_state = ? WHERE id = ?`, d.id, DesiredRunning, projectID); err != nil {
			return fmt.Errorf("backfill active deployment for %s: %w", projectID, err)
		}
	}
	return nil
}

// migrateTenantExternalID adds tenants.external_id to databases created
// before the column existed.
func (s *SQLiteStore) migrateTenantExternalID() error {
	has, err := s.hasColumn("tenants", "external_id")
	if err != nil {
		return err
	}
	if !has {
		if _, err := s.db.Exec(`ALTER TABLE tenants ADD COLUMN external_id TEXT`); err != nil {
			return fmt.Errorf("add tenants.external_id: %w", err)
		}
	}
	_, err = s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_tenants_external_id ON tenants(external_id) WHERE external_id IS NOT NULL`)
	return err
}

func (s *SQLiteStore) hasColumn(table, column string) (bool, error) {
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false, fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

const projectColumns = `id, tenant_id, name, slug, kind, git_repo, git_branch, build_cmd, run_cmd, env, custom_domain, active_port, active_deployment_id, desired_state, created_at, updated_at`

func scanProject(row interface{ Scan(...any) error }) (*Project, error) {
	var p Project
	var envRaw string
	if err := row.Scan(
		&p.ID, &p.TenantID, &p.Name, &p.Slug, &p.Kind,
		&p.GitRepo, &p.GitBranch, &p.BuildCmd, &p.RunCmd,
		&envRaw, &p.CustomDomain, &p.ActivePort, &p.ActiveDeploymentID, &p.DesiredState,
		&p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	p.Env = make(map[string]string)
	if envRaw != "" {
		_ = json.Unmarshal([]byte(envRaw), &p.Env)
	}
	return &p, nil
}

const tenantColumns = `id, name, plan, COALESCE(external_id, ''), memory_limit_mb, max_projects, max_bandwidth_gb, created_at, COALESCE(is_trusted, 1)`

func scanTenant(row interface{ Scan(...any) error }) (*Tenant, error) {
	var t Tenant
	var isTrusted int
	if err := row.Scan(&t.ID, &t.Name, &t.Plan, &t.ExternalID, &t.MemoryLimitMB, &t.MaxProjects, &t.MaxBandwidthGB, &t.CreatedAt, &isTrusted); err != nil {
		return nil, err
	}
	t.IsTrusted = isTrusted != 0
	return &t, nil
}

// GetOrCreateTenantByExternalID returns or creates the tenant linked to externalID.
func (s *SQLiteStore) GetOrCreateTenantByExternalID(externalID, name, plan string) (*Tenant, error) {
	if externalID == "" {
		return nil, ErrInvalidExternalID
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tenant := newTenant(name, plan)
	tenant.ExternalID = externalID
	// The unique index on external_id makes this insert-or-keep atomic, even
	// across processes sharing the database file.
	if _, err := s.db.Exec(`
		INSERT INTO tenants (id, name, plan, external_id, memory_limit_mb, max_projects, max_bandwidth_gb, created_at, is_trusted)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)
		ON CONFLICT(external_id) WHERE external_id IS NOT NULL DO NOTHING
	`, tenant.ID, tenant.Name, tenant.Plan, tenant.ExternalID, tenant.MemoryLimitMB, tenant.MaxProjects, tenant.MaxBandwidthGB, tenant.CreatedAt); err != nil {
		return nil, fmt.Errorf("insert tenant for external id: %w", err)
	}

	t, err := scanTenant(s.db.QueryRow(`SELECT `+tenantColumns+` FROM tenants WHERE external_id = ?`, externalID))
	if err != nil {
		return nil, fmt.Errorf("query tenant by external id: %w", err)
	}
	return t, nil
}

// CreateTenant registers a new tenant account with plan limits in SQLite.
func (s *SQLiteStore) CreateTenant(name, plan string) *Tenant {
	s.mu.Lock()
	defer s.mu.Unlock()

	tenant := newTenant(name, plan)

	_, _ = s.db.Exec(`
		INSERT INTO tenants (id, name, plan, memory_limit_mb, max_projects, max_bandwidth_gb, created_at, is_trusted)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1)
	`, tenant.ID, tenant.Name, tenant.Plan, tenant.MemoryLimitMB, tenant.MaxProjects, tenant.MaxBandwidthGB, tenant.CreatedAt)

	return tenant
}

// GetTenant retrieves a tenant by ID.
func (s *SQLiteStore) GetTenant(id string) (*Tenant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	t, err := scanTenant(s.db.QueryRow(`SELECT `+tenantColumns+` FROM tenants WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTenantNotFound
		}
		return nil, fmt.Errorf("query tenant %q: %w", id, err)
	}
	return t, nil
}

// SetTenantTrusted sets whether the tenant is trusted for host process execution.
func (s *SQLiteStore) SetTenantTrusted(tenantID string, trusted bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	val := 0
	if trusted {
		val = 1
	}
	res, err := s.db.Exec(`UPDATE tenants SET is_trusted = ? WHERE id = ?`, val, tenantID)
	if err != nil {
		return fmt.Errorf("update tenant trust: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrTenantNotFound
	}
	return nil
}

// IsTenantTrusted reports whether the tenant is trusted.
func (s *SQLiteStore) IsTenantTrusted(tenantID string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var trusted int
	err := s.db.QueryRow(`SELECT COALESCE(is_trusted, 1) FROM tenants WHERE id = ?`, tenantID).Scan(&trusted)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrTenantNotFound
		}
		return false, fmt.Errorf("query tenant trust: %w", err)
	}
	return trusted != 0, nil
}

// CreateProject registers a project under a tenant, checking quota and uniqueness.
func (s *SQLiteStore) CreateProject(tenantID, name, slug, kind string, env map[string]string) (*Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tenant, err := s.getTenantLocked(tenantID)
	if err != nil {
		return nil, err
	}

	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM projects WHERE tenant_id = ?", tenantID).Scan(&count); err != nil {
		return nil, fmt.Errorf("count projects: %w", err)
	}

	if count >= tenant.MaxProjects {
		return nil, ErrQuotaExceeded
	}

	var exists int
	_ = s.db.QueryRow("SELECT 1 FROM projects WHERE tenant_id = ? AND slug = ?", tenantID, slug).Scan(&exists)
	if exists == 1 {
		return nil, ErrDuplicateSlug
	}
	// Slugs name the workload host, so they must be unique across tenants.
	// Not a UNIQUE index: databases created earlier may already hold
	// cross-tenant duplicates, and the gateway refuses those routes instead.
	exists = 0
	_ = s.db.QueryRow("SELECT 1 FROM projects WHERE slug = ? LIMIT 1", slug).Scan(&exists)
	if exists == 1 {
		return nil, ErrSlugTaken
	}

	if env == nil {
		env = make(map[string]string)
	}
	envJSON, err := json.Marshal(env)
	if err != nil {
		return nil, fmt.Errorf("encode env: %w", err)
	}

	now := time.Now().UTC()
	proj := &Project{
		ID:        generateID("prj"),
		TenantID:  tenantID,
		Name:      name,
		Slug:      slug,
		Kind:      kind,
		Env:       env,
		CreatedAt: now,
		UpdatedAt: now,
	}

	_, err = s.db.Exec(`
		INSERT INTO projects (id, tenant_id, name, slug, kind, env, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, proj.ID, proj.TenantID, proj.Name, proj.Slug, proj.Kind, string(envJSON), proj.CreatedAt, proj.UpdatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return nil, ErrDuplicateSlug
		}
		return nil, fmt.Errorf("insert project: %w", err)
	}

	return proj, nil
}

func (s *SQLiteStore) getTenantLocked(id string) (*Tenant, error) {
	t, err := scanTenant(s.db.QueryRow(`SELECT `+tenantColumns+` FROM tenants WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTenantNotFound
		}
		return nil, fmt.Errorf("query tenant %q: %w", id, err)
	}
	return t, nil
}

// GetProject retrieves a project by ID with tenant validation.
func (s *SQLiteStore) GetProject(tenantID, projectID string) (*Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, err := scanProject(s.db.QueryRow(`
		SELECT `+projectColumns+`
		FROM projects WHERE id = ? AND tenant_id = ?
	`, projectID, tenantID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProjectNotFound
		}
		return nil, fmt.Errorf("query project: %w", err)
	}
	return p, nil
}

// GetProjectBySlug finds a project by slug across tenants.
func (s *SQLiteStore) GetProjectBySlug(slug string) (*Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, err := scanProject(s.db.QueryRow(`
		SELECT `+projectColumns+`
		FROM projects WHERE slug = ? LIMIT 1
	`, slug))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProjectNotFound
		}
		return nil, fmt.Errorf("query project by slug: %w", err)
	}
	return p, nil
}

// ListProjects returns all projects belonging to a tenant.
func (s *SQLiteStore) ListProjects(tenantID string) []*Project {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`
		SELECT `+projectColumns+`
		FROM projects WHERE tenant_id = ? ORDER BY created_at ASC
	`, tenantID)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var list []*Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			continue
		}
		list = append(list, p)
	}
	return list
}

// CreateDeployment registers a new deployment attempt.
func (s *SQLiteStore) CreateDeployment(tenantID, projectID, commitSHA string) (*Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var exists int
	_ = s.db.QueryRow("SELECT 1 FROM projects WHERE id = ? AND tenant_id = ?", projectID, tenantID).Scan(&exists)
	if exists != 1 {
		return nil, ErrProjectNotFound
	}

	dep := &Deployment{
		ID:        generateID("dep"),
		ProjectID: projectID,
		TenantID:  tenantID,
		CommitSHA: commitSHA,
		Status:    StatusQueued,
		StartedAt: time.Now().UTC(),
		Logs:      make([]string, 0),
	}

	_, err := s.db.Exec(`
		INSERT INTO deployments (id, project_id, tenant_id, commit_sha, status, port, url, exit_code, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, dep.ID, dep.ProjectID, dep.TenantID, dep.CommitSHA, dep.Status, dep.Port, dep.URL, dep.ExitCode, dep.StartedAt)
	if err != nil {
		return nil, fmt.Errorf("insert deployment: %w", err)
	}

	return dep, nil
}

// UpdateDeploymentStatus updates status and records completion if finished.
func (s *SQLiteStore) UpdateDeploymentStatus(depID string, status DeploymentStatus, port int, url string, exitCode int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var projectID string
	var currentPort int
	var currentURL string
	err := s.db.QueryRow("SELECT project_id, port, url FROM deployments WHERE id = ?", depID).Scan(&projectID, &currentPort, &currentURL)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeploymentNotFound
		}
		return fmt.Errorf("query deployment: %w", err)
	}

	if port > 0 {
		currentPort = port
	}
	if url != "" {
		currentURL = url
	}

	var finishedAt *time.Time
	if status == StatusRunning || status == StatusFailed || status == StatusStopped {
		now := time.Now().UTC()
		finishedAt = &now
	}

	_, err = s.db.Exec(`
		UPDATE deployments
		SET status = ?, port = ?, url = ?, exit_code = ?, finished_at = ?
		WHERE id = ?
	`, status, currentPort, currentURL, exitCode, finishedAt, depID)
	if err != nil {
		return fmt.Errorf("update deployment status: %w", err)
	}

	if status == StatusRunning && port > 0 {
		_, _ = s.db.Exec(`
			UPDATE projects SET active_port = ?, updated_at = ? WHERE id = ?
		`, port, time.Now().UTC(), projectID)
	}

	return nil
}

// AppendDeploymentLog adds a single log entry to a deployment.
func (s *SQLiteStore) AppendDeploymentLog(depID, line string) error {
	return s.AppendDeploymentLogs(depID, []string{line})
}

// AppendDeploymentLogs persists a batch of log lines for a deployment inside a
// single transaction. Buffering callers (see LogBatcher) turn thousands of
// single-row inserts and lock acquisitions into a handful of transactions.
func (s *SQLiteStore) AppendDeploymentLogs(depID string, lines []string) error {
	if len(lines) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var exists int
	err := s.db.QueryRow("SELECT 1 FROM deployments WHERE id = ?", depID).Scan(&exists)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeploymentNotFound
		}
		return fmt.Errorf("check deployment %q: %w", depID, err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin deployment log batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
		INSERT INTO deployment_logs (deployment_id, message, timestamp)
		VALUES (?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("prepare deployment log insert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	timestamp := time.Now().UTC()
	for _, line := range lines {
		if _, err := stmt.Exec(depID, line, timestamp); err != nil {
			return fmt.Errorf("insert deployment log batch: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit deployment log batch: %w", err)
	}
	return nil
}

// GetDeployment returns a deployment by ID including logs.
func (s *SQLiteStore) GetDeployment(tenantID, depID string) (*Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	depPtr, err := scanDeployment(s.db.QueryRow(`
		SELECT `+deploymentColumns+`
		FROM deployments WHERE id = ? AND tenant_id = ?
	`, depID, tenantID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("query deployment: %w", err)
	}
	dep := *depPtr

	rows, err := s.db.Query(`
		SELECT message FROM deployment_logs WHERE deployment_id = ? ORDER BY id ASC LIMIT ?
	`, depID, DefaultDeploymentLogsLimit)
	if err == nil {
		defer rows.Close()
		dep.Logs = make([]string, 0)
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err == nil {
				dep.Logs = append(dep.Logs, line)
			}
		}
	}

	return &dep, nil
}

// GetDeploymentLogs retrieves deployment logs with pagination, after_id filtering, and count metadata.
func (s *SQLiteStore) GetDeploymentLogs(tenantID, depID string, opts LogQueryOptions) (*LogQueryResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Verify deployment exists and belongs to tenant (if tenantID provided)
	var depExists int
	var err error
	if tenantID != "" {
		err = s.db.QueryRow(`SELECT 1 FROM deployments WHERE id = ? AND tenant_id = ?`, depID, tenantID).Scan(&depExists)
	} else {
		err = s.db.QueryRow(`SELECT 1 FROM deployments WHERE id = ?`, depID).Scan(&depExists)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("verify deployment: %w", err)
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultDeploymentLogsLimit
	} else if limit > MaxDeploymentLogsLimit {
		limit = MaxDeploymentLogsLimit
	}

	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM deployment_logs WHERE deployment_id = ?`, depID).Scan(&total)

	var rows *sql.Rows
	if opts.AfterID > 0 {
		rows, err = s.db.Query(`
			SELECT id, message, timestamp
			FROM deployment_logs
			WHERE deployment_id = ? AND id > ?
			ORDER BY id ASC
			LIMIT ?
		`, depID, opts.AfterID, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT id, message, timestamp
			FROM deployment_logs
			WHERE deployment_id = ?
			ORDER BY id ASC
			LIMIT ? OFFSET ?
		`, depID, limit, offset)
	}
	if err != nil {
		return nil, fmt.Errorf("query deployment logs: %w", err)
	}
	defer rows.Close()

	records := make([]LogRecord, 0)
	logs := make([]string, 0)
	for rows.Next() {
		var rec LogRecord
		if err := rows.Scan(&rec.ID, &rec.Message, &rec.Timestamp); err == nil {
			records = append(records, rec)
			logs = append(logs, rec.Message)
		}
	}

	hasMore := false
	if opts.AfterID > 0 {
		if len(records) > 0 {
			lastID := records[len(records)-1].ID
			var remainingCount int64
			_ = s.db.QueryRow(`SELECT COUNT(*) FROM deployment_logs WHERE deployment_id = ? AND id > ?`, depID, lastID).Scan(&remainingCount)
			hasMore = remainingCount > 0
		}
	} else {
		hasMore = int64(offset+len(records)) < total
	}

	return &LogQueryResult{
		DeploymentID: depID,
		Logs:         logs,
		Records:      records,
		Total:        total,
		Limit:        limit,
		Offset:       offset,
		HasMore:      hasMore,
	}, nil
}

const deploymentColumns = `id, project_id, tenant_id, commit_sha, status, port, url, exit_code, started_at, finished_at, artifact_path, artifact_sha256, failure_reason, provenance`

func scanDeployment(row interface{ Scan(...any) error }) (*Deployment, error) {
	var d Deployment
	var prov string
	if err := row.Scan(
		&d.ID, &d.ProjectID, &d.TenantID, &d.CommitSHA,
		&d.Status, &d.Port, &d.URL, &d.ExitCode,
		&d.StartedAt, &d.FinishedAt,
		&d.ArtifactPath, &d.ArtifactSHA256, &d.FailureReason, &prov,
	); err != nil {
		return nil, err
	}
	if prov != "" {
		d.Provenance = &LaunchProvenance{}
		if err := json.Unmarshal([]byte(prov), d.Provenance); err != nil {
			return nil, fmt.Errorf("decode provenance of %s: %w", d.ID, err)
		}
	}
	return &d, nil
}

// SetDeploymentProvenance records who initiated the launch.
func (s *SQLiteStore) SetDeploymentProvenance(depID string, p *LaunchProvenance) error {
	var raw []byte
	if p != nil {
		var err error
		if raw, err = json.Marshal(p); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE deployments SET provenance = ? WHERE id = ?`, string(raw), depID)
	if err != nil {
		return fmt.Errorf("record deployment provenance: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeploymentNotFound
	}
	return nil
}

// SetDeploymentArtifact records the built binary and its digest.
func (s *SQLiteStore) SetDeploymentArtifact(depID, path, sha256Hex string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE deployments SET artifact_path = ?, artifact_sha256 = ? WHERE id = ?`, path, sha256Hex, depID)
	if err != nil {
		return fmt.Errorf("record deployment artifact: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeploymentNotFound
	}
	return nil
}

// ActivateDeployment marks depID running and makes it the project's active
// deployment, in one transaction.
func (s *SQLiteStore) ActivateDeployment(depID string, port int, url string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return "", fmt.Errorf("begin activate deployment: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var projectID, previous string
	err = tx.QueryRow(`
		SELECT d.project_id, p.active_deployment_id
		FROM deployments d JOIN projects p ON p.id = d.project_id
		WHERE d.id = ?`, depID).Scan(&projectID, &previous)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrDeploymentNotFound
		}
		return "", fmt.Errorf("query deployment: %w", err)
	}
	if previous == depID {
		previous = ""
	}

	now := time.Now().UTC()
	if _, err := tx.Exec(`
		UPDATE deployments
		SET status = ?, port = ?, url = CASE WHEN ? = '' THEN url ELSE ? END,
		    exit_code = 0, failure_reason = '', finished_at = ?
		WHERE id = ?`, StatusRunning, port, url, url, now, depID); err != nil {
		return "", fmt.Errorf("activate deployment: %w", err)
	}
	if previous != "" {
		if _, err := tx.Exec(`UPDATE deployments SET status = ? WHERE id = ? AND status = ?`, StatusStopped, previous, StatusRunning); err != nil {
			return "", fmt.Errorf("stop superseded deployment: %w", err)
		}
	}
	if _, err := tx.Exec(`
		UPDATE projects SET active_deployment_id = ?, desired_state = ?, active_port = ?, updated_at = ?
		WHERE id = ?`, depID, DesiredRunning, port, now, projectID); err != nil {
		return "", fmt.Errorf("update project active deployment: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit activate deployment: %w", err)
	}
	return previous, nil
}

// FailDeployment marks depID failed with a reason.
func (s *SQLiteStore) FailDeployment(depID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	res, err := s.db.Exec(`
		UPDATE deployments SET status = ?, exit_code = 1, failure_reason = ?, finished_at = ?
		WHERE id = ?`, StatusFailed, reason, now, depID)
	if err != nil {
		return fmt.Errorf("fail deployment: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeploymentNotFound
	}
	_, err = s.db.Exec(`UPDATE projects SET active_port = 0, updated_at = ? WHERE active_deployment_id = ?`, now, depID)
	if err != nil {
		return fmt.Errorf("clear project active port: %w", err)
	}
	return nil
}

// ListRestoreTargets returns the running active deployment of every project
// whose desired state is running, most recently finished first.
func (s *SQLiteStore) ListRestoreTargets() ([]RestoreTarget, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT `+projectColumns+` FROM projects WHERE desired_state = ? AND active_deployment_id != ''`, DesiredRunning)
	if err != nil {
		return nil, fmt.Errorf("query restore projects: %w", err)
	}
	var projects []*Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan restore project: %w", err)
		}
		projects = append(projects, p)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	var out []RestoreTarget
	for _, p := range projects {
		d, err := scanDeployment(s.db.QueryRow(`SELECT `+deploymentColumns+` FROM deployments WHERE id = ? AND project_id = ?`, p.ActiveDeploymentID, p.ID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return nil, fmt.Errorf("query restore deployment: %w", err)
		}
		if d.Status != StatusRunning {
			continue
		}
		out = append(out, RestoreTarget{Project: *p, Deployment: *d})
	}
	sortRestoreTargets(out)
	return out, nil
}

// Close closes the underlying SQLite database connection.
func (s *SQLiteStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

var _ Store = (*SQLiteStore)(nil)
