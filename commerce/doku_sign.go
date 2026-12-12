package commerce

import (
	"bytes"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"

	"github.com/krewire/krewire/errs"
)

// DOKU signature rules. Sources (fetched 2026-12-11):
//   - Non-SNAP (Checkout) request/notification signature:
//     https://developers.doku.com/get-started-with-doku-api/signature-component/non-snap/signature-component-from-request-header
//     https://developers.doku.com/get-started-with-doku-api/signature-component/non-snap/signature-from-api-get-method
//   - SNAP symmetric signature:
//     https://developers.doku.com/get-started-with-doku-api/signature-component/snap/symmetric-signature
//   - SNAP B2B token (asymmetric) signature:
//     https://developers.doku.com/accept-payments/direct-api/snap/integration-guide/get-token-api/b2b

// dokuSignaturePrefix precedes the Base64 HMAC in the Checkout Signature header.
const dokuSignaturePrefix = "HMACSHA256="

// DOKUCheckoutSignature returns the value of the non-SNAP "Signature" header:
// "HMACSHA256=" + Base64(HMAC-SHA256(secretKey, components)), where
// components are the lines "Client-Id:…", "Request-Id:…",
// "Request-Timestamp:…", "Request-Target:<path>" and, for POST only,
// "Digest:" + Base64(SHA-256(body)), joined by "\n" without a trailing newline.
// The same rule verifies HTTP notifications, with the notification URL path
// as the target.
func DOKUCheckoutSignature(secretKey, clientID, requestID, timestamp, method, target string, body []byte) string {
	var b strings.Builder
	b.WriteString("Client-Id:" + clientID)
	b.WriteString("\nRequest-Id:" + requestID)
	b.WriteString("\nRequest-Timestamp:" + timestamp)
	b.WriteString("\nRequest-Target:" + target)
	if method == http.MethodPost {
		sum := sha256.Sum256(body)
		b.WriteString("\nDigest:" + base64.StdEncoding.EncodeToString(sum[:]))
	}
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(b.String()))
	return dokuSignaturePrefix + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// DOKUSNAPSymmetricSignature returns the SNAP X-SIGNATURE for transactional
// requests and notifications: Base64(HMAC-SHA512(secret, method + ":" + path +
// ":" + accessToken + ":" + lowercase(hex(SHA-256(minify(body)))) + ":" +
// timestamp)). The access token is sent without the "Bearer " prefix; an
// empty body hashes the empty string.
func DOKUSNAPSymmetricSignature(secret, method, path, accessToken, timestamp string, body []byte) (string, error) {
	var compact bytes.Buffer
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Compact(&compact, body); err != nil {
			return "", errs.UsageError("doku snap: request body is not valid JSON")
		}
	}
	sum := sha256.Sum256(compact.Bytes())
	s := method + ":" + path + ":" + accessToken + ":" + hex.EncodeToString(sum[:]) + ":" + timestamp
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write([]byte(s))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// DOKUSNAPTokenSignature returns the X-SIGNATURE of the B2B access-token
// request: Base64(SHA256withRSA(privateKey, clientID + "|" + timestamp)).
func DOKUSNAPTokenSignature(key *rsa.PrivateKey, clientID, timestamp string) (string, error) {
	sum := sha256.Sum256([]byte(clientID + "|" + timestamp))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", errs.FailureError("doku snap: signing the token request failed")
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

// ParseDOKUPrivateKey parses a PEM RSA private key in PKCS#8 ("PRIVATE KEY")
// or PKCS#1 ("RSA PRIVATE KEY") form. Errors never echo key material.
func ParseDOKUPrivateKey(pemData string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, errs.UsageError("doku: SNAP private key is not PEM encoded")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errs.UsageError("doku: SNAP private key is neither PKCS#1 nor PKCS#8")
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errs.UsageError("doku: SNAP private key is not an RSA key")
	}
	return rk, nil
}

// redactSignature keeps only a short prefix so audit records can tell
// signatures apart without exposing them.
func redactSignature(sig string) string {
	if len(sig) <= 16 {
		return "[redacted]"
	}
	return sig[:16] + "…[redacted]"
}
