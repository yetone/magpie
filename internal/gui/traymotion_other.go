//go:build !darwin || !cgo

package gui

// systemReduceMotion: only the Mac's bird shows requests in flight
// (traybusy.go); Settings' Reduce motion still counts everywhere.
func systemReduceMotion() bool { return false }

// screenAway and screensOn are read for the Mac's bird alone.
func screenAway() bool { return false }

func screensOn() int { return 1 }
