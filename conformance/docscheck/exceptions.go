package docscheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ExceptionsFile is the repository-relative path of the exception register.
const ExceptionsFile = "docs/verification/exceptions.json"

// Exception waives one documentation check for one file and match.
type Exception struct {
	ID        string `json:"id"`
	Check     string `json:"check"` // e.g. "link", "count", "cli-flag", "snippet"
	File      string `json:"file"`  // repository-relative path
	Match     string `json:"match"` // exact offending text (link target, claim, flag, snippet id)
	Owner     string `json:"owner"`
	Rationale string `json:"rationale"`
	ReviewBy  string `json:"review_by"` // YYYY-MM-DD; expired exceptions fail
}

// Exceptions is a loaded register that tracks which entries were used.
type Exceptions struct {
	mu      sync.Mutex
	entries []Exception
	used    map[string]bool
}

// LoadExceptions reads the register under root; a missing file is empty.
func LoadExceptions(root string) (*Exceptions, error) {
	ex := &Exceptions{used: map[string]bool{}}
	data, err := os.ReadFile(filepath.Join(root, ExceptionsFile))
	if os.IsNotExist(err) {
		return ex, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Exceptions []Exception `json:"exceptions"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", ExceptionsFile, err)
	}
	ex.entries = doc.Exceptions
	return ex, nil
}

// Allows reports whether an exception covers the finding and marks it used.
func (e *Exceptions) Allows(check, file, match string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, x := range e.entries {
		if x.Check == check && x.File == file && x.Match == match {
			e.used[x.ID] = true
			return true
		}
	}
	return false
}

// Validate returns problems with the register itself: missing fields,
// duplicate ids, and review dates before now.
func (e *Exceptions) Validate(now time.Time) []string {
	var out []string
	ids := map[string]bool{}
	for _, x := range e.entries {
		if x.ID == "" || x.Check == "" || x.File == "" || x.Match == "" || x.Owner == "" || x.Rationale == "" {
			out = append(out, fmt.Sprintf("exception %q: id, check, file, match, owner, and rationale are required", x.ID))
		}
		if ids[x.ID] {
			out = append(out, fmt.Sprintf("exception %q: duplicate id", x.ID))
		}
		ids[x.ID] = true
		d, err := time.Parse("2006-01-02", x.ReviewBy)
		if err != nil {
			out = append(out, fmt.Sprintf("exception %q: review_by %q is not YYYY-MM-DD", x.ID, x.ReviewBy))
		} else if now.After(d.AddDate(0, 0, 1)) {
			out = append(out, fmt.Sprintf("exception %q expired on %s (owner %s): fix the docs or renew with a new rationale", x.ID, x.ReviewBy, x.Owner))
		}
	}
	return out
}

// Unused returns ids of exceptions for the given checks that no finding used.
func (e *Exceptions) Unused(checks ...string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	want := map[string]bool{}
	for _, c := range checks {
		want[c] = true
	}
	var out []string
	for _, x := range e.entries {
		if want[x.Check] && !e.used[x.ID] {
			out = append(out, x.ID)
		}
	}
	return out
}
