package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pkg.krewire.com/go/security/auth"
)

func TestRequireSignedRequestOnRouter(t *testing.T) {
	keys := auth.KeySet{Current: []byte("0123456789abcdef0123456789abcdef")}
	r := NewRouter()
	var got string
	r.Group("", RequireSignedRequest("inbound", auth.RequestSigning{Keys: keys, Replay: auth.NewMemoryReplayStore()})).
		Post("/hooks/inbound", func(w http.ResponseWriter, req *http.Request, _ Params) {
			b, _ := io.ReadAll(req.Body)
			got = string(b)
		})
	send := func(body, purpose string) int {
		req := httptest.NewRequest("POST", "/hooks/inbound", strings.NewReader(body))
		if err := auth.SignRequest(req, []byte(body), purpose, auth.RequestSigning{Keys: keys}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := send(`{"msg":"hi"}`, "inbound"); code != 200 || got != `{"msg":"hi"}` {
		t.Fatalf("signed: %d %q", code, got)
	}
	got = ""
	if code := send(`{"msg":"hi"}`, "products"); code != 401 || got != "" {
		t.Fatalf("wrong purpose reached handler: %d %q", code, got)
	}
}
