//go:build !windows && !nogui && !(linux && cgo && gtk3)

package gui

import "github.com/wailsapp/wails/v3/pkg/application"

// Only WebKitGTK's ended web process is mended here (webprocess_gtk3.go):
// Wails reloads a WKWebView whose content process ended on its own, and the
// GTK 4 build is not released.
func onWebProcessGone(*application.WebviewWindow, func(int)) error { return nil }

func reloadWebView(*application.WebviewWindow) error { return nil }
