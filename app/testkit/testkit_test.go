package testkit_test

import (
	"net/http"
	"testing"

	"pkg.krewire.com/go/app"
	"pkg.krewire.com/go/app/testkit"
	test "pkg.krewire.com/go/testing"
	"pkg.krewire.com/go/web/router"
)

func TestTestkitClientAndAssertions(t *testing.T) {
	testkit.Describe(t, "testkit.Client", func(s *test.Suite) {
		s.It("forwards headers and supports PostJSON", func(t *testing.T) {
			a := app.New(app.Config{Name: "testkit-app", Environment: "test", DisableCSRF: true})
			a.Route(func(r *router.Router) {
				r.Post("/echo", func(w http.ResponseWriter, req *http.Request, _ router.Params) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"hdr":"` + req.Header.Get("X-Test") + `"}`))
				})
			})

			client := testkit.New(t, a).WithHeader("X-Test", "ok")
			rec := client.PostJSON("/echo", map[string]string{"hello": "world"})
			client.AssertStatus(rec, http.StatusOK)
			client.AssertContains(rec, `"hdr":"ok"`)
		})
	})
}
