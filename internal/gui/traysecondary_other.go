//go:build !darwin && !nogui

package gui

// Only the Mac's tray tells a right click by the app's current event.
func trayWatchRight()               {}
func traySecondary() (bool, string) { return true, "" }
