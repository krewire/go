package commerce_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/krewire/krewire/commerce"
)

// TestDOKUSignatureVectors rebuilds the documented strings to sign by hand.
func TestDOKUSignatureVectors(t *testing.T) {
	body := []byte(`{"order":{"amount":20000}}`)
	d := sha256.Sum256(body)
	comp := "Client-Id:C\nRequest-Id:R\nRequest-Timestamp:2020-09-22T01:51:00Z\nRequest-Target:/checkout/v1/payment\nDigest:" +
		base64.StdEncoding.EncodeToString(d[:])
	mac := hmac.New(sha256.New, []byte("S"))
	mac.Write([]byte(comp))
	want := "HMACSHA256=" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if got := commerce.DOKUCheckoutSignature("S", "C", "R", "2020-09-22T01:51:00Z", "POST", "/checkout/v1/payment", body); got != want {
		t.Errorf("checkout POST signature = %s, want %s", got, want)
	}
	comp = "Client-Id:C\nRequest-Id:R\nRequest-Timestamp:T\nRequest-Target:/orders/v1/status/INV1"
	mac = hmac.New(sha256.New, []byte("S"))
	mac.Write([]byte(comp))
	if got := commerce.DOKUCheckoutSignature("S", "C", "R", "T", "GET", "/orders/v1/status/INV1", nil); got !=
		"HMACSHA256="+base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Error("GET signature must omit the Digest line")
	}
	h := sha256.Sum256([]byte(`{"a":1}`))
	mac = hmac.New(sha512.New, []byte("S"))
	mac.Write([]byte("POST:/v1/x:TOK:" + hex.EncodeToString(h[:]) + ":TS"))
	got, err := commerce.DOKUSNAPSymmetricSignature("S", "POST", "/v1/x", "TOK", "TS", []byte("{ \"a\" : 1 }"))
	if err != nil || got != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Errorf("snap symmetric signature over minified body = %s, %v", got, err)
	}
}
