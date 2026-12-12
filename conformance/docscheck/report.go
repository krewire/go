package docscheck

import (
	"encoding/json"
	"os"
	"sort"
	"sync"
	"time"
)

// ReportSchema identifies the documentation verification report format.
const ReportSchema = "krewire.docs-verification/v1"

// Result statuses.
const (
	StatusPass     = "pass"
	StatusFail     = "fail"
	StatusSkipped  = "skipped"  // prerequisite missing (fails in strict mode)
	StatusExcepted = "excepted" // failed, covered by a registered exception
)

// Result is the outcome of one executable documentation check.
type Result struct {
	ID      string  `json:"id"`
	File    string  `json:"file"`
	Line    int     `json:"line,omitempty"`
	Kind    string  `json:"kind"`
	Status  string  `json:"status"`
	Reason  string  `json:"reason,omitempty"`
	Seconds float64 `json:"seconds"`
	Waiver  string  `json:"exception,omitempty"`
}

// Report is the artifact written for release candidates.
type Report struct {
	Schema    string            `json:"schema"`
	Commit    string            `json:"commit"`
	Version   string            `json:"version,omitempty"`
	Generated string            `json:"generated"`
	Strict    bool              `json:"strict"`
	Toolchain map[string]string `json:"toolchain"`
	Summary   map[string]int    `json:"summary"`
	Results   []Result          `json:"results"`

	mu sync.Mutex
}

// Add records a result.
func (r *Report) Add(res Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Results = append(r.Results, res)
}

// Write finalizes the summary and writes the report as JSON.
func (r *Report) Write(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	sort.Slice(r.Results, func(i, j int) bool { return r.Results[i].ID < r.Results[j].ID })
	r.Schema = ReportSchema
	r.Generated = time.Now().UTC().Format(time.RFC3339)
	r.Summary = map[string]int{}
	for _, res := range r.Results {
		r.Summary[res.Status]++
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
