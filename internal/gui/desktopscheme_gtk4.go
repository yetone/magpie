//go:build linux && !nogui && (!cgo || !gtk3)

package gui

// gtkPreferDark: the release's GTK 3 build sets GTK's dark preference
// (desktopscheme_gtk3.go); Wails' GTK 4 build is left as it was.
func gtkPreferDark(desktopScheme) {}
