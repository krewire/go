package sec

import (
	"time"

	"pkg.krewire.com/go/security/auth"
)

// NonceTrackerFromReplayStore adapts an auth.ReplayStore (for example a
// persistent store from hub) to NonceTracker, so approval signals, handoff
// tokens and signed requests can share one replay store.
func NonceTrackerFromReplayStore(s auth.ReplayStore) NonceTracker {
	return replayTracker{s}
}

// ReplayStoreFromTracker adapts a NonceTracker to auth.ReplayStore.
func ReplayStoreFromTracker(t NonceTracker) auth.ReplayStore {
	return trackerStore{t}
}

type replayTracker struct{ s auth.ReplayStore }

func (r replayTracker) CheckAndRecord(id string, expiresAt time.Time) bool {
	return !r.s.Seen(id, expiresAt)
}

type trackerStore struct{ t NonceTracker }

func (s trackerStore) Seen(id string, until time.Time) bool {
	return !s.t.CheckAndRecord(id, until)
}
