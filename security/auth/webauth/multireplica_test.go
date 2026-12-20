package webauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/sso"
	"pkg.krewire.com/go/security/auth/state"
	"pkg.krewire.com/go/security/auth/state/statetest"
)

func TestMain(m *testing.M) {
	code := m.Run()
	statetest.Stop()
	os.Exit(code)
}

var (
	replicaHashOnce sync.Once
	replicaHash     string
)

// replicaPair is two handler instances (two replicas) sharing user and
// session stores (the shared database) and one state backend, each through
// its own store handle.
type replicaPair struct {
	a, b   *http.ServeMux
	users  identity.UserStore
	outbox *[]string
	mu     *sync.Mutex
}

func newReplicaPair(t *testing.T, storeA, storeB state.Store) *replicaPair {
	t.Helper()
	replicaHashOnce.Do(func() { replicaHash, _ = identity.HashPassword("CorrectHorse1!") })
	users := identity.NewMemoryUserStore()
	sessions := identity.NewMemorySessionStore()
	p := &replicaPair{users: users, outbox: &[]string{}, mu: &sync.Mutex{}}
	mk := func(store state.Store) *http.ServeMux {
		h := NewHandler(Config{
			UserStore:       users,
			SessionStore:    sessions,
			ResetTokenStore: identity.NewStateResetTokenStore(store),
			StateStore:      store,
			CookieName:      "test_session",
			RateLimit:       RateLimitConfig{PerAccount: 3, PerIP: 100},
			EmailSender: func(_, _, body string) error {
				p.mu.Lock()
				defer p.mu.Unlock()
				*p.outbox = append(*p.outbox, body)
				return nil
			},
		})
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		return mux
	}
	p.a, p.b = mk(storeA), mk(storeB)
	return p
}

func (p *replicaPair) addUser(t *testing.T, email string) *identity.User {
	t.Helper()
	u := &identity.User{Email: email, Name: "Replica User", PasswordHash: replicaHash, Status: "active"}
	if err := p.users.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	got, err := p.users.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

var reResetToken = regexp.MustCompile(`token=([0-9a-f]+)`)

// TestMultiReplica_SharedState runs two handlers against one state backend
// (memory shared in-process, SQLite through two connections, Redis through
// two pools, PostgreSQL when configured) and checks that limits, 2FA
// challenges, reset tokens and SAML replay protection hold across them.
func TestMultiReplica_SharedState(t *testing.T) {
	for _, backend := range statetest.Backends() {
		t.Run(backend.Name, func(t *testing.T) {
			storeA := backend.Open(t)
			storeB := backend.Peer(t)
			p := newReplicaPair(t, storeA, storeB)

			t.Run("rate limit counts across replicas", func(t *testing.T) {
				p.addUser(t, "victim@example.com")
				bad := url.Values{"email": {"victim@example.com"}, "password": {"wrong-password"}}
				for i, mux := range []*http.ServeMux{p.a, p.b, p.a} {
					if resp := postFrom(mux, fmt.Sprintf("198.51.100.%d:1", i+1), "/login", bad); resp.StatusCode != http.StatusUnauthorized {
						t.Fatalf("attempt %d: expected 401, got %d", i+1, resp.StatusCode)
					}
				}
				good := url.Values{"email": {"victim@example.com"}, "password": {"CorrectHorse1!"}}
				if resp := postFrom(p.b, "203.0.113.9:1", "/login", good); resp.StatusCode != http.StatusTooManyRequests {
					t.Fatalf("replica B ignored failures counted on A and B: got %d, want 429", resp.StatusCode)
				}
			})

			t.Run("2FA challenge issued on A completes on B once", func(t *testing.T) {
				u := p.addUser(t, "mfa@example.com")
				secret, _ := identity.GenerateTOTPSecret()
				if err := p.users.SetMFA(context.Background(), u.ID, true, secret); err != nil {
					t.Fatal(err)
				}
				resp := postFrom(p.a, "192.0.2.10:1", "/login", url.Values{"email": {"mfa@example.com"}, "password": {"CorrectHorse1!"}})
				loc, _ := url.Parse(resp.Header.Get("Location"))
				if loc == nil || loc.Path != "/2fa/challenge" {
					t.Fatalf("expected challenge redirect, got %d %q", resp.StatusCode, resp.Header.Get("Location"))
				}
				token := loc.Query().Get("token")

				// Wrong code on B consumes the token and re-issues one that
				// carries the attempt count.
				w := postTo(p.b, "/2fa/challenge", url.Values{"token": {token}, "code": {"000000"}})
				if w.Code != http.StatusUnauthorized {
					t.Fatalf("wrong code on B: got %d", w.Code)
				}
				retry := challengeTokenFrom(w.Body.String())
				if retry == "" || retry == token {
					t.Fatal("no re-issued challenge token")
				}
				code, _ := identity.GenerateCode(secret, time.Now().UTC())
				// The consumed token is dead on either replica.
				if w := postTo(p.a, "/2fa/challenge", url.Values{"token": {token}, "code": {code}}); w.Result().Header.Get("Location") != "/login" {
					t.Fatalf("consumed challenge reusable on A: %d %q", w.Code, w.Result().Header.Get("Location"))
				}
				// The re-issued token completes on A.
				w = postTo(p.a, "/2fa/challenge", url.Values{"token": {retry}, "code": {code}})
				if w.Code != http.StatusSeeOther || w.Result().Header.Get("Location") == "/login" {
					t.Fatalf("re-issued challenge on A: %d %q", w.Code, w.Result().Header.Get("Location"))
				}
				if w := postTo(p.b, "/2fa/challenge", url.Values{"token": {retry}, "code": {code}}); w.Result().Header.Get("Location") != "/login" {
					t.Fatalf("completed challenge reusable on B: %d %q", w.Code, w.Result().Header.Get("Location"))
				}
			})

			t.Run("concurrent completion of one 2FA challenge succeeds once", func(t *testing.T) {
				u := p.addUser(t, "race@example.com")
				secret, _ := identity.GenerateTOTPSecret()
				if err := p.users.SetMFA(context.Background(), u.ID, true, secret); err != nil {
					t.Fatal(err)
				}
				resp := postFrom(p.a, "192.0.2.30:1", "/login", url.Values{"email": {"race@example.com"}, "password": {"CorrectHorse1!"}})
				loc, _ := url.Parse(resp.Header.Get("Location"))
				if loc == nil || loc.Path != "/2fa/challenge" {
					t.Fatalf("expected challenge redirect, got %d", resp.StatusCode)
				}
				token := loc.Query().Get("token")
				code, _ := identity.GenerateCode(secret, time.Now().UTC())
				var wg sync.WaitGroup
				var mu sync.Mutex
				wins := 0
				for i := 0; i < 8; i++ {
					wg.Add(1)
					go func(mux *http.ServeMux) {
						defer wg.Done()
						w := postTo(mux, "/2fa/challenge", url.Values{"token": {token}, "code": {code}})
						if w.Code == http.StatusSeeOther && w.Result().Header.Get("Location") != "/login" {
							mu.Lock()
							wins++
							mu.Unlock()
						}
					}([]*http.ServeMux{p.a, p.b}[i%2])
				}
				wg.Wait()
				if wins != 1 {
					t.Fatalf("one challenge completed %d times across replicas, want 1", wins)
				}
			})

			t.Run("expired 2FA challenge is rejected on every replica", func(t *testing.T) {
				if backend.Name == "redis" {
					t.Skip("Redis TTLs run on the server clock; expiry is covered by the state contract test")
				}
				u := p.addUser(t, "slow@example.com")
				secret, _ := identity.GenerateTOTPSecret()
				if err := p.users.SetMFA(context.Background(), u.ID, true, secret); err != nil {
					t.Fatal(err)
				}
				resp := postFrom(p.a, "192.0.2.31:1", "/login", url.Values{"email": {"slow@example.com"}, "password": {"CorrectHorse1!"}})
				loc, _ := url.Parse(resp.Header.Get("Location"))
				if loc == nil || loc.Path != "/2fa/challenge" {
					t.Fatalf("expected challenge redirect, got %d", resp.StatusCode)
				}
				backend.Advance(t, twoFactorChallengeTTL+time.Second)
				code, _ := identity.GenerateCode(secret, time.Now().UTC())
				w := postTo(p.b, "/2fa/challenge", url.Values{"token": {loc.Query().Get("token")}, "code": {code}})
				if w.Result().Header.Get("Location") != "/login" {
					t.Fatalf("expired challenge accepted: %d %q", w.Code, w.Result().Header.Get("Location"))
				}
			})

			t.Run("reset token issued on A is redeemed on B once", func(t *testing.T) {
				p.addUser(t, "reset@example.com")
				if resp := postFrom(p.a, "192.0.2.20:1", "/forgot-password", url.Values{"email": {"reset@example.com"}}); resp.StatusCode != http.StatusOK {
					t.Fatalf("forgot-password on A: %d", resp.StatusCode)
				}
				p.mu.Lock()
				m := reResetToken.FindStringSubmatch((*p.outbox)[len(*p.outbox)-1])
				p.mu.Unlock()
				if m == nil {
					t.Fatal("no reset link sent")
				}
				form := url.Values{"token": {m[1]}, "password": {"NewPassword1!"}, "password_confirm": {"NewPassword1!"}}
				if resp := postFrom(p.b, "192.0.2.21:1", "/reset-password", form); resp.StatusCode != http.StatusSeeOther {
					t.Fatalf("reset on B with A's token: got %d, want 303", resp.StatusCode)
				}
				if resp := postFrom(p.a, "192.0.2.22:1", "/reset-password", form); resp.StatusCode != http.StatusBadRequest {
					t.Fatalf("replayed reset token on A: got %d, want 400", resp.StatusCode)
				}
			})

			t.Run("SAML assertion accepted once across replicas", func(t *testing.T) {
				resp, cfg := signedSAMLForReplicas(t)
				cfgA, cfgB := cfg, cfg
				cfgA.ReplayStore, cfgB.ReplayStore = storeA, storeB
				if _, err := sso.ParseSAMLResponseForRequest(resp, cfgA, "_req-replica"); err != nil {
					t.Fatalf("first use on A: %v", err)
				}
				if _, err := sso.ParseSAMLResponseForRequest(resp, cfgB, "_req-replica"); err == nil || !strings.Contains(err.Error(), "already been used") {
					t.Fatalf("replay on B: %v", err)
				}
			})
		})
	}
}

// signedSAMLForReplicas returns a valid signed response and matching SP
// configuration.
func signedSAMLForReplicas(t *testing.T) (string, sso.SAMLConfig) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "idp.replica.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	now := time.Now().UTC()
	until := now.Add(5 * time.Minute).Format(time.RFC3339)
	doc := fmt.Sprintf(`<Response xmlns="urn:oasis:names:tc:SAML:2.0:protocol" ID="_r" Destination="https://sp.replica.test/acs" InResponseTo="_req-replica"><Status><StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></Status><Assertion xmlns="urn:oasis:names:tc:SAML:2.0:assertion" ID="_a-%d"><Issuer>https://idp.replica.test</Issuer><Subject><NameID>user@replica.test</NameID><SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><SubjectConfirmationData Recipient="https://sp.replica.test/acs" NotOnOrAfter="%s" InResponseTo="_req-replica"/></SubjectConfirmation></Subject><Conditions NotBefore="%s" NotOnOrAfter="%s"><AudienceRestriction><Audience>https://sp.replica.test</Audience></AudienceRestriction></Conditions></Assertion></Response>`,
		now.UnixNano(), until, now.Add(-time.Minute).Format(time.RFC3339), until)
	signed, err := sso.SignSAMLResponse(doc, key, certPEM)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString([]byte(signed)), sso.SAMLConfig{
		EntityID:       "https://sp.replica.test",
		ACSURL:         "https://sp.replica.test/acs",
		IdPEntityID:    "https://idp.replica.test",
		IdPCertificate: certPEM,
	}
}

// TestStateStoreFailureFailsClosed checks that an unreachable shared store
// stops sign-in instead of running without limits.
func TestStateStoreFailureFailsClosed(t *testing.T) {
	down := state.NewRedis(state.RedisOptions{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond})
	users := identity.NewMemoryUserStore()
	h := NewHandler(Config{UserStore: users, SessionStore: identity.NewMemorySessionStore(),
		ResetTokenStore: identity.NewStateResetTokenStore(down), StateStore: down})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	resp := postFrom(mux, "192.0.2.99:1", "/login", url.Values{"email": {"x@example.com"}, "password": {"whatever1"}})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 with the state store down, got %d", resp.StatusCode)
	}
}
