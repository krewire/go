package i18n

import (
	"pkg.krewire.com/go/core/app"
)

// AppProvider returns an app.Provider that registers *Bundle and *Translator
// singletons into the application container. If a Config (or *Config) is
// registered in the container, it is applied to the bundle automatically.
//
// The adapter lives beside the bundle: i18n depends downward on the core
// application container, and the container never names i18n. It replaces
// pkg.krewire.com/go/core/app.I18nProvider, which made the core layer import
// the web module.
func AppProvider(bundle *Bundle) app.Provider {
	return app.ProviderFunc(func(c *app.Container) error {
		if err := app.Singleton[*Bundle](c, func() *Bundle {
			if config, err := app.Resolve[Config](c); err == nil {
				WithConfig(config)(bundle)
			} else if configPtr, err := app.Resolve[*Config](c); err == nil && configPtr != nil {
				WithConfig(*configPtr)(bundle)
			}
			return bundle
		}); err != nil {
			return err
		}

		return app.Singleton[*Translator](c, func() *Translator {
			b, err := app.Resolve[*Bundle](c)
			if err != nil || b == nil {
				b = bundle
			}
			if b == nil {
				return NewTranslator(nil, "en")
			}
			return b.ForLocale(b.DefaultLocale())
		})
	})
}

// AppProviderWithConfig returns an app.Provider that explicitly binds a Config,
// *Bundle, and *Translator into the application container. It replaces
// pkg.krewire.com/go/core/app.I18nProviderWithConfig.
func AppProviderWithConfig(bundle *Bundle, config Config) app.Provider {
	return app.ProviderFunc(func(c *app.Container) error {
		if err := app.Singleton[Config](c, func() Config {
			return config
		}); err != nil {
			return err
		}
		if bundle != nil {
			WithConfig(config)(bundle)
		}
		return AppProvider(bundle).Register(c)
	})
}
