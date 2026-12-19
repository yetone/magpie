//go:build race

package plugin

// raceOn says the tests run under -race, which allocates on its own, so
// a test that counts allocations is skipped.
const raceOn = true
