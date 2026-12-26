package scaffold

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reCreate = regexp.MustCompile(`^create_(.+?)(?:_table)?$`)
	reAdd    = regexp.MustCompile(`^(?:add|update|remove|change|alter)_(.+)_(?:to|from|in)_(.+?)(?:_table)?$`)
)

func chapterTemplate(title string, nextOrder int) string {
	return fmt.Sprintf(`---
title: "%s"
description: "Overview and guide for %s"
order: %d
tags:
  - docs
  - guide
---

# %s

Write your chapter content here in Markdown.
`, title, title, nextOrder, title)
}

func componentTemplate(pascal, slug string) string {
	return fmt.Sprintf(`{{/* components/%[1]s.kiw — use as <%[1]s title="…" variant="…">…</%[1]s>.
     Props are read lower-camel ({title}, {variant}); callers may write
     title= or Title=, aria-label= or ariaLabel= (lenient prop casing).
     {body} is the child content of a paired tag. */}}
<div class="{{class "kui-card" .Variant "default" .Class}} kui-%[2]s" data-kui-component="%[1]s">
  {#if title}<h3 class="kui-card-title">{title}</h3>{/if}
  {#if body}<div class="kui-card-body">{body}</div>{/if}
</div>
`, pascal, slug)
}

func pageTemplate(title, slug string) string {
	return fmt.Sprintf(`---
title: "%s"
layout: "Base"
---

<section class="kui-container kui-py-8 kui-page-%s">
  <h1 class="kui-text-3xl kui-font-black kui-tracking-tight kui-mb-3">{{.Title}}</h1>
  <p class="kui-text-sm kui-text-muted">Content for %s page.</p>
</section>
`, title, slug, title)
}

func handlerTemplate(pkg, pascal, name string) string {
	return fmt.Sprintf(`package %s

import (
	"net/http"
)

// %sHandler handles HTTP requests for %s.
func %sHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`+"`"+`{"status":"ok","handler":"%sHandler"}`+"`"+`))
}
`, pkg, pascal, name, pascal, pascal)
}

func migrationTemplate(name, createdAt string) string {
	return fmt.Sprintf(`-- Migration: %s
-- Created at: %s

-- +up
-- Write your UP migration SQL here:


-- +down
-- Write your DOWN migration SQL here:

`, name, createdAt)
}

func goMigrationTemplate(pkgName, version, slug string) string {
	if m := reCreate.FindStringSubmatch(slug); len(m) == 2 {
		table := m[1]
		if table == "users" {
			return fmt.Sprintf(`package %s

import (
	"context"

	"pkg.krewire.com/go/data/migrate"
	"pkg.krewire.com/go/data/schema"
)

func init() {
	migrate.Register(&migrate.GoMigration{
		Version: "%s",
		Name:    "%s",
		Up: func(ctx context.Context, s *schema.Builder) error {
			return s.Create("%s", func(table *schema.Blueprint) {
				table.ID()
				table.String("name", 255).NotNull()
				table.String("email", 255).Unique().NotNull()
				table.Timestamp("email_verified_at").Nullable()
				table.String("password", 255).NotNull()
				table.RememberToken()
				table.Timestamps()
			})
		},
		Down: func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists("%s")
		},
	})
}
`, pkgName, version, slug, table, table)
		}

		return fmt.Sprintf(`package %s

import (
	"context"

	"pkg.krewire.com/go/data/migrate"
	"pkg.krewire.com/go/data/schema"
)

func init() {
	migrate.Register(&migrate.GoMigration{
		Version: "%s",
		Name:    "%s",
		Up: func(ctx context.Context, s *schema.Builder) error {
			return s.Create("%s", func(table *schema.Blueprint) {
				table.ID()
				// Add columns here (e.g. table.String("name", 255).NotNull())...
				table.Timestamps()
			})
		},
		Down: func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists("%s")
		},
	})
}
`, pkgName, version, slug, table, table)
	}

	if m := reAdd.FindStringSubmatch(slug); len(m) == 3 {
		col := m[1]
		table := m[2]
		return fmt.Sprintf(`package %s

import (
	"context"

	"pkg.krewire.com/go/data/migrate"
	"pkg.krewire.com/go/data/schema"
)

func init() {
	migrate.Register(&migrate.GoMigration{
		Version: "%s",
		Name:    "%s",
		Up: func(ctx context.Context, s *schema.Builder) error {
			return s.Table("%s", func(table *schema.Blueprint) {
				table.String("%s", 255).Nullable()
			})
		},
		Down: func(ctx context.Context, s *schema.Builder) error {
			return s.Table("%s", func(table *schema.Blueprint) {
				table.DropColumn("%s")
			})
		},
	})
}
`, pkgName, version, slug, table, col, table, col)
	}

	return fmt.Sprintf(`package %s

import (
	"context"

	"pkg.krewire.com/go/data/migrate"
	"pkg.krewire.com/go/data/schema"
)

func init() {
	migrate.Register(&migrate.GoMigration{
		Version: "%s",
		Name:    "%s",
		Up: func(ctx context.Context, s *schema.Builder) error {
			// Write forward schema changes here:
			// return s.Create("example", func(table *schema.Blueprint) {
			// 	table.ID()
			// 	table.Timestamps()
			// })
			return nil
		},
		Down: func(ctx context.Context, s *schema.Builder) error {
			// Write rollback schema changes here:
			// return s.DropIfExists("example")
			return nil
		},
	})
}
`, pkgName, version, slug)
}

func migrationsPackageTemplate(pkgName string) string {
	return fmt.Sprintf(`// Package %s contains database schema migrations.
package %s

import (
	"context"

	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/migrate"
)

// Up applies all registered Go migrations to db.
func Up(ctx context.Context, db *data.DB) error {
	return migrate.UpGo(ctx, db)
}

// Down rolls back the last registered Go migration (or n steps).
func Down(ctx context.Context, db *data.DB, steps ...int) error {
	return migrate.DownGo(ctx, db, steps...)
}

// Status returns the migration status for all registered Go migrations.
func Status(ctx context.Context, db *data.DB) ([]migrate.Status, error) {
	return migrate.StatusGo(ctx, db)
}
`, pkgName, pkgName)
}

func modelTemplate(pascal string) string {
	return fmt.Sprintf(`package models

import "time"

// %s represents the %s domain model (free of database tags or table names).
type %s struct {
	ID        int64     `+"`"+`json:"id"`+"`"+`
	CreatedAt time.Time `+"`"+`json:"created_at"`+"`"+`
	UpdatedAt time.Time `+"`"+`json:"updated_at"`+"`"+`
}
`, pascal, pascal, pascal)
}

func domainEntityTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import "time"

// %sEntity represents the pure %s domain entity, free of transport or database tags.
type %sEntity struct {
	ID        int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ToModel converts %sEntity into the %s persistence model.
func (e %sEntity) ToModel() %s {
	return %s{
		ID:        e.ID,
		CreatedAt: e.CreatedAt,
		UpdatedAt: e.UpdatedAt,
	}
}
`, pkg, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal)
}

func domainModelTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import "time"

// %s represents the %s model (free of database tags or table names).
type %s struct {
	ID        int64     `+"`"+`json:"id"`+"`"+`
	CreatedAt time.Time `+"`"+`json:"created_at"`+"`"+`
	UpdatedAt time.Time `+"`"+`json:"updated_at"`+"`"+`
}

// ToEntity converts %s into the pure %sEntity domain representation.
func (m %s) ToEntity() %sEntity {
	return %sEntity{
		ID:        m.ID,
		CreatedAt: m.CreatedAt,
		UpdatedAt: m.UpdatedAt,
	}
}
`, pkg, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal)
}

func domainDTOTemplate(pkg, pascal string, withEntity bool) string {
	base := fmt.Sprintf(`package %s

import (
	"time"

	"pkg.krewire.com/go/security/validation"
)

// %sDTO is the transport data transfer object for %s.
type %sDTO struct {
	ID        int64     `+"`"+`json:"id"`+"`"+`
	CreatedAt time.Time `+"`"+`json:"created_at"`+"`"+`
	UpdatedAt time.Time `+"`"+`json:"updated_at"`+"`"+`
}

// Create%sRequest represents the input payload for creating a %s.
type Create%sRequest struct {
}

// Validate checks struct validation tags on Create%sRequest.
func (r *Create%sRequest) Validate() error {
	return validation.Struct(r)
}

// Update%sRequest represents the input payload for updating a %s.
type Update%sRequest struct {
}

// Validate checks struct validation tags on Update%sRequest.
func (r *Update%sRequest) Validate() error {
	return validation.Struct(r)
}
`, pkg, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal)

	if !withEntity {
		return base
	}

	return base + fmt.Sprintf(`
// ToDTO converts %sEntity into its %sDTO transport payload.
func (e %sEntity) ToDTO() %sDTO {
	return %sDTO{
		ID:        e.ID,
		CreatedAt: e.CreatedAt,
		UpdatedAt: e.UpdatedAt,
	}
}

// ToEntity converts %sDTO back into a pure %sEntity.
func (d %sDTO) ToEntity() %sEntity {
	return %sEntity{
		ID:        d.ID,
		CreatedAt: d.CreatedAt,
		UpdatedAt: d.UpdatedAt,
	}
}
`, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal)
}

func domainRepositoryTemplate(pkg, pascal, table string) string {
	return fmt.Sprintf(`package %s

import (
	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/repository"
)

const %sTable = "%s"

// Repository provides type-safe persistence for %s using Krewire ORM.
type Repository struct {
	*repository.BaseRepository[%s]
}

// NewRepository binds %s to the %q database table.
func NewRepository(db *data.DB) *Repository {
	return &Repository{
		BaseRepository: repository.New[%s](db, %sTable),
	}
}
`, pkg, table, table, pascal, pascal, pascal, table, pascal, table)
}

func middlewareTemplate(pascal string) string {
	return fmt.Sprintf(`package middleware

import (
	"net/http"
)

// %s is an HTTP middleware that wraps the next handler.
func %s(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Pre-handler logic
		next.ServeHTTP(w, r)
		// Post-handler logic
	})
}
`, pascal, pascal)
}

func serviceTemplate(pkg, pascal, lowerFirst string) string {
	return fmt.Sprintf(`package %s

import (
	"context"
)

// %sService defines business operations for %s.
type %sService interface {
	Execute(ctx context.Context) error
}

type %sService struct {
}

// New%sService constructs a new %sService instance.
func New%sService() %sService {
	return &%sService{}
}

func (s *%sService) Execute(ctx context.Context) error {
	return nil
}
`, pkg, pascal, pascal, pascal, lowerFirst, pascal, pascal, pascal, pascal, lowerFirst, lowerFirst)
}

func jobTemplate(pascal string) string {
	return fmt.Sprintf(`package jobs

import (
	"context"
	"log/slog"
)

// %sJob represents a background task.
type %sJob struct {
	Payload string `+"`"+`json:"payload"`+"`"+`
}

// New%sJob creates a new %sJob instance.
func New%sJob(payload string) *%sJob {
	return &%sJob{
		Payload: payload,
	}
}

// Run executes the background job.
func (j *%sJob) Run(ctx context.Context) error {
	slog.Info("executing job", "job", "%sJob", "payload", j.Payload)
	return nil
}
`, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal, pascal)
}

func seederTemplate(pascal string) string {
	name := pascal
	if !strings.HasSuffix(name, "Seeder") {
		name += "Seeder"
	}
	return fmt.Sprintf(`package seeds

import (
	"context"
	"fmt"

	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/seeder"
)

func init() {
	seeder.Register("%s", %s{})
}

// %s seeds data into the database.
type %s struct{}

// Run executes the database seed operation.
func (%s) Run(ctx context.Context, db *data.DB) error {
	fmt.Println("Running %s...")

	// Seed records into the database:
	// Example:
	// _, err := db.Table("users").Insert(map[string]any{...})
	// return err

	return nil
}
`, name, name, name, name, name, name)
}

func factoryTemplate(pascal string) string {
	entity := strings.TrimSuffix(pascal, "Factory")
	factoryName := entity + "Factory"
	return fmt.Sprintf(`package factories

import (
	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/faker"
	"pkg.krewire.com/go/data/seeder"
)

// %s represents the entity generated by this factory.
// Replace or import from your models package as needed.
type %s struct {
	data.BaseModel
}

// %s creates a generic Model Factory for %s.
func %s(db *data.DB) *seeder.Factory[%s] {
	return seeder.NewFactory(db, func(f *faker.Faker) *%s {
		return &%s{
			// Example fields:
			// Name: f.Name(),
		}
	})
}
`, entity, entity, factoryName, entity, factoryName, entity, entity, entity)
}

func repositoryTemplate(pkg, pascal string) string {
	entity := strings.TrimSuffix(pascal, "Repository")
	repoName := entity + "Repository"
	return fmt.Sprintf(`package %s

import (
	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/repository"
)

// %s represents the entity managed by %s.
// Replace or import from your models package as needed.
type %s struct {
	data.BaseModel
}

// %s defines data access operations for %s entities.
type %s interface {
	repository.Repository[%s]
}

// %sImpl implements %s backed by Krewire ORM.
type %sImpl struct {
	*repository.BaseRepository[%s]
}

// New%s creates a new %s instance.
func New%s(db *data.DB) %s {
	return &%sImpl{
		BaseRepository: repository.New[%s](db),
	}
}
`, pkg, entity, repoName, entity, repoName, entity, repoName, entity, repoName, repoName, repoName, entity, repoName, repoName, repoName, repoName, repoName, entity)
}
