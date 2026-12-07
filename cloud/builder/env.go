package builder

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// BuildEnvPassthrough lists the server environment variables a build may
// inherit: what the Go toolchain needs to find itself, its caches, and the
// module proxy. Nothing else from the server environment (webhook secrets,
// API keys, database URLs) reaches the build.
var BuildEnvPassthrough = []string{
	"PATH", "HOME", "TMPDIR",
	"GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTOOLCHAIN",
	"GOPROXY", "GONOPROXY", "GOPRIVATE", "GONOSUMDB", "GOSUMDB", "GOINSECURE", "GOFLAGS",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
}

// IsReservedBuildEnv reports whether a project-supplied variable is ignored
// for builds. Variables that steer the Go toolchain (GO*, CGO*, compilers,
// the dynamic loader) could otherwise make `go build` run arbitrary
// programs as the server user, for example GOFLAGS=-toolexec=... or a
// GOPROXY with GOSUMDB=off serving a malicious toolchain.
func IsReservedBuildEnv(key string) bool {
	upper := strings.ToUpper(key)
	switch upper {
	case "PATH", "HOME", "TMPDIR", "CC", "CXX", "AR", "PKG_CONFIG", "GCCGO",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "SSL_CERT_FILE", "SSL_CERT_DIR":
		return true
	}
	for _, prefix := range []string{"GO", "CGO_", "LD_", "DYLD_"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	return false
}

// BuildEnv assembles the explicit environment for `go build`: the allow-listed
// host variables, then project variables that are not reserved, then the
// enforced CGO_ENABLED, GOOS, and GOARCH. It returns the environment and the
// sorted names of project variables that were dropped.
func BuildEnv(host []string, project map[string]string, goos, goarch string) (env, dropped []string) {
	env = passthrough(host, BuildEnvPassthrough)
	for _, k := range sortedKeys(project) {
		if k == "" || strings.ContainsAny(k, "=\x00") || IsReservedBuildEnv(k) {
			dropped = append(dropped, k)
			continue
		}
		env = append(env, k+"="+project[k])
	}
	env = append(env,
		// A go.work file in or above the source directory could pull in
		// modules from outside it (for example another tenant's tree).
		"GOWORK=off",
		"CGO_ENABLED=0",
		fmt.Sprintf("GOOS=%s", goos),
		fmt.Sprintf("GOARCH=%s", goarch),
	)
	return env, dropped
}

// passthrough copies the named variables from host (KEY=VALUE pairs) in the
// order they are listed.
func passthrough(host []string, names []string) []string {
	values := make(map[string]string, len(host))
	for _, kv := range host {
		if k, v, ok := strings.Cut(kv, "="); ok {
			values[k] = v
		}
	}
	var env []string
	for _, n := range names {
		if v, ok := values[n]; ok {
			env = append(env, n+"="+v)
		}
	}
	return env
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// hostEnv is the server environment; a variable so tests can replace it.
var hostEnv = os.Environ
