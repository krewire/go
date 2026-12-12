package governor

import (
	"context"
	"math"
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

var sink [][]byte

func TestFreesAboveSoftLimitWithCooldown(t *testing.T) {
	var events int
	g := New(Config{SoftLimit: 1 << 20, Cooldown: time.Hour, OnPressure: func(Sample) { events++ }})
	sink = make([][]byte, 64)
	for i := range sink {
		sink[i] = make([]byte, 64<<10) // 4 MiB live
	}
	s, freed := g.Check()
	if !freed || !g.UnderPressure() || s.HeapLive < 4<<20 {
		t.Fatalf("freed=%v pressure=%v heap=%d", freed, g.UnderPressure(), s.HeapLive)
	}
	if _, freed := g.Check(); freed {
		t.Fatal("cooldown not honoured")
	}
	if g.Frees() != 1 || events != 1 {
		t.Fatalf("frees=%d events=%d", g.Frees(), events)
	}
	sink = nil
	runtime.GC()
	g2 := New(Config{SoftLimit: 1 << 40})
	if _, freed := g2.Check(); freed || g2.UnderPressure() {
		t.Fatal("pressure below soft limit")
	}
}

func TestRunInstallsAndRestoresHardLimit(t *testing.T) {
	before := debug.SetMemoryLimit(-1)
	g := New(Config{HardLimit: 512 << 20, Interval: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.Run(ctx); close(done) }()
	deadline := time.Now().Add(time.Second)
	for debug.SetMemoryLimit(-1) != 512<<20 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := debug.SetMemoryLimit(-1); got != 512<<20 {
		t.Fatalf("limit during Run = %d", got)
	}
	cancel()
	<-done
	if got := debug.SetMemoryLimit(-1); got != before {
		t.Fatalf("limit after Run = %d, want %d", got, before)
	}
	if before != math.MaxInt64 {
		t.Logf("pre-existing limit %d", before)
	}
}
