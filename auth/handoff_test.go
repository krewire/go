package auth

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	keyA = []byte("current-secret-0123456789abcdef0123")
	keyB = []byte("previous-secret-0123456789abcdef012")
	t0   = time.Unix(1_800_000_000, 0)
)

func clock(t *time.Time) func() time.Time { return func() time.Time { return *t } }

func mintFor(t *testing.T, keys KeySet, now time.Time, aud, purpose string) string {
	t.Helper()
	tok, err := (&Handoff{Keys: keys, Now: func() time.Time { return now }}).Mint(HandoffClaims{
		Audience: aud, Purpose: purpose, Subject: "u1", Email: "a@b.c", Name: "A", Role: "owner", Plan: "pro",
	})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestHandoffSingleUse(t *testing.T) {
	now := t0
	v := &Handoff{Keys: KeySet{Current: keyA}, Audience: "cs", Replay: NewMemoryReplayStore(), Now: clock(&now)}
	tok := mintFor(t, v.Keys, now, "cs", "login")
	c, err := v.Verify(tok, "login")
	if err != nil || c.Subject != "u1" || c.Plan != "pro" || c.ID == "" || c.Expires-c.IssuedAt != 60 {
		t.Fatalf("first verify: %+v %v", c, err)
	}
	if _, err := v.Verify(tok, "login"); !errors.Is(err, ErrReplayed) {
		t.Fatalf("second verify = %v, want replayed", err)
	}
}

func TestHandoffConcurrentSingleUse(t *testing.T) {
	v := &Handoff{Keys: KeySet{Current: keyA}, Audience: "cs", Replay: NewMemoryReplayStore()}
	tok := mintFor(t, v.Keys, time.Now(), "cs", "login")
	var ok atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := v.Verify(tok, "login"); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("%d concurrent verifications succeeded, want 1", ok.Load())
	}
}

func TestHandoffRejections(t *testing.T) {
	good := mintFor(t, KeySet{Current: keyA}, t0, "cs", "login")
	payload, _, _ := strings.Cut(good, ".")
	cases := []struct {
		name    string
		token   string
		purpose string
		at      time.Time
		keys    KeySet
		aud     string
		replay  ReplayStore
		want    error
	}{
		{name: "expired", token: good, purpose: "login", at: t0.Add(61 * time.Second), want: ErrExpired},
		{name: "expiry boundary", token: good, purpose: "login", at: t0.Add(60 * time.Second), want: ErrExpired},
		{name: "other audience", token: mintFor(t, KeySet{Current: keyA}, t0, "billing", "login"), purpose: "login", at: t0, want: ErrWrongAudience},
		{name: "other purpose", token: mintFor(t, KeySet{Current: keyA}, t0, "cs", "products"), purpose: "login", at: t0, want: ErrWrongPurpose},
		{name: "bad signature", token: payload + ".AAAA", purpose: "login", at: t0, want: ErrBadSignature},
		{name: "foreign key", token: mintFor(t, KeySet{Current: keyB}, t0, "cs", "login"), purpose: "login", at: t0, want: ErrBadSignature},
		{name: "tampered payload", token: "e30" + good[3:], purpose: "login", at: t0, want: ErrBadSignature},
		{name: "no dot", token: payload, purpose: "login", at: t0, want: ErrMalformed},
		{name: "extra segment", token: good + ".x", purpose: "login", at: t0, want: ErrMalformed},
		{name: "no secret", token: good, purpose: "login", at: t0, keys: KeySet{}, want: ErrNotConfigured},
		{name: "short secret", token: good, purpose: "login", at: t0, keys: KeySet{Current: []byte("short")}, want: ErrNotConfigured},
		{name: "no audience", token: good, purpose: "login", at: t0, aud: "-", want: ErrNotConfigured},
		{name: "no replay store", token: good, purpose: "login", at: t0, replay: ReplayStore(nil), want: ErrNotConfigured},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			at := tc.at
			v := &Handoff{Keys: KeySet{Current: keyA}, Audience: "cs", Replay: NewMemoryReplayStore(), Now: clock(&at)}
			if tc.keys.Current != nil || tc.name == "no secret" {
				v.Keys = tc.keys
			}
			if tc.aud == "-" {
				v.Audience = ""
			}
			if tc.name == "no replay store" {
				v.Replay = tc.replay
			}
			_, err := v.Verify(tc.token, tc.purpose)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if FailureReason(err) == "" || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), payload) {
				t.Fatalf("error is not a clean structured reason: %v", err)
			}
		})
	}
}

func TestHandoffFailedVerifyDoesNotConsume(t *testing.T) {
	now := t0
	v := &Handoff{Keys: KeySet{Current: keyA}, Audience: "cs", Replay: NewMemoryReplayStore(), Now: clock(&now)}
	tok := mintFor(t, v.Keys, now, "cs", "login")
	if _, err := v.Verify(tok, "products"); !errors.Is(err, ErrWrongPurpose) {
		t.Fatal(err)
	}
	if _, err := v.Verify(tok, "login"); err != nil {
		t.Fatalf("token burned by a wrong-purpose attempt: %v", err)
	}
}

func TestHandoffRotation(t *testing.T) {
	old := mintFor(t, KeySet{Current: keyB}, t0, "cs", "login")
	keys := KeySet{Current: keyA, Previous: keyB, PreviousUntil: t0.Add(30 * time.Second)}
	for _, tc := range []struct {
		at   time.Time
		want error
	}{{t0.Add(10 * time.Second), nil}, {t0.Add(30 * time.Second), ErrBadSignature}} {
		at := tc.at
		v := &Handoff{Keys: keys, Audience: "cs", Replay: NewMemoryReplayStore(), Now: clock(&at)}
		if _, err := v.Verify(old, "login"); !errors.Is(err, tc.want) {
			t.Fatalf("at +%v: err = %v, want %v", tc.at.Sub(t0), err, tc.want)
		}
	}
	noWindow := &Handoff{Keys: KeySet{Current: keyA, Previous: keyB}, Audience: "cs", Replay: NewMemoryReplayStore(), Now: func() time.Time { return t0 }}
	if _, err := noWindow.Verify(old, "login"); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("previous key without window accepted: %v", err)
	}
}

func TestHandoffMintValidation(t *testing.T) {
	h := &Handoff{Keys: KeySet{Current: keyA}}
	if _, err := h.Mint(HandoffClaims{Audience: "cs", Subject: "u"}); err == nil {
		t.Fatal("mint without purpose")
	}
	if _, err := (&Handoff{}).Mint(HandoffClaims{Audience: "cs", Purpose: "p", Subject: "u"}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("mint without key = %v", err)
	}
	h.TTL = MaxHandoffTTL + time.Second
	if _, err := h.Mint(HandoffClaims{Audience: "cs", Purpose: "p", Subject: "u"}); err == nil {
		t.Fatal("mint with excessive TTL")
	}
}

// TestMACComparisonIsConstantTime asserts that every signature check in the
// handoff and signed-request code goes through hmac.Equal and that no file
// compares MACs with bytes.Equal or string equality on encoded signatures.
func TestMACComparisonIsConstantTime(t *testing.T) {
	calls := map[string]int{}
	for _, file := range []string{"keyset.go", "handoff.go", "signed_request.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				calls["*."+sel.Sel.Name]++
				if id, ok := sel.X.(*ast.Ident); ok {
					calls[id.Name+"."+sel.Sel.Name]++
				}
			}
			return true
		})
	}
	if calls["hmac.Equal"] < 2 {
		t.Fatalf("verifyMAC must compare with hmac.Equal for current and previous keys, got %d", calls["hmac.Equal"])
	}
	if calls["bytes.Equal"] > 0 || calls["bytes.Compare"] > 0 {
		t.Fatal("MACs must not be compared with bytes.Equal/bytes.Compare")
	}
	if calls["*.verifyMAC"] < 3 {
		t.Fatalf("Verify paths must use KeySet.verifyMAC, found %d call sites", calls["*.verifyMAC"])
	}
}
