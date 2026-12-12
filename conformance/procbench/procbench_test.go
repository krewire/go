package procbench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSummarize(t *testing.T) {
	s := Summarize([]float64{5, 1, 3, 2, 4, 6, 7, 8, 9, 10})
	if s.Min != 1 || s.Max != 10 || s.Median != 6 || s.P90 != 9 {
		t.Fatalf("Summarize = %+v", s)
	}
	if (Summarize(nil) != Stats{}) {
		t.Fatal("empty input")
	}
}

func TestMeasureStdlibTarget(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a process")
	}
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("ps not available")
	}
	bin := filepath.Join(t.TempDir(), "stdlib")
	if out, err := exec.Command("go", "build", "-o", bin, "./targets/stdlib").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	s, err := Measure(context.Background(), bin, Options{Requests: 50})
	if err != nil {
		t.Fatal(err)
	}
	if s.ColdStart <= 0 || s.IdleRSS <= 0 || s.LoadRSS <= 0 {
		t.Fatalf("implausible sample %+v", s)
	}
	if _, err := FileSize(bin); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(bin)
}
