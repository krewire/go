package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func generateModule(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	slug := strings.ReplaceAll(toSlug(name), "-", "_")
	if slug == "" {
		return fmt.Errorf("invalid module name %q", name)
	}

	destDir := filepath.Join(root, "app", "modules", slug)
	if _, err := os.Stat(destDir); err == nil {
		rel, _ := filepath.Rel(root, destDir)
		return fmt.Errorf("module already exists at %s", filepath.ToSlash(rel))
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	files := map[string]string{
		"module.go":       moduleEntryTemplate(slug, pascal),
		"entity.go":       domainEntityTemplate(slug, pascal),
		"model.go":        domainModelTemplate(slug, pascal),
		"dto.go":          domainDTOTemplate(slug, pascal, true),
		"store.go":        moduleStoreTemplate(slug, pascal),
		"service.go":      moduleServiceTemplate(slug, pascal),
		"handler.go":      moduleHandlerTemplate(slug, pascal),
		slug + "_test.go": moduleTestTemplate(slug, pascal),
	}

	for fname, content := range files {
		target := filepath.Join(destDir, fname)
		if err := safeWriteArtifact(root, target, []byte(content)); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, target)
		fmt.Printf("created %s\n", filepath.ToSlash(rel))
	}
	return nil
}

func moduleEntryTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import (
	"context"

	"pkg.krewire.com/go/app"
)

// Module wires the %s domain vertical slice into a Krewire App application.
type Module struct {
	store   Store
	service *Service
	handler *Handler
}

// NewModule constructs an initialized %s module.
func NewModule() *Module {
	st := NewMemoryStore()
	svc := NewService(st)
	return &Module{
		store:   st,
		service: svc,
		handler: NewHandler(svc),
	}
}

func (m *Module) Name() string { return %q }

func (m *Module) Register(a *app.App) error {
	a.RegisterController("/api/%s", m.handler)
	return nil
}

func (m *Module) Boot(_ context.Context, _ *app.App) error { return nil }

func (m *Module) Shutdown(_ context.Context) error { return nil }
`, pkg, pascal, pascal, pkg, pkg)
}

func moduleStoreTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import (
	"context"
	"sync"
)

// Store defines the persistence port for %s entities (zero vendor lock-in).
type Store interface {
	List(ctx context.Context) ([]%s, error)
	Create(ctx context.Context, item %s) error
}

// MemoryStore provides a thread-safe default Store implementation.
type MemoryStore struct {
	mu    sync.RWMutex
	items []%s
}

// NewMemoryStore initializes an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

func (s *MemoryStore) List(_ context.Context) ([]%s, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]%s, len(s.items))
	copy(out, s.items)
	return out, nil
}

func (s *MemoryStore) Create(_ context.Context, item %s) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, item)
	return nil
}
`, pkg, pascal, pascal, pascal, pascal, pascal, pascal, pascal)
}

func moduleServiceTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import (
	"context"
	"fmt"

	"pkg.krewire.com/go/app"
)

// Service encapsulates business rules for the %s module.
type Service struct {
	store Store
}

var _ app.Service = (*Service)(nil)

// NewService constructs a Service backed by the given Store port.
func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Name() string { return %q }

func (s *Service) List(ctx context.Context) ([]%s, error) {
	return s.store.List(ctx)
}

func (s *Service) Create(ctx context.Context, id int64) (%s, error) {
	if id <= 0 {
		return %s{}, fmt.Errorf("%s: id must be positive")
	}
	item := %s{ID: id}
	if err := s.store.Create(ctx, item); err != nil {
		return %s{}, err
	}
	return item, nil
}
`, pkg, pkg, pkg, pascal, pascal, pascal, pkg, pascal, pascal)
}

func moduleHandlerTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import (
	"net/http"

	"pkg.krewire.com/go/app"
)

// Handler exposes HTTP/JSON endpoints for the %s module.
type Handler struct {
	app.BaseController
	service *Service
}

// NewHandler constructs a Handler backed by Service.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register mounts the module's routes onto the router.
func (h *Handler) Register(r *app.Router) {
	r.Get("/", h.Handle(h.List))
}

// List returns all %s records.
func (h *Handler) List(req *app.Request, res *app.Response) error {
	items, err := h.service.List(req.Context())
	if err != nil {
		return err
	}
	return res.JSON(http.StatusOK, map[string]any{"items": items})
}
`, pkg, pascal, pkg)
}

func moduleTestTemplate(pkg, _ string) string {
	return fmt.Sprintf(`package %s

import (
	"context"
	"testing"
)

func TestService_CreateAndList(t *testing.T) {
	svc := NewService(NewMemoryStore())
	if _, err := svc.Create(context.Background(), 1); err != nil {
		t.Fatalf("create failed: %%v", err)
	}
	items, err := svc.List(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 item, got %%d (err=%%v)", len(items), err)
	}
}
`, pkg)
}
