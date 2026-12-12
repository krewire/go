// Package starter proves that a project starter works for somebody who has
// nothing but the published sources (krewire/krewire#853). It exports the
// committed sources (never the working tree), renders the starter, commits it
// to a fresh git repository, clones that, and builds, tests, runs and probes
// the clone without network access. Every step is a gate in a machine-readable
// Report; a failed gate blocks the gates after it.
package starter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/krewire/krewire/model"
)

const (
	// APIVersion versions the report; it is shared with the workload
	// qualification report (docs/workloads/conformance.md).
	APIVersion = "conformance.krewire.dev/v1"
	// KindReport is the report kind.
	KindReport = "StarterQualificationReport"
)

// Artifact is one file of the build output.
type Artifact struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// Source is a git checkout the starter was qualified against. Dirty means the
// working tree had changes that were not exported, so the report does not
// cover them.
type Source struct {
	Commit string `json:"commit"`
	Dirty  bool   `json:"dirty"`
}

// Toolchain is the environment the evidence was produced with.
type Toolchain struct {
	Go     string `json:"go"`
	GOOS   string `json:"goos"`
	GOARCH string `json:"goarch"`
	CGO    string `json:"cgo_enabled"`
}

// Report is the machine-readable evidence of one run.
type Report struct {
	APIVersion string            `json:"api_version"`
	Kind       string            `json:"kind"`
	Starter    string            `json:"starter"`
	Sources    map[string]Source `json:"sources"`
	Toolchain  Toolchain         `json:"toolchain"`
	StartedAt  string            `json:"started_at"`
	DurationMs int64             `json:"duration_ms"`
	// Gates are in execution order. The output of a failed gate is its reason.
	Gates     []model.VerificationEvidence `json:"gates"`
	Artifacts []Artifact                   `json:"artifacts"`
	Verified  bool                         `json:"verified"`
	Summary   string                       `json:"summary"`
}

// Gate returns the gate with the given ID.
func (r *Report) Gate(id string) (model.VerificationEvidence, bool) {
	for _, g := range r.Gates {
		if g.GateID == id {
			return g, true
		}
	}
	return model.VerificationEvidence{}, false
}

// Write stores the report as <dir>/<starter>-starter.json.
func (r *Report) Write(dir string) (string, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := filepath.Join(dir, r.Starter+"-starter.json")
	return name, os.WriteFile(name, append(b, '\n'), 0o644)
}

// Artifacts fingerprints the build output in dir. A build that exits 0 but
// leaves the directory missing or empty, or writes an empty file, is an error.
func Artifacts(dir string) ([]Artifact, error) {
	var out []Artifact
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		n, err := io.Copy(h, f)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if n == 0 {
			return fmt.Errorf("build output %s is empty", filepath.ToSlash(rel))
		}
		out = append(out, Artifact{Path: filepath.ToSlash(rel), SHA256: hex.EncodeToString(h.Sum(nil)), Bytes: n})
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("build reported success but its output directory is missing")
	}
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("build reported success but its output directory is empty")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
