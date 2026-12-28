package app

import "pkg.krewire.com/go/app/view"

// attachConfiguredSSR binds Config.SSREndpoint to configured engines (defaulting
// to vue, jsx, tsx, astro, svelte, blade, livewire) without clobbering .kiw/.go/.md.
func (a *Application) attachConfiguredSSR() {
	if a == nil || a.renderers == nil || a.cfg.SSREndpoint == "" {
		return
	}
	ssrAdapter := view.NewHTTPSSRAdapter(a.cfg.SSREndpoint)
	ssrAdapter.Timeout = a.cfg.SSRTimeout
	engines := a.cfg.SSREngines
	if len(engines) == 0 {
		engines = []string{"vue", "jsx", "tsx", "astro", "svelte", "blade", "livewire"}
	}
	a.renderers.AttachSSR(ssrAdapter.Render, engines...)
}
