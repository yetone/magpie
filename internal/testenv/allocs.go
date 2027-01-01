package testenv

import "testing"

// AllocsPerRun is testing.AllocsPerRun once the stand-ins' first runs are
// over. AllocsPerRun counts the whole process's allocations, and on macOS
// StandIns starts each stand-in once in the background, so the first tests
// of a package run beside those runs and count what they allocate too
// (#12121).
func AllocsPerRun(runs int, f func()) float64 {
	warming.Wait()
	return testing.AllocsPerRun(runs, f)
}
