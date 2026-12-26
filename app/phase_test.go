package app_test

import (
	"context"
	"slices"
	"testing"

	"pkg.krewire.com/go/app"
)

func TestAppPhaseTransitions(t *testing.T) {
	t.Setenv("APP_KEY", "test-secret-key-32-bytes-minimum!!")

	a := app.New(app.Config{Name: "phase-test", Environment: "testing"})
	if a.Phase() != app.PhaseCreated {
		t.Fatalf("initial Phase() = %q, want %q", a.Phase(), app.PhaseCreated)
	}

	var seen []app.AppPhase
	a.OnPhaseChange(func(_, next app.AppPhase) {
		seen = append(seen, next)
	})

	err := a.RunWith(context.Background(), app.RunnerFunc(func(_ context.Context, _ app.ServiceRegistry) error {
		if a.Phase() != app.PhaseReady {
			t.Fatalf("during runner Phase() = %q, want %q", a.Phase(), app.PhaseReady)
		}
		return nil
	}))
	if err != nil {
		t.Fatalf("RunWith failed: %v", err)
	}

	want := []app.AppPhase{
		app.PhaseBeforeBoot,
		app.PhaseMigrating,
		app.PhaseRegistering,
		app.PhaseBooting,
		app.PhaseStarting,
		app.PhaseReady,
		app.PhaseDraining,
		app.PhaseStopping,
		app.PhaseStopped,
	}
	if !slices.Equal(seen, want) {
		t.Fatalf("AppPhase transitions = %v, want %v", seen, want)
	}
	if a.Phase() != app.PhaseStopped {
		t.Fatalf("final Phase() = %q, want %q", a.Phase(), app.PhaseStopped)
	}
}
