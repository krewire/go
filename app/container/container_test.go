package container_test

import (
	"testing"

	"pkg.krewire.com/go/app/container"
)

type sampleService struct {
	ID string
}

func TestContainerBindResolveAndSingleton(t *testing.T) {
	c := container.New(nil)
	c.Bind("name", "krewire")

	val, ok := c.Resolve("name")
	if !ok || val.(string) != "krewire" {
		t.Fatalf("Resolve(name) = (%v, %v), want (krewire, true)", val, ok)
	}

	calls := 0
	if err := container.Singleton[*sampleService](c, func() *sampleService {
		calls++
		return &sampleService{ID: "svc-1"}
	}); err != nil {
		t.Fatalf("Singleton: %v", err)
	}

	s1, err := container.Get[*sampleService](c)
	if err != nil {
		t.Fatalf("Get #1: %v", err)
	}
	s2, err := container.Get[*sampleService](c)
	if err != nil {
		t.Fatalf("Get #2: %v", err)
	}
	if s1 != s2 || calls != 1 {
		t.Fatalf("expected singleton instance (calls=%d)", calls)
	}
}
