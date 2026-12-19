//go:build race

package provider

// raceOn says the tests run under -race, where an allocation bound does
// not hold.
const raceOn = true
