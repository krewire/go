// Package-level file for the background queue worker application (VariantWorker).
package scaffold

import (
	"fmt"
	"os"
	"os/exec"
)

// equipWorker shapes the bootstrap project into a background job queue worker application.
func equipWorker(opts EquipOptions) ([]string, error) {
	if opts.Module == "" {
		return nil, fmt.Errorf("equip worker: module path is required (read from go.mod)")
	}
	if opts.Name == "" {
		return nil, fmt.Errorf("equip worker: project name is required")
	}
	version := opts.Version
	if version == "" {
		version = "latest"
	}

	cwd, _ := os.Getwd()
	localPath := detectLocalModulePath(cwd)

	slug := appSlug(opts.Name)
	files := []file{
		{goModFile, goModTemplate(opts.Module, version, localPath)},
		{krewireYamlFile, workerKrewireYamlTemplate(slug)},
		{"cmd/" + slug + "/main.go", workerMainTemplate(opts.Module, opts.Name)},
		{"app/jobs/jobs.go", workerJobsTemplate()},
		{"README.md", workerReadmeTemplate(opts.Name)},
		{gitignoreFile, gitignoreTemplate(slug)},
	}
	report, err := writeVariant(opts.Dir, files)
	if err != nil {
		return nil, err
	}
	_ = removeBootstrapMain(opts.Dir)
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = opts.Dir
	_ = cmd.Run()
	return report, nil
}

func workerKrewireYamlTemplate(name string) string {
	return fmt.Sprintf(`project:
  name: %s
  version: 0.1.0

worker:
  concurrency: 4
  queues:
    - default
    - critical
`, name)
}

func workerMainTemplate(module, name string) string {
	return fmt.Sprintf(`// Entry point: run the platform-agnostic background queue worker.
package main

import (
	"context"
	"fmt"
	"os"

	"pkg.krewire.com/go/app"
	"%s/app/jobs"
)

func main() {
	a := app.New(app.Config{
		Name:   "%s",
		Target: string(app.TargetWorker),
	})

	a.AddWorker("example-job", func(ctx context.Context) error {
		job := &jobs.ExampleJob{Payload: "hello background task"}
		return job.Run(ctx)
	})

	if err := a.Run(nil); err != nil {
		fmt.Fprintf(os.Stderr, "worker error: %%v\n", err)
		os.Exit(1)
	}
}
`, module, name)
}

func workerJobsTemplate() string {
	return `// Package jobs defines runnable task handlers for the background queue.
package jobs

import (
	"context"
	"log/slog"
)

// ExampleJob demonstrates a background queue job.
type ExampleJob struct {
	Payload string
}

func (j *ExampleJob) Name() string {
	return "example.job"
}

func (j *ExampleJob) Run(ctx context.Context) error {
	slog.Info("processing job", "payload", j.Payload)
	return nil
}
`
}

func workerReadmeTemplate(name string) string {
	return fmt.Sprintf(`# %s (Worker)

Background queue processing worker powered by Krewire.

## Development

Run the worker daemon locally:

`+"```bash"+`
krew run
`+"```"+`

Run in development mode with auto-rebuild:

`+"```bash"+`
krew dev
`+"```"+`

## Building & Deploying

Compile into a production binary:

`+"```bash"+`
krew build
`+"```"+`

Stage deployable artifacts:

`+"```bash"+`
krew deploy
`+"```"+`
`, name)
}
