package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/krewire/krewire/cloud/worker"
	"github.com/krewire/krewire/mail"
	"github.com/krewire/krewire/mail/marketing"
)

// TestMarketingBatchJobRunsOnWorker shows the campaign batch job living above
// mail: marketing.BatchJob satisfies worker.Job structurally, so a worker
// queue drains the campaign outbox without mail importing cloud.
func TestMarketingBatchJobRunsOnWorker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, outbox := marketing.NewMemoryStore(), marketing.NewMemoryOutbox()
	ent := marketing.NewMemoryEntitlements(map[string]marketing.PlanLimit{"pro": {Unlimited: true}})
	ent.SetPlan("s1", "pro")
	signer, _ := marketing.NewSigner(make([]byte, 32))
	subs := &marketing.Subscriptions{Store: store, Signer: signer}
	_ = store.PutList(ctx, marketing.List{ID: "news", Account: "s1"})
	for _, a := range []string{"a@example.com", "b@example.com"} {
		_ = store.PutSubscriber(ctx, marketing.Subscriber{Account: "s1", Email: a, Lists: []string{"news"}, Status: marketing.StatusSubscribed})
	}
	camps := &marketing.Campaigns{Store: store, Entitlements: ent, Outbox: outbox}
	if _, err := camps.Launch(ctx, marketing.Campaign{Account: "s1", ListID: "news", From: "s@example.com", Subject: "Hi",
		TextBody: "x", Author: marketing.Author{Kind: marketing.AuthorHuman}}); err != nil {
		t.Fatal(err)
	}
	driver := mail.NewMemoryDriver()
	d := &marketing.Dispatcher{Store: store, Outbox: outbox, Driver: driver, Subscriptions: subs, Entitlements: ent,
		UnsubscribeEndpoint: "https://example.com/u", Rates: map[string]marketing.Rate{driver.Name(): {Messages: 1000, Per: time.Second}}}

	q := worker.NewInMemoryQueue()
	if _, err := q.Enqueue(ctx, marketing.BatchJob{D: d}, worker.Options{}); err != nil {
		t.Fatal(err)
	}
	r := worker.NewRunner(q, worker.WithConcurrency(1), worker.WithLogger(discardLogger()))
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	for driver.Count() < 2 && ctx.Err() == nil {
		time.Sleep(5 * time.Millisecond)
	}
	r.Stop()
	<-done
	if driver.Count() != 2 {
		t.Fatalf("worker batch sent %d messages, want 2", driver.Count())
	}
}
