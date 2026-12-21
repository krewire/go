package krewtest

import (
	"net/http"
	"testing"
)

func TestDescribeExpectAndHTTP(t *testing.T) {
	Describe(t, "math & strings", func(s *Suite) {
		count := 0
		s.BeforeEach(func() { count++ })

		s.It("supports fluent assertions", func(t *testing.T) {
			Expect(t, 2+2).ToEqual(4)
			Expect(t, true).ToBeTrue()
			Expect(t, "krewire-test").ToContain("test").ToHaveLen(12)
			Expect(t, []string{"go", "ts"}).ToContain("go").ToHaveLen(2)
			Expect(t, count).ToEqual(1)
			Expect(t, any(nil)).ToBeNil()
			Expect(t, "ok").Not().ToBeNil()
		})

		s.It("runs BeforeEach before every It", func(t *testing.T) {
			Expect(t, count).ToEqual(2)
		})
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	})
	HTTP(t, mux).Get("/ping").AssertStatus(200).AssertContains("pong")
}
