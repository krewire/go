package storage

import (
	"pkg.krewire.com/go/core/app"
)

// AppProvider returns an app.Provider registering kv as the container-wide KV
// singleton so application modules resolve *KV during assembly.
//
// The adapter lives in the storage package: storage depends downward on the
// core application container, and the container never names cloud. It
// replaces pkg.krewire.com/go/core/app.StorageProvider, which made the core
// layer import the cloud module.
func AppProvider(kv KV) app.Provider {
	return app.ProviderFunc(func(c *app.Container) error {
		return app.Singleton[*KV](c, func() *KV { return &kv })
	})
}
