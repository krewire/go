package sec

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func lookupFrom(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestResolveSecretRefs(t *testing.T) {
	host := lookupFrom(map[string]string{"DB_PW": "hunter2-long", "UNDECLARED": "never-read-value", "SHORT": "abc"})
	r, err := ResolveSecretRefs(map[string]string{"PGPASSWORD": "${env:DB_PW}"}, host)
	if err != nil {
		t.Fatal(err)
	}
	if env := r.Env(); len(env) != 1 || env[0] != "PGPASSWORD=hunter2-long" {
		t.Fatalf("env %v", env)
	}
	if v := r.Values(); len(v) != 1 || v[0] != "hunter2-long" {
		t.Fatalf("values %v", v)
	}
	for _, s := range []string{fmt.Sprint(r), fmt.Sprintf("%+v", r), fmt.Sprintf("%#v", r)} {
		if strings.Contains(s, "hunter2") {
			t.Fatalf("formatting leaks value: %s", s)
		}
	}

	cases := map[string]struct {
		decl map[string]string
		want error
	}{
		"missing":          {map[string]string{"X": "${env:NOT_SET}"}, ErrSecretMissing},
		"literal not ref":  {map[string]string{"X": "plain"}, ErrSecretRef},
		"embedded ref":     {map[string]string{"X": "Bearer ${env:DB_PW}"}, ErrSecretRef},
		"other scheme":     {map[string]string{"X": "${file:/etc/passwd}"}, ErrSecretRef},
		"too short":        {map[string]string{"X": "${env:SHORT}"}, ErrSecretWeak},
		"reserved target":  {map[string]string{"LD_PRELOAD": "${env:DB_PW}"}, ErrReservedEnvOverride},
		"one bad, all out": {map[string]string{"A": "${env:DB_PW}", "B": "${env:NOT_SET}"}, ErrSecretMissing},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := ResolveSecretRefs(tc.decl, host)
			if !errors.Is(err, tc.want) || r != nil {
				t.Fatalf("got %v, %v", r, err)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("error leaks value: %v", err)
			}
		})
	}
}
