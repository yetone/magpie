//go:build !windows && !darwin

package update

// swapFiles is never one step here (see the darwin build).
func swapFiles(a, b string) error { return errNoSwap }
