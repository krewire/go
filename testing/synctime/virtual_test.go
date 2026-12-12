package synctime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVirtual_OrderedDispatch(t *testing.T) {
	v := NewVirtual()
	var got []string
	for _, tc := range []struct {
		name string
		d    time.Duration
	}{{"c", 3 * time.Second}, {"a", time.Second}, {"b1", 2 * time.Second}, {"b2", 2 * time.Second}} {
		name := tc.name
		v.AfterFunc(tc.d, func() { got = append(got, fmt.Sprintf("%s@%s", name, v.Since(Epoch))) })
	}
	v.Advance(10 * time.Second)
	want := "a@1s b1@2s b2@2s c@3s"
	if s := strings.Join(got, " "); s != want {
		t.Fatalf("order = %q, want %q", s, want)
	}
	if v.Since(Epoch) != 10*time.Second {
		t.Fatalf("now = %v", v.Since(Epoch))
	}
}

func TestVirtual_TimerStopResetSemantics(t *testing.T) {
	v := NewVirtual()
	tm := v.NewTimer(time.Second)
	if !tm.Stop() {
		t.Fatal("Stop on armed timer must report true")
	}
	v.Advance(time.Hour)
	select {
	case <-tm.C():
		t.Fatal("stopped timer fired")
	default:
	}
	if tm.Stop() {
		t.Fatal("second Stop must report false")
	}
	// Fired-but-unreceived value must not leak through Reset (Go 1.23 rule).
	tm.Reset(time.Second)
	v.Advance(time.Second)
	if tm.Reset(time.Second) {
		t.Fatal("Reset after firing must report false")
	}
	select {
	case <-tm.C():
		t.Fatal("stale value received after Reset")
	default:
	}
	v.Advance(time.Second)
	if got := <-tm.C(); !got.Equal(Epoch.Add(time.Hour + 2*time.Second)) {
		t.Fatalf("fired at %v", got)
	}
}

func TestVirtual_ZeroDelay(t *testing.T) {
	v := NewVirtual()
	<-v.After(0)
	done := make(chan struct{})
	v.AfterFunc(-time.Second, func() { close(done) })
	<-done
	if v.Pending() != 0 || v.Fired() != 2 {
		t.Fatalf("pending=%d fired=%d", v.Pending(), v.Fired())
	}
}

func TestVirtual_Ticker(t *testing.T) {
	v := NewVirtual()
	tk := v.NewTicker(time.Second)
	var ticks []time.Duration
	for i := 0; i < 3; i++ {
		v.Advance(time.Second)
		ticks = append(ticks, (<-tk.C()).Sub(Epoch))
	}
	tk.Reset(5 * time.Second)
	v.Advance(5 * time.Second)
	ticks = append(ticks, (<-tk.C()).Sub(Epoch))
	tk.Stop()
	v.Advance(time.Minute)
	select {
	case <-tk.C():
		t.Fatal("stopped ticker ticked")
	default:
	}
	if fmt.Sprint(ticks) != "[1s 2s 3s 8s]" {
		t.Fatalf("ticks = %v", ticks)
	}
	if v.Tick(0) != nil {
		t.Fatal("Tick(0) must be nil")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("NewTicker(0) must panic")
		}
	}()
	v.NewTicker(0)
}

func TestVirtual_SleepAndStep(t *testing.T) {
	v := NewVirtual()
	done := make(chan time.Duration)
	go func() {
		v.Sleep(90 * time.Second)
		done <- v.Since(Epoch)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := v.WaitPending(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if !v.Step() {
		t.Fatal("Step found nothing pending")
	}
	if got := <-done; got != 90*time.Second {
		t.Fatalf("woke at %v", got)
	}
	if v.Step() {
		t.Fatal("Step with empty queue must report false")
	}
	auto := NewVirtual(WithAutoStep())
	auto.Sleep(time.Hour)
	if auto.Since(Epoch) != time.Hour {
		t.Fatalf("auto-step now = %v", auto.Since(Epoch))
	}
}

func TestVirtual_WaitPendingCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NewVirtual().WaitPending(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestVirtual_ReentrantCallbacks(t *testing.T) {
	v := NewVirtual()
	var got []time.Duration
	var mu sync.Mutex
	var rearm func()
	rearm = func() {
		mu.Lock()
		got = append(got, v.Since(Epoch))
		n := len(got)
		mu.Unlock()
		if n < 4 {
			v.AfterFunc(time.Second, rearm)
		}
	}
	v.AfterFunc(time.Second, rearm)
	v.Advance(time.Minute)
	if fmt.Sprint(got) != "[1s 2s 3s 4s]" {
		t.Fatalf("got %v", got)
	}
}

func TestRealClock(t *testing.T) {
	c := Real()
	start := c.Now()
	c.Sleep(time.Millisecond)
	if c.Since(start) <= 0 || c.Until(start) >= 0 {
		t.Fatal("real clock does not move forward")
	}
	tm := c.NewTimer(time.Hour)
	if !tm.Stop() || tm.Reset(time.Hour) {
		t.Fatal("real timer Stop/Reset")
	}
	tm.Stop()
	<-c.After(time.Millisecond)
	tk := c.NewTicker(time.Millisecond)
	<-tk.C()
	tk.Reset(time.Millisecond)
	tk.Stop()
	if c.Tick(0) != nil {
		t.Fatal("Tick(0) must be nil")
	}
	<-c.Tick(time.Millisecond)
	done := make(chan struct{})
	c.AfterFunc(0, func() { close(done) }).C()
	<-done
}

func TestFromEnv(t *testing.T) {
	t.Setenv(EnvVirtual, "1")
	if _, ok := FromEnv().(*Virtual); !ok {
		t.Fatal("KREW_VIRTUAL_TIME=1 must select the virtual clock")
	}
	t.Setenv(EnvVirtual, "0")
	if _, ok := FromEnv().(realClock); !ok {
		t.Fatal("default must be the real clock")
	}
}
