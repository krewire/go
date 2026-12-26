package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"pkg.krewire.com/go/app"
	_ "pkg.krewire.com/go/data/db/sqlite"
)

type noteEntity struct {
	app.BaseEntity
	OwnerID string `json:"owner_id" orm:"column:owner_id"`
	Title   string `json:"title" orm:"column:title"`
}

func (noteEntity) TableName() string { return "arch_notes" }

type createNoteDTO struct {
	Title string `json:"title" validate:"required,min:3"`
}

type noteCreatedEvent struct {
	app.BaseEvent
	NoteID int64
	Title  string
}

type noteObserver struct {
	app.BaseObserver
	createdCount int
}

func (o *noteObserver) Created(_ context.Context, _ any) error {
	o.createdCount++
	return nil
}

type notePolicy struct{}

func (notePolicy) Can(_ context.Context, subject any, action string, n noteEntity) (bool, error) {
	return action == "create" || subject == n.OwnerID, nil
}

type createNoteService struct {
	repo   app.Repository[noteEntity]
	events app.EventDispatcher
}

func (s *createNoteService) Name() string { return "notes.create" }

func (s *createNoteService) Execute(ctx context.Context, in createNoteDTO) (*noteEntity, error) {
	n := &noteEntity{OwnerID: "user-1", Title: in.Title}
	if err := s.repo.Create(ctx, n); err != nil {
		return nil, err
	}
	if err := s.events.Dispatch(ctx, noteCreatedEvent{
		BaseEvent: app.NewBaseEvent("note.created"),
		NoteID:    n.ID,
		Title:     n.Title,
	}); err != nil {
		return nil, err
	}
	return n, nil
}

type noteController struct {
	app.BaseController
	action app.Action[createNoteDTO, *noteEntity]
}

func (c *noteController) Register(r *app.Router) {
	r.Post("/", c.Handle(c.Store))
	r.Get("/view", c.Handle(c.Show))
	r.Get("/react", c.Handle(c.ShowReact))
}

func (c *noteController) Store(req *app.Request, res *app.Response) error {
	if err := c.Authorize(req.Context(), "user-1", "create", noteEntity{OwnerID: "user-1"}); err != nil {
		return err
	}
	var dto createNoteDTO
	if err := c.BindAndValidate(req, &dto); err != nil {
		return err
	}
	entity, err := c.action.Execute(req.Context(), dto)
	if err != nil {
		return err
	}
	return res.JSON(http.StatusCreated, entity)
}

func (c *noteController) Show(req *app.Request, res *app.Response) error {
	return c.View(res, req, "notes/show", map[string]string{"Title": "Architecture"})
}

func (c *noteController) ShowReact(req *app.Request, res *app.Response) error {
	return c.Render(res, req, app.View{
		Name:     "NoteCard",
		Engine:   "react",
		Props:    map[string]any{"title": "Frontend Agnostic"},
		Refresh:  app.RefreshPartial,
		Fragment: "note-slot",
	})
}

func TestEndToEndArchitectureContracts(t *testing.T) {
	t.Setenv("APP_KEY", "test-secret-key-32-bytes-minimum!!")

	views := fstest.MapFS{
		"notes/show.kiw": {Data: []byte("<section>{{.Title}}</section>")},
	}

	var lifecycle []string
	var runnerRan bool

	application := app.New(app.Config{
		Name:        "arch-app",
		Environment: "testing",
		DatabaseURL: "sqlite://:memory:",
		DisableCSRF: true,
	}).WithViews(views)

	var a *app.App = application
	a.Log().Info("initializing architecture test")
	a.Log().Warning("sample warning")

	var gate *app.PolicyGate = a.Gate().(*app.PolicyGate)
	app.RegisterPolicy[noteEntity](gate, notePolicy{})

	obs := &noteObserver{}
	var dispatched []string
	a.Events().Subscribe("note.created", func(_ context.Context, ev app.Event) error {
		dispatched = append(dispatched, ev.EventName())
		return nil
	})

	a.UseRenderer(app.RendererFunc{
		EngineName: "react",
		Fn: func(_ context.Context, v app.View) (app.RenderResult, error) {
			return app.RenderResult{
				HTML:        `<div data-react="` + v.Name + `"></div>`,
				ContentType: "text/html; charset=utf-8",
				Refresh:     v.Refresh,
				Fragment:    v.Fragment,
			}, nil
		},
	})

	a.OnBeforeBoot(func(_ context.Context) error {
		lifecycle = append(lifecycle, "before_boot")
		return nil
	}).OnReady(func(_ context.Context) error {
		lifecycle = append(lifecycle, "ready")
		return nil
	}).OnBeforeShutdown(func(_ context.Context) error {
		lifecycle = append(lifecycle, "before_shutdown")
		return nil
	})

	a.Use(app.AppProvider{
		ProviderName: "notes-provider",
		Middlewares: []app.Middleware{
			func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("X-Arch-Middleware", "1")
					next.ServeHTTP(w, r)
				})
			},
		},
		Plugins: []app.Plugin{
			app.PluginFunc{
				PluginName: "audit-plugin",
				OnRegister: func(_ *app.Application) error {
					lifecycle = append(lifecycle, "plugin_register")
					return nil
				},
				OnBoot: func(_ context.Context, _ *app.Application) error {
					lifecycle = append(lifecycle, "plugin_boot")
					return nil
				},
				OnShutdown: func(_ context.Context) error {
					lifecycle = append(lifecycle, "plugin_shutdown")
					return nil
				},
			},
		},
		Hooks: []app.Hook{
			{
				OnStart: func(_ context.Context) error {
					lifecycle = append(lifecycle, "hook_start")
					return nil
				},
				OnStop: func(_ context.Context) error {
					lifecycle = append(lifecycle, "hook_stop")
					return nil
				},
			},
		},
		OnBoot: func(ctx context.Context, ap *app.Application) error {
			lifecycle = append(lifecycle, "provider_boot")
			var db app.Database = ap.DB()
			if _, err := db.Exec(ctx, `CREATE TABLE arch_notes (id INTEGER PRIMARY KEY AUTOINCREMENT, owner_id TEXT, title TEXT, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`); err != nil {
				return err
			}
			ap.DB().Observe(&noteEntity{}, obs)
			repo := app.NewRepository[noteEntity](ap.DB())
			svc := &createNoteService{repo: repo, events: ap.Events()}
			ap.RegisterController("/notes", &noteController{action: svc})
			return nil
		},
	})

	err := a.RunWith(context.Background(), app.RunnerFunc(func(_ context.Context, reg app.ServiceRegistry) error {
		runnerRan = true
		if _, ok := reg.Get("events"); !ok {
			t.Fatal("expected events in service registry")
		}
		if a.Kernel() == nil {
			t.Fatal("expected non-nil Kernel")
		}

		// 1. Validation error (422 Problem Details)
		badReq := httptest.NewRequest(http.MethodPost, "/notes/", bytes.NewBufferString(`{"title":"x"}`))
		badRec := httptest.NewRecorder()
		a.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("POST /notes/ invalid got %d: %s", badRec.Code, badRec.Body.String())
		}

		// 2. Valid create (Controller -> Policy -> DTO -> Action/Service -> Repository/DB/Observer -> Event)
		okReq := httptest.NewRequest(http.MethodPost, "/notes/", bytes.NewBufferString(`{"title":"Clean Architecture"}`))
		okRec := httptest.NewRecorder()
		a.ServeHTTP(okRec, okReq)
		if okRec.Code != http.StatusCreated {
			t.Fatalf("POST /notes/ valid got %d: %s", okRec.Code, okRec.Body.String())
		}
		if okRec.Header().Get("X-Arch-Middleware") != "1" {
			t.Fatal("expected global middleware header from AppProvider")
		}
		var created noteEntity
		if err := json.Unmarshal(okRec.Body.Bytes(), &created); err != nil {
			t.Fatal(err)
		}
		if created.ID == 0 || created.Title != "Clean Architecture" {
			t.Fatalf("unexpected created entity: %+v", created)
		}
		if obs.createdCount != 1 {
			t.Fatalf("observer createdCount = %d, want 1", obs.createdCount)
		}
		if len(dispatched) != 1 || dispatched[0] != "note.created" {
			t.Fatalf("dispatched events = %v, want [note.created]", dispatched)
		}

		// 3. .kiw View rendering
		kiwRec := httptest.NewRecorder()
		a.ServeHTTP(kiwRec, httptest.NewRequest(http.MethodGet, "/notes/view", nil))
		if kiwRec.Code != http.StatusOK || !strings.Contains(kiwRec.Body.String(), "Architecture") {
			t.Fatalf("GET /notes/view = %d %q", kiwRec.Code, kiwRec.Body.String())
		}

		// 4. External frontend-agnostic Renderer
		reactRec := httptest.NewRecorder()
		a.ServeHTTP(reactRec, httptest.NewRequest(http.MethodGet, "/notes/react", nil))
		if reactRec.Code != http.StatusOK || !strings.Contains(reactRec.Body.String(), `data-react="NoteCard"`) {
			t.Fatalf("GET /notes/react = %d %q", reactRec.Code, reactRec.Body.String())
		}
		return nil
	}))
	if err != nil {
		t.Fatalf("RunWith failed: %v", err)
	}
	if !runnerRan {
		t.Fatal("expected runner to execute")
	}

	wantLifecycle := []string{
		"before_boot",
		"plugin_register",
		"provider_boot",
		"plugin_boot",
		"hook_start",
		"ready",
		"before_shutdown",
		"hook_stop",
		"plugin_shutdown",
	}
	if len(lifecycle) != len(wantLifecycle) {
		t.Fatalf("lifecycle = %v, want %v", lifecycle, wantLifecycle)
	}
	for i := range wantLifecycle {
		if lifecycle[i] != wantLifecycle[i] {
			t.Fatalf("lifecycle[%d] = %q, want %q (full=%v)", i, lifecycle[i], wantLifecycle[i], lifecycle)
		}
	}
}
