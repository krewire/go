package notification

import (
	"context"
	"testing"
)

type zeroNotif struct{}

func (zeroNotif) Via(context.Context, Recipient) []string { return []string{ChannelDatabase} }

func TestZeroValueNotifier(t *testing.T) {
	var n Notifier
	rec := n.Fake()
	if err := n.Send(context.Background(), Recipient{ID: "1"}, zeroNotif{}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(rec.Records()) != 1 {
		t.Fatalf("expected 1 record, got %d", len(rec.Records()))
	}
}
