package process

import (
	"context"
	"testing"
)

func TestFakeRunnerAndRealEcho(t *testing.T) {
	r, fake := NewFake()
	fake.Stub("git status", 0, "clean\n", "")

	res, err := r.Command("git", "status").Run(context.Background())
	if err != nil || !res.OK() || res.Stdout != "clean\n" {
		t.Fatalf("fake Run = (%+v, %v)", res, err)
	}
	if !fake.Ran("git status") {
		t.Fatal("expected git status to be recorded")
	}

	realRunner := NewRunner()
	realRes, err := realRunner.Command("echo", "krewire").Run(context.Background())
	if err != nil || !realRes.OK() || realRes.Stdout != "krewire\n" {
		t.Fatalf("real Run = (%+v, %v)", realRes, err)
	}
}
