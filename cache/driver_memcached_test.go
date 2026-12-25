package cache

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestValidateMemcachedKeyBlocksCRLFAndWhitespace(t *testing.T) {
	valid := []string{"user:123", "session/abc_def", "k"}
	for _, k := range valid {
		if err := validateMemcachedKey(k); err != nil {
			t.Errorf("validateMemcachedKey(%q) unexpected error: %v", k, err)
		}
	}
	invalid := []string{"", "bad key", "foo\r\nflush_all", "foo\nbar", "foo\x7fbar", strings.Repeat("a", 251)}
	m, err := NewMemcachedCache(MemcachedConfig{})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range invalid {
		if err := validateMemcachedKey(k); err == nil {
			t.Errorf("validateMemcachedKey(%q) expected error", k)
		}
		if _, err := m.Get(context.Background(), k); err == nil {
			t.Errorf("Get(%q) expected validation error", k)
		}
		if err := m.Set(context.Background(), k, []byte("v"), time.Minute); err == nil {
			t.Errorf("Set(%q) expected validation error", k)
		}
		if err := m.Delete(context.Background(), k); err == nil {
			t.Errorf("Delete(%q) expected validation error", k)
		}
	}
}
