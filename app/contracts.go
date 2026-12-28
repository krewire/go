package app

import (
	"context"
	"net/http"

	appdata "pkg.krewire.com/go/app/data"
	apphttp "pkg.krewire.com/go/app/http"
	appkernel "pkg.krewire.com/go/app/kernel"
	appsec "pkg.krewire.com/go/app/security"
	appterm "pkg.krewire.com/go/app/term"
	appview "pkg.krewire.com/go/app/view"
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
	View               = appview.View
	ViewLifecycle      = appview.ViewLifecycle
	BaseViewLifecycle  = appview.BaseViewLifecycle
	ViewPhase          = appview.ViewPhase
	RefreshMode        = appview.RefreshMode
	RenderResult       = appview.RenderResult
	Renderer           = appview.Renderer
	RendererFunc       = appview.RendererFunc
	KiwRenderer        = appview.KiwRenderer
	GoUIRenderer       = appview.GoUIRenderer
	GoComponentBuilder = appview.GoComponentBuilder
	MarkdownRenderer   = appview.MarkdownRenderer
	IslandRenderer     = appview.IslandRenderer
	BladeRenderer      = appview.BladeRenderer
	LivewireRenderer   = appview.LivewireRenderer
	TUIRenderer        = appview.TUIRenderer
	TermKernel         = appterm.Kernel
	TermRouter         = appterm.Router
	TermContext        = appterm.Context
	TermCommand        = appterm.Command
	TermMiddleware     = appterm.Middleware
	SSRFunc            = appview.SSRFunc
	SSRRequest         = appview.SSRRequest
	SSRResponse        = appview.SSRResponse
	HTTPSSRAdapter     = appview.HTTPSSRAdapter
	CommandSSRAdapter  = appview.CommandSSRAdapter
	RendererRegistry   = appview.RendererRegistry
)

// View refresh strategy constants.
const (
	RefreshFull    = appview.RefreshFull
	RefreshPartial = appview.RefreshPartial
	RefreshStream  = appview.RefreshStream
)

// Re-exported constructors and error helpers.
var (
	NewLog                   = corelog.New
	NewEventBus              = event.NewBus
	NewBaseEvent             = event.NewBaseEvent
	NewGate                  = appsec.NewGate
	ErrForbidden             = appsec.ErrForbidden
	NewView                  = appview.NewView
	NewRendererRegistry      = appview.NewRendererRegistry
	NewGoUIRenderer          = appview.NewGoUIRenderer
	NewTUIRenderer           = appview.NewTUIRenderer
	NewTermKernel            = appterm.NewKernel
	NewTermRouter            = appterm.NewRouter
	NewBladeRenderer         = appview.NewBladeRenderer
	NewLivewireRenderer      = appview.NewLivewireRenderer
	NewHTTPSSRAdapter        = appview.NewHTTPSSRAdapter
	NewCommandSSRAdapter     = appview.NewCommandSSRAdapter
	DetectViewEngine         = appview.DetectEngine
	RegisterDefaultRenderers = appview.RegisterDefaultEngines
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
