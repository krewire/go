package app

import "context"

// Plugin defines a modular runtime extension mounted by the Application
// bootstrapper or an AppProvider. Plugins participate in two-phase Register ->
// Boot initialization and reverse-order Shutdown.
type Plugin interface {
	Name() string
	Version() string
	Register(app *Application) error
	Boot(ctx context.Context, app *Application) error
	Shutdown(ctx context.Context) error
}

// BasePlugin provides default no-op lifecycle methods for embedding in plugins.
type BasePlugin struct{}

func (BasePlugin) Version() string                          { return "0.1.0" }
func (BasePlugin) Register(*Application) error              { return nil }
func (BasePlugin) Boot(context.Context, *Application) error { return nil }
func (BasePlugin) Shutdown(context.Context) error           { return nil }

// PluginFunc adapts callbacks into a Plugin.
type PluginFunc struct {
	PluginName    string
	PluginVersion string
	OnRegister    func(app *Application) error
	OnBoot        func(ctx context.Context, app *Application) error
	OnShutdown    func(ctx context.Context) error
}

func (p PluginFunc) Name() string {
	if p.PluginName != "" {
		return p.PluginName
	}
	return "plugin"
}

func (p PluginFunc) Version() string {
	if p.PluginVersion != "" {
		return p.PluginVersion
	}
	return "0.1.0"
}

func (p PluginFunc) Register(app *Application) error {
	if p.OnRegister != nil {
		return p.OnRegister(app)
	}
	return nil
}

func (p PluginFunc) Boot(ctx context.Context, app *Application) error {
	if p.OnBoot != nil {
		return p.OnBoot(ctx, app)
	}
	return nil
}

func (p PluginFunc) Shutdown(ctx context.Context) error {
	if p.OnShutdown != nil {
		return p.OnShutdown(ctx)
	}
	return nil
}

// UsePlugin mounts one or more runtime Plugins onto the Application.
func (a *Application) UsePlugin(plugins ...Plugin) *Application {
	for _, p := range plugins {
		if p != nil {
			a.plugins = append(a.plugins, p)
		}
	}
	return a
}

// Plugins returns a shallow copy of registered runtime Plugins.
func (a *Application) Plugins() []Plugin {
	out := make([]Plugin, len(a.plugins))
	copy(out, a.plugins)
	return out
}

var (
	_ Plugin = PluginFunc{}
)
