package scaffold

import (
	"fmt"
	"strings"
)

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
