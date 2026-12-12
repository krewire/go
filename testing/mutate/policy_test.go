package mutate

import "testing"

func TestPolicyJudge(t *testing.T) {
	p := DefaultPolicy
	sec := "github.com/krewire/krewire/sec"
	rep := func(pkg string, k, s int) *Report {
		r := &Report{Package: pkg, Killed: k, Survived: s}
		if k+s > 0 {
			r.Score = float64(k) / float64(k+s)
		}
		return r
	}
	for _, tc := range []struct {
		name       string
		r          *Report
		base       float64
		fail, warn bool
	}{
		{"above min", rep(sec, 90, 10), -1, false, false},
		{"below min", rep(sec, 79, 21), -1, true, false},
		{"warn drop", rep(sec, 88, 12), 0.91, false, true},
		{"fail drop", rep(sec, 85, 15), 0.91, true, false},
		{"ungated package", rep("example.com/x", 1, 9), -1, false, false},
		{"empty scope", rep(sec, 0, 0), 0.99, false, false},
	} {
		v := p.Judge(tc.r, tc.base)
		if v.Fail != tc.fail || v.Warn != tc.warn {
			t.Errorf("%s: %+v", tc.name, v)
		}
	}
	if p.MinFor("github.com/krewire/krewire/model") != 0.80 || Target != 0.85 {
		t.Fatal("policy constants drifted from contracts.md")
	}
}
