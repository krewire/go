package quarantine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/devtools/testing/gotest"
)

// fakeExec answers go test commands from a script keyed by the -run/-skip
// flags, and records every argv.
type fakeExec struct {
	mu    sync.Mutex
	calls [][]string
	reply func(n int, args []string) gotest.Result
}

func (f *fakeExec) Run(_ context.Context, c gotest.Command) gotest.Result {
	f.mu.Lock()
	f.calls = append(f.calls, c.Args)
	n := len(f.calls)
	f.mu.Unlock()
	return f.reply(n, c.Args)
}

func ev(action, pkg, test string) string {
	return fmt.Sprintf(`{"Action":%q,"Package":%q,"Test":%q}`, action, pkg, test)
}

func TestDetectFlagsVariance(t *testing.T) {
	f := &fakeExec{reply: func(n int, _ []string) gotest.Result {
		flaky := "pass"
		if n%4 == 0 {
			flaky = "fail"
		}
		out := strings.Join([]string{
			"build noise",
			ev("pass", "p", "TestStable"), ev(flaky, "p", "TestFlaky"),
			ev("fail", "p", "TestFlaky/sub"), ev("fail", "p", "TestBroken"),
		}, "\n")
		return gotest.Result{Output: []byte(out), ExitCode: 1}
	}}
	ts, err := Detect(context.Background(), Config{Exec: f})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != DefaultPolicy.DetectRuns || !strings.Contains(strings.Join(f.calls[2], " "), "-shuffle=3") {
		t.Fatalf("calls = %d, third = %v", len(f.calls), f.calls[2])
	}
	l := &List{Version: 1}
	c := Candidates(ts, l, time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC))
	if len(c) != 1 || c[0].Test != "TestFlaky" || c[0].Fail != 5 || c[0].Pass != 15 || c[0].Since != "2027-01-04" {
		t.Fatalf("candidates = %+v", c)
	}
	if !l.Add(c[0]) || l.Add(c[0]) || len(Candidates(ts, l, time.Now())) != 0 {
		t.Fatal("Add must dedupe and Candidates must skip listed tests")
	}
}

func TestListRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".krew", "quarantine.json")
	l, err := Load(path)
	if err != nil || len(l.Entries) != 0 {
		t.Fatalf("missing file: %v %v", l, err)
	}
	l.Add(Entry{Package: "b", Test: "TestZ"})
	l.Add(Entry{Package: "a", Test: "TestY.x"})
	l.Add(Entry{Package: "a", Test: "TestZ"})
	if err := l.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Entries[0].Test != "TestY.x" || got.Entries[2].Package != "b" {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if p := Pattern(got.Names()); p != `^(TestY\.x|TestZ)$` {
		t.Fatalf("pattern = %s", p)
	}
	if fmt.Sprint(got.Packages()) != "[a b]" || !got.Remove(gotest.TestID{Package: "b", Test: "TestZ"}) || got.Remove(gotest.TestID{Package: "b", Test: "TestZ"}) {
		t.Fatal("Packages/Remove")
	}
	for _, bad := range []string{`{"version":2}`, `{"version":1,"entries":[{"package":"p","test":"T/sub"}]}`, `nope`} {
		os.WriteFile(path, []byte(bad), 0o644)
		if _, err := Load(path); err == nil {
			t.Fatalf("Load accepted %s", bad)
		}
	}
}

func TestRunLanesQuarantineDoesNotGate(t *testing.T) {
	l := &List{Version: 1, Entries: []Entry{{Package: "p", Test: "TestFlaky"}}}
	f := &fakeExec{reply: func(_ int, args []string) gotest.Result {
		if strings.Contains(strings.Join(args, " "), "-run=") {
			return gotest.Result{Output: []byte(ev("fail", "p", "TestFlaky")), ExitCode: 1}
		}
		return gotest.Result{Output: []byte(ev("pass", "p", "TestStable")), ExitCode: 0}
	}}
	rep := RunLanes(context.Background(), Config{Exec: f}, l)
	if !rep.OK || rep.Blocking.Passed != 1 || rep.Quarantine.Failed != 1 || rep.Quarantine.Failures[0].Test != "TestFlaky" {
		t.Fatalf("report = %+v", rep)
	}
	if !strings.Contains(strings.Join(f.calls[0], " "), "-skip=^(TestFlaky)$") {
		t.Fatalf("blocking lane argv = %v", f.calls[0])
	}
	f.reply = func(int, []string) gotest.Result { return gotest.Result{TimedOut: true, ExitCode: -1} }
	if rep := RunLanes(context.Background(), Config{Exec: f}, &List{Version: 1}); rep.OK || rep.Quarantine.Ran {
		t.Fatalf("timed-out blocking lane must gate: %+v", rep)
	}
}

func TestRehabilitateRequiresEveryRun(t *testing.T) {
	l := &List{Version: 1, Entries: []Entry{{Package: "p", Test: "TestA"}, {Package: "p", Test: "TestB"}}}
	f := &fakeExec{reply: func(_ int, args []string) gotest.Result {
		var lines []string
		for i := 0; i < DefaultPolicy.RehabRuns; i++ {
			lines = append(lines, ev("pass", "p", "TestA"))
			b := "pass"
			if i == 73 {
				b = "fail"
			}
			lines = append(lines, ev(b, "p", "TestB"))
		}
		return gotest.Result{Output: []byte(strings.Join(lines, "\n")), ExitCode: 1}
	}}
	stable, err := Rehabilitate(context.Background(), Config{Exec: f, Env: []string{"KREW_VIRTUAL_TIME=1"}}, l)
	if err != nil || len(stable) != 1 || stable[0].Test != "TestA" {
		t.Fatalf("stable = %+v, %v", stable, err)
	}
	if !strings.Contains(strings.Join(f.calls[0], " "), "-count=100") {
		t.Fatalf("argv = %v", f.calls[0])
	}
}

// TestEndToEndWithRealGoTest drives the real go command against a throwaway
// module whose test fails on every third invocation.
func TestEndToEndWithRealGoTest(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns go test")
	}
	dir := t.TempDir()
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/flaky\n\ngo 1.22\n")
	write("flaky_test.go", `package flaky

import (
	"os"
	"testing"
)

func TestStable(t *testing.T) {}

func TestFlaky(t *testing.T) {
	b, _ := os.ReadFile("counter")
	b = append(b, 'x')
	os.WriteFile("counter", b, 0o644)
	if len(b)%3 == 0 {
		t.Fatal("third run fails")
	}
}
`)
	cfg := Config{Dir: dir, Env: []string{"GOWORK=off", "GOFLAGS=-mod=mod"}, Policy: Policy{DetectRuns: 6, RehabRuns: 2}}
	ts, err := Detect(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	l := &List{Version: 1}
	for _, e := range Candidates(ts, l, time.Now()) {
		l.Add(e)
	}
	if len(l.Entries) != 1 || l.Entries[0].Test != "TestFlaky" || l.Entries[0].Fail != 2 {
		t.Fatalf("detected %+v from %+v", l.Entries, ts.Sorted())
	}
	rep := RunLanes(context.Background(), cfg, l)
	if !rep.OK || rep.Blocking.Passed != 1 || rep.Blocking.Failed != 0 || !rep.Quarantine.Ran {
		t.Fatalf("lanes = %+v", rep)
	}
}
