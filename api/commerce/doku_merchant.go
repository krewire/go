package commerce

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"pkg.krewire.com/go/core/errors"
)

// Merchant side of DOKU SNAP. Before sending SNAP notifications DOKU calls
// the merchant's "Token URL" (configured in the DOKU dashboard SNAP settings)
// for an access token, then sends it as the notifications' bearer token.
// Observed in a production integration (Niaga reference platform); DOKU's
// public docs do not describe this endpoint:
//   - request: POST with X-CLIENT-KEY, X-TIMESTAMP and X-SIGNATURE =
//     Base64(SHA256withRSA(DOKU private key, X-CLIENT-KEY + "|" + X-TIMESTAMP)),
//     verified with DOKU's public key;
//   - success: 200, headers X-CLIENT-KEY (echo) and X-TIMESTAMP (UTC "Z"),
//     body {"responseCode":"2007300","responseMessage":"Successful",
//     "accessToken":…,"tokenType":"Bearer","expiresIn":900,"additionalInfo":""};
//   - bad signature: 401 {"responseCode":"4017300","responseMessage":"Unauthorized. Signature"}.

// ErrDOKUMerchantToken is matched (errors.Is) by invalid or expired
// merchant-issued tokens.
var ErrDOKUMerchantToken = errors.New("commerce: invalid or expired doku merchant token")

// ParseDOKUPublicKey parses DOKU's RSA public key given as a full PEM block
// ("PUBLIC KEY" or "RSA PUBLIC KEY") or as the bare base64 body.
func ParseDOKUPublicKey(s string) (*rsa.PublicKey, error) {
	var der []byte
	if block, _ := pem.Decode([]byte(s)); block != nil {
		der = block.Bytes
	} else {
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s), ""))
		if err != nil {
			return nil, errs.UsageError("doku: DOKU public key is neither PEM nor base64")
		}
		der = b
	}
	if k, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rk, ok := k.(*rsa.PublicKey); ok {
			return rk, nil
		}
		return nil, errs.UsageError("doku: DOKU public key is not an RSA key")
	}
	k, err := x509.ParsePKCS1PublicKey(der)
	if err != nil {
		return nil, errs.UsageError("doku: DOKU public key is not a PKIX or PKCS#1 RSA key")
	}
	return k, nil
}

func merchantTokenKey(secret, fallback string) []byte {
	if secret != "" {
		return []byte(secret)
	}
	mac := hmac.New(sha256.New, []byte(fallback))
	mac.Write([]byte("krewire/commerce/doku/merchant-token/v1"))
	return mac.Sum(nil)
}

// IssueMerchantToken returns a stateless access token for DOKU: 8 bytes of
// expiry (Unix seconds) and 16 random bytes, HMAC-SHA256 signed with the
// merchant token key, base64url encoded as "<payload>.<mac>".
func (p *DOKUProvider) IssueMerchantToken() (string, time.Time, error) {
	exp := p.cfg.Now().Add(p.cfg.MerchantTokenTTL).Truncate(time.Second)
	payload := make([]byte, 24)
	binary.BigEndian.PutUint64(payload, uint64(exp.Unix()))
	if _, err := io.ReadFull(p.cfg.Rand, payload[8:]); err != nil {
		return "", time.Time{}, errs.FailureError("doku: merchant token randomness unavailable")
	}
	mac := hmac.New(sha256.New, p.mtKey)
	mac.Write(payload)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(mac.Sum(nil)), exp, nil
}

// VerifyMerchantToken checks a token from IssueMerchantToken (with or without
// the "Bearer " prefix) in constant time and rejects expired ones.
func (p *DOKUProvider) VerifyMerchantToken(token string) error {
	token = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "Bearer "))
	body, sig, ok := strings.Cut(token, ".")
	enc := base64.RawURLEncoding
	payload, err1 := enc.DecodeString(body)
	got, err2 := enc.DecodeString(sig)
	if !ok || err1 != nil || err2 != nil || len(payload) != 24 {
		return ErrDOKUMerchantToken
	}
	mac := hmac.New(sha256.New, p.mtKey)
	mac.Write(payload)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return ErrDOKUMerchantToken
	}
	exp := time.Unix(int64(binary.BigEndian.Uint64(payload)), 0)
	if !p.cfg.Now().Before(exp) {
		return ErrDOKUMerchantToken
	}
	return nil
}

// SNAPTokenHandler serves the merchant Token URL DOKU calls before sending
// SNAP notifications. It verifies X-SIGNATURE with DOKUPublicKeyPEM and
// answers with a merchant-issued token (see IssueMerchantToken).
func (p *DOKUProvider) SNAPTokenHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<16))
		clientKey, ts := r.Header.Get("X-CLIENT-KEY"), r.Header.Get("X-TIMESTAMP")
		if p.dokuPub == nil || clientKey == "" || ts == "" ||
			p.verifyDOKUSignature(clientKey+"|"+ts, r.Header.Get("X-SIGNATURE")) != nil {
			writeSNAPJSON(w, http.StatusUnauthorized, map[string]any{"responseCode": "4017300",
				"responseMessage": "Unauthorized. Signature"})
			return
		}
		tok, _, err := p.IssueMerchantToken()
		if err != nil {
			writeSNAPJSON(w, http.StatusInternalServerError, map[string]any{"responseCode": "5007300",
				"responseMessage": "General Error"})
			return
		}
		w.Header().Set("X-CLIENT-KEY", clientKey)
		w.Header().Set("X-TIMESTAMP", p.cfg.Now().UTC().Format("2006-01-02T15:04:05Z"))
		writeSNAPJSON(w, http.StatusOK, map[string]any{"responseCode": "2007300", "responseMessage": "Successful",
			"accessToken": tok, "tokenType": "Bearer", "expiresIn": int64(p.cfg.MerchantTokenTTL / time.Second),
			"additionalInfo": ""})
	})
}

func (p *DOKUProvider) verifyDOKUSignature(msg, sigB64 string) error {
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(msg))
	return rsa.VerifyPKCS1v15(p.dokuPub, crypto.SHA256, sum[:], sig)
}

// snapNotifyServices maps SNAP notification path suffixes to the SNAP
// service code used in response codes: 25 virtual account, 52 QRIS,
// 56 direct debit / e-wallet. Paths observed in a production integration
// (Niaga reference platform) under a "/snap" prefix.
var snapNotifyServices = []struct{ suffix, code string }{
	{"/v1.1/transfer-va/payment", "25"},
	{"/v1.0/transfer-va/payment", "25"},
	{"/v1.0/qr/qr-mpm-notify", "52"},
	{"/v1.0/debit/notify", "56"},
}

func snapServiceCode(path string) (string, bool) {
	for _, s := range snapNotifyServices {
		if strings.HasSuffix(path, s.suffix) {
			return s.code, true
		}
	}
	return "", false
}

// SNAPNotificationHandler serves DOKU SNAP notifications on the paths ending
// in /v1.1/transfer-va/payment, /v1.0/transfer-va/payment,
// /v1.0/qr/qr-mpm-notify and /v1.0/debit/notify. It requires a valid
// merchant-issued bearer token (401 "401<svc>01" "Invalid Token (B2B)"
// otherwise), passes the notification envelope to process (typically
// Settler.Settle, which confirms with the status API) and acknowledges with
// 200 "200<svc>00", echoing virtualAccountData for VA notifications. When
// process fails it answers 500 "500<svc>00" so DOKU retries; that error code
// follows the SNAP pattern and was not observed in production.
func (p *DOKUProvider) SNAPNotificationHandler(process func(ctx context.Context, payload []byte) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		svc, ok := snapServiceCode(r.URL.Path)
		if !ok || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if p.VerifyMerchantToken(r.Header.Get("Authorization")) != nil {
			writeSNAPJSON(w, http.StatusUnauthorized, map[string]any{"responseCode": "401" + svc + "01",
				"responseMessage": "Invalid Token (B2B)"})
			return
		}
		n, err := readDOKUNotification(r, 0)
		if err != nil {
			writeSNAPJSON(w, http.StatusBadRequest, map[string]any{"responseCode": "400" + svc + "00",
				"responseMessage": "Bad Request"})
			return
		}
		payload, _ := json.Marshal(n)
		if process != nil {
			if err := process(r.Context(), payload); err != nil {
				writeSNAPJSON(w, http.StatusInternalServerError, map[string]any{"responseCode": "500" + svc + "00",
					"responseMessage": "General Error"})
				return
			}
		}
		ack := map[string]any{"responseCode": "200" + svc + "00", "responseMessage": "Successful"}
		if svc == "25" {
			var body map[string]json.RawMessage
			if json.Unmarshal(n.Body, &body) == nil && body["virtualAccountData"] != nil {
				ack["virtualAccountData"] = body["virtualAccountData"]
			}
		}
		writeSNAPJSON(w, http.StatusOK, ack)
	})
}

func writeSNAPJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
