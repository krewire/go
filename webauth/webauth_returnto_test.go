package webauth

import "testing"

func TestIsSafeReturnToConfiguredHosts(t *testing.T) {
	h := NewHandler(Config{ReturnToHosts: []string{"Admin.Example.com"}})

	allowed := []string{
		"/dashboard",
		"/org/123/projects?tab=overview",
		"https://admin.example.com/console",
		"https://admin.example.com/console?tab=overview",
		"https://krewire.com/",
		"https://app.krewire.com/console",
		"http://localhost:8080/dashboard",
	}
	for _, target := range allowed {
		if !h.isSafeReturnTo(target) {
			t.Errorf("expected return_to %q to be allowed", target)
		}
	}

	denied := []string{
		"",
		"//evil.example/phish",
		`/\evil.example`,
		`/foo\bar`,
		"https://evil.example/phish",
		"https://sub.admin.example.com/console",
		"http://admin.example.com/console",
		"javascript:alert(1)",
		"data:text/html;base64,PHNjcmlwdD4=",
	}
	for _, target := range denied {
		if h.isSafeReturnTo(target) {
			t.Errorf("expected return_to %q to be rejected", target)
		}
	}
}
