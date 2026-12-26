package scaffold

import (
	"fmt"
	"regexp"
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
