package marketing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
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

// Launch validates and queues a campaign. Unsubscribed, bounced, complained
// and pending addresses are excluded. Quota is reserved before enqueueing and
// released if enqueueing fails.
func (p *Campaigns) Launch(ctx context.Context, c Campaign) (LaunchResult, error) {
	if err := c.validate(); err != nil {
		return LaunchResult{}, err
	}
	if c.Status != "" && c.Status != CampaignDraft {
		return LaunchResult{}, fmt.Errorf("%w: campaign is %s, not draft", ErrInvalidInput, c.Status)
	}
	if c.ID == "" {
		c.ID = newID()
	}
	now := clockOr(p.Clock).Now()
	members, err := p.Store.Members(ctx, c.Account, c.ListID)
	if err != nil {
		return LaunchResult{}, err
	}
	var audience []Subscriber
	for _, m := range members {
		if m.Sendable() {
			audience = append(audience, m)
		}
	}
	res := LaunchResult{CampaignID: c.ID, AudienceSize: len(audience), Excluded: len(members) - len(audience)}
	policy := p.Policy
	if policy == "" {
		policy = QuotaReject
	}
	q, err := p.Entitlements.EmailQuota(ctx, c.Account)
	if err != nil {
		return res, err
	}
	n := int64(len(audience))
	if c.Author.Kind == AuthorAgent || p.RequireApproval {
		if p.Approver == nil {
			return res, ErrNeedsApproval
		}
		req := ApprovalRequest{CampaignID: c.ID, Account: c.Account, Author: c.Author, Subject: c.Subject,
			ListID: c.ListID, ScheduledAt: c.ScheduledAt, AudienceSize: len(audience), Excluded: res.Excluded,
			Quota: q, WillSend: len(audience), Policy: string(policy)}
		if !q.Unlimited {
			send := min(n, q.Remaining)
			if policy == QuotaReject && n > q.Remaining {
				send = 0
			}
			req.WillSend, req.WillTruncate, req.QuotaAfter = int(send), int(n-send), q.Remaining-send
		}
		a, err := p.Approver(ctx, req)
		if err != nil {
			return res, err
		}
		if !a.Approved {
			return res, ErrNotApproved
		}
		c.ApprovedBy, c.ApprovedAt = a.By, now
	}
	r, err := p.Entitlements.ReserveEmails(ctx, c.Account, n, policy == QuotaTruncate)
	if errors.Is(err, ErrQuotaExceeded) {
		res.Reason = fmt.Sprintf("campaign needs %d emails but plan %q has %d left", n, q.Plan, q.Remaining)
		return res, fmt.Errorf("%w: %s", ErrQuotaExceeded, res.Reason)
	}
	if err != nil {
		return res, err
	}
	if !r.Unlimited && r.Granted < n {
		res.Truncated = int(n - r.Granted)
		res.Reason = fmt.Sprintf("truncated to %d of %d recipients: plan %q email quota", r.Granted, n, q.Plan)
		audience = audience[:r.Granted]
	}
	at := c.ScheduledAt
	if at.Before(now) {
		at = now
	}
	items := make([]Item, len(audience))
	for i, s := range audience {
		items[i] = Item{ID: newID(), Account: c.Account, CampaignID: c.ID, Email: s.Email, State: StateQueued, NotBefore: at}
	}
	c.Status = CampaignQueued
	err = p.Store.PutCampaign(ctx, c)
	if err == nil {
		err = p.Outbox.Enqueue(ctx, items)
	}
	if err != nil {
		c.Status = CampaignDraft
		_ = p.Store.PutCampaign(ctx, c)
		_ = p.Entitlements.ReleaseEmails(ctx, c.Account, int64(len(items)))
		return res, err
	}
	res.Enqueued = len(items)
	return res, nil
}
