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
		"model.go":        moduleModelTemplate(slug, pascal),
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

// Module wires the %s domain vertical slice into a Krewire Framework application.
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

func (m *Module) Register(app *krewire.Application) error {
	m.handler.RegisterRoutes(app)
	return nil
}

func (m *Module) Boot(_ context.Context, _ *krewire.Application) error { return nil }

func (m *Module) Shutdown(_ context.Context) error { return nil }
`, pkg, pascal, pascal, pkg)
}

func moduleModelTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

// %s represents the core domain entity for the %s module.
type %s struct {
	ID   string `+"`json:\"id\"`"+`
	Name string `+"`json:\"name\"`"+`
}
`, pkg, pascal, pkg, pascal)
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
	"strings"
)

// Service encapsulates business rules for the %s module.
type Service struct {
	store Store
}

// NewService constructs a Service backed by the given Store port.
func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) List(ctx context.Context) ([]%s, error) {
	return s.store.List(ctx)
}

func (s *Service) Create(ctx context.Context, id, name string) (%s, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return %s{}, fmt.Errorf("%s: name is required")
	}
	item := %s{ID: id, Name: name}
	if err := s.store.Create(ctx, item); err != nil {
		return %s{}, err
	}
	return item, nil
}
`, pkg, pkg, pascal, pascal, pascal, pkg, pascal, pascal)
}

func moduleHandlerTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import (
	"encoding/json"
	"net/http"

	"pkg.krewire.com/go/app"
	"pkg.krewire.com/go/web/router"
)

// Handler exposes HTTP/JSON endpoints for the %s module.
type Handler struct {
	service *Service
}

// NewHandler constructs a Handler backed by Service.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// RegisterRoutes mounts the module's routes onto the Krewire Framework application.
func (h *Handler) RegisterRoutes(app *krewire.Application) {
	app.Router().Get("/api/%s", func(w http.ResponseWriter, r *http.Request, _ router.Params) {
		items, err := h.service.List(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	})
}
`, pkg, pascal, pkg)
}

func moduleTestTemplate(pkg, pascal string) string {
	return fmt.Sprintf(`package %s

import (
	"context"
	"testing"
)

func TestService_CreateAndList(t *testing.T) {
	svc := NewService(NewMemoryStore())
	if _, err := svc.Create(context.Background(), "1", "Sample %s"); err != nil {
		t.Fatalf("create failed: %%v", err)
	}
	items, err := svc.List(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 item, got %%d (err=%%v)", len(items), err)
	}
}
`, pkg, pascal)
}
