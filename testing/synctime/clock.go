// Package synctime provides an injectable clock with a deterministic virtual
// implementation for tests (krewire/krewire#177-#181).
//
// Production code depends on the Clock interface and receives Real() in
// production. Tests inject a *Virtual clock and advance time explicitly, so a
// ten-second timeout fires without any wall-clock sleep.
//
// The method set mirrors the time package (Now, Since, Until, Sleep, After,
// NewTimer, NewTicker, AfterFunc, Tick) so migrating a call site is a
// mechanical rewrite from time.X(...) to clock.X(...). Timer and Ticker are
// interfaces because the standard library exposes their channel as a struct
// field; read it with C().
//
// The contract is specified in docs/foundation/testing-contracts.md.
package synctime

import (
	"os"
	"time"
)

// Clock is the time source production code should depend on.
type Clock interface {
	Now() time.Time
	Since(t time.Time) time.Duration
	Until(t time.Time) time.Duration
	Sleep(d time.Duration)
	After(d time.Duration) <-chan time.Time
	Tick(d time.Duration) <-chan time.Time
	NewTimer(d time.Duration) Timer
	NewTicker(d time.Duration) Ticker
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is the subset of *time.Timer behaviour shared by real and virtual
// timers. Stop and Reset follow Go 1.23+ semantics: after either returns, no
// stale value from the previous arming is received from C().
type Timer interface {
	C() <-chan time.Time
	Stop() bool
	Reset(d time.Duration) bool
}

// Ticker is the subset of *time.Ticker behaviour shared by real and virtual
// tickers.
type Ticker interface {
	C() <-chan time.Time
	Stop()
	Reset(d time.Duration)
}

// Real returns the Clock backed by the time package.
func Real() Clock { return realClock{} }

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) Since(t time.Time) time.Duration        { return time.Since(t) }
func (realClock) Until(t time.Time) time.Duration        { return time.Until(t) }
func (realClock) Sleep(d time.Duration)                  { time.Sleep(d) }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
func (realClock) Tick(d time.Duration) <-chan time.Time {
	if d <= 0 {
		return nil
	}
	return time.NewTicker(d).C
}
func (realClock) NewTimer(d time.Duration) Timer   { return realTimer{time.NewTimer(d)} }
func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }
func (realClock) AfterFunc(d time.Duration, f func()) Timer {
	return realTimer{time.AfterFunc(d, f)}
}

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time        { return r.t.C }
func (r realTimer) Stop() bool                 { return r.t.Stop() }
func (r realTimer) Reset(d time.Duration) bool { return r.t.Reset(d) }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time   { return r.t.C }
func (r realTicker) Stop()                 { r.t.Stop() }
func (r realTicker) Reset(d time.Duration) { r.t.Reset(d) }

// EnvVirtual selects virtual time for tests written against FromEnv; it is
// set by `krew test --virtual-time` and by quarantine rehabilitation.
const EnvVirtual = "KREW_VIRTUAL_TIME"

// FromEnv returns a new Virtual clock when KREW_VIRTUAL_TIME=1 and Real()
// otherwise. Tests that must advance time type-assert the result to
// *Virtual.
func FromEnv() Clock {
	if os.Getenv(EnvVirtual) == "1" {
		return NewVirtual()
	}
	return Real()
}
