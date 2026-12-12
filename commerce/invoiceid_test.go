package commerce_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/krewire/krewire/commerce"
)

func TestInvoiceIDMapperRoundTripAndConstraints(t *testing.T) {
	ctx := context.Background()
	cfg := commerce.InvoiceIDConfig{MaxLength: 12, Prefix: "KW"}
	m, err := commerce.NewInvoiceIDMapper(cfg, &commerce.MemoryInvoiceIDStore{})
	if err != nil {
		t.Fatal(err)
	}
	const n = 100_000
	seen := make(map[string]struct{}, n)
	for i := range n {
		code := fmt.Sprintf("ORDER/2026-12/%06d", i) // '/' and '-' are not provider-safe
		id, err := m.Issue(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		if len(id) > cfg.MaxLength || !strings.HasPrefix(id, "KW") || !m.Valid(id) ||
			strings.Trim(id, commerce.DefaultInvoiceAlphabet) != "" {
			t.Fatalf("id %q breaks length/alphabet constraints", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("collision on %q after %d ids", id, i)
		}
		seen[id] = struct{}{}
		if got, err := m.Resolve(ctx, id); err != nil || got != code {
			t.Fatalf("Resolve(%q) = %q, %v; want %q", id, got, err, code)
		}
		if i%10_000 == 0 {
			if again, _ := m.Issue(ctx, code); again != id {
				t.Fatalf("Issue is not stable for %q: %q then %q", code, id, again)
			}
		}
	}
	if _, err := m.Resolve(ctx, "KWNOPE"); !errors.Is(err, commerce.ErrInvoiceIDNotFound) {
		t.Errorf("unknown id err = %v", err)
	}
}

func TestInvoiceIDMapperCustomAlphabetAndConcurrency(t *testing.T) {
	m, err := commerce.NewInvoiceIDMapper(commerce.InvoiceIDConfig{MaxLength: 10, Alphabet: "0123456789"},
		&commerce.MemoryInvoiceIDStore{})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i], _ = m.Issue(context.Background(), "same-order")
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] || len(id) != 10 || strings.Trim(id, "0123456789") != "" {
			t.Fatalf("concurrent Issue returned %v", ids)
		}
	}
}

func TestInvoiceIDMapperRejectsUnsafeConfig(t *testing.T) {
	store := &commerce.MemoryInvoiceIDStore{}
	bad := []commerce.InvoiceIDConfig{
		{},                                // no max length
		{MaxLength: 6},                    // 30 bits of randomness
		{MaxLength: 12, Prefix: "INV-"},   // '-' outside alphabet
		{MaxLength: 12, Alphabet: "AAB"},  // duplicate characters
		{MaxLength: 40, Alphabet: "x"},    // single-character alphabet
		{MaxLength: 12, Alphabet: "abcé"}, // non-ASCII
	}
	for _, cfg := range bad {
		if _, err := commerce.NewInvoiceIDMapper(cfg, store); err == nil {
			t.Errorf("config %+v accepted", cfg)
		}
	}
	// Exhausted randomness surfaces as an error, not a short ID.
	m, _ := commerce.NewInvoiceIDMapper(commerce.InvoiceIDConfig{MaxLength: 8, Rand: bytes.NewReader(nil)}, store)
	if _, err := m.Issue(context.Background(), "o"); err == nil {
		t.Error("expected randomness error")
	}
}
