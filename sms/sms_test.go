package sms

import (
	"context"
	"testing"
)

func TestMemoryDriverAndSender(t *testing.T) {
	mem := NewMemoryDriver()
	sender := NewSender(mem, "+15550001")

	if err := sender.Send(context.Background(), Message{To: "+628123456", Body: "OTP: 123456"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	msgs := mem.Messages()
	if len(msgs) != 1 || msgs[0].From != "+15550001" || msgs[0].Body != "OTP: 123456" {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
}
