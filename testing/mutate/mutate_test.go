package mutate

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"
)

func TestRunScoresAndClassifies(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns go test per mutant")
	}
	dir := writeModule(t, map[string]string{"calc.go": calcSrc, "calc_test.go": calcTest})
	rep, err := Run(context.Background(), Config{Dir: dir, Exec: envExec{isolated}, Workers: 4, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Generated != rep.Pruned+rep.Evaluated+rep.Skipped || rep.Evaluated == 0 {
		t.Fatalf("accounting: %+v", rep)
	}
	var survivors []string
	for _, m := range rep.Survivors() {
		survivors = append(survivors, fmt.Sprintf("%d:%s>%s", m.Line, m.Original, m.Replacement))
	}
	sort.Strings(survivors)
	// Same() is untested; x>=limit and i!=n are equivalent mutants.
	if fmt.Sprint(survivors) != "[12:>>>= 18:==>!= 18:a == b>false 18:a == b>true 26:<>!=]" {
		t.Fatalf("survivors = %v (report %+v)", survivors, rep)
	}
	if rep.Score <= 0.5 || rep.Score >= 1 {
		t.Fatalf("score = %.2f", rep.Score)
	}
	full, err := Run(context.Background(), Config{Dir: dir, Exec: envExec{isolated}, Workers: 4, Timeout: 5 * time.Second, NoPrune: true})
	if err != nil || full.PruneCheck == nil {
		t.Fatalf("full run: %v", err)
	}
	if c := *full.PruneCheck; c.Violations != 0 || c.MissedSites != 0 || c.Pruned != 10 || c.EquivalentSurvived != 2 || c.WeakSites != 3 {
		t.Fatalf("prune check = %+v", c)
	}
	scoped, err := Run(context.Background(), Config{Dir: dir, Exec: envExec{isolated}, Scope: func(_ string, line int) bool { return line == 7 }})
	if err != nil || scoped.Evaluated != 1 || scoped.Killed != 1 || scoped.Score != 1 {
		t.Fatalf("scoped: %+v %v", scoped, err)
	}
}

func TestRunRejectsFailingBaseline(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns go test")
	}
	dir := writeModule(t, map[string]string{"calc.go": calcSrc, "calc_test.go": "package calc\nimport \"testing\"\nfunc TestNo(t *testing.T) { t.Fatal(1) }\n"})
	if _, err := Run(context.Background(), Config{Dir: dir, Exec: envExec{isolated}}); !errors.Is(err, ErrBaseline) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseDiff(t *testing.T) {
	diff := "diff --git a/sec/x.go b/sec/x.go\n--- a/sec/x.go\n+++ b/sec/x.go\n@@ -3 +3,2 @@ func\n-a\n+b\n+c\n@@ -10,2 +11 @@\n+d\n@@ -20 +20,0 @@\n-e\n--- a/old.go\n+++ /dev/null\n"
	got := ParseDiff([]byte(diff), "/repo")
	lines := got["/repo/sec/x.go"]
	if len(got) != 1 || !lines[3] || !lines[4] || !lines[11] || lines[5] || lines[20] {
		t.Fatalf("ParseDiff = %v", got)
	}
}
