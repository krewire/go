package event

import (
	"context"
	"testing"
)

func TestZeroValueBus(t *testing.T) {
	var bus Bus
	called := false
	Listen(&bus, func(_ context.Context, s string) error {
		called = s == "hi"
		return nil
	})
	if err := Dispatch(context.Background(), &bus, "hi"); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := bus.Wait(context.Background()); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if !called {
		t.Fatal("expected zero-value Bus listener to run")
	}
}
