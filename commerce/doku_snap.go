package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/errs"
)

// SNAP token flow, from https://developers.doku.com/accept-payments/direct-api/snap/integration-guide/get-token-api/b2b:
// POST /authorization/v1/access-token/b2b with X-CLIENT-KEY, X-TIMESTAMP and
// X-SIGNATURE (SHA256withRSA over clientID|timestamp), body
// {"grantType":"client_credentials"}; the response carries accessToken and
// expiresIn (seconds; 900 in DOKU's sample).

// snapTokenCache holds one SNAP access token. Concurrent callers that find it
// missing or about to expire share a single refresh.
type snapTokenCache struct {
	mu       sync.Mutex
	token    string
	expires  time.Time
	inflight *tokenCall
}

type tokenCall struct {
	done  chan struct{}
	token string
	err   error
}

func (c *snapTokenCache) expiry(now time.Time) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.expires, c.token != "" && now.Before(c.expires)
}

func (c *snapTokenCache) invalidate(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == token {
		c.token, c.expires = "", time.Time{}
	}
}

// SNAPAccessToken returns a cached SNAP B2B access token, fetching a new one
// when none is cached or it expires within TokenRefreshSkew. Authentication
// failures match ErrDOKUAuth.
func (p *DOKUProvider) SNAPAccessToken(ctx context.Context) (string, error) {
	if p.snapKey == nil {
		return "", errs.UsageError("doku snap: SNAPPrivateKeyPEM is not configured")
	}
	c := &p.tokens
	c.mu.Lock()
	if c.token != "" && p.cfg.Now().Add(p.cfg.TokenRefreshSkew).Before(c.expires) {
		tok := c.token
		c.mu.Unlock()
		return tok, nil
	}
	call := c.inflight
	leader := call == nil
	if leader {
		call = &tokenCall{done: make(chan struct{})}
		c.inflight = call
	}
	c.mu.Unlock()
	if !leader {
		select {
		case <-call.done:
			return call.token, call.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	tok, exp, err := p.fetchToken(ctx)
	c.mu.Lock()
	if err == nil {
		c.token, c.expires = tok, exp
	}
	c.inflight = nil
	call.token, call.err = tok, err
	c.mu.Unlock()
	close(call.done)
	return tok, err
}

func (p *DOKUProvider) fetchToken(ctx context.Context) (string, time.Time, error) {
	now := p.cfg.Now()
	ts := p.snapTimestamp(now)
	sig, err := DOKUSNAPTokenSignature(p.snapKey, p.cfg.ClientID, ts)
	if err != nil {
		return "", time.Time{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+dokuTokenPath,
		strings.NewReader(`{"grantType":"client_credentials"}`))
	if err != nil {
		return "", time.Time{}, errs.FailureError("doku snap token: build request failed")
	}
	req.Header.Set("X-CLIENT-KEY", p.cfg.ClientID)
	req.Header.Set("X-TIMESTAMP", ts)
	req.Header.Set("X-SIGNATURE", sig)
	req.Header.Set("Content-Type", "application/json")
	var res struct {
		ResponseCode string          `json:"responseCode"`
		AccessToken  string          `json:"accessToken"`
		ExpiresIn    json.RawMessage `json:"expiresIn"`
	}
	if err := p.send(req, "snap token", &res); err != nil {
		return "", time.Time{}, err
	}
	secs, err := strconv.ParseInt(strings.Trim(string(res.ExpiresIn), `"`), 10, 64)
	if res.AccessToken == "" || err != nil || secs <= 0 {
		return "", time.Time{}, &DOKUError{Op: "snap token", HTTPStatus: http.StatusOK, Code: res.ResponseCode,
			Messages: []string{"response has no usable accessToken/expiresIn"}}
	}
	return res.AccessToken, now.Add(time.Duration(secs) * time.Second), nil
}

// snapTimestamp formats X-TIMESTAMP as ISO 8601 with offset, e.g.
// 2024-03-19T14:39:01+07:00 as in DOKU's SNAP samples.
func (p *DOKUProvider) snapTimestamp(t time.Time) string {
	return t.In(p.cfg.SNAPTimestampZone).Format("2006-01-02T15:04:05-07:00")
}

// SNAPRequest sends a SNAP transactional request (for example a VA, QRIS or
// direct-debit status check) and decodes the JSON response into out. path
// is the endpoint path including any query, as signed. channelID is the
// CHANNEL-ID header ("H2H" for VA and QRIS per DOKU's docs). The request is
// signed with DOKUSNAPSymmetricSignature using the cached access token; a 401
// drops the cached token so the next call fetches a fresh one.
func (p *DOKUProvider) SNAPRequest(ctx context.Context, method, path, channelID string, body, out any) error {
	tok, err := p.SNAPAccessToken(ctx)
	if err != nil {
		return err
	}
	var payload []byte
	if body != nil {
		if payload, err = json.Marshal(body); err != nil {
			return errs.UsageError("doku snap: request body is not JSON-encodable")
		}
	}
	ts := p.snapTimestamp(p.cfg.Now())
	sig, err := DOKUSNAPSymmetricSignature(p.snapSec, method, path, tok, ts, payload)
	if err != nil {
		return err
	}
	extID, err := p.externalID()
	if err != nil {
		return err
	}
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, rd)
	if err != nil {
		return errs.FailureError("doku snap: build request failed")
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-TIMESTAMP", ts)
	req.Header.Set("X-SIGNATURE", sig)
	req.Header.Set("X-PARTNER-ID", p.cfg.ClientID)
	req.Header.Set("X-EXTERNAL-ID", extID)
	req.Header.Set("CHANNEL-ID", channelID)
	req.Header.Set("Content-Type", "application/json")
	err = p.send(req, "snap "+method+" "+strings.SplitN(path, "?", 2)[0], out)
	if de, ok := err.(*DOKUError); ok && de.HTTPStatus == http.StatusUnauthorized {
		p.tokens.invalidate(tok)
	}
	return err
}

// externalID returns X-EXTERNAL-ID: a numeric string unique within the day
// (SNAP symmetric-signature page). 18 random digits.
func (p *DOKUProvider) externalID() (string, error) {
	b := make([]byte, 18)
	if _, err := io.ReadFull(p.cfg.Rand, b); err != nil {
		return "", errs.FailureError("doku snap: external ID randomness unavailable")
	}
	var s strings.Builder
	for _, c := range b {
		fmt.Fprintf(&s, "%d", int(c)%10)
	}
	return s.String(), nil
}
