package crypt

import (
	"crypto/hmac"
	"encoding/hex"
	"net/url"
	"strconv"
	"time"
)

// SignURL appends an HMAC-SHA256 "signature" query parameter to rawURL.
func (s *Signer) SignURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Del("signature")
	u.RawQuery = q.Encode()

	mac := computeMAC(s.primary, u.String())
	q.Set("signature", hex.EncodeToString(mac))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// TemporarySignedURL appends "expires" and "signature" query parameters valid for ttl.
func (s *Signer) TemporarySignedURL(rawURL string, ttl time.Duration) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Del("signature")
	q.Set("expires", strconv.FormatInt(s.now().Add(ttl).Unix(), 10))
	u.RawQuery = q.Encode()

	mac := computeMAC(s.primary, u.String())
	q.Set("signature", hex.EncodeToString(mac))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// VerifyURL checks the HMAC-SHA256 "signature" (and "expires" if present) on signedURL.
func (s *Signer) VerifyURL(signedURL string) (bool, error) {
	u, err := url.Parse(signedURL)
	if err != nil {
		return false, err
	}
	q := u.Query()
	sigHex := q.Get("signature")
	if sigHex == "" {
		return false, nil
	}
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil {
		return false, nil
	}

	if expStr := q.Get("expires"); expStr != "" {
		expUnix, err := strconv.ParseInt(expStr, 10, 64)
		if err != nil || s.now().Unix() > expUnix {
			return false, nil
		}
	}

	q.Del("signature")
	u.RawQuery = q.Encode()
	canonical := u.String()

	if hmac.Equal(sigBytes, computeMAC(s.primary, canonical)) {
		return true, nil
	}
	for _, fb := range s.fallbacks {
		if hmac.Equal(sigBytes, computeMAC(fb, canonical)) {
			return true, nil
		}
	}
	return false, nil
}
