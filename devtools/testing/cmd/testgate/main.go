// Command testgate is the CI test gate of krewire/krewire#182: it runs the
// blocking and quarantine lanes (optionally under virtual time and schedule
// perturbation) and enforces mutation score thresholds. `krew test` exposes
// the same engine; see docs/foundation/phase2/release.md.
//
// Exit status: 0 pass, 1 gate failed, 2 usage or infrastructure error.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"time"

	"pkg.krewire.com/go/devtools/testing/perturb"
	"pkg.krewire.com/go/devtools/testing/quarantine"
	"pkg.krewire.com/go/devtools/testing/synctime"
)

const usage = `usage: testgate <command> [flags] [packages]

commands:
  test        blocking + quarantine lanes; -virtual-time, -perturb N, -mutate DIRS
  mutate      mutation score gate for package directories
  quarantine  detect | rehab flaky tests

run "testgate <command> -h" for flags`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// errGate distinguishes a failed gate (exit 1) from other errors (exit 2).
var errGate = errors.New("gate failed")

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "test":
		err = cmdTest(ctx, args[1:], stdout)
	case "mutate":
		err = cmdMutate(ctx, args[1:], stdout)
	case "quarantine":
		err = cmdQuarantine(ctx, args[1:], stdout)
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errGate):
		fmt.Fprintln(stderr, "testgate:", err)
		return 1
	case errors.Is(err, flag.ErrHelp):
		return 2
	default:
		fmt.Fprintln(stderr, "testgate:", err)
		return 2
	}
}

type mutateFlags struct {
	workers, limit int
	timeout        time.Duration
	diff, baseline string
	min            float64
	noPrune        bool
}

func (m *mutateFlags) register(fs *flag.FlagSet) {
	fs.IntVar(&m.workers, "workers", 0, "parallel go test processes (0: NumCPU)")
	fs.IntVar(&m.limit, "limit", 0, "evaluate at most N mutants per package (0: all)")
	fs.DurationVar(&m.timeout, "mutant-timeout", 0, "per-mutant go test timeout (0: from baseline)")
	fs.StringVar(&m.diff, "diff", "", "only mutate lines changed since this git revision")
	fs.StringVar(&m.baseline, "baseline", "", "previous JSON report for score-drop alerts")
	fs.Float64Var(&m.min, "min", -1, "override the policy minimum score (0..1)")
	fs.BoolVar(&m.noPrune, "no-prune", false, "evaluate every generated mutant (pruning validation)")
}

func cmdTest(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	dir := fs.String("C", ".", "directory to run go test in")
	virtual := fs.Bool("virtual-time", false, "set "+synctime.EnvVirtual+"=1 for the test processes")
	nPerturb := fs.Int("perturb", 0, "re-run the blocking lane under N perturbation seeds")
	qfile := fs.String("quarantine", quarantine.DefaultFile, "quarantine list (missing file: empty)")
	mutDirs := fs.String("mutate", "", "comma-separated package directories for the mutation gate")
	jsonOut := fs.String("json", "", "write the JSON report to this file")
	var mf mutateFlags
	mf.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	list, err := quarantine.Load(*qfile)
	if err != nil {
		return err
	}
	cfg := quarantine.Config{Dir: *dir, Packages: fs.Args()}
	if *virtual {
		cfg.Env = append(cfg.Env, synctime.EnvVirtual+"=1")
	}
	report := map[string]any{}
	var failed []string
	lanes := quarantine.RunLanes(ctx, cfg, list)
	report["lanes"] = lanes
	fmt.Fprintf(out, "blocking lane: %d passed, %d failed (exit %d)\n", lanes.Blocking.Passed, lanes.Blocking.Failed, lanes.Blocking.ExitCode)
	if lanes.Quarantine.Ran {
		fmt.Fprintf(out, "quarantine lane (non-blocking): %d passed, %d failed\n", lanes.Quarantine.Passed, lanes.Quarantine.Failed)
	}
	if !lanes.OK {
		failed = append(failed, "blocking lane")
	}
	var seeds []map[string]any
	for i := 0; i < *nPerturb; i++ {
		seed := perturb.SeedFor(1, i)
		pc := cfg
		pc.Env = append(append([]string(nil), cfg.Env...), perturb.EnvSeed+"="+strconv.FormatUint(seed, 10))
		r := quarantine.RunLanes(ctx, pc, &quarantine.List{Version: 1, Entries: list.Entries})
		seeds = append(seeds, map[string]any{"seed": seed, "ok": r.OK, "failures": r.Blocking.Failures})
		fmt.Fprintf(out, "perturbation seed %d: ok=%v\n", seed, r.OK)
		if !r.OK {
			failed = append(failed, fmt.Sprintf("perturbation seed %d (replay: %s=%d)", seed, perturb.EnvSeed, seed))
		}
	}
	if len(seeds) > 0 {
		report["perturb"] = seeds
	}
	if *mutDirs != "" {
		verdicts, err := mutateDirs(ctx, splitComma(*mutDirs), mf, out)
		report["mutation"] = verdicts
		if errors.Is(err, errGate) {
			failed = append(failed, "mutation gate")
		} else if err != nil {
			return err
		}
	}
	if err := writeJSON(*jsonOut, report); err != nil {
		return err
	}
	if len(failed) > 0 {
		return fmt.Errorf("%w: %v", errGate, failed)
	}
	return nil
}

func cmdMutate(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("mutate", flag.ContinueOnError)
	jsonOut := fs.String("json", "", "write the JSON report to this file")
	var mf mutateFlags
	mf.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("mutate: give at least one package directory")
	}
	verdicts, err := mutateDirs(ctx, fs.Args(), mf, out)
	if werr := writeJSON(*jsonOut, verdicts); werr != nil {
		return werr
	}
	return err
}
