package env

import "testing"

func TestEnvs(t *testing.T) {
	envs := Envs()
	if len(envs) != 4 {
		t.Fatalf("Envs len = %d, want 4", len(envs))
	}
	if envs[0] != EnvLocal || envs[1] != EnvStaging || envs[2] != EnvTesting || envs[3] != EnvProduction {
		t.Errorf("Envs = %v", envs)
	}
}

func TestParseEnv(t *testing.T) {
	cases := []struct {
		in   string
		want Env
		err  bool
	}{
		{"", EnvLocal, false},
		{"local", EnvLocal, false},
		{"LOCAL", EnvLocal, false},
		{"staging", EnvStaging, false},
		{"testing", EnvTesting, false},
		{"production", EnvProduction, false},
		{"PRODUCTION", EnvProduction, false},
		{"qa", Env("qa"), false},
		{"Preview-1", Env("preview-1"), false},
		{"../prod", "", true},
		{"bad env", "", true},
	}
	for _, c := range cases {
		got, err := ParseEnv(c.in)
		if (err != nil) != c.err {
			t.Errorf("ParseEnv(%q) error = %v, want err=%v", c.in, err, c.err)
		}
		if got != c.want {
			t.Errorf("ParseEnv(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
