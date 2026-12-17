package commerce

import (
	"context"
	"strings"
	"sync"
)

// Customer is a registered buyer. Phone is E.164 and Email lower-cased; both
// are unique when set.
type Customer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// Normalize validates and normalises the customer's phone and email. At least
// one of them is required.
func (c Customer) Normalize() (Customer, error) {
	var f fieldErrs
	if strings.TrimSpace(c.Name) == "" {
		f.add("name", "required", "is required")
	}
	if c.Phone != "" {
		p, err := NormalizePhone(c.Phone)
		f.nest("customer", err)
		c.Phone = p
	}
	if c.Email != "" {
		e, err := NormalizeEmail(c.Email)
		f.nest("customer", err)
		c.Email = e
	}
	if c.Phone == "" && c.Email == "" && len(f) == 0 {
		f.add("phone", "required", "a phone number or an email is required")
	}
	return c, f.err()
}

// CustomerStore registers customers. Register must normalise first and turn
// a uniqueness violation (for SQL: the unique-index error) into a
// *ConflictError, never an internal error, so handlers answer 409.
type CustomerStore interface {
	Register(ctx context.Context, c Customer) (Customer, error)
}

// MemoryCustomerStore is a process-local CustomerStore. The zero value is ready.
type MemoryCustomerStore struct {
	mu      sync.Mutex
	byID    map[string]Customer
	byPhone map[string]string
	byEmail map[string]string
}

// Register implements CustomerStore.
func (s *MemoryCustomerStore) Register(_ context.Context, c Customer) (Customer, error) {
	c, err := c.Normalize()
	if err != nil {
		return Customer{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID == nil {
		s.byID, s.byPhone, s.byEmail = map[string]Customer{}, map[string]string{}, map[string]string{}
	}
	switch {
	case c.ID == "":
		return Customer{}, &ValidationError{Fields: []FieldError{{Field: "id", Code: "required", Message: "is required"}}}
	case s.byID[c.ID].ID != "":
		return Customer{}, &ConflictError{Field: "id", Message: "a customer with this ID exists"}
	case c.Phone != "" && s.byPhone[c.Phone] != "":
		return Customer{}, &ConflictError{Field: "phone", Message: "this phone number is already registered"}
	case c.Email != "" && s.byEmail[c.Email] != "":
		return Customer{}, &ConflictError{Field: "email", Message: "this email is already registered"}
	}
	s.byID[c.ID] = c
	if c.Phone != "" {
		s.byPhone[c.Phone] = c.ID
	}
	if c.Email != "" {
		s.byEmail[c.Email] = c.ID
	}
	return c, nil
}
