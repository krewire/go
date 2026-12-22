package discovery_test

import (
	"context"
	"encoding/json"
	"testing"

	"pkg.krewire.com/go/core/discovery"
)

type static map[string][]discovery.Endpoint

func (s static) Discover(_ context.Context, name string) ([]discovery.Endpoint, error) {
	return s[name], nil
}

func TestDiscovererContract(t *testing.T) {
	var d discovery.Discoverer = static{"api": {{ID: "a1", Address: "127.0.0.1:8080"}}}
	eps, err := d.Discover(context.Background(), "api")
	if err != nil || len(eps) != 1 || eps[0].Address != "127.0.0.1:8080" {
		t.Fatalf("Discover = %v, %v", eps, err)
	}
}

// The JSON shape is part of the registry wire format; keep it stable.
func TestEndpointJSON(t *testing.T) {
	b, err := json.Marshal(discovery.Endpoint{ID: "a1", Address: "h:1"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"id":"a1","address":"h:1"}`; got != want {
		t.Fatalf("json = %s, want %s", got, want)
	}
}
