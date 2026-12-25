package conformance

import (
	"testing"

	"pkg.krewire.com/go/infra/engine"
)

func TestApproveCopiesPlanMetadata(t *testing.T) {
	p := &engine.Plan{Digest: "sha256:abc", Environment: "staging"}
	opts := approve(p)
	if opts.Approval == nil || opts.Approval.PlanDigest != "sha256:abc" || opts.Approval.Environment != "staging" {
		t.Fatalf("unexpected approval options: %+v", opts.Approval)
	}
}
