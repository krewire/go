// Command phase0 runs the Phase 0 conformance gate (krewire/krewire#167) and
// prints a redacted, source-bound report. The krew CLI's
// `krew conformance phase0` is meant to call phase0.Run; until it does, CI
// and developers run this command directly:
//
//	go run ./conformance/cmd/phase0 [-root DIR] [-out report.json]
//
// Exit codes: 0 every required gate passed, 1 a gate failed, 2 usage error.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"pkg.krewire.com/go/devtools/conformance/phase0"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("phase0", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "core repository root (default: nearest directory with go.work)")
	out := fs.String("out", "", "also write the JSON report to this file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *root == "" {
		dir, _ := os.Getwd()
		for ; ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
				break
			}
			if filepath.Dir(dir) == dir {
				fmt.Fprintln(stderr, "phase0: no go.work above the working directory; pass -root")
				return 2
			}
		}
		*root = dir
	}
	rep := phase0.Run(ctx, phase0.Options{Root: *root})
	for _, g := range rep.Gates {
		fmt.Fprintf(stdout, "%-18s %-8s exit=%-3d %6dms  %s\n", g.GateID, g.Status, g.ExitCode, g.DurationMs, g.Description)
	}
	fmt.Fprintf(stdout, "commit=%s dirty=%v contract=%s platform=%s\n%s\n", rep.Commit, rep.Dirty, rep.ContractVersion, rep.Platform, rep.Summary)
	if rep.Certified {
		fmt.Fprintf(stdout, "PHASE 0 CERTIFIED %s\n", rep.Certificate)
	} else {
		fmt.Fprintf(stdout, "not certified: %s\n", rep.NotCertified)
	}
	if !rep.Passed {
		for _, g := range rep.Gates {
			if g.Status != "PASSED" {
				fmt.Fprintf(stdout, "\n--- %s output ---\n%s\n", g.GateID, g.Output)
			}
		}
	}
	if *out != "" {
		data, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintln(stderr, "phase0:", err)
			return 2
		}
	}
	return rep.ExitCode()
}
