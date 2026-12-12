package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/krewire/krewire/cloud/worker"
	"github.com/krewire/krewire/commerce/whatsapp"
	"github.com/krewire/krewire/commerce/whatsapp/cloudapi"
	"github.com/krewire/krewire/commerce/whatsapp/whatsapptest"
)

// TestWhatsAppOutboxJobRunsOnWorker shows whatsapp.OutboxJob satisfying
// worker.Job structurally, so a worker drains the message outbox without
// commerce importing cloud.
func TestWhatsAppOutboxJobRunsOnWorker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv := whatsapptest.NewServer(t)
	ch, err := cloudapi.New(cloudapi.Config{PhoneNumberID: "100", AccessToken: "t", APIBase: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	out := whatsapp.NewMemoryOutbox()
	if err := out.Enqueue(ctx, whatsapp.Item{ID: "1", StoreID: "A", Sender: "100", To: "+6281234567890", Text: "Halo",
		State: whatsapp.ItemQueued}); err != nil {
		t.Fatal(err)
	}
	q := worker.NewInMemoryQueue()
	job := whatsapp.OutboxJob{D: &whatsapp.Dispatcher{Outbox: out, Channels: whatsapp.ChannelSet(ch)}}
	if _, err := q.Enqueue(ctx, job, worker.Options{}); err != nil {
		t.Fatal(err)
	}
	r := worker.NewRunner(q, worker.WithConcurrency(1))
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	for len(srv.Sent()) == 0 && ctx.Err() == nil {
		time.Sleep(5 * time.Millisecond)
	}
	r.Stop()
	<-done
	if len(srv.Sent()) != 1 {
		t.Fatalf("worker sent %d messages, want 1", len(srv.Sent()))
	}
}
