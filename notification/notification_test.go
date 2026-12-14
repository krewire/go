package notification

import (
	"context"
	"net/http"
	"testing"

	"github.com/krewire/krewire/httpclient"
	"github.com/krewire/krewire/mail"
)

type welcomeNotif struct {
	UserName string
}

func (w welcomeNotif) Via(_ context.Context, _ Recipient) []string {
	return []string{ChannelMail, ChannelDatabase, ChannelWebhook}
}

func (w welcomeNotif) ToMail(_ context.Context, r Recipient) (*mail.Message, error) {
	msg := mail.NewMessage().
		SetFrom("no-reply@krewire.com").
		AddTo(r.Email).
		SetSubject("Welcome")
	msg.TextBody = "Hello " + w.UserName
	return msg, nil
}

func (w welcomeNotif) ToDatabase(_ context.Context, _ Recipient) (DatabaseMessage, error) {
	return DatabaseMessage{
		Type:  "welcome",
		Title: "Welcome",
		Body:  "Hello " + w.UserName,
	}, nil
}

func (w welcomeNotif) ToWebhook(_ context.Context, _ Recipient) (WebhookMessage, error) {
	return WebhookMessage{
		Payload: map[string]string{"text": "Welcome " + w.UserName},
	}, nil
}

func TestMultiChannelNotification(t *testing.T) {
	memMail := mail.NewMemoryDriver()
	mailer := mail.NewMailer(memMail)
	httpFakeClient, fakeTransport := httpclient.NewFake()
	fakeTransport.Stub(http.MethodPost, "hooks.example.com", http.StatusOK, "ok")

	var saved []DatabaseMessage
	notifier := NewNotifier(
		&MailChannel{Mailer: mailer},
		&DatabaseChannel{Save: func(_ context.Context, _ Recipient, msg DatabaseMessage) error {
			saved = append(saved, msg)
			return nil
		}},
		&WebhookChannel{Client: httpFakeClient},
	)

	rec := Recipient{
		ID:         "u-1",
		Email:      "ada@example.com",
		WebhookURL: "https://hooks.example.com/notify",
	}

	if err := notifier.Send(context.Background(), rec, welcomeNotif{UserName: "Ada"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if memMail.Count() != 1 {
		t.Fatalf("mail count = %d, want 1", memMail.Count())
	}
	if len(saved) != 1 || saved[0].Type != "welcome" {
		t.Fatalf("saved = %+v", saved)
	}
	if len(fakeTransport.Requests()) != 1 {
		t.Fatalf("webhook requests = %d, want 1", len(fakeTransport.Requests()))
	}
}

func TestNotifierFake(t *testing.T) {
	notifier := NewNotifier()
	fake := notifier.Fake()

	rec := Recipient{ID: "u-2", Email: "grace@example.com"}
	if err := notifier.Send(context.Background(), rec, welcomeNotif{UserName: "Grace"}); err != nil {
		t.Fatalf("Send(Fake): %v", err)
	}
	if len(fake.Records()) != 3 {
		t.Fatalf("records = %d, want 3", len(fake.Records()))
	}
}
