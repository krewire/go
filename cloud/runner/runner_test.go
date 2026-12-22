package runner_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/cloud/runner"
	"pkg.krewire.com/go/cloud/service"
	corerunner "pkg.krewire.com/go/core/runner"
)

type dummyRegistry struct{}

func (dummyRegistry) Set(string, any) error  { return nil }
func (dummyRegistry) Get(string) (any, bool) { return nil, false }

// The cloud names are aliases of the core-owned contract, so values flow
// between packages that import either path.
func TestAliasesAreCoreTypes(t *testing.T) {
	called := false
	var r runner.Runner = corerunner.Func(func(_ context.Context, _ service.Registry) error {
		called = true
		return nil
	})
	var _ corerunner.Runner = runner.Func(nil)
	if err := r.Run(context.Background(), dummyRegistry{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Fatal("expected runner func to be called")
	}
}
