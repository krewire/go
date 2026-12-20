package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"pkg.krewire.com/go/devtools/testing/mutate"
	"pkg.krewire.com/go/devtools/testing/quarantine"
	"pkg.krewire.com/go/devtools/testing/synctime"
)

// result is one package entry of the mutation JSON report; the same file is
// accepted as -baseline by the next run.
type result struct {
	Verdict mutate.Verdict `json:"verdict"`
	Report  *mutate.Report `json:"report"`
}

func mutateDirs(ctx context.Context, dirs []string, mf mutateFlags, out io.Writer) ([]result, error) {
	base, err := loadBaseline(mf.baseline)
	if err != nil {
		return nil, err
	}
	policy := mutate.DefaultPolicy
	var results []result
	gateFailed := false
	for _, dir := range dirs {
		cfg := mutate.Config{Dir: dir, Workers: mf.workers, Limit: mf.limit, Timeout: mf.timeout, NoPrune: mf.noPrune}
		if mf.diff != "" {
			if cfg.Scope, err = mutate.DiffScope(ctx, nil, dir, mf.diff); err != nil {
				return results, err
			}
		}
		rep, err := mutate.Run(ctx, cfg)
		if err != nil {
			return results, err
		}
		if mf.min >= 0 {
			policy.Min = map[string]float64{rep.Package: mf.min}
		}
		// A diff-scoped score covers only touched lines and is not
		// comparable with a full-package baseline.
		prev, ok := base[rep.Package]
		if !ok || mf.diff != "" {
			prev = -1
		}
		v := policy.Judge(rep, prev)
		results = append(results, result{Verdict: v, Report: rep})
		fmt.Fprintf(out, "mutation %s: score %.1f%% (killed %d, survived %d, stillborn %d, pruned %d of %d, skipped %d) in %s\n",
			rep.Package, 100*rep.Score, rep.Killed, rep.Survived, rep.Stillborn, rep.Pruned, rep.Generated, rep.Skipped, rep.Wall.Round(time.Millisecond))
		for _, m := range rep.Survivors() {
			fmt.Fprintf(out, "  survived #%d %s:%d:%d %s %q -> %q\n", m.ID, m.File, m.Line, m.Col, m.Operator, m.Original, m.Replacement)
		}
		annotate(out, v)
		gateFailed = gateFailed || v.Fail
	}
	summarize(results)
	if gateFailed {
		return results, fmt.Errorf("%w: mutation score below policy", errGate)
	}
	return results, nil
}

func loadBaseline(path string) (map[string]float64, error) {
	scores := map[string]float64{}
	if path == "" {
		return scores, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return scores, nil // first run on a branch: no baseline yet
	}
	if err != nil {
		return nil, err
	}
	var prev []result
	if err := json.Unmarshal(b, &prev); err != nil {
		return nil, fmt.Errorf("baseline %s: %w", path, err)
	}
	for _, r := range prev {
		scores[r.Verdict.Package] = r.Verdict.Score
	}
	return scores, nil
}

// annotate emits GitHub Actions workflow commands when running in Actions.
func annotate(out io.Writer, v mutate.Verdict) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || (!v.Fail && !v.Warn) {
		return
	}
	level := "warning"
	if v.Fail {
		level = "error"
	}
	fmt.Fprintf(out, "::%s title=mutation score %s::%s\n", level, v.Package, v.Reason)
}

// summarize appends a Markdown table to $GITHUB_STEP_SUMMARY when set.
func summarize(results []result) {
	path := os.Getenv("GITHUB_STEP_SUMMARY")
	if path == "" || len(results) == 0 {
		return
	}
	var b strings.Builder
	b.WriteString("| package | score | min | killed | survived | stillborn | pruned | verdict |\n|---|---|---|---|---|---|---|---|\n")
	for _, r := range results {
		verdict := "pass"
		if r.Verdict.Fail {
			verdict = "FAIL: " + r.Verdict.Reason
		} else if r.Verdict.Warn {
			verdict = "warn: " + r.Verdict.Reason
		}
		fmt.Fprintf(&b, "| %s | %.1f%% | %.0f%% | %d | %d | %d | %d/%d | %s |\n", r.Report.Package, 100*r.Report.Score,
			100*r.Verdict.Min, r.Report.Killed, r.Report.Survived, r.Report.Stillborn, r.Report.Pruned, r.Report.Generated, verdict)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	io.WriteString(f, b.String())
}

func cmdQuarantine(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "detect" && args[0] != "rehab") {
		return errors.New("quarantine: use `quarantine detect` or `quarantine rehab`")
	}
	fs := flag.NewFlagSet("quarantine "+args[0], flag.ContinueOnError)
	dir := fs.String("C", ".", "directory to run go test in")
	file := fs.String("list", quarantine.DefaultFile, "quarantine list")
	runs := fs.Int("runs", 0, "runs (0: policy default)")
	write := fs.Bool("write", false, "update the list file")
	virtual := fs.Bool("virtual-time", args[0] == "rehab", "set "+synctime.EnvVirtual+"=1")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	list, err := quarantine.Load(*file)
	if err != nil {
		return err
	}
	cfg := quarantine.Config{Dir: *dir, Packages: fs.Args()}
	if *virtual {
		cfg.Env = []string{synctime.EnvVirtual + "=1"}
	}
	if args[0] == "detect" {
		cfg.Policy.DetectRuns = *runs
		ts, err := quarantine.Detect(ctx, cfg)
		if err != nil {
			return err
		}
		cands := quarantine.Candidates(ts, list, time.Now())
		for _, c := range cands {
			fmt.Fprintf(out, "flaky: %s.%s (%s)\n", c.Package, c.Test, c.Reason)
			list.Add(c)
		}
		fmt.Fprintf(out, "%d tests observed, %d new flaky\n", len(ts), len(cands))
	} else {
		cfg.Policy.RehabRuns = *runs
		stable, err := quarantine.Rehabilitate(ctx, cfg, list)
		if err != nil {
			return err
		}
		for _, t := range stable {
			fmt.Fprintf(out, "rehabilitated: %s (%d/%d passes)\n", t.TestID, t.Pass, t.Runs())
			list.Remove(t.TestID)
		}
		fmt.Fprintf(out, "%d rehabilitated, %d remain quarantined\n", len(stable), len(list.Entries))
	}
	if *write {
		return list.Save(*file)
	}
	return nil
}

func writeJSON(path string, v any) error {
	if path == "" {
		return nil
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func splitComma(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
