package marketing_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/messaging/mail"
	"pkg.krewire.com/go/messaging/mail/marketing"
)

func TestDoubleOptInRecordsConsent(t *testing.T) {
	e := newEnv(t)
	tok, err := e.subs.Subscribe(e.ctx, acct, "news", "Ana@Example.com", "Ana",
		marketing.Consent{Source: "footer-form", IP: "203.0.113.7", UserAgent: "UA/1"})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := e.store.Subscriber(e.ctx, acct, "ana@example.com")
	if s.Status != marketing.StatusPending || s.Sendable() || s.Consent.At.IsZero() || s.Consent.IP != "203.0.113.7" {
		t.Fatalf("pending subscriber = %+v", s)
	}
	if err := e.subs.Unsubscribe(e.ctx, tok); !errors.Is(err, marketing.ErrInvalidToken) {
		t.Fatalf("a confirm token must not unsubscribe: %v", err)
	}
	s, err = e.subs.Confirm(e.ctx, tok)
	if err != nil || s.Status != marketing.StatusSubscribed || s.Consent.ConfirmedAt.IsZero() {
		t.Fatalf("confirm = %+v, %v", s, err)
	}
	if _, err := e.subs.Subscribe(e.ctx, acct, "news", "not-an-email", "", marketing.Consent{Source: "x"}); !errors.Is(err, marketing.ErrInvalidEmail) {
		t.Fatalf("invalid email: %v", err)
	}
	tok2, _ := e.subs.Subscribe(e.ctx, acct, "news", "late@example.com", "", marketing.Consent{Source: "x"})
	e.clock.Advance(marketing.DefaultConfirmTTL + time.Second)
	if _, err := e.subs.Confirm(e.ctx, tok2); !errors.Is(err, marketing.ErrInvalidToken) {
		t.Fatalf("expired confirm token accepted: %v", err)
	}
}

func TestSuppressedAddressesAreNeverSentTo(t *testing.T) {
	e := newEnv(t)
	for _, a := range []string{"ok@example.com", "unsub@example.com", "bounce@example.com", "spam@example.com", "late@example.com"} {
		e.subscribe(t, a)
	}
	_, _ = e.subs.Subscribe(e.ctx, acct, "news", "pending@example.com", "", marketing.Consent{Source: "x"})
	_ = e.subs.Unsubscribe(e.ctx, e.subs.UnsubscribeToken(acct, "unsub@example.com", ""))
	_ = e.subs.HandleBounce(e.ctx, acct, "bounce@example.com", "")
	_ = e.subs.HandleComplaint(e.ctx, acct, "spam@example.com", "")
	if _, err := e.subs.Subscribe(e.ctx, acct, "news", "spam@example.com", "", marketing.Consent{Source: "x"}); !errors.Is(err, marketing.ErrSuppressed) {
		t.Fatalf("complained address re-subscribed: %v", err)
	}
	res, err := e.camps.Launch(e.ctx, e.campaign())
	if err != nil {
		t.Fatal(err)
	}
	if res.Enqueued != 2 || res.Excluded != 4 {
		t.Fatalf("launch = %+v", res)
	}
	// late@ unsubscribes after the campaign was queued: skipped at send time.
	_ = e.subs.Unsubscribe(e.ctx, e.subs.UnsubscribeToken(acct, "late@example.com", res.CampaignID))
	e.drain(t)
	for _, m := range e.driver.msgs {
		if m.To[0] != "ok@example.com" {
			t.Fatalf("sent to suppressed address %s", m.To[0])
		}
	}
	rep, _ := e.outbox.Report(e.ctx, acct, res.CampaignID)
	if rep.Sent != 1 || rep.Skipped != 1 || rep.Unsubscribed != 1 || !rep.Done {
		t.Fatalf("report = %+v", rep)
	}
	if e.ent.Used(acct) != 1 {
		t.Fatalf("quota for the skipped message must be released, used=%d", e.ent.Used(acct))
	}
}

func TestUnsubscribeTokenSignedAndPurposeBound(t *testing.T) {
	e := newEnv(t)
	e.subscribe(t, "ana@example.com")
	good := e.subs.UnsubscribeToken(acct, "ana@example.com", "c1")
	payload, sig, _ := strings.Cut(good, ".")
	other, _ := marketing.NewSigner([]byte("ffffffffffffffffffffffffffffffff"))
	forged := other.Sign(marketing.Claims{Purpose: marketing.PurposeUnsubscribe, Account: acct, Email: "ana@example.com"}, e.clock.Now(), 0)
	flip := func(s string) string {
		b := []byte(s)
		b[len(b)/2] ^= 1
		return string(b)
	}
	for name, tok := range map[string]string{
		"payload": flip(payload) + "." + sig, "signature": payload + "." + flip(sig),
		"forged": forged, "empty": "", "nodot": payload,
	} {
		if err := e.subs.Unsubscribe(e.ctx, tok); !errors.Is(err, marketing.ErrInvalidToken) {
			t.Errorf("%s token accepted: %v", name, err)
		}
	}
	if _, err := marketing.NewSigner([]byte("short")); err == nil {
		t.Fatal("short key accepted")
	}
	srv := httptest.NewServer(marketing.UnsubscribeHandler(e.subs))
	defer srv.Close()
	// GET (link scanners) must not unsubscribe.
	resp, err := http.Get(srv.URL + "?token=" + url.QueryEscape(good))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("get: %v %v", resp, err)
	}
	resp.Body.Close()
	if s, _ := e.store.Subscriber(e.ctx, acct, "ana@example.com"); s.Status != marketing.StatusSubscribed {
		t.Fatal("GET unsubscribed")
	}
	resp, _ = http.Post(srv.URL+"?token="+url.QueryEscape(flip(payload)+"."+sig), "application/x-www-form-urlencoded", strings.NewReader(marketing.ListUnsubscribeOneClick))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("tampered POST = %d", resp.StatusCode)
	}
	resp.Body.Close()
	// RFC 8058 one-click POST, no cookie or login.
	resp, _ = http.Post(srv.URL+"?token="+url.QueryEscape(good), "application/x-www-form-urlencoded", strings.NewReader(marketing.ListUnsubscribeOneClick))
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("one-click POST = %d %s", resp.StatusCode, b)
	}
	resp.Body.Close()
	if s, _ := e.store.Subscriber(e.ctx, acct, "ana@example.com"); s.Status != marketing.StatusUnsubscribed {
		t.Fatalf("status after one-click = %s", s.Status)
	}
}

func TestQuotaRejectTruncateAndUnlimited(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.subscribe(t, fmt.Sprintf("u%d@example.com", i))
	}
	e.ent = marketing.NewMemoryEntitlements(map[string]marketing.PlanLimit{"tiny": {Max: 3}, "pro": {Unlimited: true}})
	e.ent.SetPlan(acct, "tiny")
	e.camps.Entitlements = e.ent
	_, err := e.camps.Launch(e.ctx, e.campaign())
	if !errors.Is(err, marketing.ErrQuotaExceeded) || !strings.Contains(err.Error(), `needs 5 emails but plan "tiny" has 3 left`) {
		t.Fatalf("reject = %v", err)
	}
	if e.ent.Used(acct) != 0 {
		t.Fatal("rejected campaign consumed quota")
	}
	e.camps.Policy = marketing.QuotaTruncate
	res, err := e.camps.Launch(e.ctx, e.campaign())
	if err != nil || res.Enqueued != 3 || res.Truncated != 2 || !strings.Contains(res.Reason, "truncated to 3 of 5") {
		t.Fatalf("truncate = %+v %v", res, err)
	}
	e.ent.SetPlan(acct, "pro")
	for i := 5; i < 1000; i++ {
		_ = e.store.PutSubscriber(e.ctx, marketing.Subscriber{Account: acct, Email: fmt.Sprintf("u%d@example.com", i), Lists: []string{"news"}, Status: marketing.StatusSubscribed})
	}
	res, err = e.camps.Launch(e.ctx, e.campaign())
	if err != nil || res.Enqueued != 1000 || res.Truncated != 0 {
		t.Fatalf("unlimited plan capped: %+v %v", res, err)
	}
}

func TestQuotaReservationIsAtomic(t *testing.T) {
	ent := marketing.NewMemoryEntitlements(map[string]marketing.PlanLimit{"basic": {Max: 400}})
	ent.SetPlan(acct, "basic")
	var wg sync.WaitGroup
	var mu sync.Mutex
	granted := 0
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ent.ReserveEmails(t.Context(), acct, 10, false); err == nil {
				mu.Lock()
				granted++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if granted != 40 || ent.Used(acct) != 400 {
		t.Fatalf("granted %d reservations, used %d; want 40 and 400", granted, ent.Used(acct))
	}
}

func TestThrottleRespectedWithFakeClock(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.subscribe(t, fmt.Sprintf("u%d@example.com", i))
	}
	e.disp.Rates = map[string]marketing.Rate{"stamp": {Messages: 2, Per: time.Second}}
	if _, err := e.camps.Launch(e.ctx, e.campaign()); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if len(e.driver.at) != 5 {
		t.Fatalf("sent %d", len(e.driver.at))
	}
	for i := 1; i < len(e.driver.at); i++ {
		if gap := e.driver.at[i].Sub(e.driver.at[i-1]); gap < 500*time.Millisecond {
			t.Fatalf("send %d only %v after the previous one", i, gap)
		}
	}
}

func TestScheduledCampaignWaitsForItsTime(t *testing.T) {
	e := newEnv(t)
	e.subscribe(t, "a@example.com")
	c := e.campaign()
	c.ScheduledAt = e.clock.Now().Add(time.Hour)
	if _, err := e.camps.Launch(e.ctx, c); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if len(e.driver.msgs) != 0 {
		t.Fatal("sent before schedule")
	}
	e.clock.Advance(time.Hour)
	e.drain(t)
	if len(e.driver.msgs) != 1 {
		t.Fatal("not sent at schedule")
	}
}

func TestFailingDriverRetriesThenDeadLetters(t *testing.T) {
	e := newEnv(t)
	e.subscribe(t, "a@example.com")
	e.driver.fail = true
	res, err := e.camps.Launch(e.ctx, e.campaign())
	if err != nil {
		t.Fatal(err)
	}
	r, _ := e.disp.RunOnce(e.ctx)
	if r.Retried != 1 {
		t.Fatalf("first failure = %+v", r)
	}
	rep, _ := e.outbox.Report(e.ctx, acct, res.CampaignID)
	if rep.Retrying != 1 {
		t.Fatalf("report after failure = %+v", rep)
	}
	if r, _ := e.disp.RunOnce(e.ctx); r.Claimed != 0 {
		t.Fatal("retry ran before its backoff")
	}
	e.clock.Advance(time.Minute)
	if r, _ := e.disp.RunOnce(e.ctx); r.Retried != 1 {
		t.Fatalf("second attempt = %+v", r)
	}
	e.clock.Advance(2 * time.Minute)
	if r, _ := e.disp.RunOnce(e.ctx); r.Dead != 1 {
		t.Fatalf("third attempt should dead-letter: %+v", r)
	}
	dead, _ := e.outbox.DeadLetters(e.ctx, acct, res.CampaignID)
	if len(dead) != 1 || dead[0].Attempts != 3 || !strings.Contains(dead[0].LastError, "421") {
		t.Fatalf("dead letters = %+v", dead)
	}
	if e.ent.Used(acct) != 0 {
		t.Fatal("dead-lettered message kept its quota")
	}
}

func TestEveryCampaignMessageCarriesListUnsubscribe(t *testing.T) {
	e := newEnv(t)
	e.subscribe(t, "a@example.com")
	e.subscribe(t, "b@example.com")
	if _, err := e.camps.Launch(e.ctx, e.campaign()); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if len(e.driver.msgs) != 2 {
		t.Fatalf("sent %d", len(e.driver.msgs))
	}
	for _, m := range e.driver.msgs {
		lu := m.Headers[marketing.HeaderListUnsubscribe]
		if !strings.Contains(lu, "<https://shop.example.com/mail/unsubscribe?token=") || !strings.Contains(lu, "<mailto:unsub@example.com") {
			t.Fatalf("List-Unsubscribe = %q", lu)
		}
		if m.Headers[marketing.HeaderListUnsubscribePost] != "List-Unsubscribe=One-Click" {
			t.Fatal("missing List-Unsubscribe-Post")
		}
		raw, _ := mail.BuildMIME(m)
		if !strings.Contains(string(raw), "List-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n") {
			t.Fatal("header missing from MIME")
		}
		if !strings.Contains(m.HTMLBody, "https://shop.example.com/mail/unsubscribe?token=") || !strings.Contains(m.TextBody, m.To[0]) {
			t.Fatalf("merge variables not rendered: %q", m.HTMLBody)
		}
	}
	if _, err := marketing.ListUnsubscribeHeaders("http://insecure.example.com/u", "t", ""); err == nil {
		t.Fatal("non-HTTPS one-click endpoint accepted")
	}
}

func TestAgentCampaignNeedsApprovalWithAudienceAndQuota(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 3; i++ {
		e.subscribe(t, fmt.Sprintf("u%d@example.com", i))
	}
	c := e.campaign()
	c.Author = marketing.Author{Kind: marketing.AuthorAgent, ID: "agent-7"}
	if _, err := e.camps.Launch(e.ctx, c); !errors.Is(err, marketing.ErrNeedsApproval) {
		t.Fatalf("agent campaign sent without approver: %v", err)
	}
	var seen marketing.ApprovalRequest
	e.camps.Approver = func(_ context.Context, r marketing.ApprovalRequest) (marketing.Approval, error) {
		seen = r
		return marketing.Approval{Approved: false}, nil
	}
	if _, err := e.camps.Launch(e.ctx, c); !errors.Is(err, marketing.ErrNotApproved) {
		t.Fatalf("denied campaign: %v", err)
	}
	if seen.AudienceSize != 3 || seen.Quota.Remaining != 400 || seen.QuotaAfter != 397 || seen.WillSend != 3 || seen.Author.ID != "agent-7" {
		t.Fatalf("approval request = %+v", seen)
	}
	if e.ent.Used(acct) != 0 || len(e.driver.msgs) != 0 {
		t.Fatal("denied campaign consumed quota or sent")
	}
	e.camps.Approver = func(_ context.Context, r marketing.ApprovalRequest) (marketing.Approval, error) {
		return marketing.Approval{Approved: true, By: "owner"}, nil
	}
	res, err := e.camps.Launch(e.ctx, c)
	if err != nil || res.Enqueued != 3 {
		t.Fatalf("approved = %+v %v", res, err)
	}
	stored, _ := e.store.Campaign(e.ctx, acct, res.CampaignID)
	if stored.ApprovedBy != "owner" || stored.ApprovedAt.IsZero() {
		t.Fatalf("approval not recorded: %+v", stored)
	}
}

func TestSendReportIsMachineReadable(t *testing.T) {
	e := newEnv(t)
	for _, a := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		e.subscribe(t, a)
	}
	res, _ := e.camps.Launch(e.ctx, e.campaign())
	e.drain(t)
	_ = e.subs.HandleBounce(e.ctx, acct, "a@example.com", res.CampaignID)
	_ = e.subs.HandleComplaint(e.ctx, acct, "b@example.com", res.CampaignID)
	_ = e.subs.Unsubscribe(e.ctx, e.subs.UnsubscribeToken(acct, "c@example.com", res.CampaignID))
	rep, _ := e.outbox.Report(e.ctx, acct, res.CampaignID)
	b, _ := json.Marshal(rep)
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]float64{"sent": 3, "failed": 0, "bounced": 1, "complained": 1, "unsubscribed": 1} {
		if got[k] != want {
			t.Fatalf("%s = %v, want %v (%s)", k, got[k], want, b)
		}
	}
}

func TestCampaignValidationAndPresetsAreData(t *testing.T) {
	e := newEnv(t)
	c := e.campaign()
	c.Author.Kind = ""
	if _, err := e.camps.Launch(e.ctx, c); !errors.Is(err, marketing.ErrInvalidInput) {
		t.Fatalf("missing author kind: %v", err)
	}
	if _, ok := mail.LookupSMTPPreset("brevo"); !ok {
		t.Fatal("brevo preset missing")
	}
}
