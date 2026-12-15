//go:build race

package redact

// raceOn says the tests run under -race, whose instrumentation allocates
// on its own account, so a test of how much the code allocates is skipped.
const raceOn = true
