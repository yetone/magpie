//go:build !nogui

package autostart

// guiBuild: this magpie has a GUI, so its tray opens at login. A var for
// the tests, which are built with it.
var guiBuild = true
