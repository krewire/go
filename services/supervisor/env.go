package supervisor

import (
	"os"
	"sort"
	"strconv"
	"strings"
)

// WorkloadEnvPassthrough lists the only server environment variables a
// workload inherits. Everything else in the server environment, such as
// CLOUD_WEBHOOK_SECRET, database URLs, or cloud provider keys, is withheld.
var WorkloadEnvPassthrough = []string{"PATH", "HOME", "TMPDIR", "TZ", "LANG", "SSL_CERT_FILE", "SSL_CERT_DIR"}

// WorkloadEnv builds the explicit environment for a workload process: the
// allow-listed host variables, then the project's variables, then PORT. PORT
// is always last so a project variable cannot override the allocated port.
// homeOverride, when set, replaces HOME (used when the workload runs as a
// different OS user).
func WorkloadEnv(host []string, project map[string]string, port int, homeOverride string) []string {
	values := make(map[string]string, len(host))
	for _, kv := range host {
		if k, v, ok := strings.Cut(kv, "="); ok {
			values[k] = v
		}
	}
	if homeOverride != "" {
		values["HOME"] = homeOverride
	}

	var env []string
	for _, n := range WorkloadEnvPassthrough {
		if v, ok := values[n]; ok {
			env = append(env, n+"="+v)
		}
	}

	keys := make([]string, 0, len(project))
	for k := range project {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "" || k == "PORT" || strings.ContainsAny(k, "=\x00") {
			continue
		}
		env = append(env, k+"="+project[k])
	}
	return append(env, "PORT="+strconv.Itoa(port))
}

// hostEnv is the server environment; a variable so tests can replace it.
var hostEnv = os.Environ
