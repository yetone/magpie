//go:build !nogui

package gui

import "github.com/wailsapp/wails/v3/pkg/application"

// showQuietly shows w without taking focus from the app the user is in,
// and behind it; on the main thread. makeKeyAndOrderFront (Wails' Show)
// doesn't activate a background app or bounce its Dock icon, but it puts
// the window in front of every other app's, over what the user was doing
// (eating_dream on X); it is ordered to the back before it is seen
// (showBehind). Wails' Show is still what shows it: a window shown around
// it is one Wails thinks hidden, and its close button does nothing
// (windowShouldClose).
func showQuietly(w *application.WebviewWindow) {
	showBehind(w, func() { showWebview(w) })
}

func unhookNoActivate() {}
