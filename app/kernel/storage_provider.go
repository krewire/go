package app

import (
	"pkg.krewire.com/go/cloud/storage"
)

type storageProvider struct {
	kv storage.KV
}

func (p *storageProvider) Register(c *Container) error {
	kv := p.kv
	return Singleton[*storage.KV](c, func() *storage.KV { return &kv })
}

func (p *storageProvider) Boot(_ *Container) error { return nil }

// StorageProvider returns an app.Provider registering kv as the container-wide
// KV singleton so application modules resolve storage.KV during assembly.
func StorageProvider(kv storage.KV) Provider {
	return &storageProvider{kv: kv}
}
