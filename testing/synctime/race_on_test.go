//go:build race

package synctime

// raceEnabled shortens the 1000-iteration determinism run under -race,
// where it is a race check rather than a determinism measurement.
const raceEnabled = true
