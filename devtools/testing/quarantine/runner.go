package quarantine

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"pkg.krewire.com/go/devtools/testing/gotest"
)

// Config is shared by Detect, RunLanes and Rehabilitate.
type Config struct {
	Dir      string          // working directory (module or workspace root)
	Packages []string        // go test patterns; nil: ./...
	Exec     gotest.Executor // nil: gotest.Local{}
	Env      []string        // extra KEY=VALUE for the go test processes
	Args     []string        // extra go test flags
	Timeout  time.Duration   // per go test process; 0: 15 minutes
	Policy   Policy          // zero: DefaultPolicy
}

func (c *Config) defaults() {
	if c.Exec == nil {
		c.Exec = gotest.Local{}
	}
	if len(c.Packages) == 0 {
		c.Packages = []string{"./..."}
	}
	if c.Timeout <= 0 {
		c.Timeout = 15 * time.Minute
	}
	if c.Policy.DetectRuns <= 0 {
		c.Policy.DetectRuns = DefaultPolicy.DetectRuns
	}
	if c.Policy.RehabRuns <= 0 {
		c.Policy.RehabRuns = DefaultPolicy.RehabRuns
	}
}

func (c Config) goTest(pkgs []string, flags ...string) gotest.Command {
	args := append([]string{"go", "test", "-json"}, flags...)
	args = append(append(args, c.Args...), pkgs...)
	return gotest.Command{Dir: c.Dir, Args: args, Env: c.Env, Timeout: c.Timeout}
}

// Detect runs the packages Policy.DetectRuns times in independent processes
// with shuffled test order (seed = run number, so a run can be repeated) and
// returns per-test tallies; Tally.Flaky marks quarantine candidates.
func Detect(ctx context.Context, cfg Config) (gotest.Tallies, error) {
	cfg.defaults()
	ts := gotest.Tallies{}
	for run := 1; run <= cfg.Policy.DetectRuns; run++ {
		res := cfg.Exec.Run(ctx, cfg.goTest(cfg.Packages, "-count=1", "-shuffle="+strconv.Itoa(run)))
		if res.Err != nil {
			return ts, res.Err
		}
		ts.Add(gotest.ParseEvents(res.Output))
		if ctx.Err() != nil {
			return ts, ctx.Err()
		}
	}
	return ts, nil
}

// Candidates turns flaky tallies that are not yet listed into entries.
func Candidates(ts gotest.Tallies, l *List, today time.Time) []Entry {
	var out []Entry
	for _, t := range ts.Sorted() {
		if !t.Flaky() || l.Has(t.TestID) {
			continue
		}
		out = append(out, Entry{
			Package: t.Package, Test: t.Test, Category: "unclassified",
			Reason: fmt.Sprintf("pass/fail variance: %d of %d runs failed", t.Fail, t.Runs()),
			Since:  today.UTC().Format("2006-01-02"), Pass: t.Pass, Fail: t.Fail,
		})
	}
	return out
}

// LaneResult summarises one lane.
type LaneResult struct {
	Ran      bool            `json:"ran"`
	ExitCode int             `json:"exitCode"`
	Passed   int             `json:"passed"`
	Failed   int             `json:"failed"`
	Skipped  int             `json:"skipped"`
	Failures []gotest.TestID `json:"failures,omitempty"`
	Duration time.Duration   `json:"durationNs"`
}

// LaneReport is the outcome of RunLanes. Only the blocking lane gates.
type LaneReport struct {
	Blocking   LaneResult `json:"blocking"`
	Quarantine LaneResult `json:"quarantine"`
	OK         bool       `json:"ok"`
}

// RunLanes runs every test except the quarantined ones in the blocking lane
// and the quarantined ones in the non-blocking lane. Quarantine matches by
// top-level test name, so a listed name is skipped in every package of the
// blocking lane (contracts.md, QP-3).
func RunLanes(ctx context.Context, cfg Config, l *List) LaneReport {
	cfg.defaults()
	var rep LaneReport
	flags := []string{"-count=1"}
	if names := l.Names(); len(names) > 0 {
		flags = append(flags, "-skip="+Pattern(names))
	}
	rep.Blocking = lane(cfg.Exec.Run(ctx, cfg.goTest(cfg.Packages, flags...)))
	rep.OK = rep.Blocking.ExitCode == 0
	if len(l.Entries) > 0 {
		rep.Quarantine = lane(cfg.Exec.Run(ctx, cfg.goTest(l.Packages(), "-count=1", "-run="+Pattern(l.Names()))))
	}
	return rep
}

func lane(res gotest.Result) LaneResult {
	r := LaneResult{Ran: true, ExitCode: res.ExitCode, Duration: res.Duration}
	ts := gotest.Tallies{}
	ts.Add(gotest.ParseEvents(res.Output))
	for _, t := range ts.Sorted() {
		r.Passed += t.Pass
		r.Failed += t.Fail
		r.Skipped += t.Skip
		if t.Fail > 0 {
			r.Failures = append(r.Failures, t.TestID)
		}
	}
	if res.TimedOut || res.Err != nil {
		r.ExitCode = -1
	}
	return r
}

// Rehabilitate runs each quarantined test Policy.RehabRuns times in one
// process per package (-count) and returns the tallies of the tests that
// passed every run; callers remove those from the list. Set
// KREW_VIRTUAL_TIME=1 in cfg.Env to apply the virtual-time criterion.
func Rehabilitate(ctx context.Context, cfg Config, l *List) ([]gotest.Tally, error) {
	cfg.defaults()
	var stable []gotest.Tally
	for _, pkg := range l.Packages() {
		var names []string
		for _, e := range l.Entries {
			if e.Package == pkg {
				names = append(names, e.Test)
			}
		}
		res := cfg.Exec.Run(ctx, cfg.goTest([]string{pkg}, "-count="+strconv.Itoa(cfg.Policy.RehabRuns), "-run="+Pattern(names)))
		if res.Err != nil {
			return stable, res.Err
		}
		ts := gotest.Tallies{}
		ts.Add(gotest.ParseEvents(res.Output))
		for _, t := range ts.Sorted() {
			if t.Fail == 0 && t.Pass >= cfg.Policy.RehabRuns {
				stable = append(stable, t)
			}
		}
	}
	return stable, ctx.Err()
}
