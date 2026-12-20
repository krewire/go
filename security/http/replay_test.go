package sec

import (
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth"
)

func TestReplayAdaptersShareOneStore(t *testing.T) {
	store := auth.NewMemoryReplayStore()
	tracker := NonceTrackerFromReplayStore(store)
	until := time.Now().Add(time.Minute)
	if !tracker.CheckAndRecord("n1", until) {
		t.Fatal("fresh nonce rejected")
	}
	if !store.Seen("n1", until) {
		t.Fatal("tracker and store do not share state")
	}
	back := ReplayStoreFromTracker(NewMemoryNonceTracker())
	if back.Seen("n2", until) || !back.Seen("n2", until) || !back.Seen("", until) {
		t.Fatal("ReplayStoreFromTracker semantics")
	}
	var _ auth.ReplayStore = back
}
