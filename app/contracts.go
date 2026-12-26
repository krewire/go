package app

import (
	"context"
	"net/http"

	appdata "pkg.krewire.com/go/app/data"
	apphttp "pkg.krewire.com/go/app/http"
	appkernel "pkg.krewire.com/go/app/kernel"
	appsec "pkg.krewire.com/go/app/security"
	appterm "pkg.krewire.com/go/app/term"
	appui "pkg.krewire.com/go/app/ui"
	corelog "pkg.krewire.com/go/core/log"
	"pkg.krewire.com/go/core/service"
	"pkg.krewire.com/go/messaging/event"
	"pkg.krewire.com/go/web/router"
)

// App is a concise alias for Application.
type App = Application

// Core runtime, container, kernel, and lifecycle runner contracts.
type (
	Container  = appkernel.Container
	Kernel     = apphttp.Kernel
	Runner     = appkernel.Runner
	RunnerFunc = appkernel.RunnerFunc
	Hook       = appkernel.Hook
)

// HTTP routing, middleware, request/response, and error contracts.
type (
	Router     = router.Router
	Middleware = router.Middleware
	Params     = router.Params
	Request    = apphttp.Request
	Response   = apphttp.Response
	Handler    = apphttp.Handler
	AppError   = apphttp.AppError
)

// Structured logging contracts.
type (
	Log            = corelog.Log
	StandardLogger = corelog.StandardLogger
	LogLevel       = corelog.Level
)

// Application service, action, and domain event contracts.
type (
	Service                 = service.Service
	ServiceRegistry         = service.Registry
	Action[In any, Out any] = service.Action[In, Out]
	ActionFunc[In, Out any] = service.ActionFunc[In, Out]

	Event           = event.Event
	BaseEvent       = event.BaseEvent
	EventDispatcher = event.EventDispatcher
	EventBus        = event.EventBus
)

// DTO and authorization policy contracts.
type (
	DTO               = appsec.DTO
	Validatable       = appsec.Validatable
	Policy[T any]     = appsec.Policy[T]
	PolicyFunc[T any] = appsec.PolicyFunc[T]
	Gate              = appsec.Gate
	PolicyGate        = appsec.PolicyGate
)

// Data persistence, ORM, entity, observer, and repository contracts.
type (
	DB                    = appdata.DB
	Db                    = appdata.Db
	Database              = appdata.Database
	Tx                    = appdata.Tx
	Query                 = appdata.Query
	Model                 = appdata.DataModel
	Entity                = appdata.Entity
	TableEntity           = appdata.TableEntity
	BaseModel             = appdata.BaseModel
	BaseEntity            = appdata.BaseEntity
	Observer              = appdata.Observer
	BaseObserver          = appdata.BaseObserver
	ObserverRegistry      = appdata.ObserverRegistry
	Repository[T any]     = appdata.Repository[T]
	BaseRepository[T any] = appdata.BaseRepository[T]
	Pagination[T any]     = appdata.Pagination[T]
)

// Frontend-agnostic view and renderer contracts.
type (
	View               = appui.View
	ViewLifecycle      = appui.ViewLifecycle
	BaseViewLifecycle  = appui.BaseViewLifecycle
	ViewPhase          = appui.ViewPhase
	RefreshMode        = appui.RefreshMode
	RenderResult       = appui.RenderResult
	Renderer           = appui.Renderer
	RendererFunc       = appui.RendererFunc
	KiwRenderer        = appui.KiwRenderer
	GoUIRenderer       = appui.GoUIRenderer
	GoComponentBuilder = appui.GoComponentBuilder
	MarkdownRenderer   = appui.MarkdownRenderer
	IslandRenderer     = appui.IslandRenderer
	BladeRenderer      = appui.BladeRenderer
	LivewireRenderer   = appui.LivewireRenderer
	TUIRenderer        = appui.TUIRenderer
	TermKernel         = appterm.Kernel
	TermRouter         = appterm.Router
	TermContext        = appterm.Context
	TermCommand        = appterm.Command
	TermMiddleware     = appterm.Middleware
	SSRFunc            = appui.SSRFunc
	SSRRequest         = appui.SSRRequest
	SSRResponse        = appui.SSRResponse
	HTTPSSRAdapter     = appui.HTTPSSRAdapter
	CommandSSRAdapter  = appui.CommandSSRAdapter
	RendererRegistry   = appui.RendererRegistry
)

// View refresh strategy constants.
const (
	RefreshFull    = appui.RefreshFull
	RefreshPartial = appui.RefreshPartial
	RefreshStream  = appui.RefreshStream
)

// Re-exported constructors and error helpers.
var (
	NewLog                   = corelog.New
	NewEventBus              = event.NewBus
	NewBaseEvent             = event.NewBaseEvent
	NewGate                  = appsec.NewGate
	ErrForbidden             = appsec.ErrForbidden
	NewView                  = appui.NewView
	NewRendererRegistry      = appui.NewRendererRegistry
	NewGoUIRenderer          = appui.NewGoUIRenderer
	NewTUIRenderer           = appui.NewTUIRenderer
	NewTermKernel            = appterm.NewKernel
	NewTermRouter            = appterm.NewRouter
	NewBladeRenderer         = appui.NewBladeRenderer
	NewLivewireRenderer      = appui.NewLivewireRenderer
	NewHTTPSSRAdapter        = appui.NewHTTPSSRAdapter
	NewCommandSSRAdapter     = appui.NewCommandSSRAdapter
	DetectViewEngine         = appui.DetectEngine
	RegisterDefaultRenderers = appui.RegisterDefaultEngines
	NewObserverRegistry      = appdata.NewObserverRegistry
	Adapt                    = apphttp.Adapt
	BadRequest               = apphttp.BadRequest
	Unauthorized             = apphttp.Unauthorized
	Forbidden                = apphttp.Forbidden
	NotFound                 = apphttp.NotFound
	Conflict                 = apphttp.Conflict
	Unprocessable            = apphttp.Unprocessable
	InternalError            = apphttp.InternalError
)

// NewRepository constructs a generic BaseRepository[T] backed by db.
func NewRepository[T any](db *DB, table ...string) *BaseRepository[T] {
	return appdata.NewRepository[T](db, table...)
}

// BindDTO decodes and validates a JSON request payload into DTO type T.
func BindDTO[T any](r *http.Request) (T, error) {
	return appsec.BindDTO[T](r)
}

// RegisterPolicy binds a typed Policy[T] onto gate.
func RegisterPolicy[T any](g *PolicyGate, p Policy[T]) {
	appsec.RegisterPolicy[T](g, p)
}

// Authorize evaluates action on resource for subject using gate.
func Authorize(ctx context.Context, g Gate, subject any, action string, resource any) error {
	return appsec.Authorize(ctx, g, subject, action, resource)
}
