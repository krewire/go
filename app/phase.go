package app

// AppPhase identifies the current lifecycle state of an Application runtime.
type AppPhase string

const (
	// PhaseCreated is set immediately after app.New before Boot begins.
	PhaseCreated AppPhase = "created"
	// PhaseBeforeBoot is active while OnBeforeBoot hooks execute.
	PhaseBeforeBoot AppPhase = "before_boot"
	// PhaseMigrating is active while connecting databases and running migrations.
	PhaseMigrating AppPhase = "migrating"
	// PhaseRegistering is active during phase 1 (modules, providers, plugins Register).
	PhaseRegistering AppPhase = "registering"
	// PhaseBooting is active during phase 2 (modules, providers, plugins Boot).
	PhaseBooting AppPhase = "booting"
	// PhaseStarting is active while OnStart hooks and background workers launch.
	PhaseStarting AppPhase = "starting"
	// PhaseReady indicates startup completed and the application is serving traffic.
	PhaseReady AppPhase = "ready"
	// PhaseDraining is active while OnBeforeShutdown hooks run and in-flight work drains.
	PhaseDraining AppPhase = "draining"
	// PhaseStopping is active while workers, hooks, plugins, modules, and pools close.
	PhaseStopping AppPhase = "stopping"
	// PhaseStopped indicates graceful shutdown completed.
	PhaseStopped AppPhase = "stopped"
)

// String returns the canonical phase name.
func (p AppPhase) String() string {
	return string(p)
}

// Phase returns the application's current lifecycle phase in a thread-safe manner.
func (a *Application) Phase() AppPhase {
	if a == nil {
		return PhaseStopped
	}
	if v := a.phase.Load(); v != nil {
		if p, ok := v.(AppPhase); ok {
			return p
		}
	}
	return PhaseCreated
}

// OnPhaseChange registers a listener invoked on every AppPhase transition.
func (a *Application) OnPhaseChange(fn func(prev, next AppPhase)) *Application {
	if fn != nil {
		a.phaseMu.Lock()
		a.onPhaseChange = append(a.onPhaseChange, fn)
		a.phaseMu.Unlock()
	}
	return a
}

func (a *Application) setPhase(next AppPhase) {
	prev := a.Phase()
	if prev == next {
		return
	}
	a.phase.Store(next)
	if a.log != nil {
		a.log.Debug("app phase transition", "from", string(prev), "to", string(next))
	}
	a.phaseMu.RLock()
	listeners := make([]func(prev, next AppPhase), len(a.onPhaseChange))
	copy(listeners, a.onPhaseChange)
	a.phaseMu.RUnlock()
	for _, fn := range listeners {
		fn(prev, next)
	}
}
