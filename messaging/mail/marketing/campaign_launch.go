package marketing

import (
	"context"
	"errors"
	"fmt"
	"time"
)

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

	audience, excluded, err := p.resolveAudience(ctx, c.Account, c.ListID)
	if err != nil {
		return LaunchResult{}, err
	}
	res := LaunchResult{CampaignID: c.ID, AudienceSize: len(audience), Excluded: excluded}
	policy := p.effectivePolicy()

	q, err := p.Entitlements.EmailQuota(ctx, c.Account)
	if err != nil {
		return res, err
	}
	if err := p.maybeApprove(ctx, &c, q, len(audience), excluded, policy, now); err != nil {
		return res, err
	}

	audience, truncated, reason, err := p.reserveAudience(ctx, c.Account, audience, q, policy)
	if reason != "" {
		res.Reason = reason
	}
	if err != nil {
		return res, err
	}
	res.Truncated = truncated

	if err := p.enqueueCampaign(ctx, c, audience, now); err != nil {
		return res, err
	}
	res.Enqueued = len(audience)
	return res, nil
}

func (p *Campaigns) effectivePolicy() QuotaPolicy {
	if p.Policy == "" {
		return QuotaReject
	}
	return p.Policy
}

func (p *Campaigns) resolveAudience(ctx context.Context, account, listID string) ([]Subscriber, int, error) {
	members, err := p.Store.Members(ctx, account, listID)
	if err != nil {
		return nil, 0, err
	}
	var audience []Subscriber
	for _, m := range members {
		if m.Sendable() {
			audience = append(audience, m)
		}
	}
	return audience, len(members) - len(audience), nil
}

func (p *Campaigns) maybeApprove(ctx context.Context, c *Campaign, q Quota, size, excluded int, policy QuotaPolicy, now time.Time) error {
	if c.Author.Kind != AuthorAgent && !p.RequireApproval {
		return nil
	}
	if p.Approver == nil {
		return ErrNeedsApproval
	}
	n := int64(size)
	req := ApprovalRequest{
		CampaignID: c.ID, Account: c.Account, Author: c.Author, Subject: c.Subject,
		ListID: c.ListID, ScheduledAt: c.ScheduledAt, AudienceSize: size, Excluded: excluded,
		Quota: q, WillSend: size, Policy: string(policy),
	}
	if !q.Unlimited {
		send := min(n, q.Remaining)
		if policy == QuotaReject && n > q.Remaining {
			send = 0
		}
		req.WillSend, req.WillTruncate, req.QuotaAfter = int(send), int(n-send), q.Remaining-send
	}
	a, err := p.Approver(ctx, req)
	if err != nil {
		return err
	}
	if !a.Approved {
		return ErrNotApproved
	}
	c.ApprovedBy, c.ApprovedAt = a.By, now
	return nil
}

func (p *Campaigns) reserveAudience(ctx context.Context, account string, audience []Subscriber, q Quota, policy QuotaPolicy) ([]Subscriber, int, string, error) {
	n := int64(len(audience))
	r, err := p.Entitlements.ReserveEmails(ctx, account, n, policy == QuotaTruncate)
	if errors.Is(err, ErrQuotaExceeded) {
		reason := fmt.Sprintf("campaign needs %d emails but plan %q has %d left", n, q.Plan, q.Remaining)
		return nil, 0, reason, fmt.Errorf("%w: %s", ErrQuotaExceeded, reason)
	}
	if err != nil {
		return nil, 0, "", err
	}
	if !r.Unlimited && r.Granted < n {
		reason := fmt.Sprintf("truncated to %d of %d recipients: plan %q email quota", r.Granted, n, q.Plan)
		return audience[:r.Granted], int(n - r.Granted), reason, nil
	}
	return audience, 0, "", nil
}

func (p *Campaigns) enqueueCampaign(ctx context.Context, c Campaign, audience []Subscriber, now time.Time) error {
	at := c.ScheduledAt
	if at.Before(now) {
		at = now
	}
	items := make([]Item, len(audience))
	for i, s := range audience {
		items[i] = Item{ID: newID(), Account: c.Account, CampaignID: c.ID, Email: s.Email, State: StateQueued, NotBefore: at}
	}
	c.Status = CampaignQueued
	err := p.Store.PutCampaign(ctx, c)
	if err == nil {
		err = p.Outbox.Enqueue(ctx, items)
	}
	if err != nil {
		c.Status = CampaignDraft
		_ = p.Store.PutCampaign(ctx, c)
		_ = p.Entitlements.ReleaseEmails(ctx, c.Account, int64(len(items)))
		return err
	}
	return nil
}
