//go:build race

package tuihelper

// raceOn says the tests run under -race, which changes what a path
// allocates, so a test of how much memory one holds skips its bound.
const raceOn = true
