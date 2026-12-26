// Package ui is a backward-compatible alias shim over pkg.krewire.com/go/app/view.
//
// Deprecated: Import pkg.krewire.com/go/app/view directly for new code.
// Standalone zero-dependency UI primitives live in pkg.krewire.com/go/ui.
package ui

import (
	"pkg.krewire.com/go/app/view"
)

// Types re-exported from pkg.krewire.com/go/app/view.
type (
	ViewEngine         = view.ViewEngine
	RefreshMode        = view.RefreshMode
	ViewPhase          = view.ViewPhase
	View               = view.View
	RenderResult       = view.RenderResult
	ViewLifecycle      = view.ViewLifecycle
	BaseViewLifecycle  = view.BaseViewLifecycle
	Renderer           = view.Renderer
	RendererFunc       = view.RendererFunc
	KiwRenderer        = view.KiwRenderer
	GoComponentBuilder = view.GoComponentBuilder
	GoUIRenderer       = view.GoUIRenderer
	MarkdownRenderer   = view.MarkdownRenderer
	TUIRenderer        = view.TUIRenderer
	IslandRenderer     = view.IslandRenderer
	BladeRenderer      = view.BladeRenderer
	LivewireRenderer   = view.LivewireRenderer
	RendererRegistry   = view.RendererRegistry
	SSRFunc            = view.SSRFunc
	SSRRequest         = view.SSRRequest
	SSRResponse        = view.SSRResponse
	HTTPSSRAdapter     = view.HTTPSSRAdapter
	CommandSSRAdapter  = view.CommandSSRAdapter
)

// Constants re-exported from pkg.krewire.com/go/app/view.
const (
	RefreshFull        = view.RefreshFull
	RefreshPartial     = view.RefreshPartial
	RefreshStream      = view.RefreshStream
	PhaseMount         = view.PhaseMount
	PhaseBoot          = view.PhaseBoot
	PhaseHydrate       = view.PhaseHydrate
	PhaseBeforeUpdate  = view.PhaseBeforeUpdate
	PhaseOnUpdate      = view.PhaseOnUpdate
	PhaseAfterUpdate   = view.PhaseAfterUpdate
	DefaultSSRTimeout  = view.DefaultSSRTimeout
	DefaultSSRMaxBytes = view.DefaultSSRMaxBytes
)

// Variables and functions re-exported from pkg.krewire.com/go/app/view.
var (
	SupportedViewEngines   = view.SupportedViewEngines
	InjectCSRF             = view.InjectCSRF
	NewViewEngine          = view.NewViewEngine
	MountSite              = view.MountSite
	ServeStaticDir         = view.ServeStaticDir
	ServeStaticFS          = view.ServeStaticFS
	BuildSite              = view.BuildSite
	RenderNode             = view.RenderNode
	RegisterViews          = view.RegisterViews
	MountAssets            = view.MountAssets
	ServeLanding           = view.ServeLanding
	NewView                = view.NewView
	NewRendererRegistry    = view.NewRendererRegistry
	DetectEngine           = view.DetectEngine
	NewGoUIRenderer        = view.NewGoUIRenderer
	NewTUIRenderer         = view.NewTUIRenderer
	NewBladeRenderer       = view.NewBladeRenderer
	NewLivewireRenderer    = view.NewLivewireRenderer
	NewHTTPSSRAdapter      = view.NewHTTPSSRAdapter
	NewCommandSSRAdapter   = view.NewCommandSSRAdapter
	RegisterDefaultEngines = view.RegisterDefaultEngines
)
