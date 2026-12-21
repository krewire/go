package gotest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Event is one record of `go test -json` (cmd/test2json).
type Event struct {
	Time    time.Time `json:"Time"`
	Action  string    `json:"Action"`
	Package string    `json:"Package"`
	Test    string    `json:"Test"`
	Elapsed float64   `json:"Elapsed"`
	Output  string    `json:"Output"`
}

// ParseEvents decodes a test2json stream. Lines that are not JSON (build
// errors printed by the go command) are skipped.
func ParseEvents(out []byte) []Event {
	var evs []Event
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var e Event
		if json.Unmarshal(line, &e) == nil {
			evs = append(evs, e)
		}
	}
	return evs
}

// TestID names a top-level test.
type TestID struct {
	Package string `json:"package"`
	Test    string `json:"test"`
}

func (id TestID) String() string { return id.Package + "." + id.Test }

// Tally counts terminal outcomes of a test across runs.
type Tally struct {
	TestID
	Pass int `json:"pass"`
	Fail int `json:"fail"`
	Skip int `json:"skip"`
}

// Runs is the number of recorded non-skip outcomes.
func (t Tally) Runs() int { return t.Pass + t.Fail }

// Flaky reports pass/fail variance: at least one pass and one failure.
func (t Tally) Flaky() bool { return t.Pass > 0 && t.Fail > 0 }

// Tallies accumulates outcomes of top-level tests. Subtest outcomes roll up
// into their parent, whose own terminal event already reflects them.
type Tallies map[TestID]*Tally

// Add records the terminal events in evs.
func (ts Tallies) Add(evs []Event) {
	for _, e := range evs {
		if e.Test == "" || strings.Contains(e.Test, "/") {
			continue
		}
		id := TestID{Package: e.Package, Test: e.Test}
		t := ts[id]
		if t == nil {
			t = &Tally{TestID: id}
			ts[id] = t
		}
		switch e.Action {
		case "pass":
			t.Pass++
		case "fail":
			t.Fail++
		case "skip":
			t.Skip++
		}
	}
}

// Sorted returns the tallies ordered by package and test name.
func (ts Tallies) Sorted() []Tally {
	out := make([]Tally, 0, len(ts))
	for _, t := range ts {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Test < out[j].Test
	})
	return out
}
