package app

import (
	"pkg.krewire.com/go/web/i18n"
)

type i18nProvider struct {
	bundle    *i18n.Bundle
	config    *i18n.Config
	hasConfig bool
}

func (p *i18nProvider) Register(c *Container) error {
	if p.hasConfig && p.config != nil {
		cfg := *p.config
		if err := Singleton[i18n.Config](c, func() i18n.Config {
			return cfg
		}); err != nil {
			return err
		}
		if p.bundle != nil {
			i18n.WithConfig(cfg)(p.bundle)
		}
	}
	if err := Singleton[*i18n.Bundle](c, func() *i18n.Bundle {
		if config, err := Resolve[i18n.Config](c); err == nil {
			i18n.WithConfig(config)(p.bundle)
		} else if configPtr, err := Resolve[*i18n.Config](c); err == nil && configPtr != nil {
			i18n.WithConfig(*configPtr)(p.bundle)
		}
		return p.bundle
	}); err != nil {
		return err
	}

	return Singleton[*i18n.Translator](c, func() *i18n.Translator {
		b, err := Resolve[*i18n.Bundle](c)
		if err != nil || b == nil {
			b = p.bundle
		}
		if b == nil {
			return i18n.NewTranslator(nil, "en")
		}
		return b.ForLocale(b.DefaultLocale())
	})
}

func (p *i18nProvider) Boot(_ *Container) error { return nil }

// I18nProvider returns an app.Provider that registers *i18n.Bundle and *i18n.Translator
// singletons into the application container. If an i18n.Config is registered in
// the container, it is applied to the bundle automatically.
func I18nProvider(bundle *i18n.Bundle) Provider {
	return &i18nProvider{bundle: bundle}
}

// I18nProviderWithConfig returns an app.Provider that explicitly binds an i18n.Config,
// *i18n.Bundle, and *i18n.Translator into the application container.
func I18nProviderWithConfig(bundle *i18n.Bundle, config i18n.Config) Provider {
	return &i18nProvider{bundle: bundle, config: &config, hasConfig: true}
}
