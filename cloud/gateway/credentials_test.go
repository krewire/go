package gateway

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

type capturedRequest struct {
	cookies       []string
	authorization []string
}

func proxyAndCapture(t *testing.T, opts RouterOptions, mutate func(*http.Request)) capturedRequest {
	t.Helper()
	var got capturedRequest
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.cookies = r.Header.Values("Cookie")
		got.authorization = r.Header.Values("Authorization")
	}))
	defer backend.Close()

	opts.BaseDomain = "krewire.dev"
	opts.DisableRateLimit = true
	router := NewRouterWithOptions(opts)
	defer router.Close()
	router.Register("app.krewire.dev", portOf(t, backend.URL))

	req := httptest.NewRequest("GET", "http://app.krewire.dev/", nil)
	mutate(req)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("proxy returned %d: %s", w.Code, w.Body.String())
	}
	return got
}

func portOf(t *testing.T, rawURL string) int {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestGateway_StripsPlatformCookies(t *testing.T) {
	got := proxyAndCapture(t, RouterOptions{}, func(r *http.Request) {
		r.Header.Add("Cookie", "theme=dark; krewire_session=sess_secret; cart=a=b")
		r.Header.Add("Cookie", "krewire_csrf=tok")
	})
	joined := strings.Join(got.cookies, "|")
	if strings.Contains(joined, "krewire_session") || strings.Contains(joined, "sess_secret") || strings.Contains(joined, "krewire_csrf") {
		t.Fatalf("platform cookies reached the workload: %q", joined)
	}
	if joined != "theme=dark; cart=a=b" {
		t.Fatalf("workload cookies not preserved verbatim: %q", joined)
	}
}

func TestGateway_StripsOnlyPlatformBearerByDefault(t *testing.T) {
	got := proxyAndCapture(t, RouterOptions{}, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer kwp_0123456789abcdef")
	})
	if len(got.authorization) != 0 {
		t.Fatalf("platform PAT reached the workload: %v", got.authorization)
	}

	got = proxyAndCapture(t, RouterOptions{}, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer app-own-token")
	})
	if len(got.authorization) != 1 || got.authorization[0] != "Bearer app-own-token" {
		t.Fatalf("workload's own Authorization must pass through, got %v", got.authorization)
	}
}

func TestGateway_StripAuthorizationOption(t *testing.T) {
	got := proxyAndCapture(t, RouterOptions{StripAuthorization: true}, func(r *http.Request) {
		r.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	})
	if len(got.authorization) != 0 {
		t.Fatalf("expected Authorization stripped, got %v", got.authorization)
	}
}

func TestGateway_CustomStripCookies(t *testing.T) {
	got := proxyAndCapture(t, RouterOptions{StripCookies: []string{"my_sess"}}, func(r *http.Request) {
		r.Header.Set("Cookie", "my_sess=1; krewire_session=2")
	})
	if strings.Join(got.cookies, "|") != "krewire_session=2" {
		t.Fatalf("custom cookie list not honoured: %v", got.cookies)
	}

	got = proxyAndCapture(t, RouterOptions{}, func(r *http.Request) {
		r.Header.Set("Cookie", "krewire_session=only")
	})
	if len(got.cookies) != 0 {
		t.Fatalf("expected Cookie header removed when nothing remains, got %v", got.cookies)
	}
}
