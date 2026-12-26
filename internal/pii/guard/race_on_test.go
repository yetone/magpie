//go:build race

package guard

// raceOn says the tests run under -race, where the detector's own memory
// counts too, so a test of what a call allocates is skipped.
const raceOn = true
