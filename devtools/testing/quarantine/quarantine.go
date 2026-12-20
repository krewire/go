// Package quarantine detects flaky tests, keeps them in a versioned
// quarantine list, runs them in a non-blocking lane next to the blocking
// lane, and rehabilitates them once they are stable again
// (krewire/krewire#178-#183). Policy: docs/foundation/phase2/contracts.md;
// operations: docs/guides/quarantine-rehabilitation-runbook.md.
package quarantine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"pkg.krewire.com/go/devtools/testing/gotest"
)

// DefaultFile is the conventional location of the list in a repository.
const DefaultFile = ".krew/quarantine.json"

// Policy holds the quarantine thresholds (the single source of truth for the
// numbers quoted in the contract and runbooks).
type Policy struct {
	// DetectRuns is how many independent runs establish variance; a test
	// with at least one pass and one failure among them is quarantined.
	DetectRuns int
	// RehabRuns is how many consecutive passes (under virtual time where
	// the test uses synctime) release a test from quarantine.
	RehabRuns int
}

// DefaultPolicy is the Phase 2 policy.
var DefaultPolicy = Policy{DetectRuns: 20, RehabRuns: 100}

// Entry is one quarantined top-level test.
type Entry struct {
	Package  string `json:"package"`
	Test     string `json:"test"`
	Category string `json:"category"` // taxonomy class (contracts.md, QP-4)
	Reason   string `json:"reason"`
	Since    string `json:"since"` // YYYY-MM-DD
	Owner    string `json:"owner,omitempty"`
	Issue    string `json:"issue,omitempty"`
	Pass     int    `json:"pass"`
	Fail     int    `json:"fail"`
}

// ID returns the entry's test identity.
func (e Entry) ID() gotest.TestID { return gotest.TestID{Package: e.Package, Test: e.Test} }

// List is the quarantine file.
type List struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// Load reads a list; a missing file is an empty list.
func Load(path string) (*List, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &List{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var l List
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("quarantine: %s: %w", path, err)
	}
	if l.Version != 1 {
		return nil, fmt.Errorf("quarantine: %s: unsupported version %d", path, l.Version)
	}
	for _, e := range l.Entries {
		if e.Package == "" || e.Test == "" || strings.Contains(e.Test, "/") {
			return nil, fmt.Errorf("quarantine: %s: entry %q/%q must name a package and a top-level test", path, e.Package, e.Test)
		}
	}
	return &l, nil
}

// Save writes the list sorted by package and test.
func (l *List) Save(path string) error {
	l.Version = 1
	sort.Slice(l.Entries, func(i, j int) bool {
		a, b := l.Entries[i], l.Entries[j]
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.Test < b.Test
	})
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// Has reports whether id is quarantined.
func (l *List) Has(id gotest.TestID) bool {
	for _, e := range l.Entries {
		if e.ID() == id {
			return true
		}
	}
	return false
}

// Add inserts e unless its test is already listed.
func (l *List) Add(e Entry) bool {
	if l.Has(e.ID()) {
		return false
	}
	l.Entries = append(l.Entries, e)
	return true
}

// Remove deletes id and reports whether it was listed.
func (l *List) Remove(id gotest.TestID) bool {
	for i, e := range l.Entries {
		if e.ID() == id {
			l.Entries = append(l.Entries[:i], l.Entries[i+1:]...)
			return true
		}
	}
	return false
}

// Names returns the distinct quarantined test names, sorted.
func (l *List) Names() []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range l.Entries {
		if !seen[e.Test] {
			seen[e.Test] = true
			out = append(out, e.Test)
		}
	}
	sort.Strings(out)
	return out
}

// Packages returns the distinct packages with quarantined tests, sorted.
func (l *List) Packages() []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range l.Entries {
		if !seen[e.Package] {
			seen[e.Package] = true
			out = append(out, e.Package)
		}
	}
	sort.Strings(out)
	return out
}

// Pattern returns an anchored -run/-skip expression matching exactly names.
func Pattern(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = regexp.QuoteMeta(n)
	}
	return "^(" + strings.Join(q, "|") + ")$"
}
