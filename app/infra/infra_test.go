package infra_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/app/infra"
	observe "pkg.krewire.com/go/observability/telemetry"
)

func TestInfraRegistryAndReadinessCheck(t *testing.T) {
	reg := infra.NewRegistry()
	reg.Declare(infra.Resource{Name: "primary-db", Type: "postgres", Endpoint: "127.0.0.1:5432"})

	all := reg.Resources()
	if len(all) != 1 || all[0].Name != "primary-db" {
		t.Fatalf("Resources = %+v", all)
	}

	h := observe.NewHealth()
	h.MarkStarted()
	infra.AddReadinessCheck(h, "primary-db", func(context.Context) error { return nil })
	rep := h.Evaluate(context.Background(), observe.ProbeReadiness)
	if rep.Status != observe.StatusPass {
		t.Fatalf("readiness status = %s, want pass", rep.Status)
	}
}
