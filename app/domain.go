package krewire

import (
	"context"

	"pkg.krewire.com/go/web/router"
)

// Domain represents a self-contained vertical domain slice (bounded context)
// that owns its own services, controllers, and HTTP routes.
type Domain interface {
	Name() string
	Register(app *Application) error
	Routes(r *router.Router)
}

// BootableDomain is an optional Domain extension that executes a Boot hook
// after all domains and providers have completed Register.
type BootableDomain interface {
	Domain
	Boot(ctx context.Context, app *Application) error
}

type domainProvider struct {
	domain Domain
}

func (p domainProvider) Name() string { return "domain:" + p.domain.Name() }

func (p domainProvider) Register(app *Application) error {
	if err := p.domain.Register(app); err != nil {
		return err
	}
	app.RegisterRoutes(p.domain.Routes)
	return nil
}

func (p domainProvider) Boot(ctx context.Context, app *Application) error {
	if bd, ok := p.domain.(BootableDomain); ok {
		return bd.Boot(ctx, app)
	}
	return nil
}

// RegisterDomains registers one or more Domain slices with the Application so
// each domain's services and routes are wired automatically during Boot.
func (a *Application) RegisterDomains(domains ...Domain) *Application {
	for _, d := range domains {
		if d != nil {
			a.Use(domainProvider{domain: d})
		}
	}
	return a
}
