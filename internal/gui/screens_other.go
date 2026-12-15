//go:build !windows && !nogui

package gui

// screensWndProc is Windows' only (screens_windows.go).
var screensWndProc func(hwnd uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool)

// screensNow is Windows' only: elsewhere the screens are read as they
// change (screens_windows.go).
func screensNow() {}
