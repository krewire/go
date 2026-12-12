package commerce

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/krewire/krewire/errs"
)

// DefaultInvoiceAlphabet is Crockford base32: upper-case, no I/L/O/U.
const DefaultInvoiceAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// minInvoiceEntropyBits is the least randomness an invoice ID may carry.
const minInvoiceEntropyBits = 32

// maxInvoiceAttempts bounds retries after a (rare) random collision.
const maxInvoiceAttempts = 16

// ErrInvoiceIDNotFound is returned by Resolve for an unknown invoice ID.
var ErrInvoiceIDNotFound = errors.New("commerce: invoice ID not found")

// InvoiceIDConfig describes what a provider accepts as an invoice/order ID.
// Limits are provider-specific: verify them against the provider's docs.
type InvoiceIDConfig struct {
	// MaxLength is the provider's maximum ID length in bytes. Required.
	MaxLength int
	// Alphabet is the set of characters allowed in the ID (ASCII, no
	// duplicates). Defaults to DefaultInvoiceAlphabet.
	Alphabet string
	// Prefix is prepended to every ID; its characters must be in Alphabet.
	Prefix string
	// Rand is the randomness source; defaults to crypto/rand.Reader.
	Rand io.Reader
}

// InvoiceIDStore persists the invoice ID ↔ order code mapping. Core ships
// MemoryInvoiceIDStore; durable implementations live in krewire/hub.
type InvoiceIDStore interface {
	// Bind atomically maps invoiceID to orderCode. It returns false, without
	// changing anything, when invoiceID or orderCode is already bound.
	Bind(ctx context.Context, invoiceID, orderCode string) (bool, error)
	// OrderCode resolves an invoice ID.
	OrderCode(ctx context.Context, invoiceID string) (string, bool, error)
	// InvoiceID returns the invoice ID already issued for orderCode.
	InvoiceID(ctx context.Context, orderCode string) (string, bool, error)
}

// InvoiceIDMapper issues short provider-safe invoice IDs for application
// order codes and resolves them back.
type InvoiceIDMapper struct {
	cfg     InvoiceIDConfig
	store   InvoiceIDStore
	randLen int
	allowed [256]bool
}

// NewInvoiceIDMapper validates cfg and returns a mapper backed by store.
func NewInvoiceIDMapper(cfg InvoiceIDConfig, store InvoiceIDStore) (*InvoiceIDMapper, error) {
	if store == nil {
		return nil, errs.UsageError("invoice ID mapper: store is required")
	}
	if cfg.Alphabet == "" {
		cfg.Alphabet = DefaultInvoiceAlphabet
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.Reader
	}
	m := &InvoiceIDMapper{cfg: cfg, store: store, randLen: cfg.MaxLength - len(cfg.Prefix)}
	for i := 0; i < len(cfg.Alphabet); i++ {
		c := cfg.Alphabet[i]
		if c >= 0x80 || m.allowed[c] {
			return nil, errs.UsageError("invoice ID alphabet must be unique ASCII characters")
		}
		m.allowed[c] = true
	}
	if len(cfg.Alphabet) < 2 {
		return nil, errs.UsageError("invoice ID alphabet needs at least 2 characters")
	}
	// Require alphabet^randLen >= 2^minInvoiceEntropyBits, in integers.
	space := uint64(1)
	for i := 0; i < m.randLen && space < 1<<minInvoiceEntropyBits; i++ {
		space *= uint64(len(cfg.Alphabet))
	}
	if m.randLen <= 0 || space < 1<<minInvoiceEntropyBits {
		return nil, errs.UsageError(fmt.Sprintf(
			"invoice ID of max length %d leaves too little randomness (need %d bits)", cfg.MaxLength, minInvoiceEntropyBits))
	}
	if !m.Valid(cfg.Prefix) {
		return nil, errs.UsageError("invoice ID prefix uses characters outside the alphabet")
	}
	return m, nil
}

// Valid reports whether id fits the configured length and alphabet.
func (m *InvoiceIDMapper) Valid(id string) bool {
	if len(id) > m.cfg.MaxLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		if !m.allowed[id[i]] {
			return false
		}
	}
	return true
}

// Issue returns the invoice ID for orderCode, creating one on first use.
func (m *InvoiceIDMapper) Issue(ctx context.Context, orderCode string) (string, error) {
	if strings.TrimSpace(orderCode) == "" {
		return "", errs.UsageError("invoice ID mapper: order code is required")
	}
	if id, ok, err := m.store.InvoiceID(ctx, orderCode); err != nil || ok {
		return id, err
	}
	for range maxInvoiceAttempts {
		id, err := m.random()
		if err != nil {
			return "", err
		}
		ok, err := m.store.Bind(ctx, id, orderCode)
		if err != nil {
			return "", err
		}
		if ok {
			return id, nil
		}
		// A concurrent Issue may have bound this order code meanwhile.
		if id, ok, err := m.store.InvoiceID(ctx, orderCode); err != nil || ok {
			return id, err
		}
	}
	return "", errs.FailureError("invoice ID mapper: too many collisions; raise MaxLength or widen Alphabet")
}

// Resolve returns the order code an invoice ID was issued for.
func (m *InvoiceIDMapper) Resolve(ctx context.Context, invoiceID string) (string, error) {
	code, ok, err := m.store.OrderCode(ctx, invoiceID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrInvoiceIDNotFound
	}
	return code, nil
}

// random draws randLen characters uniformly from the alphabet using
// rejection sampling, so no character is favoured.
func (m *InvoiceIDMapper) random() (string, error) {
	n := len(m.cfg.Alphabet)
	limit := 256 - 256%n
	out := make([]byte, 0, len(m.cfg.Prefix)+m.randLen)
	out = append(out, m.cfg.Prefix...)
	buf := make([]byte, m.randLen*2)
	for len(out) < cap(out) {
		if _, err := io.ReadFull(m.cfg.Rand, buf); err != nil {
			return "", errs.FailureError(fmt.Sprintf("invoice ID randomness: %v", err))
		}
		for _, b := range buf {
			if int(b) < limit && len(out) < cap(out) {
				out = append(out, m.cfg.Alphabet[int(b)%n])
			}
		}
	}
	return string(out), nil
}

// MemoryInvoiceIDStore is a process-local InvoiceIDStore. The zero value is
// ready to use.
type MemoryInvoiceIDStore struct {
	mu      sync.Mutex
	byID    map[string]string
	byOrder map[string]string
}

// Bind implements InvoiceIDStore.
func (s *MemoryInvoiceIDStore) Bind(_ context.Context, invoiceID, orderCode string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.byID[invoiceID]; taken {
		return false, nil
	}
	if _, bound := s.byOrder[orderCode]; bound {
		return false, nil
	}
	if s.byID == nil {
		s.byID, s.byOrder = map[string]string{}, map[string]string{}
	}
	s.byID[invoiceID], s.byOrder[orderCode] = orderCode, invoiceID
	return true, nil
}

// OrderCode implements InvoiceIDStore.
func (s *MemoryInvoiceIDStore) OrderCode(_ context.Context, invoiceID string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, ok := s.byID[invoiceID]
	return code, ok, nil
}

// InvoiceID implements InvoiceIDStore.
func (s *MemoryInvoiceIDStore) InvoiceID(_ context.Context, orderCode string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byOrder[orderCode]
	return id, ok, nil
}
