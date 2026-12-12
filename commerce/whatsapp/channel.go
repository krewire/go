package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/krewire/krewire/commerce"
)

// Message is a free-form (session) text message. Providers accept it only
// inside the customer service window opened by the contact's last inbound
// message; outside it, use a pre-approved template.
type Message struct {
	To   string `json:"to"` // E.164, normalised by the caller or the outbox
	Text string `json:"text"`
	// PreviewURL asks the provider to render a link preview.
	PreviewURL bool `json:"preview_url,omitempty"`
}

// TemplateParam is one template variable. Name is set for templates that use
// named parameters and empty for positional ones (in order).
type TemplateParam struct {
	Name string `json:"name,omitempty"`
	Text string `json:"text"`
}

// TemplateMessage addresses a template the provider has approved. Name and
// Language must match the approved template exactly.
type TemplateMessage struct {
	To       string          `json:"to"`
	Name     string          `json:"name"`
	Language string          `json:"language"`
	Body     []TemplateParam `json:"body,omitempty"`
	Header   []TemplateParam `json:"header,omitempty"`
}

// SendResult is the provider's acceptance of a message. Acceptance is not
// delivery: delivery arrives later as a status Event for ProviderID.
type SendResult struct {
	ProviderID string `json:"provider_id"`
	// Recipient is the provider's ID for the recipient, when returned.
	Recipient string `json:"recipient,omitempty"`
}

// Health is the state of a sender connection.
type Health string

const (
	HealthConnected    Health = "connected"
	HealthDegraded     Health = "degraded"
	HealthDisconnected Health = "disconnected"
)

// ChannelStatus describes a sender (business number) as the provider sees it.
type ChannelStatus struct {
	Provider string `json:"provider"`
	Sender   string `json:"sender"`
	Health   Health `json:"health"`
	// Detail is the provider's raw status and quality signal, for display.
	Detail map[string]string `json:"detail,omitempty"`
}

// Channel sends messages through one sender (business phone number) of an
// official provider. Implementations must be safe for concurrent use.
type Channel interface {
	// Name identifies the provider, for example "whatsapp_cloud".
	Name() string
	// Sender is the sender identity (the provider's business number ID).
	Sender() string
	Send(ctx context.Context, m Message) (SendResult, error)
	SendTemplate(ctx context.Context, m TemplateMessage) (SendResult, error)
	// Status reports whether the sender can currently send.
	Status(ctx context.Context) (ChannelStatus, error)
}

// Webhook is the inbound contract of a provider.
type Webhook interface {
	// Handshake answers a provider subscription handshake (such as a
	// verify-token challenge) and reports whether r was one.
	Handshake(w http.ResponseWriter, r *http.Request) bool
	// Parse authenticates body (the raw request body) against r's headers
	// and decodes it into events. An authentication failure must return an
	// error wrapping ErrSignature.
	Parse(r *http.Request, body []byte) ([]Event, error)
}

// EventKind classifies an inbound Event.
type EventKind string

const (
	EventMessage EventKind = "message" // a contact wrote to the business
	EventStatus  EventKind = "status"  // delivery status of an outbound message
)

// DeliveryState is the provider-reported state of an outbound message.
type DeliveryState string

const (
	DeliverySent      DeliveryState = "sent"
	DeliveryDelivered DeliveryState = "delivered"
	DeliveryRead      DeliveryState = "read"
	DeliveryPlayed    DeliveryState = "played"
	DeliveryFailed    DeliveryState = "failed"
)

// rank orders delivery states so late, out-of-order webhooks never move a
// message backwards. Failed is terminal.
func (s DeliveryState) rank() int {
	switch s {
	case DeliverySent:
		return 1
	case DeliveryDelivered:
		return 2
	case DeliveryRead, DeliveryPlayed:
		return 3
	case DeliveryFailed:
		return 4
	}
	return 0
}

// Event is one inbound provider event.
type Event struct {
	Kind     EventKind `json:"kind"`
	Provider string    `json:"provider"`
	// Sender is the business number the event concerns (the provider's
	// business number ID); it routes the event to a store.
	Sender string `json:"sender"`
	// ID is the provider message ID: of the inbound message, or of the
	// outbound message a status refers to.
	ID          string        `json:"id"`
	From        string        `json:"from,omitempty"` // E.164 of the contact
	ContactName string        `json:"contact_name,omitempty"`
	Type        string        `json:"type,omitempty"` // provider message type ("text", "image"...)
	Text        string        `json:"text,omitempty"`
	Status      DeliveryState `json:"status,omitempty"`
	Recipient   string        `json:"recipient,omitempty"`
	ErrorCode   string        `json:"error_code,omitempty"`
	ErrorText   string        `json:"error_text,omitempty"`
	// OptedOut is set when a failure says the recipient stopped the
	// business's marketing messages at the provider.
	OptedOut bool      `json:"opted_out,omitempty"`
	At       time.Time `json:"at"`
}

// Key is the idempotency key of e: provider, kind, message ID and, for a
// status, the state (so sent then delivered are two events, a replayed
// delivered is one).
func (e Event) Key() string {
	k := fmt.Sprintf("wa:%s:%s:%s", e.Provider, e.Kind, e.ID)
	if e.Kind == EventStatus {
		k += ":" + string(e.Status)
	}
	return k
}

// SendError is a classified provider failure. Retryable errors (throughput,
// outage, disconnection) are retried by the Dispatcher; the others
// dead-letter at once with Reason recorded.
type SendError struct {
	Provider  string
	Code      string
	Reason    string
	Retryable bool
	// OptedOut means the recipient stopped marketing messages at the
	// provider; the Dispatcher records the opt-out.
	OptedOut bool
	Err      error
}

func (e *SendError) Error() string {
	s := "whatsapp: " + e.Provider + " send failed"
	if e.Code != "" {
		s += " (" + e.Code + ")"
	}
	if e.Reason != "" {
		s += ": " + e.Reason
	}
	return s
}

func (e *SendError) Unwrap() error { return e.Err }

// IsRetryable reports whether err should be retried. Unclassified errors
// (network failures, a disconnected provider) are retryable; validation
// errors are not.
func IsRetryable(err error) bool {
	var se *SendError
	if errors.As(err, &se) {
		return se.Retryable
	}
	return err != nil && !errors.Is(err, commerce.ErrValidation)
}

var (
	// ErrSignature means an inbound webhook failed authentication.
	ErrSignature = errors.New("whatsapp: webhook signature invalid")
	// ErrDisconnected means the sender cannot currently send.
	ErrDisconnected = errors.New("whatsapp: channel disconnected")
	// ErrNotFound hides records that do not exist or belong to another store.
	ErrNotFound = errors.New("whatsapp: not found")
	// ErrHumanRequired means an agent tried to send without an enabled
	// auto-reply policy; a human must send the draft.
	ErrHumanRequired = errors.New("whatsapp: a human must send this message")
	// ErrNeedsApproval means a broadcast is above the approval threshold and
	// no Approver is configured.
	ErrNeedsApproval = errors.New("whatsapp: broadcast needs approval")
	// ErrNotApproved means the approver rejected a broadcast.
	ErrNotApproved = errors.New("whatsapp: broadcast not approved")
	// ErrOptedOut means an automated message was addressed to a contact
	// who opted out.
	ErrOptedOut = errors.New("whatsapp: contact opted out")
	// ErrEvidence means evidence could not be recorded, so the automated
	// action was refused.
	ErrEvidence = errors.New("whatsapp: evidence not recorded")
)
