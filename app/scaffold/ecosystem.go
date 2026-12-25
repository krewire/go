package scaffold

import (
	"fmt"
	"strings"
)

func equipORM(opts EquipOptions) ([]string, error) {
	prefix := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(opts.Name, "-", "_"), ".", "_"))
	if prefix == "" {
		prefix = "APP"
	}
	files := []file{
		{
			name: "data/db.go",
			body: fmt.Sprintf(`package data

import (
	"context"

	"pkg.krewire.com/go/data/orm"
	"pkg.krewire.com/go/data/orm/migrate"
	_ "pkg.krewire.com/go/data/postgres"
	_ "pkg.krewire.com/go/data/sqlite"
)

// Open opens SQLite for local development and PostgreSQL for production.
func Open(ctx context.Context, sqlitePath string) (*orm.DB, error) {
	db, err := orm.OpenFromEnv(ctx, %q, sqlitePath)
	if err != nil {
		return nil, err
	}
	if err := migrate.UpGo(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}
`, prefix),
		},
		{
			name: "data/migrations/202612250001_init.go",
			body: `package migrations

import (
	"context"

	"pkg.krewire.com/go/data/orm/migrate"
	"pkg.krewire.com/go/data/orm/schema"
)

func init() {
	migrate.Register(&migrate.GoMigration{
		Version: "202612250001",
		Name:    "init",
		Up: func(ctx context.Context, sb *schema.Builder) error {
			if ok, _ := sb.HasTable("items"); !ok {
				return sb.Create("items", func(t *schema.Blueprint) {
					t.ID()
					t.String("name", 255).NotNull()
					t.Timestamps()
				})
			}
			return nil
		},
		Down: func(ctx context.Context, sb *schema.Builder) error {
			return sb.DropIfExists("items")
		},
	})
}
`,
		},
		{
			name: "data/seeds/database_seeder.go",
			body: `package seeds

import (
	"context"

	"pkg.krewire.com/go/data/orm"
	"pkg.krewire.com/go/data/orm/faker"
	"pkg.krewire.com/go/data/orm/seeder"
)

func init() {
	seeder.Register("DatabaseSeeder", seeder.FuncSeeder(func(ctx context.Context, db *orm.DB) error {
		f := faker.New()
		_, err := db.Exec(ctx, "INSERT INTO items (name) VALUES (?)", f.Name())
		return err
	}))
}
`,
		},
	}
	return writeVariant(opts.Dir, files)
}

func equipAuth(opts EquipOptions) ([]string, error) {
	files := []file{
		{
			name: "auth/middleware.go",
			body: `package auth

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"
)

// Principal represents the authenticated caller resolved by Krewire Auth.
type Principal struct {
	Email       string   ` + "`json:\"email\"`" + `
	Name        string   ` + "`json:\"name\"`" + `
	TenantID    string   ` + "`json:\"tenant_id\"`" + `
	Roles       []string ` + "`json:\"roles\"`" + `
	Permissions []string ` + "`json:\"permissions\"`" + `
}

// VerifyRequest validates the incoming SSO cookie or unified API key against Krewire Auth.
func VerifyRequest(r *http.Request) (*Principal, bool) {
	authURL := strings.TrimRight(strings.TrimSpace(os.Getenv("AUTH_URL")), "/")
	if authURL == "" {
		authURL = "https://auth.krewire.com"
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, authURL+"/api/userinfo", nil)
	if err != nil {
		return nil, false
	}
	if c := r.Header.Get("Cookie"); c != "" {
		req.Header.Set("Cookie", c)
	}
	if a := r.Header.Get("Authorization"); a != "" {
		req.Header.Set("Authorization", a)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil, false
	}
	defer resp.Body.Close()
	var p Principal
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil || p.Email == "" {
		return nil, false
	}
	return &p, true
}
`,
		},
	}
	return writeVariant(opts.Dir, files)
}

func equipMCP(opts EquipOptions) ([]string, error) {
	name := opts.Name
	if name == "" {
		name = "krewire-app"
	}
	files := []file{
		{
			name: "mcp/server.go",
			body: fmt.Sprintf(`package mcp

import (
	"net/http"
	"os"
	"strings"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
)

// NewHandler creates an authenticated MCP HTTP handler backed by KrewireAuthenticator.
func NewHandler() http.Handler {
	authURL := strings.TrimRight(strings.TrimSpace(os.Getenv("AUTH_URL")), "/")
	if authURL == "" {
		authURL = "https://auth.krewire.com"
	}
	srv := mcpserver.New(
		mcpserver.WithServerInfo(%q, "0.1.0"),
		mcpserver.WithAuthenticator(mcpauth.NewKrewireAuthenticator(authURL)),
	)
	return mcpserver.NewHTTPHandler(srv, mcpserver.HTTPOptions{})
}
`, name),
		},
		{
			name: "mcp/server_test.go",
			body: `package mcp

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewHandler_RequiresAuth(t *testing.T) {
	h := NewHandler()
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rec.Code)
	}
}
`,
		},
	}
	return writeVariant(opts.Dir, files)
}

func equipDocker(opts EquipOptions) ([]string, error) {
	name := strings.ToLower(strings.ReplaceAll(opts.Name, "_", "-"))
	if name == "" {
		name = "app"
	}
	dbName := strings.ReplaceAll(name, "-", "_")
	envPrefix := strings.ToUpper(dbName)

	files := []file{
		{
			name: "Dockerfile",
			body: fmt.Sprintf(`FROM golang:1.27-alpine AS builder
WORKDIR /workspace
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -buildid=" -o /bin/%s .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata wget
WORKDIR /app
COPY --from=builder /bin/%s /app/%s
EXPOSE 8080
ENV PORT=8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD sh -c 'wget --quiet --tries=1 --spider "http://127.0.0.1:${PORT:-8080}/healthz"' || exit 1
CMD ["/app/%s"]
`, name, name, name, name),
		},
		{
			name: "docker-compose.yml",
			body: fmt.Sprintf(`name: %s

services:
  %s-db:
    image: postgres:16-alpine
    container_name: %s-db
    restart: unless-stopped
    environment:
      POSTGRES_DB: "${%s_DB_NAME:-%s}"
      POSTGRES_USER: "${%s_DB_USER:-krewire}"
      POSTGRES_PASSWORD: "${%s_DB_PASSWORD:-changeme}"
    volumes:
      - %s-pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U ${%s_DB_USER:-krewire} -d ${%s_DB_NAME:-%s}"]
      interval: 10s
      timeout: 5s
      retries: 5

  %s-api:
    build: .
    container_name: %s-api
    restart: unless-stopped
    depends_on:
      %s-db:
        condition: service_healthy
    env_file:
      - path: .env
        required: false
    environment:
      APP_ENV: production
      PORT: 18080
      %s_DATABASE_DSN: "postgres://${%s_DB_USER:-krewire}:${%s_DB_PASSWORD:-changeme}@%s-db:5432/${%s_DB_NAME:-%s}?sslmode=disable"

  %s:
    build: .
    container_name: %s
    restart: unless-stopped
    depends_on:
      %s-api:
        condition: service_healthy
    ports:
      - "127.0.0.1:${PORT:-8080}:8080"
    env_file:
      - path: .env
        required: false
    environment:
      APP_ENV: production
      PORT: 8080
      API_URL: "http://%s-api:18080"

volumes:
  %s-pgdata:
`, name, name, name, envPrefix, dbName, envPrefix, envPrefix, name, envPrefix, envPrefix, dbName, name, name, name, envPrefix, envPrefix, envPrefix, name, envPrefix, dbName, name, name, name, name, name),
		},
		{
			name: ".env.example",
			body: `APP_ENV=local
PORT=8080
APP_KEY=
KREWIRE_API_KEY=
AUTH_URL=https://auth.krewire.com
`,
		},
	}
	return writeVariant(opts.Dir, files)
}
