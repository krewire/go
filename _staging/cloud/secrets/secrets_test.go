package secrets

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestSecretsManager_ResolveAndRotation(t *testing.T) {
	ctx := context.Background()
	store := NewMemorySecretStore()
	mgr := NewManager(store)

	_ = os.Setenv("TEST_REGION", "ap-southeast-3")
	defer os.Unsetenv("TEST_REGION")

	_ = store.Set(ctx, "DB_PASSWORD", "SuperSecret123")

	template := "Connecting to region=${env:TEST_REGION} with password=${secret:DB_PASSWORD}"

	// 1. Initial resolution
	res, err := mgr.Resolve(ctx, template)
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	expected := "Connecting to region=ap-southeast-3 with password=SuperSecret123"
	if res != expected {
		t.Errorf("expected %q, got %q", expected, res)
	}

	// 2. Rotate secret
	var rotatedOld, rotatedNew string
	mgr.OnRotate(func(name, oldVal, newVal string) {
		if name == "DB_PASSWORD" {
			rotatedOld = oldVal
			rotatedNew = newVal
		}
	})

	if err := mgr.Rotate(ctx, "DB_PASSWORD", "RotatedKey456"); err != nil {
		t.Fatalf("rotate failed: %v", err)
	}

	if rotatedOld != "SuperSecret123" || rotatedNew != "RotatedKey456" {
		t.Errorf("rotation callback got old=%q new=%q", rotatedOld, rotatedNew)
	}

	// 3. Resolve again after rotation
	resAfter, _ := mgr.Resolve(ctx, template)
	expectedAfter := "Connecting to region=ap-southeast-3 with password=RotatedKey456"
	if resAfter != expectedAfter {
		t.Errorf("expected after rotation %q, got %q", expectedAfter, resAfter)
	}
}

func TestSecretsManager_ScheduledRotation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	store := NewMemorySecretStore()
	mgr := NewManager(store)

	_ = store.Set(ctx, "JWT_SIGNING_KEY", "key_v1")

	counter := 2
	mgr.ScheduleRotation(ctx, "JWT_SIGNING_KEY", 20*time.Millisecond, func() string {
		val := "key_v" + string(rune('0'+counter))
		counter++
		return val
	})

	time.Sleep(60 * time.Millisecond)

	val, err := store.Get(ctx, "JWT_SIGNING_KEY")
	if err != nil {
		t.Fatalf("failed to get scheduled secret: %v", err)
	}
	if val == "key_v1" {
		t.Errorf("expected secret to be rotated, but still %q", val)
	}
}
