package marketing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// CampaignStatus tracks a campaign from draft to queued.
type CampaignStatus string

const (
	CampaignDraft     CampaignStatus = "draft"
	CampaignQueued    CampaignStatus = "queued"
	CampaignCancelled CampaignStatus = "cancelled"
)

// AuthorKind tells who drafted a campaign.
type AuthorKind string

const (
	AuthorHuman AuthorKind = "human"
	AuthorAgent AuthorKind = "agent"
)

// Author is who drafted a campaign.
type Author struct {
	Kind AuthorKind `json:"kind"`
	ID   string     `json:"id"`
}

// Campaign is one send to a list. Subject, HTMLBody and TextBody are
// templates rendered per subscriber with merge variables (see Renderer).
type Campaign struct {
	ID          string         `json:"id"`
	Account     string         `json:"account"`
	ListID      string         `json:"list_id"`
	From        string         `json:"from"`
	ReplyTo     string         `json:"reply_to,omitempty"`
	Subject     string         `json:"subject"`
	HTMLBody    string         `json:"html_body,omitempty"`
	TextBody    string         `json:"text_body,omitempty"`
	ScheduledAt time.Time      `json:"scheduled_at,omitzero"`
	Author      Author         `json:"author"`
	Status      CampaignStatus `json:"status"`
	ApprovedBy  string         `json:"approved_by,omitempty"`
	ApprovedAt  time.Time      `json:"approved_at,omitzero"`
}

func (c Campaign) validate() error {
	switch {
	case c.Account == "", c.ListID == "", c.From == "", strings.TrimSpace(c.Subject) == "":
		return fmt.Errorf("%w: campaign needs account, list, from and subject", ErrInvalidInput)
	case c.HTMLBody == "" && c.TextBody == "":
		return fmt.Errorf("%w: campaign needs an html or text body", ErrInvalidInput)
	case c.Author.Kind != AuthorHuman && c.Author.Kind != AuthorAgent:
		return fmt.Errorf("%w: campaign author kind must be human or agent", ErrInvalidInput)
	}
	return nil
}

// QuotaPolicy decides what happens when the audience exceeds the quota.
type QuotaPolicy string

const (
	// QuotaReject refuses the whole campaign (default).
	QuotaReject QuotaPolicy = "reject"
	// QuotaTruncate sends to as many subscribers as the quota allows, in
	// stable email order, and reports how many were cut.
	QuotaTruncate QuotaPolicy = "truncate"
)

// ApprovalRequest is what a human sees before an agent-drafted campaign is
// sent: the audience and its impact on the plan quota.
type ApprovalRequest struct {
	CampaignID   string    `json:"campaign_id"`
	Account      string    `json:"account"`
	Author       Author    `json:"author"`
	Subject      string    `json:"subject"`
	ListID       string    `json:"list_id"`
	ScheduledAt  time.Time `json:"scheduled_at,omitzero"`
	AudienceSize int       `json:"audience_size"`
	Excluded     int       `json:"excluded"`
	Quota        Quota     `json:"quota"`
	WillSend     int       `json:"will_send"`
	WillTruncate int       `json:"will_truncate"`
	QuotaAfter   int64     `json:"quota_after"`
	Policy       string    `json:"policy"`
}

// Approval is a human decision on an ApprovalRequest.
type Approval struct {
	Approved bool
	By       string
}

// Approver is the approval callback, for example a bridge to a sec approval
// signal. It runs before any quota is reserved.
type Approver func(ctx context.Context, req ApprovalRequest) (Approval, error)

// LaunchResult is the machine-readable outcome of Launch.
type LaunchResult struct {
	CampaignID   string `json:"campaign_id"`
	AudienceSize int    `json:"audience_size"`
	Excluded     int    `json:"excluded"`
	Enqueued     int    `json:"enqueued"`
	Truncated    int    `json:"truncated"`
	Reason       string `json:"reason,omitempty"`
}

// Campaigns plans campaigns: it resolves the audience, asks for approval,
// reserves quota and fills the outbox.
type Campaigns struct {
	Store        Store
	Entitlements Entitlements
	Outbox       Outbox
	Policy       QuotaPolicy
	// Approver is mandatory for agent-drafted campaigns; human-drafted
	// campaigns also go through it when RequireApproval is set.
	Approver        Approver
	RequireApproval bool
	Clock           Clock
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
