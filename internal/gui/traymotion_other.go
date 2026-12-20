//go:build !darwin || !cgo

package gui

// systemReduceMotion: only the Mac's bird shows requests in flight
// (traybusy.go); Settings' Reduce motion still counts everywhere.
func systemReduceMotion() bool { return false }
