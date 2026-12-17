package storage

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxPresignTTL is the SigV4 limit for presigned URLs (7 days).
const MaxPresignTTL = 7 * 24 * time.Hour

// URL implements URLer: the public base when configured, otherwise a
// presigned GET valid for S3Config.PresignTTL, otherwise ErrNoPublicURL.
func (s *S3Store) URL(key string) (string, error) {
	if s.publicBase != "" {
		p, err := NewPublicURL(s.publicBase)
		if err != nil {
			return "", err
		}
		return p.URL(key)
	}
	if s.presignTTL > 0 {
		return s.PresignGet(key, s.presignTTL)
	}
	return "", ErrNoPublicURL
}

// PresignGet returns a SigV4 query-signed GET URL for key. The URL carries
// the access key ID and a signature, never the secret key.
func (s *S3Store) PresignGet(key string, ttl time.Duration) (string, error) {
	return s.presign(key, ttl, time.Now())
}

func (s *S3Store) presign(key string, ttl time.Duration, now time.Time) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	if s.accessKey == "" || s.secretKey == "" {
		return "", fmt.Errorf("storage: presigning needs s3 credentials")
	}
	if ttl <= 0 || ttl > MaxPresignTTL {
		return "", fmt.Errorf("storage: presign ttl must be between 1s and 7 days")
	}
	u, err := url.Parse(s.objectURL(key))
	if err != nil {
		return "", fmt.Errorf("storage: invalid s3 endpoint")
	}
	escapedPath := escapeKey(strings.TrimPrefix(u.Path, "/"), false)
	t := now.UTC()
	amzDate := t.Format("20060102T150405Z")
	scope := t.Format("20060102") + "/" + s.region + "/s3/aws4_request"
	q := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    s.accessKey + "/" + scope,
		"X-Amz-Date":          amzDate,
		"X-Amz-Expires":       strconv.FormatInt(int64(ttl/time.Second), 10),
		"X-Amz-SignedHeaders": "host",
	}
	names := make([]string, 0, len(q))
	for k := range q {
		names = append(names, k)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = escapeKey(k, true) + "=" + escapeKey(q[k], true)
	}
	query := strings.Join(parts, "&")
	canonical := "GET\n/" + escapedPath + "\n" + query + "\nhost:" + u.Host + "\n\nhost\nUNSIGNED-PAYLOAD"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonical))
	sig := hex.EncodeToString(hmacSHA256(getSignatureKey(s.secretKey, t.Format("20060102"), s.region, "s3"), []byte(toSign)))
	return u.Scheme + "://" + u.Host + "/" + escapedPath + "?" + query + "&X-Amz-Signature=" + sig, nil
}

var _ URLer = (*S3Store)(nil)
