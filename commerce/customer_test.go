package commerce_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/krewire/krewire/commerce"
)

// registerHandler is the example handler: typed errors map to HTTP statuses
// with commerce.HTTPStatus, so a duplicate phone answers 409, never 500.
func registerHandler(store commerce.CustomerStore) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c commerce.Customer
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		got, err := store.Register(r.Context(), c)
		if err != nil {
			w.WriteHeader(commerce.HTTPStatus(err))
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err})
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(got)
	})
}

func TestRegisterDuplicateIsConflict(t *testing.T) {
	srv := httptest.NewServer(registerHandler(&commerce.MemoryCustomerStore{}))
	defer srv.Close()
	post := func(body string) (int, string) {
		res, err := http.Post(srv.URL, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	steps := []struct {
		body string
		want int
	}{
		{`{"id":"c1","name":"Siti","phone":"0812-3456-7890","email":"Siti@Example.com"}`, 201},
		{`{"id":"c2","name":"Siti 2","phone":"+62 812 3456 7890"}`, 409}, // same number, other format
		{`{"id":"c3","name":"Budi","email":" siti@example.COM "}`, 409},  // same email, other case
		{`{"id":"c1","name":"Again","phone":"081300000000"}`, 409},
		{`{"id":"c4","name":"Bad","phone":"12"}`, 422},
		{`{"id":"c5","name":"Budi","phone":"081300000000"}`, 201},
	}
	for i, s := range steps {
		if got, body := post(s.body); got != s.want {
			t.Errorf("step %d: status %d (%s), want %d", i, got, body, s.want)
		}
	}
	_, err := (&commerce.MemoryCustomerStore{}).Register(t.Context(), commerce.Customer{ID: "x", Name: "x"})
	if commerce.HTTPStatus(err) != 422 {
		t.Errorf("missing contact: %v", err)
	}
	var ce *commerce.ConflictError
	store := &commerce.MemoryCustomerStore{}
	_, _ = store.Register(t.Context(), commerce.Customer{ID: "a", Name: "A", Phone: "081234567890"})
	_, err = store.Register(t.Context(), commerce.Customer{ID: "b", Name: "B", Phone: "6281234567890"})
	if !errors.As(err, &ce) || ce.Field != "phone" || !errors.Is(err, commerce.ErrConflict) ||
		strings.Contains(err.Error(), "6281234567890") {
		t.Errorf("want phone conflict without echoing the value, got %v", err)
	}
}

func TestHTTPStatus(t *testing.T) {
	cases := map[error]int{
		nil:                                  200,
		&commerce.ValidationError{}:          422,
		&commerce.ConflictError{Field: "id"}: 409,
		&commerce.TransitionError{}:          409,
		commerce.ErrOrderNotFound:            404,
		commerce.ErrApprovalRequired:         403,
		commerce.ErrNotApproved:              403,
		errors.New("database is down"):       500,
	}
	for err, want := range cases {
		if got := commerce.HTTPStatus(err); got != want {
			t.Errorf("HTTPStatus(%v) = %d, want %d", err, got, want)
		}
	}
}
