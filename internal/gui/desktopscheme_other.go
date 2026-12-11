//go:build !linux && !nogui

package gui

// followDesktopScheme: the Mac's and Windows' webviews answer
// prefers-color-scheme from the system themselves.
func followDesktopScheme() {}
