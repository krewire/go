package mutate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/devtools/testing/gotest"
)

const calcSrc = `package calc

const limit = 2 * 3 // constants are not mutated

const debug = false

func Add(a, b int) int { return a + b }

func Scale(x int) int { return x * 1 }

func Clamp(x int) int {
	if x > limit {
		return limit
	}
	return x
}

func Same(a, b error) bool { return a == b }

func Both(a, b bool) bool { return a && !b }

func Greet(s string) string { return "hi " + s }

func Count(n int) int {
	c := 0
	for i := 0; i < n; i++ {
		c += 2
	}
	if debug {
		c--
	}
	return c
}

func Yes() bool { return true }
`

const calcTest = `package calc

import "testing"

func TestCalc(t *testing.T) {
	if Add(2, 3) != 5 || Scale(4) != 4 {
		t.Fatal("arith")
	}
	if Clamp(9) != 6 || Clamp(1) != 1 {
		t.Fatal("clamp")
	}
	if !Both(true, false) || Both(true, true) || Both(false, false) {
		t.Fatal("both")
	}
	if Count(3) != 6 || !Yes() || Greet("x") != "hi x" {
		t.Fatal("misc")
	}
}
`

func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/calc\n\ngo 1.22\n"
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// isolated runs go outside any enclosing workspace.
var isolated = gotest.Local{}

type envExec struct{ gotest.Executor }

func (e envExec) Run(ctx context.Context, c gotest.Command) gotest.Result {
	c.Env = append(c.Env, "GOWORK=off", "GOFLAGS=-mod=mod")
	return e.Executor.Run(ctx, c)
}

func TestGenerateAndPrune(t *testing.T) {
	dir := writeModule(t, map[string]string{"calc.go": calcSrc})
	p, err := Load(context.Background(), envExec{isolated}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.TypeErrors) != 0 {
		t.Fatalf("type errors: %v", p.TypeErrors)
	}
	ms := Generate(p)
	var got []string
	for _, m := range ms {
		got = append(got, fmt.Sprintf("%d:%s>%s", m.Line, m.Original, m.Replacement))
	}
	s := strings.Join(got, " ")
	for _, want := range []string{
		"7:+>-", "9:*>/", "12:>>>=", "12:>><", "12:x > limit>true",
		"18:==>!=", "18:a == b>true", "20:&&>||", "20:!>", "26:<>!=",
		"27:+=>-=", "26:++>--", "30:-->++", "35:true>false",
	} {
		if !strings.Contains(" "+s+" ", " "+want+" ") {
			t.Errorf("missing mutant %q in %s", want, s)
		}
	}
	for _, bad := range []string{"3:", "5:", "22:+"} {
		if strings.Contains(" "+s, " "+bad) {
			t.Errorf("unexpected mutant %q (constant or string concatenation) in %s", bad, s)
		}
	}
	for i, m := range ms {
		if m.ID != i+1 {
			t.Fatalf("IDs not sequential: %+v", m)
		}
	}
	counts := Prune(ms)
	want := map[string]int{PruneIdentity: 1, PruneDeadCode: 1, PruneSubsumed: 4 + 4}
	for k, v := range want {
		if counts[k] != v {
			t.Errorf("pruned %s = %d, want %d (all: %v)", k, counts[k], v, counts)
		}
	}
	for _, m := range ms {
		if m.Line == 12 && m.Pruned == "" && m.Replacement != ">=" && m.Replacement != "!=" && m.Replacement != "false" {
			t.Errorf("kept non-sufficient ROR mutant %+v", m)
		}
	}
}
