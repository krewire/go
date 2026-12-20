package mutate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"pkg.krewire.com/go/devtools/testing/gotest"
)

// Config controls Run.
type Config struct {
	Dir       string          // package directory
	Operators []Operator      // nil: AllOperators
	Workers   int             // parallel go test processes; 0: runtime.NumCPU()
	Exec      gotest.Executor // nil: gotest.Local{}
	// Timeout bounds one mutant's go test run; 0 derives it from the
	// baseline (10x baseline, at least 30s).
	Timeout time.Duration
	// NoPrune evaluates every generated mutant (used to validate pruning).
	NoPrune bool
	// Scope limits mutation to selected lines of absolute file paths (for
	// diff-scoped CI runs);
	// nil mutates everything.
	Scope func(file string, line int) bool
	// Limit caps the number of evaluated mutants (0: no cap); the cap keeps
	// the first mutants in ID order so runs are reproducible.
	Limit int
	// GoTestArgs are extra flags passed to every go test invocation.
	GoTestArgs []string
	// WorkDir holds overlay files; "" uses a temporary directory that is
	// removed afterwards.
	WorkDir string
}

// Report is the result of a mutation run.
type Report struct {
	Package    string         `json:"package"`
	Generated  int            `json:"generated"`
	Pruned     int            `json:"pruned"`
	PrunedBy   map[string]int `json:"prunedBy"`
	Skipped    int            `json:"skipped"`
	Evaluated  int            `json:"evaluated"`
	Killed     int            `json:"killed"` // includes timeouts
	TimedOut   int            `json:"timedOut"`
	Survived   int            `json:"survived"`
	Stillborn  int            `json:"stillborn"`
	Score      float64        `json:"score"` // killed / (killed + survived)
	Baseline   time.Duration  `json:"baselineNs"`
	Wall       time.Duration  `json:"wallNs"`
	Workers    int            `json:"workers"`
	TypeErrors int            `json:"typeErrors"`
	Mutants    []Mutant       `json:"mutants"`
	// PruneCheck is set for NoPrune runs (pruning validation).
	PruneCheck *PruneCheck `json:"pruneCheck,omitempty"`
}

// Survivors returns the mutants that no test killed.
func (r *Report) Survivors() []Mutant {
	var out []Mutant
	for _, m := range r.Mutants {
		if m.Status == StatusSurvived {
			out = append(out, m)
		}
	}
	return out
}

// ErrBaseline reports that the unmutated package does not pass its tests.
var ErrBaseline = errors.New("mutate: baseline tests fail; fix or quarantine them first")

// Run loads, generates, prunes and evaluates the package in cfg.Dir.
func Run(ctx context.Context, cfg Config) (*Report, error) {
	start := time.Now()
	if cfg.Exec == nil {
		cfg.Exec = gotest.Local{}
	}
	if cfg.Workers <= 0 {
		cfg.Workers = runtime.NumCPU()
	}
	pkg, err := Load(ctx, cfg.Exec, cfg.Dir)
	if err != nil {
		return nil, err
	}
	rep := &Report{Package: pkg.ImportPath, Workers: cfg.Workers, TypeErrors: len(pkg.TypeErrors), PrunedBy: map[string]int{}}

	base := cfg.Exec.Run(ctx, gotest.Command{Dir: pkg.Dir, Args: goTest(cfg, ""), Timeout: 10 * time.Minute})
	rep.Baseline = base.Duration
	if base.ExitCode != 0 {
		return nil, fmt.Errorf("%w: %s", ErrBaseline, tail(base.Output))
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = max(10*base.Duration, 30*time.Second)
	}

	ms := Generate(pkg, cfg.Operators...)
	rep.Generated = len(ms)
	if !cfg.NoPrune {
		rep.PrunedBy = Prune(ms)
	}
	var todo []int
	for i := range ms {
		m := &ms[i]
		switch {
		case m.Status == StatusPruned:
			rep.Pruned++
		case (cfg.Scope != nil && !cfg.Scope(m.path, m.Line)) || (cfg.Limit > 0 && len(todo) >= cfg.Limit):
			m.Status = StatusSkipped
			rep.Skipped++
		default:
			todo = append(todo, i)
		}
	}

	work := cfg.WorkDir
	if work == "" {
		if work, err = os.MkdirTemp("", "krew-mutate-*"); err != nil {
			return nil, err
		}
		defer os.RemoveAll(work)
	}
	srcs := map[string][]byte{}
	for _, f := range pkg.Files {
		srcs[f.Path] = f.Src
	}

	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < cfg.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				evaluate(ctx, cfg, pkg.Dir, work, srcs, &ms[i])
			}
		}()
	}
	for _, i := range todo {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	for _, m := range ms {
		switch m.Status {
		case StatusKilled:
			rep.Killed++
		case StatusTimeout:
			rep.Killed++
			rep.TimedOut++
		case StatusSurvived:
			rep.Survived++
		case StatusStillborn:
			rep.Stillborn++
		}
	}
	rep.Evaluated = rep.Killed + rep.Survived + rep.Stillborn
	if n := rep.Killed + rep.Survived; n > 0 {
		rep.Score = float64(rep.Killed) / float64(n)
	}
	rep.Mutants = ms
	if cfg.NoPrune {
		c := CheckPruning(ms)
		rep.PruneCheck = &c
	}
	rep.Wall = time.Since(start)
	return rep, ctx.Err()
}

// evaluate writes the mutated file and its overlay, runs the tests and
// records the outcome on m.
func evaluate(ctx context.Context, cfg Config, dir, work string, srcs map[string][]byte, m *Mutant) {
	if ctx.Err() != nil {
		return
	}
	src := srcs[m.path]
	mutated := make([]byte, 0, len(src)+len(m.Replacement))
	mutated = append(append(append(mutated, src[:m.Offset]...), m.Replacement...), src[m.End:]...)
	id := strconv.Itoa(m.ID)
	file := filepath.Join(work, "m"+id+".go")
	overlay := filepath.Join(work, "m"+id+".json")
	ov, _ := json.Marshal(map[string]map[string]string{"Replace": {m.path: file}})
	if os.WriteFile(file, mutated, 0o600) != nil || os.WriteFile(overlay, ov, 0o600) != nil {
		m.Status = StatusStillborn
		return
	}
	defer os.Remove(file)
	defer os.Remove(overlay)
	res := cfg.Exec.Run(ctx, gotest.Command{Dir: dir, Args: goTest(cfg, overlay), Timeout: cfg.Timeout + 30*time.Second})
	m.Duration = res.Duration
	switch {
	case res.TimedOut || bytes.Contains(res.Output, []byte("panic: test timed out")):
		m.Status = StatusTimeout
	case res.ExitCode == 0:
		m.Status = StatusSurvived
	case gotest.BuildFailed(res.Output) || res.Err != nil:
		m.Status = StatusStillborn
	default:
		m.Status = StatusKilled
	}
}

func goTest(cfg Config, overlay string) []string {
	args := []string{"go", "test", "-count=1", "-failfast", "-vet=off"}
	if overlay != "" {
		args = append(args, "-overlay="+overlay, "-timeout="+cfg.Timeout.String())
	}
	args = append(args, cfg.GoTestArgs...)
	return append(args, ".")
}
