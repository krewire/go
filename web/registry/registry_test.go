package registry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testServer() *Server {
	return NewServer(Config{
		Domain:        "pkg.krewire.com",
		IndexTemplate: "<h1>Krewire Package Registry</h1>{{range .Sections}}{{range .Packages}}{{.Name}}{{end}}{{end}}",
		FaviconSVG:    []byte("<svg></svg>"),
		Packages: []Package{
			{Lang: "go", Name: "core/errors", Version: "v0.1.0", ImportPath: "pkg.krewire.com/go/core/errors", RepoURL: "https://github.com/krewire/go"},
			{Lang: "npm", Name: "@krewire/core", Version: "0.1.0", TarballURL: "https://pkg.krewire.com/npm/@krewire/core/-/core-0.1.0.tgz", Shasum: "abc123", Integrity: "sha512-deadbeef"},
			{Lang: "php", Name: "krewire/core", Version: "0.1.0", RepoURL: "https://github.com/krewire/php.git"},
			{Lang: "py", Name: "krewire-core", Version: "0.1.0", TarballURL: "https://pkg.krewire.com/py/files/krewire-core-0.1.0.tar.gz", SHA256: "deadbeef"},
		},
	})
}

func TestRegistryEndpoints(t *testing.T) {
	srv := testServer()
	cases := []struct {
		path string
		want string
	}{
		{"/", "Krewire Package Registry"},
		{"/favicon.svg", "<svg"},
		{"/?lang=go", "core/errors"},
		{"/healthz", `"status":"ok"`},
		{"/v1/index.json", `"pkg.krewire.com"`},
		{"/go/core/errors?go-get=1", `<meta name="go-import" content="pkg.krewire.com/go/core/errors git https://github.com/krewire/go.git">`},
		{"/ts/@krewire/core", `"latest":"0.1.0"`},
		{"/ts/@krewire%2fcore", `"integrity":"sha512-deadbeef"`},
		{"/npm/@krewire/core", `"latest":"0.1.0"`},
		{"/npm/@krewire%2fcore", `"integrity":"sha512-deadbeef"`},
		{"/rs/index/config.json", `"dl":"https://pkg.krewire.com/rs/crates/{crate}/{version}/download"`},
		{"/php/packages.json", `"krewire/core"`},
		{"/py/simple/", `<a href="/py/simple/krewire-core/">krewire-core</a>`},
		{"/py/simple/krewire-core/", `#sha256=deadbeef`},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: status=%d, want 200", tc.path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("GET %s: body %q missing %q", tc.path, rec.Body.String(), tc.want)
		}
	}
}
