//go:build race

package governor_test

// raceEnabled skips RSS measurements: the race detector multiplies memory use.
const raceEnabled = true
