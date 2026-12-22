package storage

import (
	"context"
	"testing"

	"pkg.krewire.com/go/core/app"
)

func TestAppProvider_BindsIntoContainer(t *testing.T) {
	c, err := app.NewApp(AppProvider(NewMemory())).Build()
	if err != nil {
		t.Fatal(err)
	}
	got, err := app.Resolve[*KV](c)
	if err != nil {
		t.Fatal(err)
	}
	kv := *got
	if err := kv.Put(context.Background(), "k", []byte("v")); err != nil {
		t.Fatal(err)
	}
	val, ok, err := kv.Get(context.Background(), "k")
	if err != nil || !ok || string(val) != "v" {
		t.Errorf("resolved kv broken: %q %v %v", val, ok, err)
	}
}
