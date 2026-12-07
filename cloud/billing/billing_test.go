package billing

import (
	"testing"
)

func TestMeter_Quotas(t *testing.T) {
	meter := NewMeter()

	// 1. Free plan limit checks
	err := meter.CheckCanCreateProject("t1", PlanFree, 4)
	if err != nil {
		t.Fatalf("expected allowed creation, got: %v", err)
	}

	err = meter.CheckCanCreateProject("t1", PlanFree, 5)
	if err != ErrProjectLimitExceeded {
		t.Fatalf("expected ErrProjectLimitExceeded, got: %v", err)
	}

	// 2. Pro plan allows more
	err = meter.CheckCanCreateProject("t2", PlanPro, 5)
	if err != nil {
		t.Fatalf("expected allowed creation for pro plan, got: %v", err)
	}

	// 3. Bandwidth meter
	u := meter.GetOrCreateUsage("t1", PlanFree)
	if u.UsedBandwidthGB != 0 {
		t.Fatalf("expected 0 initial bandwidth, got %d", u.UsedBandwidthGB)
	}

	err = meter.RecordBandwidth("t1", 50)
	if err != nil {
		t.Fatalf("unexpected error recording bandwidth: %v", err)
	}

	err = meter.RecordBandwidth("t1", 60) // total 110 > 100
	if err != ErrBandwidthExceeded {
		t.Fatalf("expected ErrBandwidthExceeded, got: %v", err)
	}
}
