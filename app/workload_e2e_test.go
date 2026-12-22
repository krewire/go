package krewire_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"pkg.krewire.com/go/cloud/worker"
	"pkg.krewire.com/go/core/app"
	"pkg.krewire.com/go/web/server"
)

type dummyJob struct {
	done chan struct{}
}

func (j *dummyJob) Run(ctx context.Context) error {
	close(j.done)
	return nil
}

// TestApplication_RunsWebAndWorkerConcurrently runs an HTTP workload (web)
// and a queue worker (cloud) under one core application lifecycle. It lives
// in the framework module because it composes three lower modules; the core
// container itself names neither web nor cloud.
func TestApplication_RunsWebAndWorkerConcurrently(t *testing.T) {
	appl := app.NewApplication()

	// 1. Setup Web App
	webApp := web.NewApp()
	webApp.Router().Get("/ping", func(w http.ResponseWriter, req *http.Request, _ web.Params) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	})

	// 2. Setup Worker
	q := worker.NewInMemoryQueue()
	jobDone := make(chan struct{})
	_, err := q.Enqueue(context.Background(), &dummyJob{done: jobDone}, worker.Options{})
	if err != nil {
		t.Fatal(err)
	}
	workerRunner := worker.NewRunner(q)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	runErrCh := make(chan error, 1)
	go func() {
		// Run both workloads under one application lifecycle
		runErrCh <- appl.Run(ctx, app.HttpRunner(webApp.Handler(), "127.0.0.1:0"), workerRunner.AsRunner())
	}()

	// Wait for worker job to complete
	select {
	case <-jobDone:
		// worker executed successfully
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for worker job")
	}

	cancel() // Trigger graceful stop of all workloads
	if err := <-runErrCh; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected run error: %v", err)
	}
}
