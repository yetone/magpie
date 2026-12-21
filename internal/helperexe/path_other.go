//go:build !darwin && !linux

package helperexe

// Path is "": the helpers run in magpie here.
func Path() string { return "" }
